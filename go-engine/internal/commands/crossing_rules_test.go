// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A save of an earlier release has files that the module leaves out today. Every answer about a
// file is the same one: what the run writes, what each command names, and what comes back.
func TestOnlyWhatASaveOfTodayHasComes(t *testing.T) {
	catalog := inventedCatalog(t,
		`"dest": "apps/paint/brushes", "optional": true`, `"dest": "apps/paint/brushes", "optional": true, "includeGlobs": ["*.brush", "*.bak", "*.json"]`,
		`"target": "%APPDATA%\\Paint\\brushes", "backup": true, "optional": true`, `"target": "%APPDATA%\\Paint\\brushes", "backup": true, "optional": true, "exclude": ["**\\tiles\\**"]`)
	home := linuxHost{catalog: catalog, flatpak: true}.use(t)
	file := saveFromWindows(t, paintApp, savedKeys+","+savedBrushes, "", "")
	const saved = "configs/paint/brushes/"
	putHome(t, filepath.Dir(file), map[string]string{
		saved + "deep/flat.brush": "flat", saved + "deep/flat.bak": "excludeGlobs", saved + "account.json": "secrets",
		saved + "readme.txt": "includeGlobs", saved + "tiles/a.brush": "exclude", saved + "old/a.bak": "a", saved + "old/deeper/b.bak": "b",
	})
	putHome(t, home, map[string]string{paintData + "brushes/account.json": "own", paintData + "brushes/round.brush": "own"})
	stays := []string{"account.json", "deep/flat.bak", "old", "readme.txt", "tiles"}
	check := func(command string, staying []manifest.Staying) {
		t.Helper()
		var got []string
		for _, item := range staying {
			got = append(got, strings.TrimPrefix(item.Path, saved))
			if item.Reason != manifest.StaysNotSaved || item.ModuleID != "apps.paint" || item.Message != "A new save leaves out this part of the settings of Paint, so it does not come to Linux." {
				t.Errorf("%s: %+v", command, item)
			}
		}
		if slices.Sort(got); !slices.Equal(got, stays) {
			t.Errorf("%s: stays %v, want %v", command, got, stays)
		}
	}
	before := readTree(t, home)
	raw, e := RunPlan(PlanFlags{Manifest: file})
	if e != nil {
		t.Fatal(e)
	}
	check("plan", raw.(*PlanResult).Staying)
	if raw, e = RunPlan(PlanFlags{Manifest: file, Target: "linux"}); e != nil {
		t.Fatal(e)
	}
	check("plan --target", raw.(*PlanResult).Staying)
	if module := raw.(*PlanResult).Modules[0]; module.Files != planFilesPartly {
		t.Errorf("plan --target: %+v", module)
	}
	apply := func(command string, dryRun bool) *ApplyResult {
		t.Helper()
		raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true, DryRun: dryRun})
		if e != nil {
			t.Fatalf("%s: %+v", command, e)
		}
		check(command, raw.(*ApplyResult).Staying)
		return raw.(*ApplyResult)
	}
	apply("preview", true)
	if !maps.Equal(readTree(t, home), before) {
		t.Error("the preview wrote something")
	}
	applied := apply("apply", false)
	if applied.Outcome != "complete" {
		t.Errorf("outcome %s: nobody can bring these files", applied.Outcome)
	}
	want := maps.Clone(before)
	maps.Copy(want, map[string]string{
		paintKeys: "[View]\nsmooth=true\nnew=1\n", paintData + "brushes/round.brush": "round", paintData + "brushes/deep/flat.brush": "flat",
	})
	if got := readTree(t, home); !maps.Equal(got, want) {
		t.Errorf("the home folder has %v, want %v", got, want)
	}
	raw, e = RunVerify(VerifyFlags{Manifest: file})
	if e != nil || raw.(*VerifyResult).Summary.Fail != 0 {
		t.Errorf("verify: %+v, %+v", raw, e)
	}
	for _, item := range apply("the second apply", false).RestoreItems {
		if item.Status == "restored" {
			t.Errorf("the second run wrote again: %+v", item)
		}
	}
	if _, e := RunRevert(RevertFlags{}); e != nil {
		t.Fatal(e)
	}
	if got := readTree(t, home); !maps.Equal(got, before) {
		t.Errorf("after revert the home folder has %v, want %v", got, before)
	}

	// A plan reads an archive without an extraction.
	if err := os.Rename(file, filepath.Join(filepath.Dir(file), "manifest.jsonc")); err != nil {
		t.Fatal(err)
	}
	if raw, e = RunPlan(PlanFlags{Manifest: zipFolder(t, filepath.Dir(file))}); e != nil {
		t.Fatal(e)
	}
	check("plan of an archive", raw.(*PlanResult).Staying)
}

