// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// An outcome says what a person gets for one app of the file. The catalogue
// states elsewhere, not_needed and no_match; the engine finds the others.
const (
	OutcomeSameApp   = "same_app"
	OutcomePartial   = "partial"
	OutcomeStandIn   = "stand_in"
	OutcomeElsewhere = "elsewhere"
	OutcomeNotNeeded = "not_needed"
	OutcomeNoMatch   = "no_match"
	OutcomeUnknown   = "unknown"
)

// Facts are short texts about an app or a suggestion, for a person to read.
type Facts struct {
	What string `json:"what,omitempty"`
	Lose string `json:"lose,omitempty"`
	Need string `json:"need,omitempty"`
	Do   string `json:"do,omitempty"`
	Risk string `json:"risk,omitempty"`
}

// Suggestion is an Alternative as a plan shows it for one app.
type Suggestion struct {
	Alternative
	SameApp bool `json:"sameApp,omitempty"`
	// Installed is set only by plan and only when the computer has the suggestion.
	Installed bool `json:"installed,omitempty"`
	// Icon is what the lists of apps on this computer show for it, as a data address.
	Icon string `json:"icon,omitempty"`
	// App is what the choice of the suggestion would install.
	App   manifest.App `json:"-"`
	Facts *Facts       `json:"facts,omitempty"`
}

// factsClaims are the texts that need a source. Sources names the page that
// confirms each one, and a result never carries it.
type factsClaims struct {
	Lose    string            `json:"lose"`
	Need    string            `json:"need"`
	Do      string            `json:"do"`
	Risk    string            `json:"risk"`
	Sources map[string]string `json:"sources"`
}

func (c factsClaims) with(what string) Facts {
	return Facts{What: what, Lose: c.Lose, Need: c.Need, Do: c.Do, Risk: c.Risk}
}

// appFactsEntry is one app of catalog/app-facts.json.
type appFactsEntry struct {
	From     []string `json:"from"`
	ModuleID string   `json:"moduleId"`
	Name     string   `json:"name"`
	What     string   `json:"what"`
	On       map[string]struct {
		Outcome string `json:"outcome"`
		factsClaims
	} `json:"on"`
}

// suggestionFactsEntry is one suggestion of catalog/app-facts.json. From limits
// it to some of the apps that the suggestion serves.
type suggestionFactsEntry struct {
	Platform string   `json:"platform"`
	ID       string   `json:"id"`
	From     []string `json:"from"`
	What     string   `json:"what"`
	SameApp  bool     `json:"sameApp"`
	factsClaims
}

// appFacts is what the catalogue says about one app on the target system.
type appFacts struct {
	name, outcome string
	texts         Facts
}

// factsIndex holds the facts for one target system: the apps by module ID or
// source identity, the suggestions by ID and source identity, where an empty
// identity stands for every app.
type factsIndex struct {
	apps        map[string]appFacts
	suggestions map[[2]string]suggestionFactsEntry
}

// loadFacts reads the facts for goos. It leaves out an entry that it cannot
// read and names it in problems, because a text must never stop a plan.
func loadFacts(file, goos string) (index factsIndex, problems []string) {
	apps, suggestions, err := factsEntries(file)
	if errors.Is(err, os.ErrNotExist) {
		return index, nil
	}
	if err != nil {
		return index, []string{err.Error()}
	}
	index = factsIndex{apps: map[string]appFacts{}, suggestions: map[[2]string]suggestionFactsEntry{}}
	for i, raw := range apps {
		entry, err := parseAppFacts(raw)
		if err != nil {
			problems = append(problems, fmt.Sprintf("apps[%d]: %v", i, err))
			continue
		}
		keys, here := entry.From, entry.On[goos]
		if entry.ModuleID != "" {
			keys = []string{entry.ModuleID}
		}
		for _, key := range keys {
			if _, known := index.apps[key]; !known {
				index.apps[key] = appFacts{name: entry.Name, outcome: here.Outcome, texts: here.with(entry.What)}
			}
		}
	}
	for i, raw := range suggestions {
		entry, err := parseSuggestionFacts(raw)
		if err != nil {
			problems = append(problems, fmt.Sprintf("suggestions[%d]: %v", i, err))
			continue
		}
		if entry.Platform != goos {
			continue
		}
		if len(entry.From) == 0 {
			entry.From = []string{""}
		}
		for _, source := range entry.From {
			key := [2]string{entry.ID, source}
			if _, known := index.suggestions[key]; !known {
				index.suggestions[key] = entry
			}
		}
	}
	return index, problems
}

func factsEntries(file string) (apps, suggestions []json.RawMessage, err error) {
	var index struct {
		Version     int               `json:"version"`
		Apps        []json.RawMessage `json:"apps"`
		Suggestions []json.RawMessage `json:"suggestions"`
	}
	if err := readData(file, &index); err != nil {
		return nil, nil, err
	}
	if index.Version != 1 {
		return nil, nil, fmt.Errorf("unknown version %d", index.Version)
	}
	return index.Apps, index.Suggestions, nil
}

