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
	"runtime"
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
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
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
	Owners(m distro.Manager, files []string) map[string][]string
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

// partitionFlatpakApps splits driver:"flatpak" apps from the rest. An app that the
// person installs on goos stays in the rest. It runs before partitionRealizerLanes,
// which would otherwise treat Flatpak apps as an unsupported driver.
func partitionFlatpakApps(apps []manifest.App, goos string) (flatpakApps, rest []manifest.App) {
	for _, app := range apps {
		if isFlatpakApp(app) && !installedByHand(app, goos) {
			flatpakApps = append(flatpakApps, app)
		} else {
			rest = append(rest, app)
		}
	}
	return flatpakApps, rest
}

func isFlatpakApp(app manifest.App) bool {
	return strings.EqualFold(strings.TrimSpace(app.Driver), "flatpak")
}

// resolveLinuxSideLanes splits the Flatpak lane and the host-provided apps off
// a realizer run's apps. It returns the side lanes, the apps left for the
// Nix and Brew lanes, and any warning for the envelope. outside has the apps from
// filesOutsideRun. Off Linux it only routes Flatpak apps to a lane that skips
// them visibly.
func resolveLinuxSideLanes(apps, outside []manifest.App, catalog map[string]*modules.Module) (sideLanes, []manifest.App, []CommandWarning) {
	flatpakApps, rest := partitionFlatpakApps(apps, hostOSFn())
	linux := hostOSFn() == "linux"

	var flatpakDrv driver.Driver
	unavailable := errNoFlatpakDriver.Error()
	needFlatpak := len(flatpakApps) > 0 || slices.ContainsFunc(outside, isFlatpakApp)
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
		if needFlatpak || len(outside) > 0 {
			catalog = hostCatalog(catalog, resolveRepoRootFn())
		}
		side, flatpakApps, rest, warnings = checkHostProvided(flatpakApps, rest, outside, flatpakDrv, catalog)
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
	how := "your distribution's package manager"
	if command := distro.FlatpakInstallHint(manager); command != "" {
		how = "`" + command + "`"
	}
	return "Flatpak is not installed; install it with " + how + ", then re-run"
}

// checkHostProvided runs the read-only host check: each Flatpak app against
// every Flatpak installation, then all of them against the distribution's
// packages. The Flatpak comes first because a capture reads preferences from it
// when both are installed, and apply must write them there. Found apps leave the
// install lanes. Without an answer an app counts as not installed.
//
// catalog adds the packages that each app's own module names to those that the
// manifest carries: a capture records the names of its own system only. The apps
// in outside get the same check and no lane.
func checkHostProvided(flatpakApps, rest, outside []manifest.App, flatpakDrv driver.Driver, catalog map[string]*modules.Module) (side sideLanes, flatpakLeft, restLeft []manifest.App, warnings []CommandWarning) {
	var refs []string
	for _, app := range slices.Concat(flatpakApps, outside) {
		if flatpakDrv != nil && isFlatpakApp(app) && app.Refs["linux"] != "" {
			refs = append(refs, app.Refs["linux"])
		}
	}
	flatpaks, err := detectPackages(flatpakDrv, refs)
	if err != nil {
		warnings = append(warnings, CommandWarning{Code: WarningHostCheckUnavailable,
			Message: "Endstate could not ask Flatpak which apps are installed: " + err.Error() + ". A Flatpak could not be ruled out. This run treats an app that Flatpak did not report as not installed."})
	}
	owners := installingModules(catalog)
	asked := make([]manifest.App, 0, len(flatpakApps)+len(rest)+len(outside))
	for _, app := range slices.Concat(flatpakApps, rest, outside) {
		app.Equivalents = withModuleNames(app.Equivalents, owners.of(app))
		asked = append(asked, app)
	}
	packages, manager, err := distributionCopies(asked)
	if err != nil && slices.ContainsFunc(asked, func(app manifest.App) bool {
		return len(app.Equivalents) > 0 && packages[app.ID].Package == "" && !flatpaks[app.Refs["linux"]].Installed
	}) {
		warnings = append(warnings, packageQueryWarning(err, missingAsAbsent))
	}
	side.catalog, side.flatpaks = catalog, map[string]flatpakApp{}
	split := func(apps []manifest.App) (there []hostProvidedApp, left []manifest.App) {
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
				there = append(there, hostProvidedApp{app: app, via: "flatpak"})
			case found.Package != "":
				app.Copy = found
				there = append(there, hostProvidedApp{app: app, via: string(manager)})
				if isFlatpak && !slices.Contains(m.SourceIdentities(), found.Package) && len(m.PortableSettings)+len(p.Restore)+len(m.Crossings(modules.PlatformLinux)) > 0 {
					warnings = append(warnings, unnamedPackageWarning(app, m))
				}
			default:
				left = append(left, app)
			}
		}
		return there, left
	}
	provided, flatpakLeft := split(flatpakApps)
	more, restLeft := split(rest)
	side.hostProvided = append(provided, more...)
	var missing []manifest.App
	side.outside, missing = split(outside)
	inNix := presentInNix(missing)
	for _, app := range missing {
		if inNix[app.ID] {
			side.outside = append(side.outside, hostProvidedApp{app: app, via: nixDriver})
		}
	}
	return side, flatpakLeft, restLeft, warnings
}

