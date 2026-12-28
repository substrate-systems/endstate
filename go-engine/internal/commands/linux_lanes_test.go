// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// fakeHostPackages answers the read-only host check without running dpkg,
// rpm or pacman.
type fakeHostPackages struct {
	manager    distro.Manager
	managerErr error
	installed  map[string]bool
	versions   map[string]string // of an installed package; the others have 99.0
	manual     []string
	manualErr  error

	installedErr error // comes with the packages in installed
}

func (f fakeHostPackages) ManualInstalls(distro.Manager) ([]string, error) {
	return f.manual, f.manualErr
}

func (f fakeHostPackages) Owners(distro.Manager, []string) map[string][]string { return nil }

func (f fakeHostPackages) Manager() (distro.Manager, error) { return f.manager, f.managerErr }

func (f fakeHostPackages) Installed(_ distro.Manager, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range names {
		if f.installed[name] {
			out[name] = cmp.Or(f.versions[name], "99.0")
		}
	}
	return out, f.installedErr
}

// withLinuxLanes makes the Linux-only lanes run on any CI host.
func withLinuxLanes(t *testing.T, flatpakFn func() (driver.Driver, error), host hostPackages) {
	t.Helper()
	origGOOS, origFlatpak, origHost, origBirthTime := hostOSFn, newFlatpakDriverFn, newHostPackagesFn, flatpakUserAppBirthTime
	var flatpak *fakeBrewDriver
	hostOSFn = func() string { return "linux" }
	newFlatpakDriverFn = func() (driver.Driver, error) {
		d, err := flatpakFn()
		if fake, ok := d.(*fakeBrewDriver); ok {
			flatpak = fake
			if flatpak.installedAt == nil {
				flatpak.installedAt = map[string]time.Time{}
			}
		}
		return d, err
	}
	flatpakUserAppBirthTime = func(ref string) (time.Time, bool) {
		if flatpak == nil {
			return time.Time{}, false
		}
		return flatpak.installedAt[ref], !flatpak.installed[ref]
	}
	newHostPackagesFn = func() hostPackages { return host }
	t.Cleanup(func() {
		hostOSFn, newFlatpakDriverFn, newHostPackagesFn = origGOOS, origFlatpak, origHost
		flatpakUserAppBirthTime = origBirthTime
	})
}

const linuxLanesManifest = `{
  "version": 1, "name": "linux-lanes",
  "apps": [
    { "id": "ripgrep", "displayName": "ripgrep", "refs": { "linux": "nixpkgs#ripgrep" }, "equivalents": { "apt": ["ripgrep"] } },
    { "id": "jq", "displayName": "jq", "refs": { "linux": "nixpkgs#jq" } },
    { "id": "code", "displayName": "VS Code", "driver": "flatpak", "refs": { "linux": "com.visualstudio.code" } }
  ]
}`

func linuxLanesRealizer() *fakeRealizer {
	return &fakeRealizer{
		planDiff:      realizer.Diff{ToAdd: []realizer.Installable{{ID: "jq", Ref: "nixpkgs#jq"}}},
		realizeResult: realizer.Result{Advanced: true, ToGeneration: 1, After: realizer.Set{Elements: map[string]realizer.Element{}}},
		currentSet:    realizer.Set{Elements: map[string]realizer.Element{"jq": {Name: "jq"}}},
	}
}

func plannedIDs(fr *fakeRealizer) []string {
	var ids []string
	for _, in := range fr.lastPlanArgs {
		ids = append(ids, in.ID)
	}
	return ids
}

