// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// errTargetNotComparable marks a target that is a link or a special file, or that holds one or is
// behind one.
var errTargetNotComparable = errors.New("the target cannot be compared")

// A recovery leaves a file, folder or registry value whose state neither the restore nor a
// finished undo wrote. It can be somebody's edit, or the work of a recovery that was itself
// stopped, and nothing tells them apart. The target gets a record, which becomes a journal of the
// stopped run: a revert then gives the earlier state and keeps a copy of what was there.

// LeftValue is a registry value that a recovery left and that a journal cannot hold, because
// registry-set does not write the type of its earlier value. Copy is the file with that value.
type LeftValue struct{ Target, Copy string }

func (g *Guard) newRecoveryPlan(intent *JournalIntent) (*generationRevertPlan, error) {
	plan, err := g.newGenerationRevertPlan(intent)
	if err == nil {
		plan.left = make(map[int]bool)
	}
	return plan, err
}

// leaves reports that a recovery goes on without the target that err is about, and remembers it.
// Every other undo refuses such a target.
func (p *generationRevertPlan) leaves(index int, err error) bool {
	if p.left == nil || p.actions[index].Kind == ActionDesktopValue ||
		!errors.Is(err, ErrTargetChangedSinceRestore) && !errors.Is(err, errTargetNotComparable) {
		return false
	}
	p.left[index] = true
	return true
}

// leftTargets gives the records of the targets that a recovery left, and the values that cannot
// have one.
func (g *Guard) leftTargets(transaction storedPendingTransaction, plan *generationRevertPlan) (*openRun, []LeftValue) {
	descriptor := transaction.descriptor
	run := &openRun{
		id: descriptor.TransactionID, restoreRunID: descriptor.RestoreRunID, runID: descriptor.RunID,
		started: transaction.started, ordinal: descriptor.MutationOrdinal,
	}
	var values []LeftValue
	for index, action := range plan.semanticActions {
		if !plan.left[index] {
			continue
		}
		entry := restore.JournalEntry{
			TargetPath: action.Target, TargetExistedBefore: action.Prior.Kind != StateAbsent,
			BackupPath: action.Prior.BackupPath, Action: "restored", RestoreType: action.Strategy,
		}
		if action.Kind == ActionRegistrySet {
			entry.TargetPath, entry.RestoreType = action.RegistryKey+`\`+action.RegistryValueName, "registry-set"
			if copied := plan.actions[index].Prior.BackupPath; !registryCopyServesRevert(copied) {
				values = append(values, LeftValue{Target: entry.TargetPath, Copy: copied})
				continue
			}
		}
		entry.BackupCreated = entry.BackupPath != ""
		entry.BackupRequested = entry.BackupCreated
		run.entries = append(run.entries, openEntry{number: index + 1, entry: entry})
	}
	return run, values
}

// recordLeftTargets returns after the records are on the disk. takeStoppedRestores makes the
// journal, also when this command stops before it and the next one finds the set closed.
func (g *Guard) recordLeftTargets(run *openRun) error {
	if len(run.entries) == 0 {
		return nil
	}
	// A recovery that stopped after its first record goes on with the same records.
	known, err := g.readOpenRun(filepath.Join(g.openFolder(), run.id), run.id)
	if err != nil {
		return err
	}
	run.journal.LogsDir = g.logsDir
	if len(known.entries) > 0 {
		run.journal = known.journal
	} else if run.journal.LogsDir, err = projectFilesystemIdentity(g.boundary, g.logsDir); err != nil {
		return err
	}
	entries := run.entries
	run.entries = nil
	for _, left := range entries {
		if err := g.publishOpenRecord(run, left.number, left.entry); err != nil {
			return err
		}
		run.entries = append(run.entries, left)
	}
	return nil
}

type journalFolderKey struct{}

// WithJournalFolder says where a recovery writes the journal of the targets that it leaves. The
// default is the folder logs beside the records.
func WithJournalFolder(ctx context.Context, folder string) context.Context {
	return context.WithValue(ctx, journalFolderKey{}, folder)
}

func journalFolder(ctx context.Context, stateDir string) string {
	folder, _ := ctx.Value(journalFolderKey{}).(string)
	return cmp.Or(folder, filepath.Join(stateDir, "logs"))
}
