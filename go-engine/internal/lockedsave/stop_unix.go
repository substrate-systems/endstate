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

// endBy lets the system end the program with the signal. For SIGQUIT and SIGABRT that is a copy of the
// memory on the disk, and the password can be in it. So these two end with the code that a shell shows.
func endBy(by os.Signal) {
	number := by.(unix.Signal)
	if number != unix.SIGQUIT && number != unix.SIGABRT {
		signal.Reset(by)
		_ = unix.Kill(os.Getpid(), number)
		time.Sleep(time.Second) // the signal can come to another thread, a moment later
	}
	os.Exit(128 + int(number))
}

// pipeName matters only on Windows.
func pipeName(*os.File) string { return "" }
