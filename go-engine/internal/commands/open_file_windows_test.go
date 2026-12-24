// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package commands

import (
	"testing"

	"golang.org/x/sys/windows"
)

// holdFileOpen opens path so that nobody can replace or delete it. The test of the restore
// package has another process do it.
func holdFileOpen(t *testing.T, path string) (closeFile func()) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	open := true
	closeFile = func() {
		if open {
			open = false
			_ = windows.CloseHandle(file)
		}
	}
	t.Cleanup(closeFile)
	return closeFile
}
