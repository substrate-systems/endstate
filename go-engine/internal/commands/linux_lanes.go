// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"os/exec"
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
)

// ReasonHostProvided marks an app the host's own package manager or a Flatpak
// installation already provides. Apply installs nothing for it and verify
// reports it satisfied.
const ReasonHostProvided = "host_provided"

// WarningHostCheckUnavailable reports that the read-only host check could not
// run (unsupported distribution or missing query tool). Apply continues.
const WarningHostCheckUnavailable = "host_check_unavailable"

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
	Installed(m distro.Manager, names []string) (map[string]bool, error)
	ManualInstalls(m distro.Manager) ([]string, error)
}

// newHostPackagesFn is the seam for the distribution manager.
var newHostPackagesFn = func() hostPackages { return distro.New() }

// hostProvidedApp is an app the host already provides, with the source that
// answered: a distribution manager (apt, dnf, pacman) or "flatpak". A
// distribution manager also gives the package, in app.Copy.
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
func resolveLinuxSideLanes(apps []manifest.App) (sideLanes, []manifest.App, []CommandWarning) {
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
		provided, flatpakApps, rest, warnings = checkHostProvided(flatpakApps, rest, flatpakDrv)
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
// every Flatpak installation, then the equivalents of the others through the
// distribution's query tool. The Flatpak comes first because a capture reads
// preferences from it when both are installed, and apply must write them there.
// Found apps leave the install lanes.
func checkHostProvided(flatpakApps, rest []manifest.App, flatpakDrv driver.Driver) (provided []hostProvidedApp, flatpakLeft, restLeft []manifest.App, warnings []CommandWarning) {
	var refs []string
	for _, app := range flatpakApps {
		if flatpakDrv != nil && app.Refs["linux"] != "" {
			refs = append(refs, app.Refs["linux"])
		}
	}
	installed := map[string]driver.DetectResult{}
	if len(refs) > 0 {
		installed = brewDetectBatch(flatpakDrv, refs)
	}
	var apart []manifest.App // apps that are not there as a Flatpak
	for _, app := range flatpakApps {
		if installed[app.Refs["linux"]].Installed {
			provided = append(provided, hostProvidedApp{app: app, via: "flatpak"})
		} else {
			apart = append(apart, app)
		}
	}
	packages, manager, err := distributionCopies(append(slices.Clone(apart), rest...))
	if err != nil {
		warnings = append(warnings, CommandWarning{Code: WarningHostCheckUnavailable,
			Message: "The host package check is unavailable on this distribution, so host-provided apps were not detected: " + err.Error()})
	}
	keep := func(apps []manifest.App) (left []manifest.App) {
		for _, app := range apps {
			if name := packages[app.ID]; name != "" {
				app.Copy = modules.InventoryIdentity(string(manager), name)
				provided = append(provided, hostProvidedApp{app: app, via: string(manager)})
			} else {
				left = append(left, app)
			}
		}
		return left
	}
	flatpakLeft = keep(apart)
	restLeft = keep(rest)
	return provided, flatpakLeft, restLeft, warnings
}

// distributionCopies finds, per app ID, the installed distribution package among
// the app's equivalents.
func distributionCopies(apps []manifest.App) (map[string]string, distro.Manager, error) {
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
	found := map[string]string{}
	for _, app := range apps {
		for _, name := range app.Equivalents[string(manager)] {
			if installed[name] && found[app.ID] == "" {
				found[app.ID] = name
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
