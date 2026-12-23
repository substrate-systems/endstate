// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

// RevertResult records the outcome of a single revert action.
type RevertResult struct {
	Target     string `json:"target"`
	Action     string `json:"action"` // reverted, deleted, skipped, kept
	BackupUsed string `json:"backupUsed,omitempty"`
	// Reason says why the target was kept. It is empty for a setting that changed.
	Reason string `json:"reason,omitempty"`
	// KeptParent is the folder the restore created that the revert leaves in
	// place because it now holds files the restore did not write.
	KeptParent string `json:"keptParent,omitempty"`
	// MovedAside names what this revert or a stopped one moved out of the way of the target and
	// cannot copy, so it stays there.
	MovedAside []string `json:"movedAside,omitempty"`
	// Unchanged says that the target had its earlier state before this revert, for
	// example because an earlier try changed it back.
	Unchanged bool `json:"-"`
}
