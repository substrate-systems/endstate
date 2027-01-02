// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Reasons an app gets no install on the host OS. unsupported_on_<os> is built
// by UnsupportedOnReason so each OS spells it the same way.
const (
	ReasonNeedsUnfree             = "unfree_consent_required"
	ReasonExcluded                = "excluded_by_profile"
	ReasonConflictingChoices      = "conflicting_choices"
	ReasonNeedsConsent            = "consent_required"
	ReasonUnknownChoice           = "alternative_not_available"
	ReasonNoPackageIdentity       = "no_package_identity"
	ReasonConflictingInstallClaim = DiagnosticConflictingInstallClaim
	ReasonDuplicatePackage        = "duplicate_package"
	// ReasonAmbiguousInstall marks an app whose module lists several winget
	// packages and names no platforms.windows install to pick one.
	ReasonAmbiguousInstall = "ambiguous_install"
)

// UnsupportedOnReason is the skip reason for an app the catalogue cannot map
// onto goos.
func UnsupportedOnReason(goos string) string { return "unsupported_on_" + goos }

// PlatformMapping is how the catalogue placed an app on the host OS. Command
// results carry it only on apps that had no ref for the host and got one.
type PlatformMapping struct {
	Native         *NativeReport `json:"native,omitempty"`
	RequiresUnfree bool          `json:"requiresUnfree,omitempty"`
	SourceID       string        `json:"sourceId,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	Alternative    string        `json:"alternative,omitempty"`
	Suggestions    []Suggestion  `json:"suggestions,omitempty"`
	Class          string        `json:"class"`
	// Outcome is absent when Reason or Note alone explains the row.
	Outcome  string `json:"outcome,omitempty"`
	ModuleID string `json:"moduleId"`
	Note     string `json:"note,omitempty"`
	// CarriedBy is the ID of the row that installs the package of a row with the
	// reason duplicate_package.
	CarriedBy string `json:"carriedBy,omitempty"`
	Facts     *Facts `json:"facts,omitempty"`
}

// AppResolution records how the catalogue placed one app on the host OS.
type AppResolution struct {
	Native         *NativeReport
	RequiresUnfree bool
	SourceID       string
	Suggestions    []Suggestion
	Alternative    string
	AppID          string
	Name           string
	ModuleID       string
	// Class is exact or lossy for a mapped app, and empty for a skipped one.
	Class  string
	Note   string
	Reason string
	// Ref and Driver are the host install the app was given.
	Ref    string
	Driver string
	// CarriedBy is the ID of the app that installs the package of this one.
	CarriedBy string
	Held      bool // the choices hold this row, including a blocked replacement
	// SettingsWait is that of the app while the person has not chosen it.
	SettingsWait []string
	// waitsFor is the package that r installs after consent.
	waitsFor string
	// about is what the catalogue says about the app itself, also after the
	// person chose another one.
	about appFacts
}

// HostApps is a manifest's app list placed on one OS.
type HostApps struct {
	// Apps are the apps the host acts on, in manifest order: apps that already
	// name a host ref or are manual, then apps the catalogue mapped, each
	// carrying refs[goos] and driver from the module's platforms.<goos>.install.
	Apps []manifest.App
	// Mapped lists the apps the catalogue gave a host install, including
	// those derived from sourceInventory.
	Mapped []AppResolution
	// Skipped lists the apps the host cannot install, with the reason.
	Skipped []AppResolution
	// UnmappedInventory lists sourceInventory packages that map to no install
	// on goos, as manager:name.
	UnmappedInventory []string
	// Dependencies lists sourceInventory packages that nothing in the catalogue
	// maps and that the capture's own section marks as a library, font or debug
	// package (distro.IsDependencySection), as manager:name. They are not
	// installed by name and are not unmapped: the programs that need them bring
	// their own.
	Dependencies []string
	// Rows holds the row ID of each sourceInventory package that has one, as
	// manager:name. A package without an entry is unmapped, a dependency, or the
	// package of an app in the list.
	Rows map[string]string
	// LeftOut holds the modules that only apps and packages excluded by the choices
	// match, so their settings are left out with them.
	LeftOut     map[string]bool
	SkipNotices []SkipNotice
}

// ResolveAppsForHost places apps, and sourceInventory packages when inventory
// is non-nil, on goos. An app that already names refs[goos], or is a manual
// app without a package of its own, is kept unchanged. Any other app is matched
// to catalogue modules by its package identities only; the planning host's disk
// takes no part. The
// install comes from the matching module's platforms.<goos>.install. When
// modules that declare an install disagree, the app is skipped: the
// catalogue decides the winner, run time never does.
func ResolveAppsForHost(catalog map[string]*Module, apps []manifest.App, inventory map[string][]string, goos string) HostApps {
	return ResolveWithPreferences(catalog, apps, inventory, goos, Preferences{})
}

func ResolveWithPreferences(catalog map[string]*Module, apps []manifest.App, inventory map[string][]string, goos string, prefs Preferences) HostApps {
	byIdentity := indexInstallClaims(catalog)
	skips := prefs.findSkips(catalog, byIdentity, apps, inventory, goos)
	var out HostApps
	out.LeftOut = map[string]bool{}
	kept := map[string]bool{}
	mark := func(set map[string]bool, identities []string) {
		for _, identity := range identities {
			for _, mod := range byIdentity[identity] {
				set[mod.ID] = true
			}
		}
	}
	packageOf := func(app manifest.App) string { return PackageIdentity(goos, app.Driver, app.Refs[goos]) }
	hostPackages := map[string]string{} // host package identity -> app ID
	claim := func(app manifest.App) (string, bool) {
		key := packageOf(app)
		if key == "" {
			return "", false
		}
		owner, taken := hostPackages[key]
		if !taken {
			hostPackages[key] = app.ID
		}
		return owner, taken
	}
	out.Rows = map[string]string{}
	// claimRow is claim for a package of the inventory. The first one of a row
	// installs it, and the others that lead to the same row are that row too.
	claimRow := func(identity string, app manifest.App) bool {
		owner, taken := claim(app)
		if !taken || owner == app.ID {
			out.Rows[identity] = app.ID
		}
		return !taken
	}
	// A package that waits for consent belongs to the first row that waits, until
	// another row installs it.
	waiting := map[string]string{} // host package identity -> app ID
	wait := func(row AppResolution, app manifest.App) {
		if !app.AnotherMaker { // its question stays also beside the app that it is not
			row.waitsFor = packageOf(app)
			if _, taken := waiting[row.waitsFor]; !taken {
				waiting[row.waitsFor] = row.AppID
			}
		}
		out.Skipped = append(out.Skipped, row)
	}
	skip := func(row AppResolution) {
		out.Rows[row.SourceID] = row.AppID
		out.Skipped = append(out.Skipped, row)
	}

	type mappedApp struct {
		app        manifest.App
		resolution AppResolution
	}
	var mapped []mappedApp
	for i, app := range apps {
		ids := AppIdentities(app)
		choice, options := prefs.forApp(app)
		resolution := AppResolution{AppID: app.ID, Name: app.DisplayName, Suggestions: prefs.suggest(options, ids, goos), about: prefs.factsOf(byIdentity, ids, goos)}
		if len(ids) == 1 || app.OwnPackage != "" {
			resolution.SourceID = ids[0]
		}
		switch {
		case len(skips.apps) != 0 && skips.apps[i].reason != "":
			resolution.Reason, resolution.Held = skips.apps[i].reason, true
			resolution.Name, resolution.Note = skips.apps[i].name, skips.apps[i].note
			mark(out.LeftOut, ids)
		case choice.conflicting:
			resolution.Reason = ReasonConflictingChoices
			mark(kept, ids)
		}
		if resolution.Reason != "" {
			resolution.SettingsWait = app.SettingsWait // a no is no yes either
			out.Skipped = append(out.Skipped, resolution)
			continue
		}
		mark(kept, ids)
		if strings.TrimSpace(app.Refs[goos]) != "" {
			app.PlaybackDevice = choice.PlaybackDevice
			claim(app)
			out.Apps = append(out.Apps, app)
			continue
		}
		if app.Manual != nil && app.OwnPackage == "" {
			out.Apps = append(out.Apps, app)
			continue
		}

		wanted := choice.Alternative
		choice = dropPromotedAlternative(choice, options, byIdentity, ids, goos)
		if app.AnotherMaker && wanted == InventoryAppID(app.NamedLike) {
			choice.Alternative = ""
		}
		if choice.Alternative != "" {
			selected := false
			for _, option := range options {
				if option.ID != choice.Alternative {
					continue
				}
				replacement := substitute(&resolution, app.ID, option, goos)
				mapped = append(mapped, mappedApp{app: replacement, resolution: resolution})
				selected = true
				break
			}
			if !selected {
				resolution.Reason, resolution.SettingsWait = ReasonUnknownChoice, app.SettingsWait
				out.Skipped = append(out.Skipped, resolution)
			}
			continue
		}
		mod, reason := pickInstaller(byIdentity, ids, goos)
		if app.AnotherMaker {
			mod = catalog[app.NamedLike]
		}
		if mod == nil && reason != ReasonAmbiguousInstall && !app.AnotherMaker {
			if target, ok := prefs.packageOfApp(app, ids, goos); ok {
				resolution.Class, resolution.Ref, resolution.Driver = ClassExact, target.Refs[goos], target.Driver
				mapped = append(mapped, mappedApp{app: target, resolution: resolution})
				continue
			}
		}
		if mod == nil {
			resolution.Reason = reason
			if reason == ReasonNoPackageIdentity {
				resolution.Note = app.NoPackage
			}
			if reason == UnsupportedOnReason(goos) || reason == ReasonAmbiguousInstall {
				resolution.ModuleID, resolution.Note = firstMatchedModule(byIdentity, ids, goos)
			}
			if reason == UnsupportedOnReason(goos) {
				resolution.Note = suggestionNote(prefs.explain(resolution.Note, ids), options)
			}
			out.Skipped = append(out.Skipped, resolution)
			continue
		}
		target := hostApp(app, mod, goos)
		prefs.fillResolution(&resolution, mod, target, goos)
		if (app.StandsFor != "" || app.NamedLike != "") && !app.Installed {
			offer := prefs.offer(mod, app, ids, goos)
			ask := func() {
				resolution.Note = offer.Note
				if app.AnotherMaker { // until the person says that it is the app of the module
					resolution.ModuleID = ""
				}
				resolution.SettingsWait = app.SettingsWait
			}
			chosen := resolution.chosenBy(choice, wanted, offer.ID)
			switch {
			case resolution.asksItself():
				if !chosen {
					ask()
				}
			case !chosen:
				resolution.Suggestions = append(resolution.Suggestions, offer)
				resolution.Class, resolution.Reason = "", ReasonNoPackageIdentity
				ask()
				wait(resolution, target)
				continue
			default:
				resolution.Suggestions, resolution.Alternative = append(resolution.Suggestions, offer), offer.ID
			}
		}
		if resolution.Class == ClassLossy && !choice.AllowLossy {
			resolution.Reason = ReasonNeedsConsent
			wait(resolution, target)
			continue
		}
		if resolution.RequiresUnfree && !choice.AllowUnfree {
			resolution.Reason = ReasonNeedsUnfree
			wait(resolution, target)
			continue
		}
		target.PlaybackDevice, target.ChoiceKey = choice.PlaybackDevice, ids[0]
		target.AllowUnfree = resolution.RequiresUnfree && choice.AllowUnfree
		mapped = append(mapped, mappedApp{app: target, resolution: resolution})
	}
	// Mapped apps claim host packages after the apps that name them directly,
	// so an app's own host ref always wins over a catalogue mapping.
	for _, m := range mapped {
		if owner, taken := claim(m.app); taken {
			m.resolution.share(owner)
			out.Skipped = append(out.Skipped, m.resolution)
			continue
		}
		out.Apps = append(out.Apps, m.app)
		out.Mapped = append(out.Mapped, m.resolution)
	}

	managers := make([]string, 0, len(inventory))
	for manager := range inventory {
		managers = append(managers, manager)
	}
	sort.Strings(managers)
	// A module stands for every package it claims, so consent given to any one
	// of them counts for the module, and a refusal is reported once.
	type consent struct{ lossy, unfree bool }
	consented := map[string]consent{}
	for _, manager := range managers {
		for _, name := range inventory[manager] {
			identity := InventoryIdentity(manager, name)
			choice := prefs.Choices[identity]
			if row := skips.inventory[identity]; row != nil && row.reason != "" || choice.Alternative != "" {
				continue
			}
			if mod, _ := pickInstaller(byIdentity, []string{identity}, goos); mod != nil {
				c := consented[mod.ID]
				c.lossy, c.unfree = c.lossy || choice.AllowLossy, c.unfree || choice.AllowUnfree
				consented[mod.ID] = c
			}
		}
	}
	packageRow := func(identity string) AppResolution {
		row := AppResolution{AppID: identity, SourceID: identity, about: prefs.factsOf(byIdentity, []string{identity}, goos)}
		moduleID, _ := firstMatchedModule(byIdentity, []string{identity}, goos)
		row.Name = prefs.packageName(catalog[moduleID], row.about.name, identity)
		return row
	}
	for _, manager := range managers {
		for _, name := range inventory[manager] {
			identity := InventoryIdentity(manager, name)
			choice := prefs.Choices[identity]
			if held := skips.inventory[identity]; held != nil && held.reason != "" {
				// A package the person chose to skip is shown as skipped by choice,
				// not reported as a package with no install here.
				row := packageRow(identity)
				row.Reason, row.Note, row.Held = held.reason, held.note, true
				skip(row)
				mark(out.LeftOut, []string{identity})
				continue
			}
			mark(kept, []string{identity})
			options := prefs.Alternatives[identity]
			choice = dropPromotedAlternative(choice, options, byIdentity, []string{identity}, goos)
			if choice.Alternative != "" {
				selected := false
				for _, option := range options {
					if option.ID != choice.Alternative {
						continue
					}
					selected = true
					// The mapping joins to the installed app's row by that row's ID, as
					// the module and package-catalogue mappings do. SourceID keeps the
					// captured package.
					resolution := packageRow(identity)
					resolution.AppID, resolution.Name, resolution.Suggestions = option.ID, option.Name, prefs.suggest(options, []string{identity}, goos)
					target := substitute(&resolution, option.ID, option, goos)
					if claimRow(identity, target) {
						out.Apps = append(out.Apps, target)
						out.Mapped = append(out.Mapped, resolution)
					}
					break
				}
				if !selected {
					row := packageRow(identity)
					row.Suggestions, row.Reason = prefs.suggest(options, []string{identity}, goos), ReasonUnknownChoice
					skip(row)
				}
				continue
			}
			mod, _ := pickInstaller(byIdentity, []string{identity}, goos)
			if mod == nil && !declaresInstall(byIdentity[identity], goos) {
				// No module decides this package's install: the package catalogue may
				// still name the same program under the host's own installer. A module
				// that installs the package keeps its say, even when it is lossy or unfree.
				if target, ok := prefs.packageApp(manager, name, goos); ok {
					if claimRow(identity, target) {
						out.Apps = append(out.Apps, target)
						row := packageRow(identity)
						row.AppID, row.Name, row.Class, row.Ref, row.Driver = target.ID, target.DisplayName, ClassExact, target.Refs[goos], target.Driver
						out.Mapped = append(out.Mapped, row)
					}
					continue
				}
			}
			if mod == nil {
				// A module that claims the package and says why it is unsupported keeps
				// its say; the leftBehind list covers a package that no module explains.
				moduleID, moduleNote := firstMatchedModule(byIdentity, []string{identity}, goos)
				if note := suggestionNote(prefs.explain(moduleNote, []string{identity}), options); note != "" {
					row := packageRow(identity)
					row.ModuleID, row.Reason, row.Note, row.Suggestions = moduleID, UnsupportedOnReason(goos), note, prefs.suggest(options, []string{identity}, goos)
					skip(row)
					continue
				}
				if distro.IsDependencySection(distro.Manager(manager), prefs.Sections[manager][name]) {
					out.Dependencies = append(out.Dependencies, identity)
				} else {
					out.UnmappedInventory = append(out.UnmappedInventory, identity)
				}
				continue
			}
			target := hostApp(manifest.App{ID: InventoryAppID(mod.ID), DisplayName: mod.DisplayName}, mod, goos)
			// The same package already present under another app is that app.
			if owner, taken := hostPackages[packageOf(target)]; taken {
				if owner == target.ID {
					out.Rows[identity] = target.ID
				}
				continue
			}
			resolution := packageRow(identity)
			resolution.AppID, resolution.Name = target.ID, target.DisplayName
			prefs.fillResolution(&resolution, mod, target, goos)
			if resolution.RequiresUnfree && !consented[mod.ID].unfree {
				resolution.Reason = ReasonNeedsUnfree
			} else if resolution.Class == ClassLossy && !consented[mod.ID].lossy {
				resolution.Reason = ReasonNeedsConsent
			}
			if resolution.Reason != "" {
				owner, taken := waiting[packageOf(target)]
				if !taken {
					wait(resolution, target)
				}
				if !taken || owner == target.ID {
					out.Rows[identity] = target.ID
				}
				continue
			}
			out.Rows[identity] = target.ID
			claim(target)
			target.AllowUnfree = resolution.RequiresUnfree && consented[mod.ID].unfree
			target.ChoiceKey = identity
			out.Apps = append(out.Apps, target)
			out.Mapped = append(out.Mapped, resolution)
		}
	}
	out.Skipped = settleWaiting(out.Skipped, hostPackages, waiting)
	maps.DeleteFunc(out.LeftOut, func(moduleID string, _ bool) bool { return kept[moduleID] })
	nameSkipped(catalog, out.Skipped)
	skips.shared(out.Apps, goos)
	out.SkipNotices = skips.notices
	return out
}

// nameSkipped gives a skipped app a name to show when its capture recorded
// none (a sanitized capture leaves names out): the name of the module that
// knows it, else the name in its facts, else its captured package reference. An
// app with several captured references and no facts keeps no name, since picking
// one would be a guess.
func nameSkipped(catalog map[string]*Module, skipped []AppResolution) {
	for i := range skipped {
		r := &skipped[i]
		if r.Name != "" {
			continue
		}
		if mod := catalog[r.ModuleID]; mod != nil && mod.DisplayName != "" {
			r.Name = mod.DisplayName
			continue
		}
		if r.about.name != "" {
			r.Name = r.about.name
			continue
		}
		if _, ref, ok := strings.Cut(r.SourceID, ":"); ok {
			r.Name = ref
		}
	}
}

// substitute gives an app the install of an alternative the person chose, and
// records it on resolution. The result is lossy by definition: it is a
// counterpart, never the same software.
func substitute(resolution *AppResolution, appID string, option Alternative, goos string) manifest.App {
	resolution.ModuleID, resolution.Alternative, resolution.Class, resolution.Note = option.ModuleID, option.ID, ClassLossy, option.Note
	resolution.Ref, resolution.Driver = option.Install.Ref, option.Install.Driver
	return manifest.App{Substitute: true, ID: appID, DisplayName: option.Name, Driver: option.Install.Driver, Refs: map[string]string{goos: option.Install.Ref}, Equivalents: maps.Clone(option.Equivalents)}
}

// packageApp gives a distribution package the install that the package
// catalogue records for the program it names. A Linux host takes the Nix attribute
// and a Mac the Homebrew package: CI evaluates the attributes for Linux only.
func (p Preferences) packageApp(manager, name, goos string) (manifest.App, bool) {
	source := distro.Manager(manager).AliasSource()
	if source == "" {
		return manifest.App{}, false
	}
	entry, ok := p.packages.Resolve(source, name)
	if ok && goos == PlatformDarwin && entry.Homebrew != "" {
		return manifest.App{ID: entry.ID, DisplayName: entry.DisplayName, Driver: "brew", Refs: map[string]string{goos: entry.Homebrew}}, true
	}
	if !ok || goos != PlatformLinux {
		return manifest.App{}, false
	}
	// The same names let the host check find the program already installed by
	// the distribution, so a Nix copy never duplicates it.
	equivalents := map[string][]string{}
	for _, m := range distro.Managers() {
		if names := entry.Aliases[m.AliasSource()]; len(names) > 0 {
			equivalents[string(m)] = append([]string(nil), names...)
		}
	}
	return manifest.App{ID: entry.ID, DisplayName: entry.DisplayName, Refs: map[string]string{goos: entry.Nix.Attribute}, Equivalents: equivalents}, true
}

// packageOfApp gives a Mac the Homebrew package that the package catalogue records for an app
// that a Linux save has from Nix or Flatpak and that no module installs.
func (p Preferences) packageOfApp(app manifest.App, identities []string, goos string) (manifest.App, bool) {
	if goos != PlatformDarwin {
		return app, false
	}
	for _, entry := range p.packages.Entries() {
		names := []string{PackageIdentity(PlatformLinux, "", entry.Nix.Attribute)}
		for _, ref := range entry.Aliases["flatpak"] {
			names = append(names, PackageIdentity(PlatformLinux, "flatpak", ref))
		}
		if entry.Homebrew == "" || !slices.ContainsFunc(names, func(name string) bool { return slices.Contains(identities, name) }) {
			continue
		}
		install := PlatformVariant{Install: &PlatformInstall{Driver: "brew", Ref: entry.Homebrew}}
		return hostApp(app, &Module{DisplayName: entry.DisplayName, Platforms: map[string]PlatformVariant{goos: install}}, goos), true
	}
	return app, false
}

// packageName names a captured distribution package for a person: by the module
// that claims it, else by its facts, else by the package catalogue, else by the
// package name without its manager.
func (p Preferences) packageName(claimedBy *Module, stated, identity string) string {
	if claimedBy != nil && claimedBy.DisplayName != "" {
		return claimedBy.DisplayName
	}
	if stated != "" {
		return stated
	}
	manager, name, _ := strings.Cut(identity, ":")
	if source := distro.Manager(manager).AliasSource(); source != "" {
		if entry, ok := p.packages.Resolve(source, name); ok {
			return entry.DisplayName
		}
	}
	return name
}

// LinuxFlatpakRefs returns, by key, the Flatpak ref that the one module claiming
// a set of distribution packages installs on Linux. A capture that finds such a
// program records this ref, so the package catalogue's Nix copy never overrides
// the module: a Nix copy of a graphical program may miss the host's graphics
// drivers. A module's administrator-only package is not returned, because a
// manifest cannot select a host transaction.
func LinuxFlatpakRefs(catalog map[string]*Module, packages map[string]map[string][]string) map[string]string {
	byIdentity := indexInstallClaims(catalog)
	refs := map[string]string{}
	for key, equivalents := range packages {
		var identities []string
		for _, manager := range distro.Managers() {
			for _, name := range equivalents[string(manager)] {
				identities = append(identities, InventoryIdentity(string(manager), name))
			}
		}
		if mod, _ := pickInstaller(byIdentity, identities, PlatformLinux); mod != nil {
			if install := hostPlatform(mod, PlatformLinux).Install; install.Driver == "flatpak" {
				refs[key] = install.Ref
			}
		}
	}
	return refs
}

func (prefs Preferences) fillResolution(resolution *AppResolution, mod *Module, target manifest.App, goos string) {
	p := hostPlatform(mod, goos)
	resolution.ModuleID, resolution.Class, resolution.Note = mod.ID, p.Class, strings.TrimSpace(p.Note+" "+target.EntryNote)
	resolution.RequiresUnfree = p.Install.RequiresUnfree && (prefs.Installed == nil || !prefs.Installed(target))
	resolution.Ref, resolution.Driver = target.Refs[goos], target.Driver
	if resolution.Driver == NativeDriver && resolution.Name == "" {
		resolution.Name = mod.DisplayName // for the row that waits for the administrator
	}
}

// hostApp gives app the module's install on goos. Its refs on other OSes stay
// so config ownership still matches through them.
func hostApp(app manifest.App, mod *Module, goos string) manifest.App {
	p := hostPlatform(mod, goos)
	refs := make(map[string]string, len(app.Refs)+1)
	for key, ref := range app.Refs {
		refs[key] = ref
	}
	refs[goos] = installOf(app, p).Ref
	app.Refs = refs
	app.Driver = p.Install.Driver
	app.Manual = nil
	// Placement reaches only an app without a host ref, so its version and
	// source name a release of another OS's package manager. Kept, a Nix
	// version would become a winget --version pin or a false version_drift.
	app.Version, app.Source = "", ""
	if app.DisplayName == "" {
		app.DisplayName = mod.DisplayName
	}
	if len(app.Equivalents) == 0 && len(p.Equivalents) > 0 {
		app.Equivalents = make(map[string][]string, len(p.Equivalents))
		for manager, names := range p.Equivalents {
			app.Equivalents[manager] = append([]string(nil), names...)
		}
	}
	return app
}

// installOf is the install of p for app: the package of its language, when the app has one.
func installOf(app manifest.App, p *PlatformVariant) *PlatformInstall {
	install := *p.Install
	if _, ref, found := strings.Cut(app.LanguagePackage, ":"); found {
		install.Ref = ref
	}
	return &install
}

// hostPlatform is a module's entry for goos. On Windows a module without a
// platforms.windows install falls back to its one matches.winget package,
// since a module's own entries are its Windows entries, and without any to its
// one matches.chocolatey package. A module listing several winget packages gets
// no install here: picking one would be a guess.
func hostPlatform(mod *Module, goos string) *PlatformVariant {
	p := mod.PlatformFor(goos)
	if goos != PlatformWindows || (p != nil && (p.Install != nil || p.Class == ClassUnsupported)) {
		return p
	}
	var install PlatformInstall
	switch matches := mod.windowsMatches(); {
	case len(matches.Winget) == 1:
		install = PlatformInstall{Ref: matches.Winget[0], Driver: "winget"}
	case len(matches.Winget) == 0 && len(matches.Chocolatey) == 1:
		install = PlatformInstall{Ref: matches.Chocolatey[0], Driver: "chocolatey"}
	default:
		return p
	}
	var fallback PlatformVariant
	if p != nil {
		fallback = *p
	}
	// A block that only holds the Windows settings of a module states no class.
	if fallback.Class == "" {
		fallback.Class = ClassExact
	}
	fallback.Install = &install
	return &fallback
}

// InWinget reports whether Winget has the app of m. A module can keep the ID of a
// package that Winget no longer has, because saves name it.
func (m *Module) InWinget() bool {
	p := hostPlatform(m, PlatformWindows)
	switch {
	case p != nil && p.Class == ClassUnsupported:
		return false
	case p != nil && p.Install != nil:
		return p.Install.Driver != "chocolatey"
	}
	return len(m.windowsMatches().Winget) > 0
}

// dropPromotedAlternative clears a saved choice of a suggestion that has since
// become the app's own module, so the module's mapping answers it.
func dropPromotedAlternative(choice Choice, options []Alternative, byIdentity map[string][]*Module, identities []string, goos string) Choice {
	if choice.Alternative == "" || slices.ContainsFunc(options, func(o Alternative) bool { return o.ID == choice.Alternative }) {
		return choice
	}
	if mod, _ := pickInstaller(byIdentity, identities, goos); mod != nil && mod.ID == "apps."+choice.Alternative {
		choice.Alternative = ""
	}
	return choice
}

// pickInstaller returns the one module that installs an app on goos, or the
// skip reason.
func pickInstaller(byIdentity map[string][]*Module, identities []string, goos string) (*Module, string) {
	if len(identities) == 0 {
		return nil, ReasonNoPackageIdentity
	}
	var chosen *Module
	ambiguous := false
	for _, identity := range identities {
		for _, mod := range byIdentity[identity] {
			p := hostPlatform(mod, goos)
			if p == nil || p.Install == nil {
				ambiguous = ambiguous || goos == PlatformWindows && len(mod.windowsMatches().Winget) > 1
				continue
			}
			install := p.Install
			if chosen == nil {
				chosen = mod
				continue
			}
			other := hostPlatform(chosen, goos).Install
			if other.Ref != install.Ref || other.Driver != install.Driver {
				return nil, ReasonConflictingInstallClaim
			}
		}
	}
	if chosen == nil && ambiguous {
		return nil, ReasonAmbiguousInstall
	}
	if chosen == nil || hostPlatform(chosen, goos).Class == ClassUnsupported {
		return nil, UnsupportedOnReason(goos)
	}
	return chosen, ""
}

// declaresInstall reports whether any of the modules that claim an identity
// gives goos an install for it.
func declaresInstall(mods []*Module, goos string) bool {
	for _, mod := range mods {
		if p := hostPlatform(mod, goos); p != nil && p.Install != nil {
			return true
		}
	}
	return false
}

// firstMatchedModule names the module that explains an unsupported app: one
// whose platforms.<goos> says unsupported, else the first matched module.
func firstMatchedModule(byIdentity map[string][]*Module, identities []string, goos string) (string, string) {
	first := ""
	for _, identity := range identities {
		for _, mod := range byIdentity[identity] {
			if p := mod.PlatformFor(goos); p != nil && p.Class == ClassUnsupported {
				return mod.ID, p.Note
			}
			if first == "" {
				first = mod.ID
			}
		}
	}
	return first, ""
}

// indexInstallClaims maps each source identity to the modules that claim it,
// in module ID order.
func indexInstallClaims(catalog map[string]*Module) map[string][]*Module {
	ids := make([]string, 0, len(catalog))
	for id := range catalog {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	index := map[string][]*Module{}
	for _, id := range ids {
		mod := catalog[id]
		for _, identity := range mod.KnownAs() {
			index[identity] = append(index[identity], mod)
		}
	}
	return index
}

// AppIdentities lists an app's package identities on every OS it names, or the
// package of its module when it names none. An app that no package names has first
// its entry in the uninstall list, because one name of the catalogue can cover several.
// An app of another maker has only that entry.
func AppIdentities(app manifest.App) []string {
	var ids []string
	for _, goos := range PlatformOSes() {
		driver := app.Driver
		// On multi-system declarations a Unix installer cannot qualify the Windows ref.
		if goos == PlatformWindows && len(app.Refs) > 1 && (driver == "flatpak" || driver == "brew" || driver == "nix") {
			driver = ""
		}
		if id := PackageIdentity(goos, driver, app.Refs[goos]); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && app.OwnPackage != "" {
		if (app.AnotherMaker || strings.HasPrefix(app.OwnPackage, CatalogPrefix)) && app.Fingerprint != nil && app.Fingerprint.Key != "" {
			ids = append(ids, "uninstall_list:"+app.Fingerprint.Key)
		}
		if !app.AnotherMaker || len(ids) == 0 {
			ids = append(ids, app.OwnPackage)
		}
	}
	return ids
}

// KnownAs lists the names that an app of m can have in a save: its packages, and the name of the
// catalogue when no Windows package names it.
func (m *Module) KnownAs() []string {
	names := m.SourceIdentities()
	if m != nil && strings.HasPrefix(m.WindowsPackage(), CatalogPrefix) {
		names = append(names, m.WindowsPackage())
	}
	return names
}

// Owns reports whether m names a package of app on any system.
func (m *Module) Owns(app manifest.App) bool {
	names := m.KnownAs()
	return slices.ContainsFunc(AppIdentities(app), func(id string) bool { return slices.Contains(names, id) })
}

// InventoryAppID is the ID of the app that a source inventory package gets from
// its module. Capture names the preferences of such a package's app by it.
func InventoryAppID(moduleID string) string { return strings.TrimPrefix(moduleID, "apps.") }

// settleWaiting makes each row that waits for a package which another row installs,
// or for which an earlier row waits, say so. An app that installs after consent to
// another of its packages has no second row.
func settleWaiting(skipped []AppResolution, installs, waiting map[string]string) (kept []AppResolution) {
	first := map[string]bool{}
	for _, row := range skipped {
		if row.waitsFor != "" {
			owner, installed := installs[row.waitsFor]
			switch {
			case installed && owner == row.AppID:
				continue
			case installed:
				row.share(owner)
			case first[row.waitsFor]:
				row.share(waiting[row.waitsFor])
			}
			first[row.waitsFor] = true
		}
		kept = append(kept, row)
	}
	return kept
}

// asksItself says that the package has a question of its own. The answer to it is also the choice of an offer.
func (r AppResolution) asksItself() bool { return r.Class == ClassLossy || r.RequiresUnfree }

// chosenBy says whether the person took the offer: by its name, or by the consent that its package needs.
func (r AppResolution) chosenBy(choice Choice, wanted, offer string) bool {
	if r.asksItself() {
		return (r.Class != ClassLossy || choice.AllowLossy) && (!r.RequiresUnfree || choice.AllowUnfree)
	}
	return wanted == offer
}

// SaysYes says whether the choices take mod for app, which is only named like the app of mod.
func (p Preferences) SaysYes(app manifest.App, mod *Module, goos string) bool {
	if mod == nil {
		return false
	}
	if platform := hostPlatform(mod, goos); platform == nil || platform.Install == nil {
		return false
	}
	var r AppResolution
	p.fillResolution(&r, mod, hostApp(app, mod, goos), goos)
	choice, _ := p.forApp(app)
	return !choice.conflicting && !choice.Skip && r.chosenBy(choice, choice.Alternative, InventoryAppID(mod.ID))
}

// share leaves the package of r to the row owner.
func (r *AppResolution) share(owner string) {
	r.Class, r.Reason, r.Note, r.CarriedBy = "", ReasonDuplicatePackage, "same package as "+owner, owner
}

func (r AppResolution) Mapping() *PlatformMapping {
	outcome := r.outcome()
	facts := r.facts(outcome)
	if r.Class == "" && !(r.Held && r.Note != "") && len(r.Suggestions) == 0 && r.Alternative == "" && r.SourceID == "" && outcome == "" && facts == nil && r.Reason != ReasonNoPackageIdentity {
		return nil
	}
	class := r.Class
	if class == "" {
		class = ClassUnsupported
	}
	return &PlatformMapping{Native: r.Native, RequiresUnfree: r.RequiresUnfree, SourceID: r.SourceID, Reason: r.Reason, Class: class, ModuleID: r.ModuleID, Note: r.Note, CarriedBy: r.CarriedBy, Alternative: r.Alternative, Suggestions: r.Suggestions, Outcome: outcome, Facts: facts}
}
