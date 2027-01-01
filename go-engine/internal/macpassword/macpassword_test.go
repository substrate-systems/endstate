// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package macpassword

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const secret = `pass " $word` + "`é"

// broken is the answer of a window that did not work.
const broken = "broken"

// homebrew is a run of Homebrew whose person gives answers, one for each window: a password, or "" for a no.
type homebrew struct {
	*testing.T
	window *Window
	dir    string
}

// anAskingHomebrew puts a program in the place of osascript. It shows nothing and gives the next answer.
func anAskingHomebrew(t *testing.T, answers ...string) *homebrew {
	t.Setenv("SUDO_ASKPASS", "")
	h := &homebrew{T: t, dir: t.TempDir()}
	for i, answer := range answers {
		if err := os.WriteFile(filepath.Join(h.dir, "answer"+strconv.Itoa(i+1)), []byte(answer), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	program := "#!/bin/sh\ncd '" + h.dir + "'\nn=$(($(cat n 2>/dev/null || echo 0) + 1)); echo $n > n\nprintf '%s|%s|%s|%s|%s\\n' \"$1\" \"$2\" \"$3\" \"$4\" \"$5\" >> seen\n[ -s answer$n ] || { echo 'execution error: User canceled. (-128)' >&2; exit 1; }\n[ \"$(cat answer$n)\" != broken ] || { echo 'syntax error: Expected expression. (-2741)' >&2; exit 1; }\ncat answer$n; echo\n"
	fake := filepath.Join(h.dir, "osascript")
	if err := os.WriteFile(fake, []byte(program), 0o700); err != nil {
		t.Fatal(err)
	}
	before := ask
	ask = bytes.Replace(ask, []byte("/usr/bin/osascript"), []byte("'"+fake+"'"), 1)
	t.Cleanup(func() { ask = before })
	window, err := Open(Install, "Example\nCalls $(touch hit) `touch hit`")
	if err != nil {
		t.Fatal(err)
	}
	h.window = window
	t.Cleanup(func() { window.End() })
	return h
}

// sudo is one call of sudo, which asks up to three times until the password is right. The asker is its own child, as with
// the real one: the older shell of macOS puts a process of its own between the two when it takes the answer with $( ).
func (h *homebrew) sudo() (right bool) {
	h.Helper()
	cmd := exec.Command("/bin/sh", "-c", `for try in 1 2 3; do "$SUDO_ASKPASS" Password: > "$GIVEN" || exit 1; IFS= read -r given < "$GIVEN"; [ "$given" = "$RIGHT" ] && exit 0; done; exit 1`)
	h.window.Give(cmd)
	cmd.Env = append(cmd.Env, "RIGHT="+secret, "GIVEN="+filepath.Join(h.dir, "given"))
	return cmd.Run() == nil
}

func (h *homebrew) windows() []string {
	seen, _ := os.ReadFile(filepath.Join(h.dir, "seen"))
	return strings.Split(string(seen), "window.applescript|")[1:]
}

func TestARightPasswordReachesSudo(t *testing.T) {
	h := anAskingHomebrew(t, secret)
	if !h.sudo() {
		t.Error("sudo did not get it")
	}
	if seen := h.windows(); len(seen) != 1 || !strings.Contains(seen[0], "to install Example Calls $(touch hit) `touch hit`.") {
		t.Errorf("the windows: %q", seen)
	}
	left, _ := filepath.Glob(filepath.Join(h.window.folder, "*"))
	for _, file := range left {
		if data, _ := os.ReadFile(file); bytes.Contains(data, []byte(secret)) {
			t.Errorf("%s has the password", file)
		}
		if filepath.Base(file) == "hit" {
			t.Error("the name of an app ran as a command")
		}
	}
	if info, err := os.Stat(h.window.folder); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("others can open the folder: %v, %v", info, err)
	}
	if no, late := h.window.End(); no || late {
		t.Errorf("one right password: refused %v, late %v", no, late)
	}
	if _, err := os.Stat(h.window.folder); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
}

func TestTheNameOfAnAppIsOneShortLine(t *testing.T) {
	for name, want := range map[string]string{
		" Example\n\n Calls\x00 ":         "Example Calls",
		"Example\u202e sllaC\u200b\u0085": "Example sllaC",
		strings.Repeat("é", 81):           strings.Repeat("é", 80) + "…",
	} {
		if got := plain(name); got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
}

// Homebrew goes on after a sudo that got nothing, and calls it for each further step.
func TestANoHoldsForTheWholeRun(t *testing.T) {
	h := anAskingHomebrew(t, "", secret, secret)
	for range 4 {
		if h.sudo() {
			t.Error("the person said no, and sudo got a password")
		}
	}
	if seen := h.windows(); len(seen) != 1 {
		t.Errorf("%d windows came: %q", len(seen), seen)
	}
	if no, late := h.window.End(); !no || late {
		t.Errorf("a no at the first window: refused %v, late %v", no, late)
	}
}

// A window that does not work is nobody's answer, so the row must not say that the person skipped the app.
func TestAWindowThatDoesNotWorkIsNoAnswer(t *testing.T) {
	h := anAskingHomebrew(t, broken, secret)
	if h.sudo() {
		t.Error("sudo got a password from a window that did not work")
	}
	if !h.sudo() {
		t.Error("the next step of Homebrew did not ask again")
	}
	if no, _ := h.window.End(); no {
		t.Error("the person never said no")
	}
}

func TestTheWindowSaysThatAPasswordWasWrong(t *testing.T) {
	h := anAskingHomebrew(t, "not this one", secret, secret)
	for range 2 {
		if !h.sudo() {
			t.Error("sudo did not get it")
		}
	}
	hint := "That password was not right."
	if seen := h.windows(); len(seen) != 3 || strings.Contains(seen[0], hint) || !strings.Contains(seen[1], hint) || strings.Contains(seen[2], hint) {
		t.Errorf("the windows: %q", seen)
	}
}

// The third password can be the right one, and the script does not learn that. So the next step of Homebrew asks again.
func TestTheThirdPasswordCanBeRight(t *testing.T) {
	h := anAskingHomebrew(t, "a", "b", secret, secret)
	for range 2 {
		if !h.sudo() {
			t.Error("sudo did not get it")
		}
	}
	if no, _ := h.window.End(); no {
		t.Error("the person did not skip the app")
	}
}

// sudo forgets a password after some minutes. Homebrew stands in the middle of its work then, and the window says so.
func TestALaterQuestionSaysWhatANoCosts(t *testing.T) {
	h := anAskingHomebrew(t, secret, "", secret)
	if !h.sudo() || h.sudo() || h.sudo() {
		t.Error("a yes, a no, and then nothing more")
	}
	if seen := h.windows(); len(seen) != 2 || !strings.Contains(seen[0], "|600\n") || !strings.Contains(seen[1], "once more to install") || !strings.Contains(seen[1], "|43200\n") {
		t.Errorf("the windows: %q", seen)
	}
	if no, late := h.window.End(); !no || !late {
		t.Errorf("refused %v, late %v", no, late)
	}
}

func TestWhenAWindowHelps(t *testing.T) {
	system, tty, ask := goos, terminal, says
	t.Cleanup(func() { goos, terminal, says = system, tty, ask })
	for name, test := range map[string]struct {
		goos, session, groups, own string
		terminal, detached, want   bool
	}{
		"the desktop app":                  {"darwin", "Aqua\n", "staff admin\n", "", false, false, true},
		"a terminal":                       {"darwin", "Aqua\n", "staff admin\n", "", true, false, false},
		"an update from a terminal":        {"darwin", "Aqua\n", "staff admin\n", "", true, true, true},
		"over the network":                 {"darwin", "Background\n", "staff admin\n", "", false, false, false},
		"an account without the right":     {"darwin", "Aqua\n", "staff nonadmin\n", "", false, false, false},
		"the person has their own program": {"darwin", "Aqua\n", "staff admin\n", "/own", false, false, false},
		"Linux":                            {"linux", "Aqua\n", "staff admin\n", "", false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SUDO_ASKPASS", test.own)
			goos, terminal = test.goos, func() bool { return test.terminal }
			says = func(program string, _ ...string) string {
				if program == "/usr/bin/id" {
					return test.groups
				}
				return test.session
			}
			if got := Helps(test.detached); got != test.want {
				t.Errorf("helps = %v", got)
			}
		})
	}
}
