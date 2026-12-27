// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestFolderBirthTimeIsTheOneOfTheFolder(t *testing.T) {
	folder := makeFolder(t, t.TempDir(), "stable")
	var stat unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, folder, 0, unix.STATX_BTIME, &stat); err != nil {
		t.Fatal(err)
	}
	var want time.Time // a file system without creation times
	if stat.Mask&unix.STATX_BTIME != 0 {
		want = time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec))
	}
	if err := os.Chtimes(folder, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := folderBirthTime(folder); !got.Equal(want) {
		t.Errorf("creation time = %v, want %v", got, want)
	}

	file := filepath.Join(folder, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, link, filepath.Join(folder, "missing")} {
		if got := folderBirthTime(path); !got.IsZero() {
			t.Errorf("creation time of %s = %v, want none", path, got)
		}
	}
}
