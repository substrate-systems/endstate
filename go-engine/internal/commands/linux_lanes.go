// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// ReasonHostProvided marks an app the host's own package manager or a Flatpak
// installation already provides. Apply installs nothing for it and verify
// reports it satisfied.
const ReasonHostProvided = "host_provided"

// WarningHostCheckUnavailable reports that the read-only host check could not
// run (unsupported distribution or missing query tool). Apply continues.
const WarningHostCheckUnavailable = "host_check_unavailable"

// WarningOtherCopyInstalled reports an app that is there from a source that
// Endstate does not manage, so the run neither installs nor configures it.
const WarningOtherCopyInstalled = "other_copy_installed"

// errNoFlatpakDriver means the host is not Linux, so the Flatpak lane has no
// driver at all.
var errNoFlatpakDriver = errors.New("flatpak driver unavailable on this host")

// newFlatpakDriverFn resolves the Flatpak driver: errNoFlatpakDriver off
// Linux, flatpak.ErrFlatpakNotAvailable when the binary is missing.
var newFlatpakDriverFn = func() (driver.Driver, error) {
	d, err := platformBackendsFor(hostOSFn()).ResolveDriver("flatpak")
	if err != nil {
		return nil, errNoFlatpakDriver
	}
	if _, err := exec.LookPath("flatpak"); err != nil {
		return nil, flatpak.ErrFlatpakNotAvailable
	}
	return d, nil
}

// hostPackages is the read-only view of the distribution manager the host
// check needs. *distro.Host satisfies it.
type hostPackages interface {
	Manager() (distro.Manager, error)
	Installed(m distro.Manager, names []string) (map[string]string, error)
	ManualInstalls(m distro.Manager) ([]string, error)
}

// newHostPackagesFn is the seam for the distribution manager.
var newHostPackagesFn = func() hostPackages { return distro.New() }

// hostProvidedApp is an app the host already provides, with the source that
// answered: a distribution manager (apt, dnf, pacman), "flatpak", or a source
// that Endstate does not manage (snap, nix, vendor). app.Copy has the details.
type hostProvidedApp struct {
	app manifest.App
	via string
}

// partitionFlatpakApps splits driver:"flatpak" apps from the rest. It runs
// before partitionRealizerLanes, which would otherwise treat them as an
// unsupported driver.
func partitionFlatpakApps(apps []manifest.App) (flatpakApps, rest []manifest.App) {
	for _, app := range apps {
		if strings.EqualFold(strings.TrimSpace(app.Driver), "flatpak") {
			flatpakApps = append(flatpakApps, app)
		} else {
			rest = append(rest, app)
		}
	}
	return flatpakApps, rest
}

// resolveLinuxSideLanes splits the Flatpak lane and the host-provided apps off
// a realizer run's apps. It returns the side lanes, the apps left for the
// Nix and Brew lanes, and any warning for the envelope. Off Linux it only
// routes Flatpak apps to a lane that skips them visibly.
func resolveLinuxSideLanes(apps []manifest.App, catalog map[string]*modules.Module) (sideLanes, []manifest.App, []CommandWarning) {
	flatpakApps, rest := partitionFlatpakApps(apps)
	linux := hostOSFn() == "linux"

	var flatpakDrv driver.Driver
	unavailable := errNoFlatpakDriver.Error()
	needFlatpak := len(flatpakApps) > 0
	if needFlatpak {
		drv, err := newFlatpakDriverFn()
		switch {
		case err == nil:
			flatpakDrv = drv
		case linux:
			unavailable = flatpakMissingMessage()
		}
	}

	var side sideLanes
	var warnings []CommandWarning
	if linux {
		var provided []hostProvidedApp
		if needFlatpak {
			catalog = hostCatalog(catalog, resolveRepoRootFn())
		}
		provided, flatpakApps, rest, warnings = checkHostProvided(flatpakApps, rest, flatpakDrv, catalog)
		side.hostProvided = provided
		pending := rest[:0]
		for _, app := range rest {
			if app.Driver == modules.NativeDriver {
				side.hostProvided = append(side.hostProvided, hostProvidedApp{app: app, via: modules.NativeDriver})
			} else {
				pending = append(pending, app)
			}
		}
		rest = pending
	}
	if len(flatpakApps) > 0 {
		side.packages = append(side.packages, packageLaneSpec{
			driver: "flatpak", refKey: "linux", apps: flatpakApps, drv: flatpakDrv, unavailable: unavailable,
		})
	}
	return side, rest, warnings
}

