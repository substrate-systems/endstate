// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

func findMissingTransactionParents(ctx context.Context, target string) ([]string, error) {
	if err := validateHostIO(ctx, target); err != nil {
		return nil, err
	}
	if err := rejectExistingTargetLinks(target); err != nil {
		return nil, err
	}
	var nearestFirst []string
	for current := filepath.Dir(target); ; current = filepath.Dir(current) {
		if err := validateHostIO(ctx, current); err != nil {
			return nil, err
		}
		info, err := os.Lstat(current)
		if err == nil {
			if !info.IsDir() || isLinkOrReparse(info) {
				return nil, fmt.Errorf("transaction target parent %q is not a safe directory", current)
			}
			break
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		nearestFirst = append(nearestFirst, current)
		parent := filepath.Dir(current)
		if parent == current {
			return nil, fmt.Errorf("transaction target has no existing directory ancestor")
		}
	}
	parents := make([]string, len(nearestFirst))
	for index := range nearestFirst {
		parents[len(nearestFirst)-1-index] = nearestFirst[index]
	}
	return parents, nil
}

func assignMissingParentOwnership(prepared []preparedInternal) {
	claimed := make(map[string]struct{})
	for index := range prepared {
		owned := make([]string, 0, len(prepared[index].record.missingParents))
		for _, parent := range prepared[index].record.missingParents {
			canonical := canonicalFilesystemTarget(parent)
			if _, exists := claimed[canonical]; exists {
				continue
			}
			claimed[canonical] = struct{}{}
			owned = append(owned, parent)
		}
		prepared[index].record.missingParents = owned
	}
}

func verifyMissingTransactionParents(ctx context.Context, parents []string) error {
	for _, parent := range parents {
		if err := validateHostIO(ctx, parent); err != nil {
			return err
		}
		if err := rejectExistingTargetLinks(parent); err != nil {
			return err
		}
		if _, err := os.Lstat(parent); !os.IsNotExist(err) {
			if err == nil {
				return fmt.Errorf("recorded missing parent %q now exists", parent)
			}
			return err
		}
	}
	return nil
}

func createMissingTransactionParents(
	ctx context.Context,
	parents []string,
	touch func(),
	afterMutation func() error,
) error {
	if err := verifyMissingTransactionParents(ctx, parents); err != nil {
		return err
	}
	for _, parent := range parents {
		if err := checkSnapshotContext(ctx); err != nil {
			return err
		}
		if err := validateHostIO(ctx, parent); err != nil {
			return err
		}
		if err := rejectExistingTargetLinks(parent); err != nil {
			return err
		}
		container := filepath.Dir(parent)
		if err := validateHostIO(ctx, container); err != nil {
			return err
		}
		info, err := os.Lstat(container)
		if err != nil || !info.IsDir() || isLinkOrReparse(info) {
			return fmt.Errorf("recorded parent container %q is not safe", container)
		}
		if touch != nil {
			touch()
		}
		if err := os.Mkdir(parent, 0o755); err != nil {
			return err
		}
		if err := os.Chmod(parent, 0o755); err != nil {
			return err
		}
		if err := syncDurableDirectory(parent); err != nil {
			return err
		}
		if err := syncDurableDirectory(container); err != nil {
			return err
		}
		if err := runAfterTransactionMutation(afterMutation); err != nil {
			return err
		}
	}
	return nil
}

// transactionParentState is what a restore-created parent holds now.
type transactionParentState int

const (
	// parentGone: the parent no longer exists.
	parentGone transactionParentState = iota
	// parentEmpty: the parent exists and holds nothing, so removing it undoes the restore.
	parentEmpty
	// parentHoldsEntries: the parent holds entries the restore did not write.
	parentHoldsEntries
)

// inspectTransactionParent classifies one restore-created parent. A name in
// gone is an entry the caller treats as already removed, so a preview can
// answer for the removals a revert has not made yet. A parent that is not a
// safe directory is an error, never a state.
func inspectTransactionParent(ctx context.Context, parent string, gone map[string]struct{}) (transactionParentState, error) {
	if err := checkSnapshotContext(ctx); err != nil {
		return 0, err
	}
	if err := validateHostIO(ctx, parent); err != nil {
		return 0, err
	}
	if err := rejectExistingTargetLinks(parent); err != nil {
		return 0, err
	}
	info, err := os.Lstat(parent)
	if os.IsNotExist(err) {
		return parentGone, nil
	}
	if err != nil || !info.IsDir() || isLinkOrReparse(info) {
		return 0, fmt.Errorf("recorded transaction parent %q has unsafe type", parent)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if _, removed := gone[canonicalFilesystemTarget(filepath.Join(parent, entry.Name()))]; !removed && !(gone != nil && ownTransactionTemporary(ctx, entry)) {
			return parentHoldsEntries, nil
		}
	}
	return parentEmpty, nil
}

// planTransactionParentRemoval answers, without writing, which restore-created
// parent removeRecordedTransactionParents would keep. It returns the innermost
// parent that holds other entries, or "" when every parent goes. gone holds the
// paths the revert will already have removed (the targets of this and of the
// later actions), and the plan adds each parent it would remove.
func planTransactionParentRemoval(ctx context.Context, parents []string, gone map[string]struct{}) (string, error) {
	for index := len(parents) - 1; index >= 0; index-- {
		state, err := inspectTransactionParent(ctx, parents[index], gone)
		if err != nil {
			return "", err
		}
		if state == parentHoldsEntries {
			return parents[index], nil
		}
		gone[canonicalFilesystemTarget(parents[index])] = struct{}{}
	}
	return "", nil
}

// removeRecordedTransactionParents removes the parents a restore created, the
// innermost first, and stops at the first one that holds entries the restore
// did not write: it and every parent outside it stay, and the first is
// returned. A revert removes only what the restore wrote, so other entries are
// never a reason to refuse after the target is already gone.
func removeRecordedTransactionParents(ctx context.Context, parents []string) (string, error) {
	for index := len(parents) - 1; index >= 0; index-- {
		parent := parents[index]
		state, err := inspectTransactionParent(ctx, parent, nil)
		if err != nil {
			return "", err
		}
		if state == parentGone {
			continue
		}
		if state == parentHoldsEntries {
			return parent, nil
		}
		if err := os.Remove(parent); err != nil {
			// An application may have written into the folder since it was
			// inspected; that makes it a kept folder, not a failed revert.
			if state, inspectErr := inspectTransactionParent(ctx, parent, nil); inspectErr == nil && state == parentHoldsEntries {
				return parent, nil
			}
			return "", err
		}
		if err := syncDurableDirectory(filepath.Dir(parent)); err != nil {
			return "", err
		}
	}
	return "", nil
}

// verifyRolledBackTransactionParents checks the parents after a rollback: each
// is gone, or it stays because it holds entries the restore did not write. An
// empty parent still there means the rollback missed it.
func verifyRolledBackTransactionParents(ctx context.Context, parents []string) error {
	for _, parent := range parents {
		state, err := inspectTransactionParent(ctx, parent, nil)
		if err != nil {
			return err
		}
		if state == parentEmpty {
			return fmt.Errorf("recorded missing parent %q was left behind empty", parent)
		}
	}
	return nil
}
