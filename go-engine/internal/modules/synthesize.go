// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// SynthesizeAppsFromModules inspects configModules entries in the manifest and
// creates synthetic manual app entries for modules that have pathExists matchers
// but no corresponding app in mf.Apps. This allows config-only modules (e.g.
// Adobe Lightroom Classic with no winget ID) to surface in the planner and GUI.
//
// Only apps-tier modules become app entries: a module from another tier, such
// as Windows settings, configures the system rather than an installed app.
// Modules listed in manifest.ExcludeConfigs are skipped.
// The function modifies mf.Apps in place, appending synthesized entries.
func SynthesizeAppsFromModules(mf *manifest.Manifest, catalog map[string]*Module) {
	if len(mf.ConfigModules) == 0 || len(catalog) == 0 {
		return
	}

	// Build lookup sets for existing apps: by ID and by winget ref.
	appIDs := make(map[string]bool, len(mf.Apps))
	wingetRefs := make(map[string]bool)
	for _, app := range mf.Apps {
		appIDs[app.ID] = true
		if ref, ok := app.Refs["windows"]; ok && ref != "" {
			wingetRefs[ref] = true
		}
	}

	for _, moduleID := range mf.ConfigModules {
		// Skip modules excluded by excludeConfigs.
		if isExcluded(moduleID, mf.ExcludeConfigs) {
			continue
		}

		mod, exists := catalog[moduleID]
		if !exists {
			continue
		}
		// A module built outside catalog loading has no tier and keeps the
		// historical behaviour; a loaded module names its tier.
		if mod.Tier != "" && mod.Tier != AppsTier {
			continue
		}

		// Only synthesize if the module has pathExists entries.
		if len(mod.Matches.PathExists) == 0 {
			continue
		}

		shortID := stripAppsPrefix(moduleID)

		// Check if a matching app already exists.
		if appIDs[shortID] {
			continue
		}
		if hasWingetOverlap(mod.Matches.Winget, wingetRefs) {
			continue
		}

		// Synthesize a manual app entry.
		app := manifest.App{
			ID:          shortID,
			DisplayName: mod.DisplayName,
			StandsFor:   moduleID,
			Manual: &manifest.ManualApp{
				VerifyPath: mod.Matches.PathExists[0],
			},
		}

		mf.Apps = append(mf.Apps, app)
		appIDs[shortID] = true
	}
}

// stripAppsPrefix removes the "apps." prefix from a module ID if present.
func stripAppsPrefix(moduleID string) string {
	return strings.TrimPrefix(moduleID, "apps.")
}

// hasWingetOverlap returns true if any of the module's winget refs match an
// existing app's winget ref.
func hasWingetOverlap(moduleWinget []string, existingRefs map[string]bool) bool {
	for _, ref := range moduleWinget {
		if existingRefs[ref] {
			return true
		}
	}
	return false
}

// OwnWindowsPackage is the identity of the package that m itself names for its app on Windows, or "".
// A package that is another edition of the app (ClassLossy) is not its own.
func (m *Module) OwnWindowsPackage() string {
	p := m.PlatformFor(PlatformWindows)
	if p == nil || p.Class != ClassExact || p.Install == nil {
		return ""
	}
	return PackageIdentity(PlatformWindows, p.Install.Driver, p.Install.Ref)
}

// LanguagePackages gives the packages of m that are its own one in another language, by the code of the language. Their ID
// is the one of the own package with the code as its last part. The own package is the English one.
func (m *Module) LanguagePackages() map[string]string {
	own, packages := m.OwnWindowsPackage(), map[string]string{}
	for _, ref := range m.windowsMatches().Winget {
		pack := PackageIdentity(PlatformWindows, "winget", ref)
		if language, found := strings.CutPrefix(pack, own+"."); own != "" && found && arp.Language("(x64 "+language+")") == language {
			packages[language] = pack
		}
	}
	return packages
}

// CatalogPrefix begins the name that the catalogue itself gives to a program that no package names.
const CatalogPrefix = "catalog:"

// WindowsPackage is OwnWindowsPackage, or else the only package that m recognises its app by on
// Windows, or else the name of the catalogue for that app. It says which app a save means and is
// no reason to install that package.
func (m *Module) WindowsPackage() string {
	if own := m.OwnWindowsPackage(); own != "" {
		return own
	}
	p := hostPlatform(m, PlatformWindows)
	if p == nil || p.Class != ClassExact || p.Install == nil {
		return CatalogPrefix + InventoryAppID(m.ID)
	}
	return PackageIdentity(PlatformWindows, p.Install.Driver, p.Install.Ref)
}
