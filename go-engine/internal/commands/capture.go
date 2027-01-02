// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// CaptureFlags holds parsed CLI flags for the capture command.
type CaptureFlags struct {
	Manifest         string // existing manifest to update
	Out              string // output path
	Profile          string // profile name
	Name             string // manifest name
	Portable         bool
	Sanitize         bool
	Discover         bool
	Update           bool
	IncludeRuntimes  bool
	IncludeStoreApps bool
	ExcludeStoreApps bool
	Minimize         bool
	Pin              bool
	Drivers          []string // repeatable explicit package drivers; empty uses platform capture defaults
	Events           string   // "jsonl" or ""
	Icons            bool     // adds the icons of the apps to the answer
	// Only limits the capture to a comma-separated selection. A token whose text
	// before the first dot names a catalog tier (apps.vscode,
	// windows-settings.explorer) is a config module ID; every other token is a
	// captured app ID. Mirrors apply --only so a selection reads the same on
	// both sides.
	//
	// Under a selection, config modules attach only when a selected app matches
	// them BY PACKAGE REF, or when the module is named outright. A module that
	// merely has a path on this filesystem is not part of the selection — see
	// modules.MatchModulesForAppsSelective.
	Only string
	// Exclude is a comma-separated list of app and module IDs with the token
	// rules of Only. The save holds everything else. See leaveOut.
	Exclude string
	// WithoutKept leaves out only the kept-only files of these module IDs.
	WithoutKept string
	// Share produces a bundle intended to be handed to someone else rather than
	// used to rebuild the capturing machine. A share bundle prefers merging config
	// onto the recipient's existing settings instead of replacing them, and omits
	// the capturing machine's name.
	//
	// Requires --only: an unscoped share would attach every matched module's
	// config, which is the opposite of handing over a curated setup.
	Share bool

	// linuxConfigFiles is private execution state populated by the Linux
	// discovery lane for both settings writers. Absolute host sources must never
	// enter an envelope.
	linuxConfigFiles []bundle.SettingsFileCapturePlan
	// linuxUnreadSettings are the modules with a settings file that discovery could not take.
	linuxUnreadSettings []string

	exclusion        captureExclusion // what Exclude means for this run
	links            *linkedApps      // the apps of this computer that came from a link
	owners           *settingsOwners  // who has the settings of a module, on Windows
	linuxInventory   map[string][]string
	linuxSections    map[string]map[string]string
	linuxEquivalents map[string]map[string][]string
	// linuxFlatpakRefs holds, by app ID, the Flatpak ref of the module that
	// installs a discovered program, in place of the catalogue's Nix copy.
	linuxFlatpakRefs map[string]string
	// linuxSeen holds, by app ID, the evidence of the copy that this computer has.
	// Its Source is the word for seenSource.
	linuxSeen map[string]discovery.Evidence
	// sources says how each source that this run asked for apps ended.
	sources captureSources
	// unread are the apps that are here, that their source could not read and that the save does not name.
	unread []place
	// ownerless are the apps that an update does not add, because nobody can say now which app they are:
	// an uninstall entry that can belong to a package, and a package without a name.
	ownerless []place
	// unowned are the uninstall entries that a package can own.
	unowned []capturedApp
	// failures says in one word why a source failed.
	failures map[string]string

	// storeNamesAsked becomes true when Winget was asked for the names of the apps from the Store.
	storeNamesAsked *bool
	// looking is a run that saves nothing. A source that fails then costs only its own
	// apps, because no later setup removes what is missing.
	looking bool
	until   context.Context // see run
	// savedFromStore says that a save of this comparison has an app from the Store. A list without any app
	// from there would call it gone, so Winget is asked for the Store alone then.
	savedFromStore bool
	// first is what was read while the package managers worked.
	first *firstLook
	// later reads the looks of the apps while the capture goes on.
	later *laterLooks
	// linuxFlatpakListing is how discovery's listing of Flatpak apps ended.
	linuxFlatpakListing discovery.SourceState
	// linuxSettingsApps/linuxSettingsModules allow a Linux --only selection to
	// name detected settings even when no portable package was resolved. They
	// contain identifiers only; live paths remain in linuxConfigFiles.
	linuxSettingsApps    map[string]bool
	linuxSettingsModules map[string]bool
	// linuxDiscoveryCounts marks an ordinary-machine Linux capture. It lets the
	// shared finalizer reject an empty artifact before writing while reporting
	// useful discovery counts to the caller.
	linuxDiscoveryCounts *discovery.Counts
	incompleteInventory  bool
}

// validateShareFlags rejects --share combinations that cannot produce a useful
// artifact, before anything is captured or written.
func validateShareFlags(flags CaptureFlags) *envelope.Error {
	if !flags.Share {
		return nil
	}
	if strings.TrimSpace(flags.Only) == "" {
		return envelope.NewError(
			envelope.ErrManifestValidationError,
			"--share requires --only: a share bundle is a curated selection, and an unscoped share would attach every matched module's config").
			WithRemediation("Add a selection, e.g. --share --only git-git,apps.vscode.")
	}
	if flags.Sanitize {
		return envelope.NewError(
			envelope.ErrManifestValidationError,
			"--share and --sanitize cannot be combined: --sanitize attaches no config at all, leaving nothing to share").
			WithRemediation("Drop --sanitize to share settings, or drop --share to capture an app list only.")
	}
	return nil
}

// captureSelection is a parsed --only value for capture.
type captureSelection struct {
	appIDs    []string
	moduleIDs []string
	byName    map[string]bool // see settingsOwners. It chooses nothing by itself.
}

// active reports whether a selection was supplied.
func (s captureSelection) active() bool {
	return len(s.appIDs) > 0 || len(s.moduleIDs) > 0
}

// captureCatalogTiersFn lists the catalog tier names that make a --only token
// a module ID. Tests replace it alongside the mock catalog.
var captureCatalogTiersFn = func() ([]string, error) {
	repoRoot := resolveRepoRootFn()
	if repoRoot == "" {
		return nil, nil
	}
	tiers, err := modules.CatalogTierDirs(repoRoot)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tiers))
	for _, tier := range tiers {
		names = append(names, tier.Name)
	}
	return names, nil
}

// parseCaptureOnly splits a --only value into app and module selections.
//
// A token is a config module ID when its text before the first dot names a
// catalog tier (apps.vscode, windows-settings.explorer). The tiers are the
// closed set that the catalog's directory layout defines, so the rule does not
// guess what a dot means. Every other token is an app ID, dotted or not: an app
// ID from an existing manifest or another package manager can contain a dot
// (Vendor.Tool, python3.12).
//
// Note the deliberate asymmetry with --restore-filter, which also accepts a bare
// short module ID: here bare always means app. Accepting bare module IDs would
// make "vscode" ambiguous between an app and a module.
func parseCaptureOnly(only string, tiers []string) captureSelection {
	isTier := make(map[string]bool, len(tiers))
	for _, tier := range tiers {
		isTier[tier] = true
	}
	var sel captureSelection
	for _, token := range parseOnlyIDs(only) {
		if prefix, _, dotted := strings.Cut(token, "."); dotted && isTier[prefix] {
			if id := modules.CurrentID(token); !slices.Contains(sel.moduleIDs, id) {
				sel.moduleIDs = append(sel.moduleIDs, id)
			}
			continue
		}
		sel.appIDs = append(sel.appIDs, token)
	}
	return sel
}

// validateCaptureOnly parses and validates --only against the captured app set,
// returning the selection and the filtered apps. Mirrors limitToOnly's posture:
// every rejection happens before anything is written.
func validateCaptureOnly(only string, captured []capturedApp) (captureSelection, []capturedApp, *envelope.Error) {
	return validateCaptureOnlyWithSettings(only, captured, nil, nil)
}

