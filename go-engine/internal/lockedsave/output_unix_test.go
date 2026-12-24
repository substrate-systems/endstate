// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

func TestOnlyThePersonReadsTheUnlockedFile(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	defer unix.Umask(unix.Umask(0)) // the system takes no rights away by itself
	looks := 0
	defer checkpoint.Observe(func(step, path string) {
		looks++
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", step, info, err)
		}
	})()
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave); err != nil || looks != 3 {
		t.Errorf("%v after %d looks", err, looks)
	}
}

func TestALinkIsATakenName(t *testing.T) {
	link := filepath.Join(t.TempDir(), "out.endstate")
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	if err := Unlock(lockedFile(t, []byte("content")), link, password, anySave); !errors.Is(err, ErrOutputExists) {
		t.Error(err)
	}
}
