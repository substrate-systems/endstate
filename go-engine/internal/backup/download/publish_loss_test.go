// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package download

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeKeptFile(t *testing.T, folder string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "mine.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func requireKeptFile(t *testing.T, folder string) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(folder, "mine.txt")); err != nil || string(data) != "mine" {
		t.Errorf("%s = %q, %v, want the file still there", folder, data, err)
	}
}

// The downloaded folder can go between the two renames, for example when a cleaner removes it. The
// person's own folder is aside then, and must come back at once.
func TestPublishStage_PutsTheFolderBackWhenTheNewOneCannotTakeItsPlace(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "restored")
	writeKeptFile(t, target)
	if err := publishStage(filepath.Join(parent, "gone"), target, true); err == nil {
		t.Error("publishStage() reports success")
	}
	requireKeptFile(t, target)
}

// The journal says which folder the next pull removes. One that names any other folder, because it is
// damaged or was written by somebody else, must remove nothing.
func TestRecoverPublishJournal_RemovesNoFolderThatAPullDidNotMake(t *testing.T) {
	for name, other := range map[string]string{
		"beside the target": "documents",
		"in another folder": filepath.Join("elsewhere", ".restored.endstate-rollback-1"),
	} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			target, folder := filepath.Join(parent, "restored"), filepath.Join(parent, other)
			writeKeptFile(t, target)
			writeKeptFile(t, folder)
			journal, err := json.Marshal(publishJournal{Target: target, Rollback: folder, Phase: journalTargetPublished})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(publishJournalPath(target), journal, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := recoverPublishJournal(target); err == nil {
				t.Error("recoverPublishJournal() accepts the journal")
			}
			requireKeptFile(t, folder)
		})
	}
}
