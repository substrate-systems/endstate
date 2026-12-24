// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"errors"

	"golang.org/x/sys/windows"
)

// fileHeldOpen goes by the number of the error, because Windows gives its text in the language of
// the person. Windows also answers "access denied" when it cannot replace or delete an open file,
// so for that number the file itself decides.
func fileHeldOpen(err error, path string) bool {
	switch {
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return true
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return openInAProgram(path)
	}
	return false
}

// openInAProgram opens path without sharing it, which Windows refuses while a program has it open.
// A file that this account may not write is refused with another number.
func openInAProgram(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	file, err := windows.CreateFile(name, windows.DELETE|windows.FILE_WRITE_DATA, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err == nil {
		_ = windows.CloseHandle(file)
		return false
	}
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
