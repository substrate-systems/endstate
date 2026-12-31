// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

func TestUninstall_FormulaRemoved(t *testing.T) {
	var calls [][]string
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"list":      {stdout: "ripgrep\n"},
		"uninstall": {exitCode: 0, stdout: "Uninstalling /opt/homebrew/Cellar/ripgrep/14.1.0... (12 files)"},
	}, &calls)}

	res, err := d.Uninstall("ripgrep")
	if err != nil {
		t.Fatalf("Uninstall returned unexpected error: %v", err)
	}
	if res.Status != driver.StatusUninstalled {
		t.Errorf("Status = %q, want %q", res.Status, driver.StatusUninstalled)
	}
	joined := strings.Join(calls[len(calls)-1], " ")
	if !strings.Contains(joined, "uninstall ripgrep") {
		t.Errorf("unexpected brew argv: %q", joined)
	}
	// Non-destructive: must never pass --zap.
	if strings.Contains(joined, "--zap") {
		t.Errorf("Uninstall must NEVER pass --zap (non-destructive): %q", joined)
	}
}

func TestUninstall_CaskRemoved(t *testing.T) {
	var calls [][]string
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"list":      {stdout: "firefox\n"},
		"uninstall": {exitCode: 0, stdout: "Uninstalling Cask firefox..."},
	}, &calls)}

	res, err := d.Uninstall("cask:firefox")
	if err != nil {
		t.Fatalf("Uninstall returned unexpected error: %v", err)
	}
	if res.Status != driver.StatusUninstalled {
		t.Errorf("Status = %q, want %q", res.Status, driver.StatusUninstalled)
	}
	joined := strings.Join(calls[len(calls)-1], " ")
	if !strings.Contains(joined, "uninstall --cask firefox") {
		t.Errorf("cask uninstall must pass --cask: %q", joined)
	}
	if strings.Contains(joined, "--zap") {
		t.Errorf("Uninstall must NEVER pass --zap (non-destructive): %q", joined)
	}
}

func TestUninstall_AlreadyAbsentViaOutput(t *testing.T) {
	// ASSUMPTION: brew uninstall of an absent formula exits non-zero with a
	// "No such keg" style message; the output substring is the absent signal.
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{"list": {stdout: "ripgrep\n"}, "uninstall": {exitCode: 1, stderr: "Error: No such keg: /opt/homebrew/Cellar/ripgrep"}}, nil)}
	res, err := d.Uninstall("ripgrep")
	if err != nil {
		t.Fatalf("Uninstall returned unexpected error: %v", err)
	}
	if res.Status != driver.StatusAbsent {
		t.Errorf("Status = %q, want %q (already-absent is a no-op)", res.Status, driver.StatusAbsent)
	}
}

func TestUninstall_AlreadyAbsentCaskViaOutput(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{"list": {stdout: "firefox\n"}, "uninstall": {exitCode: 1, stderr: "Error: Cask 'firefox' is not installed."}}, nil)}
	res, err := d.Uninstall("cask:firefox")
	if err != nil {
		t.Fatalf("Uninstall returned unexpected error: %v", err)
	}
	if res.Status != driver.StatusAbsent {
		t.Errorf("Status = %q, want %q", res.Status, driver.StatusAbsent)
	}
}

func TestUninstall_Failed(t *testing.T) {
	// Non-zero exit with NO already-absent substring → a genuine failure.
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{"list": {stdout: "openssl\n"}, "uninstall": {exitCode: 1, stderr: "Error: Refusing to uninstall because it is required by other formulae"}}, nil)}
	res, err := d.Uninstall("openssl")
	if err != nil {
		t.Fatalf("Uninstall returned unexpected error: %v", err)
	}
	if res.Status != driver.StatusFailed {
		t.Errorf("Status = %q, want %q", res.Status, driver.StatusFailed)
	}
}

