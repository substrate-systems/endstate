// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// partitionRealizerLanes preserves Nix as the default whole-set realizer while
// keeping explicit package-driver ownership authoritative. Known drivers that
// cannot run on a realizer host are returned separately so callers can surface
// visible skips; they are never handed to Nix as fallback refs. An app that the
// person installs on goos needs no driver and rides with Nix.
func partitionRealizerLanes(apps []manifest.App, goos string) (brewApps, unsupportedApps, realizerApps []manifest.App) {
	for _, app := range apps {
		requested := strings.ToLower(strings.TrimSpace(app.Driver))
		switch {
		case installedByHand(app, goos): // the realizer runners check these
			realizerApps = append(realizerApps, app)
		case requested == "brew":
			brewApps = append(brewApps, app)
		case requested != "":
			unsupportedApps = append(unsupportedApps, app)
		case goos == "darwin" && isCaskRef(app.Refs["darwin"]):
			brewApps = append(brewApps, app)
		default:
			realizerApps = append(realizerApps, app)
		}
	}
	return brewApps, unsupportedApps, realizerApps
}

// isCaskRef reports whether a darwin ref is a Homebrew Cask (cask: prefix). It
// mirrors the brew driver's caskPrefix and the manifest validator's
// brewCaskPrefix; kept local so the routing has no cross-package dependency.
func isCaskRef(darwinRef string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(darwinRef)), "cask:")
}

// packageLaneSpec describes one best-effort, per-package lane that runs beside
// the realizer's atomic generation: Brew on macOS, Flatpak on Linux. Each lane
// reads its app's ref under refKey and owns its own events, actions and
// provisioning generation. A nil drv surfaces every app as a visible
// `skipped`/`filtered` item with the unavailable message, never a silent drop.
type packageLaneSpec struct {
	driver      string
	refKey      string
	apps        []manifest.App
	drv         driver.Driver
	unavailable string
}

func brewLaneSpec(apps []manifest.App, drv driver.Driver) packageLaneSpec {
	return packageLaneSpec{driver: "brew", refKey: "darwin", apps: apps, drv: drv, unavailable: "brew driver unavailable on this host"}
}

// sideLanes carries the Linux lanes that RunApply, RunVerify and RunPlan split
// off before the realizer runners: the Flatpak lane and the apps the host
// already provides. The runners take it through their flags so their existing
// signatures stay unchanged.
type sideLanes struct {
	packages     []packageLaneSpec
	hostProvided []hostProvidedApp
	outside      []hostProvidedApp     // apps of filesOutsideRun, by module ID
	flatpaks     map[string]flatpakApp // by app ID, or by module ID for outside
	catalog      map[string]*modules.Module
	// An in-process setup can make a Nix app available before files are restored.
	nixSetupAvailable bool
}

func (s sideLanes) hasApps() bool { return len(s.packages)+len(s.hostProvided) > 0 }

// laneRunner is one lane interleaved into the realizer's already-open
// plan/apply/verify phases. The realizer emits the phase and summary events;
// each lane returns its counts to fold into those summaries and never opens a
// phase of its own.
type laneRunner interface {
	plan() (present, toInstall int)
	apply(history *runHistory) (installed, skipped, failed int)
	verify() (pass, fail, skipped int)
	laneActions() []ApplyAction
	writeGeneration(history *runHistory) error
}

// laneGroup runs its lanes in order and sums their counts. Lanes are
// independent: one lane's failure never rolls back or aborts another, and
// each records its own provisioning generation.
type laneGroup []laneRunner

// newBrewLane returns the lane group for a realizer run: the Brew lane first
// (so a Brew-only run behaves exactly as before), then any side lanes.
func newBrewLane(drv driver.Driver, emitter *events.Emitter, apps []manifest.App, extra ...sideLanes) laneGroup {
	group := laneGroup{&packageLane{spec: brewLaneSpec(apps, drv), emitter: emitter}}
	for _, side := range extra {
		for _, spec := range side.packages {
			group = append(group, &packageLane{spec: spec, emitter: emitter})
		}
		if len(side.hostProvided) > 0 {
			group = append(group, &hostLane{apps: side.hostProvided, emitter: emitter})
		}
	}
	return group
}

func (g laneGroup) plan() (present, toInstall int) {
	for _, lane := range g {
		p, i := lane.plan()
		present, toInstall = present+p, toInstall+i
	}
	return present, toInstall
}

