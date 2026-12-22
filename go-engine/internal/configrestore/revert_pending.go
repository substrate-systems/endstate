// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

const (
	memberRevertedName = "reverted.json"
	memberDeferredName = "revert-deferred.json"
)

// ErrNewerRevertPending is the cause of a pending revert when a newer pending change
// holds one of the same targets: undoing the older change first would write over it.
var ErrNewerRevertPending = errors.New("a newer change of the same target is not undone yet")

// PendingRevert is a change that a revert leaves as the restore wrote it, because its
// desktop does not run, does not let the value change or holds a value that the
// contract does not cover. Nothing records it as undone, so a later revert finishes it.
type PendingRevert struct {
	RestoreRunID, ModuleID, ConfigSetID string
	// Desktop is the name of the desktop that refused, or "" when a newer pending
	// change is what the revert waits for.
	Desktop string
	// Targets are the targets left as they are, in the order the revert undoes them.
	Targets []string
	Cause   error

	member *StoreMember
	claims []configtarget.Claim
}

func (p *PendingRevert) Error() string { return "the revert stays pending: " + p.Cause.Error() }
func (p *PendingRevert) Unwrap() error { return p.Cause }

// Waits reports that only a newer pending change holds this one back.
func (p *PendingRevert) Waits() bool { return errors.Is(p.Cause, ErrNewerRevertPending) }

// Deferred reports that an earlier revert already stopped at this change.
func (p *PendingRevert) Deferred() bool { return p.member != nil && p.member.deferred }

// newPendingRevert describes what is left of a member. refused holds the action
// indexes that the desktop refused after the others were undone; nil means all.
func newPendingRevert(member *StoreMember, plan *generationRevertPlan, refused map[int]bool, cause error) *PendingRevert {
	pending := &PendingRevert{
		RestoreRunID: plan.lineage.RunID, ModuleID: plan.lineage.ModuleID, ConfigSetID: plan.lineage.ConfigSetID,
		Cause: cause, member: member, claims: actionClaims(plan.actions),
	}
	for index := len(plan.actions) - 1; index >= 0; index-- {
		if refused != nil && !refused[index] {
			continue
		}
		pending.Targets = append(pending.Targets, generationActionTarget(plan.semanticActions[index]))
		if target := plan.actions[index].DesktopTarget; target != nil && !pending.Waits() {
			pending.Desktop = desktopsettings.DesktopName(target.Backend())
		}
	}
	return pending
}

// isDesktopRefusal reports that the desktop, not an edited target, stops the undo: it
// does not run, a lock or its writer refuses, it stores a value outside the contract,
// or this is another session than the one that was restored.
func isDesktopRefusal(err error) bool {
	if errors.Is(err, ErrTargetChangedSinceRestore) {
		return false
	}
	return errors.Is(err, desktopsettings.ErrUnavailable) || errors.Is(err, desktopsettings.ErrUnsupported) ||
		errors.Is(err, desktopsettings.ErrConflict)
}

// checkDesktopRollback classifies the value and asks the backend whether it can make
// the change back, so that a preview promises no undo that only the write refuses.
func checkDesktopRollback(ctx context.Context, action JournalAction) error {
	class, err := classifyDesktopState(ctx, action)
	if err != nil || class == rollbackStatePrior {
		return err
	}
	checker, ok := desktopsettings.Backend(ctx).(desktopsettings.PlanChecker)
	if !ok {
		return nil
	}
	return checker.CheckPlan(ctx, *action.DesktopTarget, action.Desired.Desktop.Clone(), action.Prior.Desktop.Clone())
}

// actionClaims names what the actions own, for the overlap of an older change with a
// newer pending one.
func actionClaims(actions []JournalAction) []configtarget.Claim {
	claims := make([]configtarget.Claim, 0, len(actions))
	for _, action := range actions {
		switch {
		case action.Kind == ActionDesktopValue && action.DesktopTarget != nil:
			claims = append(claims, configtarget.Claim{
				Kind: configtarget.Desktop, Canonical: action.DesktopTarget.Identity(), Backing: action.DesktopTarget.Backing(),
			})
		case action.Kind == ActionRegistrySet:
			claims = append(claims, configtarget.Claim{
				Kind: configtarget.Registry, Canonical: configtarget.CanonicalRegistry(action.RegistryKey, action.RegistryValueName),
			})
		default:
			claims = append(claims, configtarget.Claim{
				Kind: configtarget.Filesystem, Canonical: configtarget.CanonicalFilesystem(action.Target),
			})
		}
	}
	return claims
}

