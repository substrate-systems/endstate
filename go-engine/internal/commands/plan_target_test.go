// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// newComputer makes plan read a computer with the system goos, where every
// installer works, the distribution offers the native packages, a playback device
// is there and nothing is installed.
func newComputer(t *testing.T, goos string) {
	t.Helper()
	placeOnHostOS(t, goos)
	keepSeams(t)
	emptyHome(t)
	portable.SoundRoot = filepath.Join(t.TempDir(), "asound")
	writeRepoFile(t, portable.SoundRoot, "card0/pcm0p/info", "")
	writeRepoFile(t, portable.SoundRoot, "card0/id", "Example\n")
	newRealizerFn = func() (realizer.Realizer, error) { return emptyRealizer{&fakeRealizer{}}, nil }
	if goos == "windows" {
		newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	}
	newDriverFn = func() (driver.Driver, error) { return emptyDriver("winget"), nil }
	newNamedDriverFn = func(name string) (driver.Driver, error) {
		if slices.Contains(platformBackendsFor("windows").SupportedNames(), name) {
			return emptyDriver(name), nil
		}
		return platformBackendsFor("windows").ResolveDriver(name)
	}
	newBrewDriverFn = func() (driver.Driver, error) { return nil, ErrNoBrewDriver }
	if goos == "darwin" {
		newBrewDriverFn = func() (driver.Driver, error) { return emptyDriver("brew"), nil }
	}
	readARPInventoryFn = func() []arp.Entry { return nil }
	newFlatpakDriverFn = func() (driver.Driver, error) { return nil, errNoFlatpakDriver }
	if goos == "linux" {
		newFlatpakDriverFn = func() (driver.Driver, error) { return emptyDriver("flatpak"), nil }
	}
	newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: distro.DNF} }
	hostReleaseFn = func() (distro.Release, error) {
		return distro.Release{ID: "fedora", Version: "45", Manager: distro.DNF}, nil
	}
	packagekitResolveFn = func(_ context.Context, asked []packagekit.Request) ([]packagekit.Resolution, error) {
		var offers []packagekit.Resolution
		for _, r := range asked {
			offers = append(offers, packagekit.Resolution{Request: r, Status: packagekit.Available})
		}
		return offers, nil
	}
}

// noQueries fails the test when plan asks this computer anything, and gives an
// answer that would change the plan.
func noQueries(t *testing.T) {
	t.Helper()
	keepSeams(t)
	asked := func(what string) { t.Errorf("plan --target asked this computer for %s", what) }
	newRealizerFn = func() (realizer.Realizer, error) { asked("Nix"); return nil, ErrNoRealizer }
	newDriverFn = func() (driver.Driver, error) { asked("its installer"); return nil, ErrNoBackend }
	newNamedDriverFn = func(name string) (driver.Driver, error) { asked(name); return nil, ErrUnsupportedDriver }
	newBrewDriverFn = func() (driver.Driver, error) { asked("Homebrew"); return nil, ErrNoBrewDriver }
	newFlatpakDriverFn = func() (driver.Driver, error) { asked("Flatpak"); return nil, errNoFlatpakDriver }
	newHostPackagesFn = func() hostPackages { asked("its packages"); return unavailableHostPackages{} }
	hostReleaseFn = func() (distro.Release, error) { asked("its distribution"); return distro.Release{}, fs.ErrNotExist }
	packagekitResolveFn = func(context.Context, []packagekit.Request) ([]packagekit.Resolution, error) {
		asked("PackageKit")
		return nil, packagekit.ErrUnavailable
	}
	readARPInventoryFn = func() []arp.Entry { asked("its uninstall list"); return nil }
	portable.SoundRoot = filepath.Join(t.TempDir(), "none")
}

func keepSeams(t *testing.T) {
	t.Helper()
	a, b, c, d, e := newRealizerFn, newDriverFn, newNamedDriverFn, newBrewDriverFn, newFlatpakDriverFn
	f, g, h, i, j := newHostPackagesFn, hostReleaseFn, packagekitResolveFn, readARPInventoryFn, portable.SoundRoot
	t.Cleanup(func() {
		newRealizerFn, newDriverFn, newNamedDriverFn, newBrewDriverFn, newFlatpakDriverFn = a, b, c, d, e
		newHostPackagesFn, hostReleaseFn, packagekitResolveFn, readARPInventoryFn, portable.SoundRoot = f, g, h, i, j
	})
}

func emptyHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "none"))
	return home
}

// emptyRealizer installs whatever it is asked for, because nothing is there.
type emptyRealizer struct{ *fakeRealizer }

func (emptyRealizer) Plan(desired []realizer.Installable) (realizer.Diff, error) {
	return realizer.Diff{ToAdd: desired}, nil
}

// emptyDriver is an installer on a computer that has none of its packages.
type emptyDriver string

func (d emptyDriver) Name() string                      { return string(d) }
func (emptyDriver) Detect(string) (bool, string, error) { return false, "", nil }
func (emptyDriver) Install(string) (*driver.InstallResult, error) {
	return nil, errors.New("plan installs nothing")
}

func runTargetPlan(t *testing.T, flags PlanFlags) *PlanResult {
	t.Helper()
	raw, err := RunPlan(flags)
	if err != nil {
		t.Fatalf("plan %+v: %+v", flags, err)
	}
	return raw.(*PlanResult)
}

