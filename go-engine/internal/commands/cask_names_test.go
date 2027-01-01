// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// Endstate's own catalogue names the browser, and the list of a release names the others. Only the studio has no
// name: it is from another tap or newer than the release. Two casks share a name.
const (
	namedCask   = "cask:example-viewer"
	kitCask     = "cask:example-kit"
	unnamedCask = "cask:example-studio"
	browserCask = "cask:example-browser"
	safeCask    = "cask:example-safe"
	oldSafeCask = "cask:example-safe@7"
	caskSave    = `{"version": 1, "name": "casks", "captureOs": "darwin", "apps": [
		{"id": "example-viewer", "displayName": "example-viewer", "driver": "brew", "refs": {"darwin": "cask:example-viewer"}},
		{"id": "example-kit", "driver": "brew", "refs": {"darwin": "cask:example-kit"}},
		{"id": "example-studio", "displayName": "example-studio", "driver": "brew", "refs": {"darwin": "cask:example-studio"}},
		{"id": "example-browser", "displayName": "example-browser", "driver": "brew", "refs": {"darwin": "cask:example-browser"}},
		{"id": "example-safe", "displayName": "example-safe", "driver": "brew", "refs": {"darwin": "cask:example-safe"}},
		{"id": "example-safe@7", "displayName": "example-safe@7", "driver": "brew", "refs": {"darwin": "cask:example-safe@7"}},
		{"id": "example-tool", "displayName": "example-tool", "driver": "brew", "refs": {"darwin": "example-tool"}}]}`
	shippedCaskNames = `{"caskNames": {"example-viewer": "Sample Picture Viewer", "example-kit": "Sample SDK", "example-tool": "Not this one",
		"example-browser": "Sample Company Browser", "example-safe@7": "Sample Safe", "example-safe": "Sample Safe"}}`
	ownBrowserName = `{"schemaVersion": 1, "id": "example-browser", "displayName": "Sample Browser", "nix": {"attribute": "example-browser"}, "aliases": {"debian": ["example-browser"]}}`
)

var shownCaskNames = map[string]string{namedCask: "Sample Picture Viewer", kitCask: "Sample SDK", unnamedCask: "example-studio", browserCask: "Sample Browser",
	safeCask: "Sample Safe", oldSafeCask: "Sample Safe (example-safe@7)", "example-tool": "example-tool"}

