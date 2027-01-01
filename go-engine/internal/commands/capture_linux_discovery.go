// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// discoverLinuxFn is the cross-platform-compiled, read-only ordinary-machine
// inventory boundary. Tests replace it with hermetic native-package/config evidence.
var discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
	var extra []discovery.Adapter
	if r != nil {
		inputs, err := releaseinputs.Load()
		if err != nil {
			return discovery.Result{}, err
		}
		extra = append(extra, discovery.RealizerInventoryAdapter{Realizer: r, DefaultInput: inputs.Nixpkgs.FlakeRef})
	}
	return discovery.DiscoverWithAdapters(ctx, request, extra...)
}

// discoveryCaptureRealizer adapts already-resolved portable discovery intent to
// the established package-scoped capture finalizer. It never invokes Nix: the
// immutable installables were established by the reviewed package catalog.
type discoveryCaptureRealizer struct {
	current realizer.Set
	home    realizer.HomeObservation
	homeErr error
}

func (d *discoveryCaptureRealizer) Name() string { return "nix" }
func (d *discoveryCaptureRealizer) ObserveHome() (realizer.HomeObservation, error) {
	return d.home, d.homeErr
}
func (d *discoveryCaptureRealizer) Current() (realizer.Set, error) {
	return d.current, nil
}
func (d *discoveryCaptureRealizer) Plan([]realizer.Installable) (realizer.Diff, error) {
	return realizer.Diff{}, fmt.Errorf("discovery capture realizer cannot plan")
}
func (d *discoveryCaptureRealizer) Realize([]realizer.Installable) (realizer.Result, error) {
	return realizer.Result{}, fmt.Errorf("discovery capture realizer cannot realize")
}

// endstateProfileAbsent reports whether this run found no Endstate-managed
// profile to read, such as on a machine without a Nix executable. A source this
// run did not report is not absent, so the compatibility path keeps its meaning.
func endstateProfileAbsent(sources []discovery.SourceStatus) bool {
	for _, source := range sources {
		if source.ID == (discovery.RealizerInventoryAdapter{}).ID() {
			return source.State == discovery.SourceNotAvailable
		}
	}
	return false
}

const unreadRemediation = "Let these package managers list their packages in a terminal and correct what they report. Then run capture again."

// unreadList names the sources that failed, each with its reason.
func unreadList(sources []ScanSource) string {
	var failed []string
	for _, source := range sources {
		if source.Status == string(discovery.SourceFailed) {
			failed = append(failed, fmt.Sprintf("%s (%s)", source.Source, source.Reason))
		}
	}
	return strings.Join(failed, ", ")
}

// forgetOtherManagers takes out the failure of a package manager with an empty list on a distribution
// that uses another one. A person can install dpkg on Fedora, and it then has no package.
func forgetOtherManagers(result *discovery.Result) {
	for i := range result.Sources {
		source := &result.Sources[i]
		if source.Diagnostic == nil || source.Diagnostic.Code != "empty_list" {
			continue
		}
		if own, err := newHostPackagesFn().Manager(); err != nil || own == distro.Manager(discoverySourceWords[source.ID]) {
			continue
		}
		source.State, source.Reason, source.Diagnostic = discovery.SourceNotAvailable, "source_not_available", nil
		source.Message = "This distribution uses another package manager."
		result.Warnings = slices.DeleteFunc(result.Warnings, func(w discovery.Warning) bool { return w.Source == source.ID })
	}
}

