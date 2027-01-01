// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

// attachPrograms gives each module the packages of its program on Linux that it does not declare itself: those
// of the entry of catalog/packages that names it, its native package under the name that a list of installed
// packages has, and the package of an alternative that is the same program. Most modules for which the
// catalogue has no way to install their app on Linux get none.
//
// An answer names an app by these packages (ProgramIdentities). No run installs, matches or restores by them.
func attachPrograms(catalog map[string]*Module, packages *packagecatalog.Catalog, repoRoot string) (problems []CatalogDiagnostic) {
	add := func(m *Module, identity string) {
		if identity != "" && !slices.Contains(m.programs, identity) {
			m.programs = append(m.programs, identity)
		}
	}
	for _, entry := range packages.Entries() {
		if m := catalog[entry.ConfigModule]; m != nil {
			add(m, PackageIdentity(PlatformLinux, "nix", entry.Nix.Attribute))
			for _, ref := range entry.Aliases["flatpak"] {
				add(m, PackageIdentity(PlatformLinux, "flatpak", ref))
			}
		}
	}
	byName := map[string][]*Module{}
	for _, m := range catalog {
		byName[m.DisplayName] = append(byName[m.DisplayName], m)
		if p := m.PlatformFor(PlatformLinux); p != nil && p.Install != nil && p.Install.Driver == NativeDriver {
			for _, manager := range distro.Managers() {
				add(m, InventoryIdentity(string(manager), p.Install.Ref))
			}
		}
	}
	file, err := readAlternatives(repoRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return []CatalogDiagnostic{{Code: DiagnosticInvalidPlatform, Severity: "error", FilePath: filepath.Join(repoRoot, "catalog", "alternatives.json"),
			Message: "catalog/alternatives.json cannot be read, so an answer about a save from Linux can leave out apps of which the save has no settings."}}
	}
	for _, alternative := range file.Alternatives {
		if alternative.Platform != PlatformLinux || alternative.Install == nil {
			continue
		}
		for _, m := range byName[alternative.Name] { // one with another name is another program
			own := append(m.SourceIdentities(), CatalogPrefix+strings.TrimPrefix(m.ID, "apps."))
			if slices.ContainsFunc(alternative.From, func(from string) bool { return slices.Contains(own, from) }) {
				add(m, PackageIdentity(PlatformLinux, alternative.Install.Driver, alternative.Install.Ref))
			}
		}
	}
	return nil
}

// ProgramIdentities gives every package that is the program of m: the SourceIdentities, and those that
// attachPrograms found. Only what an answer says may rest on the latter.
func (m *Module) ProgramIdentities() []string {
	return append(m.SourceIdentities(), m.programs...)
}

// IsProgram reports whether app is a package on goos of the program of m, also where the catalogue has no way
// to install it. Names decides what a run does.
func (m *Module) IsProgram(app manifest.App, goos string) bool {
	identity := PackageIdentity(goos, app.Driver, app.Refs[goos])
	return identity != "" && slices.Contains(m.ProgramIdentities(), identity)
}
