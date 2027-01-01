// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Mapping classes for a module's cross-OS mapping (platforms.<os>.class).
const (
	ClassExact       = "exact"
	ClassLossy       = "lossy"
	ClassUnsupported = "unsupported"
)

// Target OS keys a module may declare under platforms. They are the GOOS
// values the engine provisions, a closed set fixed by the engine itself.
const (
	PlatformWindows = "windows"
	PlatformLinux   = "linux"
	PlatformDarwin  = "darwin"
)

// PlatformOSes lists the target OS keys in a stable order.
func PlatformOSes() []string { return []string{PlatformWindows, PlatformLinux, PlatformDarwin} }

func isPlatformOS(goos string) bool {
	for _, candidate := range PlatformOSes() {
		if candidate == goos {
			return true
		}
	}
	return false
}

// DiagnosticInvalidPlatform marks a malformed platforms block.
const DiagnosticInvalidPlatform = "invalid_platform"

// DiagnosticConflictingInstallClaim marks two modules that claim one source
// identity with different install refs for one OS.
const DiagnosticConflictingInstallClaim = "conflicting_install_claim"

// PlatformInstall is the package identity on the target OS: a nixpkgs
// attribute by default, or a Flathub application ID with driver "flatpak".
type PlatformInstall struct {
	RequiresUnfree bool   `json:"requiresUnfree,omitempty"`
	Ref            string `json:"ref"`
	Driver         string `json:"driver,omitempty"`
}

// PlatformFor returns the module's mapping for goos, or nil.
func (m *Module) PlatformFor(goos string) *PlatformVariant {
	if m == nil || m.Platforms == nil {
		return nil
	}
	p, ok := m.Platforms[goos]
	if !ok {
		return nil
	}
	return &p
}

// PlatformEntries returns the restore and verify entries that apply on goos.
// This is the one rule for which config entries a module contributes per OS.
// On Windows they are the module's own entries. On another OS the module's
// platforms.<goos> entries replace its own; without a platforms.<goos> block
// the module's own entries apply minus the Windows-only ones.
func (m *Module) PlatformEntries(goos string) ([]RestoreDef, []VerifyDef) {
	if m == nil {
		return nil, nil
	}
	if goos == PlatformWindows {
		return m.Restore, m.Verify
	}
	if p := m.PlatformFor(goos); p != nil {
		return p.Restore, p.Verify
	}
	var restores []RestoreDef
	for _, r := range m.Restore {
		if !WindowsOnlyRestore(r.Type, r.Source, r.Target) {
			restores = append(restores, r)
		}
	}
	var verifies []VerifyDef
	for _, v := range m.Verify {
		if !WindowsOnlyVerify(v.Type, v.Path) {
			verifies = append(verifies, v)
		}
	}
	return restores, verifies
}

// HostRestores returns every restore entry that the module declares for goos: those of
// PlatformEntries, those of the files that it brings from a save of Windows, and those of
// its config sets.
func (m *Module) HostRestores(goos string) []RestoreDef {
	if m == nil {
		return nil
	}
	restores, _ := m.PlatformEntries(goos)
	restores = slices.Clone(restores)
	for _, crossing := range m.Crossings(goos) {
		restores = append(restores, crossing.On(goos))
	}
	host := FilterCatalogForPlatform(map[string]*Module{m.ID: m}, goos)[m.ID]
	if host == nil || host.Config == nil {
		return restores
	}
	for _, set := range host.Config.Sets {
		for _, generation := range set.Generations {
			restores = append(restores, generation.Restore...)
		}
	}
	return restores
}

// The registry entry types run on Windows only. Both sets are closed: the
// manifest schema fixes the restore and verify types the engine runs.
var (
	windowsOnlyRestoreTypes = map[string]bool{"registry-import": true, "registry-set": true}
	windowsOnlyVerifyTypes  = map[string]bool{"registry-key-exists": true, "registry-value-equals": true}
)

