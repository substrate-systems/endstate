// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

// stops are all ends of a run that it can notice.
var stops = map[string]func(*os.Process) error{
	"SIGINT":  sends(unix.SIGINT),
	"SIGTERM": sends(unix.SIGTERM),
	"SIGHUP":  sends(unix.SIGHUP),
	"SIGQUIT": sends(unix.SIGQUIT),
	"SIGABRT": sends(unix.SIGABRT),
}

func sends(signal os.Signal) func(*os.Process) error {
	return func(process *os.Process) error { return process.Signal(signal) }
}

func prepare(*exec.Cmd) {}