func (r *PlanResult) row(id string) (found planner.PlanAction) {
	for _, a := range r.Actions {
		if a.ID == id {
			found = a
		}
	}
	return found
}

func (r *PlanResult) preference(app, id string) (found portable.Result) {
	for _, s := range r.Settings {
		if s.AppID == app && s.ID == id {
			found = s
		}
	}
	return found
}

// writeTargetCatalogue adds to the invented catalogue what a plan for another
// system tells apart. The names are invented.
func writeTargetCatalogue(t *testing.T) string {
	t.Helper()
	root := writeFixtureCatalogue(t)
	module := func(id, name, body string) {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%s","displayName":%q,"sensitivity":"none",
  "matches":{"winget":["Example.%[2]s"]},"verify":[],"restore":[],"capture":{"files":[]},%[3]s}`, id, name, body))
	}
	tabs := func(folder string) string {
		return fmt.Sprintf(`"tabs":{"type":"boolean","targets":{"windows":{"format":"jsonc","file":"AppData/Roaming/%[1]s/s.json","key":"tabs"},"linux":{"format":"jsonc","file":".config/%[1]s/s.json","key":"tabs"}}}`, folder)
	}
	// Installs through Nix. One of its two preferences has no place on Linux.
	module("fixture-writer", "FixtureWriter", `"platforms":{"linux":{"class":"exact","install":{"ref":"hello"},
  "restore":[{"type":"copy","source":"./payload/apps/fixture-writer/s.json","target":"~/.fixture-writer/s.json"}]}},
  "portableSettings":{`+tabs("fixture-writer")+`,"theme":{"type":"boolean","targets":{"windows":{"format":"jsonc","file":"AppData/Roaming/fixture-writer/s.json","key":"theme"}}}}`)
	// Waits for consent on Linux. Its files have one place, whatever copy is there.
	module("fixture-notes", "FixtureNotes", `"platforms":{"linux":{"class":"lossy","note":"Loses the plugins.","install":{"ref":"jq"},"equivalents":{"apt":["fixture-notes-bin"]},
  "restore":[{"type":"copy","source":"./payload/apps/fixture-notes/s","target":"~/.fixture-notes/s"}]}},
  "portableSettings":{`+tabs("fixture-notes")+`}`)
	// Waits for consent as well, and its files follow the copy that is there.
	module("fixture-player", "FixturePlayer", `"platforms":{"linux":{"class":"lossy","note":"Loses the skins.","install":{"driver":"flatpak","ref":"org.example.Player"},"equivalents":{"apt":["fixture-player-bin"]},
  "restore":[{"type":"copy","source":"./payload/apps/fixture-player/s","target":"~/.var/app/org.example.Player/config/s"}]}}`)
	module("fixture-radio", "FixtureRadio", `"platforms":{"linux":{"class":"exact","install":{"driver":"flatpak","ref":"org.example.Radio"},
  "restore":[{"type":"copy","source":"./payload/apps/fixture-radio/s","target":"~/.var/app/org.example.Radio/config/s"}]}},
  "portableSettings":{"sound":{"type":"direct-playback","targets":{"linux":{"format":"alsa-device","file":".var/app/org.example.Radio/config/r.conf","section":"Out","key":"device","activateKey":"output","activateValue":"alsasink"}}}}`)
	module("fixture-browser", "FixtureBrowser", `"platforms":{"linux":{"class":"exact","install":{"driver":"flatpak","ref":"org.example.Browser"}}},
  "portableSettings":{"default.http":{"type":"default-handler","targets":{"linux":{"format":"xdg-default","key":"x-scheme-handler/http","handler":"org.example.Browser.desktop"},"windows":{"format":"url-choice","key":"http","handler":"ExampleBrowser"}}}}`)
	// Needs consent to its license, but not on a computer that already has it.
	module("fixture-closed", "FixtureClosed", `"platforms":{"linux":{"class":"exact","install":{"ref":"fixture-closed","requiresUnfree":true},"equivalents":{"apt":["fixture-closed-bin"]}}}`)
	writeRepoFile(t, root, "modules/apps/fixture-listed/module.jsonc", `{"id":"apps.fixture-listed","displayName":"FixtureListed","sensitivity":"none",
  "matches":{"uninstallDisplayName":["^Fixture Listed"]},"verify":[],"restore":[],"capture":{"files":[]}}`)
	// Has only suggestions on Linux.
	module("fixture-paint", "FixturePaint", `"portableSettings":{`+tabs("fixture-paint")+`}`)
	module("fixture-network", "FixtureNetwork", `"platforms":{"linux":{"class":"exact","install":{"driver":"packagekit","ref":"fixture-network"}}}`)

	path := filepath.Join(root, "catalog", "alternatives.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	added := strings.Replace(string(raw), `"alternatives":[`, `"alternatives":[
  {"id":"fixture-sketch","name":"Fixture Sketch","platform":"linux","from":["winget:Example.FixturePaint"],"install":{"ref":"hello"},"note":"Draws only."},`, 1)
	if err := os.WriteFile(path, []byte(added), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", root)
	return root
}

const fingerprint = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func configSet(moduleID, evidence string) string {
	name := strings.NewReplacer(".", "-").Replace(moduleID)
	return fmt.Sprintf(`{"captureId":"capture-%[1]s","moduleId":%[2]q,"configSetId":"preferences","sourceInstance":{"id":"one","detectorId":"one","rawVersion":"50","normalizedVersion":"50","evidence":%[3]s},
  "sourceGeneration":"g1","sourceGenerationFingerprint":%[4]q,"sourcePlatform":"linux",
  "captureModule":{"schemaVersion":3,"contentHash":%[4]q,"snapshotPath":"provenance/modules/%[1]s.json"},"payloadRoot":"configs/%[1]s","payloadManifest":[]}`, name, moduleID, evidence, fingerprint)
}

// Another value is no system, and without the catalogue there is no answer.
func TestPlanTargetRefusesWhatItCannotAnswer(t *testing.T) {
	writeTargetCatalogue(t)
	placeOnHostOS(t, "linux")
	noQueries(t)
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"writer","refs":{"linux":"hello"}}]}`)
	for _, target := range []string{"example-os", "Linux", "macos"} {
		if _, err := RunPlan(PlanFlags{Manifest: mf, Target: target}); err == nil || err.Code != envelope.ErrManifestValidationError {
			t.Errorf("--target %s: %+v, want %s", target, err, envelope.ErrManifestValidationError)
		}
	}
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	// This file has a package for the target, so plan itself needs no catalogue.
	if _, err := RunPlan(PlanFlags{Manifest: mf, Target: "linux"}); err == nil || err.Code != envelope.ErrModuleCatalogUnavailable {
		t.Errorf("without a catalogue: %+v, want %s", err, envelope.ErrModuleCatalogUnavailable)
	}
}

// The answer is about a new computer: what this one has does not count, nothing
// here is asked, and nothing is written or unpacked.
func TestPlanTargetUsesNothingOfThisComputer(t *testing.T) {
	root := writeTargetCatalogue(t)
	placeOnHostOS(t, "linux")
	home := emptyHome(t)
	noQueries(t)
	temp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	writeRepoFile(t, home, ".config/fixture-writer/s.json", `{"tabs":true}`)
	writeRepoFile(t, home, "there", "")
	manual, _ := json.Marshal(filepath.Join(home, "there"))
	bundle := filepath.Join(t.TempDir(), "setup.endstate")
	file := func(manifest string) string {
		out, err := os.Create(bundle)
		if err != nil {
			t.Fatal(err)
		}
		w := zip.NewWriter(out)
		for name, content := range map[string]string{"manifest.jsonc": manifest, "metadata.json": `{"os":"linux"}`, "configs/fixture-writer/s.json": `{"tabs":true}`} {
			entry, _ := w.Create(name)
			_, _ = entry.Write([]byte(content))
		}
		if err := errors.Join(w.Close(), out.Close()); err != nil {
			t.Fatal(err)
		}
		return bundle
	}
	tree := func() (files []string) {
		for _, dir := range []string{root, home, temp, filepath.Dir(bundle)} {
			if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				// Windows lists the times of a folder late, and gives them on request.
				info, err := os.Lstat(path)
				if err != nil {
					return err
				}
				files = append(files, fmt.Sprint(path, info.ModTime(), info.Size()))
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		return files
	}
	saved := file(`{"version":1,"name":"fixture","captureOs":"linux","apps":[
  {"id":"writer","refs":{"linux":"hello"}},{"id":"radio","driver":"flatpak","refs":{"linux":"org.example.Radio"}},
  {"id":"network","refs":{"windows":"Example.FixtureNetwork"}},{"id":"by-hand","manual":{"verifyPath":` + string(manual) + `}}],
  "sourceInventory":{"apt":["fixture-notes-bin","fixture-player-bin","fixture-closed-bin"]},
  "settings":[{"appId":"writer","moduleId":"apps.fixture-writer","id":"tabs","sourceOs":"linux","value":true}],
  "configModules":["apps.fixture-writer"],"restore":[{"type":"copy","source":"./configs/fixture-writer/s.json","target":"~/.fixture-writer/s.json","fromModule":"apps.fixture-writer"}]}`)
	before := tree()
	for _, target := range modules.PlatformOSes() {
		plan := runTargetPlan(t, PlanFlags{Manifest: saved, Target: target})
		if plan.Target != target {
			t.Errorf("the answer for %s says target %q", target, plan.Target)
		}
		if target != "linux" {
			continue
		}
		if a := plan.row("writer"); a.PlannedAction != "install" || a.CurrentStatus != "missing" {
			t.Errorf("a program that is here: %+v, want an install", a)
		}
		if s := plan.preference("writer", "tabs"); s.Status != "drift" || s.Reason != "" {
			t.Errorf("a value that is here: %+v, want drift", s)
		}
		if a := plan.row("by-hand"); a.Driver != "manual" || a.PlannedAction != "install" {
			t.Errorf("a manual app that is here: %+v, want an install", a)
		}
	}
	if after := tree(); !slices.Equal(before, after) {
		t.Errorf("plan --target wrote a file:\n%v\n%v", before, after)
	}

	damaged := file(`{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"writer","driver":"example-driver","refs":{"linux":"hello"}}]}`)
	_, want := RunPlan(PlanFlags{Manifest: damaged})
	before = tree()
	_, got := RunPlan(PlanFlags{Manifest: damaged, Target: "linux"})
	if want == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("a damaged file: --target says %+v, plan says %+v", got, want)
	}
	if after := tree(); !slices.Equal(before, after) {
		t.Errorf("a damaged file left a file behind:\n%v\n%v", before, after)
	}
}

// A captured package without a row is still in the answer.
func TestPlanListsThePackagesWithoutARow(t *testing.T) {
	writeTargetCatalogue(t)
	newComputer(t, "linux")
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[],
  "sourceInventory":{"apt":["fixture-tool","libfixture1","mystery-package"]},
  "sourceInventorySections":{"apt":{"fixture-tool":"utils","libfixture1":"universe/libs","mystery-package":"misc"}}}`)
	for _, target := range []string{"", "linux"} {
		plan := runTargetPlan(t, PlanFlags{Manifest: mf, Target: target})
		if !slices.Equal(plan.Dependencies, []string{"apt:libfixture1"}) || !slices.Equal(plan.Unmapped, []string{"apt:mystery-package"}) {
			t.Errorf("target %q: dependencies %v, unmapped %v", target, plan.Dependencies, plan.Unmapped)
		}
	}
}

// Restore entries that name no module say where they write, and never the value.
func TestPlanNamesTheRestoreEntriesWithoutAModule(t *testing.T) {
	writeTargetCatalogue(t)
	entries := `"restore":[{"type":"copy","source":"./configs/example","target":"~/.example"},
  {"type":"registry-set","key":"HKCU\\Software\\Example","valueName":"Theme","valueType":"REG_SZ","data":"saved-value"},
  {"type":"copy","source":"./configs/w/s.json","target":"~/.fixture-writer/s.json","fromModule":"apps.fixture-writer"}]`
	for _, tc := range []struct{ source, goos, number string }{
		{"", "linux", "1"}, {"", "darwin", "1"}, {"", "windows", "2"}, {`"captureOs":"windows",`, "windows", "2"}, {`"captureOs":"windows",`, "linux", ""},
	} {
		newComputer(t, tc.goos)
		mf := writeTempManifest(t, `{"version":1,"name":"fixture",`+tc.source+`"apps":[],`+entries+`}`)
		for _, target := range []string{"", tc.goos} {
			var found []string
			plan := runTargetPlan(t, PlanFlags{Manifest: mf, Target: target})
			for _, w := range plan.Warnings {
				if w.Code == WarningRestoreWithoutModule {
					found = append(found, w.Message)
				}
			}
			if tc.number == "" {
				if len(found) != 0 {
					t.Errorf("%+v target %q: %v, but nothing of this file restores there", tc, target, found)
				}
				continue
			}
			if len(found) != 1 || !strings.HasPrefix(found[0], tc.number+" ") || !strings.Contains(found[0], "~/.example") ||
				strings.Contains(found[0], `HKCU\Software\Example\Theme`) != (tc.number == "2") ||
				strings.Contains(found[0], "fixture-writer") || strings.Contains(found[0], "saved-value") {
				t.Errorf("%+v target %q: %q", tc, target, found)
			}
		}
	}
}

// An app that the person installs has a row on every system, also when the file
// names a package of another system for it.
func TestPlanHasARowForAnAppThatThePersonInstalls(t *testing.T) {
	writeTargetCatalogue(t)
	for _, goos := range modules.PlatformOSes() {
		newComputer(t, goos)
		other := "linux"
		if goos == other {
			other = "windows"
		}
		mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"`+goos+`","apps":[
  {"id":"plain","displayName":"Plain","manual":{"verifyPath":"~/not-there"}},
  {"id":"elsewhere","refs":{"`+other+`":"Example.Elsewhere"},"manual":{"verifyPath":"~/not-there"}}]}`)
		for _, target := range []string{"", goos} {
			plan := runTargetPlan(t, PlanFlags{Manifest: mf, Target: target})
			for _, id := range []string{"plain", "elsewhere"} {
				if a := plan.row(id); a.Driver != "manual" || a.PlannedAction != "install" || a.CurrentStatus != "missing" {
					t.Errorf("%s target %q: %s = %+v", goos, target, id, a)
				}
			}
			if plan.row("plain").DisplayName != "Plain" || plan.Plan != (planner.PlanSummary{Total: 2, ToInstall: 2}) {
				t.Errorf("%s target %q: summary %+v, rows %+v", goos, target, plan.Plan, plan.Actions)
			}
		}
	}

	home := emptyHome(t)
	writeRepoFile(t, home, "there", "")
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"by-hand","manual":{"verifyPath":"$HOME/there"}}]}`)
	newLinux := func(target string) planner.PlanAction {
		newComputer(t, "linux")
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		return runTargetPlan(t, PlanFlags{Manifest: mf, Target: target}).row("by-hand")
	}
	if a := newLinux("linux"); a.PlannedAction != "install" || strings.Contains(a.Message, home) {
		t.Errorf("--target looked for the path: %+v", a)
	}
	if a := newLinux(""); a.CurrentStatus != "present" || a.PlannedAction != "skip" {
		t.Errorf("an app that is there: %+v", a)
	}
	// The file comes from another system, so nothing says how to look for the app.
	if a := runTargetPlan(t, PlanFlags{Manifest: mf, Target: "darwin"}).row("by-hand"); a.Driver == "manual" {
		t.Errorf("a manual app of a file from Linux has a row on macOS: %+v", a)
	}
}

// The driver of such an app is one of another system. Neither the plan nor the
// commands that follow it look at that driver.
func TestAnAppThatThePersonInstallsNeedsNoDriver(t *testing.T) {
	writeTargetCatalogue(t)
	refOf := map[string]string{"chocolatey": "windows", "winget": "windows", "brew": "darwin", "flatpak": "linux"}
	for _, goos := range modules.PlatformOSes() {
		for name, other := range refOf {
			if other == goos {
				continue
			}
			for _, here := range []bool{false, true} {
				newComputer(t, goos)
				path := filepath.Join(t.TempDir(), "by-hand")
				want := [4]string{"missing", "to_install", "manual_required", "fail"}
				if here {
					want = [4]string{"present", "present", "already_installed", "pass"}
					writeRepoFile(t, filepath.Dir(path), "by-hand", "")
				}
				verifyPath, _ := json.Marshal(path)
				mf := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"fixture","captureOs":%q,"apps":[
  {"id":"by-hand","driver":%q,"refs":{%q:"example-app"},"manual":{"verifyPath":%s}}]}`, goos, name, other, verifyPath))
				what := fmt.Sprintf("%s, driver %s, there %v", goos, name, here)

				if a := runTargetPlan(t, PlanFlags{Manifest: mf}).row("by-hand"); a.Driver != "manual" || a.CurrentStatus != want[0] {
					t.Errorf("%s: plan %+v", what, a)
				}
				if a := runTargetPlan(t, PlanFlags{Manifest: mf, Target: goos}).row("by-hand"); a.Driver != "manual" || a.PlannedAction != "install" {
					t.Errorf("%s: plan --target %+v", what, a)
				}
				for _, dryRun := range []bool{true, false} {
					raw, err := RunApply(ApplyFlags{Manifest: mf, DryRun: dryRun, NoBootstrap: true})
					if err != nil {
						t.Fatalf("%s: apply: %+v", what, err)
					}
					status := want[1]
					if !dryRun && !here {
						status = "skipped"
					}
					if a := raw.(*ApplyResult).Actions; len(a) != 1 || a[0].Driver != "manual" || a[0].Status != status || a[0].Reason != want[2] {
						t.Errorf("%s: apply, dry run %v: %+v", what, dryRun, a)
					}
				}
				raw, err := RunVerify(VerifyFlags{Manifest: mf})
				if err != nil {
					t.Fatalf("%s: verify: %+v", what, err)
				}
				if r := raw.(*VerifyResult).Results; len(r) != 1 || r[0].Driver != "manual" || r[0].Status != want[3] {
					t.Errorf("%s: verify %+v", what, r)
				}
			}
		}
	}
}

