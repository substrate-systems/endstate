// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"cmp"
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Owner is the one program of a Windows computer that has the settings of a module, when several fit it. The
// name of a program is no proof, and all of them can stand beside each other: the app, a beta of it, its help.
type Owner struct {
	m    *Module
	fit  fit
	save []*manifest.InstallFingerprint // of the rows that the save has for this program
}

// fit says how a program fits a module. The first one is a package that the module names.
type fit struct {
	maker   string // the key of its publisher, when it differs from the known ones
	kind    int
	more    int    // the words that the name has beside those that the module expects
	program string // the key of its name
}

const (
	fitsByPackage = iota
	fitsByName    // the name is all of a name that the module expects
	fitsByStart   // the name has more than that
)

func (a fit) compare(b fit) int {
	return cmp.Or(cmp.Compare(min(len(a.maker), 1), min(len(b.maker), 1)), cmp.Compare(a.kind, b.kind), cmp.Compare(a.more, b.more), strings.Compare(a.program, b.program), strings.Compare(a.maker, b.maker))
}

// OwnerAmong finds the owner of m's settings among the programs of the save and of this computer. The best fit
// is a package that m names, then a program with all of the name that m expects, then the one with the fewest
// more words, and then the first name. A program with a publisher that nobody knows for the app comes after all of
// these. Copies of one program, such as two versions of it, are one. held says that the save has settings of m. They
// belong to the best fit in the save, also when that program is no longer here. Neither the order of apps nor their
// keys count.
func (m *Module) OwnerAmong(apps []manifest.App, held bool) (owner Owner, found bool) {
	if held {
		if owner, found = m.bestOf(apps, true); found {
			return owner, true
		}
	}
	return m.bestOf(apps, false)
}

// CopiesAmong gives the installed copies of the owner, see Here. Without an owner it gives the programs that only have
// a name that m expects. They have no ID, so that a capture reads nothing for them and says so.
func (m *Module) CopiesAmong(apps []manifest.App, held bool) (copies []manifest.App) {
	if owner, found := m.OwnerAmong(apps, held); found {
		return owner.Here(apps)
	}
	for _, app := range apps {
		if app.Installed && app.Refs[PlatformWindows] == "" && m.ListedAs(app.DisplayName) {
			app.ID = ""
			copies = append(copies, app)
		}
	}
	return copies
}

func (m *Module) bestOf(apps []manifest.App, inSave bool) (owner Owner, found bool) {
	owner.m = m
	for _, app := range apps {
		if inSave && !app.InSave {
			continue
		}
		if its, fits := m.fitOf(app); fits && (!found || its.compare(owner.fit) < 0) {
			owner.fit, found = its, true
		}
	}
	for _, app := range apps {
		if its, fits := m.fitOf(app); fits && app.InSave && its == owner.fit && app.Fingerprint != nil {
			owner.save = append(owner.save, app.Fingerprint)
		}
	}
	return owner, found
}

// Is says that app is the owner, or another copy of the same program. When the save has the program, IsAgain decides
// between entries with the same name.
func (o Owner) Is(app manifest.App) bool {
	its, fits := o.m.fitOf(app)
	if !fits || len(o.save) == 0 || its.kind == fitsByPackage {
		return fits && its == o.fit
	}
	its.maker = o.fit.maker
	return its == o.fit && slices.ContainsFunc(o.save, func(saved *manifest.InstallFingerprint) bool { return o.m.IsAgain(saved, app.Fingerprint) })
}

// Shares says that app can have the settings when the owner is left out: it is the owner, or another copy of
// the app, such as one from its maker's site beside the package.
func (o Owner) Shares(app manifest.App) bool {
	its, fits := o.m.fitOf(app)
	return fits && its.maker == "" && its.kind <= fitsByName || o.Is(app)
}

// ByStart says that the owner has only the start of the name that the module expects.
func (o Owner) ByStart() bool { return o.fit.kind == fitsByStart }

// ByPackage says that the module names the package of the owner.
func (o Owner) ByPackage() bool { return o.fit.kind == fitsByPackage }

// Here gives the installed copies of the owner, the newest one first. One without an ID has no row in a save.
func (o Owner) Here(apps []manifest.App) (here []manifest.App) {
	for _, app := range apps {
		if app.Installed && o.Is(app) {
			here = append(here, app)
		}
	}
	if !o.ByPackage() {
		slices.SortStableFunc(here, func(a, b manifest.App) int {
			if (a.ID == "") != (b.ID == "") {
				return strings.Compare(b.ID, a.ID)
			}
			// The save can have a program from an unknown maker, and the one from the known maker can be here as well.
			return cmp.Or(cmp.Compare(o.distance(a), o.distance(b)), arp.NewerFirst(versionOfEntry(a), versionOfEntry(b)), strings.Compare(a.DisplayName, b.DisplayName), strings.Compare(a.ID, b.ID))
		})
	}
	return here
}

func (o Owner) distance(app manifest.App) int {
	if its, _ := o.m.fitOf(app); its != o.fit {
		return 1
	}
	return 0
}

func versionOfEntry(app manifest.App) string {
	if app.Fingerprint == nil {
		return app.InstalledVersion
	}
	return cmp.Or(app.InstalledVersion, app.Fingerprint.Version)
}

