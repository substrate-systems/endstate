// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Owner is the one program that has the settings of a module, when several fit it. The name of a program is no proof,
// and all of them can stand beside each other: the app, a beta of it, its help.
type Owner struct {
	Copies []manifest.App // the best one first
	m      *Module
	fit    fit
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

// OwnerAmong finds the owner of m's settings among apps. The best fit is a package that m names, then a program with
// all of the name that m expects, then the one with the fewest more words, and then the first name. A program with a
// publisher that nobody knows for the app comes after all of these. Copies of one program, such as two versions of it,
// are one. Neither the order of apps nor their keys count.
func (m *Module) OwnerAmong(apps []manifest.App) (owner Owner, found bool) {
	for _, app := range apps {
		switch its, fits := m.fitOf(app); {
		case !fits:
		case !found || its.compare(owner.fit) < 0:
			owner, found = Owner{[]manifest.App{app}, m, its}, true
		case its == owner.fit:
			owner.Copies = append(owner.Copies, app)
		}
	}
	slices.SortStableFunc(owner.Copies, func(a, b manifest.App) int {
		switch {
		case a.Installed != b.Installed:
			return map[bool]int{true: -1, false: 1}[a.Installed]
		case (a.ID == "") != (b.ID == ""): // without an ID it has no row in a save
			return strings.Compare(b.ID, a.ID)
		case owner.fit.kind == fitsByPackage:
			return 0
		}
		return cmp.Or(arp.NewerFirst(versionOfEntry(a), versionOfEntry(b)), strings.Compare(a.DisplayName, b.DisplayName), strings.Compare(a.ID, b.ID))
	})
	return owner, found
}

// CopiesAmong gives the copies of the owner among apps. Without an owner it gives the programs that only have a name
// that m expects. They have no ID, so that a capture reads nothing for them and says so.
func (m *Module) CopiesAmong(apps []manifest.App) (copies []manifest.App) {
	if owner, found := m.OwnerAmong(apps); found {
		return owner.Copies
	}
	for _, app := range apps {
		if app.Refs[PlatformWindows] == "" && m.ListedAs(app.DisplayName) && !OfStore(app.Fingerprint) {
			app.ID = ""
			copies = append(copies, app)
		}
	}
	slices.SortStableFunc(copies, func(a, b manifest.App) int { return strings.Compare(a.DisplayName, b.DisplayName) })
	return copies
}

// Shares says that app can have the settings when the owner is left out: it is the owner, or another copy of
// the app, such as one from its maker's site beside the package.
func (o Owner) Shares(app manifest.App) bool {
	its, fits := o.m.fitOf(app)
	return fits && (its == o.fit || its.maker == "" && its.kind != fitsByStart)
}

// ByPackage says that the module names the package of the owner.
func (o Owner) ByPackage() bool { return o.fit.kind == fitsByPackage }

func versionOfEntry(app manifest.App) string {
	if app.Fingerprint == nil {
		return app.InstalledVersion
	}
	return cmp.Or(app.InstalledVersion, app.Fingerprint.Version)
}

// Fits says whether app can have the settings of m on Windows.
func (m *Module) Fits(app manifest.App) bool {
	_, fits := m.fitOf(app)
	return fits
}

// IsApp says whether app is the app of m, and not only a program with a similar name: m names its package or one that
// it is a channel of, or its name is all of a name that m expects. A version, an architecture and the words of an
// installer do not count.
func (m *Module) IsApp(app manifest.App) bool { return m.Closeness(app) > 0 }

// Closeness is 2 for the app of m, 1 for what can be another program, and 0 for a program that only has a similar name.
// A channel of the package that has more words in its name can keep its settings in a place of its own, and an entry
// with all of the name can be of another maker than the catalogue knows.
func (m *Module) Closeness(app manifest.App) int {
	its, fits := m.fitOf(app)
	switch {
	case !fits || its.kind == fitsByStart:
		return 0
	case its.maker != "":
		return 1
	case its.kind == fitsByName && its.more > 0:
		app.Refs = nil
		if its, fits = m.fitOf(app); !fits || its.kind == fitsByStart || its.maker != "" {
			return 1
		}
	}
	return 2
}

// fitOf judges app by its package, else by its name. A package that no module names is another channel, language or
// edition of the package before its last dot, or it has all of the name. Other packages have settings of their own.
func (m *Module) fitOf(app manifest.App) (its fit, fits bool) {
	packages := m.packages
	if packages == nil { // a module that no catalogue holds
		packages = PackagesOf(map[string]*Module{m.ID: m})
	}
	identity := strings.ToLower(PackageIdentity(PlatformWindows, app.Driver, app.Refs[PlatformWindows]))
	for name := identity; name != ""; name = name[:max(strings.LastIndex(name, "."), 0)] {
		if by := packages[name]; len(by) > 0 {
			if name != identity {
				its = fit{kind: fitsByName, more: 1}
			}
			return its, slices.Contains(by, m.ID)
		}
	}
	if !m.ListedAs(app.DisplayName) {
		return its, false
	}
	maker := ""
	if app.Fingerprint != nil {
		// What the name has beside the program counts in kind.
		switch arp.Judge(app.Fingerprint.Key, app.Fingerprint.Publisher, true, arp.AnyOf(m.makers)) {
		case arp.Another:
			return its, false
		case arp.Doubtful:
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
	return its, identity == ""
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
	makers := slices.Clone(m.makers)
	if maker := arp.PublisherKey(saved.Publisher); maker != "" {
		makers = append(makers, maker)
	}
	switch arp.Judge(entry.Key, entry.Publisher, true, arp.AnyOf(makers)) {
	case arp.Proven, arp.Named:
		return true
	case arp.Another:
		return false
	}
	return strings.EqualFold(strings.TrimSpace(saved.Key), strings.TrimSpace(entry.Key)) && strings.TrimSpace(entry.Key) != ""
}

// OfStore says that entry has the key of a store or of a web page that a browser shows as an app: it is never the app
// of a module, whatever its name is.
func OfStore(entry *manifest.InstallFingerprint) bool {
	return entry != nil && arp.Judge(entry.Key, "", true, nil) == arp.Another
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

// PackagesOf gives the modules of catalog that name each package, by its identity in lower case.
func PackagesOf(catalog map[string]*Module) map[string][]string {
	packages := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		for _, identity := range catalog[id].KnownAs() {
			identity = strings.ToLower(identity)
			packages[identity] = append(packages[identity], id)
		}
	}
	return packages
}

// attachOwners gives each module the packages of all modules, and the publishers that catalog/app-facts.json has for
// it. Without them only the maker in a save speaks against an entry.
func attachOwners(catalog map[string]*Module, repoRoot string) {
	packages, makers := PackagesOf(catalog), Publishers(repoRoot)
	for id, m := range catalog {
		m.packages, m.makers = packages, makers[id]
	}
}