// flatpakMissingMessage names the distribution's install command. Installing
// Flatpak needs root and Endstate never takes root, so the engine only says
// what to run.
func flatpakMissingMessage() string {
	manager, _ := newHostPackagesFn().Manager()
	return fmt.Sprintf("Flatpak is not installed; install it with `%s`, then re-run", distro.FlatpakInstallHint(manager))
}

// checkHostProvided runs the read-only host check: each Flatpak app against
// every Flatpak installation, then all of them against the distribution's
// packages, then the places where a copy is that Endstate does not manage. The
// Flatpak comes first because a capture reads preferences from it when both are
// installed, and apply must write them there. Found apps leave the install lanes.
//
// catalog adds the packages that each app's own module names to those that the
// manifest carries: a capture records the names of its own system only.
func checkHostProvided(flatpakApps, rest []manifest.App, flatpakDrv driver.Driver, catalog map[string]*modules.Module) (provided []hostProvidedApp, flatpakLeft, restLeft []manifest.App, warnings []CommandWarning) {
	var refs []string
	for _, app := range flatpakApps {
		if flatpakDrv != nil && app.Refs["linux"] != "" {
			refs = append(refs, app.Refs["linux"])
		}
	}
	flatpaks := map[string]driver.DetectResult{}
	if len(refs) > 0 {
		flatpaks = brewDetectBatch(flatpakDrv, refs)
	}
	owners := installingModules(catalog)
	asked := make([]manifest.App, 0, len(flatpakApps)+len(rest))
	undecided := false // an app that no Flatpak provides depends on the answer
	for _, app := range append(slices.Clone(flatpakApps), rest...) {
		app.Equivalents = withModuleNames(app.Equivalents, owners.of(app))
		undecided = undecided || len(app.Equivalents) > 0 && !flatpaks[app.Refs["linux"]].Installed
		asked = append(asked, app)
	}
	packages, manager, err := distributionCopies(asked)
	if err != nil && undecided {
		warnings = append(warnings, CommandWarning{Code: WarningHostCheckUnavailable,
			Message: "The host package check is unavailable on this distribution, so host-provided apps were not detected: " + err.Error()})
	}
	keep := func(apps []manifest.App) (left []manifest.App) {
		for _, app := range apps {
			m := owners.of(app)
			found, via := packages[app.ID], string(manager)
			// Another program can have that package name, so only a module says that
			// its files are the app's.
			unknown := found.Package != "" && portable.InFlatpak(m, modules.PlatformLinux) && !slices.Contains(m.SourceIdentities(), found.Package)
			if found.Package == "" {
				found, via = unmanagedCopy(m)
				unknown = found.Package != ""
			}
			if installed := flatpaks[app.Refs["linux"]]; installed.Installed {
				app.Copy = manifest.InstalledCopy{Version: installed.Version, Beside: found.Name}
				provided = append(provided, hostProvidedApp{app: app, via: "flatpak"})
				continue
			}
			if found.Package == "" || unknown && app.SecondCopy {
				left = append(left, app)
				continue
			}
			app.Copy = found
			provided = append(provided, hostProvidedApp{app: app, via: via})
			if unknown {
				warnings = append(warnings, secondCopyWarning(app, m))
			}
		}
		return left
	}
	flatpakLeft = keep(flatpakApps)
	restLeft = keep(rest)
	return provided, flatpakLeft, restLeft, warnings
}

// secondCopyWarning says why an app that is there from another source is neither
// installed nor given preferences, and which choice changes that.
func secondCopyWarning(app manifest.App, m *modules.Module) CommandWarning {
	key := app.ChoiceKey
	if key == "" {
		key = modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs[modules.PlatformLinux])
	}
	return CommandWarning{Code: WarningOtherCopyInstalled, ModuleID: m.ID,
		Message: fmt.Sprintf("%[1]s is already installed as %[2]s. Endstate writes no preferences for that copy and installs no second one. To install its Flatpak beside it and write them there, apply with a choices file that sets \"allowSecondCopy\": true for %[3]q.", m.DisplayName, app.Copy.Name, key)}
}

// installers finds the module that installs an app on Linux.
type installers map[string]*modules.Module