// What a module leaves out of its folder of plug-ins today came with saves of earlier releases.
func TestAnOlderSaveOfJoplinBringsOnlyItsPlugins(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	computerOf(t, "linux")
	putHome(t, folder, map[string]string{"configs/joplin/plugins/one.jpl": "1", "configs/joplin/plugins/login.json": "invented", "configs/joplin/plugins/dev/index.js": "x"})
	mf := taken(t, catalog, folder, crossingFile("apps.joplin", "./configs/joplin/plugins", `%USERPROFILE%\.config\joplin-desktop\plugins`))
	_, stayed := cameAndStayed(mf)
	if len(mf.Restore) != 1 || !maps.Equal(mf.Restore[0].Files, map[string]bool{"": true, "one.jpl": true}) {
		t.Errorf("comes %+v", mf.Restore)
	}
	if want := map[string]string{"configs/joplin/plugins/login.json": manifest.StaysNotSaved, "configs/joplin/plugins/dev": manifest.StaysNotSaved}; !maps.Equal(stayed, want) {
		t.Errorf("stays %v, want %v", stayed, want)
	}
	// Without a file that comes the whole folder is one item, and nothing is written.
	putHome(t, folder, map[string]string{"configs/joplin/keep": ""})
	if err := os.Remove(filepath.Join(folder, "configs/joplin/plugins/one.jpl")); err != nil {
		t.Fatal(err)
	}
	mf = taken(t, catalog, folder, crossingFile("apps.joplin", "./configs/joplin/plugins", `%USERPROFILE%\.config\joplin-desktop\plugins`))
	if _, stayed := cameAndStayed(mf); len(mf.Restore) != 0 || stayed["configs/joplin/plugins"] != manifest.StaysNotSaved {
		t.Errorf("comes %+v, stays %v", mf.Restore, stayed)
	}
}

// Windows counts the characters of a name, and Linux counts the bytes.
func TestANameThatLinuxCannotStore(t *testing.T) {
	catalog := inventedCatalog(t)
	computerOf(t, "linux")
	long, longest := strings.Repeat("ü", 128)+".brush", strings.Repeat("a", 249)+".brush"
	archive := filepath.Join(t.TempDir(), "save"+manifest.BundleExt)
	out, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	pack := zip.NewWriter(out)
	for _, name := range []string{long, longest} {
		member, err := pack.Create("configs/paint/brushes/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(member, "b"); err != nil {
			t.Fatal(err)
		}
	}
	if err := pack.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	// Every system reads the save, and a plan for Linux names the file.
	mf := &manifest.Manifest{Version: 1, CaptureOS: "windows", Restore: []manifest.RestoreEntry{crossingFile("apps.paint", "./configs/paint/brushes", `%APPDATA%\Paint\brushes`)}}
	projectTransfer(mf, "linux")
	takeSaved(mf, catalog, "linux", newRestoreEntryOwners(catalog, archive, ""))
	if len(mf.Restore) != 1 || !maps.Equal(mf.Restore[0].Files, map[string]bool{"": true, longest: true}) {
		t.Errorf("comes %+v", mf.Restore)
	}
	want := manifest.Staying{ModuleID: "apps.paint", Path: "configs/paint/brushes/" + long, Reason: manifest.StaysSaveAgain,
		Message: "The name of this file of Paint is too long for Linux, so a save with it cannot be set up there. Give the file a shorter name and make a new save."}
	if len(mf.Staying) != 1 || mf.Staying[0] != want {
		t.Errorf("stays %+v", mf.Staying)
	}
}

// Every file of a save is written or named, also one that no entry reads.
func TestAFileWithoutAnEntryIsNamed(t *testing.T) {
	catalog := inventedCatalog(t)
	computerOf(t, "linux")
	folder := t.TempDir()
	putHome(t, folder, map[string]string{
		"configs/paint/keys.ini": "k", "configs/paint/list.json": "l", "configs/paint/more/a/b": "b", "configs/paint/more/c": "c",
		"configs/viewer/list.json": "l", "configs/other/x": "x",
	})
	keys := crossingFile("apps.paint", "./configs/paint/keys.ini", `%APPDATA%\Paint\keys.ini`)
	for system, want := range map[string]map[string]string{
		// A save that this system made or changed can have own files without an entry.
		"windows": {"configs/paint/list.json": manifest.StaysNoPlace, "configs/paint/more": manifest.StaysNoPlace, "configs/viewer/list.json": manifest.StaysNoPlace},
		"linux":   {"configs/paint/list.json": manifest.StaysNoPlace, "configs/paint/more": manifest.StaysNoPlace},
		"":        {"configs/paint/list.json": manifest.StaysNoPlace, "configs/paint/more": manifest.StaysNoPlace},
	} {
		mf := &manifest.Manifest{Version: 1, CaptureOS: system, Restore: []manifest.RestoreEntry{keys}}
		projectTransfer(mf, "linux")
		takeSaved(mf, catalog, "linux", newRestoreEntryOwners(catalog, filepath.Join(folder, "manifest.jsonc"), ""))
		if came, stayed := cameAndStayed(mf); len(came) != 1 || !maps.Equal(stayed, want) {
			t.Errorf("%q: came %v, stays %v, want %v", system, came, stayed, want)
		}
	}
}

