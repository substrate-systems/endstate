// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// listGenerationsFn reads the provisioning generations (newest-first). It
// defaults to provision.List and is replaced in tests to make home-manager
// flake recovery hermetic.
var listGenerationsFn = provision.List

// captureGOOSFn reports the host OS for the capture lane. It defaults to
// runtime.GOOS and is replaced in tests so the brew capture lane (darwin-only)
// can be exercised on any host.
var captureGOOSFn = func() string { return runtime.GOOS }

// brewEnumerator is the capture-lane capability the brew driver implements
// (EnumerateInstalled). The realizer capture path type-asserts the resolved
// brew driver to this interface; a driver that does not implement it (or an
// unavailable brew) yields no brew apps.
type brewEnumerator interface {
	EnumerateInstalled() ([]driver.InstalledPackage, error)
}

type realizerCaptureSelection struct {
	nix      bool
	brew     bool
	flatpak  bool
	explicit bool
	// inventory reads the distribution manager's manual installs (Linux).
	// It is not a driver, so only the default selection includes it.
	inventory bool
}

func resolveRealizerCaptureSelection(flags CaptureFlags, goos string) (realizerCaptureSelection, *envelope.Error) {
	if len(flags.Drivers) == 0 {
		linux := goos == "linux"
		return realizerCaptureSelection{nix: true, brew: goos == "darwin", flatpak: linux, inventory: linux}, nil
	}

	supported := make(map[string]bool)
	for _, name := range platformBackendsFor(goos).SupportedNames() {
		supported[name] = true
	}
	selection := realizerCaptureSelection{explicit: true}
	for _, requested := range flags.Drivers {
		name := strings.ToLower(strings.TrimSpace(requested))
		if name == "" {
			return realizerCaptureSelection{}, envelope.NewError(
				envelope.ErrCaptureFailed,
				"Capture driver name must not be empty.",
			)
		}
		if !supported[name] {
			return realizerCaptureSelection{}, envelope.NewError(
				envelope.ErrCaptureFailed,
				fmt.Sprintf("Capture driver %s is not supported on %s.", name, goos),
			)
		}
		switch name {
		case "nix":
			selection.nix = true
		case "brew":
			selection.brew = true
		case "flatpak":
			selection.flatpak = true
		}
	}
	return selection, nil
}

