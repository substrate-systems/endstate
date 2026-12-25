// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// StoreMemberKind distinguishes an engine-owned generation transaction from
// a registered legacy journal in one restore run.
type StoreMemberKind string

const (
	StoreMemberGeneration StoreMemberKind = "generation"
	StoreMemberLegacy     StoreMemberKind = "legacy"
)

// ErrStoreMemberReverted reports that a generation member has already been
// durably consumed and must not mutate its targets again.
var ErrStoreMemberReverted = errors.New("config restore store member already reverted")

// StoreMember is an opaque, read-only capability returned by ActiveStoreRuns.
type StoreMember struct {
	kind         StoreMemberKind
	ordinal      uint64
	captureID    string
	legacyPath   string
	storeRoot    string
	restoreRun   string
	memberID     string
	sourceDigest string
	// unregistered holds the journal that a preview shows of a restore that stopped early.
	unregistered *openRun
}

func (m *StoreMember) Kind() StoreMemberKind {
	if m == nil {
		return ""
	}
	return m.kind
}
func (m *StoreMember) Ordinal() uint64 {
	if m == nil {
		return 0
	}
	return m.ordinal
}
func (m *StoreMember) CaptureID() string {
	if m == nil {
		return ""
	}
	return m.captureID
}
func (m *StoreMember) LegacyJournalPath() string {
	if m == nil {
		return ""
	}
	return m.legacyPath
}

// StoreRun groups active members produced beneath one BeginLive restore run.
type StoreRun struct {
	id      string
	runID   string
	started time.Time
	members []*StoreMember
}

func (r *StoreRun) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
func (r *StoreRun) RunID() string {
	if r == nil {
		return ""
	}
	return r.runID
}
func (r *StoreRun) StartedAt() time.Time {
	if r == nil {
		return time.Time{}
	}
	return r.started
}
func (r *StoreRun) Members() []*StoreMember {
	if r == nil {
		return nil
	}
	result := make([]*StoreMember, len(r.members))
	for index, member := range r.members {
		clone := *member
		result[index] = &clone
	}
	return result
}

// GenerationRevertAction reports one concrete action restored to its prior
// state. Actions are ordered exactly as the reverse execution occurred.
type GenerationRevertAction struct {
	Index      int
	Kind       ActionKind
	Target     string
	BackupUsed bool
	KeptParent string
	// Kept says that the desktop value changed after the restore, so it stays.
	Kept bool
	// DesktopTarget is the setting of a desktop value, else nil.
	DesktopTarget *desktopsettings.Target
	// Unchanged says that the target had its earlier state before this revert, for
	// example because an earlier try changed it back.
	Unchanged bool
}

// GenerationRevertResult reports the concrete actions restored for one member.
type GenerationRevertResult struct {
	ActionCount int
	Actions     []GenerationRevertAction
}

// RegisterLegacyJournal binds an existing legacy journal to the current
// restore run at the next mutation ordinal.
func (g *Guard) RegisterLegacyJournal(path string) (*StoreMember, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return nil, err
	}
	return g.registerLegacyJournalLocked(path, &openRun{
		restoreRunID: g.restoreRunID, runID: g.runID, started: g.runStartedAt, ordinal: g.nextOrdinal,
	})
}

// registerLegacyJournalLocked binds the journal at path to the identity and ordinal of run.
func (g *Guard) registerLegacyJournalLocked(path string, run *openRun) (*StoreMember, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, fmt.Errorf("legacy journal path must be a clean absolute path")
	}
	if err := validateBoundaryHostIO(g.boundary, path); err != nil {
		return nil, err
	}
	if err := rejectExistingTargetLinks(path); err != nil {
		return nil, fmt.Errorf("validate legacy journal path: %w", err)
	}
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return nil, fmt.Errorf("read legacy journal: %w", err)
	}
	journalHash := sha256.Sum256(data)
	journalDigest := hex.EncodeToString(journalHash[:])
	if existing, err := g.findLegacyJournalLocked(path, journalDigest); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	memberID, err := newOpaqueStoreID()
	if err != nil {
		return nil, fmt.Errorf("create legacy member identity: %w", err)
	}
	journalIdentity, err := projectFilesystemIdentity(g.boundary, path)
	if err != nil {
		return nil, fmt.Errorf("project legacy journal identity: %w", err)
	}
	disk, encoded, err := newLegacyMember(
		memberID, run.restoreRunID, run.runID, run.started, run.ordinal, journalIdentity, journalDigest,
	)
	if err != nil {
		return nil, err
	}
	if err := publishImmutableStoreRecord(g.legacyMembers, memberID+".json", encoded, g.boundary); err != nil {
		return nil, fmt.Errorf("publish legacy member: %w", err)
	}
	if run.restoreRunID == g.restoreRunID {
		g.nextOrdinal = max(g.nextOrdinal, run.ordinal+1)
	}
	return legacyHandle(g.storeRoot, disk), nil
}

// LegacyMemberRevertRoot returns the stable engine-owned work directory for a
// registered legacy journal. Repeated calls return the same directory; a
// consumed member returns ErrStoreMemberReverted and cannot be replayed.
func (g *Guard) LegacyMemberRevertRoot(ctx context.Context, member *StoreMember) (string, error) {
	root, _, err := g.PrepareLegacyMemberRevert(ctx, member)
	return root, err
}

