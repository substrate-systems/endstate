// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Found is an addition on this computer and the place whose list has it.
type Found struct {
	manifest.Addition
	Place string
}

// Reading is what all readers found.
type Reading struct {
	Found []Found
	// Unread are the kinds with a list that is there and that nobody could read.
	Unread []string
	// Gone are the kinds with a place that an earlier reading had and that is there no more.
	Gone []string
	// Refused counts, by kind, the entries that are in no save: their names have not the form of the kind.
	Refused map[string]int
	// NotCarried names what is here and what no save takes, in the words of a warning.
	NotCarried []string

	places []place
	seen   map[string]bool // by kind and name, as the kind compares names
}

func seenKey(kindName, name string) string { return kindName + ":" + identity(kindName, name) }

// Additions gives the list for a save.
func (r Reading) Additions() (list []manifest.Addition) {
	for _, found := range r.Found {
		if len(list) < MaxSaved {
			list = append(list, found.Addition)
		}
	}
	Sort(list)
	return list
}

// Of gives what a kind has.
func (r Reading) Of(kindName string) (found []Found) {
	for _, one := range r.Found {
		if one.Kind == kindName {
			found = append(found, one)
		}
	}
	return found
}

// Has says that the reading holds the addition.
func (r Reading) Has(kindName, name string) bool {
	return r.seen[seenKey(kindName, name)]
}

// place is a folder that had additions, kept in the engine's own state.
type place struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

const (
	placesFile    = "added-places.json"
	maxPlaces     = 500
	maxPlaceBytes = 1 << 20
)

// Read reads the lists of every kind. It starts no program and changes nothing.
func (h Host) Read() Reading { return h.ReadKinds(Kinds()...) }

// ReadKinds reads the lists of these kinds.
func (h Host) ReadKinds(names ...string) Reading {
	reading := Reading{Refused: map[string]int{}, seen: map[string]bool{}}
	known := h.knownPlaces()
	from := h.origins(names...)
	for _, name := range names {
		usual := h.places(name, from.npm)
		all := slices.Clone(usual)
		for _, one := range known {
			if one.Kind == name {
				all = append(all, onThisComputer(one.Path))
			}
		}
		for _, folder := range h.unique(all...) {
			was := slices.Contains(known, place{name, folder})
			if !h.take(&reading, name, folder, from) && was {
				reading.Gone = appendNew(reading.Gone, name)
			} else if was {
				reading.keep(name, folder) // also one that holds nothing now, or that nobody can read today
			}
		}
	}
	if len(names) == len(kinds) {
		reading.NotCarried = append(h.notCarried(), reading.NotCarried...)
	}
	return reading
}

func appendNew(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}

func (r *Reading) keep(kindName, folder string) {
	if one := (place{kindName, folder}); !slices.Contains(r.places, one) {
		r.places = append(r.places, one)
	}
}

// take reads one place, and says whether it is there.
func (h Host) take(r *Reading, kindName, folder string, from origins) bool {
	l, err := h.readPlace(kindName, folder, from)
	if isGone(err) {
		return false
	}
	if err != nil {
		r.Unread = appendNew(r.Unread, kindName)
		return true
	}
	for _, one := range l.found {
		if !r.Has(kindName, one.Name) {
			r.seen[seenKey(kindName, one.Name)] = true
			r.Found = append(r.Found, Found{one, folder})
			continue
		}
		// Two places can have the same name, and only one of them says that it came from elsewhere. That one counts,
		// because the name can then be a private one.
		if one.Source == FromOther {
			at := slices.IndexFunc(r.Found, func(kept Found) bool { return kept.Kind == kindName && Same(kindName, kept.Name, one.Name) })
			if at >= 0 && r.Found[at].Source == FromUnknown {
				r.Found[at] = Found{one, folder}
			}
		}
	}
	if len(l.found) > 0 {
		r.keep(kindName, folder)
	}
	if l.refused > 0 {
		r.Refused[kindName] += l.refused
	}
	for _, what := range l.left {
		r.NotCarried = appendNew(r.NotCarried, what)
	}
	return true
}

func isGone(err error) bool { return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) }

func (h Host) knownPlaces() (known []place) {
	if h.State == "" {
		return nil
	}
	data, err := readFile(filepath.Join(h.State, placesFile), maxPlaceBytes)
	if err != nil {
		return nil
	}
	var kept struct {
		Places []place `json:"places"`
	}
	if json.Unmarshal(data, &kept) != nil || len(kept.Places) > maxPlaces {
		return nil
	}
	return kept.Places
}

// KeepPlaces keeps the places where this reading found additions, for a run that starts without the variables
// of a terminal, and forgets a place that is gone. The reading has to be one of every kind.
func (h Host) KeepPlaces(r Reading) error {
	return h.writePlaces(r.places)
}

// KeepPlace adds one place, such as a prefix that Endstate gave to npm.
func (h Host) KeepPlace(kindName, folder string) error {
	known := h.knownPlaces()
	if folder == "" || slices.Contains(known, place{kindName, folder}) {
		return nil
	}
	return h.writePlaces(append(known, place{kindName, folder}))
}

func (h Host) writePlaces(places []place) error {
	if h.State == "" || slices.Equal(places, h.knownPlaces()) {
		return nil
	}
	if len(places) > maxPlaces {
		places = places[:maxPlaces]
	}
	data, err := json.MarshalIndent(struct {
		Places []place `json:"places"`
	}{places}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(h.State, 0o755); err != nil {
		return err
	}
	return safepath.AtomicWriteFile(filepath.Join(h.State, placesFile), data, 0o600)
}