// WindowsOnlyRestore reports whether a restore entry can run on Windows only:
// a registry type, or a %VAR% path that os.ExpandEnv leaves literal elsewhere.
func WindowsOnlyRestore(kind, source, target string) bool {
	return windowsOnlyRestoreTypes[kind] || HasWindowsVariable(source) || HasWindowsVariable(target)
}

// WindowsOnlyVerify reports whether a verify entry can run on Windows only:
// a registry check, or a %VAR% path.
func WindowsOnlyVerify(kind, path string) bool {
	return windowsOnlyVerifyTypes[kind] || HasWindowsVariable(path)
}

// HasWindowsVariable reports whether value holds a %VAR% expansion, the
// Windows path form.
func HasWindowsVariable(value string) bool {
	return len(WindowsVariables(value)) > 0
}

var (
	windowsVariableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_()]*$`)
	encodedByte         = regexp.MustCompile(`^[0-9A-Fa-f]{2}`)
)

// WindowsVariables gives the names of the variables in value. It is the engine's one %VAR%
// detection. Text between two "%" that is a whole part of the path is one, whatever it holds.
// Inside a longer part it must be a name that a variable can have, so a percent-encoded name,
// such as caf%C3%A9 one%20two, has none.
func WindowsVariables(value string) []string {
	var names []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' }) {
		if len(part) > 2 && strings.HasPrefix(part, "%") && strings.Index(part[1:], "%") == len(part)-2 {
			names = append(names, part[1:len(part)-1])
			continue
		}
		names = append(names, variablesInName(part)...)
	}
	return names
}

// variablesInName leaves out a percent-encoded byte, and such a byte with the text up to the next.
func variablesInName(value string) []string {
	var names []string
	parts := strings.Split(value, "%")
	for i := 1; i < len(parts)-1; i++ {
		name := parts[i]
		if !windowsVariableName.MatchString(name) ||
			encodedByte.MatchString(name) && (len(name) == 2 || encodedByte.MatchString(parts[i+1])) {
			continue
		}
		names = append(names, name)
		i++ // its closing "%" opens no other name
	}
	return names
}

// validatePlatforms checks one module's platforms block. Cross-module rules
// (conflicting install claims) live in PlatformClaimConflicts.
func validatePlatforms(mod *Module, filePath string) error {
	for goos, p := range mod.Platforms {
		if !isPlatformOS(goos) {
			return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s: unsupported target OS (supported: %s)", goos, strings.Join(PlatformOSes(), ", "))
		}
		if mod.EffectiveSchemaVersion() == 3 && p.Install == nil && p.Class == "" && len(p.Equivalents) == 0 {
			continue
		}
		// The module's own restore and verify entries are its Windows entries,
		// so a second Windows list would make the expander pick between two.
		if mod.EffectiveSchemaVersion() != 3 && goos == PlatformWindows && (len(p.Restore) > 0 || len(p.Verify) > 0) {
			return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.windows: restore and verify belong in the module's own restore and verify")
		}
		switch p.Class {
		case ClassExact:
		case ClassLossy, ClassUnsupported:
			if strings.TrimSpace(p.Note) == "" {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s: class %q requires a note", goos, p.Class)
			}
		case "":
			return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s: class is required (exact, lossy or unsupported)", goos)
		default:
			return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s: unknown class %q (exact, lossy or unsupported)", goos, p.Class)
		}
		if p.Install != nil {
			if strings.TrimSpace(p.Install.Ref) == "" {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: ref is required", goos)
			}
			if manifest.RefStartsWithDash(p.Install.Ref) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: ref %q must not start with \"-\"", goos, p.Install.Ref)
			}
			// A mapping to a driver its OS cannot run could only ever skip.
			canonical, known := manifest.NormalizeAppDriver(p.Install.Driver)
			if (canonical == "brew" || canonical == "" && goos == PlatformDarwin && manifest.RefIsCask(p.Install.Ref)) && manifest.RefIsNoHomebrewName(p.Install.Ref) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: ref %q is no name of a Homebrew package", goos, p.Install.Ref)
			}
			// Only installed catalogue entries can request a native transaction.
			if !(goos == PlatformLinux && canonical == NativeDriver) && (!known || canonical != "" && manifest.AppDriverOS(canonical) != goos) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: unsupported driver %q", goos, p.Install.Driver)
			}
			if p.Install.RequiresUnfree && (canonical != "" || goos == PlatformWindows) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "requiresUnfree needs a Nix target")
			}
			if canonical == "chocolatey" && manifest.RefIsEveryChocolateyPackage(p.Install.Ref) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: ref %q names every package in Chocolatey", goos, p.Install.Ref)
			}
			p.Install.Driver = canonical
			// Nix capture records bare attribute names and apply expands them
			// against the pin; a flake reference here would never match a capture.
			if canonical == "" && goos != PlatformWindows && strings.Contains(p.Install.Ref, "#") {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.install: Nix ref %q must be a bare attribute name, without a flake reference", goos, p.Install.Ref)
			}
		}
		if len(p.Equivalents) > 0 && goos != PlatformLinux {
			return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.equivalents: host package equivalents are read with Linux distribution tools only", goos)
		}
		for manager := range p.Equivalents {
			if !distro.IsManager(manager) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.equivalents: unsupported package manager %q (apt, dnf, pacman or zypper)", goos, manager)
			}
		}
		if c := p.OtherCopies; c != nil {
			_, folderErr := safepath.NormalizePortable(c.Folder)
			if goos != PlatformLinux || *c == (OtherCopies{}) || strings.Contains(c.Snap+c.Nix, "/") || c.Folder != "" && folderErr != nil {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.otherCopies: name a snap, a Nix program or a folder below HOME, on Linux only", goos)
			}
		}
		// Schema-v3 settings use engine coordinates and their own platform path validator.
		if mod.EffectiveSchemaVersion() == 3 {
			continue
		}
		optionalTargets := map[string]bool{}
		for _, r := range p.Restore {
			if WindowsOnlyRestore(r.Type, r.Source, r.Target) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.restore: %q is Windows-only (a registry type or a %%VAR%% path)", goos, r.Target)
			}
			if p.Install != nil && p.Install.Driver == "flatpak" {
				root := "~/.var/app/" + p.Install.Ref + "/"
				if !strings.HasPrefix(path.Clean(r.Target)+"/", root) || hasTraversal(r.Target) {
					return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.restore: Flatpak target %q must sit under %s", goos, r.Target, root)
				}
			}
			if r.Optional {
				optionalTargets[r.Target] = true
			}
		}
		for _, v := range p.Verify {
			if WindowsOnlyVerify(v.Type, v.Path) {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.verify: %q is Windows-only (a registry type or a %%VAR%% path)", goos, v.Path)
			}
			// An optional payload may never have been captured, so a verify of
			// its target would report drift for a file nobody had.
			if v.Path != "" && optionalTargets[v.Path] {
				return validationError(mod, filePath, DiagnosticInvalidPlatform, "platforms.%s.verify: %q verifies an optional restore target", goos, v.Path)
			}
		}
	}
	return nil
}

// PackageIdentity names one package on one OS in the catalogue's single
// spelling. A Windows ref is keyed by its driver, as matches.winget and
// matches.chocolatey read it: winget by default, Chocolatey case-insensitive.
// A ref on another OS is keyed by OS and driver, where an empty driver means
// that OS's whole-set realizer. Each form carries a namespace so equal
// strings from different managers never collide. It returns "" for a ref the
// catalogue cannot name.
func PackageIdentity(goos, driver, ref string) string {
	ref = strings.TrimSpace(ref)
	canonical, known := manifest.NormalizeAppDriver(driver)
	if goos == PlatformLinux && driver == NativeDriver && ref != "" {
		return goos + ":" + driver + ":" + ref
	}
	if ref == "" || !known || !isPlatformOS(goos) {
		return ""
	}
	if goos == PlatformWindows {
		switch canonical {
		case "", "winget":
			return "winget:" + ref
		case "chocolatey":
			return "chocolatey:" + strings.ToLower(ref)
		}
		return ""
	}
	// An app's winget or chocolatey driver names its Windows ref; its refs on
	// other OSes then use that OS's default backend.
	if canonical == "winget" || canonical == "chocolatey" {
		canonical = ""
	}
	if canonical == "" {
		if attr, ok := releaseinputs.NixpkgsAttribute(ref); ok {
			ref = attr
		}
	}
	return goos + ":" + canonical + ":" + ref
}

// SourceIdentities returns every package identity through which an app
// matches this module, whatever OS the app was captured on: its winget and
// Chocolatey refs, the install ref of each platforms.<os> block, and the
// distribution package names in platforms.linux.equivalents.
func (m *Module) SourceIdentities() []string {
	if m == nil {
		return nil
	}
	var ids []string
	if m.linuxPackageIdentity != "" {
		ids = append(ids, m.linuxPackageIdentity)
	}
	matches := m.windowsMatches()
	for _, ref := range matches.Winget {
		ids = append(ids, PackageIdentity(PlatformWindows, "winget", ref))
	}
	for _, ref := range matches.Chocolatey {
		ids = append(ids, PackageIdentity(PlatformWindows, "chocolatey", ref))
	}
	for _, goos := range PlatformOSes() {
		p := m.PlatformFor(goos)
		if p == nil {
			continue
		}
		if p.Install != nil {
			if id := PackageIdentity(goos, p.Install.Driver, p.Install.Ref); id != "" {
				ids = append(ids, id)
			}
		}
		managers := make([]string, 0, len(p.Equivalents))
		for manager := range p.Equivalents {
			managers = append(managers, manager)
		}
		sort.Strings(managers)
		for _, manager := range managers {
			for _, name := range p.Equivalents[manager] {
				ids = append(ids, InventoryIdentity(manager, name))
			}
		}
	}
	return ids
}

// InventoryIdentity names a distribution package from a capture's
// sourceInventory, in the form platforms.linux.equivalents produces.
func InventoryIdentity(manager, name string) string { return manager + ":" + name }

// PlatformClaimConflicts returns one error diagnostic for every source
// identity that two modules declaring install claim with different install
// refs on one OS. Config-only modules (no install) may share an identity. The
// catalogue decides the winner; run time never does.
func PlatformClaimConflicts(catalog map[string]*Module) []CatalogDiagnostic {
	type claim struct {
		module *Module
		ref    string
	}
	ids := make([]string, 0, len(catalog))
	for id := range catalog {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var diagnostics []CatalogDiagnostic
	reported := map[string]bool{}
	for _, goos := range PlatformOSes() {
		claims := map[string]claim{}
		for _, id := range ids {
			mod := catalog[id]
			p := mod.PlatformFor(goos)
			if p == nil || p.Install == nil {
				continue
			}
			ref := p.Install.Driver + "\x00" + p.Install.Ref
			for _, identity := range mod.SourceIdentities() {
				earlier, seen := claims[identity]
				if !seen {
					claims[identity] = claim{module: mod, ref: ref}
					continue
				}
				pair := earlier.module.ID + "\x00" + mod.ID
				if earlier.ref == ref || reported[pair] {
					continue
				}
				reported[pair] = true
				diagnostics = append(diagnostics, CatalogDiagnostic{
					Code: DiagnosticConflictingInstallClaim, Severity: "error", ModuleID: mod.ID, FilePath: mod.FilePath,
					Message: fmt.Sprintf("modules %q and %q both claim %s for platforms.%s with different install refs", earlier.module.ID, mod.ID, identity, goos),
				})
			}
		}
	}
	return diagnostics
}

func (m *Module) windowsMatches() MatchCriteria {
	if m.EffectiveSchemaVersion() == 3 {
		return m.Platforms[PlatformWindows].Matches
	}
	return m.Matches
}