// Each entry says which system it is from. The one name of a save says only who made it last.
func TestEachEntryHasItsOwnSystem(t *testing.T) {
	catalog := inventedCatalog(t)
	computerOf(t, "linux")
	folder := t.TempDir()
	putHome(t, folder, map[string]string{"configs/paint/keys.ini": "[View]\n", "configs/paint/keys-here.ini": "h", "configs/paint/windows.ini": "w"})
	fromWindows := crossingFile("apps.paint", "./configs/paint/keys.ini", `%APPDATA%\Paint\keys.ini`)
	onlyWindows := crossingFile("apps.paint", "./configs/paint/windows.ini", `%APPDATA%\Paint\windows.ini`)
	ownKeys := crossingFile("apps.paint", "./configs/paint/keys-here.ini", paintInHome)
	ofMac := crossingFile("apps.paint", "./configs/paint/keys.ini", "~/AppData/Roaming/Paint/keys.ini") // written as the place on Windows, and not from there
	const comes = "./configs/paint/keys.ini > " + paintInHome
	for name, state := range map[string]struct {
		system, goos string
		entries      []manifest.RestoreEntry
		came         []string
		stays        map[string]string
	}{
		"no name, on Linux":            {goos: "linux", entries: []manifest.RestoreEntry{fromWindows, onlyWindows}, came: []string{comes}, stays: map[string]string{"configs/paint/windows.ini": "no_place_on_this_system"}},
		"updated on Linux":             {system: "linux", goos: "linux", entries: []manifest.RestoreEntry{fromWindows, onlyWindows}, came: []string{comes}, stays: map[string]string{"configs/paint/windows.ini": "no_place_on_this_system"}},
		"the file of Linux goes first": {system: "linux", goos: "linux", entries: []manifest.RestoreEntry{fromWindows, ownKeys}, came: []string{"./configs/paint/keys-here.ini > " + paintInHome}, stays: map[string]string{"configs/paint/keys.ini": "no_place_on_this_system"}},
		"no name, on a Mac":            {goos: "darwin", entries: []manifest.RestoreEntry{fromWindows}, stays: map[string]string{"configs/paint/keys.ini": "no_place_on_this_system"}},
		"no name, on Windows":          {goos: "windows", entries: []manifest.RestoreEntry{fromWindows, onlyWindows}, came: []string{"./configs/paint/keys.ini > ", "./configs/paint/windows.ini > "}},
		"from a Mac, on Linux":         {system: "darwin", goos: "linux", entries: []manifest.RestoreEntry{fromWindows}, came: []string{comes}},
		"a file of a Mac, on Linux":    {system: "darwin", goos: "linux", entries: []manifest.RestoreEntry{ofMac}, stays: map[string]string{"configs/paint/keys.ini": "no_place_on_this_system"}},
		"from Linux, on Windows":       {system: "linux", goos: "windows", entries: []manifest.RestoreEntry{fromWindows, ownKeys}, came: []string{`./configs/paint/keys-here.ini > %APPDATA%\Paint\keys.ini`}, stays: map[string]string{"configs/paint/keys.ini": "in_earlier_save"}},
	} {
		t.Run(name, func(t *testing.T) {
			mf := &manifest.Manifest{Version: 1, CaptureOS: state.system, Restore: slices.Clone(state.entries)}
			owners := newRestoreEntryOwners(catalog, filepath.Join(folder, "manifest.jsonc"), "")
			projectTransfer(mf, state.goos)
			takeSaved(mf, catalog, state.goos, owners)
			if needsConfigProjection(mf, state.goos) {
				projectConfig(mf, catalog, state.goos)
			}
			mf.Staying = aboutEntries(mf.Staying, state.entries...)
			came, stayed := cameAndStayed(mf)
			if !slices.Equal(came, state.came) || !maps.Equal(stayed, state.stays) {
				t.Errorf("came %v, stays %v; want %v, %v", came, stayed, state.came, state.stays)
			}
		})
	}
}

