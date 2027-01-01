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
// asks. Call End after the run.
func Open(action, app string) (*Window, error) {
	text, without := "Homebrew needs the password of this Mac to "+action+" "+plain(app)+".", "Skip this app"
	if action != Install {
		// Homebrew asks also for a step that it can leave out, and then goes on with the others.
		text, without = text+" Without it, the app or parts of it can stay as they are.", "Go on without it"
	}
	return open(text, without, 10*time.Minute)
}

// OpenSetup prepares the window for the installer of Homebrew itself. On a Mac without the tools of Apple it loads
// them first, and sudo can have forgotten the password by then. So this window waits longer.
func OpenSetup() (*Window, error) {
	return open("Endstate installs apps with Homebrew, and Homebrew needs the password of this Mac to set itself up. It asks a second time after its download.", "Not now", 12*time.Hour)
}

func open(text, without string, wait time.Duration) (*Window, error) {
	folder, err := os.MkdirTemp("", safepath.Mine("endstate-ask-")) // only for this person
	if err != nil {
		return nil, err
	}
	w := &Window{folder}
	text += "\n\nEndstate does not see it or keep it."
	for _, file := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{{"ask", ask, 0o500}, {"window.applescript", window, 0o400}, {"text", []byte(text), 0o400}, {"without", []byte(without), 0o400}, {"wait", []byte(strconv.Itoa(int(wait.Seconds()))), 0o400}} {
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
		if r < ' ' || r == 0x7f {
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

// End takes the window away. refused says that the person went on without the password or gave no answer. It does not
// say what Homebrew did then: only its list of packages does.
func (w *Window) End() (refused bool) {
	if w == nil {
		return false
	}
	_, err := os.Lstat(filepath.Join(w.folder, "no"))
	refused = err == nil
	_ = os.RemoveAll(w.folder)
	return refused
}

// Missed says that sudo stopped in this output of Homebrew because it did not get the right password of somebody who
// may administer the Mac. sudo writes English here: Homebrew sets the language of its programs.
func Missed(output string) bool {
	return slices.ContainsFunc([]string{
		"sudo: a password is required",
		"incorrect password attempt",
		"a terminal is required to read the password",
		"is not in the sudoers file",
	}, func(words string) bool { return strings.Contains(output, words) })
}