func withCaskNames(t *testing.T) (reads *int) {
	t.Helper()
	was, host, lookup, root := caskNamesFn, hostOSFn, updateDriverFn, resolveRepoRootFn
	t.Cleanup(func() { caskNamesFn, hostOSFn, updateDriverFn, resolveRepoRootFn = was, host, lookup, root })
	hostOSFn = func() string { return "darwin" }
	folder := t.TempDir()
	for name, text := range map[string]string{"app-descriptions.json": shippedCaskNames, "packages/example-browser.jsonc": ownBrowserName} {
		path := filepath.Join(folder, "catalog", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resolveRepoRootFn = func() string { return folder }
	reads = new(int)
	names := loadCaskNames()
	caskNamesFn = func() map[string]string {
		*reads++
		return names
	}
	return reads
}

// macWith is a Mac on which Homebrew and Nix have these packages.
func macWith(t *testing.T, nix realizer.Set, refs ...string) {
	t.Helper()
	recordMac(t, &fakeRealizer{currentSet: nix}, nil)
	lane := &fakeBrewEnumerator{}
	for _, ref := range refs {
		lane.apps = append(lane.apps, driver.InstalledPackage{Ref: ref, DisplayName: strings.TrimPrefix(ref, "cask:"), Version: "1.0"})
	}
	newBrewDriverFn = func() (driver.Driver, error) { return lane, nil }
}

// bareNames answers like Homebrew, whose only name for a cask is its token.
type bareNames struct{ *fakeBrewDriver }

func (b bareNames) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	found, err := b.fakeBrewDriver.DetectBatch(refs)
	for ref, one := range found {
		one.DisplayName = strings.TrimPrefix(ref, "cask:")
		found[ref] = one
	}
	return found, err
}

func wantNames(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for ref := range want {
		if _, there := got[ref]; !there {
			t.Errorf("%s: nothing for %s", what, ref)
		}
	}
	for ref, name := range got {
		if wanted, known := want[ref]; !known || name != wanted {
			t.Errorf("%s: %s has the name %q, want %q", what, ref, name, wanted)
		}
	}
}

func TestEveryAnswerShowsTheNameOfACask(t *testing.T) {
	withCaskNames(t)
	refs := slices.Sorted(maps.Keys(shownCaskNames))
	macWith(t, realizer.Set{}, refs...)

	lines := captureEvents(t)
	saved, result := seenCapture(t, CaptureFlags{Events: "jsonl"})
	got := map[string]string{}
	for _, app := range result.AppsIncluded {
		ref := strings.TrimPrefix(app.ExcludeID, "brew:")
		got[ref] = app.Name
		if wantID := strings.TrimPrefix(ref, "cask:"); app.ManifestID != wantID {
			t.Errorf("%s has the ID %q, want %q", ref, app.ManifestID, wantID)
		}
		if isTool := app.Kind != ""; isTool != !isCaskRef(ref) { // whatever the name of a cask says
			t.Errorf("%s has the kind %q", ref, app.Kind)
		}
	}
	wantNames(t, "capture", got, shownCaskNames)
	wantNames(t, "events of capture", namesOfEvents(t, lines, "detected"), shownCaskNames)
	for _, app := range readManifestApps(t, saved) { // the save keeps the token, so that the next update knows the app by it
		if app["displayName"] != app["id"] {
			t.Errorf("the save has %v", app)
		}
	}

	shown := scan(t, ScanFlags{Manifest: captureOutputPathForTest(saved)}).Apps
	got = map[string]string{}
	for _, app := range shown {
		got[app.Ref] = app.Name
		if app.Change != "same" {
			t.Errorf("scan: %+v", app)
		}
	}
	wantNames(t, "scan", got, shownCaskNames)
	if !slices.IsSortedFunc(shown, func(a, b ScanApp) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }) {
		t.Errorf("scan is not sorted by the names that it shows: %+v", shown)
	}

	path := writeTempManifest(t, caskSave)
	wantNamesOfSave(t, lines, path, shownCaskNames)
	offered := runUpdates(t, "darwin", "", map[string]fakeLister{"brew": lists(driver.UpdateList{
		Updates:    []driver.Update{{Ref: namedCask, Version: "1.0", Available: "2.0"}, {Ref: "example-tool", Version: "1.0", Available: "2.0"}},
		NotChecked: []driver.NotChecked{{Ref: kitCask, Reason: driver.UpdateByItself}, {Ref: unnamedCask, Reason: driver.UpdateNoVersion}},
	})})
	got = map[string]string{}
	for _, row := range offered.Updates {
		got[row.Ref] = row.Name
	}
	for _, row := range offered.NotChecked {
		got[row.Ref] = row.Name
	}
	wantNames(t, "updates", got, map[string]string{namedCask: "Sample Picture Viewer", kitCask: "Sample SDK", unnamedCask: "", "example-tool": ""})
}

// wantNamesOfSave compares the names that each command gives for the apps of the save at path.
func wantNamesOfSave(t *testing.T, lines eventLines, path string, want map[string]string) {
	t.Helper()
	inspected, err := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, app := range inspected.(*ProfileInspectResult).Apps {
		got[app.PackageRefs[0]] = app.DisplayName
	}
	wantNames(t, "profile inspect", got, want)

	for name, installed := range map[string]bool{"present": true, "missing": false} {
		here := map[string]bool{}
		for _, ref := range slices.Collect(maps.Keys(want)) {
			here[ref] = installed
		}
		listed := []string{"example-other"} // a list without any package is no answer of Homebrew
		if installed {
			listed = append(listed, slices.Collect(maps.Keys(want))...)
		}
		macWith(t, realizer.Set{}, listed...)
		got := map[string]string{}
		for _, app := range scan(t, ScanFlags{Manifest: path}).Apps {
			if app.Ref != "example-other" {
				got[app.Ref] = app.Name
			}
		}
		wantNames(t, "scan, "+name, got, want)

		withVerifyPlanRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return bareNames{&fakeBrewDriver{installed: here}}, nil }, func() {
			got := map[string]string{}
			planned, err := RunPlan(PlanFlags{Manifest: path, Events: "jsonl"})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range planned.(*PlanResult).Actions {
				got[row.Ref] = row.DisplayName
			}
			wantNames(t, "plan, "+name, got, want)
			wantNames(t, "events of plan, "+name, namesOfEvents(t, lines, ""), want)

			got = map[string]string{}
			preview, err := RunApply(ApplyFlags{Manifest: path, DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range preview.(*ApplyResult).Actions {
				got[derefRef(row.Ref)] = row.Name
				if isCaskRef(derefRef(row.Ref)) && row.Kind != "" {
					t.Errorf("the preview calls %q a %s", row.Name, row.Kind)
				}
			}
			wantNames(t, "preview, "+name, got, want)

			got = map[string]string{}
			verified, err := RunVerify(VerifyFlags{Manifest: path})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range verified.(*VerifyResult).Results {
				got[row.Ref] = row.Name
			}
			wantNames(t, "verify, "+name, got, want)
		})
	}
}

