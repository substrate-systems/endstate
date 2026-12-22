// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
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

// WarningOtherCopyInstalled reports an app that counts as installed through a
// package that its module does not name, so the run does not configure it.
const WarningOtherCopyInstalled = "other_copy_installed"

// WarningTwoCopiesInstalled reports an app that is there as a Flatpak, which has
// the preferences, and from another source.
const WarningTwoCopiesInstalled = "two_copies_installed"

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
// answered: a distribution manager (apt, dnf, pacman) or "flatpak". app.Copy has
// the details.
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
		if needFlatpak {
			catalog = hostCatalog(catalog, resolveRepoRootFn())
		}
		side, flatpakApps, rest, warnings = checkHostProvided(flatpakApps, rest, flatpakDrv, catalog)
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
// packages. The Flatpak comes first because a capture reads preferences from it
// when both are installed, and apply must write them there. Found apps leave the
// install lanes. Without an answer an app counts as not installed.
//
// catalog adds the packages that each app's own module names to those that the
// manifest carries: a capture records the names of its own system only.
func checkHostProvided(flatpakApps, rest []manifest.App, flatpakDrv driver.Driver, catalog map[string]*modules.Module) (side sideLanes, flatpakLeft, restLeft []manifest.App, warnings []CommandWarning) {
	var refs []string
	for _, app := range flatpakApps {
		if flatpakDrv != nil && app.Refs["linux"] != "" {
			refs = append(refs, app.Refs["linux"])
		}
	}
	flatpaks, err := detectPackages(flatpakDrv, refs)
	if err != nil {
		warnings = append(warnings, CommandWarning{Code: WarningHostCheckUnavailable,
			Message: "Endstate could not ask Flatpak which apps are installed: " + err.Error() + ". A Flatpak could not be ruled out. This run treats an app that Flatpak did not report as not installed."})
	}
	owners := installingModules(catalog)
	asked := make([]manifest.App, 0, len(flatpakApps)+len(rest))
	for _, app := range append(slices.Clone(flatpakApps), rest...) {
		app.Equivalents = withModuleNames(app.Equivalents, owners.of(app))
		asked = append(asked, app)
	}
	packages, manager, err := distributionCopies(asked)
	if err != nil && slices.ContainsFunc(asked, func(app manifest.App) bool {
		return len(app.Equivalents) > 0 && packages[app.ID].Package == "" && !flatpaks[app.Refs["linux"]].Installed
	}) {
		message := "The host package check is unavailable on this distribution, so host-provided apps were not detected: " + err.Error()
		if !errors.Is(err, distro.ErrUnavailable) {
			message = "Endstate could not ask the distribution which packages are installed: " + err.Error() + ". A copy from the distribution could not be ruled out. This run treats an app that the distribution did not report as not installed."
		}
		warnings = append(warnings, CommandWarning{Code: WarningHostCheckUnavailable, Message: message})
	}
	side.flatpaks = map[string]flatpakApp{}
	keep := func(apps []manifest.App) (left []manifest.App) {
		for _, app := range apps {
			m, found, installed := owners.of(app), packages[app.ID], flatpaks[app.Refs["linux"]]
			p := m.PlatformFor(modules.PlatformLinux)
			isFlatpak := p != nil && p.Install.Driver == "flatpak"
			if isFlatpak {
				side.flatpaks[app.ID] = flatpakApp{module: m, beside: cmp.Or(found.Name, unmanagedCopy(p.OtherCopies)),
					choice: cmp.Or(app.ChoiceKey, modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs["linux"]))}
			}
			switch {
			case installed.Installed:
				app.Copy = manifest.InstalledCopy{Version: installed.Version}
				side.hostProvided = append(side.hostProvided, hostProvidedApp{app: app, via: "flatpak"})
			case found.Package != "":
				app.Copy = found
				side.hostProvided = append(side.hostProvided, hostProvidedApp{app: app, via: string(manager)})
				if isFlatpak && !slices.Contains(m.SourceIdentities(), found.Package) && len(m.PortableSettings)+len(p.Restore) > 0 {
					warnings = append(warnings, unnamedPackageWarning(app, m))
				}
			default:
				left = append(left, app)
			}
		}
		return left
	}
	flatpakLeft = keep(flatpakApps)
	restLeft = keep(rest)
	return side, flatpakLeft, restLeft, warnings
}