func validateCaptureOnlyWithSettings(
	only string,
	captured []capturedApp,
	settingsApps map[string]bool,
	settingsModules map[string]bool,
) (captureSelection, []capturedApp, *envelope.Error) {
	if only == "" {
		return captureSelection{}, captured, nil
	}

	tiers, err := captureCatalogTiersFn()
	if err != nil {
		return captureSelection{}, nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			fmt.Sprintf("Could not read the module catalog to interpret --only: %v", err))
	}
	sel := parseCaptureOnly(only, tiers)

	if !sel.active() {
		return sel, nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only requires at least one id; the provided value is empty after normalisation").
			WithRemediation("Provide one or more comma-separated ids, e.g. --only git-git,apps.vscode.")
	}

	selectedSettings := false
	for _, id := range sel.moduleIDs {
		if settingsModules[id] {
			selectedSettings = true
			continue
		}
		// A known unavailable settings candidate cannot borrow package authority.
		_, knownSettings := settingsModules[id]
		if len(sel.appIDs) == 0 || knownSettings {
			message := fmt.Sprintf("--only references settings that were not detected on this machine: %s", id)
			if knownSettings {
				message = fmt.Sprintf("--only references settings unavailable for automatic capture: %s", id)
			}
			return sel, nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				message).
				WithRemediation("Run capture without --only to see the detected settings ids, then select from those.")
		}
	}

	// Module-only capture is useful on Linux when discovery produced a reviewed
	// live settings plan. Other capture lanes retain the established app-backed
	// contract because their settings maps are nil.
	if len(sel.appIDs) == 0 {
		if selectedSettings {
			return sel, nil, nil
		}
		return sel, nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only selected config modules but no apps; a capture must contain at least one app").
			WithRemediation("Add at least one app id, e.g. --only git-git,apps.vscode.")
	}

	allow := make(map[string]bool, len(sel.appIDs))
	for _, id := range sel.appIDs {
		allow[id] = true
	}
	matched := make(map[string]bool, len(sel.appIDs))
	var filtered []capturedApp
	for _, app := range captured {
		if allow[app.ID] {
			filtered = append(filtered, app)
			matched[app.ID] = true
		}
	}

	var unknown []string
	for _, id := range sel.appIDs {
		if settingsApps[id] {
			selectedSettings = true
		}
		if !matched[id] && !settingsApps[id] {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return sel, nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			fmt.Sprintf("--only references app ids that were not detected on this machine: %s", strings.Join(unknown, ", "))).
			WithRemediation("Run capture without --only to see the detected app ids, then select from those.")
	}

	if len(filtered) == 0 && !selectedSettings {
		return sel, nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only produced an empty app selection; no apps would be captured").
			WithRemediation("Provide ids matching at least one detected app.")
	}

	return sel, filtered, nil
}

// CaptureResult is the data payload for the capture command.
// The shape matches the PowerShell Invoke-CaptureCore return value so the GUI
// can consume it without transformation.
type CaptureResult struct {
	AppsIncluded         []CaptureApp          `json:"appsIncluded"`
	ModulesWithoutApp    []AnswerModule        `json:"modulesWithoutApp"`
	LeftOutModules       []AnswerModule        `json:"leftOutModules,omitzero"` // with --exclude, also when empty
	ConfigModules        []CaptureModuleResult `json:"configModules"`
	ConfigModuleMap      map[string]string     `json:"configModuleMap"`
	PackageModuleMap     map[string][]string   `json:"packageModuleMap"`
	Warnings             []CommandWarning      `json:"warnings,omitempty"`
	OutputPath           string                `json:"outputPath"`
	OutputFormat         string                `json:"outputFormat"` // "zip" or "jsonc"
	ConfigsIncluded      []string              `json:"configsIncluded"`
	ConfigsSkipped       []string              `json:"configsSkipped"`
	ConfigsCaptureErrors []string              `json:"configsCaptureErrors"`
	Sanitized            bool                  `json:"sanitized"`
	IsExample            interface{}           `json:"isExample"`
	Counts               CaptureCountsFull     `json:"counts"`
	BundleSchemaVersion  string                `json:"bundleSchemaVersion,omitempty"`
	ManifestVersion      int                   `json:"manifestVersion,omitempty"`
	CaptureWarnings      []string              `json:"captureWarnings"`
	PrivateContent       []PrivateContent      `json:"privateContent"`
	ConfigCapture        *CaptureConfigSummary `json:"configCapture,omitempty"`
	Discovery            *discovery.Result     `json:"discovery,omitempty"`
	// Additions is what the save names of the extensions of editors and of the tools of npm and its like.
	Additions []manifest.Addition `json:"additions,omitempty"`
	// SourceInventoryCounts says how many distribution packages the manifest's
	// sourceInventory records, per package manager. A capture that records only
	// packages has no apps, so without it the result reads as empty.
	SourceInventoryCounts map[string]int `json:"sourceInventoryCounts,omitempty"`

	namesLeftOut bool // the file has the names of the apps that it leaves out

	// Manifest identifies the manifest that was produced (kept for tooling
	// and test compatibility).
	Manifest CaptureManifest `json:"manifest"`
}

// CaptureApp is a single entry in AppsIncluded.
type CaptureApp struct {
	Source string `json:"source"`
	Name   string `json:"name,omitempty"`
	// ID is the package reference (e.g. "Git.Git"), kept as-is because clients
	// match evidence on it.
	ID string `json:"id"`
	// ManifestID is the app's id in the written manifest (e.g. "git-git") — the
	// token `--only` and `apply --only` match. It differs from ID, so without it
	// a client cannot turn capture output into a selection: nothing in the
	// envelope showed the value the user has to pass.
	ManifestID string `json:"manifestId,omitempty"`
	// ExcludeID names exactly this app for --exclude, in the writing that it takes.
	ExcludeID string `json:"excludeId"`
	// Names are the exact names of the app on this computer, each written like ExcludeID.
	Names []string `json:"names"`
	// ModuleIDs are the modules of this answer that hold settings of the app, saved or not.
	ModuleIDs  []string `json:"moduleIds"`
	SettingIDs []string `json:"settingIds,omitempty"`
	// SettingIDsByModule has the same preferences as SettingIDs.
	SettingIDsByModule map[string][]string `json:"settingIdsByModule,omitempty"`
	// KeepsSettingIDs are the preferences of other apps, by module, that stay in the save
	// with this app when --exclude takes those out.
	KeepsSettingIDs map[string][]string `json:"keepsSettingIds,omitempty"`
	AppLook
}

// CaptureModuleResult holds per-module capture details for ConfigModules.
type CaptureModuleResult struct {
	DisplayName    string                   `json:"displayName"`
	WingetRefs     []string                 `json:"wingetRefs"`
	ChocolateyRefs []string                 `json:"chocolateyRefs"`
	AppID          string                   `json:"appId"`
	ID             string                   `json:"id"`
	Paths          []string                 `json:"paths"`
	FilesCaptured  int                      `json:"filesCaptured"`
	Status         string                   `json:"status"`           // "captured", "skipped" or "error"
	Reason         string                   `json:"reason,omitempty"` // why some or all settings were not saved
	ByHand         []string                 `json:"byHand,omitempty"` // those of Paths that nothing restores
	NeverShared    bool                     `json:"neverShared"`      // --share leaves the module out
	KeptOnly       []bundle.KeptOnlyCapture `json:"keptOnly,omitempty"`
	Warnings       []string                 `json:"warnings,omitempty"`
	Errors         []string                 `json:"errors,omitempty"`
}

// CaptureCountsFull aggregates filtering and capture statistics.
type CaptureCountsFull struct {
	FilteredRuntimes       int `json:"filteredRuntimes"`
	Included               int `json:"included"`
	TotalFound             int `json:"totalFound"`
	SensitiveExcludedCount int `json:"sensitiveExcludedCount"`
	FilteredStoreApps      int `json:"filteredStoreApps"`
	Skipped                int `json:"skipped"`
}