// namesOfEvents gives the name of each item event with this reason, or of each one, by its ID.
func namesOfEvents(t *testing.T, lines eventLines, reason string) map[string]string {
	t.Helper()
	names := map[string]string{}
	for {
		select {
		case event := <-lines:
			id, _ := event["id"].(string)
			if event["event"] == "item" && (reason == "" || event["reason"] == reason) {
				names[id], _ = event["name"].(string)
			}
		default:
			return names
		}
	}
}

// One save with names of the person, with tokens and with the other forms that a person can write by hand.
func TestEveryCommandHasOneNameForACaskOfASave(t *testing.T) {
	withCaskNames(t)
	const longCask, otherCask, bareCask = "cask:homebrew/cask/example-kit", "cask:example/tools/example-viewer", "cask:example-lamp"
	path := writeTempManifest(t, strings.Replace(strings.NewReplacer(
		`"displayName": "example-viewer"`, `"displayName": "My Viewer"`,
		`"displayName": "example-studio"`, `"displayName": "My Studio"`,
		`cask:example-kit`, longCask,
	).Replace(caskSave), `"apps": [`, `"apps": [
		{"id": "other-viewer", "driver": "brew", "refs": {"darwin": "`+otherCask+`"}},
		{"id": "lamp", "displayName": "lamp", "driver": "brew", "refs": {"darwin": "`+bareCask+`"}},`, 1))
	want := map[string]string{namedCask: "My Viewer", unnamedCask: "My Studio", longCask: "Sample SDK", browserCask: "Sample Browser", safeCask: "Sample Safe",
		oldSafeCask: "Sample Safe (example-safe@7)", otherCask: "example-viewer", bareCask: "lamp", "example-tool": "example-tool"}
	lines := captureEvents(t)
	wantNamesOfSave(t, lines, path, want)

	macWith(t, realizer.Set{}, slices.Collect(maps.Keys(want))...)
	_, result := seenCapture(t, CaptureFlags{Update: true, Manifest: path})
	got := map[string]string{}
	for _, app := range result.AppsIncluded {
		got[strings.TrimPrefix(app.ExcludeID, "brew:")] = app.Name
	}
	want[bareCask] = "example-lamp" // Homebrew's token takes the place of an ID
	wantNames(t, "capture --update", got, want)
}

// On another system, a save from a Mac has the same names.
func TestACaskHasItsNameOnAnotherSystem(t *testing.T) {
	withCaskNames(t)
	path := writeTempManifest(t, caskSave)
	for _, goos := range []string{"linux", "windows"} {
		hostOSFn = func() string { return goos }
		_, _, name, _ := unsupportedDriverDetails(manifest.App{ID: "example-viewer", DisplayName: "example-viewer", Driver: "brew", Refs: map[string]string{"darwin": namedCask}})
		if name != "Sample Picture Viewer" {
			t.Errorf("%s: a setup has the name %q", goos, name)
		}
		inspected, err := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, app := range inspected.(*ProfileInspectResult).Apps {
			got[app.PackageRefs[0]] = app.DisplayName
		}
		wantNames(t, "profile inspect on "+goos, got, shownCaskNames)
	}
}

