// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// hostOSFn is the engine's one source of the host OS: apply, verify, plan and
// rollback read host refs, pick backends and place apps through it, so a test
// that sets it moves every lane together.
var hostOSFn = func() string { return runtime.GOOS }

// hostPlacementOff turns placement on the host OS off. Validation mode and the
// command test fixtures set it, because their driver reads any ref on any host.
// It is a switch apart from hostOSFn, so turning placement off never changes the
// host OS that other lanes read.
var hostPlacementOff bool

// placementGOOS is the OS that apps and config entries are placed on, or ""
// when placement is off.
func placementGOOS() string {
	if hostPlacementOff {
		return ""
	}
	return hostOSFn()
}

// Warning codes for placing a manifest captured on another OS.
const (
	WarningSourceInventoryUnmapped    = "source_inventory_unmapped"
	WarningSourceInventoryDependency  = "source_inventory_dependencies"
	WarningConfigNotCarried           = "config_not_carried"
	WarningCatalogUnavailable         = "module_catalog_unavailable"
	WarningRestoreFilterUnknownModule = "restore_filter_unknown_module"
)

// catalogDriverName is the item driver for an app that no backend received
// because the catalogue gave it no install on this OS.
const catalogDriverName = "catalog"

// PlatformMapping is how the catalogue placed an app on the host OS.
type PlatformMapping = modules.PlatformMapping

// hostPlacement is one command's placement of a manifest on the host OS.
type hostPlacement struct {
	goos     string
	mapped   map[string]modules.AppResolution
	skipped  []modules.AppResolution
	warnings []CommandWarning
}

// needsHostResolution reports whether any app lacks a ref for goos, or the
// manifest carries a source inventory, so the catalogue must be consulted.
func needsHostResolution(mf *manifest.Manifest, goos string, includeInventory bool) bool {
	if goos == "" {
		return false
	}
	if includeInventory && len(mf.SourceInventory) > 0 {
		return true
	}
	for _, app := range mf.Apps {
		if app.Manual == nil && strings.TrimSpace(app.Refs[goos]) == "" {
			return true
		}
	}
	return false
}

// holdsForeignPackages reports whether the manifest names packages that only
// the module catalogue can place on goos: an app with a ref for another OS and
// none for goos, or a source inventory that is all the manifest has to act on.
// An app with no ref at all (one found only in the uninstall list) is no such
// package; it stays a visible skip. An inventory beside apps that already carry
// a ref for goos is extra: those apps still install without the catalogue.
func holdsForeignPackages(mf *manifest.Manifest, goos string, includeInventory bool) bool {
	hostApps := false
	for _, app := range mf.Apps {
		if app.Manual != nil {
			continue
		}
		if strings.TrimSpace(app.Refs[goos]) != "" {
			hostApps = true
			continue
		}
		for _, ref := range app.Refs {
			if strings.TrimSpace(ref) != "" {
				return true
			}
		}
	}
	return includeInventory && len(mf.SourceInventory) > 0 && !hostApps
}

// catalogUnavailableError says why the module catalogue is empty. A folder
// that does not exist means the person runs a bare binary, so the remedy is the
// release archive. A folder that exists but loaded nothing is damaged or
// unreadable, and unpacking an archive again is the wrong lead: name the path.
func catalogUnavailableError(goos, repoRoot string) *envelope.Error {
	if repoRoot != "" {
		modulesDir := filepath.Join(repoRoot, "modules")
		if _, err := os.Stat(modulesDir); !errors.Is(err, fs.ErrNotExist) {
			return envelope.NewError(envelope.ErrModuleCatalogUnavailable,
				fmt.Sprintf("This manifest holds apps or packages from another system, and the module catalog that places them on %s could not be loaded.", goos)).
				WithRemediation(fmt.Sprintf("The module catalog folder %s exists but is damaged or unreadable. Restore it by unpacking the release archive again over the same folder, or set ENDSTATE_ROOT to an intact copy.", modulesDir))
		}
	}
	return envelope.NewError(envelope.ErrModuleCatalogUnavailable,
		fmt.Sprintf("This manifest holds apps or packages from another system, and the module catalog that places them on %s is not available.", goos)).
		WithRemediation("Download the release archive for your system (the .tar.gz asset, not the bare binary), unpack it, and run endstate from the unpacked folder or set ENDSTATE_ROOT to it. The archive carries the catalog next to the binary.")
}

