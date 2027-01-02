// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package provision

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// Dir returns the directory where Provisioning Generations are stored. It is
// resolved under the engine state directory via the config path resolver and is
// never hardcoded.
func Dir() string {
	return filepath.Join(state.StateDir(), "generations")
}

// Write writes g to the default generations directory. See WriteTo.
func Write(g *Generation) error {
	return WriteTo(Dir(), g)
}

// List returns all Provisioning Generations from the default directory, newest
// first. A missing directory yields an empty slice and no error.
func List() ([]*Generation, error) {
	return ListFrom(Dir())
}

// WriteTo writes g to dir/<zero-padded number>.json. A new generation gets the number after
// the highest one in dir; one that has its number already is written again in its place, so
// that a run can keep one record that grows. The write is atomic and reaches the disk, with its
// name in the folder: a run that ends at any moment, also by a power cut, leaves the record
// before the write or the one after it. The directory is created if it does not exist.
func WriteTo(dir string, g *Generation) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	n := g.Number
	if n == 0 {
		var err error
		if n, err = nextNumber(dir); err != nil {
			return err
		}
	}
	record := *g
	record.Number = n
	if record.SchemaVersion == "" {
		record.SchemaVersion = SchemaVersion
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("%06d.json", n))
	write := func() error { return safepath.AtomicWriteFile(path, data, 0644) }
	if g.Number != 0 { // only a record that was there already can have a reader
		err = safepath.Insist(write)
	} else {
		err = write()
	}
	if err != nil {
		return err
	}
	*g = record // only now the number belongs to g
	// The record is there for everybody already. A disk that cannot bring its folder to a safe state
	// must not let the run say that the history was not saved.
	_ = durable.SyncDirectory(dir)
	if g.Backend == "nix" {
		for _, item := range g.Items {
			r := item.Resolution
			if r == nil || r.WrapperURL == "" || r.AttrPath == "" {
				continue
			}
			index := resolutionIndexPath(dir, r.WrapperURL, r.AttrPath)
			if err := os.MkdirAll(filepath.Dir(index), 0700); err != nil {
				return err
			}
			if err := safepath.AtomicWriteFile(index, []byte(strconv.Itoa(n)), 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

// Forget removes the record of a run that changed nothing in the end. An undo would find nothing in it.
func Forget(g *Generation) error {
	if g.Number == 0 {
		return nil
	}
	err := os.Remove(filepath.Join(Dir(), fmt.Sprintf("%06d.json", g.Number)))
	if err == nil {
		g.Number = 0
	}
	return err
}

// RemoveUnfinished removes the files of writes that something ended in the middle. The caller holds the
// lock of the machine state, so no run is writing now.
func RemoveUnfinished() {
	for _, dir := range []string{Dir(), resolutionsDir(Dir())} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), safepath.TemporaryPrefix) {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
}

func resolutionsDir(dir string) string { return filepath.Join(dir, "resolutions") }

// Only the wrapper and attribute observed in the active profile can select a
// generation. The index is a hint, never a substitute for matching its outputs.
func resolutionIndexPath(dir, wrapper, attr string) string {
	return filepath.Join(resolutionsDir(dir), fmt.Sprintf("%x", sha256.Sum256([]byte(wrapper+"\x00"+attr))))
}

type resolutionKey struct{ wrapper, attr string }

// BindResolutions names every element of the active profile by the request that installed
// it, or that a later run found it by. It reads at most one generation per active native
// identity, and the newest one that names an element decides. In-memory entries are newer
// than any persisted inventory.
func BindResolutions(set realizer.Set, prepared []realizer.Installable) {
	dir := Dir()
	numbers := map[int]bool{}
	for _, element := range set.Elements {
		for _, url := range []string{element.URL, element.OriginalURL} {
			if url == "" || element.AttrPath == "" {
				continue
			}
			raw, _, err := safepath.ReadRegularFileBounded(resolutionIndexPath(dir, url, element.AttrPath), 32)
			if err != nil {
				continue
			}
			if n, err := strconv.Atoi(string(raw)); err == nil && n > 0 {
				numbers[n] = true
			}
		}
	}
	index := map[resolutionKey]realizer.Installable{}
	add := func(item realizer.Installable) {
		if r := item.Resolution; r != nil && r.WrapperURL != "" {
			index[resolutionKey{r.WrapperURL, r.AttrPath}] = item
		}
	}
	for _, n := range slices.Sorted(maps.Keys(numbers)) {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%06d.json", n)))
		var g Generation
		if err != nil || json.Unmarshal(data, &g) != nil || g.Backend != "nix" || g.Number != n {
			continue
		}
		for _, item := range g.Items {
			add(realizer.Installable{ID: item.ID, Ref: item.Ref, Resolution: item.Resolution})
		}
	}
	for _, item := range prepared {
		add(item)
	}
	for key, element := range set.Elements {
		for _, url := range []string{element.URL, element.OriginalURL} {
			if item := index[resolutionKey{url, element.AttrPath}]; realizer.ResolutionMatches(element, item.Resolution) {
				element.ID, element.RequestedRef, element.Resolution = item.ID, item.Ref, item.Resolution
				set.Elements[key] = element
				break
			}
		}
	}
}

// ListFrom returns all Provisioning Generations in dir, newest first (highest
// number first). A missing directory yields an empty slice and no error; .tmp
// and non-.json files are ignored. Mirrors state.ListRunHistory.
func ListFrom(dir string) ([]*Generation, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Generation{}, nil
		}
		return nil, err
	}

	var names []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".tmp") {
			names = append(names, name)
		}
	}

	// Zero-padded numeric names: reverse lexical sort == newest (highest) first.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))

	gens := make([]*Generation, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var g Generation
		if err := json.Unmarshal(data, &g); err != nil {
			return nil, err
		}
		gens = append(gens, &g)
	}
	return gens, nil
}

// nextNumber returns one greater than the highest existing generation number in
// dir, or 1 when none exist. Numbering is engine-owned and independent of any
// backend-native generation number.
func nextNumber(dir string) (int, error) {
	gens, err := ListFrom(dir)
	if err != nil {
		return 0, err
	}
	max := 0
	for _, g := range gens {
		if g.Number > max {
			max = g.Number
		}
	}
	return max + 1, nil
}
