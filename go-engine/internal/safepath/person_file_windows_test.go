// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A test can set only this one of the attributes for a file whose content is elsewhere.
func TestAFileThatWindowsCallsOffline(t *testing.T) {
	path := personFile(t, "content")
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(name, attributeOffline); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyPersonFile(context.Background(), path, io.Discard, nil); !errors.Is(err, ErrCloudOnly) {
		t.Errorf("err = %v", err)
	}
}

func TestAJunctionLeadsElsewhere(t *testing.T) {
	folder := t.TempDir()
	junction := filepath.Join(folder, "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, t.TempDir()).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	info, err := os.Lstat(junction)
	if err != nil || !LeadsElsewhere(junction, info) {
		t.Errorf("a junction is not taken for one: %v", err)
	}
	if info, err = os.Lstat(folder); err != nil || LeadsElsewhere(folder, info) {
		t.Errorf("a folder is taken for a junction: %v", err)
	}
}

func TestALongPathIsLiteral(t *testing.T) {
	folder := filepath.Join(t.TempDir(), strings.Repeat("long", 40), strings.Repeat("path", 40))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "file")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(LiteralPath(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windows.GetFileAttributes(name); err != nil {
		t.Errorf("Windows does not find it: %v", err)
	}
	if _, err := reparseTag(path); err != nil {
		t.Errorf("no tag: %v", err)
	}
}
