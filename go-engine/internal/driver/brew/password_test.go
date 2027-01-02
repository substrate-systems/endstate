// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package brew

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// What the steps of an installer package see. No window opens: the script of the window is not started.
const (
	// The person skips the app, which the window notes beside its script.
	skips = `cat "${SUDO_ASKPASS%/*}/text" > "$SEEN"; : > "${SUDO_ASKPASS%/*}/no"; echo "sudo: a password is required" >&2; exit 1`
	wrong = `echo "Sorry, try again." >&2; echo "sudo: 3 incorrect password attempts" >&2; exit 1`
	none  = `[ -z "$SUDO_ASKPASS" ] || echo window > "$SEEN"; echo "sudo: a terminal is required to read the password" >&2; exit 1`
)

// aMacThatAsks runs steps in the place of each change by Homebrew. seen gives the text of the window.
func aMacThatAsks(t *testing.T, homebrew *fakebrew.Homebrew, steps string, canAsk func(bool) bool) (b *BrewDriver, seen func() string) {
	homebrew.Programs = []string{"/sbin/launchd"} // no app is open
	if err := homebrew.MakeCaskroom(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUDO_ASKPASS", "")
	t.Setenv("TMPDIR", t.TempDir())
	file := filepath.Join(t.TempDir(), "seen")
	t.Setenv("SEEN", file)
	t.Cleanup(func() {
		if left, _ := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "*ask-*")); len(left) != 0 {
			t.Errorf("the folder of the window is still there: %v", left)
		}
	})
	return &BrewDriver{CanAsk: canAsk, ExecCommand: func(name string, args ...string) *exec.Cmd {
			if args[0] == "install" || args[0] == "upgrade" || args[0] == "uninstall" {
				return exec.Command("/bin/sh", "-c", steps)
			}
			return homebrew.Command(name, args...)
		}}, func() string {
			text, _ := os.ReadFile(file)
			return string(text)
		}
}

func yes(bool) bool { return true }

func TestAnAppThatThePersonSkips(t *testing.T) {
	has := fakebrew.Package{Name: "zoom", Version: "1", Newer: "2", Cask: true, Title: "Zoom Workplace", Installer: "us.zoom.pkg"}

	b, seen := aMacThatAsks(t, &fakebrew.Homebrew{}, skips, yes)
	installed, err := b.Install("cask:zoom")
	if err != nil || installed.Status != driver.StatusFailed || installed.Reason != driver.ReasonCancelledByUser {
		t.Errorf("install = %+v, %v", installed, err)
	}
	if !strings.Contains(seen(), "to install zoom.") {
		t.Errorf("the window says %q", seen())
	}

	b, seen = aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{has}}, skips, yes)
	updated, err := b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:zoom", Version: "2", Installed: []string{"1"}})
	if err != nil || updated.Status != driver.StatusSkipped || updated.Reason != driver.ReasonCancelledByUser || updated.Version != "1" {
		t.Errorf("update = %+v, %v", updated, err)
	}
	if !strings.Contains(seen(), "to update Zoom Workplace.") {
		t.Errorf("the window says %q", seen())
	}

	b, seen = aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{has}}, skips, yes)
	removed, err := b.Uninstall("cask:zoom")
	if err != nil || removed.Status != driver.StatusFailed || !removed.Refused {
		t.Errorf("uninstall = %+v, %v", removed, err)
	}
	if !strings.Contains(seen(), "to remove Zoom Workplace.") {
		t.Errorf("the window says %q", seen())
	}
}

// Homebrew goes on without the password when a service alone needs it. So the app can be gone when something else fails.
func TestANoThatDidNotStopHomebrew(t *testing.T) {
	goesOn := func(says string) string {
		return `: > "${SUDO_ASKPASS%/*}/no"; echo "sudo: a password is required" >&2; echo "` + says + `" >&2; exit 1`
	}
	for says, want := range map[string]driver.UpdateResult{
		"Error: No space left on device":                             {Status: driver.StatusFailed, Reason: driver.ReasonDiskFull, Version: "1", Begun: true},
		"Error: Terminal does not have App Management permissions":   {Status: driver.StatusFailed, Reason: driver.ReasonNeedsAppPermission, Version: "1", Begun: true},
		"Error: It seems there is already an App at '/Applications'": {Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: "1", Begun: true},
	} {
		lamp := fakebrew.Package{Name: "desk-lamp", Version: "1", Newer: "2", Cask: true, Title: "Desk Lamp", App: "Lamp.app",
			Strange: []map[string]any{{"uninstall": []any{map[string]any{"launchctl": "org.example.lamp"}}}}}
		b, _ := aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{lamp}}, goesOn(says), yes)
		got, _ := b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:desk-lamp", Version: "2", Installed: []string{"1"}})
		if got != want {
			t.Errorf("%s: %+v, want %+v", says, got, want)
		}
	}
}