func TestAWarningHasTheNameOfTheCask(t *testing.T) {
	withCaskNames(t)
	cask := capturedApp{ID: "example-viewer", Name: "example-viewer", Driver: "brew", SeenSource: "brew", Refs: map[string]string{"darwin": namedCask}}
	out := &excludedApps{similar: []similarApp{{capturedApp: capturedApp{ID: "viewer", Name: "viewer", SeenSource: "nix"}, inSave: cask.ID}}}
	warnings := out.warnings(nil, []capturedApp{cask}, nil)
	if len(warnings) != 1 || !strings.Contains(warnings[0].Message, ": Sample Picture Viewer (example-viewer).") {
		t.Errorf("the warning is %+v", warnings)
	}
	saved := savedAppOf(manifest.App{ID: "example-viewer", DisplayName: "My Viewer", Driver: "brew", Refs: map[string]string{"darwin": namedCask}})
	saved.Name = "Sample Viewer" // the package catalogue has another one
	if saved.shown() != "My Viewer" {
		t.Errorf("a saved cask has the name %q", saved.shown())
	}

	var save manifest.Manifest
	save.WaitingApps = []manifest.WaitingApp{{
		App:   json.RawMessage(`{"id": "example-viewer", "displayName": "example-viewer", "driver": "brew", "refs": {"darwin": "cask:example-viewer"}}`),
		MayBe: manifest.LeftOutApp{Source: "brew", Ref: kitCask, Name: "example-kit"},
	}}
	waiting := waitingInSave(&save)
	if len(waiting) != 1 || !strings.Contains(waiting[0].Message, "Sample Picture Viewer and Sample SDK may be the same program.") {
		t.Errorf("the warning about waiting apps is %+v", waiting)
	}
	unread, _ := unreadAppsIn([]manifest.LeftOutApp{{Source: "brew", Ref: namedCask, Name: "example-viewer"}, {Source: "brew", Ref: "example-tool"}}, nil, nil, "")
	if len(unread) != 2 || unread[0].Name != "Sample Picture Viewer" || unread[1].Name != "" {
		t.Errorf("the unread apps are %+v", unread)
	}
}

func TestOnlyOneCaskHasASharedNameAlone(t *testing.T) {
	folder := t.TempDir()
	for id, name := range map[string]string{"example-long-browser": "Sample Browser", "example-editor": "Sample Editor"} {
		text := strings.NewReplacer("example-browser", id, "Sample Browser", name).Replace(ownBrowserName)
		if err := os.WriteFile(filepath.Join(folder, id+".jsonc"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	packages, err := packagecatalog.Load(folder)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		packages      *packagecatalog.Catalog
		shipped, want map[string]string
	}{
		"the shortest token": {nil,
			map[string]string{"safe@7": "Sample Safe", "safe": "sample safe", "a-safe": "Sample Safe", "lamp": "Lamp"},
			map[string]string{"safe@7": "Sample Safe (safe@7)", "safe": "sample safe", "a-safe": "Sample Safe (a-safe)", "lamp": "Lamp"}},
		"a name that is a token": {nil,
			map[string]string{"lamp": "lamp", "lamp@beta": "lamp"},
			map[string]string{"lamp": "lamp", "lamp@beta": "lamp (lamp@beta)"}},
		"our own name": {packages,
			map[string]string{"example-long-browser": "Sample Company Browser", "browser": "Sample Browser", "company": "Sample Company Browser"},
			map[string]string{"example-long-browser": "Sample Browser", "browser": "Sample Browser (browser)", "company": "Sample Company Browser", "example-editor": "Sample Editor"}},
		"our own name of no cask": {packages,
			map[string]string{"sample-editor-app": "Sample Editor"},
			map[string]string{"sample-editor-app": "Sample Editor", "example-editor": "Sample Editor", "example-long-browser": "Sample Browser"}},
		"no list": {nil, nil, map[string]string{}},
	} {
		wantNames(t, name, caskNames(tc.packages, tc.shipped), tc.want)
	}
}

func TestANameThatSaysMoreThanTheTokenStays(t *testing.T) {
	reads := withCaskNames(t)
	for _, tc := range []struct{ ref, id, saved, want string }{
		{"example-viewer", "", "example-viewer", "example-viewer"},                          // a formula with the token of a cask
		{"cask:other/tap/example-viewer", "", "other/tap/example-viewer", "example-viewer"}, // the other app has the name of the list
		{"cask:other/tap/example-viewer", "viewer", "viewer", "example-viewer"},
		{"cask:other/tap/example-viewer", "viewer", "My Viewer", "My Viewer"},
		{"other/tap/example-tool", "", "other/tap/example-tool", "example-tool"},
		{"other/tap/example-tool", "tool", "My tool", "My tool"},
		{"github:other/tools#example-tool", "tool", "", ""}, // a package of Nix
		{"cask:homebrew/cask/example-viewer", "", "homebrew/cask/example-viewer", "Sample Picture Viewer"},
		{"cask:Homebrew/Cask/example-studio", "", "", "example-studio"},
		{namedCask, "viewer", "My Viewer", "My Viewer"},
		{namedCask, "viewer", "viewer", "Sample Picture Viewer"},
		{namedCask, "", namedCask, "Sample Picture Viewer"},
		{namedCask, "", "", "Sample Picture Viewer"},
		{unnamedCask, "Studio", "Studio", "Studio"},
		{unnamedCask, "", unnamedCask, "example-studio"},
		{unnamedCask, "", "", "example-studio"},
	} {
		if got := shownName(tc.ref, tc.id, tc.saved); got != tc.want {
			t.Errorf("%s with %q: %q, want %q", tc.ref, tc.saved, got, tc.want)
		}
	}
	*reads = 0
	shownName("example-tool", "", "example-tool")
	shownName(namedCask, "", "My Viewer")
	if *reads != 0 {
		t.Errorf("the names were read %d times without a need", *reads)
	}
}

// The save knows a left-out app by its token, whatever name it has.
func TestALeftOutCaskStaysOutWhenNixHasIt(t *testing.T) {
	withCaskNames(t)
	others := []string{kitCask, unnamedCask, browserCask, safeCask, oldSafeCask, "example-tool"}
	for name, tc := range map[string]struct {
		name string
		here []string // when the person leaves the app out
	}{
		"the token":                        {"example-viewer", append([]string{namedCask}, others...)},
		"a name":                           {"My Viewer", append([]string{namedCask}, others...)},
		"a name, and the cask is not here": {"My Viewer", others}, // so only the save says what it is
	} {
		t.Run(name, func(t *testing.T) {
			path := writeTempManifest(t, strings.Replace(caskSave, `"displayName": "example-viewer"`, `"displayName": "`+tc.name+`"`, 1))
			macWith(t, realizer.Set{}, append([]string{namedCask}, others...)...)
			saved, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: path})
			macWith(t, realizer.Set{}, tc.here...)
			without, result := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(saved), Exclude: "brew:" + namedCask})
			wantLeftOut(t, without, "brew "+namedCask)
			if len(result.AppsIncluded) != len(others) {
				t.Errorf("the save has %+v", result.AppsIncluded)
			}

			macWith(t, nixSetWithVersion("example-viewer", "1.0"), others...)
			_, result = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(without)})
			for _, app := range result.AppsIncluded {
				if strings.Contains(app.ManifestID, "example-viewer") {
					t.Errorf("the left-out app is in the save again: %+v", app)
				}
			}
		})
	}
}

