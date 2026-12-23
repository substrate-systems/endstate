// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// ErrNewerRevertPending is the cause of a pending revert when a newer pending change
// holds one of the same targets: undoing the older change first would write over it.
var ErrNewerRevertPending = errors.New("a newer change of the same target is not undone yet")

// PendingRevert is a change that an undo leaves as the restore wrote it, because its
// desktop value cannot be undone now: a lock, a missing tool, a writer that fails or
// another scope than the one that was restored. Cause is a *ChangedTargetError or an
// *UndoError, unless a newer change holds this one.
// Nothing records it as undone, so a later revert finishes it.
type PendingRevert struct {
	RestoreRunID, ModuleID, ConfigSetID string
	// Interrupted says that the restore did not finish, so recovery owns the undo.
	Interrupted bool
	// FilesAlone says that an interrupted restore holds no desktop value, so every command
	// without WithHeldRecords stops at it, also a revert that skips what is pending.
	FilesAlone bool
	// Unknown says that nothing names what the restore wrote, so every target counts as
	// held. Only WithHeldRecords gives such a restore.
	Unknown bool
	// Record is the folder with the record of an interrupted restore. Without that folder
	// Endstate can no longer undo what it records, and nothing holds its targets.
	Record string
	// Targets are the targets left as they are, in the order the revert undoes them.
	Targets []string
	Cause   error

	transactionID string
	claims        []configtarget.Claim
	actions       []JournalAction
}

// Actions returns the targets that the restore wrote. Nothing else may write one while
// an interrupted restore is set aside: recovery would lose the state to put back.
func (p *PendingRevert) Actions() []Action {
	actions := make([]Action, 0, len(p.actions))
	for _, owned := range p.actions {
		action := Action{Kind: owned.Kind, Target: owned.Target, DesktopTarget: owned.DesktopTarget}
		if owned.Kind == ActionRegistrySet {
			action.RegistryValue = &RegistryValue{Key: owned.RegistryKey, ValueName: owned.RegistryValueName}
		}
		actions = append(actions, action)
	}
	return actions
}

func (p *PendingRevert) Error() string { return "the revert stays pending: " + p.Cause.Error() }
func (p *PendingRevert) Unwrap() error { return p.Cause }

// Waits reports that only a newer pending change holds this one back.
func (p *PendingRevert) Waits() bool { return errors.Is(p.Cause, ErrNewerRevertPending) }

// newPendingRevert describes what is left of a member. refused holds the action
// indexes that failed after the others were undone; nil means all.
func newPendingRevert(plan *generationRevertPlan, refused map[int]bool, cause error) *PendingRevert {
	pending := &PendingRevert{
		RestoreRunID: plan.lineage.RunID, ModuleID: plan.lineage.ModuleID, ConfigSetID: plan.lineage.ConfigSetID,
		Cause: cause, claims: actionClaims(plan.actions), actions: plan.semanticActions,
	}
	for index := len(plan.actions) - 1; index >= 0; index-- {
		if refused != nil && !refused[index] {
			continue
		}
		pending.Targets = append(pending.Targets, generationActionTarget(plan.semanticActions[index]))
	}
	return pending
}

func (g *Guard) newInterruptedRevert(transactionID string, plan *generationRevertPlan, refused map[int]bool, cause error) *PendingRevert {
	pending := newPendingRevert(plan, refused, cause)
	pending.Interrupted, pending.transactionID = true, transactionID
	pending.Record = filepath.Join(g.transactions, transactionID)
	pending.FilesAlone = !plan.holdsDesktopValue()
	return pending
}

type heldRecordsKey struct{}

// WithHeldRecords makes the recovery that a guard begins with set aside every interrupted
// restore that it cannot undo, also one of files alone and one whose record cannot be
// used, which stop any other command. It is for a command that compares each of its writes
// with what they hold. The record of a finished restore holds nothing. A damaged one of an
// interrupted restore holds the targets that it names, or is Unknown when it names none.
func WithHeldRecords(ctx context.Context) context.Context {
	return context.WithValue(ctx, heldRecordsKey{}, true)
}

func holdsRecords(ctx context.Context) bool { return ctx.Value(heldRecordsKey{}) != nil }

// setUnusableAside sets aside what an entry of the transaction store can hold, when the
// entry cannot be used because of cause.
func (g *Guard) setUnusableAside(ctx context.Context, name string, cause error) {
	root := filepath.Join(g.transactions, name)
	if !isOpaqueStoreID(name) || finishedRecord(root, g.boundary) {
		return
	}
	intentPath := filepath.Join(root, "journal", "intent.json")
	if _, err := os.Lstat(intentPath); os.IsNotExist(err) {
		return // nothing was written before the intent
	}
	var unusable *RecoveryError
	if errors.As(cause, &unusable) {
		unusable.Record = root
	}
	aside := &PendingRevert{Interrupted: true, FilesAlone: true, Unknown: true, Record: root, Cause: cause, transactionID: name}
	if intent, err := readJournalIntentMetadataFileWithBoundary(ctx, root, intentPath, g.boundary); err == nil {
		if plan, err := g.newGenerationRevertPlan(intent); err == nil {
			aside = g.newInterruptedRevert(name, plan, nil, cause)
		}
	}
	g.aside = append(g.aside, aside)
}

