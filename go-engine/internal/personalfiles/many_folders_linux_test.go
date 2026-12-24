// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk

package personalfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"golang.org/x/sys/unix"
)

// What does the flush of the volume after each new folder cost?
func TestADiskThatIsPulledWithManyFolders(t *testing.T) {
	const folders = 10000
	for _, fileSystem := range []string{"exfat", "ntfs3", "ext4"} {
		for _, volumes := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, volume flush %v", fileSystem, volumes), func(t *testing.T) {
				w, disk := makeWorld(t), newPulledDisk(t, fileSystem)
				w.disk = disk.path
				for i := range folders {
					w.write(w.old, fmt.Sprintf("Documents/%03d/%05d/letter.txt", i/100, i), "a letter")
				}
				unix.Sync()
				small, whole, inWhole := 0, 0, time.Duration(0)
				defer checkpoint.FlushInstead(func(path string, volume bool) error {
					descriptor, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC, 0)
					if err != nil {
						return err
					}
					defer unix.Close(descriptor)
					if !volume {
						small++
						return unix.Fsync(descriptor)
					}
					if !volumes {
						return durable.ErrNoVolumeSync
					}
					whole++
					start := time.Now()
					defer func() { inWhole += time.Since(start) }()
					return unix.Syncfs(descriptor)
				})()
				start := time.Now()
				result := w.copy()
				t.Logf("PROOF many folders, %s, volume flush %v: %s, %d files, %v in all, %d flushes of one file or folder, %d of the volume, %v in these", fileSystem, volumes, result.State, result.Copied.Files, time.Since(start).Round(time.Millisecond), small, whole, inWhole.Round(time.Millisecond))
				if _, err := os.Stat(filepath.Join(w.folder(), filesFolder, "Documents")); err != nil {
					t.Error(err)
				}
			})
		}
	}
}
