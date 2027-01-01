// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package macpassword lets a person type the password of the Mac for sudo when Homebrew has no terminal to ask in.
// sudo starts a script of this package, the script opens a window of macOS, and the answer goes from that window to
// sudo through a pipe. This program never has the password.
package macpassword

import (
	"context"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

//go:embed ask.sh
var ask []byte

//go:embed window.applescript
var window []byte

// What Homebrew does with the package.
const (
	Install = "install"
	Update  = "update"
	Remove  = "remove"
)

// Window asks for the password in one run of Homebrew. A nil one never asks.
type Window struct{ folder string }

// These are seams for tests.
var (
	goos     = runtime.GOOS
	terminal = func() bool {
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err == nil {
			_ = tty.Close()
		}
		return err == nil
	}
	says = func(program string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, program, args...).Output()
		return string(out)
	}
)

// Helps says that a window can help a run of Homebrew: on a Mac, when sudo finds no terminal, in the desktop session
// of somebody who may administer the Mac, and when the person has set no such program themselves. detached says that
// Homebrew gets no terminal from this program.
func Helps(detached bool) bool {
	return goos == "darwin" && os.Getenv("SUDO_ASKPASS") == "" && (detached || !terminal()) &&
		strings.TrimSpace(says("/bin/launchctl", "managername")) == "Aqua" &&
		slices.Contains(strings.Fields(says("/usr/bin/id", "-Gn")), "admin")
}

// Open prepares the window for one run of Homebrew, which does action with the app. The window comes only when sudo
// asks, and again when sudo has forgotten the password. Call End after the run.
func Open(action, app string) (*Window, error) {
	app = plain(app)
	first, again, without := " to "+action+" "+app+".", "", "Go on without it"
	switch action {
	case Update: // Homebrew asks also for a step that it can leave out, and then goes on with the others
		first += " Without it, " + app + " can stay on the version that you have."
		again = " It can have taken the old version away already, so without the password " + app + " can be missing."
	case Remove:
		first += " Without it, parts of " + app + " can stay, and it may not open any more."
		again = " Parts of it can be gone already, so without the password it may not open any more."
	default:
		again, without = " Without it, parts of "+app+" can be on this Mac, and it may not open.", "Skip this app"
	}
	const needs = "Homebrew needs the password of this Mac"
	return open(needs+first, needs+" once more to "+action+" "+app+"."+again, without, 10*time.Minute)
}

// OpenSetup prepares the window for the installer of Homebrew itself. It asks in several shells, and sudo remembers a
// password for one of them alone. On a Mac without the tools of Apple a long download comes in between.
func OpenSetup() (*Window, error) {
	return open("Endstate installs apps with Homebrew, and Homebrew needs the password of this Mac to set itself up. It can ask again, also after its download.",
		"Homebrew is not finished yet. It needs the password of this Mac once more to set itself up.", "Not now", 12*time.Hour)
}

// open writes the script and what it says: text at first, and again when Homebrew asks once more in the same run. That
// one waits long, because Homebrew stands in the middle of its work.
func open(text, again, without string, wait time.Duration) (*Window, error) {
	folder, err := os.MkdirTemp("", safepath.Mine("endstate-ask-")) // only for this person
	if err != nil {
		return nil, err
	}
	w := &Window{folder}
	const nobody = "\n\nEndstate does not see it or keep it."
	for _, file := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{{"ask", ask, 0o500}, {"window.applescript", window, 0o400}, {"text", []byte(text + nobody), 0o600}, {"again", []byte(again + nobody), 0o400}, {"without", []byte(without), 0o400}, {"wait", []byte(strconv.Itoa(int(wait.Seconds()))), 0o600}} {
		if err = os.WriteFile(filepath.Join(folder, file.name), file.data, file.mode); err != nil {
			w.End()
			return nil, err
		}
	}
	return w, nil
}

// plain is the name of an app as one short line.
func plain(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) { // such as a change of the writing direction
			return ' '
		}
		return r
	}, name)), " ")
	if letters := []rune(name); len(letters) > 80 {
		name = string(letters[:80]) + "…"
	}
	return name
}

// Give lets sudo in cmd open the window.
func (w *Window) Give(cmd *exec.Cmd) {
	if w != nil {
		cmd.Env = append(cmd.Environ(), "SUDO_ASKPASS="+filepath.Join(w.folder, "ask"))
	}
}

// End takes the window away. refused says that the person went on without the password or gave no answer, and late that
// Homebrew had asked more than once. What Homebrew did then, only its list of packages says.
func (w *Window) End() (refused, late bool) {
	if w == nil {
		return false, false
	}
	is := func(name string) bool {
		_, err := os.Lstat(filepath.Join(w.folder, name))
		return err == nil
	}
	refused, late = is("no"), is("late")
	_ = os.RemoveAll(w.folder)
	return refused, late
}

// Missed says that sudo stopped in this output of Homebrew because it did not get the right password of somebody who
// may administer the Mac. sudo writes English here: Homebrew sets the language of its programs.
func Missed(output string) bool {
	says := []string{
		"sudo: a password is required",
		"incorrect password attempt",
		"a terminal is required to read the password",
		"is not in the sudoers file",
	}
	// nosemgrep: ep-word-search-go -- the fixed messages of sudo in the output of a program, not free text
	return slices.ContainsFunc(says, func(words string) bool { return strings.Contains(output, words) })
}