// CaptureManifest identifies the manifest that was produced.
type CaptureManifest struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// snapshotRetryDelay is the pause before retrying a snapshot when the first
// attempt returns zero packages (winget lock contention). Tests override this
// to avoid slow sleeps.
var snapshotRetryDelay = 2 * time.Second

// resolveRepoRootFn returns the repo root path. It defaults to
// config.ResolveRepoRoot and can be replaced in tests to avoid filesystem
// dependency on the repo-root marker (.release-please-manifest.json).
var resolveRepoRootFn = config.ResolveRepoRoot

// resolveProfileDirFn returns the profiles directory path. It defaults to
// config.ProfileDir and can be replaced in tests to avoid writing to the real
// user profile directory.
var resolveProfileDirFn = config.ProfileDir

// loadModuleCatalogFn loads only the current host's executable module
// projections from the given repo root and can be replaced in tests.
var loadModuleCatalogFn = func(repoRoot string) (map[string]*modules.Module, error) {
	catalog, err := modules.GetCatalog(repoRoot)
	if err != nil {
		return nil, err
	}
	return modules.FilterCatalogForPlatform(catalog, captureGOOSFn()), nil
}

// matchModulesForAppsFn is the narrow matching boundary used after capture.
// Tests replace it to inspect the runtime evidence supplied to module matching.
var matchModulesForAppsFn = func(catalog map[string]*modules.Module, apps []manifest.App) []*modules.Module {
	return modules.MatchModulesForApps(catalog, apps)
}

// capturedApp is an internal representation of a captured application entry
// before it is written to the output manifest.
type capturedApp struct {
	Equivalents map[string][]string `json:"equivalents,omitempty"`
	ID          string              `json:"id"`
	Refs        map[string]string   `json:"refs"`
	Driver      string              `json:"driver,omitempty"`
	Version     string              `json:"version,omitempty"`
	// Serialized as displayName, matching manifest.App.DisplayName. Under the
	// old "_name" key this value was written by capture and then silently lost:
	// the bundle writer round-trips the manifest through manifest.App, which
	// binds displayName, so an unrecognised "_name" was dropped on
	// re-serialization and every bundle shipped apps carrying no display name.
	//
	// The name is presentation-only. Durable presence uses the ARP fingerprint
	// below when the package-manager reference stops resolving.
	Name             string                       `json:"displayName,omitempty"`
	Installed        bool                         `json:"-"`
	InstalledVersion string                       `json:"-"`
	Backend          string                       `json:"-"`
	Source           string                       `json:"source,omitempty"`
	Fingerprint      *manifest.InstallFingerprint `json:"fingerprint,omitempty"`
	Manual           *manifest.ManualApp          `json:"manual,omitempty"`
	Download         *manifest.Download           `json:"download,omitempty"`    // only of a save: no source gives one
	SeenVersion      string                       `json:"seenVersion,omitempty"` // see saw
	SeenSource       string                       `json:"seenSource,omitempty"`
	detectedID       string                       // see asDetected
	ofSave           bool                         // the save that an update reads has it
	entries          []arp.Entry                  // its entries in the uninstall list
	byName           bool                         // entries only have the name of the package, and no record names them
	namesakes        []arp.Entry                  // programs of the save that only have the name of the package, see besideSave
	storePaths       []string                     // of a Nix package
	storePackage     string                       // as driver.InstalledPackage.StorePackage
	macApp           macCopy                      // the app in a folder of this Mac
	macCask          []macCopy                    // the apps there that this cask brings
	macNames         []string                     // the IDs that a save has for the apps of macCask, see nameMacApps
	seenRef          string                       // the name in SeenSource, when Refs has another
	bareRef          string                       // as bareCaskRef: a save of an earlier engine has it for this app
	formerRefs       []string                     // as driver.InstalledPackage.FormerRefs
	tapUnknown       bool                         // as driver.InstalledPackage.TapUnknown
	blind            bool                         // its source does not say which uninstall entries it has
	exact            string                       // exactName, once forgetSeen took out its source
	likeness         string                       // why an update followed a new uninstall entry
	linked           bool                         // the record of apps from links has it
	leftEarlier      bool                         // an update found it left out by the earlier save, and no option of this run names it
}

// saw records the version that source reported. A version that the source could
// not read stays away, because a later comparison would take it for a real one.
func (app *capturedApp) saw(version, source string) {
	app.SeenVersion, app.SeenSource = readVersion(version), source
}

func readVersion(version string) string {
	version = strings.TrimSpace(version)
	if strings.EqualFold(version, "unknown") || strings.HasPrefix(version, "<") || strings.HasPrefix(version, ">") {
		return ""
	}
	return version
}

// forgetSeen takes out of a file for others which versions this computer had.
func forgetSeen(apps []capturedApp) {
	for i := range apps {
		apps[i].exact = exactName(apps[i])
		apps[i].saw("", "")
	}
}

type enumeratedCapturePackage struct {
	Driver  string
	Package driver.InstalledPackage
}

// resolveCaptureEnumeratorFn is the capture-specific lazy driver seam. Winget
// keeps the long-standing snapshot injection points used by command tests;
// other drivers resolve through the platform registry.
var resolveCaptureEnumeratorFn = func(name string, structuredEvents bool) (driver.InstalledEnumerator, error) {
	if strings.EqualFold(name, "winget") {
		return sourceWingetCaptureEnumerator{structuredEvents: structuredEvents}, nil
	}
	d, err := selectDriver(captureGOOSFn(), name)
	if err != nil {
		return nil, err
	}
	enumerator, ok := d.(driver.InstalledEnumerator)
	if !ok {
		return nil, fmt.Errorf("driver %s does not support installed-package enumeration", name)
	}
	return enumerator, nil
}

func captureDriverNames(flags CaptureFlags) []string {
	registered := platformBackendsFor(captureGOOSFn()).DriverNames()
	if len(flags.Drivers) == 0 {
		return registered
	}
	selected := make(map[string]bool, len(flags.Drivers))
	for _, name := range flags.Drivers {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			selected[name] = true
		}
	}
	ordered := make([]string, 0, len(selected))
	for _, name := range registered {
		if selected[name] {
			ordered = append(ordered, name)
			delete(selected, name)
		}
	}
	unknown := make([]string, 0, len(selected))
	for name := range selected {
		unknown = append(unknown, name)
	}
	sort.Strings(unknown)
	return append(ordered, unknown...)
}

func includesCaptureDriver(flags CaptureFlags, wanted string) bool {
	for _, name := range captureDriverNames(flags) {
		if name == wanted {
			return true
		}
	}
	return false
}

