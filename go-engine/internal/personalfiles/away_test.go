// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// "Complete" means one thing: everything that the person ever chose, and that the engine can
// know of, is on the disk now and was looked at now. The tests in this file go through the ways
// in which a place or a file can be away, on each of the sides, times what a run is asked for.

// away does to one file, or to the folder with it, what a person or a drive can do.
type away struct {
	name  string
	place bool // the whole place is not there
	file  bool // the file has not its old name with its old bytes
	do    func(t *testing.T, place, file string)
}

func moveAway(t *testing.T, path string) { must(t, os.Rename(path, path+" away")) }

var waysOfAFile = []away{
	{name: "there", do: func(*testing.T, string, string) {}},
	{name: "deleted", file: true, do: func(t *testing.T, _, file string) { must(t, os.Remove(file)) }},
	{name: "renamed", file: true, do: func(t *testing.T, _, file string) { must(t, os.Rename(file, file+".new.txt")) }},
	{name: "moved", file: true, do: func(t *testing.T, place, file string) {
		must(t, os.Rename(file, filepath.Join(place, "moved.txt")))
	}},
	{name: "changed with the same size", file: true, do: func(t *testing.T, _, file string) {
		info, err := os.Stat(file)
		must(t, err)
		data, err := os.ReadFile(file)
		must(t, err)
		must(t, os.WriteFile(file, []byte(strings.ToUpper(string(data))), 0o644))
		must(t, os.Chtimes(file, info.ModTime(), info.ModTime()))
	}},
	{name: "with a deleted folder", file: true, do: func(t *testing.T, _, file string) { must(t, os.RemoveAll(filepath.Dir(file))) }},
	{name: "on a drive that is off", place: true, file: true, do: func(t *testing.T, place, _ string) { moveAway(t, place) }},
	{name: "in a place that is a file now", place: true, file: true, do: func(t *testing.T, place, _ string) {
		moveAway(t, place)
		writeFile(t, place, "a file")
	}},
	{name: "in a deleted place", place: true, file: true, do: func(t *testing.T, place, _ string) { must(t, os.RemoveAll(place)) }},
}

// awayWorld has two usual places and an added one, each with files.
func awayWorld(t *testing.T) (w *world, work string) { return fillAway(newWorld(t)) }

func fillAway(w *world) (_ *world, work string) {
	for path, content := range map[string]string{"Documents/a.txt": "letter", "Documents/deep/b.txt": "only copy", "Pictures/c.jpg": "photo", "Work/deep/b.txt": "job copy", "Work/w.txt": "job"} {
		w.write(w.old, path, content)
	}
	return w, filepath.Join(w.old.Home, "Work")
}