// A cask gives its name itself, so one of another source could ask for the password as somebody else.
func TestTheWindowNamesTheSourceOfAStrangeCask(t *testing.T) {
	has := fakebrew.Package{Name: "example/tools/helper", Version: "1", Cask: true, Title: "Zoom Workplace", Installer: "org.example.helper"}
	b, seen := aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{has}}, skips, yes)
	if _, err := b.Uninstall("cask:example/tools/helper"); err != nil || !strings.Contains(seen(), "to remove example/tools/helper.") {
		t.Errorf("the window says %q, %v", seen(), err)
	}
	for name, want := range map[string]string{"example/tools/helper": "example/tools/helper", "helper": "example/tools/helper"} {
		if got := b.title(name); got != want {
			t.Errorf("%s is called %q, want %q", name, got, want)
		}
	}
	for _, own := range []string{"zoom", "homebrew/cask/zoom"} {
		b, _ = aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: own, Version: "1", Cask: true, Title: "Zoom Workplace"}}}, skips, yes)
		if got := b.title(own); got != "Zoom Workplace" {
			t.Errorf("%s is called %q", own, got)
		}
	}
}

func TestATitleComesOnlyFromHomebrewsOwnList(t *testing.T) {
	cask := func(token, whole string) string {
		return `{"token": "` + token + `", "full_token": "` + whole + `", "tap": "homebrew/cask", "name": ["Zoom Workplace"]}`
	}
	for answer, want := range map[string]string{
		`{"casks": [` + cask("zoom", "zoom") + `]}`:                                                     "Zoom Workplace",
		`{"casks": [` + cask("zoom", "homebrew/cask/zoom") + `]}`:                                       "Zoom Workplace",
		`{"casks": [` + cask("new-zoom", "new-zoom") + `]}`:                                             "Zoom Workplace", // its new token
		`{"casks": [` + cask("zoom", "example/tools/zoom") + `]}`:                                       "example/tools/zoom",
		`{"casks": [` + cask("zoom", "homebrew/cask-fonts/zoom") + `]}`:                                 "homebrew/cask-fonts/zoom",
		`{"casks": [` + cask("zoom", "") + `]}`:                                                         "zoom",
		`{"casks": [{"token": "zoom", "name": ["Zoom Workplace"]}]}`:                                    "zoom",
		`{"casks": [` + cask("zoom", "zoom") + `, ` + cask("zoom", "example/a/b") + `]}`:                "zoom",
		`{"casks": [{"token": "zoom", "full_token": "zoom", "tap": "homebrew/cask", "name": []}]}`:      "zoom",
		`{"casks": [{"token": "zoom", "full_token": "zoom", "name": ["Zoom Workplace"]}]}`:              "zoom", // from a file
		`{"casks": [{"token": "zoom", "full_token": "zoom", "tap": null, "name": ["Zoom Workplace"]}]}`: "zoom",
		`{"casks": []}`: "zoom",
		`{`:             "zoom",
		``:              "zoom",
	} {
		if got := titleIn(answer, "zoom"); got != want {
			t.Errorf("%s gives %q, want %q", answer, got, want)
		}
	}
}