func enumerateWindowsCapturePackages(flags CaptureFlags) ([]enumeratedCapturePackage, []CommandWarning, *envelope.Error) {
	explicit := len(flags.Drivers) > 0
	if explicit {
		for _, name := range flags.Drivers {
			if strings.TrimSpace(name) == "" {
				return nil, nil, envelope.NewError(envelope.ErrCaptureFailed, "Capture driver name must not be empty.")
			}
		}
	}
	var packages []enumeratedCapturePackage
	var warnings []CommandWarning
	seenIdentities := make(map[string]bool)
	names := captureDriverNames(flags)
	type source struct {
		enumerator driver.InstalledEnumerator
		err        error
		read       func() ([]driver.InstalledPackage, error)
	}
	sources := make([]source, len(names))
	// The other package managers answer while Winget works. Winget asks its own sources one after the
	// other. What the answers mean is decided below, in the order of the names.
	all, stop := context.WithCancel(flags.run())
	var others sync.WaitGroup
	defer others.Wait()
	defer stop()
	for i, name := range names {
		s := &sources[i]
		s.enumerator, s.err = resolveCaptureEnumeratorFn(name, flags.Events == "jsonl")
		if _, isWinget := s.enumerator.(captureEnumeratorWithWarnings); isWinget || s.err != nil {
			continue
		}
		s.read = sync.OnceValues(func() ([]driver.InstalledPackage, error) {
			ctx, cancel := context.WithTimeout(all, sourceTimeout)
			defer cancel()
			return driver.EnumerateInstalled(ctx, s.enumerator)
		})
		others.Go(func() { _, _ = s.read() })
	}
	for i, name := range names {
		enumerator, err := sources[i].enumerator, sources[i].err
		if sourceEnumerator, ok := enumerator.(sourceWingetCaptureEnumerator); ok {
			sourceEnumerator.excludeStore = flags.ExcludeStoreApps
			sourceEnumerator.flags = flags
			enumerator = sourceEnumerator
		}
		if err != nil {
			flags.answered(name, err)
		} else {
			var installed []driver.InstalledPackage
			if withWarnings, ok := enumerator.(captureEnumeratorWithWarnings); ok {
				var sourceWarnings []CommandWarning
				installed, sourceWarnings, err = withWarnings.EnumerateInstalledWithWarnings()
				warnings = append(warnings, sourceWarnings...)
			} else {
				installed, err = sources[i].read()
			}
			if _, ownAnswers := enumerator.(sourceWingetCaptureEnumerator); !ownAnswers {
				flags.listed(name, len(installed), err)
			}
			if err == nil {
				sort.SliceStable(installed, func(i, j int) bool {
					left, right := strings.ToLower(installed[i].Ref), strings.ToLower(installed[j].Ref)
					if left != right {
						return left < right
					}
					return installed[i].Ref < installed[j].Ref
				})
				for _, pkg := range installed {
					if strings.TrimSpace(pkg.Ref) == "" {
						continue
					}
					identity := captureIdentity(name, pkg.Ref, pkg.Source)
					if seenIdentities[identity] {
						continue
					}
					seenIdentities[identity] = true
					packages = append(packages, enumeratedCapturePackage{Driver: name, Package: pkg})
				}
				continue
			}
		}

		if !explicit && (name != "winget" || flags.looking) {
			if notInstalled(err) {
				warnings = append(warnings, CommandWarning{
					Code:    "optional_driver_unavailable",
					Message: fmt.Sprintf("Optional capture driver %s is unavailable: %v", name, err),
					Driver:  name,
				})
			} else {
				warnings = append(warnings, captureSourceUnavailable(name, fmt.Sprintf("The packages of %s could not be read, so they are missing from the save: %v", name, err)))
			}
			continue
		}
		if name == "winget" {
			var execErr *exec.Error
			if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
				return nil, warnings, envelope.NewError(
					envelope.ErrWingetNotAvailable,
					"winget is not installed or not available on PATH.",
				).WithRemediation("Install winget from https://aka.ms/winget or ensure it is on your PATH.")
			}
		}
		return nil, warnings, envelope.NewError(
			envelope.ErrCaptureFailed,
			fmt.Sprintf("Failed to enumerate installed packages with %s: %v", name, err),
		)
	}
	return packages, warnings, nil
}

// enumerateCapturePackagesFn is the narrow installed-package boundary used by
// RunCapture. Production delegates to the platform enumerators above; internal
// validation mode replaces only this boundary with its disposable inventory.
var enumerateCapturePackagesFn = enumerateWindowsCapturePackages

func countCapturePackages(packages []enumeratedCapturePackage, driverName string) int {
	count := 0
	for _, item := range packages {
		if item.Driver == driverName {
			count++
		}
	}
	return count
}

func effectiveCaptureDriver(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return "winget"
	}
	return name
}

func effectiveCapturedSource(app capturedApp) string {
	if effectiveCaptureDriver(app.Driver) != "winget" {
		return effectiveCaptureDriver(app.Driver)
	}
	return packagesource.ResolveWinget(app.Refs["windows"], app.Source)
}

func captureIdentity(driverName, ref string, source ...string) string {
	driverName = effectiveCaptureDriver(driverName)
	ref = strings.TrimSpace(ref)
	if driverName == "winget" || driverName == "chocolatey" {
		ref = strings.ToLower(ref)
	}
	resolvedSource := ""
	if driverName == "winget" {
		explicit := ""
		if len(source) > 0 {
			explicit = source[0]
		}
		resolvedSource = packagesource.ResolveWinget(ref, explicit)
	}
	return driverName + "\x00" + resolvedSource + "\x00" + ref
}

func captureFingerprintIdentity(fingerprint *manifest.InstallFingerprint) string {
	if fingerprint == nil || strings.TrimSpace(fingerprint.Key) == "" || strings.TrimSpace(fingerprint.Publisher) == "" {
		return ""
	}
	return "arp:" + strings.ToLower(strings.TrimSpace(fingerprint.Key)) + "|" + strings.ToLower(strings.TrimSpace(fingerprint.Publisher))
}

func deterministicCaptureID(base, driverName string, used map[string]bool) string {
	if used == nil {
		used = make(map[string]bool)
	}
	base = strings.TrimSpace(base)
	if base == "" {
		base = "package"
	}
	if !used[strings.ToLower(base)] {
		used[strings.ToLower(base)] = true
		return base
	}
	suffixBase := base + "-" + effectiveCaptureDriver(driverName)
	candidate := suffixBase
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s-%d", suffixBase, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func assignDeterministicCaptureIDs(apps []capturedApp, used map[string]bool) {
	if used == nil {
		used = make(map[string]bool, len(apps))
	}
	for i := range apps {
		apps[i].ID = deterministicCaptureID(apps[i].ID, effectiveCaptureDriver(apps[i].Driver), used)
	}
}

// collapseSharedInstallRows keeps one entry for each installed program that
// one package manager lists under several sources, such as a winget package
// that both the community and the Microsoft Store source report. Two rows are
// the same program only when their install fingerprints agree on a non-empty
// key, publisher and version; a row without a full fingerprint is never
// collapsed. Rows from different package managers stay separate, because an
// explicit driver decides which manager installs the app. App Installer has no
// uninstall entry, so its two names say that they are one program.
func collapseSharedInstallRows(apps []capturedApp) []capturedApp {
	kept := make(map[string]int, len(apps))
	result := make([]capturedApp, 0, len(apps))
	for _, app := range apps {
		identity := sharedInstallIdentity(app)
		if identity == "" {
			result = append(result, app)
			continue
		}
		index, seen := kept[identity]
		if !seen {
			kept[identity] = len(result)
			result = append(result, app)
			continue
		}
		// Prefer the default source: its entry installs on any PC without a
		// Microsoft Store sign-in. Otherwise the first row in capture order stays.
		if effectiveCapturedSource(result[index]) != packagesource.Winget && effectiveCapturedSource(app) == packagesource.Winget {
			result[index] = app
		}
	}
	return result
}

// sharedInstallIdentity returns the package manager and full install
// fingerprint of a package-manager row, or "" when the row has no package
// reference or any fingerprint part is empty.
func sharedInstallIdentity(app capturedApp) string {
	if in := installPlaceOn("windows", app); in.key() == appInstaller {
		return in.key()
	}
	fingerprint := app.Fingerprint
	if fingerprint == nil || strings.TrimSpace(app.Refs["windows"]) == "" {
		return ""
	}
	key, publisher, version := strings.TrimSpace(fingerprint.Key), strings.TrimSpace(fingerprint.Publisher), strings.TrimSpace(fingerprint.Version)
	if key == "" || publisher == "" || version == "" {
		return ""
	}
	return effectiveCaptureDriver(app.Driver) + "\x00" + strings.ToLower(key) + "\x00" + strings.ToLower(publisher) + "\x00" + strings.ToLower(version)
}

