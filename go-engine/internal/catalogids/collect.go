// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package catalogids compares the package IDs of the catalog with the public package lists.
// It is a tool for the catalog and no part of the released program.
package catalogids

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

// The public lists that this package reads.
const (
	Winget     = "winget"
	Flathub    = "flathub"
	Nixpkgs    = "nixpkgs"
	Homebrew   = "homebrew"
	Chocolatey = "chocolatey"
)

// Lists has every public list, in the order of a report.
var Lists = []string{Winget, Flathub, Nixpkgs, Homebrew, Chocolatey}

// Entry is one package ID of the catalog.
type Entry struct {
	List string
	ID   string
	Uses []Use
}

// Use is one place of the catalog that has the ID.
type Use struct {
	Where    string   // such as "apps.example"
	Name     string   // the name of the program there, and "" where the catalog gives none
	Programs []string // the files that it starts, without ".exe"
	Patterns []string // the names of the program in the list of installed programs of Windows
}

// storeID is the ID of an app in the Microsoft Store, which Winget also takes.
var storeID = regexp.MustCompile(`^(XP|9)[A-Z0-9]{11,12}$`)

func programs(files []string) []string {
	var names []string
	for _, file := range files {
		names = append(names, strings.TrimSuffix(strings.ToLower(file), ".exe"))
	}
	return names
}

// Collect reads every package ID of the catalog in repo. Others counts, for each source without a list
// here, the IDs that nothing checks.
func Collect(repo string) (entries []Entry, others map[string]int, err error) {
	byKey := map[string]*Entry{}
	others = map[string]int{}
	add := func(source, id string, use Use) {
		if source == Winget && storeID.MatchString(id) {
			source = "msstore"
		}
		list := listOf(source)
		if list == "" {
			others[source]++
			return
		}
		key := list + "\x00" + id
		if byKey[key] == nil {
			byKey[key] = &Entry{List: list, ID: id}
		}
		byKey[key].Uses = append(byKey[key].Uses, use)
	}

	catalog, err := modules.GetCatalog(repo)
	if err != nil {
		return nil, nil, err
	}
	for id, module := range catalog {
		use := Use{Where: id, Name: module.DisplayName, Patterns: module.Matches.UninstallDisplayName}
		use.Programs = programs(module.Matches.Exe)
		for _, variant := range module.Platforms {
			use.Patterns = append(slices.Clone(use.Patterns), variant.Matches.UninstallDisplayName...)
			use.Programs = append(use.Programs, programs(variant.Matches.Exe)...)
		}
		matches := func(m modules.MatchCriteria) {
			for _, ref := range m.Winget {
				add(Winget, ref, use)
			}
			for _, ref := range m.Chocolatey {
				add(Chocolatey, ref, use)
			}
		}
		matches(module.Matches)
		for platform, variant := range module.Platforms {
			matches(variant.Matches)
			if variant.Install != nil {
				add(driverOf(variant.Install.Driver, platform), variant.Install.Ref, use)
			}
			for source, refs := range variant.Equivalents {
				for _, ref := range refs {
					add(source, ref, use)
				}
			}
		}
	}

	packages, err := packagecatalog.Load(filepath.Join(repo, "catalog", "packages"))
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range packages.Entries() {
		use := Use{Where: "catalog/packages/" + entry.ID, Name: entry.DisplayName, Programs: entry.Aliases["executable"]}
		add(Nixpkgs, entry.Nix.Attribute, use)
		if entry.Homebrew != "" {
			add(Homebrew, entry.Homebrew, use)
		}
		for source, refs := range entry.Aliases {
			for _, ref := range refs {
				add(source, ref, use)
			}
		}
	}

	if err := collectAnswers(repo, add); err != nil {
		return nil, nil, err
	}
	if err := collectExamples(repo, add); err != nil {
		return nil, nil, err
	}

	for _, entry := range byKey {
		slices.SortFunc(entry.Uses, func(a, b Use) int { return strings.Compare(a.Where, b.Where) })
		entry.Uses = slices.CompactFunc(entry.Uses, func(a, b Use) bool { return a.Where == b.Where })
		entries = append(entries, *entry)
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		if a.List != b.List {
			return slices.Index(Lists, a.List) - slices.Index(Lists, b.List)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return entries, others, nil
}

// collectAnswers reads the two files that say what a program of Windows becomes on another system.
func collectAnswers(repo string, add func(source, id string, use Use)) error {
	type answer struct {
		ID       string
		Name     string
		Platform string
		From     []string
		Install  *struct{ Driver, Ref string }
	}
	var alternatives struct{ Alternatives []answer }
	if err := readJSONC(filepath.Join(repo, "catalog", "alternatives.json"), &alternatives); err != nil {
		return err
	}
	var facts struct {
		Apps             []answer
		LanguagePackages map[string]map[string]string
	}
	if err := readJSONC(filepath.Join(repo, "catalog", "app-facts.json"), &facts); err != nil {
		return err
	}
	from := func(where, name string, refs []string) {
		for _, ref := range refs {
			if source, id, found := strings.Cut(ref, ":"); found {
				add(source, id, Use{Where: where, Name: name})
			}
		}
	}
	for _, a := range alternatives.Alternatives {
		// The name is the one of the other program, not of the program in "from".
		from("catalog/alternatives.json: "+a.Name, "", a.From)
		if a.Install != nil {
			add(driverOf(a.Install.Driver, a.Platform), a.Install.Ref, Use{Where: "catalog/alternatives.json: " + a.Name, Name: a.Name})
		}
	}
	for _, a := range facts.Apps {
		name := a.Name
		if len(a.From) > 1 { // one answer for several programs
			name = ""
		}
		from("catalog/app-facts.json: "+a.Name, name, a.From)
	}
	for id, packages := range facts.LanguagePackages {
		from("catalog/app-facts.json: languagePackages of "+id, "", slices.Sorted(maps.Values(packages)))
	}
	return nil
}

func collectExamples(repo string, add func(source, id string, use Use)) error {
	files, err := filepath.Glob(filepath.Join(repo, "manifests", "examples", "*.jsonc"))
	if err != nil {
		return err
	}
	for _, file := range files {
		var example struct {
			Apps []struct {
				Driver string
				Refs   map[string]string
			}
		}
		if err := readJSONC(file, &example); err != nil {
			return err
		}
		for _, app := range example.Apps {
			for platform, ref := range app.Refs {
				add(driverOf(app.Driver, platform), ref, Use{Where: "manifests/examples/" + filepath.Base(file)})
			}
		}
	}
	return nil
}

func readJSONC(file string, into any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(manifest.StripJsoncComments(data), into); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	return nil
}

// driverOf is the source of an install without a driver of its own.
func driverOf(driver, platform string) string {
	switch {
	case driver != "":
		return driver
	case platform == "windows":
		return Winget
	}
	return Nixpkgs
}

func listOf(source string) string {
	switch source {
	case Winget, Nixpkgs, Chocolatey:
		return source
	case "nix":
		return Nixpkgs
	case "flatpak":
		return Flathub
	case "brew", Homebrew:
		return Homebrew
	}
	return ""
}