func installingModules(catalog map[string]*modules.Module) installers {
	found := installers{}
	for _, m := range catalog {
		if p := m.PlatformFor(modules.PlatformLinux); p != nil && p.Install != nil {
			found[modules.PackageIdentity(modules.PlatformLinux, p.Install.Driver, p.Install.Ref)] = m
		}
	}
	return found
}

// of gives the module that installs app as a Flatpak or that has preferences for
// it. Any other Nix package in a manifest is the person's own choice of source.
func (found installers) of(app manifest.App) *modules.Module {
	m := found[modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs[modules.PlatformLinux])]
	if m != nil && len(m.PortableSettings) == 0 && m.PlatformFor(modules.PlatformLinux).Install.Driver != "flatpak" {
		return nil
	}
	return m
}

// withModuleNames puts the distribution packages that m names before those that
// the manifest carries.
func withModuleNames(carried map[string][]string, m *modules.Module) map[string][]string {
	if m == nil {
		return carried
	}
	names := maps.Clone(m.PlatformFor(modules.PlatformLinux).Equivalents)
	if names == nil {
		return carried
	}
	for manager, more := range carried {
		names[manager] = append(slices.Clone(names[manager]), more...)
	}
	return names
}

// hostRoot holds the system's own directories. Tests replace it.
var hostRoot = "/"

// unmanagedCopy looks for m's app where neither Flatpak nor the distribution
// lists it, and gives the source that it comes from. An AppImage or an unpacked
// archive can be anywhere, so it leaves no sign to look for.
func unmanagedCopy(m *modules.Module) (found manifest.InstalledCopy, via string) {
	if m == nil || m.PlatformFor(modules.PlatformLinux).OtherCopies == nil {
		return found, ""
	}
	copies := m.PlatformFor(modules.PlatformLinux).OtherCopies
	home, _ := os.UserHomeDir()
	at := func(paths ...string) bool {
		return slices.ContainsFunc(paths, func(path string) bool {
			_, err := os.Stat(filepath.FromSlash(path))
			return err == nil
		})
	}
	switch {
	case copies.Snap != "" && at(hostRoot+"/snap/"+copies.Snap+"/current", hostRoot+"/var/lib/snapd/snap/"+copies.Snap+"/current"):
		via, found.Name = "snap", "the snap "+copies.Snap
	case copies.Nix != "" && at(home+"/.nix-profile/bin/"+copies.Nix, home+"/.local/state/nix/profile/bin/"+copies.Nix,
		hostRoot+"/etc/profiles/per-user/"+os.Getenv("USER")+"/bin/"+copies.Nix, hostRoot+"/run/current-system/sw/bin/"+copies.Nix):
		via, found.Name = "nix", "the Nix program "+copies.Nix
	case copies.Folder != "" && at(home+"/"+copies.Folder):
		via, found.Name = "vendor", "the vendor's own copy in ~/"+copies.Folder
	default:
		return found, ""
	}
	found.Package = portable.CopyOther
	return found, via
}

