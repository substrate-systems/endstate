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
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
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
	WarningRestoreWithoutModule       = "restore_without_module"
	WarningCatalogUnavailable         = "module_catalog_unavailable"
	WarningAppFactsUnreadable         = "app_facts_unreadable"
	WarningRestoreFilterUnknownModule = "restore_filter_unknown_module"
	WarningRestoreEntriesNotSelected  = "restore_entries_not_selected"
	WarningHomeSecretsNotPlaced       = "home_manager_secrets_not_placed"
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
	excluded []manifest.App // that the choices skip
	warnings []CommandWarning
	// leftOut holds the modules of the apps that the choices excluded.
	leftOut map[string]bool
	// unmapped and dependencies are the source inventory packages without a row.
	unmapped, dependencies []string
	// nativeRefs are the catalogue refs that the administrator installs in one transaction.
	nativeRefs []string
	// nativeStep says how, with the line to type. Each of their rows has it.
	nativeStep string
}

func (p *hostPlacement) leftOutModules() map[string]bool {
	if p == nil {
		return nil
	}
	return p.leftOut
}

// needsHostResolution reports whether any app lacks a ref for goos, or the
// manifest carries a source inventory, so the catalogue must be consulted.
func needsHostResolution(mf *manifest.Manifest, goos string) bool {
	if goos == "" {
		return false
	}
	if len(mf.SourceInventory) > 0 {
		return true
	}
	for _, app := range mf.Apps {
		if app.Manual == nil && strings.TrimSpace(app.Refs[goos]) == "" {
			return true
		}
	}
	return false
}

// placementCatalogOf reads the catalogue that a run with these choices needs to place
// mf on goos, or nothing when the file says it all.
func placementCatalogOf(mf *manifest.Manifest, choices, repoRoot, goos string) map[string]*modules.Module {
	if choices == "" && len(mf.Settings) == 0 && !needsHostConfigProjection(mf) && !needsHostResolution(mf, goos) {
		return nil
	}
	return hostCatalog(nil, repoRoot)
}

// addModuleRows gives mf an app for each of its configuration modules that is known by
// a folder instead of a package and that no app of mf certainly uses, and returns the
// modules of goos. Every command that lists the rows of a file or takes their IDs calls
// it before it reads --only, so an ID that one command shows is an ID for all of them.
// read is a catalogue of goos that the run has read before, placement the one from
// placementCatalogOf; both can be nil.
func addModuleRows(mf *manifest.Manifest, placement, read map[string]*modules.Module, repoRoot, goos string) map[string]*modules.Module {
	catalog := read
	switch {
	case len(catalog) > 0:
	case placement != nil:
		catalog = modules.FilterCatalogForPlatform(placement, goos)
	case repoRoot != "":
		if loaded, err := loadModuleCatalogFn(repoRoot); err == nil && len(loaded) > 0 {
			catalog = loaded
		}
	}
	if len(mf.ConfigModules) == 0 {
		return catalog
	}
	owned, there := modulesOfRows(mf, catalog, nil), *mf
	there.ConfigModules = slices.DeleteFunc(slices.Clone(mf.ConfigModules), func(id string) bool { return len(owned[id]) != 0 })
	modules.SynthesizeAppsFromModules(&there, catalog)
	mf.Apps = there.Apps
	return catalog
}