// readRealizerApps reads the package set of a realizer backend (Nix on linux/darwin)
// via Current(), and the lanes beside it that selection names.
func readRealizerApps(flags *CaptureFlags, r realizer.Realizer, emitter *events.Emitter, selection realizerCaptureSelection) (*installedReading, *envelope.Error) {
	driverName := platformBackendsFor(captureGOOSFn()).RealizerName()
	if driverName == "" {
		driverName = "nix"
	}
	if r != nil {
		driverName = r.Name()
	}

	// --- 2. Read the installed set ---
	emitter.EmitProgress("capture", "inventory")
	var sourceWarnings []CommandWarning
	// Homebrew answers while Nix works. What its answer means is decided below, after the one of Nix.
	all, stop := context.WithCancel(flags.run())
	var beside sync.WaitGroup
	defer beside.Wait()
	defer stop()
	var brewErr error
	var listBrew func() ([]driver.InstalledPackage, error) // nil when brew cannot list its packages
	var listCasks func() (*caskmatch.List, error)
	// A file without the paths of this computer has no room for an app that only its path proves.
	macApps := selection.brew && !selection.explicit && captureGOOSFn() == "darwin" && currentValidationMode == nil && !flags.Sanitize && !flags.Portable
	if selection.brew && captureGOOSFn() == "darwin" {
		var d driver.Driver
		d, brewErr = newBrewDriverFn()
		if be, ok := d.(brewEnumerator); ok && brewErr == nil {
			listBrew = sync.OnceValues(func() ([]driver.InstalledPackage, error) {
				ctx, cancel := context.WithTimeout(all, sourceTimeout)
				defer cancel()
				return driver.EnumerateInstalled(ctx, be)
			})
			if currentValidationMode == nil {
				beside.Go(func() { _, _ = listBrew() })
			}
		}
		if lister, ok := d.(caskLister); ok && brewErr == nil && macApps {
			listCasks = sync.OnceValues(func() (*caskmatch.List, error) {
				ctx, cancel := context.WithTimeout(all, sourceTimeout)
				defer cancel()
				return lister.InstalledCasks(ctx)
			})
			beside.Go(func() { _, _ = listCasks() })
		}
	}
	cur := realizer.Set{Elements: map[string]realizer.Element{}}
	if selection.nix {
		if r == nil {
			return nil, envelope.NewError(envelope.ErrCaptureFailed, "Explicit capture driver nix is unavailable.")
		}
		var cerr error
		ctx, cancel := flags.sourceContext()
		cur, cerr = realizer.Current(ctx, r)
		cancel()
		if _, discovered := flags.sources["nix"]; !discovered {
			flags.answered("nix", cerr)
		}
		if rerr, ok := cerr.(*realizer.Error); flags.looking && cerr != nil {
			cur.Elements = nil
			flags.sources.note("nix", discovery.SourceFailed)
			if ok && nixAbsent(rerr) {
				flags.sources.note("nix", discovery.SourceNotAvailable)
			}
		} else if cerr != nil {
			if ok && isSystemic(rerr.Code) {
				// Other sources can still answer, so a Nix that is not here is
				// reported unavailable. Any other systemic failure stays
				// fatal: a silent empty Nix set could later prune the managed profile.
				if !nixAbsent(rerr) || selection.explicit {
					return nil, realizerEnvelopeError(rerr)
				}
				flags.sources.note("nix", discovery.SourceNotAvailable)
				sourceWarnings = append(sourceWarnings, captureSourceUnavailable("nix", "Nix is not installed, so no Nix packages were captured."))
			} else {
				return nil, envelope.NewError(envelope.ErrCaptureFailed, "Cannot read the managed package profile.")
			}
		}
	}

	// --- 3. Convert the set to captured apps (deterministic order) ---
	names := make([]string, 0, len(cur.Elements))
	for name := range cur.Elements {
		names = append(names, name)
	}
	sort.Strings(names)

	goos := captureGOOSFn()
	captured := make([]capturedApp, 0, len(names))
	var provenanceWarnings []CommandWarning
	var unsaved []place
	for _, name := range names {
		el := cur.Elements[name]
		ref := el.Name // Legacy profiles retain their existing compatibility path.
		id := name
		if el.ID != "" {
			id = el.ID
			ref = realizer.PortableRef(el.Resolution)
		} else if strings.HasPrefix(el.URL, "path:/nix/store/") || strings.HasPrefix(el.OriginalURL, "path:/nix/store/") {
			ref = ""
		}
		if addresses.HoldsLogin(ref) {
			ref = ""
		}
		if ref == "" {
			provenanceWarnings = append(provenanceWarnings, withoutPortableSource(id))
			unsaved = append(unsaved, place{driverName, id}, place{driverName, nixPackage(id)})
			continue
		}
		ver := el.ObservedVersion
		if ver == "" {
			_, ver = nix.ElementPackage(el)
		}
		app := capturedApp{
			ID:               id,
			Refs:             map[string]string{goos: ref},
			Name:             id, // the element name of an owned app is p0, p1 and so on
			Installed:        true,
			InstalledVersion: ver,
			Backend:          driverName,
			Equivalents:      flags.linuxEquivalents[id],
			storePaths:       el.StorePaths,
		}
		app.saw(ver, driverName)
		if found, ok := flags.linuxSeen[id]; ok {
			app.saw(found.Version, found.Source)
			app.seenRef = found.Ref
		}
		backend := driverName
		if flatpakRef := flags.linuxFlatpakRefs[id]; flatpakRef != "" {
			ref, backend = flatpakRef, "flatpak"
			app.Refs, app.Driver, app.Backend = map[string]string{goos: ref}, backend, backend
		}
		captured = append(captured, app)
		emitDetected(emitter, app, ref, backend, id)
	}

	// --- 3b. Brew capture lane (darwin-only) ---
	// Enumerate installed brew formulae + casks and emit them as driver:"brew"
	// apps (casks as cask: refs under the darwin key). Package identity never
	// crosses manager boundaries; colliding manifest IDs get stable suffixes. The brew
	// driver is resolved additively; a non-darwin host or an unavailable/non-
	// enumerating brew yields no brew apps (the realizer set stands unchanged).
	var dependencies []driver.InstalledPackage
	var withoutTap []string
	if selection.brew && captureGOOSFn() == "darwin" {
		if brewErr == nil {
			if listBrew != nil {
				brewApps, eerr := listBrew()
				flags.answered("brew", eerr)
				if errors.Is(eerr, brew.ErrListIncomplete) {
					eerr = nil // the save takes the packages that brew did name
				}
				if eerr == nil {
					usedIDs := make(map[string]bool, len(captured)+len(brewApps))
					for _, app := range captured {
						usedIDs[strings.ToLower(app.ID)] = true
					}
					for _, ba := range brewApps {
						name := ba.DisplayName
						if name == "" {
							name = strings.TrimPrefix(ba.Ref, "cask:")
						}
						if ba.Dependency {
							dependencies = append(dependencies, ba)
							continue
						}
						id := deterministicCaptureID(name, "brew", usedIDs)
						if short := nameOfTap(ba.Ref); short != "" {
							name = short
							if isCaskRef(ba.Ref) && listCasks != nil {
								if casks, err := listCasks(); err == nil { // the reading of the apps below needs it too
									name = cmp.Or(plainLine(casks.Name(short)), short)
								}
							}
						}
						app := capturedApp{
							ID:               id,
							Refs:             map[string]string{"darwin": ba.Ref},
							Driver:           "brew",
							Name:             name,
							Installed:        true,
							InstalledVersion: ba.Version,
							Backend:          "brew",
							bareRef:          bareCaskRef(ba.Ref),
							formerRefs:       ba.FormerRefs,
							tapUnknown:       ba.TapUnknown,
						}
						app.saw(ba.Version, "brew")
						captured = append(captured, app)
						if ba.TapUnknown {
							withoutTap = append(withoutTap, app.shown())
						}
					}
					tellTapsApart(captured, func(capturedApp) bool { return true })
					for _, app := range captured {
						if app.Driver == "brew" {
							emitDetected(emitter, app, app.Refs["darwin"], "brew", app.shown())
						}
					}
				}
				if eerr != nil && selection.explicit {
					return nil, envelope.NewError(
						envelope.ErrCaptureFailed,
						fmt.Sprintf("Failed to enumerate installed packages with brew: %v", eerr),
					)
				}
				// An enumeration error is best-effort: brew capture is skipped, the
				// realizer-captured set stands (package capture is unaffected).
			} else if selection.explicit {
				return nil, envelope.NewError(envelope.ErrCaptureFailed, "Explicit capture driver brew does not support installed-package enumeration.")
			}
		} else if selection.explicit {
			return nil, envelope.NewError(
				envelope.ErrCaptureFailed,
				fmt.Sprintf("Explicit capture driver brew is unavailable: %v", brewErr),
			)
		}
	}

	// The apps in the folders of a Mac that neither of them brings.
	var unreadMacApps []place
	var casks []string
	mac := newMacLook()
	if macApps {
		if listCasks != nil {
			mac.casks = listCasks
		}
		first := len(captured)
		var err error
		captured, unreadMacApps, casks, err = readMacApps(mac, captured)
		flags.answered("other", err)
		for _, app := range captured[first:] {
			emitDetected(emitter, app, app.ID, "other", app.Name)
		}
	}

	// --- 3c. Flatpak capture lane (Linux-only) ---
	copies, unread := installedCopies{listing: flags.linuxFlatpakListing}, []place(nil)
	if copies.listing == discovery.SourceNotAvailable {
		copies.listing = discovery.SourceSucceeded // no Flatpak, so no Flatpak apps
	}
	if selection.flatpak && captureGOOSFn() == "linux" {
		flatpakApps, installed, damaged, warning, ferr := captureFlatpakApps(*flags, captured, selection.explicit)
		if ferr != nil {
			return nil, ferr
		}
		copies.flatpaks, copies.listing = installed, discovery.SourceSucceeded
		if warning != nil {
			copies.listing = discovery.SourceFailed
			flags.sources.note("flatpak", copies.listing)
		}
		captured, unread = append(captured, flatpakApps...), damaged
		for _, app := range flatpakApps {
			emitDetected(emitter, app, app.Refs["linux"], "flatpak", app.Name)
		}
		if warning != nil {
			sourceWarnings = append(sourceWarnings, *warning)
		}
	}

	// --- 3d. Distribution inventory (Linux-only, never apps) ---
	var sourceInventory map[string][]string
	var inventorySections map[string]map[string]string
	inventoryRead := false
	if flags.linuxInventory != nil && flags.Only == "" && !flags.Share {
		inventoryRead = true
		sourceInventory = make(map[string][]string)
		for manager, names := range flags.linuxInventory {
			if len(names) > 0 {
				sourceInventory[manager] = names
				if sections := flags.linuxSections[manager]; len(sections) > 0 {
					if inventorySections == nil {
						inventorySections = make(map[string]map[string]string)
					}
					inventorySections[manager] = sections
				}
			}
		}
	} else if selection.inventory && captureGOOSFn() == "linux" && strings.TrimSpace(flags.Only) == "" && !flags.Share {
		var warning *CommandWarning
		sourceInventory, warning = captureDistroInventory()
		if warning != nil {
			sourceWarnings = append(sourceWarnings, *warning)
		}
		inventoryRead = warning == nil
	}
	return &installedReading{
		apps: captured, warnings: sourceWarnings, copies: copies,
		realizer: r, backend: driverName, selection: selection, provenance: provenanceWarnings, silent: unreadableCasks(casks, withoutTap), mac: mac,
		inventory: sourceInventory, sections: inventorySections, inventoryRead: inventoryRead,
		dependencies: dependencies, unread: append(unread, unreadMacApps...), unsaved: unsaved,
	}, nil
}

