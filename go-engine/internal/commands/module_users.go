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
	// publishers are those of the app of each module and of each app in named, as arp.PublisherKey writes them.
	publishers map[string][]string
	notes      map[string]string // as in modules.EntryNotes
	least      arp.Judgement     // how sure of must be that an uninstall entry is the app of a module
	// The catalogue has answers for programs that no package names. It has none for Windows.
	unpackaged bool
	windows    map[string]*modules.Module
	owners     *settingsOwners // see among
}

// moduleNames is how a module of an app knows its program without a package.
type moduleNames struct {
	same   []string         // its ID and its display name
	listed []*regexp.Regexp // in the list of installed software
	whole  []*regexp.Regexp // those of listed that describe a name from its start to its end
	own    string           // the package that it names itself for Windows
	// recognised says that own is only the package that the module recognises its app by.
	recognised  bool
	crossing    bool              // as in moduleUsers
	major       string            // on another system, the number at the end of the module's ID, as in "example-3"
	noModule    bool              // an app of the facts file, which only its exact name finds
	languages   map[string]string // as in Module.LanguagePackages
	explains    bool              // on another system, the module installs nothing and only says something about its app
	packageGone bool              // no package manager of Windows has the app of the module
}

// newModuleUsers reads catalog. settings are saved preferences, and each of them says
// itself which app and which module it is of.
func newModuleUsers(catalog map[string]*modules.Module, settings []manifest.PortableSetting) moduleUsers {
	users := moduleUsers{settings: settings, packages: modules.PackagesOf(catalog), names: map[string]moduleNames{}, least: arp.Doubtful}
	windows := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows) // the only list of installed software
	users.windows = windows
	for id, m := range catalog {
		if m == nil || !strings.HasPrefix(id, "apps.") {
			continue
		}
		n := moduleNames{same: []string{nameKey(moduleDirName(id)), nameKey(m.DisplayName)}}
		if w := windows[id]; w != nil {
			n.own, n.languages = w.OwnWindowsPackage(), w.LanguagePackages()
			p := w.PlatformFor(modules.PlatformWindows)
			n.packageGone = p != nil && p.Class == modules.ClassUnsupported
			for _, pattern := range w.Matches.UninstallDisplayName {
				if listed := modules.ListedName(pattern); listed != nil {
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
	users.crossing, users.unpackaged = true, goos != modules.PlatformWindows
	windows := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	for id, n := range users.names {
		n.crossing, n.major = true, id[strings.LastIndex(id, "-")+1:]
		if w := windows[id]; w != nil && n.own == "" {
			n.own, n.recognised = w.WindowsPackage(), true
			if n.unpackaged() && !users.unpackaged {
				n.own = ""
			}
		}
		here := catalog[id].PlatformFor(goos)
		n.explains = here == nil || here.Install == nil || here.Class == modules.ClassUnsupported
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

// withPublishers lets users know who makes each app. Without it, only the key of a store or of a web page speaks against
// an uninstall entry.
func (users moduleUsers) withPublishers(root string) moduleUsers {
	users.publishers = modules.Publishers(root)
	users.notes = modules.EntryNotes(root)
	return users
}

// atLeast lets of be as sure as least that an uninstall entry is the app of a module. With arp.Another, the name is enough.
func (users moduleUsers) atLeast(least arp.Judgement) moduleUsers {
	users.least = least
	return users
}

// judge says whether the uninstall entry app, which has the name of the app of module, is that app. module can also be an
// app of named. makers are more publishers that are known for it.
func (users moduleUsers) judge(app manifest.App, module string, makers ...string) arp.Judgement {
	if app.Fingerprint == nil {
		return arp.Named
	}
	entry := *app.Fingerprint
	return arp.Judge(entry.Key, entry.Publisher, users.names[module].isWhole(app.DisplayName, entry.Version), arp.AnyOf(slices.Concat(users.publishers[module], makers)))
}

// isWhole says that the name of an uninstall entry is a name of the app, with nothing more than a version, an edition in
// brackets and the words of an installer. Unlike isApp, it does not ask for the major version of a package.
func (n moduleNames) isWhole(name, version string) bool {
	name, n.crossing = plainEdition(strings.TrimSpace(name)), true
	return n.isApp(name, version) || slices.Contains(n.same, nameKey(arp.WithoutInstallerWords(name))) || slices.Contains(n.same, nameKey(arp.ProgramName(arp.WithoutInstallerWords(name))))
}

func plainEdition(name string) string {
	return trademarkInName.ReplaceAllString(editionInName.ReplaceAllString(name, ""), "")
}

// entryOf gives the newest entry of inventory that has the name of the saved app, the one of module, and against which
// nothing speaks, or -1. The key and the name of the saved entry are enough. The maker in the save counts as one of the
// app. When app is of another maker than the app of module, only its own maker counts, until the person said that it is that app.
func (users moduleUsers) entryOf(app manifest.App, module string, inventory []arp.Entry) int {
	saved := knownEntry(app)
	if at := slices.IndexFunc(inventory, saved.Is); at >= 0 {
		return at
	}
	var makers []string
	if app.Fingerprint != nil && arp.PublisherKey(app.Fingerprint.Publisher) != "" {
		makers = []string{arp.PublisherKey(app.Fingerprint.Publisher)}
	}
	is := func(e arp.Entry) bool {
		if !users.names[module].isApp(e.DisplayName, e.DisplayVersion) || users.onlyModuleOf(manifest.App{DisplayName: e.DisplayName}) != module {
			return false
		}
		if saved.Key != "" && sameFingerprintValue(saved.Key, e.Key) {
			return true
		}
		if app.AnotherMaker && !app.SaidYes {
			return arp.Judge(e.Key, e.Publisher, true, arp.AnyOf(makers)) == arp.Proven
		}
		return users.judge(appOfListed(e), module, makers...) >= arp.Named
	}
	at := -1
	for i, e := range inventory {
		if is(e) && (at < 0 || arp.NewerFirst(e.DisplayVersion, inventory[at].DisplayVersion) < 0) {
			at = i
		}
	}
	return at
}

func appOfListed(e arp.Entry) manifest.App {
	return manifest.App{DisplayName: e.DisplayName, Fingerprint: &manifest.InstallFingerprint{Key: e.Key, Publisher: e.Publisher, Version: e.DisplayVersion}}
}

// onlyAnother says that module has nothing for the uninstall entry app: it only says something about its own app, and
// the entry is another program. A new publisher alone keeps what the catalogue says: a maker can change its name, and a
// replacement comes only by choice.
func (users moduleUsers) onlyAnother(app manifest.App, module string) bool {
	return users.names[module].explains && users.judge(app, module) == arp.Another
}

var (
	editionInName   = regexp.MustCompile(`\s*\[[^\[\]]*\]\s*$`)
	trademarkInName = regexp.MustCompile(`(?i)[®™]|\((?:r|tm)\)`)
)

// crossingModuleOf is the module whose Windows package names the uninstall entry app on another system, or "".
// A module of the major version, as "Example 3" for "Example 3.0.4", comes before the one of the app. Several
// modules may fit when all of them have the same package.
func (users moduleUsers) crossingModuleOf(app manifest.App) string {
	users = users.atLeast(arp.Another)
	name, version := strings.TrimSpace(app.DisplayName), app.Fingerprint.Version
	program := arp.ProgramName(arp.WithoutInstallerWords(name))
	for _, id := range slices.Sorted(maps.Keys(users.names)) {
		if n := users.names[id]; n.own != "" && n.isMajor(name, version) && !users.onlyAnother(app, id) {
			return id
		}
	}
	fits := users.of(app)
	if len(fits) == 0 {
		fits = users.of(manifest.App{DisplayName: program})
	}
	maps.DeleteFunc(fits, func(id string, _ bool) bool { return users.names[id].noModule || users.onlyAnother(app, id) })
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
	bare := strings.Join(strings.Fields(arp.WithoutVersionNumber(arp.WithoutArchitecture(arp.WithoutInstallerWords(name)))), " ")
	for _, program := range users.listed {
		if program.Is(app.Fingerprint.Key, app.Fingerprint.Publisher, name, bare) {
			return program.ID
		}
	}
	return ""
}

// among takes a module from each app that only fits it, when owners says that another one has its settings.
func (users moduleUsers) among(owners *settingsOwners) moduleUsers {
	users.owners = owners
	return users
}

// of finds the modules that have settings of app. A saved preference says itself which app has it.
func (users moduleUsers) of(app manifest.App, packages ...string) map[string]bool {
	found := users.fitting(app, packages...)
	if users.owners == nil || app.StandsFor != "" {
		return found
	}
	maps.DeleteFunc(found, func(id string, _ bool) bool {
		has := slices.ContainsFunc(users.settings, func(s manifest.PortableSetting) bool { return s.AppID == app.ID && s.ModuleID == id })
		return !has && users.windows[id] != nil && !users.owners.uses(users.windows[id], app)
	})
	return found
}

// fitting finds the modules of app by its package, else by its name. A package that no
// module names belongs to the modules that name the same package without its last
// parts: a package manager puts the channel, the language or the edition after a dot.
// packages are the identities of distribution packages that app stands for. A row that
// Endstate made for a module without an app is of this module alone. An app that is only
// named like the one of a module counts too, see modulesOfRows.
func (users moduleUsers) fitting(app manifest.App, packages ...string) map[string]bool {
	if app.StandsFor != "" {
		return map[string]bool{app.StandsFor: true}
	}
	found, known := map[string]bool{}, false
	if app.NamedLike != "" {
		found[app.NamedLike] = true
	}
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
		// A package manager can list a renamed app under the package of its new name. It keeps the settings of the old one.
		for id, n := range users.names {
			if n.packageGone && slices.Contains(n.same, nameKey(app.DisplayName)) && app.Refs[modules.PlatformWindows] != "" {
				found[id] = true
			}
		}
		return found
	}
	name, own := strings.TrimSpace(app.DisplayName), nameKey(app.ID)
	is := func(id string) bool { return users.judge(app, id) >= users.least }
	for id, n := range users.names {
		if (n.fit(name) || own != "" && slices.Contains(n.same, own)) && is(id) {
			found[id] = true
		}
	}
	if program := arp.ProgramName(name); len(found) == 0 && program != name {
		for id, n := range users.names {
			if n.fit(program) && is(id) {
				found[id] = true
			}
		}
	}
	return found
}

// holds says how well app holds the settings of module, one of users.of. With less than arp.Named, only the person can
// say that it is the app of the module, and every better app comes first.
func (users moduleUsers) holds(app manifest.App, module string) arp.Judgement {
	packaged := slices.ContainsFunc(slices.Collect(maps.Values(app.Refs)), func(ref string) bool { return strings.TrimSpace(ref) != "" })
	if app.StandsFor != "" || packaged {
		return arp.Named
	}
	return min(users.judge(app, module), arp.Named)
}

// fit says whether a program with this name is the one of the module.
func (n moduleNames) fit(name string) bool {
	return slices.ContainsFunc(n.same, func(own string) bool { return own != "" && own == nameKey(name) }) ||
		slices.ContainsFunc(n.listed, func(own *regexp.Regexp) bool { return own.MatchString(name) })
}

// onlyModuleOf is the module of app when exactly one has its name or its package, or "". Ask judge whether an
// uninstall entry is the app of that module.
func (users moduleUsers) onlyModuleOf(app manifest.App) string {
	if uses := slices.Collect(maps.Keys(users.atLeast(arp.Another).of(app))); len(uses) == 1 {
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
		name, names = arp.WithoutInstallerWords(name), append(names, nameKey(ref))
	}
	program := arp.ProgramName(name)
	return slices.Contains(names, nameKey(program)) ||
		slices.ContainsFunc(n.whole, func(own *regexp.Regexp) bool { return own.MatchString(program) })
}

// isMajor says whether the entry is the major version that the module is for, as "Example 3.0.4" for "example-3".
func (n moduleNames) isMajor(name, version string) bool {
	major := arp.MajorVersion(name, version)
	return n.crossing && major != "" && major == n.major && slices.Contains(n.same, nameKey(arp.ProgramName(arp.WithoutInstallerWords(name))+major))
}

// exactKey is nameKey without a version that has a dot. A whole number stays: "Example 2" can be another app.
func exactKey(name string) string {
	return nameKey(arp.WithoutVersionNumber(arp.WithoutArchitecture(arp.WithoutInstallerWords(name))))
}

// ownPackage is the module whose own package app can get, or "": app is the row for the settings of that
// module, or its uninstall entry is that very app. A manual app that a person wrote stays manual, and an app with
// a link comes from nowhere else.
func (users moduleUsers) ownPackage(app manifest.App) string {
	if app.Download != nil || len(modules.AppIdentities(app)) > 0 || app.StandsFor == "" && (app.Manual != nil || app.Fingerprint == nil) {
		return ""
	}
	if users.crossing && app.StandsFor == "" {
		if users.unpackaged {
			app.DisplayName = plainEdition(app.DisplayName)
		}
		module := users.crossingModuleOf(app)
		if module != "" && users.judge(app, module) == arp.Proven {
			return module
		}
		named := users.named[exactKey(strings.TrimSpace(app.DisplayName))]
		if users.judge(app, named) == arp.Another { // see onlyAnother
			named = ""
		}
		// A store, a driver or an app without a module can have the name of the app of a module.
		return cmp.Or(users.listedProgramOf(app), named, module)
	}
	module := users.onlyModuleOf(app)
	if n := users.names[module]; n.own == "" || app.StandsFor == "" && !n.isApp(app.DisplayName, app.Fingerprint.Version) {
		return ""
	}
	return module
}

// chocolateyVariant is the end of the package that holds the program when Chocolatey splits an app in two.
var chocolateyVariant = regexp.MustCompile(`^(chocolatey:.+)\.(install|portable)$`)

// form is the package of the language that the uninstall entry app names, and what to ask when no package has that form.
func (n moduleNames) form(app manifest.App) (pack, question string) {
	language := arp.Language(app.DisplayName)
	if len(n.languages) == 0 || language == "" || language == "en-US" {
		return "", ""
	}
	if pack = n.languages[language]; pack == "" {
		question = "The save has an app with this name in another language (" + language + "), and no package has it in that language. Endstate installs the English one only when you choose it."
	}
	return pack, question
}

// isOwn says whether identity is that own package, the one of another language, or the variant that holds the program.
func (n moduleNames) isOwn(identity string) bool {
	whole := func(identity string) string {
		return chocolateyVariant.ReplaceAllString(strings.ToLower(identity), "$1")
	}
	for _, pack := range n.languages {
		if strings.EqualFold(pack, identity) {
			return true
		}
	}
	return whole(identity) == whole(n.own)
}

// itself says whether something with this identity and name is the app of module. Another edition can be a
// package of the same module, so the module decides only for one without a name. entry is what the uninstall list
// says about it, and counts only where no package of the module names it.
func (users moduleUsers) itself(module, identity, name, version string, entry manifest.InstallFingerprint) bool {
	n, packaged := users.names[module], slices.Contains(users.packages[strings.ToLower(identity)], module)
	switch {
	case n.isOwn(identity):
		return true
	case name == "":
		_, ref, _ := strings.Cut(identity, ":")
		return packaged || n.isApp(ref, "")
	}
	return n.isApp(name, version) && (packaged || users.judge(manifest.App{DisplayName: name, Fingerprint: &entry}, module) >= arp.Named)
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
			entry := manifest.InstallFingerprint{Key: name.Key, Publisher: name.Publisher}
			if listed {
				entry.Key = ref
			}
			if same || users.itself(module, identity, name.Name, name.Version, entry) {
				return "The setup leaves out " + title + ", so Endstate does not install it. If you want it and do not have it, install it yourself."
			}
		}
	}
	saved, n := slices.Clone(mf.Apps), users.names[module]
	pack, _ := n.form(app)
	pack = cmp.Or(pack, n.own)
	for _, waiting := range mf.WaitingApps {
		if other, ok := waiting.Entry(); ok {
			saved = append(saved, other)
		}
	}
	for i, other := range saved {
		identity := modules.PackageIdentity(modules.PlatformWindows, other.Driver, other.Refs[modules.PlatformWindows])
		if i < len(mf.Apps) && strings.EqualFold(identity, pack) {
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

func (a placedApp) label() string {
	return cmp.Or(shownNameIn(a.app), a.app.ID)
}

func (users moduleUsers) place(app manifest.App, packages ...string) placedApp {
	return placedApp{app, users.of(app, packages...), packages}
}
