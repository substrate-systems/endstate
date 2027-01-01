// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// WarningNamesOtherSystem says that a settings file from another computer names a place or a
// program of it that is not here.
const WarningNamesOtherSystem = "file_names_other_system"

// maxForeignText is the size of the largest file that is searched for a place.
const maxForeignText = 1 << 20

// In a file with escaped characters a path has two backslashes for one, and one backslash with a
// letter can be a line end or a tab. So one backslash counts only before another letter, and
// outside of JSON also in a longer path.
const (
	drive       = `(?:^|[^A-Za-z0-9])[A-Za-z]:`
	plainLetter = `[^\s\\/"'` + "`" + `abdefnprstuvwxBDSW0-9(){}\[\]|*+?.,;:$^<>]`
	windowsPath = drive + `(?:/[^\s/"'*]|\\\\+(?:` + plainLetter + `|[\w.-]{2}|["'\s]|$)|\\` + plainLetter + `)` +
		`|%[A-Za-z_]\w{2,}%\\` +
		`|(?:^|[^\\])\\\\\\\\[\w.$-]+\\\\[\w.$-]`
	barePath = `|` + drive + `\\[\w.-]{2,}\\` + `|(?:^|[^\\])\\\\[\w.$-]+\\[\w.$-]{2}`
)

var (
	windowsText     = regexp.MustCompile(windowsPath)
	bareWindowsText = regexp.MustCompile(windowsPath + barePath)
	// nosemgrep: ep-word-search-go -- names of folders in a path, not free text
	linuxText = regexp.MustCompile(`(?:^|file://|[^\w./~*})-])/(?:home|usr|etc|opt|var|bin|nix|mnt|media|run|tmp)/[^\s/"']`)
)

// foreignIn gives the first line of the text of the file name that has a place of the system
// from, and the first that starts a program of that system that is not there, or 0. What is in the
// part of a file for that system counts for none, and neither does the first line of a script of Linux,
// which names its interpreter. Between two computers with Linux only what the new one lacks counts.
func foreignIn(from, name string, text []byte, there hostLook) (atPlace, atProgram int) {
	if len(text) > maxForeignText || slices.ContainsFunc(text, func(b byte) bool {
		return b < ' ' && !strings.ContainsRune("\t\n\f\r\x1b", rune(b))
	}) {
		return 0, 0 // too large, or no text
	}
	old, isPlace := there.from(from), linuxText.MatchString
	switch {
	case old == otherLinux:
		home, _ := os.UserHomeDir()
		isPlace = func(line string) bool { return lacksPlace(line, filepath.Base(home), there.place) }
	case old == oldWindows && isJSON(name):
		isPlace = windowsText.MatchString
	case old == oldWindows:
		isPlace = bareWindowsText.MatchString
	}
	rest := string(text)
	if old == oldLinux && strings.HasPrefix(rest, "#!") {
		first, _, _ := strings.Cut(rest, "\n")
		rest = blank(first) + rest[len(first):]
	}
	programs, rest := old.programsIn(name, rest)
	if at := slices.IndexFunc(programs, func(p foundProgram) bool { return !there.has(p.name) }); at >= 0 {
		atProgram = programs[at].line
	}
	return slices.IndexFunc(strings.Split(rest, "\n"), isPlace) + 1, atProgram
}

// foreignPlaces says of each app whose files come from another computer how many of them name a place or
// a program of it, and which is the first. A program goes before a place, because a terminal without
// its shell opens no window. It says the line and never the text, which can be private. there
// is the new computer.
func (o *restoreEntryOwners) foreignPlaces(lanes []configRestoreLegacyLane, there hostLook) []CommandWarning {
	return o.foreignPlacesWithResults(lanes, there, nil)
}

func (o *restoreEntryOwners) foreignPlacesWithResults(lanes []configRestoreLegacyLane, there hostLook, results []restore.RestoreResult) (out []CommandWarning) {
	// A nil result list means this is a plan or preview. A live run must have
	// restored a single file or found it up to date before saying it came.
	type actionKey struct{ capture, id string }
	written := make(map[actionKey]bool, len(results))
	for _, item := range results {
		written[actionKey{item.CaptureID, item.ID}] = item.Status == "restored" || item.Status == "skipped_up_to_date"
	}
	for _, lane := range lanes {
		if !lane.selected || lane.reason != "" {
			continue
		}
		app := appName(lane.moduleID, o.catalog[lane.moduleID])
		from, lacks := "", "that is not on this system"
		found, starts := CommandWarning{Code: WarningNamesOtherSystem, ModuleID: lane.moduleID}, false
		for i, action := range convertToActions(lane.restoreEntries) {
			entry := lane.restoreEntries[i]
			singleFile := len(entry.Files) == 1 && entry.Files[""]
			if entry.From == "" || results != nil && singleFile && !written[actionKey{lane.captureID, action.ID}] {
				continue
			}
			for _, name := range o.textsOf(entry) {
				place, program := foreignIn(entry.From, name, o.read(name), there)
				if place+program == 0 {
					continue
				}
				if from = systemName(entry.From); entry.From == there.goos {
					from, lacks = "the old computer", "that Endstate does not find on this computer"
					if there.place == nil {
						lacks = "which the new one may not have"
					}
				}
				if found.Files++; found.Files == 1 || program > 0 && !starts {
					found.Path, found.Line, starts = name, cmp.Or(program, place), program > 0
				}
			}
		}
		switch {
		case found.Files == 1 && starts:
			found.Message = fmt.Sprintf("A settings file of %s starts a program of %s %s, in line %d of %s. The file comes unchanged. %s may not start, or what this line runs may not work, until you change it.", app, from, lacks, found.Line, path.Base(found.Path), app)
		case starts:
			found.Message = fmt.Sprintf("%d settings files of %s name a place or a program of the old computer. Line %d of %s starts a program of %s %s. The files come unchanged. %s may not start, or what this line runs may not work, until you change it.", found.Files, app, found.Line, path.Base(found.Path), from, lacks, app)
		case found.Files == 1:
			found.Message = fmt.Sprintf("A settings file of %s names a place of the old computer, in line %d of %s. The file comes unchanged, so correct the line there if %s needs it.", app, found.Line, path.Base(found.Path), app)
		case found.Files > 1:
			found.Message = fmt.Sprintf("%d settings files of %s name a place of the old computer. The first is in line %d of %s. The files come unchanged, so correct the lines there if %s needs them.", found.Files, app, found.Line, path.Base(found.Path), app)
		default:
			continue
		}
		out = append(out, found)
	}
	return out
}

// textsOf gives the path in the setup of each file that entry writes and that is small enough
// to look at.
func (o *restoreEntryOwners) textsOf(entry manifest.RestoreEntry) (names []string) {
	source := bundle.PortableSource(entry.Source)
	o.filesOf(source, func(inside string, size int64) bool {
		if size <= maxForeignText && entry.Files[inside] {
			names = append(names, path.Join(source, inside))
		}
		return true
	})
	slices.Sort(names)
	return names
}

// read gives the content of the file name of the setup, or nothing when it cannot be read.
func (o *restoreEntryOwners) read(name string) []byte {
	text, err := restore.ReadLocalSource(restore.RestoreAction{Type: "copy", Source: "./" + name}, o.folders)
	if err != nil && o.bundle != "" {
		if index, indexErr := o.bundleIndex(); indexErr == nil {
			text, err = index.ReadFile(name)
		}
	}
	if err != nil {
		return nil
	}
	return text
}
