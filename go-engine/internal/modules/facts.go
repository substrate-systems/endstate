// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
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
	Listed   *listing `json:"listed"`
	On       map[string]struct {
		Outcome string `json:"outcome"`
		factsClaims
	} `json:"on"`
}

// listing is how the list of installed software of Windows shows a program that no package names. Each text is
// a pattern for the whole name, key or publisher, and the letter case does not count.
type listing struct {
	Names     []string `json:"names"`
	Key       string   `json:"key"`
	Publisher string   `json:"publisher"`
}

// ListedProgram is a program without a module that the catalogue knows by its uninstall entry. ID is the
// catalogue's own name for it.
type ListedProgram struct {
	ID             string
	names          []*regexp.Regexp
	key, publisher *regexp.Regexp
}

// Is says whether an uninstall entry is the program. names are the ways to write the name of the entry. A program with
// a key is known by it, and by its publisher if it has one. For one with only a name, arp.Judge decides.
func (p ListedProgram) Is(key, publisher string, names ...string) bool {
	var madeBy func(string) bool
	if p.publisher != nil {
		madeBy = func(name string) bool { return p.publisher.MatchString(strings.TrimSpace(name)) }
	}
	switch {
	case len(p.names) == 0 && p.key == nil,
		p.key != nil && (!p.key.MatchString(key) || madeBy != nil && !madeBy(publisher)),
		p.key == nil && arp.Judge(key, publisher, true, madeBy) < arp.Named:
		return false
	}
	return len(p.names) == 0 || slices.ContainsFunc(names, func(name string) bool {
		return slices.ContainsFunc(p.names, func(known *regexp.Regexp) bool { return known.MatchString(name) })
	})
}