// holdsForeignPackages reports whether the manifest names packages that only
// the module catalogue can place on goos: an app with a ref for another OS and
// none for goos, or a source inventory that is all the manifest has to act on.
// An app with no ref at all (one found only in the uninstall list) is no such
// package; it stays a visible skip. An inventory beside apps that already carry
// a ref for goos is extra: those apps still install without the catalogue.
func holdsForeignPackages(mf *manifest.Manifest, goos string) bool {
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
	return len(mf.SourceInventory) > 0 && !hostApps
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
func placeOnHost(mf *manifest.Manifest, catalog map[string]*modules.Module, choices string, preview bool) (*hostPlacement, *envelope.Error) {
	return placeOn(placementGOOS(), true, mf, catalog, choices, preview)
}

// hostPreferences reads the choices and what the catalogue says about apps, for
// placing mf on goos. ask is that of placeOn.
func hostPreferences(mf *manifest.Manifest, goos string, ask bool, catalog map[string]*modules.Module, choices string, warn func(CommandWarning)) (modules.Preferences, *envelope.Error) {
	prefs, err := modules.LoadPreferences(resolveRepoRootFn(), goos, choices, catalog)
	if err != nil {
		return prefs, envelope.NewError(envelope.ErrManifestValidationError, err.Error())
	}
	prefs.Sections = mf.SourceInventorySections
	if ask && goos == modules.PlatformLinux {
		prefs.Installed = func(app manifest.App) bool {
			// Without an answer from the distribution the person is asked.
			found, _, err := distributionCopies([]manifest.App{app})
			if len(found) == 0 && err != nil {
				warn(packageQueryWarning(err, missingAsAbsent))
			}
			return len(found) > 0
		}
	}
	return prefs, nil
}

// placeOn is placeOnHost for the system goos. Without ask it queries nothing of
// this computer: no app is there, and every native package needs its own step.
func placeOn(goos string, ask bool, mf *manifest.Manifest, catalog map[string]*modules.Module, choices string, preview bool) (*hostPlacement, *envelope.Error) {
	if goos == "" || (choices == "" && !needsHostResolution(mf, goos)) {
		return nil, nil
	}
	if len(catalog) == 0 && holdsForeignPackages(mf, goos) {
		// Without the catalogue every app from another system would read as
		// unsupported, and a person would take a bare binary's empty plan for
		// the truth. Refuse, and say what is wrong with the catalogue.
		return nil, catalogUnavailableError(goos, resolveRepoRootFn())
	}
	placement := &hostPlacement{goos: goos, mapped: map[string]modules.AppResolution{}}
	prefs, err := hostPreferences(mf, goos, ask, catalog, choices, func(w CommandWarning) { placement.warnings = append(placement.warnings, w) })
	if err != nil {
		return nil, err
	}
	if len(prefs.FactsProblems) > 0 {
		placement.warnings = append(placement.warnings, CommandWarning{Code: WarningAppFactsUnreadable,
			Message: "Endstate leaves out what it cannot read in catalog/app-facts.json. The plan and what installs stay the same: " + strings.Join(prefs.FactsProblems, "; ")})
	}
	resolved := modules.ResolveWithPreferences(catalog, mf.Apps, mf.SourceInventory, goos, prefs)
	if !ask {
		skipNativeTargets(&resolved)
	} else if goos == "linux" {
		if err := resolveNativeTargets(&resolved, preview); err != nil {
			placement.warnings = append(placement.warnings, packageQueryWarning(err, "Endstate installs none of the native packages that the distribution did not report."))
		}
	}
	placement.skipped, placement.leftOut = resolved.Skipped, resolved.LeftOut
	placement.planNativeStep(ask, catalog, prefs)
	placement.unmapped, placement.dependencies = resolved.UnmappedInventory, resolved.Dependencies
	// An app the person excluded takes its preferences with it; they are not a gap.
	excluded := map[string]bool{}
	for _, s := range resolved.Skipped {
		if s.Reason == modules.ReasonExcluded {
			excluded[s.AppID] = true
		}
	}
	if len(excluded) > 0 {
		for _, app := range mf.Apps {
			if excluded[app.ID] {
				placement.excluded = append(placement.excluded, app)
			}
		}
		kept := mf.Settings[:0:0]
		for _, s := range mf.Settings {
			if !excluded[s.AppID] {
				kept = append(kept, s)
			}
		}
		mf.Settings = kept
	}
	mf.Apps = resolved.Apps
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
	if r.Reason == "native_preview_required" {
		// The line to type comes last, so nothing after it can end up in a copy.
		if r.Note != "" {
			return strings.TrimSuffix(r.Note, ".") + ". " + p.nativeMessage(r)
		}
		return p.nativeMessage(r)
	}
	var message string
	switch r.Reason {
	case "native_metadata_missing":
		message = "No matching native package for this distribution and architecture"
	case "native_approval_unavailable":
		message = "Endstate does not install system packages with the package manager of this distribution. Install " + strings.Join(r.Native.Names(), ", ") + " with it yourself"
	case "native_missing":
		message = "No matching package in the configured repositories"
	case "native_ambiguous":
		message = "Several repository packages match this target"
	case "native_unknown":
		message = "PackageKit could not establish the package state. If it is missing, install " + strings.Join(r.Native.Names(), ", ") + " with the package manager of the distribution"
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
		message = "Shares one package with another app"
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
	appendCommandWarnings(result, p.warnings)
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
	case *PlanResult:
		r.Unmapped, r.Dependencies = p.unmapped, p.dependencies
		for i := range r.Actions {
			r.Actions[i].Mapping = mapping(r.Actions[i].ID)
		}
		for _, s := range p.skipped {
			r.Actions = append(r.Actions, planner.PlanAction{
				Type: "app", ID: s.AppID, Mapping: s.Mapping(), Driver: catalogDriverName, DisplayName: s.Name,
				CurrentStatus: driver.StatusSkipped, PlannedAction: "skip", Reason: s.Reason, Message: p.skipMessage(s),
			})
		}
		r.Plan.Total += len(p.skipped)
		r.Plan.Skipped += len(p.skipped)
	}
}

// needsHostConfigProjection reports whether the manifest's config entries
// must be projected for a non-Windows host.
func needsHostConfigProjection(mf *manifest.Manifest) bool {
	return needsConfigProjection(mf, placementGOOS())
}

func needsConfigProjection(mf *manifest.Manifest, goos string) bool {
	return mf.DroppedConfig || goos != "" && goos != modules.PlatformWindows && len(mf.Restore)+len(mf.Verify) > 0
}

// projectHostConfig rewrites the manifest's config entries for the host OS
// and returns a warning for what it could not carry.
func projectHostConfig(mf *manifest.Manifest, catalog map[string]*modules.Module) []CommandWarning {
	return projectConfig(mf, catalog, placementGOOS())
}

// notCarriedOn returns the warnings of projectConfig for a file that says no system,
// and leaves mf as it is.
func notCarriedOn(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []CommandWarning {
	if mf.CaptureOS != "" || !needsConfigProjection(mf, goos) {
		return nil
	}
	host := *mf
	return projectConfig(&host, catalog, goos)
}

func projectConfig(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []CommandWarning {
	if mf.DroppedConfig {
		return []CommandWarning{{Code: WarningConfigNotCarried, Message: "Local configuration and checks not carried to this system."}}
	}
	report := bundle.ProjectConfigForHost(mf, catalog, goos)
	acts := restoreEntryCounts(mf.Restore, catalog)
	for _, entry := range report.Unnamed {
		if id := resolveRestoreEntryModule(entry, catalog); id != "" && acts[id] == 0 && !slices.Contains(report.NotCarried, id) {
			report.NotCarried = append(report.NotCarried, id)
		}
	}
	mf.DroppedModules = report.NotCarried
	var warnings []CommandWarning
	if len(report.NotCarried) > 0 {
		warnings = append(warnings, CommandWarning{
			Code: WarningConfigNotCarried,
			Message: fmt.Sprintf("Settings of %s have no restore entries for %s and are not restored",
				strings.Join(report.NotCarried, ", "), goos),
		})
	}
	if report.DroppedEntries > 0 {
		warnings = append(warnings, CommandWarning{
			Code:    WarningConfigNotCarried,
			Message: fmt.Sprintf("%d config entries name a Windows path and are skipped on %s", report.DroppedEntries, goos),
		})
	}
	return warnings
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
	out.DroppedModules, out.Hash = modulesWithFiles(m), m.Hash
	for _, a := range m.Apps {
		out.Apps = append(out.Apps, manifest.App{ID: a.ID, DisplayName: a.DisplayName, Driver: a.Driver, Refs: map[string]string{m.CaptureOS: a.Refs[m.CaptureOS]}})
	}
	*m = out
}
