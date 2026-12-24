// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// withoutWindow is set for the process that works without a window.
const withoutWindow = "ENDSTATE_WITHOUT_WINDOW"

// RunWithoutWindow goes on without a window when the Task Scheduler started `schedule run`: Windows gives
// a console of its own to a program that nobody started from one. The same command then runs once more
// with a console that nobody sees, which the package managers that it starts share, and the first one
// closes. done is false when this process has to do the work itself.
func RunWithoutWindow() (code int, done bool) {
	if os.Getenv(withoutWindow) != "" || !aloneInWindow() {
		return 0, false
	}
	program, err := os.Executable()
	if err != nil {
		return 0, false
	}
	cmd := exec.Command(program, os.Args[1:]...)
	cmd.Env = append(os.Environ(), withoutWindow+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if cmd.Start() != nil {
		return 0, false
	}
	// https://learn.microsoft.com/windows/console/freeconsole: a console without a program closes.
	_, _, _ = windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
	if cmd.Wait() != nil && cmd.ProcessState.ExitCode() <= 0 {
		return 1, true
	}
	return cmd.ProcessState.ExitCode(), true
}

// aloneInWindow says that this process writes to a console that no other program has. A terminal is a
// second program, and the desktop app reads the output through a pipe.
func aloneInWindow() bool {
	var mode uint32
	if windows.GetConsoleMode(windows.Handle(os.Stdout.Fd()), &mode) != nil {
		return false
	}
	var ids [2]uint32
	count, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return count == 1
}
