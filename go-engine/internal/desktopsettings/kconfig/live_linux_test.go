// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// Injected hosts cannot prove which program reads a file, or that the real
// writer accepts what the engine passes. This runs the production backend in a
// logged-in Plasma 6 session (task 10.14). It changes that session's settings
// and restores them, so it runs only where ENDSTATE_KDE_LIVE is set.
func TestKConfigInALivePlasmaSession(t *testing.T) {
	if os.Getenv("ENDSTATE_KDE_LIVE") == "" {
		t.Skip("set ENDSTATE_KDE_LIVE in a disposable Plasma 6 session")
	}
	ctx := context.Background()
	backend := NewSystem()
	low, high := int64(-1), int64(100000)
	number := func(file, group string, subgroups []string, key string) desktopsettings.Target {
		return desktopsettings.Target{File: file, Group: group, Subgroups: subgroups, Key: key, Type: "integer", Min: &low, Max: &high}
	}
	integer := func(n int64) desktopsettings.Value {
		return desktopsettings.Value{Type: "integer", Present: true, Integer: &n}
	}
	text := func(s string) desktopsettings.Value {
		return desktopsettings.Value{Type: "string", Present: true, Text: &s}
	}
	yes := true
	for _, test := range []struct {
		target desktopsettings.Target
		value  desktopsettings.Value
		native string
	}{
		{desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "BorderlessMaximizedWindows", Type: "boolean"}, desktopsettings.Value{Type: "boolean", Present: true, Value: &yes}, "true"},
		{number("kscreenlockerrc", "Daemon", nil, "LockGrace"), integer(17), "17"},
		{number("kscreenlockerrc", "Daemon", nil, "Timeout"), integer(9), "9"},
		{number("kscreenlockerrc", "Daemon", nil, "EndstateNegative"), integer(-1), "-1"},
		{number("powerdevilrc", "AC", []string{"Display"}, "TurnOffDisplayIdleTimeoutSec"), integer(777), "777"},
		{number("kcminputrc", "Keyboard", nil, "RepeatDelay"), integer(450), "450"},
		{number("kcminputrc", "Keyboard", nil, "RepeatRate"), integer(17), "17"},
		{desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "TerminalApplication", Type: "string", Format: "program-name"}, text("xterm"), "xterm"},
	} {
		t.Run(test.target.Identity(), func(t *testing.T) {
			before, err := backend.Read(ctx, test.target)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			t.Logf("before %+v, scope %s, version %s", before.User.Present, before.Scope, before.Version)
			if err := backend.Write(ctx, test.target, before.Scope, test.value); err != nil {
				t.Fatalf("write: %v", err)
			}
			defer func() {
				if err := backend.Write(ctx, test.target, before.Scope, before.User); err != nil {
					t.Errorf("restore: %v", err)
				}
				after, err := backend.Read(ctx, test.target)
				if err != nil || !after.User.Equal(before.User) {
					t.Errorf("restored to %+v (%v), want %+v", after.User, err, before.User)
				}
			}()
			got, err := backend.Read(ctx, test.target)
			if err != nil || !got.User.Equal(test.value) {
				t.Fatalf("engine reads %+v (%v) after the write", got.User, err)
			}
			if native := readNative(t, test.target); native != test.native {
				t.Fatalf("kreadconfig6 reads %q, want %q", native, test.native)
			}
		})
	}
}

func readNative(t *testing.T, target desktopsettings.Target) string {
	t.Helper()
	args := []string{"--file", target.File}
	for _, group := range target.Groups() {
		args = append(args, "--group", group)
	}
	out, err := exec.Command("kreadconfig6", append(args, "--key", target.Key, "--default", "MISSING")...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(string(out), "\n")
}
