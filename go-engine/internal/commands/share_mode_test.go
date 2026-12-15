// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// ---------------------------------------------------------------------------
// --share validation
// ---------------------------------------------------------------------------

func TestValidateShareFlags(t *testing.T) {
	tests := []struct {
		name    string
		flags   CaptureFlags
		wantErr bool
		because string
	}{
		{
			name:  "share off is always fine",
			flags: CaptureFlags{},
		},
		{
			name:  "share with a selection is accepted",
			flags: CaptureFlags{Share: true, Only: "git-git"},
		},
		{
			name:    "share without a selection is rejected",
			flags:   CaptureFlags{Share: true},
			wantErr: true,
			because: "an unscoped share attaches every matched module's config, the opposite of a curated setup",
		},
		{
			name:    "share with a blank selection is rejected",
			flags:   CaptureFlags{Share: true, Only: "   "},
			wantErr: true,
			because: "whitespace is not a selection",
		},
		{
			name:    "share with sanitize is rejected",
			flags:   CaptureFlags{Share: true, Only: "git-git", Sanitize: true},
			wantErr: true,
			because: "--sanitize attaches no config, leaving nothing to share",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateShareFlags(tt.flags)
			if tt.wantErr && err == nil {
				t.Fatalf("expected rejection: %s", tt.because)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected rejection: %v", err)
			}
			if tt.wantErr && err.Code != envelope.ErrManifestValidationError {
				t.Errorf("code = %q, want MANIFEST_VALIDATION_ERROR", err.Code)
			}
		})
	}
}

// ---------------------------------------------------------------------------
func TestTransferLimitsForeignBundlesToIdentitiesAndPreferences(t *testing.T) {
	for _, systems := range [][2]string{{"linux", "windows"}, {"windows", "linux"}, {"darwin", "linux"}} {
		src, host := systems[0], systems[1]
		input := manifest.Manifest{CaptureOS: src, Apps: []manifest.App{{ID: "editor", Refs: map[string]string{src: "known", host: "untrusted"}, Version: "1", Source: "foreign", Manual: &manifest.ManualApp{Launch: "example"}}}, Restore: []manifest.RestoreEntry{{Target: "example"}}, Verify: []manifest.VerifyEntry{{}}, HomeManager: &manifest.HomeManagerConfig{Flake: "example"}, Settings: []manifest.PortableSetting{{ID: "font"}}}
		projectTransfer(&input, host)
		a := input.Apps[0]
		if a.Refs[src] != "known" || len(a.Refs) != 1 || a.Manual != nil || a.Version != "" || a.Source != "" || !input.AdditiveOnly || !input.DroppedConfig || len(input.Restore)+len(input.Verify) != 0 || input.HomeManager != nil || len(input.Settings) != 1 {
			t.Errorf("unexpected transfer to %s: %+v", host, input)
		}
	}
}
