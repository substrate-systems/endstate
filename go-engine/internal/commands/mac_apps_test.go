// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/macapps"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// brewWithCasks also says which apps its casks bring.
type brewWithCasks struct {
	fakeBrewEnumerator
	answer string
	fails  error
	asked  int
}

func (b *brewWithCasks) InstalledCasks(context.Context) (*caskmatch.List, error) {
	b.asked++
	if b.fails != nil {
		return nil, b.fails
	}
	return caskmatch.ReadInstalled(strings.NewReader(b.answer))
}

const playerCask = `{"casks":[{"token":"player","artifacts":[{"app":["Player.app"],"target":"/Applications/Player.app"}]}]}`

// macWithApps is a Mac without Nix whose own folder of apps has apps, by file name. The value is the bundle identifier,
// the version, and the name when it is not the one of the file.
func macWithApps(t *testing.T, homebrew driver.Driver, apps map[string]string) (folder string) {
	t.Helper()
	recordMac(t, noNix(), nil)
	newBrewDriverFn = func() (driver.Driver, error) { return homebrew, nil }
	home, folders := t.TempDir(), macAppFoldersFn
	t.Cleanup(func() { macAppFoldersFn = folders })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder = filepath.Join(home, "Applications")
	macAppFoldersFn = func() []macAppFolder {
		return []macAppFolder{{filepath.Join(home, "none"), "/Applications"}, {folder, "${home}/Applications"}}
	}
	for file, says := range apps {
		putMacApp(t, folder, file, says)
	}
	return folder
}

func putMacApp(t *testing.T, folder, file, says string) {
	t.Helper()
	id, rest, _ := strings.Cut(says, " ")
	version, name, _ := strings.Cut(rest, " ")
	name = cmp.Or(name, strings.TrimSuffix(filepath.Base(file), ".app"))
	putFile(t, filepath.Join(folder, file, "Contents", "Info.plist"), `<plist version="1.0"><dict><key>CFBundleName</key><string>`+name+
		`</string><key>CFBundleIdentifier</key><string>`+id+`</string><key>CFBundleShortVersionString</key><string>`+version+
		`</string><key>CFBundleIconFile</key><string>AppIcon</string></dict></plist>`)
}

func oneCask() *brewWithCasks {
	return &brewWithCasks{answer: playerCask, fakeBrewEnumerator: fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "cask:player", DisplayName: "player", Version: "3.0"}}}}
}

func savedApps(t *testing.T, path string) (apps []manifest.App) {
	t.Helper()
	var saved manifest.Manifest
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &saved); err != nil {
		t.Fatal(err)
	}
	return saved.Apps
}

func TestAMacSavesTheAppsThatNoPackageBrings(t *testing.T) {
	folder := macWithApps(t, oneCask(), map[string]string{
		"Player.app":         "org.example.player 3.0",
		"Notes {2}.app":      "org.example.Notes 1.2",
		"Maker/Drawing.app":  "org.example.drawing 5",
		"Clock.app":          "com.apple.clock 1",
		"Pages.app":          "com.apple.pages 14",
		"Safari.app":         "com.apple.Safari 18",
		"Nix Apps/Shell.app": "org.example.shell 1",
	})
	putFile(t, filepath.Join(folder, "Pages.app", "Contents", "_MASReceipt", "receipt"), "x")
	old := macIconFn
	t.Cleanup(func() { macIconFn = old })
	var icons []string
	macIconFn = func(path, icon string) ([]byte, error) {
		icons = append(icons, filepath.Base(path)+" "+icon)
		return nil, os.ErrNotExist
	}

	path := saveOf(t)
	got := map[string]string{}
	for _, app := range savedApps(t, path) {
		if app.Manual != nil {
			if len(app.Refs) != 0 || app.Driver != "" {
				t.Errorf("%s names a package: %+v", app.ID, app)
			}
			if fromStore := app.Manual.Instructions == "From the App Store."; fromStore != (app.ID == "com.apple.pages") {
				t.Errorf("%s has the instructions %q", app.ID, app.Manual.Instructions)
			}
			got[app.ID] = strings.Join([]string{app.DisplayName, app.SeenVersion, app.SeenSource, app.Manual.VerifyPath}, "|")
		} else if app.ID != "player" {
			t.Errorf("the save has %+v", app)
		}
	}
	want := map[string]string{
		"org.example.notes":   "Notes {2}|1.2|other|${home}/Applications/Notes ?2?.app",
		"org.example.drawing": "Drawing|5|other|${home}/Applications/Maker/Drawing.app",
		"com.apple.pages":     "Pages|14|other|${home}/Applications/Pages.app",
		"com.apple.clock":     "Clock|1|other|${home}/Applications/Clock.app", // Apple made it, and the person got it from its website
	}
	for id, row := range want {
		if got[id] != row {
			t.Errorf("%s is %q, want %q", id, got[id], row)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the save has %v", got)
	}
	if !slices.Contains(icons, "Drawing.app AppIcon") {
		t.Errorf("it read the icons %q", icons)
	}

	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	hostOSFn = func() string { return "darwin" }
	if err := os.RemoveAll(filepath.Join(folder, "Maker")); err != nil {
		t.Fatal(err)
	}
	opened, failure := RunApply(ApplyFlags{Manifest: path, DryRun: true})
	if failure != nil {
		t.Fatal(failure)
	}
	for _, row := range opened.(*ApplyResult).Actions {
		status := map[string]string{"org.example.notes": "present", "com.apple.pages": "present", "com.apple.clock": "present", "org.example.drawing": "to_install"}[row.ID]
		if row.ID != "player" && (row.Driver != "manual" || row.Status != status) {
			t.Errorf("the save opens with %+v", row)
		}
	}
}

func TestAMacComparesTheAppsThatNoPackageBrings(t *testing.T) {
	homebrew := oneCask()
	folder := macWithApps(t, homebrew, map[string]string{"Notes.app": "org.example.notes 1.2", "Drawing.app": "org.example.drawing 5", "Player.app": "org.example.player 3.0"})
	path := saveOf(t)
	changes := func() map[string]string {
		got := map[string]string{}
		for _, app := range scan(t, ScanFlags{Manifest: path}).Apps {
			got[app.Name] = strings.TrimSpace(app.Source + " " + app.Change + " " + app.Direction)
		}
		return got
	}
	if got := changes(); len(got) != 3 || got["Notes"] != "other same" || got["Drawing"] != "other same" || got["player"] != "brew same" {
		t.Errorf("nothing changed, and the list says %v", got)
	}
	if err := os.RemoveAll(filepath.Join(folder, "Drawing.app")); err != nil {
		t.Fatal(err)
	}
	putMacApp(t, folder, "Notes.app", "org.example.notes 1.3")
	putMacApp(t, folder, "Later.app", "org.example.later 1")
	if got := changes(); len(got) != 4 || got["Notes"] != "other moved newer" || got["Drawing"] != "other gone" || got["Later"] != "other new" {
		t.Errorf("the list says %v", got)
	}

	for _, fails := range []error{nil, errors.New("failed")} { // a Homebrew that fails takes no app out of the save
		homebrew.fails = fails
		withFakeGenerations(nil, nil, func() {
			if _, err := RunCapture(CaptureFlags{Update: true, Manifest: path, Out: path}); err != nil {
				t.Fatal(err)
			}
		})
		homebrew.fails = nil
		if got := changes(); got["Notes"] != "other same" || got["Later"] != "other same" {
			t.Errorf("after an update the list says %v", got)
		}
	}
}

// Without the list of casks an app of Homebrew would stand twice in the save.
func TestAMacThatCannotAskForTheCasksSavesNoOtherApp(t *testing.T) {
	apps := map[string]string{"Notes.app": "org.example.notes 1.2", "Player.app": "org.example.player 3.0"}
	fails := func(err error) *brewWithCasks {
		homebrew := oneCask()
		homebrew.fails = err
		return homebrew
	}
	for name, test := range map[string]struct {
		homebrew *brewWithCasks
		flags    CaptureFlags
		status   string
		want     []string
	}{
		"it fails":                 {fails(errors.New("failed")), CaptureFlags{}, "failed/command_failed", []string{"player"}},
		"it is not here":           {fails(brew.ErrBrewNotAvailable), CaptureFlags{}, "succeeded", []string{"org.example.notes", "org.example.player", "player"}},
		"only Homebrew is asked":   {oneCask(), CaptureFlags{Drivers: []string{"brew"}}, "", []string{"player"}},
		"a file without the paths": {oneCask(), CaptureFlags{Sanitize: true}, "", []string{"player"}},
		"one app is asked for":     {oneCask(), CaptureFlags{Only: "org.example.notes"}, "", []string{"org.example.notes"}},
	} {
		t.Run(name, func(t *testing.T) {
			macWithApps(t, test.homebrew, apps)
			test.flags.Out = filepath.Join(t.TempDir(), "save.jsonc")
			var answer any
			var failure *envelope.Error
			withFakeGenerations(nil, nil, func() { answer, failure = RunCapture(test.flags) })
			if failure != nil {
				t.Fatal(failure)
			}
			result := answer.(*CaptureResult)
			var ids []string
			for _, app := range result.AppsIncluded {
				ids = append(ids, app.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, test.want) {
				t.Errorf("the save has %q, want %q", ids, test.want)
			}
			warned := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool {
				return w.Code == WarningCaptureSourceUnavailable && w.Driver == "other"
			})
			if warned != strings.HasPrefix(test.status, "failed") {
				t.Errorf("the save warns with %+v", result.Warnings)
			}
			if test.status != "" && scan(t, ScanFlags{}).status("other") != test.status {
				t.Errorf("the list says %q", scan(t, ScanFlags{}).status("other"))
			}
		})
	}
}

// macRows gives name, version, source and place of each app of a save by its ID, and a left-out one as "out" and its place.
func macRows(t *testing.T, path string) map[string]string {
	t.Helper()
	var saved manifest.Manifest
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &saved); err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, app := range saved.Apps {
		row := []string{app.DisplayName, app.SeenVersion, app.SeenSource}
		if app.Manual != nil {
			row = append(row, strings.TrimPrefix(app.Manual.VerifyPath, "${home}/Applications/"))
		}
		rows[app.ID] = strings.Join(row, "|")
	}
	for _, app := range saved.LeftOut {
		rows[app.Ref] = "out|" + strings.TrimPrefix(app.Key, "${home}/Applications/")
		if app.Source == "other" && len(app.Also) > 0 {
			t.Errorf("%s has other names: %+v", app.Ref, app.Also)
		}
	}
	return rows
}

