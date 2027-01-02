// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// No command writes an entry of Windows under its Windows name, whatever system the save names.
// apply and rebuild bring the file that has a place here. restore looks at no app, so it says that
// apply or, for an archive, rebuild brings it. Each says what does not come.
func TestNoCommandWritesAWindowsPathOnLinux(t *testing.T) {
	const (
		entries = savedKeys + `,
			{"type":"copy","source":"./configs/paint/windows.ini","target":"%APPDATA%\\Paint\\windows.ini","optional":true,"fromModule":"apps.paint"},
			{"type":"copy","source":"./configs/paint/windows.ini","target":"%APPDATA%\\Gone\\gone.ini","fromModule":"apps.gone"}`
		own = `,{"type":"copy","source":"./configs/paint/windows.ini","target":"%APPDATA%\\Own\\own.ini"}`
	)
	type answer struct {
		results  []restore.RestoreResult
		warnings []CommandWarning
	}
	ofApply := func(raw any) answer {
		applied := raw.(*ApplyResult)
		var results []restore.RestoreResult
		for _, item := range applied.RestoreItems {
			results = append(results, restore.RestoreResult{Target: item.Target, Status: item.Status})
		}
		return answer{results, applied.Warnings}
	}
	for command, run := range map[string]func(file string, dryRun bool) (answer, *envelope.Error){
		"restore": func(file string, dryRun bool) (answer, *envelope.Error) {
			raw, e := RunRestore(RestoreFlags{Manifest: file, EnableRestore: true, DryRun: dryRun})
			if e != nil {
				return answer{}, e
			}
			data := raw.(*RestoreData)
			return answer{data.Results, data.Warnings}, nil
		},
		"apply": func(file string, dryRun bool) (answer, *envelope.Error) {
			raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true, DryRun: dryRun})
			if e != nil {
				return answer{}, e
			}
			return ofApply(raw), nil
		},
		"rebuild": func(file string, dryRun bool) (answer, *envelope.Error) {
			raw, e := RunRebuild(RebuildFlags{From: file, Confirm: true, DryRun: dryRun})
			if e != nil {
				return answer{}, e
			}
			return ofApply(raw.(*RebuildResult).Apply), nil
		},
	} {
		for _, system := range []string{"", "linux", "windows"} {
			for _, archived := range []bool{false, true} {
				if archived && command == "apply" {
					continue // it does not unpack a save
				}
				for _, dryRun := range []bool{false, true} {
					name := command + ", system " + system + map[bool]string{true: ", archive"}[archived] + map[bool]string{true: ", preview"}[dryRun]
					t.Run(name, func(t *testing.T) {
						home := linuxHost{catalog: inventedCatalog(t), flatpak: true}.use(t)
						here := t.TempDir()
						t.Chdir(here)
						listed := entries
						if system != "windows" {
							listed += own
						}
						file := writeTempManifest(t, `{"version":1,"name":"s","captureOs":"`+system+`","apps":[`+paintApp+`],"restore":[`+listed+`]}`)
						putHome(t, filepath.Dir(file), map[string]string{"configs/paint/keys.ini": "k", "configs/paint/windows.ini": "w"})
						if archived {
							putHome(t, filepath.Dir(file), map[string]string{"metadata.json": `{"os":"` + system + `"}`})
							folder := filepath.Dir(file)
							if filepath.Base(file) != "manifest.jsonc" {
								putHome(t, folder, map[string]string{"manifest.jsonc": readTree(t, folder)[filepath.Base(file)]})
							}
							file = zipFolder(t, folder)
						}
						said, e := run(file, dryRun)
						if e != nil {
							t.Fatalf("%+v", e)
						}
						for _, result := range said.results {
							if strings.ContainsAny(result.Target, `%\`) {
								t.Errorf("%s has the answer %s", result.Target, result.Status)
							}
						}
						if left := readTree(t, here); len(left) != 0 {
							t.Errorf("the current folder has %v", left)
						}
						var written []string
						for name := range readTree(t, home) {
							if !strings.Contains(name, "endstate") { // its own records
								written = append(written, name)
							}
						}
						var want []string
						if command != "restore" && !dryRun {
							want = []string{paintKeys}
						}
						if !slices.Equal(written, want) {
							t.Errorf("written %v, want %v", written, want)
						}
						var about []string
						for _, warning := range said.warnings {
							if warning.Code == WarningConfigNotCarried {
								about = append(about, warning.Message)
							}
						}
						texts := []string{"Endstate cannot bring the settings files of gone to Linux"}
						if system != "windows" {
							texts = append(texts, "only for Windows and do not come to Linux: ")
						}
						if command == "restore" {
							texts = append(texts, "the settings files from Windows of Paint. "+map[bool]string{true: "rebuild", false: "apply"}[archived]+" finds the app")
						}
						for i, text := range texts {
							if len(about) != len(texts) || !strings.Contains(about[i], text) {
								t.Errorf("config_not_carried says %q, want %q", about, texts)
								break
							}
						}
					})
				}
			}
		}
	}
}

// restore with a filter speaks of the apps in it. It leaves each place of an across entry to apply,
// also of an entry of Linux itself.
func TestRestoreLeavesOnlyThePlacedFilesToApply(t *testing.T) {
	home := linuxHost{catalog: inventedCatalog(t), flatpak: true}.use(t)
	const ofLinux = `{"type":"copy","source":"./configs/paint/brushes","target":"~/` + paintData + `brushes","fromModule":"apps.paint"}`
	file := writeTempManifest(t, `{"version":1,"name":"s","captureOs":"linux","apps":[],"restore":[`+savedKeys+`,`+savedViewer+`,`+ofLinux+`]}`)
	putHome(t, filepath.Dir(file), map[string]string{"configs/paint/keys.ini": "k", "configs/paint/brushes/a": "a", "configs/viewer/config": "c"})
	raw, e := RunRestore(RestoreFlags{Manifest: file, EnableRestore: true, RestoreFilter: "paint"})
	if e != nil {
		t.Fatal(e)
	}
	data := raw.(*RestoreData)
	if tree := readTree(t, home); len(data.Results) != 0 || len(tree) != 0 {
		t.Errorf("results %+v, files %v", data.Results, tree)
	}
	if len(data.Warnings) != 1 || data.Warnings[0].Code != WarningConfigNotCarried || !strings.Contains(data.Warnings[0].Message, "from Linux and Windows of Paint.") ||
		strings.Contains(data.Warnings[0].Message, "Viewer") || data.Warnings[0].TerminalHint == "" {
		t.Errorf("warnings %+v", data.Warnings)
	}
}

// The file of a module comes to its place, and an entry of the person for the same place does not run.
func TestAnOwnEntryDoesNotGoOverAFileFromWindows(t *testing.T) {
	home := linuxHost{catalog: inventedCatalog(t), flatpak: true}.use(t)
	file := writeTempManifest(t, `{"version":1,"name":"s","apps":[`+paintApp+`],"restore":[{"type":"copy","source":"./own.ini","target":"`+paintInHome+`"},`+savedKeys+`]}`)
	putHome(t, filepath.Dir(file), map[string]string{"configs/paint/keys.ini": "k", "own.ini": "own"})
	raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
	if e != nil {
		t.Fatal(e)
	}
	applied := raw.(*ApplyResult)
	if got := readTree(t, home)[paintKeys]; got != "k" {
		t.Errorf("the file has %q", got)
	}
	if !slices.ContainsFunc(applied.Warnings, func(w CommandWarning) bool { return w.Code == WarningRestoreEntryBesideModule }) || applied.Outcome != "partial" {
		t.Errorf("outcome %s, warnings %+v", applied.Outcome, applied.Warnings)
	}
}

// Two entries for one place: the first of capture.files comes, and the other one is named. The
// same entry twice is one.
func TestOnePlaceTakesOneFile(t *testing.T) {
	catalog := inventedCatalog(t)
	computerOf(t, "linux")
	folder := t.TempDir()
	putHome(t, folder, map[string]string{"configs/paint/styles/a": "a", "configs/paint/styles-old/b": "b", "configs/paint/windows.ini": "w"})
	styles := crossingFile("apps.paint", "./configs/paint/styles", `%APPDATA%\Paint\styles`)
	old := crossingFile("apps.paint", "./configs/paint/styles-old", `%LOCALAPPDATA%\Paint\styles`)
	onlyWindows := crossingFile("apps.paint", "./configs/paint/windows.ini", `%APPDATA%\Paint\windows.ini`)
	again := styles
	again.Source, again.Target = "configs/paint/styles", `%appdata%\paint\Styles`
	for _, system := range []string{"", "linux", "windows"} {
		mf := &manifest.Manifest{Version: 1, CaptureOS: system, Restore: []manifest.RestoreEntry{old, styles, again, onlyWindows, onlyWindows}}
		owners := newRestoreEntryOwners(catalog, filepath.Join(folder, "manifest.jsonc"), "")
		projectTransfer(mf, "linux")
		takeSaved(mf, catalog, "linux", owners)
		if needsConfigProjection(mf, "linux") {
			projectConfig(mf, catalog, "linux")
		}
		came, _ := cameAndStayed(mf)
		if want := []string{"./configs/paint/styles > ~/" + paintData + "styles"}; !slices.Equal(came, want) {
			t.Errorf("%q: came %v, want %v", system, came, want)
		}
		var stays []string
		for _, item := range mf.Staying {
			stays = append(stays, item.Path)
			if item.Path == "configs/paint/styles-old" && !strings.HasPrefix(item.Message, "Another file of the save goes to the same place on Linux") {
				t.Errorf("%+v", item)
			}
		}
		if slices.Sort(stays); !slices.Equal(stays, []string{"configs/paint/styles-old", "configs/paint/windows.ini"}) {
			t.Errorf("%q: stays %v", system, stays)
		}
	}
}

// The exclude of the restore entry holds for a file in the folder and for an entry that is a file.
func TestTheExcludeOfTheModuleHolds(t *testing.T) {
	catalog := inventedCatalog(t,
		`"target": "%APPDATA%\\Paint\\brushes",`, `"target": "%APPDATA%\\Paint\\brushes", "exclude": ["*.tmp", "cache"],`,
		`"target": "%APPDATA%\\Paint\\keys.ini",`, `"target": "%APPDATA%\\Paint\\keys.ini", "exclude": ["keys.*"],`)
	computerOf(t, "linux")
	folder := t.TempDir()
	putHome(t, folder, map[string]string{"configs/paint/keys.ini": "k", "configs/paint/brushes/a": "a", "configs/paint/brushes/b.tmp": "b", "configs/paint/brushes/cache/c": "c"})
	mf := taken(t, catalog, folder, crossingFile("apps.paint", "./configs/paint/keys.ini", `%APPDATA%\Paint\keys.ini`), crossingFile("apps.paint", "./configs/paint/brushes", `%APPDATA%\Paint\brushes`))
	if len(mf.Restore) != 1 || len(mf.Restore[0].Files) != 2 || !mf.Restore[0].Files["a"] {
		t.Errorf("came %+v", mf.Restore)
	}
	_, stayed := cameAndStayed(mf)
	for _, path := range []string{"configs/paint/keys.ini", "configs/paint/brushes/b.tmp", "configs/paint/brushes/cache"} {
		if stayed[path] != manifest.StaysNotSaved {
			t.Errorf("%s: %q in %v", path, stayed[path], stayed)
		}
	}
}
