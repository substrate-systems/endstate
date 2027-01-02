// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Why nobody can say that everything that was ever chosen in a place came along. A place can
// have one of the reasons for a file here too.
const (
	openDamaged    = "list_damaged"     // a part of the list of an earlier run cannot be read
	openMissing    = "list_missing"     // the list of an earlier run is gone
	openStopped    = "run_not_finished" // an earlier run stopped before all its files
	openNotChecked = "not_checked"      // the files of an earlier run were never read back
)

// StillOpen is what earlier runs left open in one place, until a later run covers the place.
type StillOpen struct {
	ID     string `json:"id"`     // of the place; empty when nobody can say which one
	Folder string `json:"folder"` // its name on the disk
	// Path is where a folder that the person added was, for a new run with it. Only the old
	// computer knows it.
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason"`
	Files  *int64 `json:"files,omitempty"` // nil when nobody can say how many
	number int    // of the run
}

type openCount struct {
	files  int64 // -1 when nobody can say how many
	number int
}

// failedReason and leftReason keep a word from the disk only when it is one of the engine.
func failedReason(value string) string {
	switch value {
	case "":
		return ReasonCheckFailed
	case ReasonCheckFailed, ReasonMissing:
		return value
	}
	return knownReason(value)
}

func leftReason(value string) string {
	if value == ReasonPlaceNotAsked || value == ReasonPlaceMissing {
		return value
	}
	return ReasonNotReadable
}

// placeID gives the ID for the start of a path, or "" for one that the engine does not make.
func placeID(start string) string {
	if name, added := strings.CutPrefix(start, addedFolder+"/"); added {
		if checkStored("a/"+name) == nil && !strings.Contains(name, "/") {
			return addedID
		}
		return ""
	}
	for _, usual := range usualPlaces {
		if usual.folder == start {
			return usual.id
		}
	}
	return ""
}

func addOpen(open map[string]map[string]openCount, start, reason string, one openCount) {
	if open[start] == nil {
		open[start] = map[string]openCount{}
	}
	if old, ok := open[start][reason]; ok {
		one.number = max(one.number, old.number)
		if one.files >= 0 && old.files >= 0 {
			one.files += old.files
		} else {
			one.files = -1
		}
	}
	open[start][reason] = one
}

// leaveOpen notes for the place of r that files of it did not come along.
func (x *copyIndex) leaveOpen(own map[string]map[string]openCount, r *record, reason string, files int64) error {
	path, err := r.path()
	start := path
	if err == nil && r.Type != "left" {
		if _, err = splitPath(path); err == nil {
			start = startOf(path)
		}
	}
	if err != nil || placeID(start) == "" {
		x.damaged++
		return nil
	}
	if own[start] == nil {
		if err := x.take(len(start) + headBytes); err != nil {
			return err
		}
		start = strings.Clone(start)
	}
	addOpen(own, start, reason, openCount{files: files})
	return nil
}

// settle puts what one list says about its places over what the earlier ones say. A run that
// came to its end looked at all files of its places again, and read every file on the disk.
func (x *copyIndex) settle(head *listHead, own map[string]map[string]openCount, damaged int64) {
	if !head.readable || len(head.Selected)+len(head.Absent) == 0 || len(head.Selected) == 0 && damaged > 0 {
		x.lost, x.lostWhy = head.Number, openDamaged
		return
	}
	if head.ended {
		x.compared(head.state)
		for _, start := range head.Absent {
			if placeID(start) != "" {
				x.absent[start] = head.Number
			}
		}
	}
	for start, reasons := range own {
		if !slices.Contains(head.Selected, start) {
			for reason, one := range reasons {
				addOpen(x.open, start, reason, openCount{one.files, head.Number})
			}
		}
	}
	for _, start := range head.Selected {
		if placeID(start) == "" {
			continue
		}
		if head.ended {
			delete(x.open, start)
			x.covered[start] = head.Number
		}
		for reason, one := range own[start] {
			addOpen(x.open, start, reason, openCount{one.files, head.Number})
		}
		switch {
		case !head.ended && x.listed < head.Chosen.Files:
			addOpen(x.open, start, openStopped, openCount{-1, head.Number})
		case head.state == checkNotRun:
			addOpen(x.open, start, openNotChecked, openCount{-1, head.Number})
		}
		if damaged > 0 {
			addOpen(x.open, start, openDamaged, openCount{-1, head.Number})
		}
	}
}