func (g laneGroup) apply(history *runHistory) (installed, skipped, failed int) {
	for _, lane := range g {
		i, s, f := lane.apply(history)
		installed, skipped, failed = installed+i, skipped+s, failed+f
	}
	return installed, skipped, failed
}

func (g laneGroup) verify() (pass, fail, skipped int) {
	for _, lane := range g {
		p, f, s := lane.verify()
		pass, fail, skipped = pass+p, fail+f, skipped+s
	}
	return pass, fail, skipped
}

func (g laneGroup) laneActions() []ApplyAction {
	var actions []ApplyAction
	for _, lane := range g {
		actions = append(actions, lane.laneActions()...)
	}
	return actions
}

func (g laneGroup) writeGeneration(history *runHistory) error {
	var result error
	for _, lane := range g {
		if err := lane.writeGeneration(history); err != nil && result == nil {
			result = err
		}
	}
	return result
}

// packageLane runs one packageLaneSpec. planned state is carried
// plan->apply->verify, index-aligned with spec.apps.
type packageLane struct {
	spec    packageLaneSpec
	emitter *events.Emitter

	refs      []string
	names     []string
	installed []bool
	actions   []ApplyAction
	failed    int
}

func (l *packageLane) active() bool { return l != nil && len(l.spec.apps) > 0 }

// plan emits the plan items (detect presence) and records the initial actions.
func (l *packageLane) plan() (present, toInstall int) {
	if !l.active() {
		return 0, 0
	}
	apps, name, key := l.spec.apps, l.spec.driver, l.spec.refKey
	l.names = make([]string, len(apps))
	l.refs = make([]string, len(apps))
	l.installed = make([]bool, len(apps))
	l.actions = make([]ApplyAction, len(apps))

	if l.spec.drv == nil {
		for i, app := range apps {
			ref := app.Refs[key]
			itemName := brewItemName(app, ref)
			l.refs[i], l.names[i] = ref, itemName
			l.actions[i] = ApplyAction{ID: app.ID, Ref: refPtrOrNil(ref), Driver: name, Name: itemName,
				Status: "skipped", Reason: "filtered", Message: l.spec.unavailable}
			l.emitter.EmitPackage(brewEventID(app.ID, ref), name, "skipped", "filtered", l.actions[i].Message, itemName)
		}
		return 0, 0
	}

	refs := make([]string, 0, len(apps))
	for _, app := range apps {
		if ref := app.Refs[key]; ref != "" {
			refs = append(refs, ref)
		}
	}
	batch := brewDetectBatch(l.spec.drv, refs)

	for i, app := range apps {
		ref := app.Refs[key]
		res := batch[ref]
		itemName := brewItemName(app, ref, res.DisplayName)
		l.refs[i], l.names[i], l.installed[i] = ref, itemName, res.Installed
		a := ApplyAction{ID: app.ID, Ref: refPtrOrNil(ref), Driver: name, Name: itemName, Version: res.Version}
		if res.Installed {
			a.Status, a.Reason = "present", driver.ReasonAlreadyInstalled
			l.emitter.EmitPackage(ref, name, "present", driver.ReasonAlreadyInstalled, "Already installed", itemName)
			present++
		} else {
			a.Status, a.Reason = "to_install", driver.ReasonMissing
			l.emitter.EmitPackage(ref, name, "to_install", driver.ReasonMissing, "Will be installed", itemName)
			toInstall++
		}
		l.actions[i] = a
	}
	return present, toInstall
}

// apply installs the to_install apps (best-effort, per-package) and returns
// (installed, skipped, failed). A present app counts skipped; an install
// failure is a per-item failed that never aborts the realizer generation. The
// history has each installed app before its event.
func (l *packageLane) apply(history *runHistory) (installed, skipped, failed int) {
	if !l.active() {
		return 0, 0, 0
	}
	if l.spec.drv == nil {
		return 0, len(l.spec.apps), 0
	}
	name := l.spec.driver
	for i := range l.spec.apps {
		ref := l.refs[i]
		itemName := l.names[i]
		if l.installed[i] {
			skipped++
			continue
		}
		l.emitter.EmitPackage(ref, name, "installing", "", fmt.Sprintf("Installing %s", ref), itemName)
		result, installErr := l.spec.drv.Install(ref)
		if installErr != nil {
			l.actions[i].Status = driver.StatusFailed
			l.actions[i].Reason = driver.ReasonInstallFailed
			l.actions[i].Message = installErr.Error()
			l.emitter.EmitPackage(ref, name, "failed", driver.ReasonInstallFailed, installErr.Error(), itemName)
			failed++
			continue
		}
		l.actions[i].AddedOnFailure = result.AddedOnFailure
		l.actions[i].tap = result.Tap
		l.actions[i].Status = result.Status
		l.actions[i].Reason = result.Reason
		l.actions[i].Message = result.Message
		if l.actions[i].added() {
			_ = writeProvisioningGeneration(history, name, l.actions, nil, "", true, nil)
		}
		switch result.Status {
		case driver.StatusInstalled:
			l.emitter.EmitPackage(ref, name, "installed", "", result.Message, itemName)
			installed++
		case driver.StatusPresent:
			l.emitter.EmitPackage(ref, name, "present", result.Reason, result.Message, itemName)
			skipped++
		default:
			l.emitter.EmitPackage(ref, name, result.Status, result.Reason, result.Message, itemName)
			failed++
		}
	}
	l.failed = failed
	return installed, skipped, failed
}