// captureRealizerApps saves what a realizer host has. It emits each element
// as a manifest app keyed by the host OS, using the same manifest shape, output-
// path resolution, and write/verify invariants as the winget path.
//
// The config modules are those with a declaration for the host: their own, or the files that a
// version 1 module names a place for (modules.Module.SavedOn). The emitted ref is the
// element's bare attr (its Name) — NOT its AttrPath — so apply's
// ResolveInstallable expands it against the pin and the manifest stays portable
// across realizer hosts (no system tuple baked in). A capture therefore
// round-trips: apply of the produced manifest re-installs the same set.
func captureRealizerApps(flags CaptureFlags, reading *installedReading, emitter *events.Emitter) (interface{}, *envelope.Error) {
	captured, copies := reading.apps, reading.copies
	r, driverName, selection := reading.realizer, reading.backend, reading.selection
	sourceWarnings, provenanceWarnings := reading.warnings, reading.provenance
	sourceInventory, inventorySections, inventoryRead := reading.inventory, reading.sections, reading.inventoryRead

	onComputer := asDetected(captured)
	// --- 4. If --update and --manifest: read the existing manifest ---
	earlier, update := &manifest.Manifest{}, (*saveUpdate)(nil)
	if flags.updates() {
		var updateErr *envelope.Error
		if update, updateErr = readSaveToUpdate(&flags, reading); updateErr != nil {
			return nil, updateErr
		}
		earlier = update.c.save
		captured, onComputer = update.detected, slices.Clone(update.detected)
		// A run that did not read the distribution manager (--only, --drivers
		// without it, or a failed read) keeps the inventory it would truncate.
		if !inventoryRead {
			sourceInventory = earlier.SourceInventory
			inventorySections = earlier.SourceInventorySections
		} else if flags.linuxInventory != nil {
			for manager, names := range earlier.SourceInventory {
				if _, read := flags.linuxInventory[manager]; !read || flags.sources[manager] == discovery.SourceFailed {
					sourceInventory, inventorySections = joinInventory(sourceInventory, inventorySections, manager, names, earlier.SourceInventorySections[manager])
				}
			}
		}
	}
	// Apply --only after BOTH lanes have contributed (realizer above, brew just
	// now) and before the --update merge, matching the Windows path: a selection
	// narrows what this run discovered, it never truncates an existing manifest.
	appSelection, selectedApps, onlyErr := validateCaptureOnlyWithSettings(
		flags.Only,
		captured,
		update.withTokens(flags.linuxSettingsApps),
		flags.linuxSettingsModules,
	)
	if onlyErr != nil {
		return nil, onlyErr
	}
	captured = selectedApps
	if update != nil {
		captured = update.join(selectedApps)
		tellTapsApart(captured, func(app capturedApp) bool { return !app.ofSave })
	}

	merged := captured
	captured, excludeErr := leaveOut(&flags, onComputer, merged, sourceInventory, earlier, update)
	if excludeErr != nil {
		return nil, excludeErr
	}
	flags.unread = reading.unreadBeside(merged, earlier)
	everything, found := slices.Concat(merged, update.beside()), onComputer
	if update != nil {
		var unsure []CommandWarning
		found, unsure = update.record(nil)
		sourceWarnings = append(sourceWarnings, unsure...)
	}
	if flags.Share {
		captured = forgetMacFolders(captured)
	}
	included := len(captured)
	looks := startLooks(flags, captured)
	defer looks.end()

	// --- 5. Sanitize / sort by id ---
	var outputApps interface{}
	if flags.Sanitize || flags.Portable {
		sorted := make([]cleanApp, len(captured))
		for i, app := range captured {
			sorted[i] = cleanApp{Equivalents: app.Equivalents, ID: app.ID, Refs: app.Refs, Driver: app.Driver, Version: app.Version}
		}
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
		outputApps = sorted
	} else {
		for _, apps := range [][]capturedApp{everything, captured} {
			sort.Slice(apps, func(i, j int) bool { return apps[i].ID < apps[j].ID })
		}
		if flags.Share {
			forgetSeen(captured)
		}
		outputApps = captured
	}

	// --- 6. Determine output path and manifest name ---
	outputPath := resolveOutputPath(flags)
	manifestName := "captured"
	if flags.Name != "" {
		manifestName = flags.Name
	} else if flags.Profile != "" {
		manifestName = flags.Profile
	}

	read, keep := update.toRead(everything)
	homeConfig, homeWarnings := captureHomeManager(&flags, r, keep != nil && !keep.leaveOut, earlier.HomeManager, appSelection)
	provenanceWarnings = append(provenanceWarnings, homeWarnings...)
	outManifest := captureManifestOutput{
		CaptureOS:               captureGOOSFn(),
		Version:                 1,
		Name:                    manifestName,
		Captured:                time.Now().UTC().Format(time.RFC3339),
		Apps:                    outputApps,
		HomeManager:             homeConfig,
		SourceInventory:         sourceInventory,
		SourceInventorySections: inventorySections,
		CaptureRecord:           captureRecord(flags, found, captured, earlier),
	}

	// An inventory-only manifest names no apps, so a converging apply must never read it as the whole desired set.
	outManifest.AdditiveOnly = flags.Portable || flags.incompleteInventory || slices.ContainsFunc(reading.unread, place.canBePackage) || flags.Only != "" || flags.exclusion.partial() || update.partial() || !selection.nix || len(sourceWarnings) > 0 || len(provenanceWarnings) > 0 || (len(captured) == 0 && hasInventoryPackages(sourceInventory))
	sourceWarnings = append(sourceWarnings, update.joined(captured, outManifest.LeftOut)...)
	sourceWarnings = append(sourceWarnings, capturePortable(flags, everything, &outManifest, earlier.Settings, copies)...)
	added, keepPlaces := captureAdditions(flags, appSelection, selectedApps, earlier, &outManifest)
	sourceWarnings = append(sourceWarnings, added...)
	if flags.Pin {
		sourceWarnings = append(sourceWarnings, CommandWarning{Code: "pin_not_supported", Message: "--pin holds no version here, because Nix, Homebrew and Flatpak cannot install an exact version. The save has the version of each app that it could read, as information only."})
	}
	flags.exclusion.settle(&outManifest)
	// --- 7. Write manifest as pretty-printed JSON (same as the winget path) ---
	data, marshalErr := jsontext.MarshalIndent(outManifest, "  ")
	if marshalErr != nil {
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			fmt.Sprintf("Failed to marshal manifest: %v", marshalErr),
		)
	}
	mustHold := flags.exclusion.active() && len(captured) == 0 && len(outManifest.Settings) == 0 && homeConfig == nil && !hasInventoryPackages(sourceInventory) && len(outManifest.Additions) == 0
	if mustHold && (flags.Sanitize || flags.Portable) {
		return nil, nothingLeft(flags)
	}
	manifestPath := outputPath
	var preparedCapture *captureConfigPreparation
	if !flags.Sanitize {
		absoluteOutput, err := filepath.Abs(outputPath)
		if err != nil {
			return nil, envelope.NewError(envelope.ErrManifestWriteFailed, "The capture output path could not be resolved.")
		}
		request := captureConfigFinalizeRequest{
			Flags: flags, ManifestPath: absoluteOutput, Apps: read, Keep: keep,
			Platform: captureGOOSFn(), Selection: appSelection, ValidationContext: currentValidationMode,
			Copies: &copies, Inventory: outManifest.SourceInventory, Home: homeConfig,
		}
		preparedCapture, err = prepareCaptureConfig(request)
		if err != nil {
			if selectionErr, ok := asCaptureSelectionError(err); ok {
				return nil, selectionErr
			}
			return nil, envelope.NewError(envelope.ErrCaptureFailed, fmt.Sprintf("Failed to plan capture bundle: %v", err))
		}
		preparedCapture.Warnings = notYetSaid(sourceWarnings, preparedCapture.Warnings)
		if err := preflightPreparedCaptureConfig(request, preparedCapture); err != nil {
			return nil, err
		}
	}
	// A capture that holds distribution packages is useful on its own: a move to
	// another Linux host installs each package through a catalogue equivalent.
	// A desktop setting is not, unless the person named it: every desktop has one, and
	// it can be the inherited default, so it would hide that nothing was found.
	plans := 0
	var incidental map[string]bool
	if preparedCapture != nil {
		plans, incidental = len(preparedCapture.Planning.GenerationPlans), incidentalDesktopModules(flags, preparedCapture.Planning.GenerationPlans)
	}
	useful := preparedCapture != nil && slices.ContainsFunc(preparedCapture.Planning.GenerationPlans, func(plan bundle.ConfigSetCapturePlan) bool { return !incidental[plan.Module.ID] })
	if flags.linuxDiscoveryCounts != nil && !flags.Update && len(captured) == 0 && len(flags.linuxConfigFiles) == 0 && !hasInventoryPackages(sourceInventory) && !useful && len(outManifest.Additions) == 0 {
		counts := *flags.linuxDiscoveryCounts
		message := fmt.Sprintf(
			"Linux discovery found no portable applications or capturable settings: %d discovered, %d unresolved, %d ignored.",
			counts.Discovered,
			counts.Unresolved,
			counts.Ignored,
		)
		if plans != 0 {
			message += " A desktop setting alone is no setup; name its module with --only to capture it."
		}
		if flags.exclusion.active() {
			return nil, nothingLeft(flags)
		}
		if flags.Only != "" && preparedCapture != nil {
			for _, diagnostic := range preparedCapture.Planning.PreplanningDiagnostics {
				message += fmt.Sprintf(" %s: %s.", diagnostic.ModuleID, strings.TrimSuffix(diagnostic.Detail, "."))
			}
		}
		if unread := unreadList(scanSources(reading, flags)); unread != "" {
			return nil, envelope.NewError(envelope.ErrCaptureFailed, message+" These sources of apps could not be read: "+unread+".").WithRemediation(unreadRemediation)
		}
		return nil, envelope.NewError(envelope.ErrCaptureFailed, message).WithRemediation("Install a supported application or keep a reviewed settings file, then run capture again. Review unresolved items for missing package mappings.")
	}
	if goos := captureGOOSFn(); goos == "darwin" && flags.sources["nix"] == discovery.SourceNotAvailable && !flags.Update && len(captured) == 0 && !useful && len(outManifest.Additions) == 0 {
		if flags.exclusion.active() {
			return nil, nothingLeft(flags)
		}
		failure := envelope.NewError(envelope.ErrCaptureFailed, "Nix is not installed, and Homebrew gives no package, so there is nothing to save.").
			WithRemediation("Install an app with Homebrew or Nix, then run capture again.")
		if unread := unreadList(scanSources(reading, flags)); unread != "" {
			failure = envelope.NewError(envelope.ErrCaptureFailed, "Nix is not installed, and these sources of apps could not be read: "+unread+".").WithRemediation(unreadRemediation)
		}
		return nil, failure
	}
	if dir := filepath.Dir(outputPath); dir != "" && dir != "." {
		if mkdirErr := os.MkdirAll(dir, 0755); mkdirErr != nil {
			return nil, envelope.NewError(
				envelope.ErrManifestWriteFailed,
				fmt.Sprintf("Failed to create output directory: %v", mkdirErr),
			).WithRemediation("Check directory permissions and ensure the path is writable.")
		}
	}
	if flags.Sanitize {
		emitter.EmitProgress("capture", "packaging")
	}
	if preparedCapture != nil {
		path, err := intermediateManifest(outputPath)
		if err != nil {
			return nil, err
		}
		manifestPath = path
		defer os.Remove(manifestPath)
		if currentValidationMode != nil {
			if err := preflightActiveValidationSandboxPaths(validationSandboxTarget("capture.intermediate", manifestPath)); err != nil {
				return nil, err
			}
		}
	}
	if writeErr := os.WriteFile(manifestPath, data, 0644); writeErr != nil {
		return nil, envelope.NewError(
			envelope.ErrManifestWriteFailed,
			fmt.Sprintf("Failed to write manifest file: %v", writeErr),
		).WithRemediation("Check directory permissions and ensure the path is writable.")
	}

	// --- 8. INV-CAPTURE-2: verify file exists and is non-empty ---
	if fileInfo, statErr := os.Stat(manifestPath); statErr != nil || fileInfo.Size() == 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestWriteFailed,
			"Manifest file is empty or does not exist after write.",
		).WithRemediation("Check disk space and directory permissions.")
	}

	absPath, absErr := filepath.Abs(manifestPath)
	if absErr != nil {
		absPath = manifestPath
	}

	// --- 9. Build appsIncluded (package-scoped; source is the backend name) ---
	appsIncluded := make([]CaptureApp, 0, len(captured))
	for _, ca := range captured {
		source := ca.Source
		if source == "" {
			source = ca.Backend
		}
		if source == "" {
			source = ca.Driver
		}
		if source == "" {
			source = driverName
		}
		// The realizer path's ref and manifest id coincide, but both are emitted so
		// clients can read manifestId uniformly across capture paths.
		appsIncluded = append(appsIncluded, CaptureApp{Source: source, ID: ca.ID, ManifestID: ca.ID, Name: shownNameOf(ca.Refs, ca.ID, ca.Name)})
	}

	// --- 10. Plan config capture and publish one canonical artifact ---
	finalization, finalizeErr := finalizeCaptureConfig(captureConfigFinalizeRequest{
		Flags: flags, ManifestPath: absPath, Prepared: preparedCapture,
		Apps:              read,
		Looks:             looks.all,
		Keep:              keep,
		Platform:          captureGOOSFn(),
		Selection:         appSelection,
		ValidationContext: currentValidationMode,
		HasInventory:      hasInventoryPackages(sourceInventory) || len(outManifest.Additions) > 0,
		MustHold:          mustHold,
		OnStage: func(stage bundle.Stage) {
			emitter.EmitProgress("capture", string(stage))
		},
	})
	if flags.exclusion.active() && errors.Is(finalizeErr, bundle.ErrNothingCaptured) {
		return nil, nothingLeft(flags)
	}
	if finalizeErr != nil {
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			fmt.Sprintf("Failed to create capture bundle: %v", finalizeErr),
		)
	}

	keepPlaces()
	looks.all()
	for i := range appsIncluded {
		appsIncluded[i].AppLook = looks.show(appsIncluded[i].ManifestID)
	}

	warnings := slices.Concat(sourceWarnings, provenanceWarnings, reading.silent)
	if finalization.CatalogUnavailable {
		warnings = append(warnings, captureCatalogUnavailableWarning())
	}
	warnings = append(warnings, finalization.Warnings...)
	warnings = append(warnings, flags.exclusion.warnings(finalization.ConfigModules, outManifest.Settings)...)
	warnings = withLosses(warnings, reading, flags, finalization)

	// --- 11. Emit artifact and summary events ---
	emitter.EmitArtifact("capture", "manifest", finalization.OutputPath)
	emitter.EmitSummary("capture", included, included, 0, 0)

	result := &CaptureResult{
		Discovery:            withEveryList(reading.discovery),
		namesLeftOut:         len(outManifest.LeftOut) > 0,
		AppsIncluded:         withSettingIDs(appsIncluded, outManifest.Settings),
		Additions:            outManifest.Additions,
		ConfigModules:        finalization.ConfigModules,
		PrivateContent:       withHome(finalization.PrivateContent, outManifest.HomeManager),
		ConfigModuleMap:      finalization.ConfigModuleMap,
		PackageModuleMap:     finalization.PackageModuleMap,
		OutputPath:           finalization.OutputPath,
		OutputFormat:         finalization.OutputFormat,
		ConfigsIncluded:      finalization.ConfigsIncluded,
		ConfigsSkipped:       finalization.ConfigsSkipped,
		ConfigsCaptureErrors: finalization.ConfigsCaptureErrors,
		Sanitized:            flags.Sanitize,
		IsExample:            false,
		Counts: CaptureCountsFull{
			Included:   included,
			TotalFound: included,
		},
		Manifest: CaptureManifest{
			Name: manifestName,
			Path: finalization.OutputPath,
		},
		BundleSchemaVersion: generationBundleSchemaVersion(finalization),
		ManifestVersion:     generationManifestVersion(finalization),
		CaptureWarnings:     finalization.CaptureWarnings,
		ConfigCapture:       captureConfigResultSummary(finalization),
		Warnings:            warnings,

		SourceInventoryCounts: inventoryPackageCounts(outManifest.SourceInventory),
	}
	nameOwners(result, captured, outManifest.Settings, flags, finalization.Catalog, exactNames(onComputer, reading.discovery))
	placeUnresolved(result, outManifest.SourceInventory)
	return result, nil
}

