// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

// moduleUsers answers which modules hold the settings of an app. Every command that
// takes settings with an app, or leaves them out with it, asks here.
type moduleUsers struct {
	settings []manifest.PortableSetting
	packages map[string][]string // the modules that name a package, by its identity
	names    map[string]moduleNames
	crossing bool                    // the save is on its way to another system
	named    map[string]string       // the package of each app without a module, by nameKey of its name
	listed   []modules.ListedProgram // the programs without a package and without a module
	// publishers are those of the app of each module, as arp.PublisherKey writes them.
	publishers map[string][]string
	// The catalogue has answers for programs that no package names. It has them for Linux only.
	unpackaged bool
}

// moduleNames is how a module of an app knows its program without a package.
type moduleNames struct {
	same   []string         // its ID and its display name
	listed []*regexp.Regexp // in the list of installed software
	whole  []*regexp.Regexp // those of listed that describe a name from its start to its end
	own    string           // the package that it names itself for Windows
	// recognised says that own is only the package that the module recognises its app by.
	recognised bool
	crossing   bool   // as in moduleUsers
	major      string // on another system, the number at the end of the module's ID, as in "example-3"
	noModule   bool   // an app of the facts file, which only its exact name finds
	explains   bool   // on Linux, no package names the app, and the module installs nothing and only says something about it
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
		for _, identity := range m.KnownAs() {
			users.packages[strings.ToLower(identity)] = append(users.packages[strings.ToLower(identity)], id)
		}
		if m == nil || !strings.HasPrefix(id, "apps.") {
			continue
		}
		n := moduleNames{same: []string{nameKey(moduleDirName(id)), nameKey(m.DisplayName)}}
		if w := windows[id]; w != nil {
			n.own = w.OwnWindowsPackage()
			for _, pattern := range w.Matches.UninstallDisplayName {
				if listed := installedName(pattern); listed != nil {
					n.listed = append(n.listed, listed)
					if strings.HasPrefix(strings.TrimPrefix(pattern, "(?i)"), "^") && strings.HasSuffix(pattern, "$") {
						n.whole = append(n.whole, listed)
					}
				}
			}
		}
		users.names[id] = n
	}
	return users
}

// onAnotherSystem also counts the one Windows package that a module without an own package
// recognises its app by, the package of each app in named that no module is for, and the programs of listed that
// no package names. There the package names the app and installs nothing.
func (users moduleUsers) onAnotherSystem(goos string, catalog map[string]*modules.Module, named map[string]string, listed []modules.ListedProgram) moduleUsers {
	users.crossing, users.unpackaged = true, goos == modules.PlatformLinux
	windows := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	for id, n := range users.names {
		n.crossing, n.major = true, id[strings.LastIndex(id, "-")+1:]
		if w := windows[id]; w != nil && n.own == "" {
			n.own, n.recognised = w.WindowsPackage(), true
			if n.unpackaged() && !users.unpackaged {
				n.own = ""
			}
			here := catalog[id].PlatformFor(goos)
			n.explains = n.unpackaged() && (here == nil || here.Install == nil || here.Class == modules.ClassUnsupported)
		}
		users.names[id] = n
	}
	users.named = map[string]string{}
	for name, identity := range named {
		if len(users.packages[strings.ToLower(identity)]) == 0 {
			users.named[nameKey(name)] = identity
			users.names[identity] = moduleNames{same: []string{nameKey(name)}, own: identity, crossing: true, noModule: true}
		}
	}
	if !users.unpackaged {
		return users
	}
	users.listed = listed
	for _, program := range listed {
		users.names[program.ID] = moduleNames{own: program.ID, crossing: true, noModule: true}
	}
	return users
}

// notInstalledByItself describes the key of an uninstall entry that a store or a browser wrote: Steam, GOG or a web
// page that a browser shows as an app. Such an entry can have the name of any app.
var notInstalledByItself = regexp.MustCompile(`(?i)^(?:steam app \d+|\d+_is1|[0-9a-f]{32})$`)

// proves says whether the uninstall entry app shows that it is the app of module: its publisher is one that the
// catalogue knows for that app. A name alone shows nothing.
func (users moduleUsers) proves(app manifest.App, module string) bool {
	return !notInstalledByItself.MatchString(app.Fingerprint.Key) &&
		slices.Contains(users.publishers[module], arp.PublisherKey(app.Fingerprint.Publisher))
}

// anotherProgram says that the entry is not the app of module. Where the module installs the app, the person decides
// that. A sentence about the app of another publisher would only be wrong.
func (users moduleUsers) anotherProgram(app manifest.App, module string) bool {
	return users.names[module].explains && len(users.publishers[module]) > 0 && !users.proves(app, module)
}

