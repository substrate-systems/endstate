// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk && (linux || windows)

package personalfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// The tests in this file use real file systems on disks that are files, and take such a disk
// away without a word to the system. They format those files and need the rights of an
// administrator, so they run only on a runner of GitHub. See docs/testing/pulled-disks.md.

func TestMain(m *testing.M) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		fmt.Fprintln(os.Stderr, "these tests format disks: they run only on a runner of GitHub")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// diskWorld is a world whose disk is a real one, with the real flushes and the real reading.
func diskWorld(t *testing.T, fileSystem string) (*world, *pulledDisk) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	disk := newPulledDisk(t, fileSystem)
	w := &world{t: t, root: root, disk: disk.path, room: 100 << 20, free: 1 << 40}
	w.old, w.new = w.computer("old", "Old laptop", "Anna"), w.computer("new", "New laptop", "Anna")
	for _, c := range []*Computer{w.old, w.new} {
		c.readBack, c.canCheck, c.connection = nil, nil, nil
	}
	return w, disk
}

func (w *world) manyFiles() {
	for i := range 40 {
		w.write(w.old, fmt.Sprintf("Documents/letters %d/letter %02d.txt", i%4, i), strings.Repeat(fmt.Sprintf("line %d\n", i), 1+i*31))
	}
	for i := range 4 {
		w.write(w.old, fmt.Sprintf("Pictures/Sömmar/a long name of a photo %d.jpg", i), strings.Repeat(fmt.Sprintf("%06d ", i), 200_000))
	}
}

func eachFileSystem(t *testing.T, test func(t *testing.T, fileSystem string)) {
	for _, fileSystem := range realFileSystems {
		t.Run(fileSystem, func(t *testing.T) { test(t, fileSystem) })
	}
}

// What brings the name of a file to the disk? The way of the engine must, and so must a flush
// of the volume, which comes before the last line of a list. The others are only written down.
func TestWhatBringsANameToTheDisk(t *testing.T) {
	type way struct {
		name    string
		relied  bool // the engine takes the word of this one
		flushes func(top, folder, file string) error
	}
	ways := []way{
		{"nothing more", false, func(string, string, string) error { return nil }},
		{"the file once more", false, func(_, _, file string) error { return durable.SyncFile(file) }},
		{"the top folder", false, func(top, _, _ string) error { return durable.SyncDirectory(top) }},
		{"its folder", false, func(top, folder, _ string) error {
			return errors.Join(durable.SyncDirectory(folder), durable.SyncDirectory(filepath.Dir(folder)))
		}},
		{"the volume", true, func(top, _, _ string) error { return flushVolume(top) }},
		{"the way of the engine", true, func(string, string, string) error { return nil }},
	}
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		for _, way := range ways {
			t.Run(way.name, func(t *testing.T) {
				rename := os.Rename
				if way.name == "the way of the engine" {
					rename = durable.RenameNoReplace
				}
				disk := newPulledDisk(t, fileSystem)
				old := filepath.Join(disk.path, "there", "deep")
				must(t, os.MkdirAll(old, 0o755))
				disk.eject()
				disk.attach()
				fresh := filepath.Join(disk.path, "there", "new")
				must(t, os.Mkdir(fresh, 0o755))
				var refused error
				for _, folder := range []string{old, fresh} {
					temporary, file := filepath.Join(folder, "unfinished"), filepath.Join(folder, "photo.txt")
					must(t, os.WriteFile(temporary, []byte("content"), 0o644))
					must(t, durable.SyncFile(temporary))
					must(t, rename(temporary, file))
					refused = errors.Join(refused, way.flushes(disk.path, folder, file))
				}
				how := disk.cut()
				there := 0
				for _, folder := range []string{old, fresh} {
					if data, err := os.ReadFile(filepath.Join(folder, "photo.txt")); err == nil && string(data) == "content" {
						there++
					}
				}
				t.Logf("PROOF %s, %s: answer %v, %d of 2 files after %s", fileSystem, way.name, refused, there, how)
				if way.relied && refused == nil && there != 2 {
					t.Error("the system said that the names are on the disk")
				}
			})
		}
	})
}