// readLinuxApps makes ordinary-machine discovery the Linux entry point. The
// existing Endstate profile remains the compatibility path until its evidence
// is reconciled into the same discovery result.
func readLinuxApps(flags *CaptureFlags, r realizer.Realizer, emitter *events.Emitter) (*installedReading, *envelope.Error) {
	result, err := discoverLinuxFn(context.Background(), discovery.Request{
		SourceTimeout:       sourceTimeout,
		Only:                parseOnlyIDs(flags.Only),
		IncludeRuntimes:     flags.IncludeRuntimes,
		SkipSettingsCapture: flags.Sanitize || flags.Portable || flags.looking,
	}, r)
	forgetOtherManagers(&result)
	emitter.EmitDiscoverySources(result.Sources)
	if r == nil {
		flags.sources.note("nix", discovery.SourceNotAvailable)
	}
	flags.discovered(result.Sources)
	flatpakAvailable := false
	for _, source := range result.Sources {
		if source.ID == (discovery.FlatpakAdapter{}).ID() {
			flags.linuxFlatpakListing = source.State
			flatpakAvailable = source.State == discovery.SourceSucceeded
		}
		if source.State == discovery.SourceFailed {
			flags.incompleteInventory = true
		}
	}
	if r == nil || endstateProfileAbsent(result.Sources) || len(result.Unresolved) > 0 || err != nil {
		flags.incompleteInventory = true
	}
	// The Nix profile that no other source described.
	profile := realizerCaptureSelection{nix: true, flatpak: flatpakAvailable}
	if state := flags.sources["nix"]; flags.looking && state != "" && state != discovery.SourceSucceeded {
		profile.nix = false // it just gave no answer
	}
	for _, source := range result.Sources {
		if source.ID == (discovery.RealizerInventoryAdapter{}).ID() && source.State == discovery.SourceFailed && !flags.looking {
			return nil, envelope.NewError(envelope.ErrCaptureFailed, "Cannot read the managed package profile.").WithDetail(source)
		}
	}
	if err != nil {
		if flags.looking && len(result.Sources) > 0 || r != nil && !endstateProfileAbsent(result.Sources) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			fallback := discovery.Result{
				SchemaVersion: discovery.SchemaVersion,
				Sources:       result.Sources, Resolved: []discovery.ResolvedIntent{},
				Settings: []discovery.SettingsCandidate{}, Unresolved: []discovery.UnresolvedItem{},
				Warnings: append(result.Warnings, discovery.Warning{
					Code:    "ordinary_discovery_failed",
					Message: "Ordinary Linux application sources could not be read; the Endstate-managed profile was captured on its own.",
				}),
			}
			reading, readErr := readRealizerApps(flags, r, emitter, profile)
			if readErr == nil {
				reading.discovery = &fallback
			}
			return reading, readErr
		}
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			strings.TrimSuffix("Linux application discovery could not read a trustworthy application source: "+unreadList(scanSources(nil, *flags)), ": ")+".",
		).WithRemediation(unreadRemediation).WithDetail(result)
	}
	if result.SchemaVersion == "" {
		result.SchemaVersion = discovery.SchemaVersion
	}
	shown := discoveryWithoutLogins(result)
	emitter.EmitDiscoveryItems(shown)
	flags.linuxDiscoveryCounts = &result.Counts
	flags.linuxInventory = result.NativeInventory
	flags.linuxSections = result.NativeSections
	flags.linuxEquivalents = map[string]map[string][]string{}
	flags.linuxSettingsApps = make(map[string]bool)
	flags.linuxSettingsModules = make(map[string]bool)
	for _, candidate := range result.Settings {
		if candidate.ModuleID != "" {
			if _, known := flags.linuxSettingsModules[candidate.ModuleID]; !known {
				flags.linuxSettingsModules[candidate.ModuleID] = false
			}
		}
		if strings.HasPrefix(candidate.ID, "apps.") {
			if _, known := flags.linuxSettingsModules[candidate.ID]; !known {
				flags.linuxSettingsModules[candidate.ID] = false
			}
		}
		// Presence alone cannot satisfy a requested settings capture.
		if !slices.Contains(candidate.Actions, discovery.SettingsCapture) {
			continue
		}
		if candidate.PackageID != "" {
			flags.linuxSettingsApps[candidate.PackageID] = true
		}
		if candidate.ModuleID != "" {
			flags.linuxSettingsModules[candidate.ModuleID] = true
		}
		if strings.HasPrefix(candidate.ID, "apps.") {
			flags.linuxSettingsModules[candidate.ID] = true
		} else if candidate.ID != "" {
			flags.linuxSettingsApps[candidate.ID] = true
		}
	}
	selectDesktopModules(*flags)
	flags.linuxUnreadSettings = result.UnreadSettings
	if !flags.Sanitize {
		flags.linuxConfigFiles = make([]bundle.SettingsFileCapturePlan, 0, len(result.SettingsFiles))
		for _, plan := range result.SettingsFiles {
			file := bundle.SettingsFileCapturePlan{
				CandidateID: plan.CandidateID, Codec: plan.Codec, Target: plan.Target, Source: plan.Source,
				Optional: plan.Optional, ObservedSize: plan.ObservedSize, ObservedSHA256: plan.ObservedSHA256,
			}
			switch plan.Realization {
			case modules.RealizationEndstateRestore, modules.RealizationHomeManager:
				flags.linuxConfigFiles = append(flags.linuxConfigFiles, file)
			}
		}
	}

	// Preserve the current Nix-profile behavior byte-for-byte when ordinary
	// discovery has not yet contributed a resolved intent and the profile can be
	// read. Without a profile, the ordinary result below is the whole capture.
	if len(result.Resolved) == 0 && r != nil && !endstateProfileAbsent(result.Sources) {
		reading, readErr := readRealizerApps(flags, r, emitter, profile)
		if readErr == nil {
			reading.discovery = &shown
		}
		return reading, readErr
	}

	elements := make(map[string]realizer.Element, len(result.Resolved))
	flags.linuxSeen = make(map[string]discovery.Evidence, len(result.Resolved))
	rpm := rpmManager(result)
	for _, intent := range result.Resolved {
		element := realizer.Element{Name: intent.Installable}
		flags.linuxEquivalents[intent.ID] = intent.Equivalents
		flags.linuxSeen[intent.ID] = seenOnLinux(intent, rpm)
		for _, evidence := range intent.Evidence {
			// Only these engine-owned Nix sources describe an observed Nix version.
			switch evidence.Source {
			case (discovery.RealizerInventoryAdapter{}).ID(), (discovery.NixUserProfileAdapter{}).ID():
				if evidence.Ref == intent.Installable && element.ObservedVersion == "" {
					element.ObservedVersion = evidence.Version
				}
			}
		}
		elements[intent.ID] = element
	}
	flags.linuxFlatpakRefs = modules.LinuxFlatpakRefs(hostCatalog(nil, resolveRepoRootFn()), flags.linuxEquivalents)
	var home realizer.HomeObservation
	homeErr := fmt.Errorf("the backend cannot observe Home Manager ownership")
	if reader, ok := r.(realizer.HomeObserver); ok && !flags.looking { // only a save needs it
		home, homeErr = reader.ObserveHome()
	}
	reading, readErr := readRealizerApps(
		flags,
		&discoveryCaptureRealizer{current: realizer.Set{Elements: elements}, home: home, homeErr: homeErr},
		emitter,
		realizerCaptureSelection{nix: true, flatpak: flatpakAvailable},
	)
	if readErr != nil {
		return nil, readErr
	}
	reading.discovery = &shown
	for _, w := range result.Warnings {
		if w.Code != warningInputProvenance {
			continue
		}
		source := discoverySourceWords[w.Source]
		reading.unsaved = append(reading.unsaved, place{source, w.ItemID}, place{source, nixPackage(w.ItemID)})
		if _, otherwise := elements[w.ItemID]; !otherwise {
			reading.provenance = append(reading.provenance, withoutPortableSource(w.ItemID))
		}
	}
	storePaths := make(map[string][]string, len(result.Resolved))
	for _, intent := range result.Resolved {
		storePaths[intent.ID] = intent.StorePaths
	}
	for i := range reading.apps {
		reading.apps[i].storePaths = storePaths[reading.apps[i].ID]
	}
	return reading, nil
}

