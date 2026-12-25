// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// ---------------------------------------------------------------------------
// convertToActions
// ---------------------------------------------------------------------------

// TestConvertToActions_KeepsEveryEntry verifies that each entry becomes an action,
// with and without a FromModule.
func TestConvertToActions_KeepsEveryEntry(t *testing.T) {
	entries := []manifest.RestoreEntry{
		{Type: "copy", Source: "a", Target: "b", FromModule: "apps.vscode"},
		{Type: "copy", Source: "c", Target: "d", FromModule: "apps.git"},
		{Type: "copy", Source: "e", Target: "f"},
	}

	actions := convertToActions(entries)

	if len(actions) != 3 {
		t.Fatalf("expected 3 actions, got %d", len(actions))
	}
}

// TestConvertToActions_PropagatesFromModule verifies that FromModule is
// propagated from the manifest entry to the restore action.
func TestConvertToActions_PropagatesFromModule(t *testing.T) {
	entries := []manifest.RestoreEntry{
		{Type: "copy", Source: "a", Target: "b", FromModule: "apps.git"},
	}

	actions := convertToActions(entries)

	if len(actions) != 1 {
		t.Fatalf("expected 1 action, got %d", len(actions))
	}
	if actions[0].FromModule != "apps.git" {
		t.Errorf("expected FromModule=%q, got %q", "apps.git", actions[0].FromModule)
	}
}