// A host-provided app must leave the Nix desired set, and a Flatpak app must
// install through its own lane with its own generation.
func TestRunApply_Linux_HostProvidedAndFlatpakLane(t *testing.T) {
	mfPath := writeTempManifest(t, linuxLanesManifest)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	fp := &fakeBrewDriver{installed: map[string]bool{}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil },
		fakeHostPackages{manager: distro.APT, installed: map[string]bool{"ripgrep": true}})

	fr := linuxLanesRealizer()
	var result interface{}
	withRealizerOnly(fr, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunApply error: %v", e)
		}
		result = r
	})

	if got := plannedIDs(fr); len(got) != 1 || got[0] != "jq" {
		t.Errorf("Nix desired set = %v, want [jq]: a host-provided app must not reach Nix", got)
	}
	ar := result.(*ApplyResult)
	if !hasAction(ar.Actions, "ripgrep", "apt", driver.StatusPresent) {
		t.Errorf("expected ripgrep present via apt, got %+v", ar.Actions)
	}
	if len(fp.installCalls) != 1 || fp.installCalls[0] != "com.visualstudio.code" {
		t.Errorf("flatpak Install calls = %v, want [com.visualstudio.code]", fp.installCalls)
	}
	if !hasAction(ar.Actions, "code", "flatpak", driver.StatusInstalled) {
		t.Errorf("expected code installed via flatpak, got %+v", ar.Actions)
	}
	gens, _ := provision.List()
	backends := map[string]bool{}
	for _, g := range gens {
		backends[g.Backend] = true
	}
	if !backends["nix"] || !backends["flatpak"] {
		t.Errorf("expected nix and flatpak generations, got %+v", backends)
	}
}

// A missing Flatpak binary skips the Flatpak apps visibly, names the distro's
// install command, and leaves the Nix lane running.
func TestRunApply_Linux_FlatpakMissingSkipsVisibly(t *testing.T) {
	mfPath := writeTempManifest(t, linuxLanesManifest)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) { return nil, flatpak.ErrFlatpakNotAvailable },
		fakeHostPackages{manager: distro.DNF})

	fr := linuxLanesRealizer()
	var result interface{}
	withRealizerOnly(fr, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunApply must not fail when Flatpak is missing: %v", e)
		}
		result = r
	})

	ar := result.(*ApplyResult)
	var code *ApplyAction
	for i := range ar.Actions {
		if ar.Actions[i].ID == "code" {
			code = &ar.Actions[i]
		}
	}
	if code == nil || code.Status != driver.StatusSkipped || !strings.Contains(code.Message, "sudo dnf install flatpak") {
		t.Errorf("code action = %+v, want skipped naming `sudo dnf install flatpak`", code)
	}
	if fr.realizeCalls != 1 {
		t.Errorf("Nix Realize calls = %d, want 1", fr.realizeCalls)
	}
}

// An unknown distribution warns in the envelope and installs through Nix.
func TestRunApply_Linux_UnknownDistroWarnsAndContinues(t *testing.T) {
	mfPath := writeTempManifest(t, linuxLanesManifest)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{managerErr: distro.ErrUnavailable})

	fr := linuxLanesRealizer()
	var result interface{}
	withRealizerOnly(fr, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunApply error: %v", e)
		}
		result = r
	})

	ar := result.(*ApplyResult)
	warned := false
	for _, w := range ar.Warnings {
		warned = warned || w.Code == WarningHostCheckUnavailable
	}
	if !warned {
		t.Errorf("expected a %s warning, got %+v", WarningHostCheckUnavailable, ar.Warnings)
	}
	if got := plannedIDs(fr); len(got) != 2 {
		t.Errorf("Nix desired set = %v, want ripgrep and jq when the host check is unavailable", got)
	}
}

// Verify reports a host-provided app as passing, not missing.
func TestRunVerify_Linux_HostProvidedPasses(t *testing.T) {
	mfPath := writeTempManifest(t, linuxLanesManifest)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) {
		return &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": true}}, nil
	}, fakeHostPackages{manager: distro.APT, installed: map[string]bool{"ripgrep": true}})

	var result interface{}
	withRealizerOnly(linuxLanesRealizer(), func() {
		r, e := RunVerify(VerifyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunVerify error: %v", e)
		}
		result = r
	})

	vr := result.(*VerifyResult)
	for _, id := range []string{"ripgrep", "code"} {
		found := false
		for _, item := range vr.Results {
			if item.ID == id {
				found = true
				if item.Status != "pass" || item.Reason != ReasonHostProvided {
					t.Errorf("%s verify item = %+v, want pass/host_provided", id, item)
				}
			}
		}
		if !found {
			t.Errorf("%s missing from verify results %+v", id, vr.Results)
		}
	}
}

