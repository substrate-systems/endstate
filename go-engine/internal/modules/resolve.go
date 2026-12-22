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
	Suggestions    []Alternative `json:"suggestions,omitempty"`
	Class          string        `json:"class"`
	ModuleID       string        `json:"moduleId"`
	Note           string        `json:"note,omitempty"`
}

// AppResolution records how the catalogue placed one app on the host OS.
type AppResolution struct {
	Native         *NativeReport
	RequiresUnfree bool
	SourceID       string
	Suggestions    []Alternative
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
	// LeftOut holds the modules that only apps and packages excluded by the choices
	// match, so their settings are left out with them.
	LeftOut map[string]bool
}

// ResolveAppsForHost places apps, and sourceInventory packages when inventory
// is non-nil, on goos. An app that already names refs[goos], or is a manual
// app, is kept unchanged. Any other app is matched to catalogue modules by
// its package identities only; the planning host's disk takes no part. The
// install comes from the matching module's platforms.<goos>.install. When
// modules that declare an install disagree, the app is skipped: the
// catalogue decides the winner, run time never does.
func ResolveAppsForHost(catalog map[string]*Module, apps []manifest.App, inventory map[string][]string, goos string) HostApps {
	return ResolveWithPreferences(catalog, apps, inventory, goos, Preferences{})
}

func ResolveWithPreferences(catalog map[string]*Module, apps []manifest.App, inventory map[string][]string, goos string, prefs Preferences) HostApps {
	byIdentity := indexInstallClaims(catalog)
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
	hostPackages := map[string]string{} // host package identity -> app ID
	claim := func(app manifest.App) (string, bool) {
		key := PackageIdentity(goos, app.Driver, app.Refs[goos])
		if key == "" {
			return "", false
		}
		owner, taken := hostPackages[key]
		if !taken {
			hostPackages[key] = app.ID
		}
		return owner, taken
	}

	type mappedApp struct {
		app        manifest.App
		resolution AppResolution
	}
	var mapped []mappedApp
	for _, app := range apps {
		ids := appIdentities(app)
		choice, options := prefs.forApp(app)
		resolution := AppResolution{AppID: app.ID, Name: app.DisplayName, Suggestions: options}
		if len(ids) == 1 {
			resolution.SourceID = ids[0]
		}
		if choice.Skip {
			resolution.Reason = ReasonExcluded
			if choice.conflicting {
				resolution.Reason = ReasonConflictingChoices
				mark(kept, ids)
			} else {
				mark(out.LeftOut, ids)
			}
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
		if app.Manual != nil {
			out.Apps = append(out.Apps, app)
			continue
		}

		choice = dropPromotedAlternative(choice, options, byIdentity, ids, goos)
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
				resolution.Reason = ReasonUnknownChoice
				out.Skipped = append(out.Skipped, resolution)
			}
			continue
		}
		mod, reason := pickInstaller(byIdentity, ids, goos)
		if mod == nil {
			resolution.Reason = reason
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
		if resolution.Class == ClassLossy && !choice.AllowLossy {
			resolution.Reason = ReasonNeedsConsent
			out.Skipped = append(out.Skipped, resolution)
			continue
		}
		if resolution.RequiresUnfree && !choice.AllowUnfree {
			resolution.Reason = ReasonNeedsUnfree
			out.Skipped = append(out.Skipped, resolution)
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
			m.resolution.Class, m.resolution.Reason = "", ReasonDuplicatePackage
			m.resolution.Note = "same package as " + owner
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
			if choice.Skip || choice.Alternative != "" {
				continue
			}
			if mod, _ := pickInstaller(byIdentity, []string{identity}, goos); mod != nil {
				c := consented[mod.ID]
				c.lossy, c.unfree = c.lossy || choice.AllowLossy, c.unfree || choice.AllowUnfree
				consented[mod.ID] = c
			}
		}
	}
	askedConsent := map[string]bool{}
	for _, manager := range managers {
		for _, name := range inventory[manager] {
			identity := InventoryIdentity(manager, name)
			choice := prefs.Choices[identity]
			if choice.Skip {
				// A package the person chose to skip is shown as skipped by choice,
				// not reported as a package with no install here.
				out.Skipped = append(out.Skipped, AppResolution{AppID: identity, Name: identity, SourceID: identity, Reason: ReasonExcluded})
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
					resolution := AppResolution{AppID: option.ID, Name: option.Name, SourceID: identity, Suggestions: options}
					target := substitute(&resolution, option.ID, option, goos)
					if _, taken := claim(target); !taken {
						out.Apps = append(out.Apps, target)
						out.Mapped = append(out.Mapped, resolution)
					}
					break
				}
				if !selected {
					out.Skipped = append(out.Skipped, AppResolution{AppID: identity, Name: identity, SourceID: identity, Suggestions: options, Reason: ReasonUnknownChoice})
				}
				continue
			}
			mod, _ := pickInstaller(byIdentity, []string{identity}, goos)
			if mod == nil && !declaresInstall(byIdentity[identity], goos) {
				// No module decides this package's install: the package catalogue may
				// still name the same program under the host's own installer. A module
				// that installs the package keeps its say, even when it is lossy or unfree.
				if target, ok := prefs.packageApp(manager, name, goos); ok {
					if _, taken := claim(target); !taken {
						out.Apps = append(out.Apps, target)
						out.Mapped = append(out.Mapped, AppResolution{AppID: target.ID, Name: target.DisplayName, SourceID: identity,
							Class: ClassExact, Ref: target.Refs[goos], Driver: target.Driver})
					}
					continue
				}
			}
			if mod == nil {
				// A module that claims the package and says why it is unsupported keeps
				// its say; the leftBehind list covers a package that no module explains.
				moduleID, moduleNote := firstMatchedModule(byIdentity, []string{identity}, goos)
				if note := suggestionNote(prefs.explain(moduleNote, []string{identity}), options); note != "" {
					out.Skipped = append(out.Skipped, AppResolution{AppID: identity, Name: identity, SourceID: identity, ModuleID: moduleID,
						Reason: UnsupportedOnReason(goos), Note: note, Suggestions: options})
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
			if _, taken := hostPackages[PackageIdentity(goos, target.Driver, target.Refs[goos])]; taken {
				continue
			}
			resolution := AppResolution{AppID: target.ID, Name: target.DisplayName, SourceID: identity}
			prefs.fillResolution(&resolution, mod, target, goos)
			if resolution.RequiresUnfree && !consented[mod.ID].unfree {
				resolution.Reason = ReasonNeedsUnfree
			} else if resolution.Class == ClassLossy && !consented[mod.ID].lossy {
				resolution.Reason = ReasonNeedsConsent
			}
			if resolution.Reason != "" {
				if !askedConsent[mod.ID] {
					askedConsent[mod.ID] = true
					out.Skipped = append(out.Skipped, resolution)
				}
				continue
			}
			claim(target)
			target.AllowUnfree = resolution.RequiresUnfree && consented[mod.ID].unfree
			target.ChoiceKey = identity
			out.Apps = append(out.Apps, target)
			out.Mapped = append(out.Mapped, resolution)
		}
	}
	maps.DeleteFunc(out.LeftOut, func(moduleID string, _ bool) bool { return kept[moduleID] })
	nameSkipped(catalog, out.Skipped)
	return out
}

// nameSkipped gives a skipped app a name to show when its capture recorded
// none (a sanitized capture leaves names out): the name of the module that
// knows it, else its captured package reference. An app with several captured
// references keeps no name, since picking one would be a guess.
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
	return manifest.App{Substitute: true, ID: appID, DisplayName: option.Name, Driver: option.Install.Driver, Refs: map[string]string{goos: option.Install.Ref}}
}