// "Complete" is a promise about the disk alone: pulled at that moment, it holds everything.
func TestADiskThatIsPulledAfterComplete(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		w, disk := diskWorld(t, fileSystem)
		w.manyFiles()
		want := tree(t, w.old.Home)
		result := w.copy()
		t.Logf("PROOF %s: %s, check %s, warnings %v", fileSystem, result.State, result.Check, result.Warnings)
		if result.State != StateComplete {
			if len(result.Warnings) == 0 {
				t.Errorf("no word about why: %+v", result)
			}
			// The person takes the disk out as they should, and connects it again.
			disk.eject()
			disk.attach()
			result = w.copy()
			t.Logf("PROOF %s, connected again: %s, check %s, warnings %v", fileSystem, result.State, result.Check, result.Warnings)
		}
		how := disk.cut()
		broken := w.brokenOnDisk()
		t.Logf("PROOF %s: %d of %d files are not there after %s", fileSystem, len(broken), len(want), how)
		if result.State != StateComplete {
			t.Errorf("never complete on this file system: %+v", result)
			return
		}
		if len(broken) > 0 {
			t.Errorf("complete, but not on the disk: %v", broken)
		}
		if brought := w.restore(); brought.State != StateComplete {
			t.Errorf("the new computer = %+v", brought)
		}
		sameTree(t, "the new computer", tree(t, w.new.Home), want)
	})
}

// A second run replaces files that the first one brought. The new versions must be on the disk too.
func TestADiskThatIsPulledAfterASecondRun(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		w, disk := diskWorld(t, fileSystem)
		w.manyFiles()
		w.copy()
		disk.eject()
		disk.attach()
		for i := range 10 {
			w.write(w.old, fmt.Sprintf("Documents/letters %d/letter %02d.txt", i%4, i), strings.Repeat(fmt.Sprintf("LINE %d\n", i), 1+i*31))
		}
		w.write(w.old, "Documents/a new folder/below/letter.txt", "new")
		result := w.copy()
		if result.State != StateComplete {
			disk.eject()
			disk.attach()
			result = w.copy()
		}
		how := disk.cut()
		broken := w.brokenOnDisk()
		t.Logf("PROOF %s, second run: %s, %d files are not there after %s", fileSystem, result.State, len(broken), how)
		if result.State != StateComplete || len(broken) > 0 {
			t.Errorf("%+v, not on the disk: %v", result, broken)
		}
		w.restore()
		sameTree(t, "the new computer", tree(t, w.new.Home), tree(t, w.old.Home))
	})
}

// A disk that is pulled while a run writes: the list names no file that is not there, and the
// next run finishes the work.
func TestADiskThatIsPulledWhileACopyRuns(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		for _, at := range []struct {
			step string
			n    int
		}{{"copied", 5}, {"listed", 9}, {"named", 9}, {"list-named", 1}, {"check-written", 1}} {
			t.Run(fmt.Sprintf("%s %d", at.step, at.n), func(t *testing.T) {
				w, disk := diskWorld(t, fileSystem)
				w.manyFiles()
				how := ""
				count := 0
				stop := checkpoint.Observe(func(step, _ string) {
					if step == at.step {
						if count++; count == at.n {
							how = disk.cut()
							panic(killed{step})
						}
					}
				})
				func() {
					defer func() { _ = recover() }()
					_, _ = w.tryCopy(w.old)
				}()
				stop()
				if how == "" {
					t.Fatal("the run did not come to this step")
				}
				listed := 0
				if numbers, err := listNumbers(w.folder()); err == nil && len(numbers) > 0 {
					broken := w.brokenOnDisk()
					t.Logf("PROOF %s, %s %d: the list names %d files that are not there, after %s", fileSystem, at.step, at.n, len(broken), how)
					listed = len(broken)
				}
				result := w.copy()
				t.Logf("PROOF %s, %s %d, next run: %s, copied %d, kept %d, warnings %v", fileSystem, at.step, at.n, result.State, result.Copied.Files, result.Kept.Files, result.Warnings)
				if listed > 0 && result.Copied.Files < int64(listed) {
					t.Errorf("the next run did not bring them: %+v", result)
				}
				if len(result.NotCopied) > 0 || len(result.NotOnDisk) > 0 {
					t.Errorf("the next run = %+v", result)
				}
				if broken := w.brokenOnDisk(); len(broken) > 0 {
					t.Errorf("not on the disk: %v", broken)
				}
				w.restore()
				sameTree(t, "the new computer", tree(t, w.new.Home), tree(t, w.old.Home))
			})
		}
	})
}