// An installer can put more into the name of its entry than the program and its version.
var (
	forWhomInName       = regexp.MustCompile(`(?i)\((?:(?:current |all )?users?|machine|system|installed for [^()]*)\)`)
	beforeVersionInName = regexp.MustCompile(`(?i)\b(?:release|version) (v?[0-9])`)
	editionInName       = regexp.MustCompile(`\s*\[[^\[\]]*\]\s*$`)
	trademarkInName     = regexp.MustCompile(`(?i)[®™]|\((?:r|tm)\)`)
)

// withoutInstallerWords is name without whom the program is for and without the word before its version.
func withoutInstallerWords(name string) string {
	return strings.TrimSpace(beforeVersionInName.ReplaceAllString(forWhomInName.ReplaceAllString(name, " "), "$1"))
}

// crossingModuleOf is the module whose Windows package names the uninstall entry app on another system, or "".
// A module of the major version, as "Example 3" for "Example 3.0.4", comes before the one of the app. Several
// modules may fit when all of them have the same package.
func (users moduleUsers) crossingModuleOf(app manifest.App) string {
	name, version := strings.TrimSpace(app.DisplayName), app.Fingerprint.Version
	program := arp.ProgramName(withoutInstallerWords(name))
	for _, id := range slices.Sorted(maps.Keys(users.names)) {
		if n := users.names[id]; n.own != "" && n.isMajor(name, version) && !users.anotherProgram(app, id) {
			return id
		}
	}
	fits := users.of(app)
	if len(fits) == 0 {
		fits = users.of(manifest.App{DisplayName: program})
	}
	maps.DeleteFunc(fits, func(id string, _ bool) bool { return users.names[id].noModule || users.anotherProgram(app, id) })
	module, own := "", ""
	for _, id := range slices.Sorted(maps.Keys(fits)) {
		n := users.names[id]
		if own != "" && !strings.EqualFold(n.own, own) || n.own == "" {
			return ""
		}
		own = n.own
		// The ID or display name of a module can also be the name of another program of the same maker.
		listed := func(known *regexp.Regexp) bool { return known.MatchString(name) || known.MatchString(program) }
		if module == "" && n.isApp(name, version) && (!n.recognised || len(n.listed) == 0 && !n.unpackaged() || slices.ContainsFunc(n.listed, listed)) {
			module = id
		}
	}
	return module
}

// unpackaged says that no Windows package names the app of the module.
func (n moduleNames) unpackaged() bool { return strings.HasPrefix(n.own, modules.CatalogPrefix) }

// listedProgramOf is the catalogue's name of the program that app is, for one without a package and a module, or "".
func (users moduleUsers) listedProgramOf(app manifest.App) string {
	name := strings.TrimSpace(app.DisplayName)
	bare := strings.Join(strings.Fields(arp.WithoutVersionNumber(arp.WithoutArchitecture(withoutInstallerWords(name)))), " ")
	for _, program := range users.listed {
		if program.Is(app.Fingerprint.Key, app.Fingerprint.Publisher, name, bare) {
			return program.ID
		}
	}
	return ""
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
	if known || strings.HasPrefix(app.OwnPackage, modules.CatalogPrefix) { // the catalogue says which program it is
		return found
	}
	name, own := strings.TrimSpace(app.DisplayName), nameKey(app.ID)
	for id, n := range users.names {
		if n.fit(name) || own != "" && slices.Contains(n.same, own) {
			found[id] = true
		}
	}
	if program := arp.ProgramName(name); len(found) == 0 && program != name {
		for id, n := range users.names {
			if n.fit(program) {
				found[id] = true
			}
		}
	}
	return found
}

// fit says whether a program with this name is the one of the module.
func (n moduleNames) fit(name string) bool {
	return slices.ContainsFunc(n.same, func(own string) bool { return own != "" && own == nameKey(name) }) ||
		slices.ContainsFunc(n.listed, func(own *regexp.Regexp) bool { return own.MatchString(name) })
}

// onlyModuleOf is the module of app when exactly one holds its settings, or "".
func (users moduleUsers) onlyModuleOf(app manifest.App) string {
	if uses := slices.Collect(maps.Keys(users.of(app))); len(uses) == 1 {
		return uses[0]
	}
	return ""
}

// isApp says whether an uninstall entry is the program of that own package. Its version counts only
// when the package has a major version as its last part. On another system the whole ID of the package is
// also a name, and what an installer adds to the name does not count.
func (n moduleNames) isApp(name, version string) bool {
	switch {
	case n.noModule:
		return slices.Contains(n.same, exactKey(name))
	case n.isMajor(name, version):
		return true
	}
	last := n.own[strings.LastIndexAny(n.own, ":.")+1:]
	if _, err := strconv.Atoi(last); err == nil && arp.MajorVersion(name, version) != last {
		return false
	}
	names := append([]string{nameKey(last)}, n.same...)
	if n.crossing {
		_, ref, _ := strings.Cut(n.own, ":")
		name, names = withoutInstallerWords(name), append(names, nameKey(ref))
	}
	program := arp.ProgramName(name)
	return slices.Contains(names, nameKey(program)) ||
		slices.ContainsFunc(n.whole, func(own *regexp.Regexp) bool { return own.MatchString(program) })
}