func TestUninstall_MissingBinary(t *testing.T) {
	d := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		return exec.Command("endstate-no-such-brew-binary-xyz")
	}}
	_, err := d.Uninstall("ripgrep")
	if err != ErrBrewNotAvailable {
		t.Fatalf("expected ErrBrewNotAvailable, got %v", err)
	}
}

// Homebrew removes the package of a name from any tap. Only the one that the reference means may go.
func TestUninstallLeavesThePackageOfAnotherTap(t *testing.T) {
	const removed, absent, left, failed = driver.StatusUninstalled, driver.StatusAbsent, driver.StatusLeft, driver.StatusFailed
	for _, kind := range []struct {
		prefix, own   string
		tokens, names string // the two questions
	}{
		{"", "homebrew/core/", "list --formula --versions", "list --formula --full-name"},
		{"cask:", "homebrew/cask/", "list --cask", "list --cask --full-name"},
	} {
		for _, test := range []struct {
			ref, has   string
			unreadable bool
			down       string
			want       string
		}{
			{ref: "viewer", has: "viewer", want: removed},
			{ref: "Viewer", has: "viewer", want: removed},
			{ref: kind.own + "viewer", has: "viewer", want: removed},
			{ref: "viewer", has: "example/tools/viewer", want: left},
			{ref: "viewer", has: "viewer", unreadable: true, want: left},
			{ref: "viewer", has: "viewer", down: kind.names, want: failed}, // nobody knows its tap
			{ref: "viewer", want: absent},
			{ref: "viewer", has: "viewer", down: kind.tokens, want: failed}, // nobody knows what is there
			{ref: "viewer", down: kind.tokens, want: failed},
			{ref: "example/tools/viewer", has: "example/tools/viewer", want: removed},
			{ref: "example/tools/viewer", has: "viewer", want: left},
			{ref: "example/tools/viewer", has: "example/other/viewer", want: left},
			{ref: "example/tools/viewer", has: "example/tools/viewer", unreadable: true, want: left},
			{ref: "example/tools/viewer", want: absent},
		} {
			homebrew := &fakebrew.Homebrew{Down: []string{test.down}}
			if test.has != "" {
				homebrew.Has = []fakebrew.Package{{Name: test.has, Version: "3.4", Cask: kind.prefix != "", Unreadable: test.unreadable}}
			}
			result, err := (&BrewDriver{ExecCommand: homebrew.Command}).Uninstall(kind.prefix + test.ref)
			asked := slices.ContainsFunc(homebrew.Calls(), func(call string) bool { return strings.HasPrefix(call, "uninstall") })
			if err != nil || result.Status != test.want || asked && test.want != removed && test.want != absent {
				t.Errorf("%s%+v: %+v, %v, asked to remove: %v", kind.prefix, test, result, err, asked)
			}
			if gone := len(homebrew.Has) == 0; gone != (test.has == "" || test.want == removed) {
				t.Errorf("%s%+v: Homebrew has %+v", kind.prefix, test, homebrew.Has)
			}
		}
	}
}

// Homebrew takes a package from another tap when its own has none of the name. The run says so once it is there.
func TestInstallNamesTheTapThatHomebrewTook(t *testing.T) {
	for full, want := range map[string]string{"viewer": "", "example/tools/viewer": "example/tools", "": ""} {
		for ref, names := range map[string]string{"viewer": "list --formula --full-name", "cask:viewer": "list --cask --full-name"} {
			homebrew := &fakebrew.Homebrew{Gives: map[string]string{"viewer": full}}
			if full == "" {
				homebrew.Down = []string{names}
			}
			result, err := (&BrewDriver{ExecCommand: homebrew.Command}).Install(ref)
			if err != nil || result.Status != driver.StatusInstalled || result.Tap != want {
				t.Errorf("%s that Homebrew calls %q: %+v, %v, want the tap %q", ref, full, result, err, want)
			}
		}
	}
}