func realizerCaptureIdentity(driverName, ref, defaultDriver string) string {
	driverName = strings.ToLower(strings.TrimSpace(driverName))
	if driverName == "" {
		driverName = strings.ToLower(defaultDriver)
	}
	return driverName + "\x00" + strings.TrimSpace(ref)
}

// recoverHomeManager returns the home-manager configuration to record in the
// captured manifest, or nil if none is known. The flake is recovered from the
// engine's own provisioning history (home-manager does not persist the source
// flakeref in a live install). New history must match the active native output;
// legacy history retains its most-recent declaration compatibility. The read is
// best-effort: an error or empty history simply yields nil (the field is
// omitted; package capture is unaffected). Without output-backed history,
// --update preserves an existing manifest's homeManager block.
func recoverHomeManager(flags CaptureFlags) *manifest.HomeManagerConfig {
	config, _ := recoverHomeManagerWithWarnings(flags, nil)
	return config
}

// recoverHomeManagerWithWarnings gives the Home Manager declaration that a capture can write.
func recoverHomeManagerWithWarnings(flags CaptureFlags, r realizer.Realizer) (*manifest.HomeManagerConfig, []CommandWarning) {
	home, warnings := recoverHomeDeclaration(flags, r)
	home, left := homeWithoutLogins(home)
	return home, append(warnings, left...)
}