// Homebrew only lists the token, and that is no better name than the one in the save.
func TestAnUpdateKeepsTheNameOfTheSave(t *testing.T) {
	withCaskNames(t)
	path := writeTempManifest(t, strings.NewReplacer(`"displayName": "example-viewer"`, `"displayName": "My Viewer"`,
		`"displayName": "example-studio"`, `"displayName": "My Studio"`).Replace(caskSave))
	macWith(t, realizer.Set{}, slices.Collect(maps.Keys(shownCaskNames))...)
	updated, result := seenCapture(t, CaptureFlags{Update: true, Manifest: path})
	got := map[string]string{}
	for _, app := range readManifestApps(t, updated) {
		got[app["id"].(string)] = app["displayName"].(string)
	}
	wantNames(t, "save", got, map[string]string{"example-viewer": "My Viewer", "example-studio": "My Studio", "example-kit": "example-kit", "example-tool": "example-tool",
		"example-browser": "example-browser", "example-safe": "example-safe", "example-safe@7": "example-safe@7"})
	got = map[string]string{}
	for _, app := range result.AppsIncluded {
		got[app.ManifestID] = app.Name
	}
	wantNames(t, "answer", got, map[string]string{"example-viewer": "My Viewer", "example-studio": "My Studio", "example-kit": "Sample SDK", "example-tool": "example-tool",
		"example-browser": "Sample Browser", "example-safe": "Sample Safe", "example-safe@7": "Sample Safe (example-safe@7)"})
}