func wantRows(t *testing.T, when, path string, want map[string]string) {
	t.Helper()
	if got := macRows(t, path); !maps.Equal(got, want) {
		t.Errorf("%s the save has\n%v, want\n%v", when, got, want)
	}
}

func updateMac(t *testing.T, path string, flags CaptureFlags) (result *CaptureResult) {
	t.Helper()
	flags.Update, flags.Manifest, flags.Out = true, path, path
	withFakeGenerations(nil, nil, func() {
		answer, err := RunCapture(flags)
		if err != nil {
			t.Fatal(err)
		}
		result = answer.(*CaptureResult)
	})
	return result
}

func moveApp(t *testing.T, folder, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, to)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(folder, from), filepath.Join(folder, to)); err != nil {
		t.Fatal(err)
	}
}

func removeApp(t *testing.T, folder, name string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(folder, name)); err != nil {
		t.Fatal(err)
	}
}

func noBrew() *brewWithCasks {
	return &brewWithCasks{fails: brew.ErrBrewNotAvailable, fakeBrewEnumerator: fakeBrewEnumerator{err: brew.ErrBrewNotAvailable}}
}

func macChanges(t *testing.T, path string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, app := range scan(t, ScanFlags{Manifest: path}).Apps {
		got[app.Name] = strings.Join(strings.Fields(strings.Join([]string{app.Source, app.Change, app.Direction, app.Reason}, " ")), " ")
	}
	return got
}

// macSlashed is a path as an answer of Homebrew has it.
func macSlashed(parts ...string) string { return filepath.ToSlash(filepath.Join(parts...)) }

func TestAnAppOfAnInstallerStandsOnce(t *testing.T) {
	homebrew := oneCask()
	folder := macWithApps(t, homebrew, map[string]string{
		"KiCad/KiCad.app":      "org.kicad.kicad 9",
		"KiCad/PCB Editor.app": "org.kicad.pcbnew 9",
		"Call.app":             "org.example.call 6",
		"Old/Call.app":         "org.example.call 5",
		"Unity Hub.app":        "com.unity3d.unityhub 3",
	})
	homebrew.apps = []driver.InstalledPackage{{Ref: "cask:kicad", DisplayName: "kicad"}, {Ref: "cask:call", DisplayName: "call"}, {Ref: "cask:unity", DisplayName: "unity"}}
	homebrew.answer = `{"casks":[
		{"token":"kicad","artifacts":[{"suite":["KiCad"],"target":"` + macSlashed(folder, "KiCad") + `"}]},
		{"token":"call","artifacts":[{"pkg":["call.pkg"]},{"uninstall":[{"quit":"org.example.call","delete":"` + macSlashed(folder, "Call.app") + `"}]}]},
		{"token":"unity","artifacts":[{"pkg":["Unity.pkg"]},{"uninstall":[{"quit":"com.unity3d.UnityEditor5.x"}]},{"zap":[{"trash":"~/Library/Preferences/com.unity3d.unityhub.plist"}]}]}]}`
	wantRows(t, "of three casks", saveOf(t), map[string]string{
		"kicad": "kicad||brew", "call": "call||brew", "unity": "unity||brew",
		"org.example.call":     "Call|5|other|Old/Call.app",
		"com.unity3d.unityhub": "Unity Hub|3|other|Unity Hub.app",
	})
}