func possibleDuplicateWarnings(apps []capturedApp) []CommandWarning {
	type prior struct{ driverName string }
	seen := make(map[string][]prior)
	var warnings []CommandWarning
	for _, app := range apps {
		name := strings.TrimSpace(app.Name)
		if name == "" {
			continue
		}
		driverName := effectiveCaptureDriver(app.Driver)
		ref := app.Refs["windows"]
		key := strings.ToLower(name)
		// Only a genuinely different package manager sharing a display name is a
		// real collision worth surfacing. Two rows from the same manager — most
		// commonly one physical winget package listed under both the community
		// and Microsoft Store sources, whose Store row enrichStoreDisplayNames
		// relabels from its product ID to the same friendly name — are the same
		// manager surfacing the app twice, not a duplicate. Mirror the
		// apply/verify lane's possibleDuplicatePackageWarnings, which gates on
		// differing driverName for exactly this reason.
		otherManager := ""
		for _, earlier := range seen[key] {
			if earlier.driverName != driverName {
				otherManager = earlier.driverName
				break
			}
		}
		if otherManager != "" {
			warnings = append(warnings, CommandWarning{
				Code:    "possible_duplicate",
				Message: fmt.Sprintf("%s was found twice: once through %s and once through %s. Endstate kept both entries in the capture. If they are the same app, remove one entry from the manifest so only one package manager installs it.", name, otherManager, driverName),
				Driver:  driverName,
				Source:  effectiveCapturedSource(app),
				Ref:     ref,
			})
		}
		seen[key] = append(seen[key], prior{driverName: driverName})
	}
	return warnings
}

func captureHasAnyVersion(apps []capturedApp) bool {
	for _, app := range apps {
		if app.Version != "" {
			return true
		}
	}
	return false
}

// cleanApp is the sanitized version of capturedApp without underscore-prefixed fields.
type cleanApp struct {
	Equivalents map[string][]string          `json:"equivalents,omitempty"`
	ID          string                       `json:"id"`
	Refs        map[string]string            `json:"refs"`
	Driver      string                       `json:"driver,omitempty"`
	Source      string                       `json:"source,omitempty"`
	Version     string                       `json:"version,omitempty"`
	Fingerprint *manifest.InstallFingerprint `json:"fingerprint,omitempty"`
	// Only an app from a link has these. Without its name, a setup would look for its folder at another place.
	Name     string              `json:"displayName,omitempty"`
	Manual   *manifest.ManualApp `json:"manual,omitempty"`
	Download *manifest.Download  `json:"download,omitempty"`
}

// captureManifestOutput is the manifest structure written to disk.
type captureManifestOutput struct {
	CaptureOS   string                      `json:"captureOs,omitempty"`
	Version     int                         `json:"version"`
	Form        int                         `json:"form,omitempty"` // only MarshalJSON sets it
	Name        string                      `json:"name,omitempty"`
	Captured    string                      `json:"captured,omitempty"`
	Apps        interface{}                 `json:"apps"`
	HomeManager *manifest.HomeManagerConfig `json:"homeManager,omitempty"`
	// SourceInventory lists distribution packages by manager. It is inventory
	// for transfer planning only; apply never installs from it.
	SourceInventory map[string][]string `json:"sourceInventory,omitempty"`
	// SourceInventorySections names the section each inventory package is filed
	// under, per manager, when the distribution records one.
	SourceInventorySections map[string]map[string]string `json:"sourceInventorySections,omitempty"`
	Settings                []manifest.PortableSetting   `json:"settings,omitempty"`
	AdditiveOnly            bool                         `json:"additiveOnly,omitempty"`
	Additions               []manifest.Addition          `json:"additions,omitempty"`
	manifest.CaptureRecord
}

// MarshalJSON writes the file with the version that its content needs, as manifest.Manifest does: an
// engine that does not know apps that are left out or wait refuses a file that holds one.
func (out captureManifestOutput) MarshalJSON() ([]byte, error) {
	type plain captureManifestOutput
	text := plain(out)
	text.Form = 0
	if out.HasChoices() {
		text.Version, text.Form = manifest.ChoicesVersion, out.Version
	}
	return jsontext.Marshal(text)
}

// loadCatalogBeside loads the module catalog while the package managers work, and the whole capture uses this
// one. The caller calls done at the end. A validation does one thing after the other, and a list for others
// holds no settings.
func loadCatalogBeside(flags CaptureFlags) (done func()) {
	root := resolveRepoRootFn()
	if currentValidationMode != nil || flags.Sanitize || root == "" {
		return func() {}
	}
	forget, load := modules.KeepCatalog(root), loadCaptureModuleCatalogFn
	var loading sync.WaitGroup
	loading.Go(func() { _, _, _ = load(root) }) // who needs it gets the error too
	return func() {
		loading.Wait()
		forget()
	}
}