// markInstalledSuggestions says which suggestions this computer has, with the
// checks that a planned app gets and one query for each package manager. Without
// an answer a suggestion says nothing, because "not found" is no proof.
func markInstalledSuggestions(p *PlanResult, catalog map[string]*modules.Module) {
	if hostOSFn() != "linux" {
		return
	}
	suggested := map[string]manifest.App{}
	for _, a := range p.Actions {
		if a.Mapping != nil {
			for _, s := range a.Mapping.Suggestions {
				suggested[s.ID] = s.App
			}
		}
	}
	apps := make([]manifest.App, 0, len(suggested))
	for _, id := range slices.Sorted(maps.Keys(suggested)) {
		apps = append(apps, suggested[id])
	}
	here := presentOnLinux(apps, catalog)
	for _, a := range p.Actions {
		if a.Mapping != nil {
			for i := range a.Mapping.Suggestions {
				a.Mapping.Suggestions[i].Installed = here[a.Mapping.Suggestions[i].ID]
			}
		}
	}
}

// presentOnLinux gives the IDs of the apps that this Linux computer has, from any package manager.
func presentOnLinux(apps []manifest.App, catalog map[string]*modules.Module) map[string]bool {
	nameNativePackages(apps)
	flatpakApps, rest := partitionFlatpakApps(apps, "linux")
	var flatpakDrv driver.Driver
	if len(flatpakApps) > 0 {
		flatpakDrv, _ = newFlatpakDriverFn()
	}
	side, _, rest, _ := checkHostProvided(flatpakApps, rest, nil, flatpakDrv, catalog)
	here := map[string]bool{}
	for _, found := range side.hostProvided {
		here[found.app.ID] = true
	}
	maps.Copy(here, presentInNix(rest))
	return here
}

// markAppsOfSettings notes which rows for settings alone, or for a name alone, have their app on this Linux
// computer already, so that nobody is asked for it.
func markAppsOfSettings(mf *manifest.Manifest, catalog map[string]*modules.Module) {
	var asked []manifest.App
	for _, app := range mf.Apps {
		if p := catalog[cmp.Or(app.StandsFor, app.NamedLike)].PlatformFor(modules.PlatformLinux); app.OwnPackage != "" && (!app.AnotherMaker || app.SaidYes) && p != nil && p.Install != nil {
			asked = append(asked, manifest.App{ID: app.ID, Driver: p.Install.Driver, Refs: map[string]string{modules.PlatformLinux: p.Install.Ref}, Equivalents: p.Equivalents})
		}
	}
	if len(asked) == 0 {
		return
	}
	here := presentOnLinux(asked, catalog)
	mf.Apps = slices.Clone(mf.Apps)
	for i, app := range mf.Apps {
		mf.Apps[i].Installed = app.Installed || (app.StandsFor != "" || app.NamedLike != "" && (!app.AnotherMaker || app.SaidYes)) && here[app.ID]
	}
}