// PrepareLegacyMemberRevert returns a stable engine-owned work directory and
// the exact registered journal bytes whose digest was verified under the live
// restore lease. Callers execute only these pinned bytes, never an earlier or
// later read of the mutable journal path.
func (g *Guard) PrepareLegacyMemberRevert(ctx context.Context, member *StoreMember) (string, []byte, error) {
	if g == nil {
		return "", nil, fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return "", nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return "", nil, err
	}
	disk, journalData, err := g.pinnedLegacyJournalLocked(member)
	if err != nil {
		return "", nil, err
	}
	root := filepath.Join(g.legacyRevertWork, disk.MemberID)
	if err := validateBoundaryHostIO(g.boundary, root); err != nil {
		return "", nil, err
	}
	if err := rejectExistingTargetLinks(root); err != nil {
		return "", nil, err
	}
	created := false
	if err := os.Mkdir(root, 0o700); err == nil {
		created = true
	} else if !os.IsExist(err) {
		return "", nil, fmt.Errorf("create legacy revert work directory: %w", err)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || isLinkOrReparse(info) {
		return "", nil, fmt.Errorf("legacy revert work path is not a safe directory")
	}
	if err := syncDurableDirectory(root); err != nil {
		return "", nil, fmt.Errorf("sync legacy revert work directory: %w", err)
	}
	if created {
		if err := syncDurableDirectory(g.legacyRevertWork); err != nil {
			return "", nil, fmt.Errorf("sync legacy revert work parent: %w", err)
		}
	}
	return root, append([]byte(nil), journalData...), nil
}

// pinnedLegacyJournalLocked loads a registered legacy member and the exact
// journal bytes whose digest was recorded at registration. It returns
// ErrStoreMemberReverted for a consumed member and writes nothing.
func (g *Guard) pinnedLegacyJournalLocked(member *StoreMember) (legacyMemberDisk, []byte, error) {
	disk, err := g.loadLegacyMember(member)
	if err != nil {
		return legacyMemberDisk{}, nil, err
	}
	revertPath := filepath.Join(g.legacyReverts, disk.MemberID+".json")
	if reverted, err := memberReverted(revertPath, StoreMemberLegacy, disk.MemberID, disk.MemberDigest, g.boundary); err != nil {
		return legacyMemberDisk{}, nil, err
	} else if reverted {
		return legacyMemberDisk{}, nil, ErrStoreMemberReverted
	}
	journalPath, err := resolveLegacyJournalIdentity(disk.JournalPath, g.boundary)
	if err != nil {
		return legacyMemberDisk{}, nil, err
	}
	journalData, _, err := safepath.ReadRegularFile(journalPath)
	if err != nil {
		return legacyMemberDisk{}, nil, fmt.Errorf("read registered legacy journal: %w", err)
	}
	journalHash := sha256.Sum256(journalData)
	if hex.EncodeToString(journalHash[:]) != disk.JournalDigest {
		return legacyMemberDisk{}, nil, fmt.Errorf("registered legacy journal changed")
	}
	return disk, journalData, nil
}

// PreviewLegacyMemberRevert returns the pinned journal bytes of a registered
// legacy member without creating its revert work directory or any record.
func (g *Guard) PreviewLegacyMemberRevert(ctx context.Context, member *StoreMember) ([]byte, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireReadLeaseLocked(); err != nil {
		return nil, err
	}
	if member != nil && member.unregistered != nil {
		return slices.Clone(member.unregistered.journalData), nil
	}
	_, journalData, err := g.pinnedLegacyJournalLocked(member)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), journalData...), nil
}

// LegacyJournalConsumed reports whether the exact current bytes at path are
// already bound to a durably consumed legacy member. It never registers new
// history and is used to exclude completed standalone journals from ordering.
func (g *Guard) LegacyJournalConsumed(ctx context.Context, path string) (bool, error) {
	if g == nil {
		return false, fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return false, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireReadLeaseLocked(); err != nil {
		return false, err
	}
	if g.storeAbsent {
		return false, nil
	}
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false, fmt.Errorf("legacy journal path must be a clean absolute path")
	}
	if err := validateBoundaryHostIO(g.boundary, path); err != nil {
		return false, err
	}
	if err := rejectExistingTargetLinks(path); err != nil {
		return false, fmt.Errorf("validate legacy journal path: %w", err)
	}
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return false, fmt.Errorf("read legacy journal: %w", err)
	}
	digest := sha256.Sum256(data)
	member, err := g.findLegacyJournalLocked(path, hex.EncodeToString(digest[:]))
	if err != nil || member == nil {
		return false, err
	}
	return memberReverted(
		filepath.Join(g.legacyReverts, member.memberID+".json"), StoreMemberLegacy,
		member.memberID, member.sourceDigest, g.boundary,
	)
}