// Homebrew leaves out a cask that it cannot read, and says nothing.
func TestAMacNamesTheCaskThatHomebrewCannotRead(t *testing.T) {
	homebrew := oneCask()
	macWithApps(t, homebrew, map[string]string{"Player.app": "org.example.player 3.0", "Viewer.app": "org.example.viewer 1"})
	homebrew.apps = append(homebrew.apps, driver.InstalledPackage{Ref: "cask:viewer", DisplayName: "viewer"}, driver.InstalledPackage{Ref: "cask:example/tools/player-old", DisplayName: "example/tools/player-old"})
	homebrew.answer = strings.Replace(playerCask, `"token":"player"`, `"token":"player","old_tokens":["player-old"]`, 1)
	tapUnknown := false
	named := func(warnings []CommandWarning) bool {
		var found []string
		for _, w := range warnings {
			if w.Code == WarningCaptureSourceUnavailable || w.Code == WarningCaptureCaskUnreadable {
				found = append(found, w.Driver+": "+w.Message)
			}
		}
		return len(found) == 1 && strings.HasPrefix(found[0], "brew: ") && strings.Contains(found[0], ": viewer. An app") &&
			strings.Contains(found[0], "which tap") == tapUnknown
	}
	path, result := seenCapture(t, CaptureFlags{})
	if !named(result.Warnings) {
		t.Errorf("the capture warns with %+v", result.Warnings)
	}
	if saved := readManifestApps(t, path); len(saved) != 4 {
		t.Errorf("the save has %v", saved)
	}
	if seen := scan(t, ScanFlags{}); !named(seen.Warnings) || seen.status("other") != "succeeded" {
		t.Errorf("the list warns with %+v", seen.Warnings)
	}
	tapUnknown, homebrew.apps[1].TapUnknown = true, true
	if _, result = seenCapture(t, CaptureFlags{}); !named(result.Warnings) {
		t.Errorf("without its tap the capture warns with %+v", result.Warnings)
	}
	if _, result = seenCapture(t, CaptureFlags{Portable: true}); !slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool {
		return w.Code == WarningCaptureCaskUnreadable && strings.Contains(w.Message, "which tap these are: viewer.")
	}) {
		t.Errorf("a file for another computer warns with %+v", result.Warnings)
	}
	homebrew.apps[1].TapUnknown = false
	homebrew.answer = playerCask[:len(playerCask)-2] + `,{"token":"viewer"},{"token":"player-old"}]}`
	if seen := scan(t, ScanFlags{}); len(seen.Warnings) != 0 {
		t.Errorf("with every cask the list warns with %+v", seen.Warnings)
	}
}

func TestAnUpdateSaysThatAnAppIsFromTheAppStore(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Notes.app": "org.example.notes 1", "Paper.app": "org.example.paper 1"})
	path := saveOf(t)
	text := func(id string) string {
		apps := savedApps(t, path)
		return apps[slices.IndexFunc(apps, func(app manifest.App) bool { return app.ID == id })].Manual.Instructions
	}
	receipt := filepath.Join(folder, "Notes.app", "Contents", "_MASReceipt")
	putFile(t, filepath.Join(receipt, "receipt"), "x")
	putFile(t, filepath.Join(folder, "Paper.app", "Contents", "_MASReceipt", "receipt"), "x")
	own := strings.Replace(string(readCaptureManifestBytes(t, path)), `Paper.app"`, `Paper.app", "instructions": "Ask Example"`, 1)
	path = updateMac(t, writeSave(t, own), CaptureFlags{}).OutputPath
	if text("org.example.notes") != fromAppStore || text("org.example.paper") != "Ask Example" {
		t.Errorf("the save says %q and %q", text("org.example.notes"), text("org.example.paper"))
	}
	if err := os.RemoveAll(receipt); err != nil {
		t.Fatal(err)
	}
	if updateMac(t, path, CaptureFlags{}); text("org.example.notes") != "" {
		t.Errorf("without a receipt the save says %q", text("org.example.notes"))
	}
}

func TestCopiesOfOneMacAppKeepTheirRows(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Cube.app": "org.example.cube 4.5 Cube"})
	path := saveOf(t)
	wantRows(t, "at first", path, map[string]string{"org.example.cube": "Cube|4.5|other|Cube.app"})

	putMacApp(t, folder, "Cube 3.6.app", "org.example.cube 3.6 Cube") // it sorts before the other one
	if got := macChanges(t, path); !maps.Equal(got, map[string]string{"~/Applications/Cube": "other same", "~/Applications/Cube 3.6": "other new"}) {
		t.Errorf("a second copy gives %v", got)
	}
	updateMac(t, path, CaptureFlags{})
	first, second := "~/Applications/Cube|4.5|other|Cube.app", "~/Applications/Cube 3.6|3.6|other|Cube 3.6.app"
	wantRows(t, "with a second copy", path, map[string]string{"org.example.cube": first, "org.example.cube@home-cube-3.6": second})

	putMacApp(t, folder, "Cube.app", "org.example.cube 4.6 Cube")
	putMacApp(t, folder, "Old/Cube.app", "org.example.cube 2 Cube")
	updateMac(t, path, CaptureFlags{})
	var third string
	first, third = "~/Applications/Cube|4.6|other|Cube.app", "~/Applications/Old/Cube|2|other|Old/Cube.app"
	all := map[string]string{"org.example.cube": first, "org.example.cube@home-cube-3.6": second, "org.example.cube@home-old-cube": third}
	wantRows(t, "with a third copy and a new version", path, all)

	removeApp(t, folder, "Cube.app") // two copies stay, and none of them becomes the one that left
	if got := macChanges(t, path); !maps.Equal(got, map[string]string{"~/Applications/Cube": "other gone", "~/Applications/Cube 3.6": "other same", "~/Applications/Old/Cube": "other same"}) {
		t.Errorf("without the first copy the list says %v", got)
	}
	updateMac(t, path, CaptureFlags{})
	wantRows(t, "without the first copy", path, all)
}

func TestCopiesOfOneMacAppHaveNamesOfTheirOwn(t *testing.T) {
	macWithApps(t, noBrew(), map[string]string{
		"Tool 3.9/IDE.app": "org.example.ide 3.9", "Tool 3.10/IDE.app": "org.example.ide 3.10", "Tool 3.11/IDE.app": "org.example.ide 3.11",
		"Notes.app": "org.example.notes 1", "Paper.app": "org.example.paper 1 Notes",
	})
	wantRows(t, "with three copies", saveOf(t), map[string]string{
		"org.example.ide@home-tool-3.9-ide":  "~/Applications/Tool 3.9/IDE|3.9|other|Tool 3.9/IDE.app",
		"org.example.ide@home-tool-3.10-ide": "~/Applications/Tool 3.10/IDE|3.10|other|Tool 3.10/IDE.app",
		"org.example.ide@home-tool-3.11-ide": "~/Applications/Tool 3.11/IDE|3.11|other|Tool 3.11/IDE.app",
		"org.example.notes":                  "~/Applications/Notes|1|other|Notes.app",
		"org.example.paper":                  "~/Applications/Paper|1|other|Paper.app",
	})
}

func TestALeftOutCopyOfAMacAppStaysOut(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Cube.app": "org.example.cube 4.5 Cube", "Notes.app": "org.example.notes 1"})
	path := saveOf(t)
	updateMac(t, path, CaptureFlags{Exclude: "other:org.example.cube"})
	notes := "Notes|1|other|Notes.app"
	wantRows(t, "without one app", path, map[string]string{"org.example.cube": "out|Cube.app", "org.example.notes": notes})

	putMacApp(t, folder, "Cube 3.6.app", "org.example.cube 3.6 Cube")
	updateMac(t, path, CaptureFlags{})
	second := map[string]string{"org.example.cube": "out|Cube.app", "org.example.notes": notes, "org.example.cube@home-cube-3.6": "~/Applications/Cube 3.6|3.6|other|Cube 3.6.app"}
	wantRows(t, "with a second copy", path, second)

	moveApp(t, folder, "Cube.app", "Cube 4/Cube.app")
	updateMac(t, path, CaptureFlags{})
	second["org.example.cube"] = "out|Cube 4/Cube.app"
	wantRows(t, "after the left-out copy moved", path, second)
	if got := macChanges(t, path)["~/Applications/Cube 4/Cube"]; got != "other left_out" {
		t.Errorf("the list says %q of it", got)
	}
}