func recoverHomeDeclaration(flags CaptureFlags, r realizer.Realizer) (*manifest.HomeManagerConfig, []CommandWarning) {
	if flags.Sanitize || flags.Portable {
		return nil, nil
	}
	unavailable := func() (*manifest.HomeManagerConfig, []CommandWarning) {
		return nil, []CommandWarning{{Code: "home_manager_provenance_unavailable", Message: "The active Home Manager declaration could not be recovered from matching source provenance."}}
	}
	gens, err := listGenerationsFn()
	if err != nil {
		return unavailable()
	}
	var active realizer.HomeObservation
	if r != nil {
		reader, ok := r.(realizer.HomeObserver)
		if !ok {
			return unavailable()
		}
		active, err = reader.ObserveHome()
		if err != nil {
			return unavailable()
		}
	}
	matching, outputHistory := matchingHomeManagerReference(gens, active.ActivationOutput, 0)
	if outputHistory {
		if matching == nil || matching.ActivationFailed {
			return unavailable()
		}
		// Output identity proves ownership; completion also requires the selected generation.
		matching, _ = matchingHomeManagerReference(gens, active.ActivationOutput, active.Generation)
		if matching == nil {
			return unavailable()
		}
	}

	homeHistory := false
	for _, g := range gens {
		if g == nil || g.HomeManager == nil {
			continue
		}
		homeHistory = true
		home := g.HomeManager
		if home.ActivationFailed && !hasHomeOutputIdentity(home) && active.Present && home.Generation == active.Generation {
			return unavailable()
		}
		if outputHistory && home != matching {
			continue
		}
		if !outputHistory && r != nil && !homeManagerOwnsActive(home, active) {
			continue
		}
		if home.ActivationFailed {
			return unavailable()
		}
		if home.Kind != "" {
			if home.Generated {
				if home.Kind == "settings" {
					source, err := loadManifest(home.SourceManifest)
					if err != nil || source.HomeManager == nil || source.HomeManager.Settings == nil || home.SettingsDigest == "" || settingsDigest(source.HomeManager.Settings) != home.SettingsDigest {
						return unavailable()
					}
					return &manifest.HomeManagerConfig{Settings: source.HomeManager.Settings, Secrets: home.Secrets}, nil
				}
				if home.Kind == "config" && home.Config != "" {
					return &manifest.HomeManagerConfig{Config: home.Config, Secrets: home.Secrets}, nil
				}
				return unavailable()
			}
			if home.Kind == "flake" && home.Flake != "" {
				return &manifest.HomeManagerConfig{Flake: home.Flake}, nil
			}
			return unavailable()
		}
		// Compatibility callers without a backend recover stored legacy declarations,
		// without asserting that those declarations own a live native profile.
		if home.Settings != nil {
			return &manifest.HomeManagerConfig{Settings: home.Settings, Secrets: home.Secrets}, nil
		}
		if home.Config != "" {
			return &manifest.HomeManagerConfig{Config: home.Config, Secrets: home.Secrets}, nil
		}
		if home.Flake != "" {
			return &manifest.HomeManagerConfig{Flake: home.Flake}, nil
		}
	}
	if homeHistory || active.Present {
		// An observed output cannot prove an unrelated --update declaration.
		// Omit it with a warning rather than export inputs that never activated.
		return unavailable()
	}
	if flags.Update && flags.Manifest != "" {
		if mf, err := loadManifest(flags.Manifest); err == nil && mf.HomeManager != nil {
			return mf.HomeManager, nil
		}
	}
	return nil, nil
}

