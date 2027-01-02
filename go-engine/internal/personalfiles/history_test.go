// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// foundCopies gives the copies on the disk of the test, as the new computer finds them.
func (w *world) foundCopies() []CopyReport {
	w.t.Helper()
	return w.find(w.new, "").Disks[1].Copies
}

// Each setup file names one run, and the next run goes on in the same folder. So the copy says
// all its runs.
func TestACopyNamesAllItsRuns(t *testing.T) {
	w := newWorld(t)
	var want []string
	for _, content := range []string{"1", "12", "123"} {
		w.write(w.old, "Documents/a.txt", content)
		want = slices.Insert(want, 0, w.copy().RunID)
	}
	copies := w.foundCopies()
	if len(copies) != 1 || !slices.Equal(copies[0].RunIDs, want) || !copies[0].RunIDsWhole || copies[0].RunID != want[0] {
		t.Fatalf("copies = %+v, want the runs %v", copies, want)
	}

	// A folder that somebody copied by hand has the same runs, until the old computer goes on in one of them.
	must(t, os.CopyFS(w.folder()+" copied by hand", os.DirFS(w.folder())))
	if copies = w.foundCopies(); len(copies) != 2 || !slices.Equal(copies[0].RunIDs, want) || !slices.Equal(copies[1].RunIDs, want) {
		t.Errorf("both copies = %+v", copies)
	}
}

func TestACopyThatCannotNameAllItsRuns(t *testing.T) {
	for _, test := range []struct {
		name     string
		damage   func(w *world)
		readable bool
		left     []int // of the three runs
	}{
		{"the first line of an earlier list is damaged", func(w *world) { must(w.t, os.WriteFile(w.list(1), []byte("no list\n"), 0o600)) }, true, []int{3, 2}},
		{"an earlier list is gone", func(w *world) { must(w.t, os.Remove(w.list(2))) }, true, []int{3, 1}},
		{"the newest list is damaged", func(w *world) { must(w.t, os.WriteFile(w.list(3), nil, 0o600)) }, false, []int{2, 1}},
		{"the newest list is gone, and its setup is there", func(w *world) {
			writeFile(w.t, filepath.Join(w.folder(), setupName(3)), "a setup")
			must(w.t, os.Remove(w.list(3)))
		}, true, []int{2, 1}},
		{"all lists are gone", func(w *world) {
			writeFile(w.t, filepath.Join(w.folder(), setupName(3)), "a setup")
			for i := range 3 {
				must(w.t, os.Remove(w.list(i+1)))
			}
		}, false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			w.write(w.old, "Documents/a.txt", "1")
			runs := []string{w.copy().RunID, w.copy().RunID, w.copy().RunID}
			test.damage(w)
			want := []string{}
			for _, number := range test.left {
				want = append(want, runs[number-1])
			}
			copies := w.foundCopies()
			if len(copies) != 1 || copies[0].Readable != test.readable || copies[0].RunIDsWhole || !slices.Equal(copies[0].RunIDs, want) {
				t.Errorf("copies = %+v, want the runs %v", copies, want)
			}
		})
	}
}

func TestACopyWithMoreRunsThanItNames(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "1")
	first := w.copy().RunID
	for number := 2; number <= maxRunIDs+1; number++ {
		list, err := openLines(w.list(number), os.O_CREATE|os.O_EXCL)
		must(t, err)
		must(t, list.addNow(&record{Type: "list", Format: listFormat, Version: 1, Run: newRunID(), Chosen: &Count{}}))
		must(t, list.file.Close())
	}
	copies := w.foundCopies()
	if len(copies) != 1 || len(copies[0].RunIDs) != maxRunIDs || copies[0].RunIDsWhole || slices.Contains(copies[0].RunIDs, first) || copies[0].Runs != maxRunIDs+1 {
		t.Errorf("copies = %+v", copies)
	}
}

// Nobody can look into this folder, so nobody can say that it holds no copy.
func TestAFolderThatNobodyCanLookInto(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "1"})
	must(t, os.Mkdir(filepath.Join(w.disk, diskFolder, "holiday"), 0o755))
	must(t, os.Chmod(w.folder(), 0))
	defer func() { _ = os.Chmod(w.folder(), 0o755) }()
	if _, err := os.ReadDir(w.folder()); err == nil {
		t.Skip("this system lets everybody look into it")
	}
	if copies := w.foundCopies(); len(copies) != 1 || copies[0].Readable || copies[0].RunIDsWhole || copies[0].RunIDs == nil {
		t.Errorf("copies = %+v", copies)
	}
}