// Homebrew keeps one cask of a token, from any tap. Every command says the same about each reference.
func TestEveryCommandKnowsTheTapOfACask(t *testing.T) {
	const own, tap = "cask:homebrew/cask/example-viewer", "cask:example/tools/example-viewer"
	for _, test := range []struct {
		saved, installed string
		here             bool
	}{
		{tap, "example-viewer", false},
		{tap, "example/tools/example-viewer", true},
		{tap, "example/other/example-viewer", false},
		{own, "example-viewer", true},
		{own, "example/tools/example-viewer", false},
		{namedCask, "example-viewer", true},
		{namedCask, "example/tools/example-viewer", true}, // an older save
	} {
		macWithApps(t, driverOf(&fakebrew.Homebrew{Has: []fakebrew.Package{{Name: test.installed, Version: "3.4", Cask: true}}}), nil)
		placeOnHostOS(t, "darwin")
		path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "computerId": "`+computerID()+`", "readSources": ["brew"], "apps": [{"id": "viewer", "driver": "brew", "seenSource": "brew", "seenVersion": "3.4", "refs": {"darwin": "`+test.saved+`"}}]}`)
		plan, failure := RunPlan(PlanFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		preview, failure := RunApply(ApplyFlags{Manifest: path, DryRun: true})
		if failure != nil {
			t.Fatal(failure)
		}
		apply, failure := RunApply(ApplyFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		verify, failure := RunVerify(VerifyFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		change := ""
		for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
			if row.Saved != nil {
				change += row.Change
			}
		}
		got := plan.(*PlanResult).Actions[0].CurrentStatus + " " + preview.(*ApplyResult).Actions[0].Status + " " +
			apply.(*ApplyResult).Actions[0].Status + " " + verify.(*VerifyResult).Results[0].Status + " " + change
		want := "missing to_install failed fail gone"
		if test.here {
			want = "present present present pass same"
		}
		if got != want {
			t.Errorf("%s with %s installed: the commands say %s, want %s", test.saved, test.installed, got, want)
		}
	}
}

// Homebrew's own tap has another app under this token. An earlier engine saved the token alone.
func TestACaskOfAnotherTapIsOneAppInAnOlderSave(t *testing.T) {
	withCaskNames(t)
	const tapCask, other = "cask:example/tools/example-viewer", "cask:example-kit"
	macWith(t, realizer.Set{}, tapCask, other)
	saved, _ := seenCapture(t, CaptureFlags{})
	for _, app := range readManifestApps(t, saved) {
		if ref := app["refs"].(map[string]any)["darwin"]; ref != other && (ref != tapCask || app["id"] != "example/tools/example-viewer") {
			t.Errorf("a new save has %v", app)
		}
	}
	macWith(t, realizer.Set{}, namedCask, other)
	older, _ := seenCapture(t, CaptureFlags{})
	without, _ := seenCapture(t, CaptureFlags{Exclude: "example-viewer"})

	macWith(t, realizer.Set{}, tapCask, other)
	changes := func(path string) string {
		var rows []string
		for _, app := range scan(t, ScanFlags{Manifest: captureOutputPathForTest(path)}).Apps {
			rows = append(rows, app.Name+" "+app.Change)
		}
		slices.Sort(rows)
		return strings.Join(rows, ", ")
	}
	if got := changes(older); got != "Sample SDK same, example-viewer same" {
		t.Errorf("the list says %q of an older save", got)
	}
	updated, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(older)})
	refs := map[string]any{}
	for _, app := range readManifestApps(t, updated) {
		refs[app["id"].(string)] = app["refs"].(map[string]any)["darwin"]
	}
	if len(refs) != 2 || refs["example-viewer"] != tapCask || refs["example-kit"] != other {
		t.Errorf("an update of an older save has %v", refs)
	}
	if got := changes(updated); got != "Sample SDK same, example-viewer same" {
		t.Errorf("the list says %q after the update", got)
	}
	updated, _ = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(without)})
	if apps := readManifestApps(t, updated); len(apps) != 1 {
		t.Errorf("the left-out cask is back: %v", apps)
	}

	// A save with both has two apps, and the installed one is the one with the tap.
	both := writeTempManifest(t, strings.Replace(caskSave, `"apps": [`, `"apps": [{"id": "other-viewer", "driver": "brew", "refs": {"darwin": "`+tapCask+`"}},`, 1))
	for _, app := range scan(t, ScanFlags{Manifest: both}).Apps {
		if app.Ref == namedCask && app.Version != "" || app.Ref == tapCask && (app.Version == "" || app.Saved == nil) {
			t.Errorf("of a save with both casks the list has %+v", app)
		}
	}
	updated, _ = seenCapture(t, CaptureFlags{Update: true, Manifest: both})
	if apps := readManifestApps(t, updated); len(apps) != 8 {
		t.Errorf("an update of a save with both casks has %d apps", len(apps))
	}

	// The other way round they are two apps.
	macWith(t, realizer.Set{}, namedCask, other)
	if got := changes(saved); got != "Sample Picture Viewer new, Sample SDK same, example-viewer gone" {
		t.Errorf("the list says %q of the cask of Homebrew's own tap", got)
	}
}
