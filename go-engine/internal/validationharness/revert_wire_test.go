// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"encoding/json"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
)

// revertWireItem is one result the way the revert command reports it. Fixtures
// encode revert data through the command's own types, so a key the command
// renames reaches the harness decoders under test instead of hiding in a
// hand-written copy of the old shape.
func revertWireItem(target, action, backupUsed string) commands.RevertItem {
	status := "reverted"
	if action == "skipped" {
		status = "skip"
	}
	return commands.RevertItem{
		ID: target, Type: "revert", TargetPath: target, Status: status, Reason: "fixture",
		Action: action, BackupUsed: backupUsed,
	}
}

func revertWireData(journalUsed string, items ...commands.RevertItem) []byte {
	if items == nil {
		items = []commands.RevertItem{}
	}
	runID := "apply-fixture"
	data := commands.RevertData{
		RevertedRestoreRunID: &runID, RevertCount: len(items), Results: items, JournalUsed: journalUsed,
	}
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err) // plain data, so a marshal failure is a programming error
	}
	return raw
}
