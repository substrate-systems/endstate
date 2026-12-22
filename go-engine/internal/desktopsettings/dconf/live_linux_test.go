// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// This runs the production backend in a logged-in GNOME session (task 10.9). It
// changes that session's settings and restores them, so it runs only where
// ENDSTATE_GNOME_LIVE is set.
func TestDconfInALiveGNOMESession(t *testing.T) {
	if os.Getenv("ENDSTATE_GNOME_LIVE") == "" {
		t.Skip("set ENDSTATE_GNOME_LIVE in a disposable GNOME session")
	}
	ctx := context.Background()
	backend := NewSystem()
	const schema, path = "org.gnome.desktop.interface", "/org/gnome/desktop/interface/"
	for _, key := range []string{"clock-show-date", "show-battery-percentage"} {
		t.Run(key, func(t *testing.T) {
			target := desktopsettings.Target{Schema: schema, Path: path, Key: key, Type: "boolean"}
			before, err := backend.Read(ctx, target)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			t.Logf("before %v, scope %s, version %s", before.User.Present, before.Scope, before.Version)
			for _, want := range []bool{false, true} {
				if err := backend.Write(ctx, target, before.Scope, desktopsettings.Value{Type: "boolean", Present: true, Value: &want}); err != nil {
					t.Fatalf("write %v: %v", want, err)
				}
				out, err := exec.Command("gsettings", "get", schema, key).Output()
				if native := strings.TrimSpace(string(out)); err != nil || (native == "true") != want {
					t.Errorf("gsettings reads %q (%v), want %v", native, err, want)
				}
			}
			if err := backend.Write(ctx, target, before.Scope, before.User); err != nil {
				t.Fatalf("restore: %v", err)
			}
			after, err := backend.Read(ctx, target)
			if err != nil || !after.User.Equal(before.User) {
				t.Errorf("restored to %+v (%v), want %+v", after.User, err, before.User)
			}
		})
	}
}