// WarningCaptureSourceUnavailable reports a package source that could not be
// read. Capture continues with the other sources.
const WarningCaptureSourceUnavailable = "capture_source_unavailable"

// WarningCaptureCaskUnreadable names the casks that Homebrew has and cannot read. Nothing is missing from the save.
const WarningCaptureCaskUnreadable = "capture_cask_unreadable"

// unreadableCasks warns about the casks whose apps nobody knows, and about those whose tap nobody knows.
func unreadableCasks(withoutApps, withoutTap []string) []CommandWarning {
	withoutApps, withoutTap = slices.DeleteFunc(withoutApps, addresses.HoldsLogin), slices.DeleteFunc(withoutTap, addresses.HoldsLogin)
	all := slices.Concat(withoutApps, withoutTap)
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	message := fmt.Sprintf("Homebrew has these casks and could not read them: %s.", strings.Join(slices.Compact(all), ", "))
	if len(withoutApps) > 0 {
		message += " An app that one of them brings can stand in the list a second time, without a package."
	}
	if len(withoutTap) > 0 {
		message += fmt.Sprintf(" Homebrew does not say from which tap these are: %s. An update keeps the tap that the save has. A save without the tap has only the name, so another Mac can get another app of the same name.", strings.Join(withoutTap, ", "))
	}
	return []CommandWarning{{Code: WarningCaptureCaskUnreadable, Driver: "brew", Message: message}}
}