// availabilityRealizer adds the pre-switch check to the fake realizer.
type availabilityRealizer struct {
	*fakeRealizer
	answers map[string]realizer.Unavailability
	err     error
}

func (a *availabilityRealizer) Unavailable([]realizer.Installable) (map[string]realizer.Unavailability, error) {
	return a.answers, a.err
}

const availabilityManifest = `{
  "version": 1, "name": "availability",
  "apps": [
    { "id": "jq", "displayName": "jq", "refs": { "GOOS": "nixpkgs#jq" } },
    { "id": "vscode", "displayName": "VS Code", "refs": { "GOOS": "nixpkgs#vscode" } }
  ]
}`

func availabilityFake() *fakeRealizer {
	return &fakeRealizer{
		planDiff:      realizer.Diff{ToAdd: []realizer.Installable{{ID: "jq", Ref: "nixpkgs#jq"}, {ID: "vscode", Ref: "nixpkgs#vscode"}}},
		realizeResult: realizer.Result{Advanced: true, ToGeneration: 1, After: realizer.Set{Elements: map[string]realizer.Element{}}},
		currentSet:    realizer.Set{Elements: map[string]realizer.Element{"jq": {Name: "jq"}}},
	}
}

// One unfree attribute is reported failed and the rest still switch.
func TestRunApply_UnavailableAttributeDoesNotSinkTheSet(t *testing.T) {
	mfPath := writeTempManifest(t, replaceGOOS(availabilityManifest))
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	fr := availabilityFake()
	ar := &availabilityRealizer{fakeRealizer: fr, answers: map[string]realizer.Unavailability{"nixpkgs#vscode": {Reason: "unfree"}}}

	var result interface{}
	withRealizerOnly(ar, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunApply error: %v", e)
		}
		result = r
	})

	if len(fr.lastRealizeArgs) != 1 || fr.lastRealizeArgs[0].ID != "jq" {
		t.Errorf("Realize args = %+v, want only jq", fr.lastRealizeArgs)
	}
	res := result.(*ApplyResult)
	if !hasAction(res.Actions, "jq", "nix", "installed") {
		t.Errorf("jq must install, got %+v", res.Actions)
	}
	for _, a := range res.Actions {
		if a.ID == "vscode" && (a.Status != "failed" || a.Reason != "unfree") {
			t.Errorf("vscode action = %+v, want failed/unfree", a)
		}
	}
}

