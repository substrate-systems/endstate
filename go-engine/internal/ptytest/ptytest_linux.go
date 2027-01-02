// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package ptytest runs a program at a pseudo-terminal, for tests of what a person sees and types.
package ptytest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Terminal is the window of a running program.
type Terminal struct {
	t      *testing.T
	window *os.File
	ended  chan struct{}
	err    error
	before string

	lock   sync.Mutex
	screen bytes.Buffer
}

// Start runs command at a new terminal, which is its input and its output where command has none.
func Start(t *testing.T, command *exec.Cmd) *Terminal {
	t.Helper()
	window, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var number int
	if err := with(window, func(fd int) (err error) {
		if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err == nil {
			number, err = unix.IoctlGetInt(fd, unix.TIOCGPTN)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	inside, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if command.Stdin == nil {
		command.Stdin = inside
	}
	if command.Stdout == nil {
		command.Stdout = inside
	}
	if command.Stderr == nil {
		command.Stderr = inside
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	command.ExtraFiles = []*os.File{inside}
	terminal := &Terminal{t: t, window: window, ended: make(chan struct{})}
	terminal.before = terminal.State()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	go terminal.read()
	go func() {
		terminal.err = command.Wait()
		_ = inside.Close() // it stays open until now, so that Shows can ask after the end
		close(terminal.ended)
	}()
	t.Cleanup(func() {
		_ = command.Process.Kill()
		<-terminal.ended
		_ = window.Close()
	})
	return terminal
}

// with calls the system for the window. The number from Fd would let a read block, and then Close
// does not close the window.
func with(window *os.File, call func(fd int) error) error {
	raw, err := window.SyscallConn()
	if err != nil {
		return err
	}
	var failed error
	err = raw.Control(func(fd uintptr) { failed = call(int(fd)) })
	return errors.Join(err, failed)
}

func (w *Terminal) read() {
	part := make([]byte, 4096)
	for {
		n, err := w.window.Read(part)
		w.lock.Lock()
		w.screen.Write(part[:n])
		w.lock.Unlock()
		if err != nil {
			return
		}
	}
}

// Screen is all that stood there until now.
func (w *Terminal) Screen() string {
	w.lock.Lock()
	defer w.lock.Unlock()
	return w.screen.String()
}

// WaitFor waits until text stands there as often as times says.
func (w *Terminal) WaitFor(text string, times int) {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); strings.Count(w.Screen(), text) < times; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("%q does not come: %s", text, w.Screen())
		}
	}
}

// WaitUntilHidden waits until the terminal shows nothing that is typed.
func (w *Terminal) WaitUntilHidden() {
	w.t.Helper()
	w.WaitUntilHiddenOr(func() bool { return false })
}

// WaitUntilHiddenOr waits for that or for something else.
func (w *Terminal) WaitUntilHiddenOr(other func() bool) {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); w.Shows() && !other(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("the terminal still shows what is typed: %s", w.Screen())
		}
	}
}

// Type presses keys.
func (w *Terminal) Type(keys string) {
	w.t.Helper()
	if _, err := w.window.WriteString(keys); err != nil {
		w.t.Fatal(err)
	}
}

// Shows reports whether the terminal shows what a person types.
func (w *Terminal) Shows() bool {
	w.t.Helper()
	return w.state().Lflag&unix.ECHO != 0
}

// Before is its state before the program started.
func (w *Terminal) Before() string { return w.before }

// State is the whole state of the terminal, for a comparison.
func (w *Terminal) State() string {
	w.t.Helper()
	return fmt.Sprintf("%+v", *w.state())
}

func (w *Terminal) state() (state *unix.Termios) {
	w.t.Helper()
	if err := with(w.window, func(fd int) (err error) {
		state, err = unix.IoctlGetTermios(fd, unix.TCGETS)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return state
}

// Ended reports whether the program ended.
func (w *Terminal) Ended() bool {
	select {
	case <-w.ended:
		return true
	default:
		return false
	}
}

// Close closes the window while the program runs.
func (w *Terminal) Close() { _ = w.window.Close() }

// Wait returns how the program ended.
func (w *Terminal) Wait() error {
	w.t.Helper()
	select {
	case <-w.ended:
	case <-time.After(time.Minute):
		w.t.Fatalf("the program does not end: %s", w.Screen())
	}
	return w.err
}
