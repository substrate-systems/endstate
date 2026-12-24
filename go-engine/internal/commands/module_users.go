// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// moduleUsers answers which modules hold the settings of an app. Every command that
// takes settings with an app, or leaves them out with it, asks here.
type moduleUsers struct {
	settings []manifest.PortableSetting
	packages map[string][]string // the modules that name a package, by its identity
	names    map[string]moduleNames
}

// moduleNames is how a module of an app knows its program without a package.
type moduleNames struct {
	same   []string         // its ID and its display name
	listed []*regexp.Regexp // in the list of installed software
}

// installedNames holds the compiled patterns: one run asks for all of the catalogue
// several times.
var installedNames sync.Map

// installedName compiles pattern, or gives nil when it is none.
func installedName(pattern string) *regexp.Regexp {
	if known, ok := installedNames.Load(pattern); ok {
		return known.(*regexp.Regexp)
	}
	compiled, _ := regexp.Compile(pattern)
	installedNames.Store(pattern, compiled)
	return compiled
}

// newModuleUsers reads catalog. settings are saved preferences, and each of them says
// itself which app and which module it is of.
func newModuleUsers(catalog map[string]*modules.Module, settings []manifest.PortableSetting) moduleUsers {
	users := moduleUsers{settings: settings, packages: map[string][]string{}, names: map[string]moduleNames{}}
	windows := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows) // the only list of installed software
	for id, m := range catalog {
		for _, identity := range m.SourceIdentities() {
			users.packages[strings.ToLower(identity)] = append(users.packages[strings.ToLower(identity)], id)
		}
		if m == nil || !strings.HasPrefix(id, "apps.") {
			continue
		}
		n := moduleNames{same: []string{nameKey(moduleDirName(id)), nameKey(m.DisplayName)}}
		if w := windows[id]; w != nil {
			for _, pattern := range w.Matches.UninstallDisplayName {
				if listed := installedName(pattern); listed != nil {
					n.listed = append(n.listed, listed)
				}
			}
		}
		users.names[id] = n
	}
	return users
}

// of finds the modules of app by its package, else by its name. A package that no
// module names belongs to the modules that name the same package without its last
// parts: a package manager puts the channel, the language or the edition after a dot.
// packages are the identities of distribution packages that app stands for. A row that
// Endstate made for a module without an app is of this module alone.
func (users moduleUsers) of(app manifest.App, packages ...string) map[string]bool {
	if app.StandsFor != "" {
		return map[string]bool{app.StandsFor: true}
	}
	found, known := map[string]bool{}, false
	for _, s := range users.settings {
		if s.AppID == app.ID {
			found[s.ModuleID] = true
		}
	}
	for _, name := range slices.Concat(modules.AppIdentities(app), packages) {
		for name = strings.ToLower(name); name != "" && len(users.packages[name]) == 0; {
			name = name[:max(strings.LastIndex(name, "."), 0)]
		}
		for _, id := range users.packages[name] {
			found[id], known = true, true
		}
	}
	if known {
		return found
	}
	name := strings.TrimSpace(app.DisplayName)
	for id, n := range users.names {
		same := func(own string) bool { return own != "" && (own == nameKey(name) || own == nameKey(app.ID)) }
		listed := func(own *regexp.Regexp) bool { return own.MatchString(name) }
		if slices.ContainsFunc(n.same, same) || slices.ContainsFunc(n.listed, listed) {
			found[id] = true
		}
	}
	return found
}

// nameKey is name without what two writings of it differ in, so that "Example Notes"
// and "example-notes" are the same, and "Example" and "Example++" are not.
func nameKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '+' || r == '#' {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// placedApp is an app with the modules that hold its settings.
type placedApp struct {
	app      manifest.App
	uses     map[string]bool
	packages []string // as in moduleUsers.of
}

func (a placedApp) label() string { return cmp.Or(strings.TrimSpace(a.app.DisplayName), a.app.ID) }

func (users moduleUsers) place(app manifest.App, packages ...string) placedApp {
	return placedApp{app, users.of(app, packages...), packages}
}