// RunCapture executes the capture command with the provided flags.
//
// The algorithm:
//  1. Emit phase("capture")
//  2. Enumerate winget-managed packages via winget export
//  3. Convert snapshot apps to manifest app entries
//  4. Filter runtime packages and store IDs
//  5. If --update and --manifest: merge with existing manifest
//  6. If --sanitize: strip underscore fields, sort by id
//  7. Determine output path and write manifest (.jsonc)
//  8. Verify file exists and is non-empty (INV-CAPTURE-2)
//  9. Load module catalog and match against captured apps
//  10. Non-sanitized: create zip bundle, populate config module fields
//  11. Emit artifact and summary events
func RunCapture(flags CaptureFlags) (interface{}, *envelope.Error) {
	// A portable export cannot promise both a preference and an inventory-only
	// or third-party artifact. Updating a full bundle would silently drop files.
	if flags.Portable && (flags.Sanitize || flags.Share || flags.Update) {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Use --portable for a new personal transfer without --sanitize, --share or --update.")
	}
	// A file for others holds nothing of an earlier save, such as what the person left out.
	if flags.Update && flags.Share {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--share and --update cannot be combined: a file for others takes nothing from an earlier save.").
			WithRemediation("Run capture --share --only <ids> without --update.")
	}
	if flags.Update && flags.Sanitize {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--sanitize and --update cannot be combined: a list for others takes nothing from an earlier save.").
			WithRemediation("Run capture --sanitize without --update.")
	}
	if shareErr := validateShareFlags(flags); shareErr != nil {
		return nil, shareErr
	}
	runID := buildRunID("capture")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")
	if currentValidationMode != nil {
		targets := []validationProductionSandboxTarget{validationSandboxTarget("capture.output", resolveOutputPath(flags))}
		if flags.Manifest != "" {
			targets = append(targets, validationSandboxTarget("capture.update", flags.Manifest))
		}
		if validationErr := preflightActiveValidationSandboxPaths(targets...); validationErr != nil {
			return nil, validationErr
		}
	}

	// --- 1. Emit phase event (first event per event-contract.md) ---
	emitter.EmitPhase("capture")
	flags.first = startFirstLook(flags, emitter, "capture")
	defer flags.first.end()

	release, busy := usePackageManagers(emitter, "capture")
	if busy != nil {
		return nil, busy
	}
	defer release()
	defer loadCatalogBeside(flags)()

	// --- 2 and 3. Read what is installed ---
	if flags.updates() {
		if save, err := loadManifest(flags.Manifest); err == nil { // readSaveToUpdate reports the error
			flags.savedFromStore = hasStoreApp(save)
		}
	}
	reading, readErr := readInstalledApps(&flags, emitter)
	flags.first.end()
	if readErr != nil {
		return nil, readErr
	}
	if reading.backend != "" {
		return captureRealizerApps(flags, reading, emitter)
	}
	captured, storeApps, copies, warnings := reading.apps, reading.storeApps, reading.copies, append(reading.warnings, reading.provenance...)
	flags.incompleteInventory = flags.incompleteInventory || len(reading.provenance) > 0
	flags.unowned = reading.unowned
	skipped := reading.runtimes + len(storeApps)
	totalFound := len(captured) + skipped

	// Apply --only here, after IDs are final and before everything downstream.
	//
	// After ID assignment because the dedup suffixing above produces the IDs a
	// user actually sees and selects by. Before the --update merge below because
	// "capture --only git-git --update" must ADD git-git to an existing manifest,
	// not truncate that manifest to git-git — filtering the newly discovered set
	// pre-merge gives the former, post-merge would silently destroy the rest.
	//
	// One insertion point then scopes duplicate warnings, pin warnings, item
	// events, counts, the manifest write, and module matching alike.
	totalDetected, onComputer := len(captured), asDetected(captured)
	links := readLinkedApps()
	flags.links = links
	// --- 4. If --update and --manifest: read the existing manifest ---
	earlier, update := &manifest.Manifest{}, (*saveUpdate)(nil)
	if flags.updates() {
		var updateErr *envelope.Error
		if update, updateErr = readSaveToUpdate(&flags, reading); updateErr != nil {
			return nil, updateErr
		}
		earlier = update.c.save
		captured, onComputer = update.detected, slices.Clone(update.detected)
		totalFound += len(captured) - totalDetected
		totalDetected = len(captured)
	}
	linked := links.candidates(&flags, captured, earlier)
	totalFound, totalDetected = totalFound+len(linked), totalDetected+len(linked)
	packages := onComputer
	onComputer = slices.Concat(onComputer, linked)
	selection, selectedApps, onlyErr := validateCaptureOnlyWithSettings(flags.Only, slices.Concat(captured, linked), update.withTokens(nil), nil)
	if onlyErr != nil {
		return nil, flags.sayUnowned(onlyErr)
	}
	captured, chosen := splitLinked(selectedApps)
	// Deselected apps count as skipped so totalFound == included + skipped still
	// holds. totalFound stays pre-filter: it reports what is on the machine, which
	// is what makes the subset visible as a subset.
	skipped += totalDetected - len(selectedApps)
	if update != nil {
		captured = update.join(captured)
	}
	captured = links.join(captured, chosen)

	// After the merge, so --exclude also takes out what only the earlier capture
	// has. The warnings and the item events below then skip an excluded app.
	merged := captured
	beside := update.beside()
	everything := withoutLinked(slices.Concat(merged, beside))
	flags.owners = newSettingsOwners(flags, selection, withoutLinked(merged), beside, packages, copies, earlier)
	captured, excludeErr := leaveOut(&flags, onComputer, merged, nil, earlier, update)
	if excludeErr != nil {
		return nil, excludeErr
	}
	for _, app := range captured {
		if app.likeness != "" {
			update.warn("matched_by_likeness", app, app.likeness)
		}
	}
	reported := reported(selectedApps, captured)
	looks := startLooks(flags, captured)
	defer looks.end()
	skipped += len(selectedApps) - len(reported)

	warnings = append(warnings, possibleDuplicateWarnings(withoutLinked(reported))...)
	warnings = append(warnings, links.warnings(captured, chosen, flags.exclusion)...)
	if flags.Pin {
		storeCount := 0
		for _, app := range reported {
			if effectiveCapturedSource(app) == packagesource.MSStore {
				storeCount++
			}
		}
		if storeCount > 0 {
			warnings = append(warnings, CommandWarning{Code: "store_version_unpinned", Message: fmt.Sprintf("%d Microsoft Store package(s) were captured without exact version pins", storeCount), Driver: "winget", Source: packagesource.MSStore})
		}
	}
	if flags.Pin && !captureHasAnyVersion(reported) && flags.Events != "jsonl" {
		fmt.Fprintln(os.Stderr, "Warning: --pin requested but installed-package enumeration exposed no versions; the manifest will be written without pins.")
	}

	// --- 5. Emit item events for each included app ---
	for _, app := range reported {
		ref, driver := app.Refs["windows"], effectiveCaptureDriver(app.Driver)
		if app.linked {
			ref, driver = app.ID, "manual"
		}
		emitDetected(emitter, app, ref, driver, cmp.Or(app.Name, app.ID))
	}

	included := len(captured)

	// --- 6. Sanitize ---
	var outputApps interface{}
	if flags.Sanitize || flags.Portable {
		sorted := make([]cleanApp, len(captured))
		for i, app := range captured {
			sorted[i] = cleanApp{
				ID:      app.ID,
				Refs:    app.Refs,
				Driver:  app.Driver,
				Source:  app.Source,
				Version: app.Version,
			}
			if app.linked { // an address without a login and a place that is the same for everybody
				sorted[i].Name, sorted[i].Manual, sorted[i].Download = app.Name, app.Manual, app.Download
			}
			if !flags.Portable {
				sorted[i].Fingerprint = app.Fingerprint
			}
		}
		sort.Slice(sorted, func(i, j int) bool {
			return sorted[i].ID < sorted[j].ID
		})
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

	// --- 7. Determine output path ---
	outputPath := resolveOutputPath(flags)

	// Determine manifest name.
	manifestName := "captured"
	if flags.Name != "" {
		manifestName = flags.Name
	} else if flags.Profile != "" {
		manifestName = flags.Profile
	}

	flags.unread = reading.unreadBeside(merged, earlier)
	missing := reading.missing()
	flags.ownerless = placesBeside(sourcePlaces(missing), slices.Concat(merged, flags.exclusion.unowned), earlier)
	warnings = append(warnings, reading.warnUnowned(missing, slices.Concat(merged, flags.exclusion.unowned), earlier, update == nil)...)
	found := slices.Concat(onComputer, storeApps)
	if update != nil {
		var unsure []CommandWarning
		found, unsure = update.record(storeApps)
		found = append(found, matching(linked, flags.exclusion.names)...)
		flags.ownerless = append(flags.ownerless, update.ownerless...)
		warnings = append(warnings, unsure...)
	}
	found = append(found, flags.exclusion.unowned...)

	// Build the output manifest.
	capturedTimestamp := time.Now().UTC().Format(time.RFC3339)
	outManifest := captureManifestOutput{
		CaptureOS:     captureGOOSFn(),
		AdditiveOnly:  flags.incompleteInventory || flags.Only != "" || flags.exclusion.partial() || update.partial(),
		Version:       1,
		Name:          manifestName,
		Captured:      capturedTimestamp,
		Apps:          outputApps,
		CaptureRecord: captureRecord(flags, found, captured, earlier),
	}
	reading.nameUnreadUninstallEntries(outManifest.UnreadApps, flags.ownerless)
	warnings = append(warnings, update.joined(captured, outManifest.LeftOut)...)

	warnings = append(warnings, capturePortable(flags, everything, &outManifest, earlier.Settings, copies)...)
	warnings = append(warnings, flags.owners.warnNotRead(flags, warnings)...)
	added, keepPlaces := captureAdditions(flags, selection, withoutLinked(selectedApps), earlier, &outManifest)
	warnings = append(warnings, added...)
	homeFiles, logins := homeWithoutLogins(onlyHomeFiles(earlier.HomeManager)) // a save of Windows has no Home Manager
	warnings = slices.Concat(warnings, logins, droppedHomeFiles(homeFiles, nil, nil))
	flags.exclusion.settle(&outManifest)
	// Write manifest as pretty-printed JSON (JSONC-compatible).
	data, marshalErr := jsontext.MarshalIndent(outManifest, "  ")
	if marshalErr != nil {
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			fmt.Sprintf("Failed to marshal manifest: %v", marshalErr),
		)
	}

	read, keep := update.toRead(everything)
	mustHold := flags.exclusion.active() && len(captured) == 0 && len(outManifest.Settings) == 0 && len(outManifest.Additions) == 0
	if mustHold && (flags.Sanitize || flags.Portable) {
		return nil, nothingLeft(flags)
	}
	var preparedCapture *captureConfigPreparation
	if currentValidationMode != nil && flags.Sanitize {
		if validationErr := gateActiveValidationMutation(); validationErr != nil {
			return nil, validationErr
		}
	} else if !flags.Sanitize {
		absoluteManifest, absErr := filepath.Abs(outputPath)
		if absErr != nil {
			return nil, validationPreflightFailureEnvelope(currentValidationSession, "capture.output", "materialized-path")
		}
		preparationRequest := captureConfigFinalizeRequest{
			Flags: flags, ManifestPath: absoluteManifest,
			Apps: read, Keep: keep, Platform: captureGOOSFn(), Selection: selection, ValidationContext: currentValidationMode,
		}
		var prepareErr error
		preparedCapture, prepareErr = prepareCaptureConfig(preparationRequest)
		if prepareErr != nil {
			if selectionErr, ok := asCaptureSelectionError(prepareErr); ok {
				return nil, selectionErr
			}
			return nil, envelope.NewError(envelope.ErrCaptureFailed, fmt.Sprintf("Failed to plan capture bundle: %v", prepareErr))
		}
		if validationErr := preflightPreparedCaptureConfig(preparationRequest, preparedCapture); validationErr != nil {
			return nil, validationErr
		}
	}

	// Ensure parent directory exists.
	dir := filepath.Dir(outputPath)
	if dir != "" && dir != "." {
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

	if mustHold || keep != nil || currentValidationMode == nil && !flags.Sanitize {
		// The save can still turn out empty or be refused, and then nothing may be written, whatever
		// its name. It can also be the file that the kept settings come from.
		file, tempErr := intermediateManifest(outputPath)
		if tempErr != nil {
			return nil, tempErr
		}
		outputPath = file
		defer os.Remove(file)
	}
	if writeErr := os.WriteFile(outputPath, data, 0644); writeErr != nil {
		return nil, envelope.NewError(
			envelope.ErrManifestWriteFailed,
			fmt.Sprintf("Failed to write manifest file: %v", writeErr),
		).WithRemediation("Check directory permissions and ensure the path is writable.")
	}

	// --- 8. INV-CAPTURE-2: Verify file exists and is non-empty ---
	fileInfo, statErr := os.Stat(outputPath)
	if statErr != nil || fileInfo.Size() == 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestWriteFailed,
			"Manifest file is empty or does not exist after write.",
		).WithRemediation("Check disk space and directory permissions.")
	}

	// Resolve to absolute path for the artifact event.
	absPath, absErr := filepath.Abs(outputPath)
	if absErr != nil {
		absPath = outputPath
	}

	// --- 9. Build appsIncluded with package-manager provenance ---
	appsIncluded := buildAppsIncluded(captured, nil)

	// --- 10. Plan config capture and publish one canonical artifact ---
	finalization, finalizeErr := finalizeCaptureConfig(captureConfigFinalizeRequest{
		Flags: flags, ManifestPath: absPath,
		Apps:              read,
		Looks:             looks.all,
		Keep:              keep,
		Platform:          captureGOOSFn(),
		Selection:         selection,
		Prepared:          preparedCapture,
		MustHold:          mustHold,
		ValidationContext: currentValidationMode,
		OnStage: func(stage bundle.Stage) {
			emitter.EmitProgress("capture", string(stage))
		},
	})
	if mustHold && errors.Is(finalizeErr, bundle.ErrNothingCaptured) {
		return nil, nothingLeft(flags)
	}
	if finalizeErr != nil {
		if selErr, ok := asCaptureSelectionError(finalizeErr); ok {
			return nil, selErr
		}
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

	if finalization.CatalogUnavailable {
		warnings = append(warnings, captureCatalogUnavailableWarning())
	}
	warnings = append(warnings, finalization.Warnings...)
	warnings = append(warnings, flags.exclusion.warnings(finalization.ConfigModules, outManifest.Settings)...)
	warnings = withLosses(warnings, reading, flags, finalization)

	// --- 11. Emit artifact and summary events ---
	emitter.EmitArtifact("capture", "manifest", finalization.OutputPath)
	emitter.EmitSummary("capture", totalFound, included, skipped, 0)

	result := &CaptureResult{
		namesLeftOut:         len(outManifest.LeftOut) > 0,
		AppsIncluded:         withSettingIDs(appsIncluded, outManifest.Settings),
		Additions:            outManifest.Additions,
		ConfigModules:        finalization.ConfigModules,
		PrivateContent:       withHome(finalization.PrivateContent, outManifest.HomeManager),
		ConfigModuleMap:      finalization.ConfigModuleMap,
		PackageModuleMap:     finalization.PackageModuleMap,
		Warnings:             warnings,
		OutputPath:           finalization.OutputPath,
		OutputFormat:         finalization.OutputFormat,
		ConfigsIncluded:      finalization.ConfigsIncluded,
		ConfigsSkipped:       finalization.ConfigsSkipped,
		ConfigsCaptureErrors: finalization.ConfigsCaptureErrors,
		Sanitized:            flags.Sanitize,
		IsExample:            false,
		Counts: CaptureCountsFull{
			FilteredRuntimes:       reading.runtimes,
			Included:               included,
			TotalFound:             totalFound,
			SensitiveExcludedCount: finalization.SensitiveExcluded,
			FilteredStoreApps:      len(storeApps),
			Skipped:                skipped,
		},
		Manifest: CaptureManifest{
			Name: manifestName,
			Path: finalization.OutputPath,
		},
		BundleSchemaVersion: generationBundleSchemaVersion(finalization),
		ManifestVersion:     generationManifestVersion(finalization),
		CaptureWarnings:     finalization.CaptureWarnings,
		ConfigCapture:       captureConfigResultSummary(finalization),
	}
	nameOwners(result, captured, outManifest.Settings, flags, finalization.Catalog, exactNames(onComputer, nil))
	return result, nil
}

