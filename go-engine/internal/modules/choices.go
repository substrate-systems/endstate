// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A destination profile selects published IDs only. Neither the incoming
// capture nor the choices file can supply a replacement package reference.
type Choice struct {
	PlaybackDevice string `json:"playbackDevice,omitempty"`
	AllowUnfree    bool   `json:"allowUnfree,omitempty"`
	Skip           bool   `json:"skip,omitempty"`
	Alternative    string `json:"alternative,omitempty"`
	AllowLossy     bool   `json:"allowLossy,omitempty"`
	// conflicting marks the skip made when one app's identities carry different
	// choices; it is not the person's exclusion.
	conflicting bool
}

type Alternative struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Note     string           `json:"note"`
	Platform string           `json:"platform"`
	From     []string         `json:"from"`
	ModuleID string           `json:"moduleId,omitempty"`
	Install  *PlatformInstall `json:"install,omitempty"`
	// Equivalents names distribution packages of the same program, as a module's
	// do. A result never carries them.
	Equivalents map[string][]string `json:"equivalents,omitempty"`
}

type Preferences struct {
	// SkipScope is the whole setup when placement acts on a selected subset.
	SkipScope    *manifest.Manifest
	Choices      map[string]Choice
	Alternatives map[string][]Alternative
	// LeftBehind maps a source identity to the note that says what happens to it
	// and why the catalogue gives it no install on this OS. A module's own
	// unsupported note wins.
	LeftBehind map[string]string
	// Sections names, per manager and package, the section the capture's
	// distribution filed a sourceInventory package under. It comes from the
	// manifest, not from the person's choices or the catalogue.
	Sections map[string]map[string]string
	// Installed reports that this computer already has the app, so nothing is
	// installed and the person has nothing to consent to.
	Installed func(manifest.App) bool
	// packages maps distribution package names that no module claims to the
	// Nix attribute that installs the same program. Nil maps nothing.
	packages *packagecatalog.Catalog
	facts    factsIndex
	// FactsProblems names what loading left out of catalog/app-facts.json.
	FactsProblems []string
}

// LeftBehind is an app or package that Endstate deliberately gives no install
// on one OS, with the reason a person reads in the plan.
type LeftBehind struct {
	Platform string   `json:"platform"`
	From     []string `json:"from"`
	Note     string   `json:"note"`
	// Source is the page that shows it. A result never carries it, and only the test of the catalogue reads it.
	Source string `json:"source,omitempty"`
}

// alternativesFile is catalog/alternatives.json.
type alternativesFile struct {
	Version      int           `json:"version"`
	Alternatives []Alternative `json:"alternatives"`
	LeftBehind   []LeftBehind  `json:"leftBehind"`
}

func readAlternatives(root string) (file alternativesFile, err error) {
	err = readData(filepath.Join(root, "catalog", "alternatives.json"), &file)
	return file, err
}

func readData(file string, dest any) error {
	data, _, err := safepath.ReadRegularFileBounded(file, 1<<20)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(manifest.StripJsoncComments(data)))
	d.DisallowUnknownFields()
	if err = d.Decode(dest); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing data")
	}
	return nil
}