// An update on Linux keeps the files of Windows in a save that names no system, and names Linux.
// They come all the same, and what does not is named.
func TestAnUpdatedSaveStillBringsTheFilesOfWindows(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const place = ".var/app/com.visualstudio.code/config/Code/User/settings.json"
	for name, rounds := range map[string]int{"no update": 0, "one update": 1, "two updates": 2} {
		t.Run(name, func(t *testing.T) {
			seenLinux(t, nil, nil)
			save := writeTempManifest(t, `{"version":1,"name":"s","apps":[{"id":"vscode","refs":{"windows":"Microsoft.VisualStudioCode"}}],"configModules":["apps.vscode"],"restore":[
				{"type":"copy","source":"./configs/vscode/settings.json","target":"%APPDATA%\\Code\\User\\settings.json","backup":true,"optional":true,"fromModule":"apps.vscode"},
				{"type":"copy","source":"./configs/vscode/own.json","target":"%APPDATA%\\Code\\User\\own.json","backup":true,"optional":true,"fromModule":"apps.vscode"}]}`)
			putHome(t, filepath.Dir(save), map[string]string{"configs/vscode/settings.json": "{}", "configs/vscode/own.json": "own", "configs/vscode/extensions.json": "[]"})
			for range rounds {
				out := filepath.Join(t.TempDir(), "saved.endstate")
				linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: save, Out: out})
				if save, err = bundle.ExtractBundle(out); err != nil {
					t.Fatal(err)
				}
			}
			mf, err := manifest.LoadManifest(save)
			if err != nil {
				t.Fatal(err)
			}
			if rounds > 0 && !slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return app.ID == "Notes" }) {
				t.Fatalf("the update has no app of Linux: %+v", mf.Apps)
			}
			// Every file of the first save is still in it.
			for _, inside := range []string{"settings.json", "own.json", "extensions.json"} {
				if _, err := os.Stat(filepath.Join(filepath.Dir(save), "configs/vscode", inside)); err != nil {
					t.Error(err)
				}
			}

			home := linuxHost{catalog: catalog}.use(t)
			withLinuxLanes(t, func() (driver.Driver, error) {
				return &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": true, "org.example.Notes": true}}, nil
			}, fakeHostPackages{})
			raw, e := RunApply(ApplyFlags{Manifest: save, EnableRestore: true})
			if e != nil {
				t.Fatal(e)
			}
			applied := raw.(*ApplyResult)
			if got := readTree(t, home); len(got) != 1 || got[place] != "{}" {
				t.Errorf("the home folder has %v", got)
			}
			var stays []string
			for _, item := range applied.Staying {
				stays = append(stays, item.Path)
				if item.Reason != manifest.StaysNoPlace || item.ModuleID != "apps.vscode" {
					t.Errorf("%+v", item)
				}
			}
			if slices.Sort(stays); !slices.Equal(stays, []string{"configs/vscode/extensions.json", "configs/vscode/own.json"}) {
				t.Errorf("stays %v", stays)
			}
			if applied.Outcome != "complete" {
				t.Errorf("outcome %s", applied.Outcome)
			}
		})
	}
}

// verify knows that the file came with its preference, so it asks for neither.
func TestVerifyTakesTheFilesOfASave(t *testing.T) {
	linuxHost{catalog: inventedCatalog(t), flatpak: true}.use(t)
	raw, e := RunVerify(VerifyFlags{Manifest: saveFromWindows(t, paintApp, savedKeys, savedSmooth, "")})
	if e != nil {
		t.Fatal(e)
	}
	verified := raw.(*VerifyResult)
	for _, w := range verified.Warnings {
		if w.Code == WarningConfigNotCarried {
			t.Errorf("%+v", w)
		}
	}
	for _, item := range verified.Results {
		if item.Status == "fail" {
			t.Errorf("%+v", item)
		}
	}
}

// A plan says of a save what it has of Windows, also when the save names Linux. Of a save from
// Linux alone it says nothing.
func TestAPlanSaysWhatOfWindowsDoesNotCome(t *testing.T) {
	catalog := inventedCatalog(t)
	for name, c := range map[string]struct {
		system, target string
		says           int
	}{
		"names Linux, a file of Linux":    {"linux", "~/.own.json", 0},
		"names Linux, a file of Windows":  {"linux", `%APPDATA%\Paint\own.json`, 1},
		"names no system, one of Windows": {"", `%APPDATA%\Paint\own.json`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			mf := &manifest.Manifest{CaptureOS: c.system, Restore: []manifest.RestoreEntry{crossingFile("apps.paint", "./configs/paint/own.json", c.target)}}
			if got := notCarriedOn(mf, catalog, "linux"); len(got) != c.says || len(mf.Restore) != 1 {
				t.Errorf("says %+v, and the save has %+v", got, mf.Restore)
			}
		})
	}
}