// isMajor says whether the entry is the major version that the module is for, as "Example 3.0.4" for "example-3".
func (n moduleNames) isMajor(name, version string) bool {
	major := arp.MajorVersion(name, version)
	return n.crossing && major != "" && major == n.major && slices.Contains(n.same, nameKey(arp.ProgramName(withoutInstallerWords(name))+major))
}

// exactKey is nameKey without a version that has a dot. A whole number stays: "Example 2" can be another app.
func exactKey(name string) string {
	return nameKey(arp.WithoutVersionNumber(arp.WithoutArchitecture(withoutInstallerWords(name))))
}

// ownPackage is the module whose own package app can get, or "": app is the row for the settings of that
// module, or its uninstall entry is that very app. A manual app that a person wrote stays manual.
func (users moduleUsers) ownPackage(app manifest.App) string {
	if len(modules.AppIdentities(app)) > 0 || app.StandsFor == "" && (app.Manual != nil || app.Fingerprint == nil) {
		return ""
	}
	if users.crossing && app.StandsFor == "" {
		if users.unpackaged {
			app.DisplayName = trademarkInName.ReplaceAllString(editionInName.ReplaceAllString(app.DisplayName, ""), "")
		}
		module := users.crossingModuleOf(app)
		if module != "" && users.proves(app, module) {
			return module
		}
		// A store, a driver or an app without a module can have the name of the app of a module.
		return cmp.Or(users.listedProgramOf(app), users.named[exactKey(strings.TrimSpace(app.DisplayName))], module)
	}
	module := users.onlyModuleOf(app)
	if n := users.names[module]; n.own == "" || app.StandsFor == "" && !n.isApp(app.DisplayName, app.Fingerprint.Version) {
		return ""
	}
	return module
}

// chocolateyVariant is the end of the package that holds the program when Chocolatey splits an app in two.
var chocolateyVariant = regexp.MustCompile(`^(chocolatey:.+)\.(install|portable)$`)

// isOwn says whether identity is that own package, or the variant that holds the program.
func (n moduleNames) isOwn(identity string) bool {
	whole := func(identity string) string {
		return chocolateyVariant.ReplaceAllString(strings.ToLower(identity), "$1")
	}
	return whole(identity) == whole(n.own)
}

// itself says whether something with this identity and name is the app of module. Another edition can be a
// package of the same module, so the module decides only for one without a name.
func (users moduleUsers) itself(module, identity, name, version string) bool {
	n := users.names[module]
	switch {
	case n.isOwn(identity):
		return true
	case name == "":
		_, ref, _ := strings.Cut(identity, ":")
		return slices.Contains(users.packages[strings.ToLower(identity)], module) || n.isApp(ref, "")
	}
	return n.isApp(name, version)
}

// noPackage says for a person why app does not get the own package of module, or "": the save leaves the
// app out, or has it as another package.
func (users moduleUsers) noPackage(app manifest.App, module string, mf *manifest.Manifest) string {
	for _, entry := range mf.LeftOut {
		for _, name := range entry.Names() {
			source, ref := strings.ToLower(strings.TrimSpace(name.Source)), strings.TrimSpace(name.Ref)
			listed := source == "uninstall_list"
			same := listed && ref != "" && app.Fingerprint != nil && strings.EqualFold(ref, app.Fingerprint.Key)
			if listed && !same && app.StandsFor == "" {
				continue // a second entry of an app that the save has
			}
			title, identity := cmp.Or(name.Name, ref), source+":"+ref
			if ref != "" && isPackageManager(source) {
				title = label(cmp.Or(name.Name, identity), identity)
			}
			if source == packagesource.MSStore {
				identity = packagesource.Winget + ":" + ref // as the modules name it
			}
			if same || users.itself(module, identity, name.Name, name.Version) {
				return "The setup leaves out " + title + ", so Endstate does not install it. If you want it and do not have it, install it yourself."
			}
		}
	}
	saved, n := slices.Clone(mf.Apps), users.names[module]
	for _, waiting := range mf.WaitingApps {
		if other, ok := waiting.Entry(); ok {
			saved = append(saved, other)
		}
	}
	for i, other := range saved {
		identity := modules.PackageIdentity(modules.PlatformWindows, other.Driver, other.Refs[modules.PlatformWindows])
		if i < len(mf.Apps) && strings.EqualFold(identity, n.own) {
			continue // the two rows share the package
		}
		// Without a name it can be another edition.
		if n.isOwn(identity) || slices.Contains(users.packages[strings.ToLower(identity)], module) && n.isApp(other.DisplayName, savedAppOf(other).versionInName()) {
			return "The setup already has this app as " + identity + ", so this entry installs nothing."
		}
	}
	return ""
}

func nameKey(name string) string { return arp.NameKey(name) }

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