// A package source that cannot be read fails only its own apps. Their rows name
// the source and one warning holds the cause, also when no app is left to install.
func TestRunApply_UnreadableSourceFailsOnlyItsApps(t *testing.T) {
	unread := realizer.Unavailability{Reason: "source_unreadable", Source: "example-source", Cause: "no route to the source"}
	for name, answers := range map[string]map[string]realizer.Unavailability{
		"one": {"nixpkgs#vscode": unread},
		"all": {"nixpkgs#jq": unread, "nixpkgs#vscode": unread},
	} {
		t.Run(name, func(t *testing.T) {
			mfPath := writeTempManifest(t, replaceGOOS(availabilityManifest))
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			fr := availabilityFake()
			if name == "all" {
				fr.currentSet = realizer.Set{Elements: map[string]realizer.Element{}}
			}
			var res *ApplyResult
			withRealizerOnly(&availabilityRealizer{fakeRealizer: fr, answers: answers}, func() {
				r, e := RunApply(ApplyFlags{Manifest: mfPath})
				if e != nil {
					t.Fatalf("RunApply error: %v", e)
				}
				res = r.(*ApplyResult)
			})
			if len(fr.lastRealizeArgs) != 2-len(answers) || res.Summary.Failed != len(answers) {
				t.Errorf("Realize args = %+v, summary = %+v; want %d failed and the rest installed", fr.lastRealizeArgs, res.Summary, len(answers))
			}
			for _, a := range res.Actions {
				if _, failed := answers[derefRef(a.Ref)]; !failed {
					if a.Status != "installed" {
						t.Errorf("%s action = %+v, want installed", a.ID, a)
					}
				} else if a.Status != "failed" || a.Reason != "source_unreadable" || !strings.Contains(a.Message, "example-source") {
					t.Errorf("%s action = %+v, want failed/source_unreadable with the source", a.ID, a)
				}
			}
			var warnings []CommandWarning
			for _, w := range res.Warnings {
				if w.Code == WarningSourceUnreadable {
					warnings = append(warnings, w)
				}
			}
			if len(warnings) != 1 || warnings[0].Source != "example-source" || !strings.Contains(warnings[0].Message, "no route to the source") {
				t.Errorf("warnings = %+v, want one that names the source and its cause", warnings)
			}
		})
	}
}

// A failed check sends the whole set to the switch and says so.
func TestRunApply_AvailabilityCheckFailureIsFailOpen(t *testing.T) {
	mfPath := writeTempManifest(t, replaceGOOS(availabilityManifest))
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	fr := availabilityFake()
	ar := &availabilityRealizer{fakeRealizer: fr, err: errors.New("nix eval exited 1")}

	var result interface{}
	withRealizerOnly(ar, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunApply error: %v", e)
		}
		result = r
	})

	if len(fr.lastRealizeArgs) != 2 {
		t.Errorf("Realize args = %+v, want the whole set", fr.lastRealizeArgs)
	}
	warned := false
	for _, w := range result.(*ApplyResult).Warnings {
		warned = warned || w.Code == WarningAvailabilityCheckFailed
	}
	if !warned {
		t.Errorf("expected a %s warning", WarningAvailabilityCheckFailed)
	}
}

func TestFlatpakOnlyProfileWithoutNix(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	path := writeTempManifest(t, `{"version":1,"name":"editor","apps":[{"id":"editor","driver":"flatpak","refs":{"linux":"com.visualstudio.code"}}]}`)
	withLinuxLanes(t, func() (driver.Driver, error) {
		return &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": true}}, nil
	}, fakeHostPackages{manager: distro.APT})
	offline := &realizer.Error{Code: "REALIZER_UNAVAILABLE", Subcode: realizer.SubcodeSpawn}
	withRealizerOnly(&fakeRealizer{planErr: offline, currentErr: offline}, func() {
		plan, err := RunPlan(PlanFlags{Manifest: path})
		if err != nil || plan.(*PlanResult).Plan.AlreadyPresent != 1 {
			t.Errorf("installed Flatpak plan: %v, %v", plan, err)
		}
		verified, err := RunVerify(VerifyFlags{Manifest: path})
		if err != nil || len(verified.(*VerifyResult).Results) != 1 || verified.(*VerifyResult).Results[0].Status != "pass" {
			t.Errorf("installed Flatpak verify: %v, %v", verified, err)
		}
	})
}

// Alpine has a package manager that Endstate does not know, so there is no command to name.
func TestFlatpakMissing_NamesACommandOnlyWhenItKnowsOne(t *testing.T) {
	original := newHostPackagesFn
	t.Cleanup(func() { newHostPackagesFn = original })
	for manager, want := range map[distro.Manager]string{
		distro.Zypper: "Flatpak is not installed; install it with `sudo zypper install flatpak`, then re-run",
		"":            "Flatpak is not installed; install it with your distribution's package manager, then re-run",
	} {
		newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: manager} }
		if got := flatpakMissingMessage(); got != want {
			t.Errorf("with the manager %q: %q, want %q", manager, got, want)
		}
	}
}
