// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// stopSignals are Ctrl-C and Ctrl-Break, and SIGTERM, which Go gives when the window is closed, the
// person logs off or Windows shuts down.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

// endBy gives the exit code of a console program that does not watch for Ctrl-C.
func endBy(os.Signal) {
	code := uint32(windows.STATUS_CONTROL_C_EXIT)
	os.Exit(int(code))
}

// surviveClosedOutput has nothing to do: here such a write only fails.
func surviveClosedOutput(bool) {}

// keepMemoryOffTheDisk has nothing to do: Windows writes the memory of a program to the disk only when
// somebody has set that up.
func keepMemoryOffTheDisk() {}

// pipeName gives the name of a pipe, and "" for anything else.
func pipeName(file *os.File) string {
	handle := windows.Handle(file.Fd())
	if kind, err := windows.GetFileType(handle); err != nil || kind != windows.FILE_TYPE_PIPE {
		return ""
	}
	var name struct {
		length uint32 // in bytes
		text   [windows.MAX_PATH]uint16
	}
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileNameInfo, (*byte)(unsafe.Pointer(&name)), uint32(unsafe.Sizeof(name))); err != nil {
		return ""
	}
	return windows.UTF16ToString(name.text[:min(int(name.length/2), len(name.text))])
}
