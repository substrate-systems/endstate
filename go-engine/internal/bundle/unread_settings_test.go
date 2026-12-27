// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"slices"
	"testing"
)

// An older save can be the only one with these settings, so the new save has to name them.
func TestUnreadSettingsNamesWhatACaptureDidNotLookFor(t *testing.T) {
	got := unreadSettings([]string{"apps.known"}, []CaptureBundleDiagnostic{
		{ModuleID: "apps.two-copies", Status: CaptureBundleStatusSkipped, Unread: true},
		{ModuleID: "apps.broken", Status: CaptureBundleStatusFailed},
		{ModuleID: "apps.absent", Status: CaptureBundleStatusSkipped},
	}, nil)
	if want := []string{"apps.broken", "apps.known", "apps.two-copies"}; !slices.Equal(got, want) {
		t.Fatalf("unread settings: %q, want %q", got, want)
	}
}
