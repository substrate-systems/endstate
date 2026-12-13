// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Reasons an app gets no install on the host OS. unsupported_on_<os> is built
// by UnsupportedOnReason so each OS spells it the same way.
const (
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
	Class    string `json:"class"`
	ModuleID string `json:"moduleId"`
	Note     string `json:"note,omitempty"`
}

// AppResolution records how the catalogue placed one app on the host OS.
type AppResolution struct {
	AppID    string
	Name     string
	ModuleID string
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
}

// ResolveAppsForHost places apps, and sourceInventory packages when inventory
// is non-nil, on goos. An app that already names refs[goos], or is a manual
// app, is kept unchanged. Any other app is matched to catalogue modules by
// its package identities only; the planning host's disk takes no part. The
// install comes from the matching module's platforms.<goos>.install. When
// modules that declare an install disagree, the app is skipped: the
// catalogue decides the winner, run time never does.
func ResolveAppsForHost(catalog map[string]*Module, apps []manifest.App, inventory map[string][]string, goos string) HostApps {
	byIdentity := indexInstallClaims(catalog)
	var out HostApps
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
		if strings.TrimSpace(app.Refs[goos]) != "" {
			claim(app)
			out.Apps = append(out.Apps, app)
			continue
		}
		if app.Manual != nil {
			out.Apps = append(out.Apps, app)
			continue
		}
		resolution := AppResolution{AppID: app.ID, Name: app.DisplayName}
		mod, reason := pickInstaller(byIdentity, appIdentities(app), goos)
		if mod == nil {
			resolution.Reason = reason
			if reason == UnsupportedOnReason(goos) || reason == ReasonAmbiguousInstall {
				resolution.ModuleID, resolution.Note = firstMatchedModule(byIdentity, appIdentities(app), goos)
			}
			out.Skipped = append(out.Skipped, resolution)
			continue
		}
		target := hostApp(app, mod, goos)
		fillResolution(&resolution, mod, target, goos)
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
	for _, manager := range managers {
		for _, name := range inventory[manager] {
			identity := InventoryIdentity(manager, name)
			mod, _ := pickInstaller(byIdentity, []string{identity}, goos)
			if mod == nil {
				out.UnmappedInventory = append(out.UnmappedInventory, identity)
				continue
			}
			target := hostApp(manifest.App{ID: moduleDirID(mod.ID), DisplayName: mod.DisplayName}, mod, goos)
			// The same package already present under another app is that app.
			if _, taken := claim(target); taken {
				continue
			}
			resolution := AppResolution{AppID: target.ID, Name: target.DisplayName}
			fillResolution(&resolution, mod, target, goos)
			out.Apps = append(out.Apps, target)
			out.Mapped = append(out.Mapped, resolution)
		}
	}
	return out
}

func fillResolution(resolution *AppResolution, mod *Module, target manifest.App, goos string) {
	p := hostPlatform(mod, goos)
	resolution.ModuleID, resolution.Class, resolution.Note = mod.ID, p.Class, p.Note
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
func hostPlatform(mod *Module, goos string) *PlatformDef {
	p := mod.Platform(goos)
	if goos != PlatformWindows || (p != nil && (p.Install != nil || p.Class == ClassUnsupported)) {
		return p
	}
	if len(mod.Matches.Winget) != 1 {
		return p
	}
	fallback := PlatformDef{Class: ClassExact}
	if p != nil {
		fallback = *p
	}
	fallback.Install = &PlatformInstall{Ref: mod.Matches.Winget[0], Driver: "winget"}
	return &fallback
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
				ambiguous = ambiguous || goos == PlatformWindows && len(mod.Matches.Winget) > 1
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

// firstMatchedModule names the module that explains an unsupported app: one
// whose platforms.<goos> says unsupported, else the first matched module.
func firstMatchedModule(byIdentity map[string][]*Module, identities []string, goos string) (string, string) {
	first := ""
	for _, identity := range identities {
		for _, mod := range byIdentity[identity] {
			if p := mod.Platform(goos); p != nil && p.Class == ClassUnsupported {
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
		if id := PackageIdentity(goos, app.Driver, app.Refs[goos]); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func moduleDirID(moduleID string) string { return strings.TrimPrefix(moduleID, "apps.") }