// nixDriver is the driver of the rows of Nix packages.
const nixDriver = "nix"

// presentInNix gives the IDs of the apps that the Nix profile of Endstate has. Without an
// answer it has none.
func presentInNix(apps []manifest.App) map[string]bool {
	here := map[string]bool{}
	var wanted []realizer.Installable
	for _, app := range apps {
		if app.Driver == "" {
			wanted = append(wanted, realizer.Installable{ID: app.ID, Ref: app.Refs["linux"]})
		}
	}
	if len(wanted) == 0 {
		return here
	}
	if rz, err := newRealizerFn(); err == nil {
		if diff, err := rz.Plan(wanted); err == nil {
			for _, found := range diff.Present {
				here[found.ID] = true
			}
		}
	}
	return here
}

// nameNativePackages gives each app that PackageKit installs the name of its
// package on this distribution.
func nameNativePackages(apps []manifest.App) {
	if !slices.ContainsFunc(apps, func(app manifest.App) bool { return app.Driver == modules.NativeDriver }) {
		return
	}
	release, err := hostReleaseFn()
	if err != nil {
		return
	}
	data, err := modules.LoadNative(resolveRepoRootFn())
	if err != nil {
		return
	}
	for i, app := range apps {
		if app.Driver == modules.NativeDriver {
			if target := data.Target(app.Refs["linux"], release, runtime.GOARCH); target.Architecture != "" {
				apps[i].Equivalents = map[string][]string{string(release.Manager): {target.Package}}
			}
		}
	}
}

// missingAsAbsent is what plan, apply and verify do after a failed package query.
const missingAsAbsent = "This run treats an app that the distribution did not report as not installed."

// packageQueryWarning says that err hides which distribution packages are
// installed. then is what the command makes of that.
func packageQueryWarning(err error, then string) CommandWarning {
	message := "Endstate could not ask the distribution which packages are installed: " + err.Error() + ". A copy from the distribution could not be ruled out. " + then
	if errors.Is(err, distro.ErrUnavailable) {
		message = "The host package check is unavailable on this distribution, so host-provided apps were not detected: " + err.Error()
	}
	return CommandWarning{Code: WarningHostCheckUnavailable, Message: message}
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
	for _, a := range side.withOutside(actions) {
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
			message = "%s is already installed as %s. Endstate will install its Flatpak beside it" + with(" and writes preferences only there") +
				". To leave the app and its preferences out, apply with a choices file that sets \"skip\": true for " + strconv.Quote(app.choice) + "."
		case installs:
			message = "%s was already installed as %s. Endstate installed its Flatpak beside it" + with(" and writes preferences only there") + "."
		default:
			// The rule, not a result: Endstate can refuse one preference and write the others.
			message = "%s is installed as a Flatpak and as %s. Endstate writes preferences only to the Flatpak."
		}
		out = append(out, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: app.module.ID, Message: fmt.Sprintf(message, app.module.DisplayName, app.beside)})
	}
	return out
}

// withOutside adds the copies of the apps outside of the run to its actions.
func (side sideLanes) withOutside(actions []ApplyAction) []ApplyAction {
	all := slices.Clone(actions)
	for _, hp := range side.outside {
		all = append(all, hp.action())
	}
	return all
}