func captureSourceUnavailable(source, message string) CommandWarning {
	return CommandWarning{Code: WarningCaptureSourceUnavailable, Driver: source, Message: message}
}

// nixHasTraceFn is a seam for tests, which must not depend on the Nix of this computer.
var nixHasTraceFn = nix.HasTrace

// nixAbsent reports whether a realizer failure means the nix binary could not
// be started, as opposed to an installed Nix that failed. On a Mac, a Nix whose volume is not mounted
// does not start either, and a save without its packages would lose them. So there nothing of it is here.
func nixAbsent(rerr *realizer.Error) bool {
	return rerr.Subcode == realizer.SubcodeSpawn && (captureGOOSFn() != "darwin" || !nixHasTraceFn())
}

// captureFlatpakApps enumerates Flatpak apps as driver:"flatpak" apps keyed by
// refs.linux, and returns every installed ref with its version, and the apps that
// Flatpak could not read. An unavailable
// Flatpak is a warning, or an error when the operator selected the flatpak
// driver explicitly.
func captureFlatpakApps(flags CaptureFlags, captured []capturedApp, explicit bool) (apps []capturedApp, installed map[string]string, unread []place, warning *CommandWarning, err *envelope.Error) {
	fail := func(message string) ([]capturedApp, map[string]string, []place, *CommandWarning, *envelope.Error) {
		if explicit {
			return nil, nil, nil, nil, envelope.NewError(envelope.ErrCaptureFailed, "Explicit capture driver flatpak failed: "+message)
		}
		w := captureSourceUnavailable("flatpak", message)
		return nil, nil, nil, &w, nil
	}
	d, driverErr := newFlatpakDriverFn()
	if driverErr != nil {
		return fail("Flatpak is not installed, so no Flatpak apps were captured.")
	}
	enumerator, ok := d.(brewEnumerator)
	if !ok {
		return fail("The Flatpak driver cannot list installed apps.")
	}
	ctx, cancel := flags.sourceContext()
	defer cancel()
	pkgs, listErr := driver.EnumerateInstalled(ctx, enumerator)
	flags.answered("flatpak", listErr)
	if listErr != nil {
		return fail("Listing Flatpak apps failed: " + listErr.Error())
	}
	usedIDs := make(map[string]bool, len(captured)+len(pkgs))
	capturedRefs := map[string]bool{}
	for _, app := range captured {
		usedIDs[strings.ToLower(app.ID)] = true
		if app.Driver == "flatpak" {
			capturedRefs[app.Refs["linux"]] = true
		}
	}
	apps, installed = make([]capturedApp, 0, len(pkgs)), make(map[string]string, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.Unreadable {
			unread = append(unread, place{"flatpak", pkg.Ref})
			continue
		}
		installed[pkg.Ref] = pkg.Version
		if capturedRefs[pkg.Ref] {
			continue // discovery already recorded this program under its catalogue ID
		}
		name := pkg.DisplayName
		if name == "" {
			name = pkg.Ref
		}
		app := capturedApp{
			ID:               deterministicCaptureID(name, "flatpak", usedIDs),
			Refs:             map[string]string{"linux": pkg.Ref},
			Driver:           "flatpak",
			Name:             name,
			Installed:        true,
			InstalledVersion: pkg.Version,
			Backend:          "flatpak",
		}
		app.saw(pkg.Version, "flatpak")
		apps = append(apps, app)
	}
	return apps, installed, unread, nil, nil
}