// unnamedPackageWarning says why an app whose package name only the manifest
// carries is neither installed nor given preferences. Another program can have
// that name, so only a module says that a package's files are the app's.
func unnamedPackageWarning(app manifest.App, m *modules.Module) CommandWarning {
	return CommandWarning{Code: WarningOtherCopyInstalled, ModuleID: m.ID,
		Message: fmt.Sprintf("%[1]s counts as installed because %[2]s is, so Endstate installs no other copy. It does not know where that package keeps its settings, so it writes no preferences of %[1]s. To use the Flatpak, run \"flatpak install flathub %[3]s\", then apply again.", m.DisplayName, app.Copy.Name, app.Refs["linux"])}
}

// flatpakApp is an app of the run that a module installs as a Flatpak.
type flatpakApp struct {
	module *modules.Module
	beside string // the name of a copy from another source, such as "the snap code"
	choice string // the app's key in a choices file
}

// copyWarnings says of each app with a second copy that this run installed its
// Flatpak or gave it the preferences, or with ahead that it will. wrote has the
// modules whose preferences the run writes.
func (side sideLanes) copyWarnings(actions []ApplyAction, wrote map[string]bool, ahead bool) (out []CommandWarning) {
	for _, a := range actions {
		app := side.flatpaks[a.ID]
		installs := a.isThere(ahead) && a.Status != driver.StatusPresent
		if app.beside == "" || !installs && (a.Driver != "flatpak" || !wrote[app.module.ID]) {
			continue
		}
		with := func(preferences string) string {
			if wrote[app.module.ID] {
				return preferences
			}
			return ""
		}
		var message string
		switch {
		case installs && ahead:
			message = "%s is already installed as %s. Endstate will install its Flatpak beside it" + with(" and write the preferences there") +
				". To leave the app and its preferences out, apply with a choices file that sets \"skip\": true for " + strconv.Quote(app.choice) + "."
		case installs:
			message = "%s was already installed as %s. Endstate installed its Flatpak beside it" + with(" and wrote the preferences there. The other copy keeps its own") + "."
		case ahead:
			message = "%s is installed as a Flatpak and as %s. The preferences will go to the Flatpak. The other copy keeps its own."
		default:
			message = "%s is installed as a Flatpak and as %s. The preferences went to the Flatpak. The other copy keeps its own."
		}
		out = append(out, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: app.module.ID, Message: fmt.Sprintf(message, app.module.DisplayName, app.beside)})
	}
	return out
}

// placeFiles makes the whole files of the run's Flatpak apps follow the install
// step: they go to the copy that is there, and stay out when there is none or
// when the module does not name it.
func (side sideLanes) placeFiles(lanes []configRestoreLegacyLane, actions []ApplyAction, ahead bool) {
	home, _ := os.UserHomeDir()
	for _, a := range actions {
		app, ok := side.flatpaks[a.ID]
		if !ok {
			continue
		}
		i := slices.IndexFunc(lanes, func(lane configRestoreLegacyLane) bool { return lane.moduleID == app.module.ID && lane.selected })
		switch {
		case i < 0:
		case !a.isThere(ahead) || a.Copy.Package != "" && !slices.Contains(app.module.SourceIdentities(), a.Copy.Package):
			lanes[i].selected, lanes[i].reason = false, planner.ReasonTargetNotDetected
		case a.Copy.Package != "":
			for j := range lanes[i].restoreEntries {
				target := &lanes[i].restoreEntries[j].Target
				if personal, ok := portable.PersonalPath(home, strings.TrimPrefix(*target, "~/")); ok {
					*target = personal
				}
			}
		}
	}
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

// unmanagedCopy names a copy of an app that neither Flatpak nor the distribution
// lists, and is empty without one. It decides nothing but the text of a warning.
// An AppImage or an unpacked archive can be anywhere, so it leaves no sign.
func unmanagedCopy(copies *modules.OtherCopies) string {
	if copies == nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	at := func(paths ...string) bool {
		return slices.ContainsFunc(paths, func(path string) bool {
			_, err := os.Stat(filepath.FromSlash(path))
			return err == nil
		})
	}
	switch {
	case copies.Snap != "" && at(hostRoot+"/snap/"+copies.Snap+"/current", hostRoot+"/var/lib/snapd/snap/"+copies.Snap+"/current"):
		return "the snap " + copies.Snap
	case copies.Nix != "" && at(home+"/.nix-profile/bin/"+copies.Nix, home+"/.local/state/nix/profile/bin/"+copies.Nix,
		hostRoot+"/etc/profiles/per-user/"+os.Getenv("USER")+"/bin/"+copies.Nix, hostRoot+"/run/current-system/sw/bin/"+copies.Nix):
		return "the Nix program " + copies.Nix
	case copies.Folder != "" && at(home+"/"+copies.Folder):
		return "the vendor's own copy in ~/" + copies.Folder
	}
	return ""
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