// placeOnHost resolves mf.Apps for the host OS through the catalogue and
// replaces them with the apps the host acts on. A nil catalogue maps nothing,
// so apps without a host ref are reported skipped rather than dropped.
// includeInventory adds the source inventory's mapped packages; a subset run
// (--only) leaves it out, since its ids name manifest apps only.
func placeOnHost(mf *manifest.Manifest, catalog map[string]*modules.Module, includeInventory bool, choices string, preview bool) (*hostPlacement, *envelope.Error) {
	goos := placementGOOS()
	if goos == "" || (choices == "" && !needsHostResolution(mf, goos, includeInventory)) {
		return nil, nil
	}
	if len(catalog) == 0 && holdsForeignPackages(mf, goos, includeInventory) {
		// Without the catalogue every app from another system would read as
		// unsupported, and a person would take a bare binary's empty plan for
		// the truth. Refuse, and say what is wrong with the catalogue.
		return nil, catalogUnavailableError(goos, resolveRepoRootFn())
	}
	var inventory map[string][]string
	if includeInventory {
		inventory = mf.SourceInventory
	}
	prefs, err := modules.LoadPreferences(resolveRepoRootFn(), goos, choices, catalog)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, err.Error())
	}
	if includeInventory {
		prefs.Sections = mf.SourceInventorySections
	}
	if goos == modules.PlatformLinux {
		prefs.Installed = func(app manifest.App) bool {
			// Without an answer from the distribution the person is asked.
			found, _, _ := distributionCopies([]manifest.App{app})
			return len(found) > 0
		}
	}
	resolved := modules.ResolveWithPreferences(catalog, mf.Apps, inventory, goos, prefs)
	if goos == "linux" {
		resolveNativeTargets(&resolved, preview)
	}
	mf.Apps = resolved.Apps
	// An app the person excluded takes its preferences with it; they are not a gap.
	excluded := map[string]bool{}
	for _, s := range resolved.Skipped {
		if s.Reason == modules.ReasonExcluded {
			excluded[s.AppID] = true
		}
	}
	if len(excluded) > 0 {
		kept := mf.Settings[:0:0]
		for _, s := range mf.Settings {
			if !excluded[s.AppID] {
				kept = append(kept, s)
			}
		}
		mf.Settings = kept
	}
	placement := &hostPlacement{goos: goos, mapped: map[string]modules.AppResolution{}, skipped: resolved.Skipped}
	if len(catalog) == 0 {
		// Without the catalogue every skip below reads as "unsupported"; say why.
		placement.warnings = append(placement.warnings, CommandWarning{
			Code:    WarningCatalogUnavailable,
			Message: fmt.Sprintf("the module catalog could not be loaded, so apps without a %s ref were not placed", goos),
		})
	}
	for _, r := range resolved.Mapped {
		placement.mapped[r.AppID] = r
	}
	if n := len(resolved.Dependencies); n > 0 {
		// Advisory only: nothing is missing, so this never makes an apply partial.
		placement.warnings = append(placement.warnings, CommandWarning{
			Code: WarningSourceInventoryDependency,
			Message: fmt.Sprintf("%d source inventory package(s) are libraries, fonts or debug files that other programs pull in, so Endstate does not install them by name (install the programs that need them, and add a font yourself if you miss one): %s",
				n, strings.Join(resolved.Dependencies, ", ")),
		})
	}
	if n := len(resolved.UnmappedInventory); n > 0 {
		placement.warnings = append(placement.warnings, CommandWarning{
			Code:    WarningSourceInventoryUnmapped,
			Message: fmt.Sprintf("%d source inventory package(s) have no install on %s: %s", n, goos, strings.Join(resolved.UnmappedInventory, ", ")),
		})
	}
	return placement, nil
}

// emit opens the command's first phase and reports each skipped app, and has
// each lossy app's later item events carry its module's note.
func (p *hostPlacement) emit(emitter *events.Emitter, phase string) {
	if p == nil {
		return
	}
	emitter.EmitPhase(phase)
	// Verify computes its final counts after placement and preference checks.
	if phase != "verify" {
		emitter.AddPhaseSkips(phase, len(p.skipped))
	}
	for _, r := range p.skipped {
		if phase == "verify" && missingNative(r) {
			emitter.EmitItem(r.AppID, modules.NativeDriver, "failed", "missing", "The native package is not installed.", r.Name)
		} else {
			emitter.EmitItem(r.AppID, catalogDriverName, driver.StatusSkipped, r.Reason, p.skipMessage(r), r.Name)
		}
	}
	notes := map[string]string{}
	for _, r := range p.mapped {
		if r.Class == modules.ClassLossy && r.Note != "" {
			// Lane item events are keyed by the host ref. Resolution always
			// gives a mapped app one, so brewEventID's app-ID fallback never
			// applies to it and its filtered and missing events carry the note.
			notes[r.Ref] = "lossy on " + p.goos + ": " + r.Note
		}
	}
	if len(notes) > 0 {
		emitter.SetItemNotes(notes)
	}
}

