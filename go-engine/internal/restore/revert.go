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
	// ChangedSinceRestore is set by a revert preview when a target the restore
	// copied no longer matches the file it copied. A live revert backs up the
	// current content of every target it replaces or deletes; this flag names the
	// targets where that copy holds edits. It stays false when the preview cannot
	// tell, and in a live revert.
	ChangedSinceRestore bool `json:"changedSinceRestore,omitempty"`
}
