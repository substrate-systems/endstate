// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

const (
	heldFiles   = "ENDSTATE_TEST_HELD_FILES"
	heldSharing = "ENDSTATE_TEST_HELD_SHARING"
)

// TestHoldsFilesOpen is the other program. It holds the files until its input ends.
func TestHoldsFilesOpen(t *testing.T) {
	list := os.Getenv(heldFiles)
	if list == "" {
		t.Skip("only for the process that another test starts")
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if os.Getenv(heldSharing) == "none" {
		share = 0
	}
	for _, path := range strings.Split(list, "|") {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			t.Fatal(err)
		}
		file, err := windows.CreateFile(name, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if share == 0 {
			// A lock stops every read, also where the system lets another program open the file.
			if err := windows.LockFileEx(file, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, new(windows.Overlapped)); err != nil {
				t.Fatal(err)
			}
		}
	}
	fmt.Println("held")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// holdOpen has another process hold paths open as most programs do: others may read and write
// them, but not replace or delete them.
func holdOpen(t *testing.T, paths ...string) (closeFiles func()) {
	t.Helper()
	return holdOpenSharing(t, "read and write", paths...)
}

func holdOpenSharing(t *testing.T, sharing string, paths ...string) (closeFiles func()) {
	t.Helper()
	process := exec.Command(os.Args[0], "-test.run=^TestHoldsFilesOpen$")
	process.Stderr = os.Stderr
	process.Env = append(os.Environ(), heldFiles+"="+strings.Join(paths, "|"), heldSharing+"="+sharing)
	input, err := process.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	closed := false
	closeFiles = func() {
		if !closed {
			closed = true
			_ = input.Close()
			_, _ = io.Copy(io.Discard, output)
			_ = process.Wait()
		}
	}
	t.Cleanup(closeFiles)
	reader := bufio.NewReader(output)
	if line, err := reader.ReadString('\n'); strings.TrimSpace(line) != "held" {
		rest, _ := io.ReadAll(reader)
		t.Fatalf("the other program says %q%s, %v", line, rest, err)
	}
	return closeFiles
}

// A program that shares nothing refuses the copy for the undo already, so nothing is written.
func TestAFileThatNobodyElseMayReadStopsTheEntry(t *testing.T) {
	setup, target := t.TempDir(), filepath.Join(t.TempDir(), "app")
	writeAll(t, filepath.Join(setup, "app"), map[string]string{"free": "saved", "busy/one": "saved"})
	writeAll(t, target, map[string]string{"free": "own", "busy/one": "own"})
	closeFiles := holdOpenSharing(t, "none", filepath.Join(target, "busy", "one"))
	results, err := RunRestore([]RestoreAction{{Type: "copy", Source: "app", Target: target}},
		RestoreOptions{ManifestDir: setup, BackupDir: t.TempDir(), RunID: "run"}, nil)
	closeFiles()
	if err != nil || len(results) != 1 || results[0].Status != "failed" ||
		results[0].Error != `busy/one is open in another program. Close it and set up again.` {
		t.Fatalf("results = %+v, %v", results, err)
	}
	expectFiles(t, "after the run", target, map[string]string{"free": "own", "busy/one": "own"})
}

// textInALanguage is an error of Windows with the text that a person of that language gets.
type textInALanguage struct {
	text   string
	number windows.Errno
}

func (e textInALanguage) Error() string { return e.text }
func (e textInALanguage) Unwrap() error { return e.number }

// The number decides, not the text.
func TestAnOpenFileIsKnownByTheNumberInEachLanguage(t *testing.T) {
	folder := t.TempDir()
	writeAll(t, folder, map[string]string{"open": "own", "closed": "own"})
	open, closed := filepath.Join(folder, "open"), filepath.Join(folder, "closed")
	holdOpen(t, open)
	for _, test := range []struct {
		name string
		err  error
		path string
		want bool
	}{
		{"sharing, English", textInALanguage{"The process cannot access the file because it is being used by another process.", windows.ERROR_SHARING_VIOLATION}, open, true},
		{"sharing, German", textInALanguage{"Der Prozess kann nicht auf die Datei zugreifen, da sie von einem anderen Prozess verwendet wird.", windows.ERROR_SHARING_VIOLATION}, open, true},
		{"lock, German", textInALanguage{"Der Prozess kann nicht auf die Datei zugreifen, da ein anderer Prozess einen Teil der Datei gesperrt hat.", windows.ERROR_LOCK_VIOLATION}, open, true},
		{"denied, open, English", textInALanguage{"Access is denied.", windows.ERROR_ACCESS_DENIED}, open, true},
		{"denied, open, German", textInALanguage{"Zugriff verweigert", windows.ERROR_ACCESS_DENIED}, open, true},
		{"denied, not open", textInALanguage{"Zugriff verweigert", windows.ERROR_ACCESS_DENIED}, closed, false},
		{"denied, no file", windows.ERROR_ACCESS_DENIED, filepath.Join(folder, "none"), false},
		{"the text alone", errors.New("being used by another process: sharing violation, locked"), open, false},
		{"another number", windows.ERROR_DISK_FULL, open, false},
	} {
		if got := fileHeldOpen(fmt.Errorf("replace: %w", test.err), test.path); got != test.want {
			t.Errorf("%s: held open = %v, want %v", test.name, got, test.want)
		}
	}
}