// RevertWalk is what a revert preview knows of the members that it walked before, newest
// first: the paths that they remove and the targets that stay pending. A live revert
// removes the paths for real before it reaches an older member, so the preview must
// carry them across members to name the same kept folders.
type RevertWalk struct {
	boundary HostBoundary
	paths    map[string]struct{}
	pending  []configtarget.Claim
}

// NewRevertWalk starts the preview of one restore run. pending holds what the newer
// runs left as it is, so a change that shares a target with it waits.
func (g *Guard) NewRevertWalk(pending []*PendingRevert) *RevertWalk {
	walk := &RevertWalk{boundary: g.boundary, paths: make(map[string]struct{})}
	for _, left := range pending {
		walk.pending = append(walk.pending, left.claims...)
	}
	return walk
}

func (w *RevertWalk) holds(claims []configtarget.Claim) bool {
	for _, pending := range w.pending {
		for _, claim := range claims {
			if configtarget.ClaimsOverlap(pending, claim) {
				return true
			}
		}
	}
	return false
}

// LegacyRevertPending answers for the files that a legacy journal restored: a pending
// revert when a newer pending change holds one of them, or nil when it can be undone.
func (w *RevertWalk) LegacyRevertPending(runID string, targets []string) (*PendingRevert, error) {
	if len(w.pending) == 0 {
		return nil, nil
	}
	claims := make([]configtarget.Claim, 0, len(targets))
	for _, target := range targets {
		resolved, err := w.resolve(target)
		if err != nil {
			return nil, err
		}
		claims = append(claims, configtarget.Claim{Kind: configtarget.Filesystem, Canonical: configtarget.CanonicalFilesystem(resolved)})
	}
	if !w.holds(claims) {
		return nil, nil
	}
	return &PendingRevert{RestoreRunID: runID, Targets: targets, Cause: ErrNewerRevertPending, claims: claims}, nil
}

// AddRemoval records a path that the previewed revert deletes, as the restore spelled
// it. A generation member records its own paths; a legacy member's deleted
// targets come through here.
func (w *RevertWalk) AddRemoval(target string) error {
	resolved, err := w.resolve(target)
	if err != nil {
		return err
	}
	w.paths[canonicalFilesystemTarget(resolved)] = struct{}{}
	return nil
}

func (w *RevertWalk) resolve(target string) (string, error) {
	if w.boundary == nil {
		return target, nil
	}
	resolved, err := w.boundary.ResolveFilesystemIdentity(target)
	if err != nil {
		return "", fmt.Errorf("resolve path of a legacy journal: %w", err)
	}
	return resolved, nil
}

// DeferRevert records that a revert stopped at this pending change and said so. The
// next revert that still cannot undo it then goes on to the restore run before it. The
// record is no undo: the change stays active until its own revert record exists.
func (g *Guard) DeferRevert(ctx context.Context, pending *PendingRevert) error {
	if g == nil {
		return fmt.Errorf("live config restore guard is nil")
	}
	if pending == nil || pending.member == nil {
		return fmt.Errorf("a pending generation member is required")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return err
	}
	member := pending.member
	if _, err := g.loadActiveGenerationMember(ctx, member); err != nil {
		return err
	}
	_, encoded, err := newMemberRevert(memberDeferralFormat, StoreMemberGeneration, member.memberID, member.sourceDigest)
	if err != nil {
		return err
	}
	if err := publishImmutableStoreRecord(filepath.Join(g.transactions, member.memberID), memberDeferredName, encoded, g.boundary); err != nil {
		return fmt.Errorf("publish deferral record: %w", err)
	}
	return nil
}