// rpmManager names the package manager behind rpm evidence, which looks the same
// from both of them. A host that has both uses the one of its distribution.
func rpmManager(result discovery.Result) string {
	_, dnf := result.NativeInventory[string(distro.DNF)]
	_, zypper := result.NativeInventory[string(distro.Zypper)]
	if dnf && zypper {
		if manager, err := newHostPackagesFn().Manager(); err == nil {
			return string(manager)
		}
	}
	if zypper && !dnf {
		return string(distro.Zypper)
	}
	return string(distro.DNF)
}

// seenOnLinux returns the evidence of the copy that this computer has, with the
// word for seenSource as its Source. A Nix profile that gave the reference comes
// first. After it come the package managers, in the order in which verify asks
// them. "other" is a program that no package manager reported.
func seenOnLinux(intent discovery.ResolvedIntent, rpm string) discovery.Evidence {
	for _, from := range []struct {
		evidence, source string
		gaveReference    bool
	}{
		{(discovery.RealizerInventoryAdapter{}).ID(), "nix", true},
		{(discovery.NixUserProfileAdapter{}).ID(), "nix_user", true},
		{"flatpak", "flatpak", false},
		{"rpm", rpm, false},
		{"debian", string(distro.APT), false},
		{"arch", string(distro.Pacman), false},
		{"snap", "snap", false},
	} {
		for _, found := range intent.Evidence {
			if found.Source == from.evidence && (!from.gaveReference || found.Ref == intent.Installable) {
				return discovery.Evidence{Source: from.source, Ref: found.Ref, Version: found.Version}
			}
		}
	}
	return discovery.Evidence{Source: "other"}
}

// incidentalDesktopModules lists the planned desktop modules that --only does not name.
// Their values travel with a setup and never make one on their own.
func incidentalDesktopModules(flags CaptureFlags, plans []bundle.ConfigSetCapturePlan) map[string]bool {
	named, incidental := parseOnlyIDs(flags.Only), map[string]bool{}
	for _, plan := range plans {
		if plan.Module != nil && plan.Module.ReadsDesktop() && !slices.Contains(named, plan.Module.ID) {
			incidental[plan.Module.ID] = true
		}
	}
	return incidental
}

// selectDesktopModules admits a desktop module that --only names. Discovery finds
// applications and files, so it never lists a desktop value; the module's own
// detector decides whether this machine has one, and names the cause if not.
func selectDesktopModules(flags CaptureFlags) {
	only := parseOnlyIDs(flags.Only)
	if len(only) == 0 || flags.Sanitize || flags.Portable {
		return
	}
	catalog := hostCatalog(nil, resolveRepoRootFn())
	for _, id := range only {
		if mod := modules.ProjectModuleForPlatform(catalog[id], "linux"); mod != nil && mod.ReadsDesktop() {
			flags.linuxSettingsModules[id] = true
		}
	}
}