// filesOutsideRun lists the apps whose whole files lanes carries and that no app
// of the run installs. It deselects the files of an app that the choices skip,
// which leave out its preferences too, and files from another system whose app the
// choices replace by another one.
func filesOutsideRun(lanes []configRestoreLegacyLane, run []manifest.App, placement *hostPlacement, catalog map[string]*modules.Module) (outside []manifest.App) {
	goos := hostOSFn()
	if goos != modules.PlatformLinux && goos != modules.PlatformWindows {
		return nil
	}
	if placement == nil {
		placement = &hostPlacement{}
	}
	owners := installingModules(catalog)
	for i := range lanes {
		m := lanes[i].placedModule(catalog, goos)
		if m == nil || !lanes[i].selected || slices.ContainsFunc(run, func(app manifest.App) bool {
			return goos == modules.PlatformLinux && owners.named(app) == m || goos != modules.PlatformLinux && m.Names(app, goos)
		}) {
			continue
		}
		if slices.ContainsFunc(placement.excluded, m.Owns) {
			lanes[i].selected = false
			continue
		}
		if lanes[i].crosses() && slices.ContainsFunc(placement.replaced, m.Owns) {
			lanes[i].selected, lanes[i].reason = false, planner.ReasonTargetNotDetected
			continue
		}
		if goos != modules.PlatformLinux {
			continue // only the run itself looks for apps there, so placeFiles finds no copy
		}
		p := m.PlatformFor(modules.PlatformLinux)
		outside = append(outside, manifest.App{ID: m.ID, Driver: p.Install.Driver, Refs: map[string]string{modules.PlatformLinux: p.Install.Ref}, Equivalents: p.Equivalents})
	}
	nameNativePackages(outside)
	return outside
}

// crosses reports whether lane has files that the catalogue placed (see takeSaved).
func (lane configRestoreLegacyLane) crosses() bool {
	return slices.ContainsFunc(lane.restoreEntries, func(entry manifest.RestoreEntry) bool { return entry.Place != "" })
}

// placedModule gives the module of lane when its files need a copy of the app that is there: a
// module that installs a Flatpak, and every one whose files an across entry names. The files
// of the others have one place, whatever copy is there. On Windows an app has one place, so only
// files from another system ask for the app.
func (lane configRestoreLegacyLane) placedModule(catalog map[string]*modules.Module, goos string) *modules.Module {
	m := catalog[lane.moduleID]
	if goos == modules.PlatformWindows {
		if lane.crosses() {
			return m
		}
		return nil
	}
	if p := m.PlatformFor(modules.PlatformLinux); lane.crosses() && p != nil && p.Install != nil {
		return m
	}
	return flatpakModule(catalog, lane.moduleID)
}

// flatpakModule gives the module with id when it installs its app as a Flatpak.
func flatpakModule(catalog map[string]*modules.Module, id string) *modules.Module {
	if p := catalog[id].PlatformFor(modules.PlatformLinux); p != nil && p.Install != nil && p.Install.Driver == "flatpak" {
		return catalog[id]
	}
	return nil
}

// placeFiles makes the whole files of an app that a module installs as a Flatpak
// follow the install step: they go to the copy that is there, the Flatpak first,
// and stay out without a copy that the module names. The files that an across entry names also
// wait for an app that has to be closed, and for its start while its older settings file has
// not moved, whatever system the save is from.
func (side sideLanes) placeFiles(lanes []configRestoreLegacyLane, actions []ApplyAction, ahead bool) {
	home, _ := os.UserHomeDir()
	running, goos := runningApps{}, hostOSFn()
	for i := range lanes {
		m := lanes[i].placedModule(side.catalog, goos)
		if m == nil || !lanes[i].selected {
			continue
		}
		there, inFlatpak := false, false
		for _, a := range side.withOutside(actions) {
			source := cmp.Or(a.Copy.Package, modules.PackageIdentity(goos, a.Driver, derefRef(a.Ref)))
			if (a.isThere(ahead) || ahead && a.arrives(side.nixSetupAvailable)) && slices.Contains(m.SourceIdentities(), source) {
				there, inFlatpak = true, inFlatpak || a.Copy.Package == "" && a.Driver == "flatpak"
			}
		}
		if !there {
			lanes[i].selected, lanes[i].reason = false, planner.ReasonTargetNotDetected
			continue
		}
		if lanes[i].crosses() {
			if state := running.state(side.catalog, goos, m.ID); state != "" {
				lanes[i].selected, lanes[i].reason = false, planner.ResolutionReason(state)
				continue
			}
			if goos == modules.PlatformLinux && portable.OlderFileWaits(home, m, inFlatpak) {
				lanes[i].waitForStart(m.DisplayName, "The next start of "+m.DisplayName+" takes over the settings of its older version, and only while its new folder has none.")
				continue
			}
		}
		if inFlatpak || goos != modules.PlatformLinux {
			continue
		}
		for j := range lanes[i].restoreEntries {
			entry := &lanes[i].restoreEntries[j]
			if personal, ok := personalTarget(home, entry.Target); ok {
				entry.Target, entry.TargetExpanded = personal, true
			}
		}
	}
}