// An installer package stops Homebrew, and another line of its output does not hide that. But a cask can name a package
// that this Mac does not have, and then the other line is what stopped it: the row asks the person to look.
func TestAMissingPasswordComesBeforeAnotherCause(t *testing.T) {
	has := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "zoom", Version: "1", Newer: "2", Cask: true, Installer: "us.zoom.pkg.videomeeting"}}}
	for _, other := range []string{"Could not resolve host: example.org", noAppPermission} {
		for script, want := range map[string]driver.UpdateResult{
			`: > "${SUDO_ASKPASS%/*}/no"; echo "sudo: a password is required" >&2; echo "` + other + `" >&2; exit 1`: {Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: "1", Begun: true},
			`echo "sudo: 3 incorrect password attempts" >&2; echo "` + other + `" >&2; exit 1`:                       {Status: driver.StatusFailed, Reason: driver.ReasonNeedsAdministrator, Version: "1", Begun: true},
		} {
			b, _ := aMacThatAsks(t, has, script, yes)
			got, _ := b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:zoom", Version: "2", Installed: []string{"1"}})
			if got != want {
				t.Errorf("%s: %+v, want %+v", script, got, want)
			}
		}
	}
}

func TestAPasswordThatWasNotRight(t *testing.T) {
	has := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "zoom", Version: "1", Newer: "2", Cask: true}}}
	b, _ := aMacThatAsks(t, &fakebrew.Homebrew{}, wrong, yes)
	if installed, err := b.Install("cask:zoom"); err != nil || installed.Status != driver.StatusFailed || installed.Reason != driver.ReasonNeedsAdministrator {
		t.Errorf("install = %+v, %v", installed, err)
	}
	b, _ = aMacThatAsks(t, has, wrong, yes)
	updated, _ := b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:zoom", Version: "2", Installed: []string{"1"}})
	if updated.Status != driver.StatusFailed || updated.Reason != driver.ReasonNeedsAdministrator {
		t.Errorf("update = %+v", updated)
	}
	b, _ = aMacThatAsks(t, has, wrong, yes)
	if removed, err := b.Uninstall("cask:zoom"); err != nil || removed.Status != driver.StatusFailed || !removed.Refused {
		t.Errorf("uninstall = %+v, %v", removed, err)
	}
}

// Homebrew takes this app away first and asks for the password then. A no in the window would lose the app.
func TestAnAppThatANoWouldTakeAway(t *testing.T) {
	proxy := fakebrew.Package{Name: "proxy", Version: "1", Newer: "2", Cask: true, Title: "Example Proxy", App: "Proxy.app", Strange: []map[string]any{
		{"uninstall_postflight_steps": []any{map[string]any{"steps": []any{map[string]any{"type": "delete_keychain_certificate", "name": "Example Proxy"}}}}},
	}}
	for name, test := range map[string]struct {
		noPassword bool
		want       driver.UpdateResult
	}{
		"the window would ask":   {false, driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateByHand, Version: "1"}},
		"sudo needs no password": {true, driver.UpdateResult{Status: driver.StatusUpdated, Version: "2"}},
	} {
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{proxy}, NoPassword: test.noPassword}
		b, seen := aMacThatAsks(t, homebrew, `: > "$SEEN"`, yes)
		if test.noPassword {
			b.ExecCommand = homebrew.Command
		}
		states, err := b.States(context.Background())
		if state := states["cask:proxy"]; err != nil || state.ByHand == test.noPassword || state.NoPermission {
			t.Errorf("%s: %+v, %v", name, state, err)
		}
		got, err := b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:proxy", Version: "2", Installed: []string{"1"}})
		if got != test.want || (err == nil) != test.noPassword || seen() != "" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// Without a window the answer is the one of sudo, and a formula never gets a window.
func TestWhenNoWindowCanHelp(t *testing.T) {
	var detached []bool
	no := func(one bool) bool { detached = append(detached, one); return false }
	b, seen := aMacThatAsks(t, &fakebrew.Homebrew{}, none, no)
	if installed, err := b.Install("cask:zoom"); err != nil || installed.Reason != driver.ReasonNeedsAdministrator {
		t.Errorf("install = %+v, %v", installed, err)
	}
	b.CanAsk = yes
	_, _ = b.Install("tree")
	if seen() != "" || len(detached) != 1 || detached[0] {
		t.Errorf("a window came: %q, %v", seen(), detached)
	}
	// Homebrew gets no terminal for an update, also when this program has one.
	b, _ = aMacThatAsks(t, &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "zoom", Version: "1", Newer: "2", Cask: true}}}, none, no)
	_, _ = b.Update(context.Background(), driver.UpdateRequest{Ref: "cask:zoom", Version: "2", Installed: []string{"1"}})
	if len(detached) != 2 || !detached[1] {
		t.Errorf("an update asked for %v", detached)
	}
}