func (g *Guard) findLegacyJournalLocked(journalPath, journalDigest string) (*StoreMember, error) {
	journalIdentity, err := projectFilesystemIdentity(g.boundary, journalPath)
	if err != nil {
		return nil, err
	}
	if err := validateBoundaryHostIO(g.boundary, g.legacyMembers); err != nil {
		return nil, err
	}
	if err := g.reconcileLegacyMemberTemps(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(g.legacyMembers)
	if err != nil {
		return nil, fmt.Errorf("read registered legacy member store: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(g.legacyMembers, entry.Name())
		if err := validateBoundaryHostIO(g.boundary, path); err != nil {
			return nil, err
		}
		data, _, err := safepath.ReadRegularFile(path)
		if err != nil {
			return nil, err
		}
		disk, _, err := decodeLegacyMember(data)
		if err != nil {
			return nil, err
		}
		if disk.JournalPath == journalIdentity && disk.JournalDigest == journalDigest {
			return legacyHandle(g.storeRoot, disk), nil
		}
	}
	return nil, nil
}

// ActiveStoreRuns returns newest-first runs whose members have not been
// reverted. Members within each run are ordered by ascending mutation ordinal.
func (g *Guard) ActiveStoreRuns(ctx context.Context) ([]*StoreRun, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return nil, err
	}
	ctx = withHostBoundary(ctx, g.boundary)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireReadLeaseLocked(); err != nil {
		return nil, err
	}
	if g.storeAbsent {
		return []*StoreRun{}, nil
	}
	return g.activeStoreRunsLocked(ctx)
}

// RevertGenerationMember restores one committed generation transaction to its
// exact prior state and only then publishes its immutable consumption record.
// Before an action replaces or deletes the current target, replaced keeps a
// copy of it; the revert refuses to run without one.
//
// When a desktop value cannot be undone, the error is a *PendingRevert. The
// result then lists the actions that were undone, no consumption record exists, and
// a later revert finishes the member: an action already at its prior state is done.
func (g *Guard) RevertGenerationMember(
	ctx context.Context,
	member *StoreMember,
	replaced *restore.RevertBackup,
) (*GenerationRevertResult, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	if replaced == nil {
		return nil, fmt.Errorf("a revert backup is required")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return nil, err
	}
	ctx = g.undoContext(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return nil, err
	}
	plan, err := g.generationRevertPlanLocked(ctx, member, nil)
	if err != nil {
		return nil, err
	}
	if err := g.markRevertStarted(member.memberID); err != nil {
		return nil, fmt.Errorf("record the start of the revert: %w", err)
	}
	ctx = withTransactionID(ctx, member.memberID)
	untouched := plan.targetsAtPrior(ctx, g.registry)
	undone := g.undoActions(context.WithoutCancel(ctx), plan, replaced)
	for index := range undone.actions {
		undone.actions[index].Unchanged = untouched[undone.actions[index].Target]
	}
	result := &GenerationRevertResult{Actions: undone.actions}
	if len(undone.failures) > 0 {
		return result, errors.Join(append(undone.failures, undone.refusals...)...)
	}
	if len(undone.refusals) > 0 {
		// Only desktop values are left, so a file that differs later is somebody's edit.
		g.removeRevertMark(member.memberID)
		return result, newPendingRevert(plan, undone.refused, errors.Join(undone.refusals...))
	}
	_, encoded, err := newMemberRevert(StoreMemberGeneration, member.memberID, member.sourceDigest)
	if err != nil {
		return result, err
	}
	root := filepath.Join(g.transactions, member.memberID)
	if err := publishImmutableStoreRecord(root, "reverted.json", encoded, g.boundary); err != nil {
		return result, fmt.Errorf("publish generation revert record: %w", err)
	}
	g.removeRevertMark(member.memberID)
	result.ActionCount = len(result.Actions)
	return result, nil
}

func (g *Guard) startedRevertsFolder() string {
	return filepath.Join(filepath.Dir(g.storeRoot), "reverting")
}

// markRevertStarted returns after the mark is on the disk. A revert that stops halfway through a
// folder leaves a state that looks like an edit, and the mark lets the next one replace it. The
// folder of the marks is beside the store, because an older engine refuses an unknown file in it.
func (g *Guard) markRevertStarted(transactionID string) error {
	folder := g.startedRevertsFolder()
	if err := ensureStoreDirectory(g.boundary, folder); err != nil {
		return err
	}
	path := filepath.Join(folder, transactionID)
	if err := validateBoundaryHostIO(g.boundary, path); err != nil {
		return err
	}
	if err := rejectExistingTargetLinks(path); err != nil {
		return err
	}
	mark, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := mark.Close(); err != nil {
		return err
	}
	// A mark or a folder that is there already can be of a command that stopped before its sync.
	for _, sync := range []func() error{
		func() error { return syncDurableFile(path) },
		func() error { return syncDurableDirectory(folder) },
		func() error { return syncDurableDirectory(filepath.Dir(folder)) },
	} {
		if err := sync(); err != nil {
			return err
		}
	}
	checkpoint.Reached("recorded", path)
	return nil
}

func (g *Guard) revertStarted(transactionID string) (bool, error) {
	mark := filepath.Join(g.startedRevertsFolder(), transactionID)
	if err := validateBoundaryHostIO(g.boundary, mark); err != nil {
		return false, err
	}
	info, err := os.Lstat(mark)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil && info.Mode().IsRegular(), err
}

// removeRevertMark is not synced: a mark that comes back makes a revert keep a copy and replace,
// where it would refuse.
func (g *Guard) removeRevertMark(transactionID string) {
	_ = os.Remove(filepath.Join(g.startedRevertsFolder(), transactionID))
}

// undoContext carries the host boundary and the backend that undoes desktop values.
func (g *Guard) undoContext(ctx context.Context) context.Context {
	return desktopsettings.WithBackend(withHostBoundary(ctx, g.boundary), desktopsettings.Undo(g.desktop))
}

// generationRevertPlan is what a revert of one generation member will do.
// keptParents holds, per action, the restore-created parent that it leaves in place,
// and kept the desktop values that it leaves because something changed them. left holds the
// other targets that a recovery leaves, and is nil for a revert. replaceAny says
// that an earlier revert of the member stopped: a state that nothing proves can be its work.
type generationRevertPlan struct {
	semanticActions, actions []JournalAction
	keptParents              []string
	kept, left               map[int]bool
	replaceAny               bool
	lineage                  JournalLineage
}

func (g *Guard) newGenerationRevertPlan(intent *JournalIntent) (*generationRevertPlan, error) {
	plan := &generationRevertPlan{semanticActions: intent.Actions(), lineage: intent.Lineage(), kept: make(map[int]bool)}
	var err error
	plan.actions, err = resolveJournalActionsForHostIO(plan.semanticActions, g.boundary)
	for index, action := range plan.actions {
		// A value that the recovery in this command kept is somebody's choice, also when an older
		// restore wrote the same one.
		plan.kept[index] = action.DesktopTarget != nil && slices.ContainsFunc(g.recovered, func(done GenerationRevertAction) bool {
			return done.Kept && done.DesktopTarget != nil && done.DesktopTarget.Identity() == action.DesktopTarget.Identity()
		})
	}
	return plan, err
}

func (p *generationRevertPlan) holdsDesktopValue() bool {
	return slices.ContainsFunc(p.actions, func(action JournalAction) bool { return action.Kind == ActionDesktopValue })
}

// keepsValue reports that err means a desktop value that something changed after the
// restore. An undo leaves it and goes on, while an edited file refuses the undo.
func (p *generationRevertPlan) keepsValue(index int, err error) bool {
	return p.actions[index].Kind == ActionDesktopValue && errors.Is(err, ErrTargetChangedSinceRestore)
}

// named adds the step and the target, with the desktop that owns it.
func (p *generationRevertPlan) named(step string, index int, err error) error {
	if errors.Is(err, ErrTargetChangedSinceRestore) || errors.Is(err, errTargetNotComparable) {
		changed := &ChangedTargetError{Target: generationActionTarget(p.semanticActions[index]), Err: err}
		if prior := p.semanticActions[index].Prior; prior.Kind != StateAbsent {
			changed.Copy = prior.BackupPath
		}
		err = changed
	} else {
		undo := &UndoError{Target: generationActionTarget(p.semanticActions[index]), Err: err}
		if target := p.actions[index].DesktopTarget; target != nil {
			undo.Desktop = desktopsettings.DesktopName(target.Backend())
		}
		err = undo
	}
	return fmt.Errorf("%s action[%d]: %w", step, index, err)
}

// undoneActions is what undoActions came to. refused holds the indexes of the actions
// that stay; actions lists the others.
type undoneActions struct {
	actions            []GenerationRevertAction
	refused            map[int]bool
	refusals, failures []error
}

// undoActions puts every action back to its prior state, the last one first, and
// verifies the result. replaced, when set, keeps a copy of what an action replaces.
// Every failure of a desktop value is a refusal, whatever its kind: a desktop fails for
// reasons of its own, so its setting waits and nothing else does.
func (g *Guard) undoActions(ctx context.Context, plan *generationRevertPlan, replaced *restore.RevertBackup) undoneActions {
	undone := undoneActions{actions: make([]GenerationRevertAction, 0, len(plan.actions)), refused: make(map[int]bool)}
	failed := func(index int, step string, err error) {
		err = plan.named(step, index, err)
		undone.refused[index] = true
		if plan.actions[index].Kind == ActionDesktopValue {
			undone.refusals = append(undone.refusals, err)
			return
		}
		undone.failures = append(undone.failures, err)
	}
	for index := len(plan.actions) - 1; index >= 0; index-- {
		action := plan.actions[index]
		if plan.kept[index] {
			undone.actions = append(undone.actions, plan.undoneAction(index, "", true))
			continue
		}
		forget := func() {}
		if replaced != nil {
			var err error
			if forget, err = keepReplacedGenerationState(ctx, action, replaced, g.registry, plan.replaceAny); err != nil {
				failed(index, "back up before revert", err)
				continue
			}
		}
		keptParent, err := rollbackTransactionAction(ctx, action, g.registry, plan.replaceAny)
		plan.kept[index] = err != nil && plan.keepsValue(index, err)
		if plan.leaves(index, err) {
			continue
		}
		if err != nil && !plan.kept[index] {
			// A retry of a write that keeps failing must not leave a folder each time.
			if action.Kind == ActionDesktopValue {
				if class, readErr := classifyDesktopState(ctx, action); readErr == nil && class == rollbackStateDesired {
					forget()
				}
			}
			failed(index, "revert", err)
			continue
		}
		undone.actions = append(undone.actions, plan.undoneAction(index, keptParent, plan.kept[index]))
	}
	for index, action := range plan.actions {
		if undone.refused[index] || plan.kept[index] || plan.left[index] {
			continue
		}
		if err := verifyRolledBackActionState(ctx, action, g.registry); err != nil {
			failed(index, "verify complete generation revert", err)
		}
	}
	undone.actions = slices.DeleteFunc(undone.actions, func(done GenerationRevertAction) bool { return undone.refused[done.Index] })
	return undone
}

func (p *generationRevertPlan) undoneAction(index int, keptParent string, kept bool) GenerationRevertAction {
	action := p.actions[index]
	return GenerationRevertAction{
		Index: action.Index, Kind: action.Kind, Target: generationActionTarget(p.semanticActions[index]),
		BackupUsed: action.Prior.Kind != StateAbsent, KeptParent: keptParent, Kept: kept,
		DesktopTarget: action.DesktopTarget,
	}
}

// generationRevertPlanLocked loads a committed generation member and checks
// that every action can be rolled back from its current state. It writes
// nothing, so a revert and a revert preview share it. walk holds what the
// members before this one remove and leave pending; the plan adds what this member
// removes. A nil walk starts from nothing, as a live revert does, because it has
// removed the earlier members' paths for real by then. A member that cannot be
// undone now, though no target of it was edited, gives a *PendingRevert and adds
// nothing to the walk.
func (g *Guard) generationRevertPlanLocked(ctx context.Context, member *StoreMember, walk *RevertWalk) (*generationRevertPlan, error) {
	intent, err := g.loadActiveGenerationMember(ctx, member)
	if err != nil {
		return nil, err
	}
	plan, err := g.newGenerationRevertPlan(intent)
	if err != nil {
		return nil, err
	}
	if plan.replaceAny, err = g.revertStarted(member.memberID); err != nil {
		return nil, err
	}
	ctx = withTransactionID(ctx, member.memberID)
	if !g.preview {
		g.removeTransactionTemporaries(ctx, plan)
	}
	if walk == nil {
		walk = g.NewRevertWalk(nil)
	}
	if walk.holds(actionClaims(plan.actions)) {
		return nil, newPendingRevert(plan, nil, ErrNewerRevertPending)
	}
	paths := maps.Clone(walk.paths)
	refusal, err := plan.preflight(ctx, g.registry, paths)
	if err != nil {
		return nil, err
	}
	if refusal != nil {
		return nil, newPendingRevert(plan, nil, refusal)
	}
	walk.paths = paths
	return plan, nil
}

// PreviewGenerationMemberRevert lists the actions RevertGenerationMember would
// roll back, in the same order, and changes no target and no store record. A
// member that the live revert would leave pending gives the same *PendingRevert.
// walk carries what the members previewed before this one remove, and
// takes this member's removals for the next; nil previews the member alone.
func (g *Guard) PreviewGenerationMemberRevert(ctx context.Context, member *StoreMember, walk *RevertWalk) (*GenerationRevertResult, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return nil, err
	}
	ctx = g.undoContext(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireReadLeaseLocked(); err != nil {
		return nil, err
	}
	plan, err := g.generationRevertPlanLocked(ctx, member, walk)
	if err != nil {
		return nil, err
	}
	result := &GenerationRevertResult{Actions: make([]GenerationRevertAction, 0, len(plan.actions))}
	for index := len(plan.actions) - 1; index >= 0; index-- {
		result.Actions = append(result.Actions, plan.undoneAction(index, plan.keptParents[index], plan.kept[index]))
	}
	result.ActionCount = len(result.Actions)
	return result, nil
}

// MarkLegacyMemberReverted durably consumes a registered legacy member after
// the command layer has successfully reverted its verified journal.
func (g *Guard) MarkLegacyMemberReverted(ctx context.Context, member *StoreMember) error {
	if g == nil {
		return fmt.Errorf("live config restore guard is nil")
	}
	if err := checkSnapshotContext(ctx); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return err
	}
	disk, err := g.loadLegacyMember(member)
	if err != nil {
		return err
	}
	revertPath := filepath.Join(g.legacyReverts, disk.MemberID+".json")
	if reverted, err := memberReverted(revertPath, StoreMemberLegacy, disk.MemberID, disk.MemberDigest, g.boundary); err != nil {
		return err
	} else if reverted {
		return g.retireLegacyMemberRevertWork(ctx, disk.MemberID)
	}
	journalPath, err := resolveLegacyJournalIdentity(disk.JournalPath, g.boundary)
	if err != nil {
		return err
	}
	journalData, _, err := safepath.ReadRegularFile(journalPath)
	if err != nil {
		return fmt.Errorf("read registered legacy journal: %w", err)
	}
	journalHash := sha256.Sum256(journalData)
	if hex.EncodeToString(journalHash[:]) != disk.JournalDigest {
		return fmt.Errorf("registered legacy journal changed")
	}
	_, encoded, err := newMemberRevert(StoreMemberLegacy, disk.MemberID, disk.MemberDigest)
	if err != nil {
		return err
	}
	if err := publishImmutableStoreRecord(g.legacyReverts, disk.MemberID+".json", encoded, g.boundary); err != nil {
		return fmt.Errorf("publish legacy revert record: %w", err)
	}
	return g.retireLegacyMemberRevertWork(ctx, disk.MemberID)
}

