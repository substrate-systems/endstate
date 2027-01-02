// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A drive that is mounted on a folder leaves that folder empty when it is off.
func TestAnEmptyFolderOfADriveThatIsOff(t *testing.T) {
	const documents = 1
	for _, test := range []struct {
		name         string
		place, mount string // below the test; an empty mount stands for none
		mounted      bool
		file         string
		state        string // of the place
		away, empty  bool
	}{
		{name: "the folder is the mount point", place: "home/Documents", mount: "home/Documents", state: "missing", away: true, empty: true},
		{name: "a file of the system does not count", place: "home/Documents", mount: "home/Documents", file: "desktop.ini", state: "missing", away: true, empty: true},
		{name: "the drive is on", place: "home/Documents", mount: "home/Documents", mounted: true, state: "ok"},
		{name: "files lie in the folder of a drive that is off", place: "home/Documents", mount: "home/Documents", file: "a.txt", state: "ok"},
		{name: "no drive in the home folder", place: "home/Documents", state: "ok"},
		{name: "a drive around the folder", place: "home/data/Documents", mount: "home/data", state: "missing", away: true, empty: true},
		{name: "out of the home folder, and nobody knows a drive", place: "music", state: "missing", away: true, empty: true},
		{name: "out of the home folder, on a drive that is on", place: "mnt/music", mount: "mnt", mounted: true, state: "ok"},
		{name: "another drive is off", place: "home/Documents", mount: "home/Doc", state: "ok"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			at := func(path string) string { return filepath.Join(filepath.Dir(w.old.Home), filepath.FromSlash(path)) }
			w.old.Places[documents].Path = at(test.place)
			must(t, os.MkdirAll(at(test.place), 0o755))
			if test.file != "" {
				writeFile(t, filepath.Join(at(test.place), test.file), "x")
			}
			w.write(w.old, "Pictures/b.jpg", "b")
			w.old.Mounts = func() (known, now []string) {
				now = []string{string(filepath.Separator), filepath.Dir(w.old.Home)}
				if test.mount != "" {
					known = []string{at(test.mount)}
				}
				if test.mounted {
					now = append(now, at(test.mount))
				}
				return known, now
			}
			scan, err := w.old.Scan(context.Background(), ScanOptions{})
			must(t, err)
			place := scan.Places[slices.IndexFunc(scan.Places, func(p PlaceReport) bool { return p.ID == "documents" })]
			if place.State != test.state || place.Away != test.away || place.Empty != test.empty {
				t.Errorf("scan: %+v", place)
			}
			result := w.copy()
			open := openOf(result.StillOpen)
			missing := slices.IndexFunc(result.PlacesMissing, func(p MissingPlace) bool { return p.ID == "documents" })
			if test.away {
				if result.State != StateIncomplete || !slices.Equal(open, []string{"Documents " + ReasonPlaceMissing}) || missing < 0 || !result.PlacesMissing[missing].Empty {
					t.Errorf("copy: %s, open %v, missing %+v", result.State, open, result.PlacesMissing)
				}
			} else if result.State != StateComplete || len(open) != 0 || missing >= 0 {
				t.Errorf("copy: %s, open %v, missing %+v", result.State, open, result.PlacesMissing)
			}
		})
	}
}

// A missing folder in the home folder is no loss, but not when its drive is off.
func TestAMissingFolderBelowADriveThatIsOff(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Pictures/b.jpg", "b")
	data := filepath.Join(w.old.Home, "data")
	w.old.Places[1].Path = filepath.Join(data, "Documents")
	if result := w.copy(); result.State != StateComplete {
		t.Errorf("without a drive: %+v", result.StillOpen)
	}
	w.old.Mounts = func() ([]string, []string) { return []string{data}, nil }
	if result := w.copy(); result.State != StateIncomplete || result.PlacesMissing[slices.IndexFunc(result.PlacesMissing, func(p MissingPlace) bool { return p.ID == "documents" })].Empty {
		t.Errorf("with a drive that is off: %+v, %+v", result.State, result.PlacesMissing)
	}
}

func TestMountsIn(t *testing.T) {
	known, now := mountsIn("# a comment /x\n\nUUID=1 /home/person/My\\040Music ext4 noauto 0 2\nUUID=2 none swap sw 0 0\n  UUID=3 / btrfs subvol=root 0 0\n",
		"22 1 8:2 / / rw - ext4 /dev/sda2 rw\n23 22 8:3 / /mnt/a rw - ext4 /dev/sda3 rw\n")
	if !slices.Equal(known, []string{filepath.Clean("/home/person/My Music"), filepath.Clean("/")}) || !slices.Equal(now, []string{filepath.Clean("/"), filepath.Clean("/mnt/a")}) {
		t.Errorf("known %q, now %q", known, now)
	}
}

// The person chose this folder by hand, so they know that nothing is in it.
func TestAnEmptyFolderThatThePersonAdded(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Pictures/b.jpg", "b")
	added := filepath.Join(w.root, "Projects")
	must(t, os.MkdirAll(added, 0o755))
	w.old.Mounts = func() (known, now []string) { return []string{added}, []string{string(filepath.Separator)} }
	if result := w.copy(func(o *CopyOptions) { o.Added = []string{added} }); result.State != StateComplete || len(result.StillOpen) != 0 {
		t.Errorf("copy: %s, open %v, missing %+v", result.State, openOf(result.StillOpen), result.PlacesMissing)
	}
}