// brokenOnDisk gives each path of the lists whose newest version the disk does not hold.
func (w *world) brokenOnDisk() []string {
	x, err := readCopy(context.Background(), w.folder(), nil)
	must(w.t, err)
	out := []string{}
	for path, versions := range x.files {
		data, err := os.ReadFile(filepath.Join(w.folder(), filesFolder, filepath.FromSlash(versions[0].stored)))
		if err != nil || sumOf(string(data)) != versions[0].sha256 {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}

func named(lists ...[]LeftOut) (all []string) {
	for _, list := range lists {
		for _, one := range list {
			for _, path := range one.Examples {
				all = append(all, filepath.ToSlash(path))
			}
		}
	}
	return all
}

func namesPath(list []string, path string) bool {
	return slices.ContainsFunc(list, func(one string) bool { return one == path || strings.HasSuffix(one, "/"+path) })
}

func TestWhatIsAwayWhenACopyRuns(t *testing.T) {
	t.Cleanup(checkpoint.WithoutFlush())
	type mode struct {
		name  string
		asks  []string // the places that the person names
		takes []string // the starts that the run looks at
		added bool
	}
	modes := []mode{
		{name: "full run", takes: []string{"Documents", "Pictures"}},
		{name: "--only the place", asks: []string{"documents"}, takes: []string{"Documents"}},
		{name: "--only another", asks: []string{"pictures"}, takes: []string{"Pictures"}},
		{name: "--add", takes: []string{"Documents", "Pictures", "Other folders/Work"}, added: true},
	}
	for _, start := range []string{"Documents", "Other folders/Work"} {
		for _, here := range waysOfAFile {
			for _, disk := range waysOfAFile {
				if runtime.GOOS != "linux" && here.name != "there" && disk.name != "there" {
					continue // two at once are the same code on each system, and take minutes on a slow one
				}
				for _, how := range modes {
					for _, sure := range []bool{true, false} {
						t.Run(fmt.Sprintf("%s/%s/on the disk %s/%s/sure %v", start, here.name, disk.name, how.name, sure), func(t *testing.T) {
							t.Parallel()
							w, work := fillAway(makeWorld(t))
							if result := w.copy(add(work)); result.State != StateComplete {
								t.Fatalf("the first run = %+v", result)
							}
							place := filepath.Join(w.old.Home, filepath.Base(start))
							here.do(t, place, filepath.Join(place, "deep", "b.txt"))
							stored := filepath.Join(w.folder(), filesFolder, filepath.FromSlash(start))
							disk.do(t, stored, filepath.Join(stored, "deep", "b.txt"))
							if !sure {
								w.old.readBack, w.old.canCheck = fromMemory, func(string) bool { return false }
							}
							options := []func(*CopyOptions){}
							if how.asks != nil {
								options = append(options, only(how.asks...))
							}
							if how.added {
								options = append(options, add(work))
							}
							result, err := w.tryCopy(w.old, options...)
							if how.added && here.place && start != "Documents" {
								// Nothing is claimed: the run does not start without a folder that was asked for.
								if !errors.Is(err, ErrBadFolder) {
									t.Errorf("a folder to add that is away: %+v, %v", result, err)
								}
								return
							}
							must(t, err)

							// First the promise itself, from the disk alone.
							gone := w.brokenOnDisk()
							names := named(result.NotCopied, result.NotOnDisk)
							for _, path := range gone {
								if !namesPath(names, path) && !namesPath(names, strings.TrimPrefix(path, addedFolder+"/")) {
									t.Errorf("%s is not on the disk, and the run does not name it: %v", path, names)
								}
							}
							if len(gone) > 0 && result.State == StateComplete {
								t.Errorf("complete without %v", gone)
							}
							// Then exactly when it can be kept.
							looksAt := slices.Contains(how.takes, start)
							placeAway := looksAt && here.place
							rescued := looksAt && !here.place && (!here.file || here.name == "changed with the same size")
							lost := disk.file && !rescued
							if want := sure && !placeAway && !lost; (result.State == StateComplete) != want {
								t.Errorf("state = %s, want complete %v: %+v", result.State, want, result)
							}
							if lost != (len(result.NotOnDisk) > 0) {
								t.Errorf("not on the disk = %+v, want some %v", result.NotOnDisk, lost)
							}
							if open := slices.Contains(openOf(result.StillOpen), start+" "+ReasonPlaceMissing); open != placeAway {
								t.Errorf("still open = %+v, want the place %v", result.StillOpen, placeAway)
							}
							if sure == (result.Check == checkNotRun) {
								t.Errorf("check = %s", result.Check)
							}
							// The new computer says no more than what is there.
							brought := w.restore()
							if (lost || placeAway) && brought.State == StateComplete {
								t.Errorf("the new computer is complete: %+v", brought)
							}
							if lost && !namesPath(named(brought.NotBrought), start+"/deep/b.txt") {
								t.Errorf("the new computer does not name it: %+v", brought.NotBrought)
							}
							if !lost && !placeAway && brought.State != StateComplete {
								t.Errorf("the new computer = %+v", brought)
							}
						})
					}
				}
			}
		}
	}
}

// The new computer reads the disk after somebody else had it.
func TestWhatIsAwayWhenARestoreRuns(t *testing.T) {
	for _, start := range []string{"Documents", "Other folders/Work"} {
		for _, disk := range waysOfAFile {
			for _, places := range [][]string{nil, {placeID(start)}, {"pictures"}} {
				t.Run(fmt.Sprintf("%s/%s/%v", start, disk.name, places), func(t *testing.T) {
					w, work := awayWorld(t)
					w.copy(add(work))
					stored := filepath.Join(w.folder(), filesFolder, filepath.FromSlash(start))
					disk.do(t, stored, filepath.Join(stored, "deep", "b.txt"))
					result := w.restore(func(o *RestoreOptions) { o.Places = places })
					lost := disk.file && (places == nil || places[0] == placeID(start))
					if (result.State == StateComplete) == lost {
						t.Errorf("state = %s, want complete %v: %+v", result.State, !lost, result)
					}
					if namesPath(named(result.NotBrought), start+"/deep/b.txt") != lost {
						t.Errorf("not brought = %+v", result.NotBrought)
					}
				})
			}
		}
	}
}

// A usual place that never was there is only named. Asked for by its name, it is missing.
func TestAPlaceThatNeverWasThere(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Pictures/c.jpg", "photo")
	ids := func(list []MissingPlace) (out []string) {
		for _, one := range list {
			out = append(out, one.ID)
		}
		return out
	}
	if result := w.copy(); result.State != StateComplete || !slices.Equal(ids(result.PlacesMissing), []string{"desktop", "documents", "music", "videos"}) {
		t.Errorf("a full run = %+v", result)
	}
	brought := w.restore()
	if brought.State != StateComplete || !slices.Equal(brought.NotInCopy, []string{"desktop", "documents", "music", "videos", "downloads"}) {
		t.Errorf("the new computer = %+v", brought)
	}
	brought = w.restore(func(o *RestoreOptions) { o.Places = []string{"documents"} })
	if brought.State != StateIncomplete || !slices.Equal(openOf(brought.StillOpen), []string{"Documents " + ReasonPlaceMissing}) {
		t.Errorf("--only documents on the new computer = %+v", brought)
	}
	brought = w.restore(func(o *RestoreOptions) { o.Places = []string{addedID} })
	if brought.State != StateIncomplete || !slices.Equal(openOf(brought.StillOpen), []string{addedFolder + " " + ReasonPlaceMissing}) {
		t.Errorf("--only added on the new computer = %+v", brought)
	}

	for _, options := range [][]func(*CopyOptions){{only("documents")}, {only("documents"), dry}} {
		result := w.copy(options...)
		if result.State == StateComplete || !slices.Equal(openOf(result.StillOpen), []string{"Documents " + ReasonPlaceMissing}) || result.PlacesMissing[0].Path != filepath.Join(w.old.Home, "Documents") {
			t.Errorf("--only documents = %+v", result)
		}
	}
	// It stays open: the person chose it.
	if result := w.copy(only("pictures")); result.State != StateIncomplete || !slices.Equal(openOf(result.StillOpen), []string{"Documents " + ReasonPlaceMissing}) {
		t.Errorf("--only pictures after it = %+v", result)
	}
	if result := w.copy(only(addedID)); result.State != StateIncomplete || !slices.Contains(openOf(result.StillOpen), addedFolder+" "+ReasonPlaceMissing) {
		t.Errorf("--only added without a folder = %+v", result)
	}
	w.write(w.old, "Documents/a.txt", "a")
	if result := w.copy(); result.State != StateComplete {
		t.Errorf("with the folder = %+v", result)
	}
	if brought := w.restore(); brought.State != StateComplete {
		t.Errorf("the new computer with the folder = %+v", brought)
	}
}

// A dry run reads no file, but names what is not there or has another size.
func TestADryRunLooksAtEarlierFiles(t *testing.T) {
	w, _ := awayWorld(t)
	w.copy()
	stored := filepath.Join(w.folder(), filesFolder, "Documents")
	must(t, os.Remove(filepath.Join(stored, "a.txt")))
	writeFile(t, filepath.Join(stored, "deep", "b.txt"), "x")
	result := w.copy(only("pictures"), dry)
	wantReasons(t, "not on the disk", result.NotOnDisk, map[string]int64{ReasonMissing: 1, ReasonCheckFailed: 1})
	if result.OnlyEarlier.Files != 0 {
		t.Errorf("only earlier = %+v", result.OnlyEarlier)
	}
}

// The ways in which a brought file can be away when somebody takes a restore back.
func TestWhatIsAwayWhenAnUndoRuns(t *testing.T) {
	for _, way := range waysOfAFile {
		for _, places := range [][]string{nil, {"documents"}} {
			t.Run(fmt.Sprintf("%s/%v", way.name, places), func(t *testing.T) {
				w, work := awayWorld(t)
				w.copy(add(work))
				must(t, os.MkdirAll(filepath.Join(w.new.Home, "Documents"), 0o755))
				w.restore(func(o *RestoreOptions) { o.Places = places })
				place := filepath.Join(w.new.Home, "Documents")
				way.do(t, place, filepath.Join(place, "deep", "b.txt"))
				result := w.undo()
				reasons := map[string]int{}
				for _, one := range result.KeptFiles {
					reasons[one.Reason]++
				}
				want := map[string]int{}
				switch {
				case way.place:
					want[ReasonPlaceMissing] = 2
				case way.name == "changed with the same size":
					want[keptChanged] = 1
				case way.file:
					want[keptMissing] = 1
				}
				if !maps.Equal(reasons, want) || (result.State == StateComplete) != (len(want) == 0) {
					t.Errorf("%s, kept = %v, want %v", result.State, reasons, want)
				}
				if way.name != "on a drive that is off" {
					return
				}
				// The drive is on again: the same command takes the rest.
				must(t, os.Rename(place+" away", place))
				if again := w.undo(); again.State != StateComplete || again.RunID != result.RunID || len(keysWith(tree(t, place), ".txt")) != 0 {
					t.Errorf("again = %+v", again)
				}
			})
		}
	}
}

// A restore of which nothing can be taken now lets an older one go first.
func TestUndoOfAnOlderRestore(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	first := w.restore().RunID
	w.copied(map[string]string{"Pictures/c.jpg": "c"})
	second := w.restore().RunID
	photo := filepath.Join(w.new.Home, "Pictures", "c.jpg")
	w.new.cloudy = func(path string, _ os.FileInfo) bool { return path == photo }
	for i, want := range []string{second, first, second} {
		if result := w.undo(); result.RunID != want {
			t.Errorf("undo %d took %s, want %s", i+1, result.RunID, want)
		}
	}
	w.new.cloudy = nil
	if result := w.undo(); result.RunID != second || result.State != StateComplete {
		t.Errorf("the file is here again = %+v", result)
	}
	if _, err := w.new.Undo(context.Background(), UndoOptions{}); !errors.Is(err, ErrNoRestore) {
		t.Errorf("nothing is left: %v", err)
	}
}

// Where the system does not say whether bytes came from the disk, a new connection of the disk
// answers for every file that was written before it.
func TestTheDiskWasConnectedAgain(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Pictures/c.jpg", "c")
	connection := "one"
	w.old.readBack, w.old.canCheck = fromMemory, func(string) bool { return false }
	w.old.connection = func(string) string { return connection }
	look := func(what string, result *CopyResult, complete bool) {
		t.Helper()
		if (result.State == StateComplete) != complete || result.Reconnect == complete || complete != (result.Check == checkPassed) {
			t.Errorf("%s: %+v", what, result)
		}
		if !complete && !slices.Equal(result.Warnings, []string{"check_needs_reconnect"}) {
			t.Errorf("%s: warnings = %v", what, result.Warnings)
		}
	}
	look("the first run", w.copy(), false)
	look("without a new connection", w.copy(), false)
	connection = "two"
	look("connected again", w.copy(), true)
	look("once more", w.copy(), true) // written before this connection, and not only listed
	look("only the pictures", w.copy(only("pictures")), true)
	w.write(w.old, "Documents/new.txt", "new")
	look("with a new file", w.copy(), false)
	look("the new file is of an earlier run", w.copy(only("pictures")), false)
	connection = "three"
	look("connected once more", w.copy(only("pictures")), true)
	// A file that this run had to repair was not written before.
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", "a.txt"), "X")
	look("a repaired file", w.copy(), false)
	connection = "four"
	w.write(w.old, "Documents/a.txt", "newer")
	look("a new version of an old file", w.copy(), false)
	connection = "" // nobody can say it
	if result := w.copy(); result.State != StateIncomplete || result.Reconnect || !slices.Equal(result.Warnings, []string{"check_not_possible"}) {
		t.Errorf("without a number of the connection = %+v", result)
	}
	connection = "five"
	look("a list without a number lies between", w.copy(), true)
	// The word of a list that nobody can read counts for nothing.
	w.write(w.old, "Documents/late.txt", "late")
	w.copy()
	damageLine(t, w.list(13), 0)
	connection = "six"
	look("the list with the number is damaged", w.copy(), false)
}

// Nothing to check is no proof either.
func TestNoFilesAndNoWayToCheck(t *testing.T) {
	w := newWorld(t)
	w.old.readBack, w.old.canCheck = fromMemory, func(string) bool { return false }
	must(t, os.MkdirAll(filepath.Join(w.old.Home, "Documents"), 0o755))
	if result := w.copy(); result.State != StateIncomplete || result.Check != checkNotRun {
		t.Errorf("result = %+v", result)
	}
}

// Some systems refuse the flush of a folder on some disks. Then the engine reads every file
// back, but does not say that a pulled disk still has it.
func TestASystemThatDoesNotFlushFolders(t *testing.T) {
	for _, volume := range []bool{false, true} {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "a")
		refused := 0
		stop := checkpoint.FlushInstead(func(path string, whole bool) error {
			if whole {
				if volume {
					return nil
				}
				return durable.ErrNoVolumeSync
			}
			if info, err := os.Stat(path); err == nil && info.IsDir() && within(w.root, path) {
				refused++
				return errRefusedFlush
			}
			return nil
		})
		result, err := w.tryCopy(w.old)
		if err != nil || refused == 0 {
			t.Fatalf("result = %+v, %v, refused %d", result, err, refused)
		}
		if volume != (result.State == StateComplete) || volume == slices.Contains(result.Warnings, "disk_not_flushed") || volume == (result.Check == checkNotRun) {
			t.Errorf("a flush of the volume %v: %+v", volume, result)
		}
		stop()
	}
}

// linkToNothing makes a link to a folder that is not there. Windows wants to see it first.
func linkToNothing(t *testing.T, folder, link string) {
	t.Helper()
	must(t, os.MkdirAll(folder, 0o755))
	if err := os.Symlink(folder, link); err != nil {
		t.Skip(err)
	}
	must(t, os.Remove(folder))
}

// otherName gives a link to the home folder of the old computer.
func otherName(t *testing.T, w *world) string {
	link := filepath.Join(w.root, "another name")
	if err := os.Symlink(w.old.Home, link); err != nil {
		t.Skip(err)
	}
	return link
}

// A place that the person moved to another drive, or to a share, and that is not there now, is no
// place that this computer never had. The very first run says so.
func TestAPlaceOnADriveThatIsOff(t *testing.T) {
	at := slices.IndexFunc(usualPlaces, func(p usualPlace) bool { return p.id == "documents" })
	for name, test := range map[string]struct {
		open bool
		move func(t *testing.T, w *world, drive string)
	}{
		"moved to the drive": {true, func(_ *testing.T, w *world, drive string) {
			w.old.Places[at].Path = filepath.Join(drive, "Documents")
		}},
		"a link to the drive": {true, func(t *testing.T, w *world, drive string) {
			linkToNothing(t, filepath.Join(drive, "Documents"), w.old.Places[at].Path)
		}},
		"below a link to the drive": {true, func(t *testing.T, w *world, drive string) {
			link := filepath.Join(w.old.Home, "drive")
			linkToNothing(t, drive, link)
			w.old.Places[at].Path = filepath.Join(link, "Documents")
		}},
		"another name in the home folder": {false, func(_ *testing.T, w *world, _ string) {
			w.old.Places[at].Path = filepath.Join(w.old.Home, "Papers", "Documents")
		}},
		"the way to it reaches the home folder by another name": {false, func(t *testing.T, w *world, _ string) {
			w.old.Places[at].Path = filepath.Join(otherName(t, w), "Documents")
		}},
		"the home folder itself has another name": {false, func(t *testing.T, w *world, _ string) {
			w.old.Home = otherName(t, w)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.write(w.old, "Pictures/c.jpg", "photo")
			drive := filepath.Join(w.root, "drive")
			test.move(t, w, drive)
			want, open := StateComplete, []string{}
			if test.open {
				want, open = StateIncomplete, []string{"Documents " + ReasonPlaceMissing}
			}
			if result := w.copy(dry); !slices.Equal(openOf(result.StillOpen), open) {
				t.Errorf("a dry run = %+v", result)
			}
			result := w.copy()
			if result.State != want || !slices.Equal(openOf(result.StillOpen), open) || !slices.ContainsFunc(result.PlacesMissing, func(p MissingPlace) bool { return p.ID == "documents" }) {
				t.Errorf("the first run = %+v", result)
			}
			if brought := w.restore(); brought.State != want || !slices.Equal(openOf(brought.StillOpen), open) {
				t.Errorf("the new computer = %+v", brought)
			}
			if !test.open {
				return
			}
			writeFile(t, filepath.Join(drive, "Documents", "a.txt"), "a")
			if result := w.copy(); result.State != StateComplete || result.Copied.Files != 1 {
				t.Errorf("with the drive = %+v", result)
			}
			if brought := w.restore(); brought.State != StateComplete || w.contents(w.new)["Documents/a.txt"] != "a" {
				t.Errorf("the new computer after it = %+v", brought)
			}
		})
	}
}

// The first list can be the one that is lost, with a place that nothing else names.
func TestTheFirstListIsGone(t *testing.T) {
	w := newWorld(t)
	for _, folder := range []string{"Documents", "Desktop", "Music", "Videos"} {
		must(t, os.MkdirAll(filepath.Join(w.old.Home, folder), 0o755))
	}
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Pictures/c.jpg", "c")
	w.stoppedCopy("list-named", 1, only("documents", "pictures"))
	w.copy(only("pictures"))
	must(t, os.Remove(w.list(1)))
	if result := w.copy(only("pictures")); result.State != StateIncomplete || !slices.Equal(openOf(result.StillOpen), []string{" " + openMissing}) || result.StillOpen[0].ID != "" {
		t.Errorf("result = %+v", result)
	}
	if result := w.copy(); result.State != StateComplete {
		t.Errorf("over all usual places = %+v", result)
	}
}

func TestTheOnlyListIsGone(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	must(t, os.Remove(w.list(1)))
	if result := w.copy(); result.Folder != "Old laptop (2)" || !slices.Equal(result.Warnings, []string{"earlier_copy_not_readable"}) {
		t.Errorf("result = %+v", result)
	}
}

// A folder that the person added is named with the path that --add needs.
func TestAnOpenAddedFolderHasItsPath(t *testing.T) {
	w, work := awayWorld(t)
	w.stoppedCopy("named", 1, add(work))
	result := w.copy()
	at := slices.IndexFunc(result.StillOpen, func(one StillOpen) bool { return one.Folder == addedFolder+"/Work" })
	if at < 0 || result.StillOpen[at].Path != work || result.State != StateIncomplete {
		t.Fatalf("result = %+v", result)
	}
	for _, one := range w.restore().StillOpen {
		if one.Path != "" {
			t.Errorf("the new computer shows a path of the old one: %+v", one)
		}
	}
	if result := w.copy(add(result.StillOpen[at].Path)); result.State != StateComplete {
		t.Errorf("with that path = %+v", result)
	}
}

// A run that ended without a check has a line for each file: one that is gone has a name.
func TestAFileIsGoneFromACopyWithoutACheck(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Documents/b.txt", "b")
	w.old.readBack, w.old.canCheck = fromMemory, func(string) bool { return false }
	w.copy()
	must(t, os.Remove(filepath.Join(w.folder(), filesFolder, "Documents", "a.txt")))
	brought := w.restore()
	if brought.NotFinished != 0 || !namesPath(named(brought.NotBrought), "Documents/a.txt") {
		t.Errorf("brought = %+v", brought)
	}
}

// A file that came to its name by another hand a moment ago is not on the disk yet.
func TestAFileOfAnotherHandIsBroughtToTheDisk(t *testing.T) {
	for _, whole := range []bool{true, false} {
		for _, first := range []bool{true, false} {
			if !first && !whole {
				continue // a flush of each file that is kept would cost more than all else of a run
			}
			t.Run(fmt.Sprintf("whole %v, first run %v", whole, first), func(t *testing.T) {
				w := newWorld(t)
				w.write(w.old, "Documents/a.txt", "a")
				v := newVolume(w, whole)
				defer v.play()()
				stored := filepath.Join(w.folder(), filesFolder, "Documents", "a.txt")
				if !first {
					w.copy()
					must(t, os.Remove(stored))
				} else {
					// The list of a run that stopped makes the folder the one of this computer.
					w.stoppedCopy("list-named", 1)
				}
				v.flushAll(w.disk, func(string) bool { return true }) // and the disk knows that no file has this name
				writeFile(t, stored, "a")
				if result := w.copy(); result.State != StateComplete {
					t.Fatalf("result = %+v", result)
				}
				v.cut(cutAll, nil)
				if broken := w.brokenOnDisk(); len(broken) != 0 {
					t.Errorf("not on the disk: %v", broken)
				}
			})
		}
	}
}
