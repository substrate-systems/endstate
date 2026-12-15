// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package provision

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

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

// Write assigns the next generation number and writes g to the default
// generations directory. See WriteTo.
func Write(g *Generation) error {
	return WriteTo(Dir(), g)
}

// List returns all Provisioning Generations from the default directory, newest
// first. A missing directory yields an empty slice and no error.
func List() ([]*Generation, error) {
	return ListFrom(Dir())
}

// WriteTo assigns g.Number = one greater than the highest existing number in
// dir, defaults g.SchemaVersion, and writes g to
// dir/<zero-padded number>.json using the atomic temp-file + rename pattern
// (matching internal/state). The directory is created if it does not exist.
func WriteTo(dir string, g *Generation) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	n, err := nextNumber(dir)
	if err != nil {
		return err
	}
	g.Number = n
	if g.SchemaVersion == "" {
		g.SchemaVersion = SchemaVersion
	}
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("%06d.json", n))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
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

// Only the wrapper and attribute observed in the active profile can select a
// generation. The index is a hint, never a substitute for matching its outputs.
func resolutionIndexPath(dir, wrapper, attr string) string {
	return filepath.Join(dir, "resolutions", fmt.Sprintf("%x", sha256.Sum256([]byte(wrapper+"\x00"+attr))))
}

type resolutionKey struct{ wrapper, attr string }

// BindResolutions reads at most one generation per active native identity.
// In-memory entries are newer than any persisted inventory.
func BindResolutions(set realizer.Set, prepared []realizer.Installable) {
	index := map[resolutionKey]realizer.Installable{}
	add := func(item realizer.Installable) {
		if r := item.Resolution; r != nil && r.WrapperURL != "" {
			index[resolutionKey{r.WrapperURL, r.AttrPath}] = item
		}
	}
	for _, item := range prepared {
		add(item)
	}
	dir := Dir()
	loaded := map[int]bool{}
	for key, element := range set.Elements {
		for _, url := range []string{element.URL, element.OriginalURL} {
			if url == "" || element.AttrPath == "" {
				continue
			}
			id := resolutionKey{url, element.AttrPath}
			if _, ok := index[id]; !ok {
				raw, _, err := safepath.ReadRegularFileBounded(resolutionIndexPath(dir, url, element.AttrPath), 32)
				if err != nil {
					continue
				}
				n, err := strconv.Atoi(string(raw))
				if err != nil || n <= 0 || loaded[n] {
					continue
				}
				loaded[n] = true
				data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%06d.json", n)))
				var g Generation
				if err != nil || json.Unmarshal(data, &g) != nil || g.Backend != "nix" || g.Number != n {
					continue
				}
				for _, item := range g.Items {
					if r := item.Resolution; r != nil {
						k := resolutionKey{r.WrapperURL, r.AttrPath}
						if _, exists := index[k]; !exists {
							add(realizer.Installable{ID: item.ID, Ref: item.Ref, Resolution: r})
						}
					}
				}
			}
			if item := index[id]; realizer.ResolutionMatches(element, item.Resolution) {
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
