// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package query

import (
	"os"
	"os/exec"
	"syscall"
)

// hideFromPerson gives the program a session of its own. It then has no /dev/tty, where sudo and
// ssh ask for a password also when standard input is closed.
func hideFromPerson(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// endTree ends the program and what it started. The new session made one process group of them.
func endTree(p *os.Process) { _ = syscall.Kill(-p.Pid, syscall.SIGKILL) }

func needsAdministrator(error) bool { return false }
