// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// This runs the production backend in a logged-in GNOME session (task 10.9). It
// changes that session's settings and restores them, so it runs only where
// ENDSTATE_GNOME_LIVE is set. The value "locked" expects an administrator's lock
// on each key and requires a refusal.
func TestDconfInALiveGNOMESession(t *testing.T) {
	mode := os.Getenv("ENDSTATE_GNOME_LIVE")
	if mode == "" {
		t.Skip("set ENDSTATE_GNOME_LIVE in a disposable GNOME session")
	}
	ctx := context.Background()
	backend := NewSystem()
	const schema, path = "org.gnome.desktop.interface", "/org/gnome/desktop/interface/"
	native := func(t *testing.T, key string) string {
		t.Helper()
		out, err := exec.Command("gsettings", "get", schema, key).Output()
		if err != nil {
			t.Fatalf("gsettings get: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	for _, key := range []string{"clock-show-date", "show-battery-percentage"} {
		t.Run(key, func(t *testing.T) {
			target := desktopsettings.Target{Schema: schema, Path: path, Key: key, Type: "boolean"}
			effective := native(t, key)
			before, err := backend.Read(ctx, target)
			if mode == "locked" {
				s, openErr := backend.open(ctx, target)
				if openErr != nil {
					t.Fatal(openErr)
				}
				s.close()
				want := effective != "true"
				writeErr := backend.Write(ctx, target, s.scope, desktopsettings.Value{Type: "boolean", Present: true, Value: &want})
				for operation, err := range map[string]error{"read": err, "write": writeErr} {
					var refusal *Error
					if !errors.As(err, &refusal) || refusal.Reason != ReasonProfileUnsupported {
						t.Errorf("%s of a locked key: %v", operation, err)
					}
					t.Logf("%s refused: %v", operation, err)
				}
				if got := native(t, key); got != effective {
					t.Errorf("the session reads %s after the refusal, want %s", got, effective)
				}
				return
			}
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			t.Logf("user entry %v, session reads %s, scope %s", before.User.Present, effective, before.Scope)
			for _, want := range []bool{false, true} {
				if err := backend.Write(ctx, target, before.Scope, desktopsettings.Value{Type: "boolean", Present: true, Value: &want}); err != nil {
					t.Fatalf("write %v: %v", want, err)
				}
				if got := native(t, key); got != strconv.FormatBool(want) {
					t.Errorf("gsettings reads %s, want %v", got, want)
				}
			}
			if err := backend.Write(ctx, target, before.Scope, before.User); err != nil {
				t.Fatalf("restore: %v", err)
			}
			after, err := backend.Read(ctx, target)
			if err != nil || !after.User.Equal(before.User) {
				t.Errorf("restored to %+v (%v), want %+v", after.User, err, before.User)
			}
			if got := native(t, key); got != effective {
				t.Errorf("the session reads %s after the restore, want %s", got, effective)
			}
		})
	}
}