// verify re-detects presence and returns (pass, fail, skipped). Apps the lane
// could not attempt (nil drv) are skipped, not passed or failed.
func (l *packageLane) verify() (pass, fail, skipped int) {
	if !l.active() {
		return 0, 0, 0
	}
	if l.spec.drv == nil {
		return 0, 0, len(l.spec.apps)
	}
	name := l.spec.driver
	refs := make([]string, 0, len(l.spec.apps))
	for _, ref := range l.refs {
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	batch := brewDetectBatch(l.spec.drv, refs)
	for i := range l.spec.apps {
		ref := l.refs[i]
		itemName := l.names[i]
		if batch[ref].Installed {
			l.emitter.EmitPackage(ref, name, "present", "", "Verified installed", itemName)
			pass++
		} else if err := batch[ref].Err; err != nil { // nobody knows whether it is there
			l.emitter.EmitPackage(ref, name, "failed", driver.ReasonInstallFailed, err.Error(), itemName)
			l.actions[i].notChecked(err)
			fail++
		} else {
			l.emitter.EmitPackage(ref, name, "failed", driver.ReasonMissing, "Missing after apply", itemName)
			l.actions[i].notFound()
			fail++
		}
	}
	return pass, fail, 0
}

func (l *packageLane) laneActions() []ApplyAction {
	if l == nil {
		return nil
	}
	return l.actions
}

// writeGeneration records the lane's own provisioning generation (Backend =
// the lane's driver). writeProvisioningGeneration no-ops when nothing was
// installed.
func (l *packageLane) writeGeneration(history *runHistory) error {
	if !l.active() {
		return nil
	}
	return writeProvisioningGeneration(history, l.spec.driver, l.actions, nil, "", l.failed > 0, nil)
}

// brewDetectBatch is detectPackages for a caller that reads every app without an
// answer as absent, which keeps the lane best-effort.
func brewDetectBatch(d driver.Driver, refs []string) map[string]driver.DetectResult {
	out, _ := detectPackages(d, refs)
	return out
}

// detectPackages runs the driver's BatchDetector if available, else falls back
// to per-ref Detect. The error says why the answer for a ref is missing: after a
// failed batch, a ref that Detect does not find can be there all the same.
func detectPackages(d driver.Driver, refs []string) (map[string]driver.DetectResult, error) {
	out := make(map[string]driver.DetectResult, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	var failed, unanswered error
	if bd, ok := d.(driver.BatchDetector); ok {
		res, err := bd.DetectBatch(refs)
		if err == nil {
			return res, nil
		}
		failed = err
	}
	for _, ref := range refs {
		installed, name, err := d.Detect(ref)
		if failed != nil {
			err = failed
		}
		if !installed && err != nil {
			unanswered = err
		}
		out[ref] = driver.DetectResult{Installed: installed, DisplayName: name}
	}
	return out, unanswered
}

// brewItemName resolves a stable display name for a brew app event/action. The name that the package
// manager detected comes first, except for a cask, for which Homebrew only has the token.
func brewItemName(app manifest.App, ref string, detected ...string) string {
	return resolveItemDisplayName(cmp.Or(detected...), app, ref)
}

// brewEventID returns the ref for an event id when present, else the app ID
// (so an unavailable-host skip with no darwin ref still has a usable id).
func brewEventID(id, ref string) string {
	if ref != "" {
		return ref
	}
	return id
}

// refPtrOrNil returns &ref when ref is non-empty, else nil (matching the
// ApplyAction.Ref convention where a refless entry carries a nil pointer).
func refPtrOrNil(ref string) *string {
	if ref == "" {
		return nil
	}
	return &ref
}