func TestAnUpdateTakesTheNewPlaceOfAMacApp(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Photo 2025/Photo 2025.app": "org.example.photo 26"})
	path := saveOf(t)
	removeApp(t, folder, "Photo 2025")
	putMacApp(t, folder, "Photo 2026/Photo 2026.app", "org.example.photo 27")
	if got := macChanges(t, path); !maps.Equal(got, map[string]string{"Photo 2026": "other moved newer"}) {
		t.Errorf("the list says %v", got)
	}
	updateMac(t, path, CaptureFlags{})
	wantRows(t, "after the app moved", path, map[string]string{"org.example.photo": "Photo 2026|27|other|Photo 2026/Photo 2026.app"})

	// Two that could be the saved one are none of them.
	removeApp(t, folder, "Photo 2026")
	putMacApp(t, folder, "Photo 2027.app", "org.example.photo 28 Photo")
	putMacApp(t, folder, "Photo 2028.app", "org.example.photo 29 Photo")
	if got := macChanges(t, path); got["Photo 2026"] != "other gone" || got["~/Applications/Photo 2027"] != "other new" || got["~/Applications/Photo 2028"] != "other new" {
		t.Errorf("with two that could be it the list says %v", got)
	}
}

// The app of the save is at another place on this Mac. Every command says the same of it, and only one certain
// copy counts.
func TestEveryCommandFindsAMacAppThatMoved(t *testing.T) {
	const present, missing = "present present pass", "missing to_install:manual_required fail:missing"
	photo := `{"id": "org.example.photo", "seenSource": "other", "manual": {"verifyPath": "${home}/Applications/Photo 2025/Photo 2025.app"}}`
	second := `, {"id": "org.example.photo@home-old-photo", "seenSource": "other", "manual": {"verifyPath": "${home}/Applications/Old/Photo.app"}}`
	leftOut := `, "leftOut": [{"source": "other", "ref": "org.example.photo@home-old-photo", "key": "${home}/Applications/Old/Photo.app"}]`
	unnamed := strings.Replace(photo, "org.example.photo", "Photo 2025", 1)
	for name, test := range map[string]struct {
		apps, rest string
		here       []string
		want, at   string
	}{
		"one copy":                      {photo, "", []string{"Photo 2026/Photo 2026.app"}, present, "Photo 2026/Photo 2026.app"},
		"at its place, beside another":  {photo, "", []string{"Photo 2025/Photo 2025.app", "Photo 2026.app"}, present, "Photo 2025/Photo 2025.app"},
		"two copies":                    {photo, "", []string{"Photo 2026.app", "Photo 2027.app"}, missing, ""},
		"no copy":                       {photo, "", nil, missing, ""},
		"no identifier":                 {unnamed, "", []string{"New/Photo 2025.app"}, missing, ""},
		"the copy of another entry":     {photo + second, "", []string{"Old/Photo.app"}, missing, ""},
		"beside the one of another":     {photo + second, "", []string{"Old/Photo.app", "Photo 2026.app"}, present, "Photo 2026.app"},
		"two entries and one new place": {photo + second, "", []string{"Photo 2026.app"}, missing, ""},
		"the copy that is left out":     {photo, leftOut, []string{"Old/Photo.app"}, missing, ""},
	} {
		t.Run(name, func(t *testing.T) {
			folder := macWithApps(t, noBrew(), nil)
			placeOnHostOS(t, "darwin")
			putMacApp(t, folder, "Other.app", "org.example.other 1 Photo 2025") // one name proves nothing
			for _, file := range test.here {
				putMacApp(t, folder, file, "org.example.photo 27")
			}
			path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "apps": [`+test.apps+`]`+test.rest+`}`)
			id := "org.example.photo"
			if name == "no identifier" {
				id = "Photo 2025"
			}
			plan, failure := RunPlan(PlanFlags{Manifest: path, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			apply, failure := RunApply(ApplyFlags{Manifest: path, DryRun: true, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			verify, failure := RunVerify(VerifyFlags{Manifest: path, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			planned, applied, verified := plan.(*PlanResult).Actions, apply.(*ApplyResult).Actions, verify.(*VerifyResult).Results
			if len(planned) != 1 || len(applied) != 1 || len(verified) != 1 {
				t.Fatalf("plan %+v, apply %+v, verify %+v", planned, applied, verified)
			}
			said := applied[0].Status
			if said == "to_install" {
				said += ":" + applied[0].Reason
			}
			got := strings.TrimSuffix(planned[0].CurrentStatus+" "+said+" "+verified[0].Status+":"+verified[0].Reason, ":")
			if got != test.want {
				t.Errorf("the commands say %s, want %s", got, test.want)
			}
			if at := filepath.Join(folder, filepath.FromSlash(test.at)); test.at != "" && filepath.Clean(strings.TrimPrefix(verified[0].Message, "Verified at ")) != at {
				t.Errorf("verify says %q, and the app is at %s", verified[0].Message, at)
			}
			for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
				if row.Saved != nil && row.Ref == id && (row.Change == "gone") != (test.want == missing) {
					t.Errorf("scan says %s %s of %s", row.Change, row.Reason, row.Ref)
				}
			}
		})
	}
}

// A cask brings an app with the same identifier as a copy that the person had put into another folder.
func TestTheAppOfACaskIsNeverACopyThatMoved(t *testing.T) {
	const old = `{"id": "org.example.player", "displayName": "Old/Player", "seenSource": "other", "manual": {"verifyPath": "${home}/Applications/Old/Player.app"}}`
	unnamed := strings.Replace(old, "org.example.player", "Player", 1)
	cask := `{"id": "player", "driver": "brew", "seenSource": "brew", "refs": {"darwin": "cask:player"}}`
	broken, without := oneCask(), noBrew()
	broken.fails = errors.New("no answer")
	for name, test := range map[string]struct {
		homebrew *brewWithCasks
		apps     string
		here     map[string]string
		at       string // where the copy is, empty when it is missing
	}{
		"the app of the cask":                 {oneCask(), cask + "," + old, map[string]string{"Player.app": "org.example.player 3"}, ""},
		"of a cask that the save has not":     {oneCask(), old, map[string]string{"Player.app": "org.example.player 3"}, ""},
		"an app without an identifier":        {oneCask(), cask + "," + unnamed, map[string]string{"Player.app": " 3"}, ""},
		"without one and without the cask":    {oneCask(), unnamed, map[string]string{"Player.app": " 3"}, ""},
		"the copy moved, and beside the cask": {oneCask(), cask + "," + old, map[string]string{"Player.app": "org.example.player 3", "New/Player.app": "org.example.player 2"}, "New/Player.app"},
		"Homebrew does not answer":            {broken, cask + "," + old, map[string]string{"New/Player.app": "org.example.player 2"}, ""},
		"no Homebrew":                         {without, old, map[string]string{"New/Player.app": "org.example.player 2"}, "New/Player.app"},
	} {
		t.Run(name, func(t *testing.T) {
			folder := macWithApps(t, test.homebrew, test.here)
			placeOnHostOS(t, "darwin")
			path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "readSources": ["brew", "other"], "apps": [`+test.apps+`]}`)
			id := "org.example.player"
			if strings.Contains(test.apps, unnamed) {
				id = "Player"
			}
			plan, failure := RunPlan(PlanFlags{Manifest: path, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			apply, failure := RunApply(ApplyFlags{Manifest: path, DryRun: true, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			verify, failure := RunVerify(VerifyFlags{Manifest: path, Only: id})
			if failure != nil {
				t.Fatal(failure)
			}
			got := plan.(*PlanResult).Actions[0].CurrentStatus + " " + apply.(*ApplyResult).Actions[0].Status + " " + verify.(*VerifyResult).Results[0].Status
			want := "missing to_install fail"
			if test.at != "" {
				want = "present present pass"
				if says := verify.(*VerifyResult).Results[0].Message; !strings.HasSuffix(says, filepath.Join(folder, filepath.FromSlash(test.at))) {
					t.Errorf("verify says %q", says)
				}
			}
			if got != want {
				t.Errorf("the commands say %s, want %s", got, want)
			}
			if test.homebrew == broken {
				return // the source has failed, so nothing is new or gone
			}
			change := ""
			for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
				if row.Saved != nil && row.Ref != "cask:player" {
					change += row.Change
				}
			}
			if (change == "gone") != (test.at == "") || change == "" {
				t.Errorf("scan calls the copy %q", change)
			}
			rows := strings.Count(test.apps, "verifyPath") // the row of the copy stays its own
			if test.homebrew != without {
				rows++
			}
			for _, computer := range []string{computerID(), "another"} {
				text := strings.Replace(string(readCaptureManifestBytes(t, path)), `"name"`, `"computerId": "`+computer+`", "name"`, 1)
				result := updateMac(t, writeSave(t, text), CaptureFlags{})
				if saved := savedApps(t, result.OutputPath); len(saved) != rows {
					t.Errorf("an update of a save of %s has %+v", computer, saved)
				}
			}
		})
	}
}

// A new Mac misses nearly every app of its save. A command reads the folders of apps once for all of them, and an
// apply reads them again for its check, because an install can have added an app.
func TestAMacReadsItsFoldersOnceForAllMissingApps(t *testing.T) {
	var apps []string
	for i := range 40 {
		apps = append(apps, fmt.Sprintf(`{"id": "org.example.app%d", "seenSource": "other", "manual": {"verifyPath": "${home}/Applications/App %d.app"}}`, i, i))
	}
	for name, start := range map[string]*fakeRealizer{
		"without Nix": noNix(),
		"with Nix":    {},
	} {
		t.Run(name, func(t *testing.T) {
			homebrew := noBrew()
			folder := macWithApps(t, homebrew, map[string]string{"New/App 7.app": "org.example.app7 2", "New/App 9.app": "org.example.app9 2"})
			newRealizerFn = func() (realizer.Realizer, error) { return start, nil }
			placeOnHostOS(t, "darwin")
			path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "apps": [`+strings.Join(apps, ",")+`]}`)
			readings, scanFolder := 0, scanMacFolderFn
			t.Cleanup(func() { scanMacFolderFn = scanFolder })
			scanMacFolderFn = func(at string) ([]macapps.App, []string, error) {
				if at == folder {
					readings++
				}
				return scanFolder(at)
			}
			for _, command := range []struct {
				name string
				want int
				run  func() (any, *envelope.Error)
			}{
				{"plan", 1, func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path}) }},
				{"apply --dry-run", 1, func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path, DryRun: true}) }},
				{"apply", 2, func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path}) }},
				{"verify", 1, func() (any, *envelope.Error) { return RunVerify(VerifyFlags{Manifest: path}) }},
				{"scan", 1, func() (any, *envelope.Error) { return RunScan(ScanFlags{Manifest: path}) }},
			} {
				readings, homebrew.asked = 0, 0
				answer, failure := command.run()
				if failure != nil {
					t.Fatalf("%s: %+v", command.name, failure)
				}
				if readings != command.want {
					t.Errorf("%s reads the folder %d times, want %d", command.name, readings, command.want)
				}
				if homebrew.asked != command.want {
					t.Errorf("%s asks Homebrew for its casks %d times, want %d", command.name, homebrew.asked, command.want)
				}
				if checked, ok := answer.(*VerifyResult); ok && (checked.Summary.Pass != 2 || checked.Summary.Fail != 38) {
					t.Errorf("the check says %+v", checked.Summary)
				}
			}
		})
	}
}

// A folder of apps that nobody can read can have a second copy, so no app is found in the other one.
func TestAMacWithAClosedFolderFindsNoAppThatMoved(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Photo 2026.app": "org.example.photo 27"})
	placeOnHostOS(t, "darwin")
	closed := filepath.Join(t.TempDir(), "file")
	putFile(t, closed, "no folder")
	app := manifest.App{ID: "org.example.photo", Manual: &manifest.ManualApp{VerifyPath: "${home}/Applications/Photo 2025.app"}}
	if at, exists, _, err := lookForManualApp(app, false, newMacLook()); err != nil || !exists || at != filepath.Join(folder, "Photo 2026.app") {
		t.Errorf("the app is at %q, %v, %v", at, exists, err)
	}
	macAppFoldersFn = func() []macAppFolder {
		return []macAppFolder{{closed, "/Applications"}, {folder, "${home}/Applications"}}
	}
	if at, exists, _, err := lookForManualApp(app, false, newMacLook()); err != nil || exists {
		t.Errorf("beside a closed folder the app is at %q, %v", at, err)
	}
}

// A save of another Mac has the same app under the same ID, and an update there has it once.
func TestAnUpdateOnAnotherMacHasEachAppOnce(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Notes.app": "org.example.notes 1"})
	path := saveOf(t)
	data := readCaptureManifestBytes(t, path)
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	saved["computerId"] = "00000000-0000-4000-8000-000000000000"
	saved["apps"] = append(saved["apps"].([]any), map[string]any{"id": "own", "manual": map[string]any{"verifyPath": "${home}/Applications/Own.app", "launch": "own"}})
	other, _ := json.Marshal(saved)
	path = writeSave(t, string(other))
	putMacApp(t, folder, "Own.app", "org.example.own 3")
	path = updateMac(t, path, CaptureFlags{}).OutputPath
	wantRows(t, "of another Mac", path, map[string]string{"org.example.notes": "Notes|1|other|Notes.app", "own": "Own|3|other|Own.app"})
}

func TestAMacAppThatHomebrewTakesOverStandsOnce(t *testing.T) {
	homebrew := noBrew()
	macWithApps(t, homebrew, map[string]string{"Player.app": "org.example.player 3.0", "Maker/Player.app": "org.example.player 2.0"})
	path, out := saveOf(t), saveOf(t)
	const copyID, id = "org.example.player@home-maker-player", "org.example.player@home-player"
	updateMac(t, out, CaptureFlags{Exclude: "other:" + id})
	*homebrew = *oneCask()

	got := macChanges(t, path)
	if len(got) != 2 || got["player"] != "brew not_checked other_source" || got["Player"] != "other same" {
		t.Errorf("the list says %v", got)
	}
	updateMac(t, path, CaptureFlags{})
	wantRows(t, "with the cask", path, map[string]string{id: "player|3.0|brew", copyID: "Player|2.0|other|Maker/Player.app"})
	if got := macChanges(t, path); got["player"] != "brew same" {
		t.Errorf("after the update the list says %v", got)
	}
	updateMac(t, out, CaptureFlags{})
	if got := macRows(t, out); got["player"] != "" || got[copyID] == "" {
		t.Errorf("the left-out app is back as a cask: %v", got)
	}

	// A save can have both already.
	var both manifest.Manifest
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &both); err != nil {
		t.Fatal(err)
	}
	both.Apps = append(both.Apps, manifest.App{ID: "org.example.player", Refs: map[string]string{}, DisplayName: "Player", SeenVersion: "3.0", SeenSource: "other",
		Manual: &manifest.ManualApp{VerifyPath: "${home}/Applications/Player.app"}})
	data, _ := json.Marshal(both)
	twice := updateMac(t, writeSave(t, string(data)), CaptureFlags{}).OutputPath
	if got := macRows(t, twice); len(got) != 2 {
		t.Errorf("both rows of one app stay: %v", got)
	}
}

// The cask and a second copy of its app are two rows, and Homebrew has the name of the file for the cask.
func TestACaskAndAMacAppOfOneNameDoNotLookAlike(t *testing.T) {
	shipped, host := caskNamesFn, hostOSFn
	t.Cleanup(func() { caskNamesFn, hostOSFn = shipped, host })
	caskNamesFn = func() map[string]string { return map[string]string{"player": "Player"} }
	hostOSFn = func() string { return "darwin" }
	macWithApps(t, oneCask(), map[string]string{"Player.app": "org.example.player 3.0", "Maker/Player.app": "org.example.player 2.0", "Notes.app": "org.example.notes 1"})
	lines := captureEvents(t)
	path, result := seenCapture(t, CaptureFlags{Events: "jsonl"})
	path = captureOutputPathForTest(path)
	const cask, copyOfIt, notes = "Player", "~/Applications/Maker/Player", "Notes"
	want := map[string]string{"player": cask, "org.example.player": copyOfIt, "org.example.notes": notes}

	got := map[string]string{}
	for _, app := range result.AppsIncluded {
		got[app.ManifestID] = app.Name
	}
	wantNames(t, "capture", got, want)
	got = map[string]string{}
	for _, app := range updateMac(t, path, CaptureFlags{}).AppsIncluded {
		got[app.ManifestID] = app.Name
	}
	wantNames(t, "capture --update", got, want)
	inspected, err := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]string{}
	for _, app := range inspected.(*ProfileInspectResult).Apps {
		got[strings.TrimSuffix(strings.TrimPrefix(app.ID, "app:"), ":1")] = app.DisplayName
	}
	wantNames(t, "profile inspect", got, want)

	byRef := map[string]string{"cask:player": cask, "org.example.player": copyOfIt, "org.example.notes": notes}
	wantNames(t, "events of capture", namesOfEvents(t, lines, "detected"), byRef)
	got = map[string]string{}
	for _, app := range scan(t, ScanFlags{Manifest: path}).Apps {
		got[app.Ref] = app.Name
		if app.Change != "same" {
			t.Errorf("scan: %+v", app)
		}
	}
	wantNames(t, "scan", got, byRef)
	withVerifyPlanRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) {
		return bareNames{&fakeBrewDriver{installed: map[string]bool{"cask:player": true}}}, nil
	}, func() {
		verified, err := RunVerify(VerifyFlags{Manifest: path})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, row := range verified.(*VerifyResult).Results {
			got[row.ID] = row.Name
		}
		wantNames(t, "verify", got, want)
	})
}

// The save has the place of the app as its name, and Homebrew brings the app now.
func TestAMacAppThatHomebrewTakesOverHasTheNameOfItsCask(t *testing.T) {
	shipped := caskNamesFn
	t.Cleanup(func() { caskNamesFn = shipped })
	caskNamesFn = func() map[string]string { return map[string]string{"player": "Sample Player"} }
	homebrew := noBrew()
	macWithApps(t, homebrew, map[string]string{"Player.app": "org.example.player 3.0", "Maker/Player.app": "org.example.player 2.0"})
	path := saveOf(t)
	*homebrew = *oneCask()
	for _, when := range []string{"before the update", "after the update"} {
		if got := macChanges(t, path); len(got) != 2 || got["Sample Player"] == "" || got["Player"] == "" {
			t.Errorf("%s the list says %v", when, got)
		}
		updateMac(t, path, CaptureFlags{})
	}
}

func TestAMacNamesWhatItCannotRead(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Notes.app": "org.example.notes 1", "Maker/Drawing.app": "org.example.drawing 5"})
	path := saveOf(t)
	for _, file := range []string{"Broken.app", "Nix Apps/Broken Too.app"} { // Nix answers for the second one
		putFile(t, filepath.Join(folder, file, "Contents", "Info.plist"), "")
	}
	putMacApp(t, folder, "Later.app", "org.example.later 1")
	closed := filepath.Join(folder, "Maker")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	want := map[string]string{"Notes": "other same", "Later": "other new", "Drawing": "other not_checked source_failed"}
	refs := []string{"${home}/Applications/Broken.app", "${home}/Applications/Maker"}
	if _, err := os.ReadDir(closed); err == nil { // this user can read every folder
		want["Drawing"], refs = "other same", refs[:1]
	}
	if got := macChanges(t, path); !maps.Equal(got, want) {
		t.Errorf("the list says %v, want %v", got, want)
	}
	seen := scan(t, ScanFlags{})
	if seen.status("other") != "succeeded" {
		t.Errorf("the source %q", seen.status("other"))
	}
	named := func(warnings []CommandWarning) (named []string) {
		for _, w := range warnings {
			if w.Code == "capture_app_unreadable" && w.Driver == "other" && strings.Contains(w.Message, "~/Applications/") {
				named = append(named, w.Ref)
			}
		}
		slices.Sort(named)
		return named
	}
	if got := named(seen.Warnings); !slices.Equal(got, refs) {
		t.Errorf("the list warns of %q, want %q", got, refs)
	}
	result := updateMac(t, path, CaptureFlags{})
	if got := named(result.Warnings); !slices.Equal(got, refs) {
		t.Errorf("the save warns of %q, want %q", got, refs)
	}
	var saved manifest.Manifest
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &saved); err != nil {
		t.Fatal(err)
	}
	var unread []string
	for _, app := range saved.UnreadApps {
		unread = append(unread, app.Ref)
	}
	slices.Sort(unread)
	if !slices.Equal(unread, refs) || !slices.Contains(saved.ReadSources, "other") {
		t.Errorf("the save could not read %q, and read %q", unread, saved.ReadSources)
	}

	// Nobody knows since when an app is there that the save could not read.
	putMacApp(t, folder, "Broken.app", "org.example.broken 1")
	if got := macChanges(t, path)["Broken"]; got != "other not_checked source_failed" {
		t.Errorf("the list says %q of an app that can be read now", got)
	}
}

// No app of the save is gone, and none has moved, while its folder cannot be read.
func TestAMacWithAClosedFolderOfApps(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Notes.app": "org.example.notes 1", "Cube.app": "org.example.cube 4"})
	file := filepath.Join(t.TempDir(), "file")
	putFile(t, file, "")
	macAppFoldersFn = func() []macAppFolder {
		return []macAppFolder{{file, "/Applications"}, {folder, "${home}/Applications"}}
	}
	save := func(id string) string {
		return `{"id":"org.example.` + id + `","refs":{},"manual":{"verifyPath":"/Applications/` + id + `.app"},"displayName":"` + id + `","seenVersion":"1","seenSource":"other"}`
	}
	computer, _ := readComputerID()
	if computer == "" {
		saveOf(t) // it gives this computer its ID
		computer, _ = readComputerID()
	}
	path := writeSave(t, `{"version":1,"name":"x","captureOs":"darwin","computerId":"`+computer+`","readSources":["brew","other"],"apps":[`+save("cube")+`,`+save("far")+`]}`)
	want := map[string]string{"cube": "other not_checked source_failed", "far": "other not_checked source_failed", "Cube": "other new", "Notes": "other new"}
	if got := macChanges(t, path); !maps.Equal(got, want) {
		t.Errorf("the list says %v, want %v", got, want)
	}
	seen := scan(t, ScanFlags{})
	if seen.status("other") != "failed/command_failed" || !slices.ContainsFunc(seen.Warnings, func(w CommandWarning) bool { return w.Ref == "/Applications" }) {
		t.Errorf("the source %q, warnings %+v", seen.status("other"), seen.Warnings)
	}
}

// Without an answer of Homebrew nobody knows whose an app is, so the save stays as it was.
func TestAMacWithoutAnAnswerOfHomebrewChangesNoOtherApp(t *testing.T) {
	homebrew := oneCask()
	folder := macWithApps(t, homebrew, map[string]string{"Notes.app": "org.example.notes 1", "Player.app": "org.example.player 3.0"})
	path := saveOf(t)
	before := macRows(t, path)
	homebrew.fails = errors.New("failed")
	putMacApp(t, folder, "Notes.app", "org.example.notes 2")
	putMacApp(t, folder, "Later.app", "org.example.later 1")
	result := updateMac(t, path, CaptureFlags{})
	wantRows(t, "without an answer", path, before)
	if !slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == WarningCaptureSourceUnavailable && w.Driver == "other" }) {
		t.Errorf("it warns with %+v", result.Warnings)
	}
	if got := macChanges(t, path)["Notes"]; got != "other not_checked source_failed" {
		t.Errorf("the list says %q", got)
	}
}

// An app of a Mac can lie at no path of another system, so nothing there looks for it and no check fails.
func TestAnotherSystemShowsAMacAppAsOneOfAnotherSystem(t *testing.T) {
	macWithApps(t, noBrew(), map[string]string{"Notes.app": "org.example.notes 1"})
	path := saveOf(t)
	writeTargetCatalogue(t)
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			placeOnHostOS(t, "darwin")
			ahead, failure := RunPlan(PlanFlags{Manifest: path, Target: goos}) // what the Mac says of a new computer
			if data, _ := json.Marshal(ahead); failure != nil || strings.Contains(string(data), "Applications") || !strings.Contains(string(data), `"no_package_identity"`) {
				t.Errorf("a new computer gets %s, %+v", data, failure)
			}
			placeOnHostOS(t, goos)
			system := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = system })
			captureGOOSFn = func() string { return goos }
			newRealizerFn = func() (realizer.Realizer, error) { return &fakeRealizer{}, nil }
			for name, run := range map[string]func() (any, *envelope.Error){
				"plan":   func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path}) },
				"apply":  func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path, DryRun: true}) },
				"verify": func() (any, *envelope.Error) { return RunVerify(VerifyFlags{Manifest: path}) },
			} {
				answer, failure := run()
				if failure != nil {
					t.Fatalf("%s: %+v", name, failure)
				}
				data, _ := json.Marshal(answer)
				if strings.Contains(string(data), "Applications") || !strings.Contains(string(data), `"no_package_identity"`) || !strings.Contains(string(data), `"Notes"`) {
					t.Errorf("%s says %s", name, data)
				}
				if checked, ok := answer.(*VerifyResult); ok && checked.Summary.Fail != 0 {
					t.Errorf("the check fails with %+v", checked.Summary)
				}
			}
			if got := macChanges(t, path); !maps.Equal(got, map[string]string{"Notes": "other not_checked other_system"}) {
				t.Errorf("the list says %v", got)
			}
		})
	}
}

// Nothing but its name says that an app of a website is the one of a module, so its preferences stay. The warning says
// so, and speaks neither of Windows nor of a choice that the person did not make.
func TestAMacSaysWhyItLeavesThePreferencesOfAnAppWithoutAPackage(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Krita.app": "org.kde.krita 5.2", "Zed.app": "dev.zed.Zed 1.0", "Cursor.app": "org.example.cursor 1.0", "VSCodium.app": "com.vscodium 1.9", "Painter.app": "org.example.painter 1.0"})
	putFile(t, filepath.Join(filepath.Dir(folder), ".config", "zed", "settings.json"), `{"tab_size": 2}`)
	root := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = root })
	own := t.TempDir()
	writeRepoFile(t, own, "modules/apps/painter/module.jsonc", `{"id":"apps.painter","displayName":"Painter","sensitivity":"none",
  "matches":{"winget":["Example.Painter"],"uninstallDisplayName":["^Painter$"]},"verify":[],"restore":[],"capture":{"files":[]},
  "portableSettings":{"tabs":{"type":"boolean","targets":{"windows":{"format":"jsonc","file":"AppData/Roaming/Painter/s.json","key":"tabs"},
    "darwin":{"format":"jsonc","file":".config/painter/s.json","key":"tabs"}}}}}`)
	said := map[string]string{}
	for _, catalogue := range []string{filepath.Join("..", "..", ".."), own} {
		resolveRepoRootFn = func() string { return catalogue }
		data, failure := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "setup.jsonc")})
		if failure != nil {
			t.Fatal(failure)
		}
		for _, warning := range data.(*CaptureResult).Warnings {
			if warning.Code == portable.ReasonNoIdentity {
				said[warning.ModuleID] = warning.Message
			}
		}
	}
	for _, name := range []string{"Krita", "Zed", "Cursor", "VSCodium", "Painter"} {
		want := `No package manager brought "` + name + `". On this system Endstate reads the preferences of an app only from a package that it knows, so the preferences of ` + name + ` were not read.`
		if name != "Painter" { // a cask is known for the others
			want += " To carry them, install " + name + " with Homebrew in place of this copy, then capture again."
		}
		if got := said["apps."+strings.ToLower(name)]; got != want {
			t.Errorf("the warning is %q, want %q", got, want)
		}
	}
}

// A file for others names an app and not the folder that the person made for it, and a setup still finds the app.
func TestAFileForOthersHasNoFolderOfAPerson(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{
		"Own Folder/Cube.app": "org.example.cube 2", "Old Folder/Cube.app": "org.example.cube 1", "Cube 3.app": "org.example.cube 3", "Own Folder/Plain.app": " 1",
	})
	ids := slices.Sorted(maps.Keys(macRows(t, saveOf(t))))
	path := filepath.Join(t.TempDir(), "others.endstate")
	_, failure := RunCapture(CaptureFlags{Share: true, Only: strings.Join(ids, ","), Out: path})
	if failure != nil {
		t.Fatal(failure)
	}
	written := string(readCaptureManifestBytes(t, path))
	for _, private := range []string{"Folder", "-folder", "${home}"} {
		if strings.Contains(written, private) {
			t.Errorf("the file for others has %q:\n%s", private, written)
		}
	}
	wantRows(t, "for others", path, map[string]string{
		"org.example.cube": "Cube 3|||/Applications/Cube 3.app", "org.example.cube@cube": "Cube|||/Applications/Cube.app", "Plain": "Plain|||/Applications/Plain.app",
	})

	removeApp(t, folder, "Old Folder")
	removeApp(t, folder, "Cube 3.app")
	path = filepath.Join(t.TempDir(), "one.endstate")
	if _, failure := RunCapture(CaptureFlags{Share: true, Only: "org.example.cube", Out: path}); failure != nil {
		t.Fatal(failure)
	}
	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	hostOSFn = func() string { return "darwin" }
	folders, read := macAppFoldersFn(), scanMacFolderFn
	t.Cleanup(func() { scanMacFolderFn = read })
	folders[0].path = "/Applications"
	macAppFoldersFn = func() []macAppFolder { return folders }
	scanMacFolderFn = func(path string) ([]macapps.App, []string, error) {
		if path == "/Applications" { // the one of this computer has no part in the test
			return nil, nil, nil
		}
		return read(path)
	}
	verified, failure := RunVerify(VerifyFlags{Manifest: path})
	if failure != nil {
		t.Fatal(failure)
	}
	if sum := verified.(*VerifyResult).Summary; sum.Total != 1 || sum.Pass != 1 {
		t.Errorf("a setup does not find the app in its folder: %+v", verified)
	}
}

// A link beside the app that it leads to is no second installation, also when a cask brought the app. A link to an app
// that no folder of apps has stays the app.
func TestALinkToAnAppOfTheSameFolderIsNoSecondApp(t *testing.T) {
	folder := macWithApps(t, oneCask(), map[string]string{"Player 3.app": "org.example.player 3.0", "Weaver 9.app": "org.example.weaver 9"})
	tea := filepath.Join(folder, "Tea 2.app")
	homebrew := &brewWithCasks{answer: `{"casks":[{"token":"tea","artifacts":[{"app":["Tea 2.app"],"target":"` + macSlashed(tea) + `"}]}]}`,
		fakeBrewEnumerator: fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "cask:tea", DisplayName: "tea", Version: "2"}}}}
	newBrewDriverFn = func() (driver.Driver, error) { return homebrew, nil }
	putMacApp(t, folder, "Tea 2.app", "org.example.tea 2")
	disk := t.TempDir()
	putMacApp(t, disk, "Far.app", "org.example.far 1")
	for link, target := range map[string]string{"Tea.app": tea, "Weaver.app": filepath.Join(folder, "Weaver 9.app"), "Maker/Weaver.app": filepath.Join(folder, "Weaver 9.app"),
		"Far.app": filepath.Join(disk, "Far.app"), "Near.app": filepath.Join(disk, "Far.app")} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(folder, link)); err != nil {
			t.Skip(err)
		}
	}
	wantRows(t, "with links", saveOf(t), map[string]string{"tea": "tea|2|brew", "org.example.player": "Player 3|3.0|other|Player 3.app",
		"org.example.weaver": "Weaver 9|9|other|Weaver 9.app", "org.example.far": "Far|1|other|Far.app"})
}

// A package that only has the name of a left-out app of a website can be another app, so an update does not leave it out
// without a word.
func TestAPackageWithTheNameOfALeftOutMacAppIsNamed(t *testing.T) {
	folder := macWithApps(t, noBrew(), map[string]string{"Loomer.app": "org.example.loomer 1", "Notes.app": "org.example.notes 1"})
	path := updateMac(t, saveOf(t), CaptureFlags{Exclude: "org.example.loomer"}).OutputPath
	removeApp(t, folder, "Loomer.app")
	homebrew := &brewWithCasks{answer: `{"casks":[]}`, fakeBrewEnumerator: fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "loomer", DisplayName: "loomer", Version: "4"}}}}
	newBrewDriverFn = func() (driver.Driver, error) { return homebrew, nil }
	result := updateMac(t, path, CaptureFlags{})
	wantRows(t, "after the package came", path, map[string]string{"org.example.notes": "Notes|1|other|Notes.app", "org.example.loomer": "out|Loomer.app"})
	if !slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool {
		return w.Code == warningUncertainLeftOut && w.Source == "brew" && w.Ref == "loomer"
	}) {
		t.Errorf("no warning names the package: %+v", result.Warnings)
	}
}

// A person can change the row of such an app to a package, and leave what the save knew of its source.
func TestAnUpdateTakesARowThatAPersonGaveAPackage(t *testing.T) {
	macWithApps(t, noBrew(), map[string]string{"Player.app": "org.example.player 2.0"})
	var save manifest.Manifest
	if err := json.Unmarshal(readCaptureManifestBytes(t, saveOf(t)), &save); err != nil {
		t.Fatal(err)
	}
	save.Apps[0].Manual, save.Apps[0].Driver, save.Apps[0].Refs = nil, "brew", map[string]string{"darwin": "cask:player"}
	data, _ := json.Marshal(save)
	newBrewDriverFn = func() (driver.Driver, error) { return oneCask(), nil }
	result := updateMac(t, writeSave(t, string(data)), CaptureFlags{})
	if slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == warningManualText }) {
		t.Errorf("a row without a text gives a warning about one: %+v", result.Warnings)
	}
}

// The row of a package has no place for the words of a person on how to install the app, so an update names the
// field. It never repeats them: they can hold a password.
func TestAnUpdateNamesTheTextOfAnAppThatHomebrewTakesOver(t *testing.T) {
	for text, warns := range map[string]bool{"Sign in as mia with the password sample-word.": true, "": false, fromAppStore: false} {
		macWithApps(t, noBrew(), map[string]string{"Player.app": "org.example.player 2.0"})
		var save manifest.Manifest
		if err := json.Unmarshal(readCaptureManifestBytes(t, saveOf(t)), &save); err != nil {
			t.Fatal(err)
		}
		save.Apps[0].Manual.Instructions = text
		data, _ := json.Marshal(save)
		newBrewDriverFn = func() (driver.Driver, error) { return oneCask(), nil }
		result := updateMac(t, writeSave(t, string(data)), CaptureFlags{})
		at := slices.IndexFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == "manual_text_dropped" })
		if (at >= 0) != warns || warns && !strings.Contains(result.Warnings[at].Message, "manual.instructions") {
			t.Errorf("with the text %q the warnings are %+v", text, result.Warnings)
		}
		if answer, _ := json.Marshal(result); strings.Contains(string(answer), "sample-word") {
			t.Errorf("the answer repeats the text: %s", answer)
		}
	}
}