func (g *Guard) retireLegacyMemberRevertWork(ctx context.Context, memberID string) error {
	if !isOpaqueStoreID(memberID) {
		return fmt.Errorf("legacy member ID is invalid")
	}
	ctx = withHostBoundary(ctx, g.boundary)
	root := filepath.Join(g.legacyRevertWork, memberID)
	if err := validateHostIO(ctx, root); err != nil {
		return err
	}
	if err := removeSafeTransactionPath(context.WithoutCancel(ctx), root); err != nil {
		return fmt.Errorf("retire legacy revert work: %w", err)
	}
	return nil
}

func (g *Guard) requireLeaseLocked() error {
	if g.closed || g.lock == nil || !g.lock.Locked() {
		return fmt.Errorf("live config restore guard is closed")
	}
	return nil
}

// requireReadLeaseLocked accepts the exclusive live lease or a preview guard's
// shared lease, so read-only methods serve both. A preview guard with no lock
// file has no store to protect; every mutating method still needs the
// exclusive lease and refuses it.
func (g *Guard) requireReadLeaseLocked() error {
	if g.closed {
		return fmt.Errorf("live config restore guard is closed")
	}
	if g.preview && g.lock == nil {
		return nil
	}
	if g.lock == nil || !(g.lock.Locked() || g.lock.RLocked()) {
		return fmt.Errorf("live config restore guard is closed")
	}
	return nil
}

