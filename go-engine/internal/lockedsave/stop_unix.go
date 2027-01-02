// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"os"
	"os/signal"
	"time"

	"golang.org/x/sys/unix"
)

// stopSignals are those that end a program of Go and that it can notice before. SIGHUP comes when the
// window is closed. SIGUSR1 and others that end most programs do nothing to one of Go.
var stopSignals = []os.Signal{unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT, unix.SIGABRT}

// endBy lets the system end the program with the signal. SIGQUIT and SIGABRT make Go print a long trace,
// and with GOTRACEBACK=crash the system also writes the memory to the disk, with the password in it. So
// these two end with the code that a shell shows for them.
func endBy(by os.Signal) {
	number := by.(unix.Signal)
	if number != unix.SIGQUIT && number != unix.SIGABRT {
		signal.Reset(by)
		_ = unix.Kill(os.Getpid(), number)
		time.Sleep(time.Second) // the signal can come to another thread, a moment later
	}
	os.Exit(128 + int(number))
}

// keepMemoryOffTheDisk asks the system for no copy of the memory when the program crashes: the password
// is in it. Without that the run goes on, because such a copy is off on most computers.
func keepMemoryOffTheDisk() {
	_ = unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
	refuseMemoryCopies()
}

var closedOutput = make(chan os.Signal, 1)

// surviveClosedOutput says whether a write to a pipe without a reader fails, or ends the program with
// SIGPIPE as usual.
func surviveClosedOutput(survive bool) {
	if survive {
		signal.Notify(closedOutput, unix.SIGPIPE)
	} else {
		signal.Stop(closedOutput) // and not for another part of the program that asked for the same
	}
}

// pipeName matters only on Windows.
func pipeName(*os.File) string { return "" }
