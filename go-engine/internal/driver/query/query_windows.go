// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package query

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideFromPerson runs the program without a console window, so nobody can be asked there.
func hideFromPerson(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// endTree ends the program and what it started: choco.exe is a small program that starts the real
// one. taskkill finds the children through their parent, so the parent must still run.
func endTree(p *os.Process) {
	ctx, cancel := context.WithTimeout(context.Background(), drainTime)
	defer cancel()
	kill := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe"),
		"/T", "/F", "/PID", strconv.Itoa(p.Pid))
	hideFromPerson(kill)
	_ = kill.Run()
	_ = p.Kill()
}

// needsAdministrator recognizes a program that Windows starts only through the administrator
// dialog. That dialog opens only for a program that asks for it, and this package never does.
func needsAdministrator(err error) bool { return errors.Is(err, windows.ERROR_ELEVATION_REQUIRED) }