// A package that needs the administrator is not promised.
func TestPlanTargetPromisesNoNativePackage(t *testing.T) {
	writeTargetCatalogue(t)
	placeOnHostOS(t, "windows")
	noQueries(t)
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"windows","apps":[{"id":"network","refs":{"windows":"Example.FixtureNetwork"}}]}`)
	a := runTargetPlan(t, PlanFlags{Manifest: mf, Target: "linux"}).row("network")
	if a.PlannedAction != "skip" || a.Reason != "native_preview_required" || a.DisplayName != "FixtureNetwork" || a.Mapping == nil || a.Mapping.Native != nil ||
		strings.Contains(a.Message, "sudo") || !strings.Contains(a.Message, "A plan that is made on that computer gives the line") {
		t.Errorf("a native package: %+v, mapping %+v", a, a.Mapping)
	}
}

func TestPlanTargetSaysWhatHappensToSavedFiles(t *testing.T) {
	writeTargetCatalogue(t)
	placeOnHostOS(t, "darwin")
	noQueries(t)
	entry := func(id string) string {
		return fmt.Sprintf(`{"type":"copy","source":"./configs/%[1]s/s","target":"~/.%[1]s/s","fromModule":"apps.%[1]s"}`, id)
	}
	all := modules.PlatformOSes()
	for name, tc := range map[string]struct {
		manifest string
		targets  []string
		want     []PlanModule
	}{
		"on the system of the save": {
			`"captureOs":"windows","apps":[{"id":"writer","refs":{"windows":"Example.FixtureWriter"}},{"id":"editor","refs":{"windows":"Example.FixtureEditor"}}],
  "configModules":["apps.fixture-writer","apps.fixture-editor"],"restore":[` + entry("fixture-writer") + `]`, []string{"windows"},
			[]PlanModule{{"apps.fixture-writer", "FixtureWriter", []string{"writer"}, "restored"}, {"apps.fixture-editor", "Fixture Editor", []string{"editor"}, "by_hand"}}},
		"on another system": {
			`"captureOs":"windows","apps":[{"id":"writer","refs":{"windows":"Example.FixtureWriter"}},{"id":"editor","refs":{"windows":"Example.FixtureEditor"}}],
  "configModules":["apps.fixture-writer","apps.fixture-editor"],"restore":[` + entry("fixture-writer") + `]`, []string{"linux", "darwin"},
			[]PlanModule{{"apps.fixture-writer", "FixtureWriter", []string{"writer"}, "stays"}, {"apps.fixture-editor", "Fixture Editor", []string{"editor"}, "stays"}}},
		"an app that the list of installed software names": {
			`"captureOs":"windows","apps":[{"id":"key-2024","displayName":"Fixture Listed 2024","refs":{}},{"id":"9nexample","displayName":"FixtureWriter","driver":"winget","source":"msstore","refs":{"windows":"9NEXAMPLE"}}],
  "configModules":["apps.fixture-listed","apps.fixture-writer"],"restore":[` + entry("fixture-listed") + `,` + entry("fixture-writer") + `]`, []string{"windows"},
			[]PlanModule{{"apps.fixture-listed", "FixtureListed", []string{"key-2024"}, "restored"}, {"apps.fixture-writer", "FixtureWriter", []string{"9nexample"}, "restored"}}},
		"only the list of packages names the app": {
			`"captureOs":"linux","apps":[],"sourceInventory":{"apt":["fixture-notes-bin"]},"configModules":["apps.fixture-notes"],"restore":[` + entry("fixture-notes") + `]`, []string{"linux"},
			[]PlanModule{{"apps.fixture-notes", "FixtureNotes", []string{"fixture-notes"}, "restored"}}},
		"a file without a source system": {
			`"apps":[{"id":"writer","refs":{"windows":"Example.FixtureWriter"}}],"configModules":["apps.fixture-writer"],"restore":[` + entry("fixture-writer") + `]`, all,
			[]PlanModule{{"apps.fixture-writer", "FixtureWriter", []string{"writer"}, "unknown"}}},
		"config sets": {
			`"captureOs":"linux","apps":[{"id":"writer","refs":{"linux":"hello"}}],"configCaptures":[` +
				configSet("apps.fixture-writer", `{"type":"package","backend":"nix","ref":"hello"}`) + `,` +
				configSet("desktop.fixture-clock", `{"type":"desktop","backend":"gsettings","platform":"linux"}`) + `]`, []string{"linux"},
			[]PlanModule{{"apps.fixture-writer", "FixtureWriter", []string{"writer"}, "unknown"}, {"desktop.fixture-clock", "fixture-clock", []string{}, "unknown"}}},
		"two skipped apps": {
			`"captureOs":"linux","apps":[],"sourceInventory":{"apt":["fixture-notes-bin","fixture-player-bin"]},"configModules":["apps.fixture-notes","apps.fixture-player"],
  "restore":[` + entry("fixture-notes") + `,` + entry("fixture-player") + `]`, []string{"linux"},
			[]PlanModule{{"apps.fixture-notes", "FixtureNotes", []string{"fixture-notes"}, "restored"}, {"apps.fixture-player", "FixturePlayer", []string{"fixture-player"}, "unknown"}}},
		"the app of the files installs": {
			`"captureOs":"linux","apps":[{"id":"radio","driver":"flatpak","refs":{"linux":"org.example.Radio"}}],"configModules":["apps.fixture-radio"],"restore":[` + entry("fixture-radio") + `]`, []string{"linux"},
			[]PlanModule{{"apps.fixture-radio", "FixtureRadio", []string{"radio"}, "restored"}}},
		"an older file whose entries name no module": {
			`"captureOs":"windows","apps":[],"configModules":["apps.fixture-editor"],"restore":[{"type":"copy","source":"./configs/fixture-editor/s","target":"~/.fixture-editor/s"}]`, []string{"windows"},
			[]PlanModule{{"apps.fixture-editor", "Fixture Editor", []string{}, "unknown"}}},
		"only an entry names the module": {
			`"captureOs":"windows","apps":[],"restore":[` + entry("fixture-editor") + `,` + entry("not-in-the-catalogue") + `]`, []string{"windows"},
			[]PlanModule{{"apps.fixture-editor", "Fixture Editor", []string{}, "restored"}, {"apps.not-in-the-catalogue", "not-in-the-catalogue", []string{}, "restored"}}},
		"preferences are no files": {
			`"captureOs":"windows","apps":[{"id":"writer","refs":{"windows":"Example.FixtureWriter"}}],"settings":[{"appId":"writer","moduleId":"apps.fixture-writer","id":"tabs","sourceOs":"windows","value":true}]`, all, nil},
	} {
		t.Run(name, func(t *testing.T) {
			version := 1
			if strings.Contains(tc.manifest, "configCaptures") {
				version = 2
			}
			mf := writeTempManifest(t, fmt.Sprintf(`{"version":%d,"name":"fixture",%s}`, version, tc.manifest))
			for _, target := range tc.targets {
				plan := runTargetPlan(t, PlanFlags{Manifest: mf, Target: target})
				if !reflect.DeepEqual(plan.Modules, tc.want) {
					t.Errorf("%s: %+v\nwant %+v", target, plan.Modules, tc.want)
				}
				for _, m := range plan.Modules {
					for _, id := range m.AppIDs {
						if plan.row(id).ID == "" {
							t.Errorf("%s: %s names %s, which has no row", target, m.ModuleID, id)
						}
					}
				}
			}
		})
	}
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"darwin","apps":[],"configModules":["apps.fixture-editor"]}`)
	newComputer(t, "darwin")
	if plan := runTargetPlan(t, PlanFlags{Manifest: mf}); plan.Modules != nil || plan.Target != "" {
		t.Errorf("without --target: target %q, modules %+v", plan.Target, plan.Modules)
	}
}