// NamedPackages gives the Windows package of each app that catalog/app-facts.json under root names, by that name.
func NamedPackages(root string) map[string]string {
	apps, _, err := factsEntries(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil {
		return nil
	}
	named := map[string]string{}
	for _, raw := range apps {
		if entry, err := parseAppFacts(raw); err == nil && entry.Name != "" && len(entry.From) > 0 && strings.HasPrefix(entry.From[0], "winget:") {
			named[entry.Name] = entry.From[0]
		}
	}
	return named
}

func parseAppFacts(raw json.RawMessage) (entry appFactsEntry, err error) {
	if err := strictly(raw, &entry); err != nil {
		return entry, err
	}
	if (len(entry.From) == 0) == (entry.ModuleID == "") {
		return entry, errors.New("name the packages in from, or a moduleId")
	}
	for goos, facts := range entry.On {
		if !isPlatformOS(goos) {
			return entry, fmt.Errorf("unknown system %q", goos)
		}
		if !slices.Contains([]string{"", OutcomeElsewhere, OutcomeNotNeeded, OutcomeNoMatch}, facts.Outcome) {
			return entry, fmt.Errorf("the catalogue cannot state the outcome %q", facts.Outcome)
		}
	}
	return entry, qualified(entry.From)
}

func parseSuggestionFacts(raw json.RawMessage) (entry suggestionFactsEntry, err error) {
	if err := strictly(raw, &entry); err != nil {
		return entry, err
	}
	if !isPlatformOS(entry.Platform) || entry.ID == "" {
		return entry, fmt.Errorf("unknown suggestion %q on %q", entry.ID, entry.Platform)
	}
	return entry, qualified(entry.From)
}

func strictly(raw json.RawMessage, entry any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(entry)
}

func qualified(sources []string) error {
	for _, source := range sources {
		if !strings.Contains(source, ":") {
			return fmt.Errorf("%q does not say which package manager it is from", source)
		}
	}
	return nil
}

// factsOf gives what the catalogue says about an app: by its module, else by
// one of its packages.
func (p Preferences) factsOf(byIdentity map[string][]*Module, identities []string, goos string) appFacts {
	owner := ""
	if mod, _ := pickInstaller(byIdentity, identities, goos); mod != nil {
		owner = mod.ID
	} else {
		owner, _ = firstMatchedModule(byIdentity, identities, goos)
	}
	for _, key := range append([]string{owner}, identities...) {
		if facts, ok := p.facts.apps[key]; ok {
			return facts
		}
	}
	return appFacts{}
}

// suggest gives the suggestions for an app, each with its facts for that app.
func (p Preferences) suggest(options []Alternative, identities []string, goos string) (suggestions []Suggestion) {
	for _, option := range options {
		s := Suggestion{Alternative: option, App: substitute(&AppResolution{}, option.ID, option, goos)}
		s.Equivalents = nil
		for _, source := range append(slices.Clone(identities), "") {
			if entry, ok := p.facts.suggestions[[2]string{option.ID, source}]; ok {
				s.SameApp, s.Facts = entry.SameApp, entry.with(entry.What).orNil()
				break
			}
		}
		suggestions = append(suggestions, s)
	}
	return suggestions
}

// offer is the package of mod for the row of its settings. The person chooses it by the name of the module.
func (p Preferences) offer(mod *Module, identities []string, goos string) Suggestion {
	platform := hostPlatform(mod, goos)
	note := "The save does not show that this app was installed: settings stay when somebody removes an app. Endstate installs it only when you choose it. Do not choose it if you have the app here already, for example unpacked from a ZIP file."
	if platform.Note != "" {
		note += " " + platform.Note
	}
	option := Alternative{ID: InventoryAppID(mod.ID), Name: mod.DisplayName, Note: note, Platform: goos, From: identities, ModuleID: mod.ID, Install: platform.Install}
	offer := p.suggest([]Alternative{option}, identities, goos)[0]
	offer.SameApp = true
	return offer
}

func (f Facts) orNil() *Facts {
	if f == (Facts{}) {
		return nil
	}
	return &f
}

// outcome says what the person gets, or "" when the reason or the note already
// says it and there is nothing to accept.
func (r AppResolution) outcome() string {
	switch r.Reason {
	case ReasonExcluded, ReasonConflictingChoices, ReasonUnknownChoice, ReasonDuplicatePackage, ReasonAmbiguousInstall, ReasonConflictingInstallClaim:
		return ""
	}
	if strings.HasPrefix(r.Reason, "native_") && r.Reason != "native_preview_required" {
		return ""
	}
	sameApp := slices.ContainsFunc(r.Suggestions, func(s Suggestion) bool {
		if r.Alternative != "" {
			return s.SameApp && s.ID == r.Alternative
		}
		return s.SameApp && r.Reason != "" // nothing installs before a choice
	})
	switch {
	case r.Class == ClassExact || sameApp:
		return OutcomeSameApp
	case r.Alternative != "":
		return OutcomeStandIn
	case r.Class == ClassLossy:
		return OutcomePartial
	case r.about.outcome == OutcomeElsewhere:
		return OutcomeElsewhere
	case len(r.Suggestions) > 0:
		return OutcomeStandIn
	case r.about.outcome != "":
		return r.about.outcome
	case r.Note != "":
		return ""
	}
	return OutcomeUnknown
}

// facts gives the texts that belong to outcome. Those beside a statement of the
// catalogue explain that statement only.
func (r AppResolution) facts(outcome string) *Facts {
	texts := r.about.texts
	if r.Alternative != "" || r.about.outcome != "" && r.about.outcome != outcome {
		texts = Facts{What: texts.What}
	}
	return texts.orNil()
}
