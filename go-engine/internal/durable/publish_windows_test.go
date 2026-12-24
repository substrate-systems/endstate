// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func hold(t *testing.T, path string) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return handle
}

// What went wrong is judged by the unfinished file: while it is there, nothing was named.
func TestPublishOnWindows(t *testing.T) {
	folder := t.TempDir()
	temporary := filepath.Join(folder, "unfinished")
	target := filepath.Join(folder, "name")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(temporary, "new")
	write(target, "own")
	if state, err := PublishNoReplace(temporary, target); state != NotDurable || !errors.Is(err, os.ErrExist) {
		t.Errorf("the name exists: %v, %v", state, err)
	}
	if state, err := PublishNoReplace(temporary, filepath.Join(folder, strings.Repeat("n", 300))); state != NotDurable || err == nil {
		t.Errorf("the name is too long: %v, %v", state, err)
	}
	handle := hold(t, temporary)
	state, err := PublishNoReplace(temporary, filepath.Join(folder, "second"))
	_ = windows.CloseHandle(handle)
	if state != NotDurable || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("held for ever: %v, %v", state, err)
	}
	handle = hold(t, temporary)
	time.AfterFunc(waitForHeld/4, func() { _ = windows.CloseHandle(handle) })
	if state, err := PublishNoReplace(temporary, filepath.Join(folder, "second")); state != Durable || err != nil {
		t.Errorf("held for a moment: %v, %v", state, err)
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "own" {
		t.Errorf("the file with the name: %q, %v", content, err)
	}
	if state, err := PublishNoReplace(filepath.Join(folder, "gone"), filepath.Join(folder, "third")); state != Ambiguous || !errors.Is(err, ErrAmbiguous) {
		t.Errorf("the unfinished file is gone: %v, %v", state, err)
	}
}