// compared forgets what earlier runs said of the files on the disk: a later one compared all
// of them, and names what it found.
func (x *copyIndex) compared(state string) {
	for start, reasons := range x.open {
		delete(reasons, ReasonCheckFailed)
		delete(reasons, ReasonMissing)
		if state != checkNotRun {
			delete(reasons, openNotChecked)
		}
		if len(reasons) == 0 {
			delete(x.open, start)
		}
	}
}

// answered says that a run after the list that is lost looked for the place, or that the new
// run does.
func (x *copyIndex) answered(start string, now, absent []string) bool {
	return slices.Contains(now, start) || slices.Contains(absent, start) || x.covered[start] > x.lost || x.absent[start] > x.lost
}

// stillOpen gives what no later run covers. The new run covers the places in now, and did not
// find those in absent.
func (x *copyIndex) stillOpen(now, absent []string) []StillOpen {
	list := []StillOpen{}
	give := func(start, reason string, one openCount) {
		entry := StillOpen{ID: placeID(start), Folder: start, Reason: reason, number: one.number}
		if one.files >= 0 {
			entry.Files = &one.files
		}
		if name, added := strings.CutPrefix(start, addedFolder+"/"); added {
			for _, head := range x.lists {
				if from := head.Added[name]; from != "" {
					entry.Path = validText(from)
				}
			}
		}
		list = append(list, entry)
	}
	for start, reasons := range x.open {
		if slices.Contains(now, start) {
			continue
		}
		for reason, one := range reasons {
			give(start, reason, one)
		}
	}
	if x.lost > 0 {
		// Nobody knows which places that run had. Every place that the copy knows can be one.
		starts, named := x.starts(), false
		for start := range starts {
			if !slices.Contains(now, start) && x.covered[start] < x.lost {
				give(start, x.lostWhy, openCount{-1, x.lost})
				named = true
			}
		}
		// It can also have had one that nothing else names. A run over all usual places ends this.
		if !named && !x.allAnswered(defaultPlaces(), now, absent) {
			give("", x.lostWhy, openCount{-1, x.lost})
		}
	}
	slices.SortFunc(list, func(a, b StillOpen) int {
		return cmp.Or(strings.Compare(a.Folder, b.Folder), strings.Compare(a.Reason, b.Reason))
	})
	return list
}

// allAnswered is answered for all of the usual places in ids.
func (x *copyIndex) allAnswered(ids, now, absent []string) bool {
	return !slices.ContainsFunc(usualPlaces, func(usual usualPlace) bool {
		return slices.Contains(ids, usual.id) && !x.answered(usual.folder, now, absent)
	})
}

// starts gives every place that a list or a folder of the copy names.
func (x *copyIndex) starts() map[string]bool {
	starts := map[string]bool{}
	for start := range x.covered {
		starts[start] = true
	}
	for start := range x.open {
		starts[start] = true
	}
	for _, head := range x.lists {
		for _, start := range head.Selected {
			if placeID(start) != "" {
				starts[start] = true
			}
		}
	}
	for path := range x.files {
		if start := startOf(path); !starts[start] && placeID(start) != "" {
			starts[strings.Clone(start)] = true
		}
	}
	top := filepath.Join(x.folder, filesFolder)
	for prefix, folder := range map[string]string{"": top, addedFolder + "/": filepath.Join(top, addedFolder)} {
		looked := 0
		_ = eachEntry(folder, func(entry os.DirEntry) error {
			if start := prefix + entry.Name(); entry.IsDir() && placeID(start) != "" {
				starts[start] = true
			}
			if looked++; looked > maxFolders {
				return errStop
			}
			return nil
		})
	}
	return starts
}