// captureMetadataFromBundleReport translates the authoritative schema-v1
// collection report into the legacy public capture-envelope fields.
func captureMetadataFromBundleReport(report bundle.BundleReport, existingErrors []string) (
	results []CaptureModuleResult,
	included []string,
	skipped []string,
	captureErrors []string,
	sensitiveExcluded int,
) {
	captureErrors = append(captureErrors, existingErrors...)
	captureErrors = append(captureErrors, report.Metadata.CaptureWarnings...)
	included = append(included, report.Metadata.ConfigModulesIncluded...)
	skipped = append(skipped, report.Metadata.ConfigModulesSkipped...)
	sensitiveExcluded = report.SensitiveExcludedCount

	for _, mod := range report.Modules {
		results = append(results, CaptureModuleResult{
			ID:             mod.ID,
			AppID:          mod.AppID,
			DisplayName:    mod.DisplayName,
			WingetRefs:     safeStringSlice(mod.WingetRefs),
			ChocolateyRefs: safeStringSlice(mod.ChocolateyRefs),
			Paths:          safeStringSlice(mod.Paths),
			FilesCaptured:  mod.FilesCaptured,
			Status:         mod.Status,
			NeverShared:    bundle.ShareModuleDenied(mod.ID),
			Warnings:       safeStringSlice(mod.Warnings),
			Errors:         safeStringSlice(mod.Errors),
		})
	}
	return
}

// buildModuleMatchApps keeps desired manifest pins separate from runtime
// installed-version evidence. Matchers see the current detected version and
// backend, while desired-only update entries remain explicitly not installed.
func buildModuleMatchApps(apps []capturedApp) []manifest.App {
	result := make([]manifest.App, 0, len(apps))
	for _, app := range apps {
		driver := app.Driver
		installedVersion := ""
		if app.Installed {
			installedVersion = app.InstalledVersion
			if driver == "" {
				driver = app.Backend
			}
		}
		result = append(result, manifest.App{
			ID:               app.ID,
			Refs:             app.Refs,
			Driver:           driver,
			Source:           app.Source,
			Version:          installedVersion,
			Installed:        app.Installed,
			InstalledVersion: installedVersion,
			Backend:          app.Backend,
			DisplayName:      app.Name,
			Fingerprint:      app.Fingerprint,
			InSave:           app.ofSave,
		})
	}
	return result
}