func legacyHandle(storeRoot string, disk legacyMemberDisk) *StoreMember {
	return &StoreMember{
		kind: StoreMemberLegacy, ordinal: disk.MutationOrdinal, legacyPath: disk.JournalPath,
		storeRoot: storeRoot, restoreRun: disk.RestoreRunID, memberID: disk.MemberID, sourceDigest: disk.MemberDigest,
	}
}

func publishImmutableStoreRecord(directory, name string, data []byte, boundary HostBoundary) error {
	publishErr := publishStoreRecordWithBoundary(directory, name, data, boundary)
	if publishErr == nil {
		return nil
	}
	path := filepath.Join(directory, name)
	if err := validateBoundaryHostIO(boundary, path); err != nil {
		return errors.Join(publishErr, err)
	}
	existing, _, readErr := safepath.ReadRegularFile(path)
	if readErr != nil || !bytes.Equal(existing, data) {
		return errors.Join(publishErr, readErr)
	}
	if syncErr := syncDurableFile(path); syncErr != nil {
		return errors.Join(publishErr, syncErr)
	}
	if syncErr := syncDurableDirectory(directory); syncErr != nil {
		return errors.Join(publishErr, syncErr)
	}
	if err := validateBoundaryHostIO(boundary, path); err != nil {
		return errors.Join(publishErr, err)
	}
	existing, _, readErr = safepath.ReadRegularFile(path)
	if readErr != nil || !bytes.Equal(existing, data) {
		return errors.Join(publishErr, readErr, fmt.Errorf("published store record changed during reconciliation"))
	}
	return nil
}