// finishedRecord answers whether a transaction finished, from its terminal record alone.
// That record proves itself and names the intent that it closes, so it also counts when
// the rest cannot be read.
func finishedRecord(root string, boundary HostBoundary) bool {
	journal := filepath.Join(root, "journal")
	entries, err := os.ReadDir(journal)
	if err != nil || rejectExistingTargetLinks(journal) != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		path := filepath.Join(journal, entry.Name())
		if validateBoundaryHostIO(boundary, path) != nil {
			return false
		}
		data, _, err := safepath.ReadRegularFile(path)
		if err != nil {
			return false
		}
		marker, err := decodeJournalMarker(data)
		return err == nil && path == journalMarkerPath(journal, marker.State, marker.IntentDigest) &&
			(marker.State == JournalCommitted || marker.State == JournalRolledBack)
	})
}

// asideInStore reports that recovery left this interrupted transaction as it is. A
// preview recovers nothing, so it asks the same question itself.
func (g *Guard) asideInStore(ctx context.Context, root, transactionID string) (bool, error) {
	known := slices.ContainsFunc(g.aside, func(aside *PendingRevert) bool { return aside.transactionID == transactionID })
	if known || !g.preview {
		return known, nil
	}
	ctx = g.undoContext(ctx)
	intent, err := ReadJournalIntentWithBoundary(ctx, root, g.boundary)
	if err != nil {
		return false, err
	}
	plan, err := g.newRecoveryPlan(intent)
	if err != nil {
		return false, err
	}
	aside := g.interruptedAside(withTransactionID(ctx, transactionID), transactionID, plan)
	if aside == nil {
		return false, nil
	}
	g.aside = append(g.aside, aside)
	return true, nil
}

// PreviewSetAside returns the interrupted restores that a live command would set aside
// now. It leaves out the ones that a live command would undo first.
func (g *Guard) PreviewSetAside(ctx context.Context) ([]*PendingRevert, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireReadLeaseLocked(); err != nil {
		return nil, err
	}
	if g.storeAbsent {
		return nil, nil
	}
	ctx = g.undoContext(ctx)
	pending, err := g.scanPending(ctx)
	if err != nil {
		return nil, err
	}
	g.recovered = nil
	for _, transaction := range pending {
		id := transaction.descriptor.TransactionID
		aside, err := g.asideInStore(ctx, filepath.Join(g.transactions, id), id)
		if err == nil && !aside {
			err = g.previewRecovery(ctx, transaction)
		}
		if err != nil {
			if err = (&RecoveryError{TransactionID: id, Err: err}); !g.holdsRecords {
				return nil, err
			}
			g.setUnusableAside(ctx, id, err)
		}
	}
	return g.SetAside(), nil
}

// previewRecovery adds what a live command would change back in one interrupted restore,
// as recoverOne does. It adds nothing when the undo is refused.
func (g *Guard) previewRecovery(ctx context.Context, transaction storedPendingTransaction) error {
	plan, err := g.newRecoveryPlan(transaction.intent)
	if err != nil {
		return err
	}
	ctx = withTransactionID(ctx, transaction.descriptor.TransactionID)
	if refusal, err := plan.preflight(ctx, g.registry, make(map[string]struct{})); errors.Join(refusal, err) != nil {
		return nil
	}
	untouched := plan.targetsAtPrior(ctx, g.registry)
	for index := len(plan.actions) - 1; index >= 0; index-- {
		action := plan.undoneAction(index, plan.keptParents[index], plan.kept[index])
		// The undo of a newer interrupted set comes first and gives the state that this one wrote.
		if plan.left[index] && slices.ContainsFunc(g.recovered, func(newer GenerationRevertAction) bool { return newer.Target == action.Target }) {
			delete(plan.left, index)
		}
		if !untouched[action.Target] && !plan.left[index] {
			g.recovered = append(g.recovered, action)
		}
	}
	if left, values := g.leftTargets(transaction, plan); len(plan.left) > 0 {
		stopped := StoppedRestore{RestoreRunID: left.restoreRunID, RunID: left.runID, StartedAt: left.started, LeftValues: values, Undone: len(left.entries) == 0}
		for _, record := range left.entries {
			stopped.Unfinished = append(stopped.Unfinished, record.entry.TargetPath)
		}
		g.reportStopped(stopped)
	}
	return nil
}

// SetAside returns the interrupted restores that stay as they are, because they cannot be
// undone now: the ones with a desktop value, and with WithHeldRecords all. On a preview it
// is known after ActiveStoreRuns or PreviewSetAside.
func (g *Guard) SetAside() []*PendingRevert { return slices.Clone(g.aside) }

// Recovered returns the targets of interrupted restores that recovery changed back, and
// the desktop values that it kept because something changed them after the restore. After
// PreviewSetAside it returns what a live command would change back or keep.
func (g *Guard) Recovered() []GenerationRevertAction { return slices.Clone(g.recovered) }

// KeptInRecovery returns only the desktop values that recovery kept.
func (g *Guard) KeptInRecovery() []string {
	var kept []string
	for _, action := range g.recovered {
		if action.Kept {
			kept = append(kept, action.Target)
		}
	}
	return kept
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

func (w *RevertWalk) holds(claims []configtarget.Claim) bool { return claimsOverlap(w.pending, claims) }

func claimsOverlap(left, right []configtarget.Claim) bool {
	return slices.ContainsFunc(left, func(one configtarget.Claim) bool {
		return slices.ContainsFunc(right, func(other configtarget.Claim) bool { return configtarget.ClaimsOverlap(one, other) })
	})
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