func (m *Module) fitOf(app manifest.App) (its fit, fits bool) {
	if ref := app.Refs[PlatformWindows]; ref != "" {
		identity, matches := PackageIdentity(PlatformWindows, app.Driver, ref), m.windowsMatches()
		names := func(driver string, refs []string) bool {
			return slices.ContainsFunc(refs, func(ref string) bool {
				return strings.EqualFold(PackageIdentity(PlatformWindows, driver, ref), identity)
			})
		}
		installs := m.PlatformFor(PlatformWindows)
		return its, names("winget", matches.Winget) || names("chocolatey", matches.Chocolatey) ||
			installs != nil && installs.Install != nil && names(installs.Install.Driver, []string{installs.Install.Ref})
	}
	if !m.ListedAs(app.DisplayName) {
		return its, false
	}
	maker := ""
	if app.Fingerprint != nil {
		switch arp.DoubtOf(app.Fingerprint.Key, app.Fingerprint.Publisher, m.makers) {
		case arp.OtherProgram:
			return its, false
		case arp.OtherMaker:
			maker = arp.PublisherKey(app.Fingerprint.Publisher)
		}
	}
	program := arp.Program(app.DisplayName)
	its = fit{maker: maker, kind: fitsByStart, more: -1, program: arp.NameKey(program)}
	if slices.Contains([]string{arp.NameKey(strings.TrimPrefix(m.ID, "apps.")), arp.NameKey(m.DisplayName)}, its.program) {
		return fit{maker: maker, kind: fitsByName, program: its.program}, true
	}
	for _, known := range m.listedNames() {
		for _, name := range []string{program, app.DisplayName} {
			expected := arp.Program(known.FindString(name))
			switch more := words(program) - words(expected); {
			case !known.MatchString(name):
				continue
			case arp.NameKey(expected) == its.program:
				return fit{maker: maker, kind: fitsByName, program: its.program}, true
			case strings.ContainsFunc(strings.Replace(its.program, arp.NameKey(expected), "", 1), unicode.IsLetter):
				more = max(more, 1)
				fallthrough
			default:
				if more = max(more, 0); its.more < 0 || more < its.more {
					its.more = more
				}
			}
		}
	}
	return its, true
}

// words counts the words of name. A number alone is none.
func words(name string) (count int) {
	for _, word := range strings.Fields(name) {
		if strings.ContainsFunc(word, unicode.IsLetter) {
			count++
		}
	}
	return count
}

// IsAgain says whether entry, which has the name of the saved app, is that app. The key of the saved entry proves it.
// Under another key, a publisher speaks against it when neither the save nor the catalogue has it for the app. The key
// of a store always does.
func (m *Module) IsAgain(saved, entry *manifest.InstallFingerprint) bool {
	if entry == nil {
		return true
	}
	if saved == nil {
		saved = &manifest.InstallFingerprint{}
	}
	switch arp.DoubtOf(entry.Key, entry.Publisher, slices.Concat(m.makers, []string{saved.Publisher})) {
	case arp.NoDoubt:
		return true
	case arp.OtherProgram:
		return false
	}
	return strings.EqualFold(strings.TrimSpace(saved.Key), strings.TrimSpace(entry.Key)) && strings.TrimSpace(entry.Key) != ""
}

// OfStore says that entry has the key of a store or of a web page that a browser shows as an app: it is never the app
// of a module, whatever its name is.
func OfStore(entry *manifest.InstallFingerprint) bool {
	return entry != nil && arp.DoubtOf(entry.Key, "", nil) == arp.OtherProgram
}

// IsNamed says whether name, from the list of installed software, is all of a name that m expects, and not only
// its start. A version, an architecture and the words of an installer do not count.
func (m *Module) IsNamed(name string) bool {
	its, fits := m.fitOf(manifest.App{DisplayName: name})
	return fits && its.kind == fitsByName
}

// listedNames are the names that m expects in the list of installed software. One run asks for all of the
// catalogue several times, so each pattern is compiled once.
func (m *Module) listedNames() (names []*regexp.Regexp) {
	for _, pattern := range m.windowsMatches().UninstallDisplayName {
		if known := ListedName(pattern); known != nil {
			names = append(names, known)
		}
	}
	return names
}

var listedNames sync.Map

// ListedName compiles pattern, or gives nil when it is none.
func ListedName(pattern string) *regexp.Regexp {
	if known, ok := listedNames.Load(pattern); ok {
		return known.(*regexp.Regexp)
	}
	compiled, _ := regexp.Compile(pattern)
	listedNames.Store(pattern, compiled)
	return compiled
}

// attachMakers gives each module the publishers that catalog/app-facts.json has for it. Without them only the
// maker in a save speaks against an entry.
func attachMakers(catalog map[string]*Module, repoRoot string) {
	var facts struct {
		Publishers map[string]json.RawMessage `json:"publishers"`
	}
	data, _, err := safepath.ReadRegularFileBounded(filepath.Join(repoRoot, "catalog", "app-facts.json"), 1<<20)
	if err != nil || json.Unmarshal(manifest.StripJsoncComments(data), &facts) != nil {
		return // whoever reads the facts reports it
	}
	for id := range maps.Keys(facts.Publishers) {
		if m := catalog[id]; m != nil {
			_ = json.Unmarshal(facts.Publishers[id], &m.makers)
		}
	}
}