func (g *Guard) activeStoreRunsLocked(ctx context.Context) ([]*StoreRun, error) {
	ctx = withHostBoundary(ctx, g.boundary)
	runs := make(map[string]*StoreRun)
	ordinals := make(map[string]string)
	add := func(restoreRunID, runID string, started time.Time, member *StoreMember) error {
		run := runs[restoreRunID]
		if run == nil {
			run = &StoreRun{id: restoreRunID, runID: runID, started: started, members: []*StoreMember{}}
			runs[restoreRunID] = run
		} else if run.runID != runID || !run.started.Equal(started) {
			return fmt.Errorf("restore run %q has conflicting identity metadata", restoreRunID)
		}
		ordinalKey := fmt.Sprintf("%s/%020d", restoreRunID, member.ordinal)
		if existing, ok := ordinals[ordinalKey]; ok {
			return fmt.Errorf("restore run ordinal duplicates member %q", existing)
		}
		ordinals[ordinalKey] = member.memberID
		run.members = append(run.members, member)
		return nil
	}

	if err := validateHostIO(ctx, g.transactions); err != nil {
		return nil, err
	}
	transactionEntries, err := os.ReadDir(g.transactions)
	if err != nil {
		return nil, fmt.Errorf("read generation transaction store: %w", err)
	}
	for _, entry := range transactionEntries {
		if err := checkSnapshotContext(ctx); err != nil {
			return nil, err
		}
		if !entry.IsDir() || !isOpaqueStoreID(entry.Name()) {
			return nil, fmt.Errorf("unexpected generation transaction entry %q", entry.Name())
		}
		root := filepath.Join(g.transactions, entry.Name())
		if err := validateHostIO(ctx, root); err != nil {
			return nil, err
		}
		intentPath := filepath.Join(root, "journal", "intent.json")
		if err := validateHostIO(ctx, intentPath); err != nil {
			return nil, err
		}
		if _, err := os.Lstat(intentPath); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		descriptor, started, err := readStoredTransactionDescriptorWithBoundary(root, g.boundary)
		if err != nil {
			return nil, fmt.Errorf("read transaction %q descriptor: %w", entry.Name(), err)
		}
		intent, err := readJournalIntentMetadataFileWithBoundary(ctx, root, intentPath, g.boundary)
		if err != nil {
			return nil, fmt.Errorf("read transaction %q intent: %w", entry.Name(), err)
		}
		lineage := intent.Lineage()
		if descriptor.RunID != lineage.RunID || descriptor.CaptureID != lineage.CaptureID {
			return nil, fmt.Errorf("transaction %q descriptor differs from journal lineage", entry.Name())
		}
		terminalPath := journalMarkerPath(filepath.Join(root, "journal"), JournalCommitted, intent.Digest())
		terminal, err := readJournalMarkerFile(root, terminalPath, intent)
		if errors.Is(err, os.ErrNotExist) {
			// An intent with no terminal marker is an interrupted restore. A live
			// command has undone it or set it aside. A preview, which must not undo it,
			// sets aside the same ones and reports any other by name, so a client can
			// tell it apart from an unreadable store.
			if aside, asideErr := g.asideInStore(ctx, root, descriptor.TransactionID); asideErr != nil {
				return nil, &RecoveryError{TransactionID: descriptor.TransactionID, Err: asideErr}
			} else if aside {
				continue
			}
			return nil, &RecoveryError{TransactionID: descriptor.TransactionID, Err: err}
		}
		if err != nil {
			return nil, fmt.Errorf("read transaction %q terminal: %w", entry.Name(), err)
		}
		if terminal.State() == JournalRolledBack {
			continue
		}
		if terminal.State() != JournalCommitted {
			return nil, fmt.Errorf("transaction %q has unsupported terminal state %q", entry.Name(), terminal.State())
		}
		reverted, err := memberReverted(
			filepath.Join(root, "reverted.json"), StoreMemberGeneration, descriptor.TransactionID, terminal.Digest(),
			g.boundary,
		)
		if err != nil {
			return nil, fmt.Errorf("read transaction %q revert record: %w", entry.Name(), err)
		}
		if reverted {
			continue
		}
		member := &StoreMember{
			kind: StoreMemberGeneration, ordinal: descriptor.MutationOrdinal, captureID: descriptor.CaptureID,
			storeRoot: g.storeRoot, restoreRun: descriptor.RestoreRunID,
			memberID: descriptor.TransactionID, sourceDigest: terminal.Digest(),
		}
		if err := add(descriptor.RestoreRunID, descriptor.RunID, started, member); err != nil {
			return nil, err
		}
	}

	if err := validateHostIO(ctx, g.legacyMembers); err != nil {
		return nil, err
	}
	if err := g.reconcileLegacyMemberTemps(); err != nil {
		return nil, err
	}
	legacyEntries, err := os.ReadDir(g.legacyMembers)
	if err != nil {
		return nil, fmt.Errorf("read registered legacy member store: %w", err)
	}
	for _, entry := range legacyEntries {
		if err := checkSnapshotContext(ctx); err != nil {
			return nil, err
		}
		name := entry.Name()
		if g.preview && isStorePublicationTemp(name) {
			// A preview leaves the interrupted publication's temp for a live command.
			continue
		}
		memberID := name
		if filepath.Ext(name) == ".json" {
			memberID = name[:len(name)-len(".json")]
		}
		if entry.IsDir() || !isOpaqueStoreID(memberID) || name != memberID+".json" {
			return nil, fmt.Errorf("unexpected registered legacy entry %q", name)
		}
		path := filepath.Join(g.legacyMembers, name)
		if err := validateHostIO(ctx, path); err != nil {
			return nil, err
		}
		data, _, err := safepath.ReadRegularFile(path)
		if err != nil {
			return nil, err
		}
		disk, started, err := decodeLegacyMember(data)
		if err != nil {
			return nil, fmt.Errorf("read registered legacy member %q: %w", memberID, err)
		}
		if disk.MemberID != memberID {
			return nil, fmt.Errorf("registered legacy member %q path identity differs", memberID)
		}
		reverted, err := memberReverted(
			filepath.Join(g.legacyReverts, memberID+".json"), StoreMemberLegacy, memberID, disk.MemberDigest,
			g.boundary,
		)
		if err != nil {
			return nil, fmt.Errorf("read registered legacy revert %q: %w", memberID, err)
		}
		if reverted {
			continue
		}
		journalPath, err := resolveLegacyJournalIdentity(disk.JournalPath, g.boundary)
		if err != nil {
			return nil, err
		}
		journalData, _, err := safepath.ReadRegularFile(journalPath)
		if err != nil {
			return nil, fmt.Errorf("read registered legacy journal %q: %w", disk.JournalPath, err)
		}
		journalHash := sha256.Sum256(journalData)
		if hex.EncodeToString(journalHash[:]) != disk.JournalDigest {
			return nil, fmt.Errorf("registered legacy journal %q changed", disk.JournalPath)
		}
		if err := add(disk.RestoreRunID, disk.RunID, started, legacyHandle(g.storeRoot, disk)); err != nil {
			return nil, err
		}
	}
	for _, run := range g.unregistered {
		member, err := run.member(g)
		if err != nil {
			return nil, err
		}
		if err := add(run.restoreRunID, run.runID, run.started, member); err != nil {
			return nil, err
		}
	}

	result := make([]*StoreRun, 0, len(runs))
	for _, run := range runs {
		sort.Slice(run.members, func(left, right int) bool {
			return run.members[left].ordinal < run.members[right].ordinal
		})
		result = append(result, run)
	}
	sort.Slice(result, func(left, right int) bool {
		if !result[left].started.Equal(result[right].started) {
			return result[left].started.After(result[right].started)
		}
		return result[left].id > result[right].id
	})
	return result, nil
}