// distributionCopies finds, per app ID, the installed distribution package among
// the app's equivalents. An error leaves the packages unknown.
func distributionCopies(apps []manifest.App) (map[string]manifest.InstalledCopy, distro.Manager, error) {
	if !slices.ContainsFunc(apps, func(app manifest.App) bool { return len(app.Equivalents) > 0 }) {
		return nil, "", nil
	}
	host := newHostPackagesFn()
	manager, err := host.Manager()
	if err != nil {
		return nil, manager, err
	}
	names := map[string]bool{}
	for _, app := range apps {
		for _, name := range app.Equivalents[string(manager)] {
			names[name] = true
		}
	}
	if len(names) == 0 {
		return nil, manager, nil
	}
	installed, err := host.Installed(manager, sortedKeys(names))
	found := map[string]manifest.InstalledCopy{}
	for _, app := range apps {
		for _, name := range app.Equivalents[string(manager)] {
			if version, ok := installed[name]; ok && found[app.ID].Package == "" {
				found[app.ID] = manifest.InstalledCopy{Package: modules.InventoryIdentity(string(manager), name), Version: version,
					Name: "the " + string(manager) + " package " + name}
			}
		}
	}
	return found, manager, err
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func hostProvidedMessage(via string) string {
	return "Provided by the host (" + via + ")"
}

func hostItemRef(app manifest.App) string {
	return brewEventID(app.ID, app.Refs["linux"])
}

// hostLane reports host-provided apps inside a realizer apply: present in
// plan, skipped in apply (nothing to install), satisfied in verify. It records
// no provisioning generation because Endstate installed nothing.
type hostLane struct {
	apps    []hostProvidedApp
	emitter *events.Emitter
	actions []ApplyAction
}

func (l *hostLane) plan() (present, toInstall int) {
	l.actions = make([]ApplyAction, 0, len(l.apps))
	for _, hp := range l.apps {
		ref := hp.app.Refs["linux"]
		name := brewItemName(hp.app, ref)
		message := hostProvidedMessage(hp.via)
		l.actions = append(l.actions, ApplyAction{ID: hp.app.ID, Ref: refPtrOrNil(ref), Driver: hp.via, Copy: hp.app.Copy, Name: name,
			Status: driver.StatusPresent, Reason: ReasonHostProvided, Message: message})
		l.emitter.EmitItem(hostItemRef(hp.app), hp.via, driver.StatusPresent, ReasonHostProvided, message, name)
	}
	return len(l.apps), 0
}

func (l *hostLane) apply() (installed, skipped, failed int) { return 0, len(l.apps), 0 }

func (l *hostLane) verify() (pass, fail, skipped int) {
	for _, hp := range l.apps {
		ref := hp.app.Refs["linux"]
		l.emitter.EmitItem(hostItemRef(hp.app), hp.via, driver.StatusPresent, ReasonHostProvided, hostProvidedMessage(hp.via), brewItemName(hp.app, ref))
	}
	return len(l.apps), 0, 0
}

func (l *hostLane) laneActions() []ApplyAction { return l.actions }

func (l *hostLane) writeGeneration(string) error { return nil }

// verifySideLanes runs standalone verify over the side lanes. Host-provided
// apps pass with reason host_provided.
func verifySideLanes(side sideLanes, emitter *events.Emitter) (items []VerifyItem, pass, fail, skipped int) {
	for _, spec := range side.packages {
		laneItems, p, f, s := verifyPackageLane(spec, emitter)
		for i := range laneItems {
			if laneItems[i].Driver == "" {
				laneItems[i].Driver = spec.driver
			}
		}
		items = append(items, laneItems...)
		pass, fail, skipped = pass+p, fail+f, skipped+s
	}
	for _, hp := range side.hostProvided {
		ref := hp.app.Refs["linux"]
		name := brewItemName(hp.app, ref)
		message := hostProvidedMessage(hp.via)
		items = append(items, VerifyItem{Type: "app", ID: hp.app.ID, Ref: ref, Driver: hp.via, Copy: hp.app.Copy, Name: name,
			Status: "pass", Reason: ReasonHostProvided, Message: message})
		emitter.EmitItem(hostItemRef(hp.app), hp.via, driver.StatusPresent, ReasonHostProvided, message, name)
		pass++
	}
	return items, pass, fail, skipped
}

// planSideLanes runs the read-only plan over the side lanes.
func planSideLanes(side sideLanes, emitter *events.Emitter) (actions []planner.PlanAction, present, toInstall, skipped int) {
	for _, spec := range side.packages {
		laneActions, p, i := planPackageLane(spec, emitter)
		actions = append(actions, laneActions...)
		present, toInstall = present+p, toInstall+i
		skipped += len(laneActions) - p - i
	}
	for _, hp := range side.hostProvided {
		ref := hp.app.Refs["linux"]
		name := brewItemName(hp.app, ref)
		actions = append(actions, planner.PlanAction{Type: "app", ID: hp.app.ID, Ref: ref, Driver: hp.via, Copy: hp.app.Copy,
			CurrentStatus: "present", PlannedAction: "none", DisplayName: name})
		emitter.EmitItem(hostItemRef(hp.app), hp.via, "present", ReasonHostProvided, "none", name)
		present++
	}
	return actions, present, toInstall, skipped
}

// appendCommandWarnings adds warnings to an apply, verify or plan result.
func appendCommandWarnings(result interface{}, warnings []CommandWarning) {
	if len(warnings) == 0 {
		return
	}
	switch r := result.(type) {
	case *ApplyResult:
		r.Warnings = append(r.Warnings, warnings...)
	case *VerifyResult:
		r.Warnings = append(r.Warnings, warnings...)
	case *PlanResult:
		r.Warnings = append(r.Warnings, warnings...)
	}
}