// personalTarget gives the place outside of a Flatpak for a whole file whose
// target lies in the Flatpak's configuration directory. It looks nothing up.
func personalTarget(home, target string) (string, bool) {
	return portable.PersonalPath(home, strings.TrimPrefix(target, "~/"))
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
	m := found.named(app)
	if m != nil && len(m.PortableSettings) == 0 && m.PlatformFor(modules.PlatformLinux).Install.Driver != "flatpak" {
		return nil
	}
	return m
}

// named gives the module that installs the package of app.
func (found installers) named(app manifest.App) *modules.Module {
	return found[modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs[modules.PlatformLinux])]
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
				identity := modules.InventoryIdentity(string(manager), name)
				if app.Driver == modules.NativeDriver { // its module names the package for every distribution at once
					identity = modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs[modules.PlatformLinux])
				}
				found[app.ID] = manifest.InstalledCopy{Package: identity, Version: version, Name: "the " + string(manager) + " package " + name}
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
		a := hp.action()
		l.actions = append(l.actions, a)
		l.emitter.EmitItem(hostItemRef(hp.app), hp.via, a.Status, a.Reason, a.Message, a.Name)
	}
	return len(l.apps), 0
}

func (hp hostProvidedApp) action() ApplyAction {
	ref := hp.app.Refs["linux"]
	return ApplyAction{ID: hp.app.ID, Ref: refPtrOrNil(ref), Driver: hp.via, Copy: hp.app.Copy, Name: brewItemName(hp.app, ref),
		Status: driver.StatusPresent, Reason: ReasonHostProvided, Message: hostProvidedMessage(hp.via)}
}

func (l *hostLane) apply(*runHistory) (installed, skipped, failed int) { return 0, len(l.apps), 0 }

func (l *hostLane) verify() (pass, fail, skipped int) {
	for _, hp := range l.apps {
		ref := hp.app.Refs["linux"]
		l.emitter.EmitItem(hostItemRef(hp.app), hp.via, driver.StatusPresent, ReasonHostProvided, hostProvidedMessage(hp.via), brewItemName(hp.app, ref))
	}
	return len(l.apps), 0, 0
}

func (l *hostLane) laneActions() []ApplyAction { return l.actions }

func (l *hostLane) writeGeneration(*runHistory) error { return nil }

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
		items = append(items, VerifyItem{Type: "app", ID: hp.app.ID, Ref: ref, Driver: hp.via, Copy: hp.app.Copy, Version: hp.app.Copy.Version, Name: name,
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

// appendCommandWarnings adds warnings to a result that has a place for them. A rebuild
// has it in its apply part.
func appendCommandWarnings(result interface{}, warnings []CommandWarning) {
	var all *[]CommandWarning
	switch r := result.(type) {
	case *ApplyResult:
		all = &r.Warnings
	case *VerifyResult:
		all = &r.Warnings
	case *PlanResult:
		all = &r.Warnings
	case *RestoreData:
		all = &r.Warnings
	case *RollbackResult:
		all = &r.Warnings
	case *RevertData:
		all = &r.Warnings
	case *RebuildResult:
		appendCommandWarnings(r.Apply, warnings)
		return
	default:
		return
	}
	for _, w := range warnings {
		// Placement and the lanes can meet the same failed query.
		if !hasWarning(*all, w) {
			*all = append(*all, w)
		}
	}
}