// program compiles the patterns of the entry.
func (e appFactsEntry) program() (p ListedProgram, err error) {
	whole := func(pattern string) *regexp.Regexp {
		if pattern == "" {
			return nil
		}
		compiled, failure := regexp.Compile(`^(?i:` + pattern + `)$`)
		err = cmp.Or(err, failure)
		return compiled
	}
	p = ListedProgram{ID: e.From[0], key: whole(e.Listed.Key), publisher: whole(e.Listed.Publisher)}
	for _, name := range e.Listed.Names {
		p.names = append(p.names, whole(name))
	}
	return p, err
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
	facts, err := readFacts(file)
	if errors.Is(err, os.ErrNotExist) {
		return index, nil
	}
	if err != nil {
		return index, []string{err.Error()}
	}
	index = factsIndex{apps: map[string]appFacts{}, suggestions: map[[2]string]suggestionFactsEntry{}}
	for _, module := range slices.Sorted(maps.Keys(facts.Publishers)) {
		if _, err := parsePublishers(facts.Publishers[module]); err != nil {
			problems = append(problems, fmt.Sprintf("publishers[%s]: %v", module, err))
		}
	}
	for i, raw := range facts.Apps {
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
	for i, raw := range facts.Suggestions {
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

// factsFile is catalog/app-facts.json before somebody reads its entries.
type factsFile struct {
	Version    int                        `json:"version"`
	Publishers map[string]json.RawMessage `json:"publishers"` // by module ID, or by the package of an app without a module
	// What a person must know when an uninstall entry brings the app, by module ID.
	EntryNotes map[string]string `json:"entryNotes"`

	Apps        []json.RawMessage `json:"apps"`
	Suggestions []json.RawMessage `json:"suggestions"`
}

func readFacts(file string) (facts factsFile, err error) {
	if err := readData(file, &facts); err != nil {
		return factsFile{}, err
	}
	if facts.Version != 1 {
		return factsFile{}, fmt.Errorf("unknown version %d", facts.Version)
	}
	return facts, nil
}

// Publishers gives the publishers that catalog/app-facts.json under root knows, as arp.AnyOf takes them, by the ID of a
// module or by the package of an app that the file names without one. An app whose entry nobody can read has none, and
// then waits for a choice instead of installing.
func Publishers(root string) map[string][]string {
	facts, err := readFacts(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil {
		return nil
	}
	known := map[string][]string{}
	for module, raw := range facts.Publishers {
		if keys, err := parsePublishers(raw); err == nil {
			known[module] = keys
		}
	}
	return known
}

// EntryNotes gives what catalog/app-facts.json under root says of an uninstall entry on Windows, by the ID of the module
// whose app it brings. A row without such an entry, as from a save of Linux, does not show it.
func EntryNotes(root string) map[string]string {
	facts, _ := readFacts(filepath.Join(root, "catalog", "app-facts.json"))
	return facts.EntryNotes
}

func parsePublishers(raw json.RawMessage) (keys []string, err error) {
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil, err
	}
	for _, name := range names {
		keys = append(keys, arp.PublisherKey(name))
	}
	if len(keys) == 0 || slices.Contains(keys, "") {
		return nil, errors.New("a publisher has a name")
	}
	return keys, nil
}

// NamedPackages gives the Windows package of each app that catalog/app-facts.json under root names, by that name.
func NamedPackages(root string) map[string]string {
	facts, err := readFacts(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil {
		return nil
	}
	named := map[string]string{}
	for _, raw := range facts.Apps {
		if entry, err := parseAppFacts(raw); err == nil && entry.Name != "" && len(entry.From) > 0 && strings.HasPrefix(entry.From[0], "winget:") {
			named[entry.Name] = entry.From[0]
		}
	}
	return named
}

// ListedPrograms gives the programs that catalog/app-facts.json under root describes by their uninstall entry.
func ListedPrograms(root string) (programs []ListedProgram) {
	facts, err := readFacts(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil {
		return nil
	}
	for _, raw := range facts.Apps {
		if entry, err := parseAppFacts(raw); err == nil && entry.Listed != nil {
			program, _ := entry.program()
			programs = append(programs, program)
		}
	}
	return programs
}

func parseAppFacts(raw json.RawMessage) (entry appFactsEntry, err error) {
	if err := strictly(raw, &entry); err != nil {
		return entry, err
	}
	if (len(entry.From) == 0) == (entry.ModuleID == "") {
		return entry, errors.New("name the packages in from, or a moduleId")
	}
	ofCatalog := func(source string) bool { return strings.HasPrefix(source, CatalogPrefix) }
	switch listed := entry.Listed; {
	case listed == nil:
		if slices.ContainsFunc(entry.From, ofCatalog) {
			return entry, errors.New("say in listed how Windows lists the program")
		}
	case entry.ModuleID != "":
		return entry, errors.New("a module names its app itself, and publishers says who publishes it")
	case len(entry.From) != 1 || !ofCatalog(entry.From[0]):
		return entry, errors.New("listed is for one name of the catalogue")
	case len(listed.Names) == 0 && listed.Key == "" || slices.Contains(listed.Names, ""):
		return entry, errors.New("listed has no name and no key")
	default:
		if _, err := entry.program(); err != nil {
			return entry, err
		}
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

// offer is the package of mod for the row of its settings, or of an uninstall entry that only has its name. The
// person chooses it by the name of the module.
func (p Preferences) offer(mod *Module, app manifest.App, identities []string, goos string) Suggestion {
	platform := hostPlatform(mod, goos)
	note := "The save does not show that this app was installed: settings stay when somebody removes an app. Endstate installs it only when you choose it. Do not choose it if you have the app here already, for example unpacked from a ZIP file."
	if app.NamedLike != "" {
		note = "Is this the app that you had? The save has an app with this name, but does not show that it is this one: another app can have the same name. Endstate installs it only when you choose it."
	}
	if app.AnotherForm != "" {
		note = app.AnotherForm
	}
	for _, more := range []string{platform.Note, app.EntryNote} {
		if more != "" {
			note += " " + more
		}
	}
	option := Alternative{ID: InventoryAppID(mod.ID), Name: mod.DisplayName, Note: note, Platform: goos, From: identities, ModuleID: mod.ID, Install: installOf(app, platform)}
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
