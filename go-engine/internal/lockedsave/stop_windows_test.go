// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// stops has the one end that a test can send to a single run here. A closed window comes to the
// program on the same way.
var stops = map[string]func(*os.Process) error{
	"Ctrl-Break": func(process *os.Process) error {
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(process.Pid))
	},
}

// endsAs is what a shell sees of it: STATUS_CONTROL_C_EXIT.
var endsAs = map[string]string{"Ctrl-Break": "exit status 0xc000013a"}

// prepare gives the run a group of its own, so that the tests do not hear its Ctrl-Break.
func prepare(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