func missingNative(s modules.AppResolution) bool {
	return s.Native != nil && (s.Native.Status == "available" || s.Native.Status == "missing" || s.Native.Status == "ambiguous")
}

func (p *hostPlacement) skipMessage(r modules.AppResolution) string {
	var message string
	switch r.Reason {
	case "native_metadata_missing":
		message = "No matching native package for this distribution and architecture"
	case "native_preview_required":
		message = "Use native --ref " + r.Ref + " --dry-run to check the separate administrator transaction"
	case "native_approval_unavailable":
		message = "Cannot commit the exact package preview; nothing changed. Preview again with native --ref " + r.Ref + " --dry-run"
	case "native_missing":
		message = "No matching package in the configured repositories"
	case "native_ambiguous":
		message = "Several repository packages match this target"
	case "native_unknown":
		message = "PackageKit could not establish the package state"
	case modules.ReasonExcluded:
		message = "Excluded by the destination profile"
	case modules.ReasonConflictingChoices:
		message = "The destination profile gives different choices for this app's package identities"
	case modules.ReasonUnknownChoice:
		message = "The selected alternative is unavailable for this source"
	case modules.ReasonNeedsUnfree:
		message = "This package needs separate nonfree software consent"
	case modules.ReasonNeedsConsent:
		message = "This mapping needs approval in the destination profile"
	case modules.ReasonNoPackageIdentity:
		message = "No package identity to map onto " + p.goos
	case modules.ReasonConflictingInstallClaim:
		message = "Catalogue modules disagree on the " + p.goos + " install"
	case modules.ReasonAmbiguousInstall:
		message = "The catalogue lists several " + p.goos + " packages and names none to install"
	case modules.ReasonDuplicatePackage:
		message = "Already planned under another app"
	default:
		message = "No " + p.goos + " install in the catalogue"
	}
	if r.ModuleID != "" {
		message += " (module " + r.ModuleID + ")"
	}
	if r.Note != "" {
		message += ": " + r.Note
	}
	return message
}