// captureDistroInventory reads the distribution manager's manual installs
// into a sourceInventory section keyed by manager.
func captureDistroInventory() (map[string][]string, *CommandWarning) {
	host := newHostPackagesFn()
	manager, err := host.Manager()
	if err != nil {
		w := captureSourceUnavailable("", "The distribution package manager is not supported, so its packages were not captured: "+err.Error())
		return nil, &w
	}
	names, err := host.ManualInstalls(manager)
	if err != nil {
		w := captureSourceUnavailable(string(manager), "Reading the "+string(manager)+" package list failed, so its packages were not captured: "+err.Error())
		return nil, &w
	}
	if len(names) == 0 {
		return nil, nil
	}
	return map[string][]string{string(manager): names}, nil
}

// inventoryPackageCounts counts the packages each manager lists. It omits a
// manager that lists none and returns nil when no manager lists any.
func inventoryPackageCounts(inventory map[string][]string) map[string]int {
	var counts map[string]int
	for manager, names := range inventory {
		if len(names) == 0 {
			continue
		}
		if counts == nil {
			counts = map[string]int{}
		}
		counts[manager] = len(names)
	}
	return counts
}

// hasInventoryPackages reports whether a manager lists at least one package.
func hasInventoryPackages(inventory map[string][]string) bool {
	return len(inventoryPackageCounts(inventory)) > 0
}

// withEveryList gives an empty list where discovery found nothing. A client reads a list, not null.
func withEveryList(found *discovery.Result) *discovery.Result {
	if found == nil {
		return nil
	}
	answer := *found
	answer.Sources = append([]discovery.SourceStatus{}, found.Sources...)
	answer.Resolved = append([]discovery.ResolvedIntent{}, found.Resolved...)
	answer.Settings = append([]discovery.SettingsCandidate{}, found.Settings...)
	answer.Unresolved = append([]discovery.UnresolvedItem{}, found.Unresolved...)
	answer.Warnings = append([]discovery.Warning{}, found.Warnings...)
	return &answer
}