func TestPlanTargetSaysWhichPreferencesArrive(t *testing.T) {
	writeTargetCatalogue(t)
	placeOnHostOS(t, "darwin")
	noQueries(t)
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"windows","apps":[
  {"id":"writer","refs":{"windows":"Example.FixtureWriter"}},{"id":"browser","refs":{"windows":"Example.FixtureBrowser"}},
  {"id":"notes","refs":{"windows":"Example.FixtureNotes"}},{"id":"paint","refs":{"windows":"Example.FixturePaint"}}],"settings":[
  {"appId":"writer","moduleId":"apps.fixture-writer","id":"tabs","sourceOs":"windows","value":true},
  {"appId":"writer","moduleId":"apps.fixture-writer","id":"theme","sourceOs":"windows","value":true},
  {"appId":"browser","moduleId":"apps.fixture-browser","id":"default.http","sourceOs":"windows","value":true},
  {"appId":"notes","moduleId":"apps.fixture-notes","id":"tabs","sourceOs":"windows","value":true},
  {"appId":"paint","moduleId":"apps.fixture-paint","id":"tabs","sourceOs":"windows","value":true}]}`)
	radio := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"radio","driver":"flatpak","refs":{"linux":"org.example.Radio"}}],
  "settings":[{"appId":"radio","moduleId":"apps.fixture-radio","id":"sound","sourceOs":"linux","value":true}]}`)
	accept := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Example.FixtureNotes":{"allowLossy":true},"winget:Example.FixturePaint":{"alternative":"fixture-sketch"}}}`)
	const drift, absent = "drift ", " setting_owner_unavailable"
	for name, tc := range map[string]struct {
		flags PlanFlags
		want  map[[2]string]string
	}{
		"linux": {PlanFlags{Target: "linux"}, map[[2]string]string{
			{"writer", "tabs"}: drift, {"writer", "theme"}: " setting_unavailable", {"browser", "default.http"}: drift,
			{"notes", "tabs"}: absent, {"paint", "tabs"}: absent}},
		"linux with choices": {PlanFlags{Target: "linux", Choices: accept}, map[[2]string]string{{"notes", "tabs"}: drift, {"paint", "tabs"}: absent}},
		"a playback device":  {PlanFlags{Target: "linux", Manifest: radio}, map[[2]string]string{{"radio", "sound"}: " choose_playback_device"}},
		"windows":            {PlanFlags{Target: "windows"}, map[[2]string]string{{"writer", "theme"}: drift, {"browser", "default.http"}: " choose_in_system_settings"}},
	} {
		rows := 1
		if tc.flags.Manifest == "" {
			tc.flags.Manifest, rows = mf, 5
		}
		plan := runTargetPlan(t, tc.flags)
		if len(plan.Settings) != rows {
			t.Errorf("%s: %d rows for %d saved preferences: %+v", name, len(plan.Settings), rows, plan.Settings)
		}
		for key, want := range tc.want {
			got := plan.preference(key[0], key[1])
			if state := got.Status + " " + got.Reason; state != want && (want == drift || got.Status == "drift" || " "+got.Reason != want) {
				t.Errorf("%s: %v is %q, want %q", name, key, state, want)
			}
		}
	}
}

