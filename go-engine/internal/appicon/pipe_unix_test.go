//go:build unix

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe without a writer would hold the reader up for ever, and /dev/zero never ends.
func TestReadRefusesAPipeAndADevice(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "a.ico")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pipe, "/dev/zero"} {
		done := make(chan error, 1)
		go func() {
			_, err := read(path, 0)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s gives an icon", path)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s holds the reader up", path)
		}
	}
}
