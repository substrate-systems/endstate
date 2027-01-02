// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/ptytest"
	"golang.org/x/sys/unix"
)

func TestTheUnfinishedFileIsInNoFolder(t *testing.T) {
	locked, folder, looks := lockedFile(t, []byte("content")), t.TempDir(), 0
	defer checkpoint.Observe(func(step, _ string) {
		if left := names(t, folder); step != "named" && len(left) != 0 {
			t.Errorf("%s: %v", step, left)
		}
		if step != "work" {
			looks++
		}
	})()
	err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, func(path string) error {
		t.Errorf("the person is told of %s, and nothing can stay", path)
		return nil
	})
	if err != nil || looks != 4 {
		t.Errorf("%v after %d looks", err, looks)
	}
}

func TestWhichDisksKeepRights(t *testing.T) {
	for _, disk := range []struct {
		name  string
		kind  uint32
		major uint32
		want  error
	}{
		{"ext4", unix.EXT4_SUPER_MAGIC, 259, nil},
		{"btrfs", unix.BTRFS_SUPER_MAGIC, 0, nil},
		{"zfs", zfs, 0, nil},
		{"tmpfs", unix.TMPFS_MAGIC, 0, nil},
		{"the disk of a container", unix.OVERLAYFS_SUPER_MAGIC, 0, nil},
		{"a disk that this test does not know", 0x1234567, 8, nil},
		{"FAT that lets in only this person", unix.MSDOS_SUPER_MAGIC, 8, nil}, // the mode said so before
		{"nfs", unix.NFS_SUPER_MAGIC, 0, errDisk},
		{"smb", unix.SMB2_SUPER_MAGIC, 0, errDisk},
		{"a folder of Windows", 0x01021997, 0, errDisk}, // 9p
		{"a network folder that this test does not know", 0x1234567, 0, errDisk},
		{"sshfs", unix.FUSE_SUPER_MAGIC, 0, errDisk},
		{"ntfs-3g", unix.FUSE_SUPER_MAGIC, 8, errDisk},
	} {
		about := unix.Statfs_t{}
		about.Type = int64(disk.kind)
		if err := keepsRights(&unix.Stat_t{Dev: unix.Mkdev(disk.major, 1)}, &about); err != disk.want {
			t.Errorf("%s: %v, want %v", disk.name, err, disk.want)
		}
	}
}

// whenLinking lets a nameless file get its name in another way.
func whenLinking(t *testing.T, link func(file *os.File, target int, name string) error) {
	t.Helper()
	before := linkNameless
	t.Cleanup(func() { linkNameless = before })
	linkNameless = link
}

// The disk makes a file without a name, and cannot give it one later. So the run copies it.
func TestADiskThatGivesANamelessFileNoName(t *testing.T) {
	content := pattern(2*part + 7)
	locked := lockedFile(t, content)
	whenLinking(t, func(*os.File, int, string) error { return unix.EPERM })
	for name, late := range map[string]string{"free": "", "taken": "of another program"} {
		folder := t.TempDir()
		out := filepath.Join(folder, "out.endstate")
		var told []string
		flush, flushed := syncFile, ""
		syncFile = func(file *os.File) error {
			if absent(out) {
				flushed = file.Name()
			}
			return flush(file)
		}
		stop := checkpoint.Observe(func(step, path string) {
			if step == "opened" && late != "" && !strings.HasPrefix(path, "/proc/") {
				write(t, out, []byte(late))
			}
		})
		err := Unlock(locked, out, password, anySave, func(path string) error { told = append(told, path); return nil })
		stop()
		syncFile = flush
		if late == "" && filepath.Base(flushed) != unfinished {
			t.Errorf("the last flush before the name is one of %q", flushed)
		}
		if late == "" && (err != nil || !slices.Equal(read(t, out), content)) || late != "" && (!errors.Is(err, ErrOutputExists) || string(read(t, out)) != late) {
			t.Errorf("%s: %v", name, err)
		}
		if left := names(t, folder); !slices.Equal(left, []string{"out.endstate"}) {
			t.Errorf("%s: left %v", name, left)
		}
		if len(told) != 1 || filepath.Dir(filepath.Dir(told[0])) != folder {
			t.Errorf("%s: told of %v", name, told)
		}
	}
}

// A network disk gives the name and answers something else, or goes away with an open answer.
func TestANamelessFileThatGetsItsNameWithoutAWord(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	whenLinking(t, func(file *os.File, target int, name string) error {
		return errors.Join(giveNameless(file, target, name), unix.EEXIST)
	})
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil || !slices.Equal(names(t, folder), []string{"out.endstate"}) {
		t.Errorf("%v, left %v", err, names(t, folder))
	}

	// Something has the name, and the disk does not say that it is this file.
	out := filepath.Join(t.TempDir(), "out.endstate")
	whenLinking(t, func(*os.File, int, string) error {
		write(t, out, []byte("content"))
		return unix.EIO
	})
	tellsWhatIsLeft(t, Unlock(locked, out, password, anySave, nil), out)

	parent := t.TempDir()
	folder = filepath.Join(parent, "disk")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	out = filepath.Join(folder, "out.endstate")
	whenLinking(t, func(file *os.File, target int, name string) error {
		return errors.Join(giveNameless(file, target, name), os.Rename(folder, filepath.Join(parent, "away")), unix.EIO)
	})
	tellsWhatIsLeft(t, Unlock(locked, out, password, anySave, nil), out)
}

// The person presses Ctrl-C in the window, or closes it.
func TestAPersonEndsARunInItsWindow(t *testing.T) { onEachDisk(t, aPersonEndsARun) }

func aPersonEndsARun(t *testing.T) {
	locked := lockedFile(t, pattern(2*part))
	for name, end := range map[string]func(*ptytest.Terminal){
		"Ctrl-C":            func(w *ptytest.Terminal) { w.Type("\x03") },
		"the closed window": (*ptytest.Terminal).Close,
	} {
		folder := t.TempDir()
		window := ptytest.Start(t, ended("unlock", locked, filepath.Join(folder, "out.endstate"), "written"))
		window.WaitFor("at written", 1)
		end(window)
		_ = window.Wait()
		if left := names(t, folder); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
		if name == "Ctrl-C" {
			window.WaitFor("ended with "+ErrStopped.Error(), 1)
		}
	}
}