// decorate adds the placement to a command result: the mapping on each mapped
// app, a skipped item for each unplaced app, and the warnings.
func (p *hostPlacement) decorate(result interface{}) {
	if p == nil {
		return
	}
	mapping := func(id string) *PlatformMapping {
		if r, ok := p.mapped[id]; ok {
			return r.Mapping()
		}
		return nil
	}
	switch r := result.(type) {
	case *ApplyResult:
		for i := range r.Actions {
			r.Actions[i].Mapping = mapping(r.Actions[i].ID)
		}
		for _, s := range p.skipped {
			r.Actions = append(r.Actions, ApplyAction{
				ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, Name: s.Name,
				Status: driver.StatusSkipped, Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
		r.Summary.Total += len(p.skipped)
		r.Summary.Skipped += len(p.skipped)
		r.Warnings = append(r.Warnings, p.warnings...)
	case *VerifyResult:
		for i := range r.Results {
			r.Results[i].Mapping = mapping(r.Results[i].ID)
		}
		for _, s := range p.skipped {
			r.Summary.Total++
			if missingNative(s) {
				r.Results = append(r.Results, VerifyItem{Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: modules.NativeDriver, Name: s.Name, Ref: s.Native.Package, Status: "fail", Reason: "missing", Message: "The native package is not installed."})
				r.Summary.Fail++

				continue
			}
			r.Summary.Skipped++
			r.Results = append(r.Results, VerifyItem{
				Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, Name: s.Name,
				Status: driver.StatusSkipped, Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
		r.Warnings = append(r.Warnings, p.warnings...)
	case *PlanResult:
		for i := range r.Actions {
			r.Actions[i].Mapping = mapping(r.Actions[i].ID)
		}
		for _, s := range p.skipped {
			r.Actions = append(r.Actions, planner.PlanAction{
				Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, DisplayName: s.Name,
				CurrentStatus: driver.StatusSkipped, PlannedAction: "skip", Message: p.skipMessage(s),
			})
		}
		r.Plan.Total += len(p.skipped)
		r.Plan.Skipped += len(p.skipped)
		r.Warnings = append(r.Warnings, p.warnings...)
	}
}

// needsHostConfigProjection reports whether the manifest's config entries
// must be projected for a non-Windows host.
func needsHostConfigProjection(mf *manifest.Manifest) bool {
	goos := placementGOOS()
	return mf.DroppedConfig || goos != "" && goos != modules.PlatformWindows && len(mf.Restore)+len(mf.Verify) > 0
}

// projectHostConfig rewrites the manifest's config entries for the host OS
// and returns a warning for what it could not carry.
func projectHostConfig(mf *manifest.Manifest, catalog map[string]*modules.Module) []CommandWarning {
	if mf.DroppedConfig {
		return []CommandWarning{{Code: WarningConfigNotCarried, Message: "Local configuration and checks not carried to this system."}}
	}
	report := bundle.ProjectConfigForHost(mf, catalog, placementGOOS())
	restoreToInstalledCopy(mf, catalog, report.Replaced)
	var warnings []CommandWarning
	if len(report.NotCarried) > 0 {
		warnings = append(warnings, CommandWarning{
			Code: WarningConfigNotCarried,
			Message: fmt.Sprintf("Settings of %s have no restore entries for %s and are not restored",
				strings.Join(report.NotCarried, ", "), placementGOOS()),
		})
	}
	if report.DroppedEntries > 0 {
		warnings = append(warnings, CommandWarning{
			Code:    WarningConfigNotCarried,
			Message: fmt.Sprintf("%d config entries name a Windows path and are skipped on %s", report.DroppedEntries, placementGOOS()),
		})
	}
	return warnings
}

// restoreToInstalledCopy points the restore and verify entries that a module
// wrote for its Flatpak at the person's configuration directory when only the
// distribution's package of the app is installed. That copy reads no Flatpak's
// files, and apply installs no Flatpak beside it.
func restoreToInstalledCopy(mf *manifest.Manifest, catalog map[string]*modules.Module, replaced []string) {
	if placementGOOS() != modules.PlatformLinux {
		return
	}
	var apps []manifest.App
	for _, id := range replaced {
		if p := catalog[id].PlatformFor(modules.PlatformLinux); p != nil && p.Install != nil && p.Install.Driver == "flatpak" && len(p.Equivalents) > 0 {
			apps = append(apps, manifest.App{ID: id, Driver: p.Install.Driver, Refs: map[string]string{modules.PlatformLinux: p.Install.Ref}, Equivalents: p.Equivalents})
		}
	}
	if len(apps) == 0 {
		return
	}
	// The run's own host check reports what it could not query.
	flatpak, _ := newFlatpakDriverFn()
	provided, _, _, _ := checkHostProvided(apps, nil, flatpak, nil)
	home, _ := os.UserHomeDir()
	for _, copied := range provided {
		if copied.app.Copy.Package == "" {
			continue
		}
		own := "~/.var/app/" + copied.app.Refs[modules.PlatformLinux] + "/"
		move := func(path *string) {
			if strings.HasPrefix(*path, own) {
				if personal, ok := portable.PersonalPath(home, strings.TrimPrefix(*path, "~/")); ok {
					*path = personal
				}
			}
		}
		for i := range mf.Restore {
			if mf.Restore[i].FromModule == copied.app.ID {
				move(&mf.Restore[i].Target)
			}
		}
		for i := range mf.Verify {
			move(&mf.Verify[i].Path)
		}
	}
}

// Placement needs source identities on every platform. Only the projected
// host catalog may authorize executable config modules.
var loadPlacementCatalogFn = modules.GetCatalog

func hostCatalog(loaded map[string]*modules.Module, repoRoot string) map[string]*modules.Module {
	if loaded != nil || repoRoot == "" {
		return loaded
	}
	if catalog, err := loadPlacementCatalogFn(repoRoot); err == nil {
		return catalog
	}
	return nil
}

// Cross-system transfers use the source package identity and local catalogue.
// Rebuilding an allowlist keeps future machine-local fields out of this path.
func projectTransfer(m *manifest.Manifest, host string) {
	if host == "" || m.CaptureOS == "" || host == m.CaptureOS {
		return
	}
	out := manifest.Manifest{Version: m.Version, Name: m.Name, CaptureOS: m.CaptureOS, Captured: m.Captured, Settings: m.Settings, SourceInventory: m.SourceInventory, SourceInventorySections: m.SourceInventorySections, AdditiveOnly: true}
	out.DroppedConfig = m.HomeManager != nil || len(m.Restore)+len(m.Verify)+len(m.ConfigModules)+len(m.ConfigCaptures)+len(m.LegacyConfigLanes) > 0
	for _, a := range m.Apps {
		out.Apps = append(out.Apps, manifest.App{ID: a.ID, DisplayName: a.DisplayName, Driver: a.Driver, Refs: map[string]string{m.CaptureOS: a.Refs[m.CaptureOS]}})
	}
	*m = out
}

func selectedSettings(apps []manifest.App, settings []manifest.PortableSetting) []manifest.PortableSetting {
	ids := make(map[string]bool, len(apps))
	for _, a := range apps {
		ids[a.ID] = true
	}
	var selected []manifest.PortableSetting
	for _, s := range settings {
		if ids[s.AppID] {
			selected = append(selected, s)
		}
	}
	return selected
}
