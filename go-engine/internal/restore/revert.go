// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

// RevertResult records the outcome of a single revert action.
type RevertResult struct {
	Target     string `json:"target"`
	Action     string `json:"action"` // reverted, deleted, skipped
	BackupUsed string `json:"backupUsed,omitempty"`
	// KeptParent is the folder the restore created that the revert leaves in
	// place because it now holds files the restore did not write.
	KeptParent string `json:"keptParent,omitempty"`
	// Unchanged says that the target had its earlier state before this revert, for
	// example because an earlier try changed it back.
	Unchanged bool `json:"-"`
}
