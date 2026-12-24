// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

const german = 0x0407

// textOf asks Windows for its own text of an error in one language.
func textOf(number windows.Errno, language uint32) (string, error) {
	text := make([]uint16, 1024)
	size, err := windows.FormatMessage(windows.FORMAT_MESSAGE_FROM_SYSTEM|windows.FORMAT_MESSAGE_IGNORE_INSERTS, 0, uint32(number), language, text, nil)
	return strings.TrimSpace(windows.UTF16ToString(text[:size])), err
}

// TestWhatWindowsAnswersForAnOpenFile writes to the log which error Windows gives for each step,
// while another program holds the file, and that the engine knows each one in both languages.
func TestWhatWindowsAnswersForAnOpenFile(t *testing.T) {
	for _, sharing := range []string{"read and write", "none"} {
		folder := t.TempDir()
		writeAll(t, folder, map[string]string{"held": "own", "new": "saved"})
		held, replacement := filepath.Join(folder, "held"), filepath.Join(folder, "new")
		closeFiles := holdOpenSharing(t, sharing, held)
		name, err := windows.UTF16PtrFromString(held)
		if err != nil {
			t.Fatal(err)
		}
		file, openErr := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
		t.Logf("PROOF sharing %s, open for reading: %v", sharing, openErr)
		if openErr == nil {
			_ = windows.CloseHandle(file)
		}
		_, readErr := os.ReadFile(held)
		for _, step := range []struct {
			name string
			err  error
		}{
			{"read", readErr},
			{"replace", windows.Rename(replacement, held)},
			{"delete", os.Remove(held)},
		} {
			if step.err == nil {
				if step.name != "read" || sharing == "none" {
					t.Errorf("sharing %s, %s: Windows did it", sharing, step.name)
				}
				t.Logf("PROOF sharing %s, %s: allowed", sharing, step.name)
				continue
			}
			var number windows.Errno
			if !errors.As(step.err, &number) {
				t.Fatalf("sharing %s, %s: %v has no number", sharing, step.name, step.err)
			}
			t.Logf("PROOF sharing %s, %s: error %d, %q", sharing, step.name, uint32(number), number.Error())
			if !fileHeldOpen(step.err, held) {
				t.Errorf("sharing %s, %s: not known as an open file", sharing, step.name)
			}
			text, err := textOf(number, german)
			if err != nil {
				t.Logf("PROOF sharing %s, %s: this Windows has no German text: %v", sharing, step.name, err)
				continue
			}
			t.Logf("PROOF sharing %s, %s: German text of Windows %q", sharing, step.name, text)
			if !fileHeldOpen(textInALanguage{text, number}, held) {
				t.Errorf("sharing %s, %s: not known as an open file with the German text", sharing, step.name)
			}
		}
		closeFiles()
		if got, err := os.ReadFile(held); err != nil || string(got) != "own" {
			t.Errorf("sharing %s: the file has %q, %v", sharing, got, err)
		}
	}
}