// comparisonFiles holds one file from each system, and one that names none and
// holds an app that the person installs. The apps are entries of the shipped
// catalogue, one per way of placing an app.
func comparisonFiles() map[string]string {
	const natives = `{"id":"tailscale","refs":{"windows":"Tailscale.Tailscale"}},{"id":"netbird","refs":{"windows":"Netbird.Netbird"}},
  {"id":"alacritty","refs":{"windows":"Alacritty.Alacritty"}},{"id":"digidoc","refs":{"windows":"RIA.eIDsoftware"}}`
	settings := func(source string) string {
		return fmt.Sprintf(`{"appId":"browser","moduleId":"apps.brave","id":"default.http","sourceOs":%[1]q,"value":true},
  {"appId":"music","moduleId":"apps.strawberry","id":"audio.directPlayback","sourceOs":%[1]q,"value":true},
  {"appId":"code","moduleId":"apps.vscode","id":"editor.tabSize","sourceOs":%[1]q,"value":4}`, source)
	}
	const windowsApps = natives + `,{"id":"browser","refs":{"windows":"Brave.Brave"}},{"id":"music","refs":{"windows":"StrawberryMusicPlayer.Strawberry"}},
  {"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}},{"id":"suite","refs":{"windows":"Adobe.CreativeCloud"}},
  {"id":"unknown","refs":{"windows":"Example.Unknown"}},{"id":"choco","driver":"chocolatey","refs":{"windows":"example-choco"}},
  {"id":"named-once","displayName":"Example","refs":{"windows":"Example.Named"}},{"id":"named-twice","driver":"chocolatey","displayName":"Example","refs":{"windows":"example-named"}}`
	several := strings.Replace(windowsApps, `{"id":"code",`, `{"id":"code","driver":"flatpak",`, 1)
	several = strings.Replace(several, `"Microsoft.VisualStudioCode"`, `"Microsoft.VisualStudioCode","linux":"com.visualstudio.code"`, 1)
	return map[string]string{
		"windows": `{"version":1,"name":"fixture","captureOs":"windows","apps":[` + windowsApps + `],"settings":[` + settings("windows") + `],
  "configModules":["apps.git"],"restore":[{"type":"copy","source":"./configs/git/c","target":"%USERPROFILE%\\.gitconfig","fromModule":"apps.git"}]}`,
		"linux": `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"browser","driver":"flatpak","refs":{"linux":"com.brave.Browser"}},
  {"id":"music","driver":"flatpak","refs":{"linux":"org.strawberrymusicplayer.strawberry"}},{"id":"code","driver":"flatpak","refs":{"linux":"com.visualstudio.code"}},
  {"id":"git","refs":{"linux":"git"}}],"settings":[` + settings("linux") + `],
  "sourceInventory":{"apt":["tailscale","netbird","ripgrep","mystery-package","libexample"]},"sourceInventorySections":{"apt":{"libexample":"libs"}}}`,
		"darwin": `{"version":1,"name":"fixture","captureOs":"darwin","apps":[{"id":"browser","driver":"brew","refs":{"darwin":"cask:brave-browser"}},
  {"id":"music","driver":"brew","refs":{"darwin":"cask:strawberry"}},{"id":"code","driver":"brew","refs":{"darwin":"cask:visual-studio-code"}},{"id":"git","refs":{"darwin":"git"}}],
  "settings":[` + settings("darwin") + `]}`,
		"": `{"version":1,"name":"fixture","apps":[` + several + `,{"id":"by-hand","manual":{"verifyPath":"/not-there/example"}},
  {"id":"lane","driver":"flatpak","refs":{"linux":"org.example.App"}},{"id":"tap","driver":"brew","refs":{"darwin":"example"}}],"settings":[` + settings("windows") + `],
  "restore":[{"type":"copy","source":"./configs/example","target":"~/.example"},{"type":"registry-set","key":"HKCU\\Software\\Example","valueName":"Theme","valueType":"REG_SZ","data":"x"}]}`,
	}
}

