// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

const (
	// maxNameLength is the length of the longest name that Windows gives to a key.
	maxNameLength = 255

	// maxExportedName and maxExportedPath are the longest name and the longest path, with the name of
	// the hive, that reg.exe exports. It refuses a longer name. It cuts a longer path off and says that
	// it succeeded, so the export then names another key.
	maxExportedName = 254
	maxExportedPath = 295
)

// scratchMark follows the name of the target in the name of a key that a revert puts beside it.
const scratchMark = ".endstate-revert-"

// Place is the key of the current user that a registry-import writes. A restore and a revert name a
// key by its place in each call to Windows, so both of them mean the same key.
type Place struct {
	Parent string // the path of the key that holds it, or "" for the hive itself
	Name   string
}

// ImportPlace gives the place that target names, and is the one check of its names for a restore, its
// preview and a revert. A backslash follows the name of the hive. After it a slash
// separates names as a backslash does, and backslashes at the end say nothing. It refuses what a revert
// could not put back: a name that is empty or that begins or ends with a blank, a name or a path that is
// too long for reg.exe, and the key of the user's classes, which is a hive of its own, with the key that
// holds it.
func ImportPlace(target string) (Place, error) {
	hive, path, _ := strings.Cut(target, `\`)
	hive = strings.ToUpper(hive)
	path = strings.TrimRight(strings.ReplaceAll(path, "/", `\`), `\`)
	if hive != "HKCU" && hive != currentUser || path == "" {
		return Place{}, fmt.Errorf("registry-import only supports HKCU keys: %s", target)
	}
	for _, name := range strings.Split(path, `\`) {
		switch {
		case name == "":
			return Place{}, fmt.Errorf("registry key %q has an empty name in its path", target)
		case strings.TrimSpace(name) != name:
			return Place{}, fmt.Errorf("registry key %q has a name that begins or ends with a blank", target)
		case length(name) > maxExportedName:
			return Place{}, fmt.Errorf("registry key %q has a name with more than %d characters", target, maxExportedName)
		}
	}
	if strings.EqualFold(path, "Software") || strings.EqualFold(path, `Software\Classes`) {
		return Place{}, fmt.Errorf(`registry key %q cannot be put back as a whole, because HKCU\Software\Classes is a hive of its own`, target)
	}
	place := RecordedPlace(`HKCU\` + path)
	if !place.exportable() {
		return Place{}, fmt.Errorf("registry key %q has a path with more than %d characters", target, maxExportedPath)
	}
	return place, nil
}

// RecordedPlace gives the place of a key from the record of a revert, which has the path that Key
// gives. It refuses no name, because an engine up to 2.37.0 put keys beside targets that ImportPlace
// refuses. An empty name in the path names nothing.
func RecordedPlace(key string) Place {
	names := slices.DeleteFunc(strings.Split(key, `\`)[1:], func(name string) bool { return name == "" })
	path := strings.Join(names, `\`)
	at := strings.LastIndex(path, `\`)
	return Place{Parent: path[:max(at, 0)], Name: path[at+1:]}
}

// Possible says whether Windows can have a key at place. A record of 2.37.0 can name one that it cannot.
func (place Place) Possible() bool { return length(place.Name) <= maxNameLength }

// exportable says whether reg.exe makes a true export of the key.
func (place Place) exportable() bool {
	return length(place.Name) <= maxExportedName &&
		length(currentUser+strings.TrimPrefix(place.Key(), "HKCU")) <= maxExportedPath
}

func length(name string) int { return len(utf16.Encode([]rune(name))) }

// Key gives the path of the key, with the name of its hive.
func (place Place) Key() string {
	if place.Parent == "" {
		return `HKCU\` + place.Name
	}
	return `HKCU\` + place.Parent + `\` + place.Name
}

// Scratch gives the two places beside place through which a revert puts an earlier key back: the
// stage, where it makes the earlier key, and held, where it moves the present one.
func (place Place) Scratch(suffix string) (stage, held Place, err error) {
	name := "." + place.Name + scratchMark + suffix
	stage, held = Place{place.Parent, name + "-stage"}, Place{place.Parent, name + "-held"}
	if !stage.exportable() || !held.exportable() {
		return Place{}, Place{}, fmt.Errorf("the name or the path of registry key %q is too long to put another key beside it", place.Key())
	}
	return stage, held, nil
}

// RestorePlace gives the place that a restore writes. Beyond ImportPlace it asks for room for the keys
// that a revert puts beside it, also when there is no earlier key, because the next restore has one.
func RestorePlace(target string) (Place, error) {
	place, err := ImportPlace(target)
	if err != nil {
		return Place{}, err
	}
	if _, _, err := place.Scratch(strings.Repeat("0", 16)); err != nil {
		return Place{}, err
	}
	return place, nil
}

// MovedAside reports whether key is, or lies below, a key that a revert moved aside for place.
func (place Place) MovedAside(key string) bool {
	start := Place{place.Parent, "." + place.Name + scratchMark}.Key()
	if len(key) < len(start) || !SameKey(key[:len(start)], start) {
		return false
	}
	name, _, _ := strings.Cut(key[len(start):], `\`)
	return strings.HasSuffix(strings.ToLower(name), "-held")
}

// ScratchTarget gives the place beside which Scratch gave this one.
func (place Place) ScratchTarget() Place {
	name := strings.TrimPrefix(place.Name, ".")
	return Place{place.Parent, name[:max(strings.LastIndex(name, scratchMark), 0)]}
}