func LoadPreferences(root, osName, path string, catalog map[string]*Module) (Preferences, error) {
	p := Preferences{Alternatives: map[string][]Alternative{}, LeftBehind: map[string]string{}}
	if path != "" {
		var choices struct {
			Version int               `json:"version"`
			Target  string            `json:"target"`
			Apps    map[string]Choice `json:"apps"`
		}
		if err := readData(path, &choices); err != nil || choices.Version != 1 || choices.Target != osName || choices.Apps == nil {
			return p, fmt.Errorf("expected a version 1 choices file for %s", osName)
		}
		for key, c := range choices.Apps {
			if c.PlaybackDevice != "" && (osName != "linux" || c.Skip || c.Alternative != "" || len(c.PlaybackDevice) > 128) || strings.TrimSpace(key) != key || !strings.Contains(key, ":") || c == (Choice{}) || c.Skip && (c.AllowLossy || c.AllowUnfree || c.Alternative != "") || (c.AllowLossy || c.AllowUnfree) && c.Alternative != "" {
				return p, fmt.Errorf("conflicting destination choices")
			}
		}
		p.Choices = choices.Apps
	}
	if root == "" {
		return p, nil
	}
	packages, err := packagecatalog.Load(filepath.Join(root, "catalog", "packages"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("cannot read the package catalogue: %w", err)
	}
	p.packages = packages
	p.facts, p.FactsProblems = loadFacts(filepath.Join(root, "catalog", "app-facts.json"), osName)
	index, err := readAlternatives(root)
	if os.IsNotExist(err) || len(catalog) == 0 && path == "" {
		return p, nil
	}
	if err != nil || index.Version != 1 {
		return p, fmt.Errorf("cannot read the alternatives catalogue")
	}
	seen := map[string]bool{}
	for _, a := range index.Alternatives {
		if !isPlatformOS(a.Platform) || len(a.From) == 0 || a.ID == "" || a.Name == "" || a.Note == "" || seen[a.Platform+":"+a.ID] || (a.Install == nil) == (a.ModuleID == "") || a.ModuleID != "" && a.Equivalents != nil {
			return p, fmt.Errorf("invalid alternative %q", a.ID)
		}
		seen[a.Platform+":"+a.ID] = true
		if a.Platform != osName {
			continue
		}
		if a.ModuleID != "" {
			target := catalog[a.ModuleID].PlatformFor(osName)
			if target == nil || target.Class != ClassExact {
				return p, fmt.Errorf("unknown alternative target %q", a.ModuleID)
			}
			a.Install, a.Equivalents = target.Install, target.Equivalents
		}
		if a.Install == nil {
			return p, fmt.Errorf("missing install for %s", a.ID)
		}
		mod := &Module{ID: a.ID, Platforms: map[string]PlatformVariant{osName: {Class: ClassExact, Install: a.Install, Equivalents: a.Equivalents}}}
		if err := validatePlatforms(mod, "alternatives.json"); err != nil {
			return p, err
		}
		for _, source := range a.From {
			if !strings.Contains(source, ":") {
				return p, fmt.Errorf("expected qualified source identity")
			}
			p.Alternatives[source] = append(p.Alternatives[source], a)
		}
	}
	reasons := map[string]bool{}
	for _, l := range index.LeftBehind {
		if !isPlatformOS(l.Platform) || len(l.From) == 0 || strings.TrimSpace(l.Note) == "" {
			return p, fmt.Errorf("invalid left-behind entry %v", l.From)
		}
		for _, source := range l.From {
			if !strings.Contains(source, ":") || reasons[l.Platform+" "+source] {
				return p, fmt.Errorf("invalid or repeated left-behind identity %q", source)
			}
			reasons[l.Platform+" "+source] = true
			if l.Platform == osName {
				p.LeftBehind[source] = l.Note
			}
		}
	}
	p.alsoFor(osName, catalog)
	return p, nil
}

// alsoFor gives the names that an app has on the third system the entries of its Windows name. The lists name a program
// by its name on Windows, and a save from a Mac that opens on Linux has the name of Homebrew. An entry that
// names such a package itself stays as it is.
func (p Preferences) alsoFor(osName string, catalog map[string]*Module) {
	alternatives, notes := map[string][]Alternative{}, map[string]string{}
	for _, moduleID := range slices.Sorted(maps.Keys(catalog)) {
		var windows, others []string
		for _, identity := range catalog[moduleID].KnownAs() {
			switch system, _, _ := strings.Cut(identity, ":"); {
			case system == "winget" || system == "chocolatey" || strings.HasPrefix(identity, CatalogPrefix):
				windows = append(windows, identity)
			case system != osName && isPlatformOS(system):
				others = append(others, identity)
			}
		}
		for _, other := range others {
			for _, identity := range windows {
				if p.Alternatives[other] == nil {
					for _, one := range p.Alternatives[identity] {
						alternatives[other] = append(alternatives[other], one) // forApp takes each one once
					}
				}
				if note := p.LeftBehind[identity]; note != "" && p.LeftBehind[other] == "" && notes[other] == "" {
					notes[other] = note
				}
			}
		}
	}
	maps.Copy(p.Alternatives, alternatives)
	maps.Copy(p.LeftBehind, notes)
}

// leftBehindNote returns the reason the catalogue gives for the first of
// identities it explains, or "".
func (p Preferences) leftBehindNote(identities []string) string {
	for _, identity := range identities {
		if note := p.LeftBehind[identity]; note != "" {
			return note
		}
	}
	return ""
}

// explain returns the note a plan shows for an unsupported package. The note of
// the module that claims the package wins; the leftBehind list only covers a
// package that no module explains.
func (p Preferences) explain(moduleNote string, identities []string) string {
	if moduleNote != "" {
		return moduleNote
	}
	return p.leftBehindNote(identities)
}

// suggestionNote is the note for a program that has no install here. When it
// has counterparts to offer and neither its module nor the leftBehind list
// says more, a generic note says what happens, why, and what to do. Whatever
// the note's source, a counterpart that installs through the system package
// manager needs an administrator step, and the note says so before the person
// chooses it.
func suggestionNote(note string, options []Alternative) string {
	if len(options) == 0 {
		return note
	}
	if note == "" {
		note = "Not installed. Endstate does not install this program on this system, but you can choose a counterpart instead: name one of the suggestions in your choices file, or leave it out."
	}
	var system []string
	for _, option := range options {
		if option.Install != nil && option.Install.Driver == NativeDriver {
			system = append(system, option.Name)
		}
	}
	if len(system) > 0 {
		note += " " + strings.Join(system, ", ") + " installs through the system package manager and needs an administrator step that you approve."
	}
	return note
}

func (p Preferences) forApp(app manifest.App) (Choice, []Alternative) {
	var choice Choice
	var options []Alternative
	for _, id := range AppIdentities(app) {
		c, ok := p.Choices[id]
		if ok && !c.Skip {
			if choice != (Choice{}) && c != choice {
				choice = Choice{Skip: true, conflicting: true}
			} else {
				choice = c
			}
		}
		for _, one := range p.Alternatives[id] {
			if !slices.ContainsFunc(options, func(a Alternative) bool { return a.ID == one.ID }) { // two names of one app
				options = append(options, one)
			}
		}
	}
	return choice, options
}