func memberReverted(path string, kind StoreMemberKind, memberID, sourceDigest string, boundary HostBoundary) (bool, error) {
	if err := validateBoundaryHostIO(boundary, path); err != nil {
		return false, err
	}
	data, _, err := safepath.ReadRegularFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	disk, _, err := decodeMemberRevert(data)
	if err != nil {
		return false, err
	}
	if disk.Kind != kind || disk.MemberID != memberID || disk.SourceDigest != sourceDigest {
		return false, fmt.Errorf("member revert record identifies a different member")
	}
	return true, nil
}

// reconcileLegacyMemberTemps removes crash-residue publication temps for a live
// guard. A preview guard only reads: two previews share the store, so a removal
// would race, and the preview contract is that it writes nothing.
func (g *Guard) reconcileLegacyMemberTemps() error {
	if g.preview {
		return nil
	}
	if err := reconcileStorePublicationTemps(g.legacyMembers, g.boundary); err != nil {
		return fmt.Errorf("reconcile registered legacy publication temps: %w", err)
	}
	return nil
}

func reconcileStorePublicationTemps(directory string, boundary HostBoundary) error {
	if err := validateBoundaryHostIO(boundary, directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	removed := false
	for _, entry := range entries {
		if !isStorePublicationTemp(entry.Name()) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		if err := validateBoundaryHostIO(boundary, path); err != nil {
			return err
		}
		if err := rejectExistingTargetLinks(path); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || isLinkOrReparse(info) {
			return fmt.Errorf("store publication temp %q is not a safe regular file", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		removed = true
	}
	if removed {
		return syncDurableDirectory(directory)
	}
	return nil
}

func isStorePublicationTemp(name string) bool {
	const prefix = ".store-record-"
	const suffix = ".tmp"
	if len(name) <= len(prefix)+len(suffix) || name[:len(prefix)] != prefix || name[len(name)-len(suffix):] != suffix {
		return false
	}
	random := name[len(prefix) : len(name)-len(suffix)]
	for _, character := range random {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func (g *Guard) loadActiveGenerationMember(ctx context.Context, member *StoreMember) (*JournalIntent, error) {
	ctx = withHostBoundary(ctx, g.boundary)
	if member == nil || member.kind != StoreMemberGeneration || member.storeRoot != g.storeRoot ||
		!isOpaqueStoreID(member.memberID) || !isOpaqueStoreID(member.restoreRun) || !isLowerHexDigest(member.sourceDigest) {
		return nil, fmt.Errorf("valid generation store member is required")
	}
	root := filepath.Join(g.transactions, member.memberID)
	if err := validateHostIO(ctx, root); err != nil {
		return nil, err
	}
	descriptor, _, err := readStoredTransactionDescriptorWithBoundary(root, g.boundary)
	if err != nil {
		return nil, err
	}
	intentPath := filepath.Join(root, "journal", "intent.json")
	metadata, err := readJournalIntentMetadataFileWithBoundary(ctx, root, intentPath, g.boundary)
	if err != nil {
		return nil, err
	}
	lineage := metadata.Lineage()
	if descriptor.RunID != lineage.RunID || descriptor.CaptureID != lineage.CaptureID ||
		descriptor.TransactionID != member.memberID || descriptor.RestoreRunID != member.restoreRun ||
		descriptor.MutationOrdinal != member.ordinal || descriptor.CaptureID != member.captureID {
		return nil, fmt.Errorf("generation member differs from its immutable transaction")
	}
	terminalPath := journalMarkerPath(filepath.Join(root, "journal"), JournalCommitted, metadata.Digest())
	terminal, err := readJournalMarkerFile(root, terminalPath, metadata)
	if err != nil {
		return nil, err
	}
	if terminal.State() != JournalCommitted || terminal.Digest() != member.sourceDigest {
		return nil, fmt.Errorf("generation member is not the expected committed transaction")
	}
	if reverted, err := memberReverted(
		filepath.Join(root, "reverted.json"), StoreMemberGeneration, member.memberID, member.sourceDigest,
		g.boundary,
	); err != nil {
		return nil, err
	} else if reverted {
		return nil, ErrStoreMemberReverted
	}
	intent, err := ReadJournalIntentWithBoundary(ctx, root, g.boundary)
	if err != nil {
		// The record itself is fine, so a copy in it is missing or changed.
		return nil, &RecoveryError{TransactionID: member.memberID, Record: root, Err: err}
	}
	return intent, nil
}

func (g *Guard) loadLegacyMember(member *StoreMember) (legacyMemberDisk, error) {
	if member == nil || member.kind != StoreMemberLegacy || member.storeRoot != g.storeRoot ||
		!isOpaqueStoreID(member.memberID) || !isOpaqueStoreID(member.restoreRun) || !isLowerHexDigest(member.sourceDigest) {
		return legacyMemberDisk{}, fmt.Errorf("valid legacy store member is required")
	}
	path := filepath.Join(g.legacyMembers, member.memberID+".json")
	if err := validateBoundaryHostIO(g.boundary, path); err != nil {
		return legacyMemberDisk{}, err
	}
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return legacyMemberDisk{}, err
	}
	disk, _, err := decodeLegacyMember(data)
	if err != nil {
		return legacyMemberDisk{}, err
	}
	if disk.MemberID != member.memberID || disk.RestoreRunID != member.restoreRun ||
		disk.MutationOrdinal != member.ordinal || disk.MemberDigest != member.sourceDigest ||
		disk.JournalPath != member.legacyPath {
		return legacyMemberDisk{}, fmt.Errorf("legacy member differs from its immutable record")
	}
	return disk, nil
}

func (g *Guard) loadLegacyMemberByID(memberID string) (legacyMemberDisk, error) {
	if !isOpaqueStoreID(memberID) {
		return legacyMemberDisk{}, fmt.Errorf("legacy member ID is invalid")
	}
	path := filepath.Join(g.legacyMembers, memberID+".json")
	if err := validateBoundaryHostIO(g.boundary, path); err != nil {
		return legacyMemberDisk{}, err
	}
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return legacyMemberDisk{}, err
	}
	disk, _, err := decodeLegacyMember(data)
	if err != nil {
		return legacyMemberDisk{}, err
	}
	if disk.MemberID != memberID {
		return legacyMemberDisk{}, fmt.Errorf("legacy member path identity differs")
	}
	return disk, nil
}

func resolveLegacyJournalIdentity(identity string, boundary HostBoundary) (string, error) {
	if boundary == nil {
		return identity, nil
	}
	resolved, err := boundary.ResolveFilesystemIdentity(identity)
	if err != nil {
		return "", fmt.Errorf("resolve legacy journal identity: %w", err)
	}
	if err := boundary.ValidateFilesystemTarget(resolved); err != nil {
		return "", fmt.Errorf("validate legacy journal identity: %w", err)
	}
	return resolved, nil
}

func generationActionTarget(action JournalAction) string {
	if action.Kind != ActionRegistrySet {
		return action.Target
	}
	return action.RegistryKey + "::" + action.RegistryValueName
}

// preflight refuses, before anything changes, every action whose target or
// restore-created parents the revert could not roll back from their current state,
// and records the parents and the desktop values that the revert will keep.
// A parent counts as empty when only entries the revert removes remain in it:
// the targets of this action and of the actions that revert before it, in this
// member and in the newer ones, and the inner parents it removes. gone holds the
// newer members' removals on entry and takes this member's on return. This is
// what a live run does, in the same order.
//
// refusal is why a desktop value cannot be undone now, for any cause. The check then
// goes on, because an edited file in the same member still refuses the revert.
func (p *generationRevertPlan) preflight(ctx context.Context, registry RegistryMutator, gone map[string]struct{}) (refusal, err error) {
	p.keptParents = make([]string, len(p.actions))
	for index := len(p.actions) - 1; index >= 0; index-- {
		action := p.actions[index]
		var err error
		if action.Kind == ActionDesktopValue {
			if p.kept[index] {
				continue
			}
			err = checkDesktopRollback(ctx, action)
			if err != nil && p.keepsValue(index, err) {
				p.kept[index] = true
				continue
			}
			if err != nil {
				refusal = errors.Join(refusal, p.named("preflight revert", index, err))
				continue
			}
		} else if action.Kind == ActionRegistrySet {
			_, err = classifyRegistryRollbackState(ctx, action, registry)
			err = acceptUnknown(err, p.replaceAny)
		} else {
			_, _, err = classifyFilesystemRollbackState(ctx, action)
			if err = acceptUnknown(err, p.replaceAny); err == nil {
				if action.Prior.Kind == StateAbsent {
					gone[canonicalFilesystemTarget(action.Target)] = struct{}{}
				}
				p.keptParents[index], err = planTransactionParentRemoval(ctx, action.MissingParents, gone)
			}
		}
		if p.leaves(index, err) {
			continue
		}
		if err != nil {
			return refusal, p.named("preflight revert", index, err)
		}
	}
	return refusal, nil
}

// targetsAtPrior names the targets that hold their prior state already.
func (p *generationRevertPlan) targetsAtPrior(ctx context.Context, registry RegistryMutator) map[string]bool {
	atPrior := make(map[string]bool)
	for index, action := range p.actions {
		var class rollbackStateClass
		var err error
		switch action.Kind {
		case ActionDesktopValue:
			class, err = classifyDesktopState(ctx, action)
		case ActionRegistrySet:
			class, err = classifyRegistryRollbackState(ctx, action, registry)
		default:
			class, _, err = classifyFilesystemRollbackState(ctx, action)
		}
		if err == nil && class == rollbackStatePrior {
			atPrior[generationActionTarget(p.semanticActions[index])] = true
		}
	}
	return atPrior
}

// keepReplacedGenerationState copies the current target into the revert backup
// when the rollback is about to replace or delete it. A target already at its
// prior state, or absent, has nothing to keep. A target that is edited or cannot be
// compared is left to the rollback, which classifies it again, refuses it and writes
// nothing, so there is nothing to keep either. A file or registry value that cannot be
// read is an error: the rollback may be able to read it, and would replace it without a
// copy. forget takes back the copy of a desktop value that the rollback did not replace
// after all.
func keepReplacedGenerationState(
	ctx context.Context,
	action JournalAction,
	replaced *restore.RevertBackup,
	registry RegistryMutator,
	replaceAny bool,
) (forget func(), err error) {
	forget = func() {}
	switch action.Kind {
	case ActionDesktopValue:
		if class, err := classifyDesktopState(ctx, action); err != nil || class == rollbackStatePrior {
			return forget, nil
		}
		if action.DesktopTarget == nil {
			return forget, fmt.Errorf("desktop action lacks its target")
		}
		current, err := readDesktopSnapshot(ctx, *action.DesktopTarget)
		if err != nil || !current.Value.Present {
			return forget, err
		}
		data, err := json.Marshal(current)
		if err != nil {
			return forget, err
		}
		return replaced.SaveRecord(action.Target, "current-desktop.json", append(data, '\n'))
	case ActionRegistrySet:
		class, err := classifyRegistryRollbackState(ctx, action, registry)
		if err = acceptUnknown(err, replaceAny); err != nil || class == rollbackStatePrior {
			return forget, unlessRefused(err)
		}
		current, err := readTransactionRegistrySnapshot(ctx, registry, action.RegistryKey, action.RegistryValueName)
		if err != nil || !current.Exists {
			return forget, err
		}
		data, err := json.Marshal(current)
		if err != nil {
			return forget, err
		}
		_, err = replaced.SaveRecord(action.RegistryKey+"\\"+action.RegistryValueName, "current-registry.json", append(data, '\n'))
		return forget, err
	default:
		class, current, err := classifyFilesystemRollbackState(ctx, action)
		if err = acceptUnknown(err, replaceAny); err != nil || class == rollbackStatePrior || current.Kind == StateAbsent {
			return forget, unlessRefused(err)
		}
		return forget, replaced.Save(action.Target)
	}
}

// unlessRefused drops an error that makes the rollback refuse the target.
func unlessRefused(err error) error {
	if errors.Is(err, ErrTargetChangedSinceRestore) || errors.Is(err, errTargetNotComparable) {
		return nil
	}
	return err
}