// packageApp gives a distribution package the install that the package
// catalogue records for the program it names. Only a Linux host takes the
// mapping in this release: CI evaluates each entry's Nix attribute for the two
// Linux systems only, so nothing has checked those attributes for a macOS
// host, which the Nix realizer also serves.
func (p Preferences) packageApp(manager, name, goos string) (manifest.App, bool) {
	source := distro.Manager(manager).AliasSource()
	if goos != PlatformLinux || source == "" {
		return manifest.App{}, false
	}
	entry, ok := p.packages.Resolve(source, name)
	if !ok {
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
	resolution.ModuleID, resolution.Class, resolution.Note = mod.ID, p.Class, p.Note
	resolution.RequiresUnfree = p.Install.RequiresUnfree && (prefs.Installed == nil || !prefs.Installed(target))
	resolution.Ref, resolution.Driver = target.Refs[goos], target.Driver
}

// hostApp gives app the module's install on goos. Its refs on other OSes stay
// so config ownership still matches through them.
func hostApp(app manifest.App, mod *Module, goos string) manifest.App {
	p := hostPlatform(mod, goos)
	refs := make(map[string]string, len(app.Refs)+1)
	for key, ref := range app.Refs {
		refs[key] = ref
	}
	refs[goos] = p.Install.Ref
	app.Refs = refs
	app.Driver = p.Install.Driver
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

// hostPlatform is a module's entry for goos. On Windows a module without a
// platforms.windows install falls back to its one matches.winget package,
// since a module's own entries are its Windows entries. A module listing
// several winget packages gets no install here: picking one would be a guess.
func hostPlatform(mod *Module, goos string) *PlatformVariant {
	p := mod.PlatformFor(goos)
	if goos != PlatformWindows || (p != nil && (p.Install != nil || p.Class == ClassUnsupported)) {
		return p
	}
	if len(mod.windowsMatches().Winget) != 1 {
		return p
	}
	fallback := PlatformVariant{Class: ClassExact}
	if p != nil {
		fallback = *p
	}
	fallback.Install = &PlatformInstall{Ref: mod.windowsMatches().Winget[0], Driver: "winget"}
	return &fallback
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
		for _, identity := range mod.SourceIdentities() {
			index[identity] = append(index[identity], mod)
		}
	}
	return index
}

// appIdentities lists an app's package identities on every OS it names.
func appIdentities(app manifest.App) []string {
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
	return ids
}

// Owns reports whether m names a package of app on any system.
func (m *Module) Owns(app manifest.App) bool {
	names := m.SourceIdentities()
	return slices.ContainsFunc(appIdentities(app), func(id string) bool { return slices.Contains(names, id) })
}

// InventoryAppID is the ID of the app that a source inventory package gets from
// its module. Capture names the preferences of such a package's app by it.
func InventoryAppID(moduleID string) string { return strings.TrimPrefix(moduleID, "apps.") }

func (r AppResolution) Mapping() *PlatformMapping {
	if r.Class == "" && len(r.Suggestions) == 0 && r.Alternative == "" && r.SourceID == "" {
		return nil
	}
	class := r.Class
	if class == "" {
		class = ClassUnsupported
	}
	return &PlatformMapping{Native: r.Native, RequiresUnfree: r.RequiresUnfree, SourceID: r.SourceID, Reason: r.Reason, Class: class, ModuleID: r.ModuleID, Note: r.Note, Alternative: r.Alternative, Suggestions: r.Suggestions}
}