// buildAppsIncluded converts internal captured apps to the CaptureApp slice
// expected by the GUI. Display names are looked up in displayNameMap (winget
// ID -> display name). If a display name is not in the map, the name captured
// at snapshot time (_name field) is used.
func buildAppsIncluded(apps []capturedApp, displayNameMap map[string]string) []CaptureApp {
	result := make([]CaptureApp, 0, len(apps))
	for _, ca := range apps {
		wingetID := ca.Refs["windows"]
		if wingetID == "" {
			wingetID = ca.ID
		}
		entry := CaptureApp{
			Source:     effectiveCapturedSource(ca),
			ID:         wingetID,
			ManifestID: ca.ID,
		}
		if ca.linked {
			entry.Source = "manual"
		}
		name := displayNameMap[wingetEvidenceKey(wingetID)]
		if name == "" {
			// Keep this helper compatible with direct callers that supply an
			// exact-cased map rather than capture's normalized evidence map.
			name = displayNameMap[wingetID]
		}
		if name != "" {
			entry.Name = name
		} else if ca.Name != "" {
			entry.Name = ca.Name
		}
		result = append(result, entry)
	}
	return result
}

// buildPackageModuleMap exposes driver-qualified package-to-module ownership.
// Values are slices because multiple matched modules may intentionally attach
// configuration to the same package identity.
func buildPackageModuleMap(matchedModules []*modules.Module) map[string][]string {
	result := make(map[string][]string)
	chocolateyOwners := make(map[string]map[string]struct{})
	for _, mod := range matchedModules {
		if mod.IsSavedOn() { // its package here, and not those of Windows
			if p := mod.PlatformFor(mod.Platform); p != nil && p.Install != nil {
				key := cmp.Or(p.Install.Driver, "nix") + ":" + p.Install.Ref
				result[key] = append(result[key], mod.ID)
			}
			continue
		}
		for _, ref := range mod.Matches.Winget {
			key := "winget:" + ref
			result[key] = append(result[key], mod.ID)
		}
		for _, ref := range mod.Matches.Chocolatey {
			key := "chocolatey:" + strings.ToLower(strings.TrimSpace(ref))
			if chocolateyOwners[key] == nil {
				chocolateyOwners[key] = make(map[string]struct{})
			}
			chocolateyOwners[key][mod.ID] = struct{}{}
		}
	}
	for key, moduleIDs := range chocolateyOwners {
		for moduleID := range moduleIDs {
			result[key] = append(result[key], moduleID)
		}
	}
	for key := range result {
		sort.Strings(result[key])
	}
	return result
}

// buildConfigModuleMap builds a winget-ref to module-ID map from matched modules.
// Modules without winget refs are keyed by their module ID.
func buildConfigModuleMap(matchedModules []*modules.Module) map[string]string {
	m := make(map[string]string, len(matchedModules))
	for _, mod := range matchedModules {
		if mod.IsSavedOn() {
			continue // the map has packages of Windows only
		}
		if len(mod.Matches.Winget) > 0 {
			for _, wingetRef := range mod.Matches.Winget {
				m[wingetRef] = mod.ID
			}
		} else if len(mod.Matches.Chocolatey) == 0 {
			m[mod.ID] = mod.ID
		}
	}
	return m
}

// moduleDirName strips the "apps." prefix from a module ID to get the
// directory name used under configs/ in the bundle.
func moduleDirName(moduleID string) string {
	if strings.HasPrefix(moduleID, "apps.") {
		return moduleID[5:]
	}
	return moduleID
}

// safeStringSlice returns s as-is if non-nil, or an empty slice.
func safeStringSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// resolveOutputPath determines the output file path based on flags.
//
// Priority:
//  1. --profile: <ProfileDir>/<profile>.jsonc
//  2. --out: use as-is
//  3. Default: captured-<timestamp>.jsonc in current directory
func resolveOutputPath(flags CaptureFlags) string {
	if flags.Profile != "" {
		profileDir := resolveProfileDirFn()
		if profileDir != "" {
			return filepath.Join(profileDir, flags.Profile+".jsonc")
		}
	}

	if flags.Out != "" {
		return flags.Out
	}

	timestamp := time.Now().UTC().Format("20060102-150405")
	return fmt.Sprintf("captured-%s.jsonc", timestamp)
}

// wingetIDToManifestID converts a winget package ID to a manifest app ID.
// The ID is lowercased and dots are replaced with hyphens.
// Example: "Microsoft.VisualStudioCode" -> "microsoft-visualstudiocode"
func wingetIDToManifestID(wingetID string) string {
	return strings.ToLower(strings.ReplaceAll(wingetID, ".", "-"))
}

// wingetEvidenceKey normalizes only identity joins. Callers keep the original
// package ref for output and evidence because Winget identity is
// case-insensitive even though its display casing is useful provenance.
func wingetEvidenceKey(ref string) string {
	return strings.ToLower(strings.TrimSpace(ref))
}

// resolveStoreDisplayNamesFn returns a best-effort winget-ID → display-name map
// for Microsoft Store packages. It defaults to a single `winget list --source
// msstore` snapshot and is replaceable in tests.
var resolveStoreDisplayNamesFn = defaultResolveStoreDisplayNames

// defaultResolveStoreDisplayNames resolves friendly Store names from winget
// metadata in one non-interactive call. `winget list --source msstore` exposes
// the human name ("PowerToys (Preview) x64") keyed by the same product ID that
// `winget export` emits, so this recovers names that the concurrent enumeration
// evidence lost. It is best-effort: any failure yields an empty map and the
// caller keeps the raw ID. Entries whose name is missing or equals the ID carry
// no usable name and are dropped from the map.
func defaultResolveStoreDisplayNames(winget snapshot.Reader) map[string]string {
	apps, err := winget.List(packagesource.MSStore)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(apps))
	for _, app := range apps {
		id := strings.TrimSpace(app.ID)
		name := strings.TrimSpace(app.Name)
		if id == "" || name == "" || strings.EqualFold(name, id) {
			continue
		}
		names[wingetEvidenceKey(id)] = name
	}
	return names
}

// storeNameNeedsEnrichment reports whether a captured Store entry lacks a usable
// human name — either empty or the bare product ID. Community winget entries are
// never enriched.
func storeNameNeedsEnrichment(app capturedApp) bool {
	if effectiveCapturedSource(app) != packagesource.MSStore {
		return false
	}
	ref := strings.TrimSpace(app.Refs["windows"])
	name := strings.TrimSpace(app.Name)
	return name == "" || strings.EqualFold(name, ref)
}

// enrichStoreDisplayNames fills in human display names for Microsoft Store
// entries whose captured name is missing or is the raw product ID. Store names
// are normally merged from `winget list --source msstore` during enumeration,
// but another enumerator can leave the entry labelled with the bare ID (e.g.
// "XP89DCGQ3K6VLD" for PowerToys). This best-effort pass re-resolves those names
// from a single metadata call. It never fails capture, makes no winget call when no
// Store name is missing, and leaves the raw ID untouched when nothing resolves.
func enrichStoreDisplayNames(apps []capturedApp, flags CaptureFlags) {
	if flags.storeNamesAsked != nil && *flags.storeNamesAsked {
		return // it was asked as often as helps, and a second time-out costs a person minutes
	}
	needs := false
	for i := range apps {
		if storeNameNeedsEnrichment(apps[i]) {
			needs = true
			break
		}
	}
	if !needs {
		return
	}
	ctx, cancel := flags.sourceContext()
	defer cancel()
	names := resolveStoreDisplayNamesFn(flags.winget(ctx))
	if len(names) == 0 {
		return
	}
	for i := range apps {
		if !storeNameNeedsEnrichment(apps[i]) {
			continue
		}
		if name := names[wingetEvidenceKey(apps[i].Refs["windows"])]; name != "" {
			apps[i].Name = name
		}
	}
}