// plan --target says for a new computer what plan says on it, for every pair of
// systems. Only the offer of the package manager, the line that the administrator types, the
// names of the playback devices and a default browser that is not there yet need that computer.
func TestPlanTargetAgreesWithPlanOnThatSystem(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", root)
	// The person accepts the DigiDoc client, which else waits for consent.
	accept := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:RIA.eIDsoftware":{"allowLossy":true}}}`)
	for source, content := range comparisonFiles() {
		mf := writeTempManifest(t, content)
		for n, target := range modules.PlatformOSes() {
			t.Run(cmpName(source)+" to "+target, func(t *testing.T) {
				natives, choices := target == "linux" && (source == "windows" || source == ""), ""
				if natives {
					choices = accept
				}
				newComputer(t, target)
				there := runTargetPlan(t, PlanFlags{Manifest: mf, Choices: choices})
				placeOnHostOS(t, modules.PlatformOSes()[(n+1)%3])
				noQueries(t)
				here := runTargetPlan(t, PlanFlags{Manifest: mf, Choices: choices, Target: target})
				if here.Target != target {
					t.Errorf("target %q", here.Target)
				}
				for i := range there.Actions {
					if m := there.Actions[i].Mapping; m != nil {
						m.Native = nil
					}
				}
				for _, result := range []*PlanResult{here, there} {
					for i := range result.Actions {
						if a := &result.Actions[i]; a.Reason == "native_preview_required" {
							a.Message = ""
						}
					}
				}
				for i := range there.Settings {
					s := &there.Settings[i]
					if s.Reason == "handler_unavailable" {
						s.Status, s.Reason = "drift", ""
					}
					s.PlaybackDevices = nil
				}
				if s := here.preference("code", "editor.tabSize"); target == "linux" && source != "darwin" && s.Status != "drift" {
					t.Errorf("the preference of an app that installs: %+v", s)
				}
				here.Target, here.Modules = "", nil
				there.RestoreEntries, there.NetworkPaths = nil, nil // what this computer would write
				want, _ := json.MarshalIndent(there, "", " ")
				got, _ := json.MarshalIndent(here, "", " ")
				if string(got) != string(want) {
					t.Errorf("--target %s says\n%s\nplan on it says\n%s", target, got, want)
				}
				for _, id := range []string{"tailscale", "netbird", "alacritty", "digidoc"} {
					if !natives {
						break
					}
					if a := here.row(id); a.PlannedAction != "skip" || a.Reason != "native_preview_required" {
						t.Errorf("%s is promised: %+v", id, a)
					}
				}
			})
		}
	}
}

func cmpName(source string) string {
	if source == "" {
		return "no system"
	}
	return source
}

// The event of a row carries the reference of its package, or the ID of an app that a
// person installs by hand, on every system.
func TestAPlanEventNamesItsRow(t *testing.T) {
	path := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"by-hand","displayName":"By Hand","manual":{"verifyPath":"~/not-there"}},
  {"id":"tool","refs":{"windows":"Example.Tool","linux":"hello","darwin":"jq"}}]}`)
	for goos, ref := range map[string]string{"windows": "Example.Tool", "linux": "hello", "darwin": "jq"} {
		newComputer(t, goos)
		out := captureStderr(t, func() {
			if _, err := RunPlan(PlanFlags{Manifest: path, Events: "jsonl"}); err != nil {
				t.Fatal(err)
			}
		})
		var ids []string
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			var e struct{ Event, ID string }
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatalf("on %s: %q: %v", goos, line, err)
			}
			if e.Event == "item" {
				ids = append(ids, e.ID)
			}
		}
		want := []string{"by-hand", ref}
		slices.Sort(ids)
		if slices.Sort(want); !slices.Equal(ids, want) {
			t.Errorf("on %s the events are for %q, want %q", goos, ids, want)
		}
	}
}
