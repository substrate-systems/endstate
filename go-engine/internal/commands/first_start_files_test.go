// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

const (
	optionsOfLibreOffice   = "registrymodifications.xcu"
	optionsAfterFirstStart = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Setup/Office"><prop oor:name="ooSetupInstCompleted" oor:op="fuse"><value>true</value></prop></item>
</oor:items>
`
)

// The first start of LibreOffice writes its presets over the AutoText and the macro lists. So
// its whole files wait until the options file has the sign of that start.
func TestFilesOfLibreOfficeWaitForItsFirstStart(t *testing.T) {
	// The options file with one preference, as Endstate itself can make it
	withoutSign := strings.ReplaceAll(strings.ReplaceAll(optionsAfterFirstStart, "/org.openoffice.Setup/Office", "/org.openoffice.Office.Calc/Input"), "ooSetupInstCompleted", "MoveSelection")
	for name, c := range map[string]struct {
		there  string // the options file on the computer
		saved  string // the options file in the setup, as in an older save
		filter string
		off    bool
		waits  bool
		unread bool // the options file is there and cannot be read
	}{
		"a fresh computer":                            {waits: true},
		"only preferences are there":                  {there: withoutSign, waits: true},
		"the app was started":                         {there: optionsAfterFirstStart},
		"a file that is not understood":               {there: "<oor:items", waits: true, unread: true},
		"an older save, over such a file":             {there: "<oor:items", saved: optionsAfterFirstStart},
		"an older save brings the sign":               {saved: optionsAfterFirstStart},
		"an older save, over a file without the sign": {there: withoutSign, saved: optionsAfterFirstStart},
		"an older save without the sign":              {saved: withoutSign, waits: true},
		"an older save, with a filter":                {saved: optionsAfterFirstStart, filter: "apps.libreoffice"},
		"a fresh computer, with a filter":             {filter: "apps.libreoffice", waits: true},
		"a fresh computer, with another filter":       {filter: "apps.mgba"},
		"the restore is off":                          {off: true},
	} {
		t.Run(name, func(t *testing.T) {
			user := freshProfileOfLibreOffice(t)
			leftOut := c.off || c.filter == "apps.mgba"

			before, saved, entries := map[string]string{}, map[string]string{"autotext/mytexts.bau": "saved"}, []string{}
			writeTree(t, user, map[string]string{"wordbook/own.dic": "own"})
			before["wordbook/own.dic"] = "own"
			if c.there != "" {
				before[optionsOfLibreOffice] = c.there
			}
			writeTree(t, user, before)
			after := maps.Clone(before)
			places := []string{"autotext"}
			if c.saved != "" {
				saved[optionsOfLibreOffice], places = c.saved, []string{optionsOfLibreOffice, "autotext"}
			}
			if !c.waits && !leftOut {
				maps.Copy(after, saved)
			}
			for _, place := range places {
				entries = append(entries, `{ "type": "copy", "source": "./configs/libreoffice/`+place+`", "target": "~/AppData/Roaming/LibreOffice/4/user/`+place+`", "backup": true, "optional": true, "fromModule": "apps.libreoffice" }`)
			}
			setup := writeTempManifest(t, `{ "version": 1, "name": "saved", "apps": [], "restore": [`+strings.Join(entries, ",\n")+`] }`)
			writeTree(t, filepath.Join(filepath.Dir(setup), "configs", "libreoffice"), saved)

			row := func(rows []planner.ConfigResolution) planner.ConfigResolution {
				t.Helper()
				if len(rows) != 1 {
					t.Fatalf("%d rows, want 1: %+v", len(rows), rows)
				}
				return rows[0]
			}
			check := func(run string, found planner.ConfigResolution) {
				t.Helper()
				waits := found.Reason != nil && *found.Reason == planner.ReasonFirstStartNeeded
				if waits != c.waits || (found.Reason != nil && *found.Reason == planner.ReasonRestoreFiltered) != (c.filter == "apps.mgba") {
					t.Errorf("%s: reason %v, wait %v expected", run, found.Reason, c.waits)
				}
				if waits && (found.ConfigSetID != "legacy" || found.Status != planner.StatusSkipped || found.Label != "Not restored" || !strings.Contains(found.Message, "first start") || !strings.Contains(found.Message, "some of these settings") ||
					strings.HasPrefix(found.Message, "Endstate cannot read") != c.unread || found.Remediation == nil ||
					strings.Contains(*found.Remediation, "can write the file anew") != c.unread || !strings.HasSuffix(*found.Remediation, "--restore-filter apps.libreoffice")) {
					t.Errorf("%s: row %+v", run, found)
				}
			}
			for _, dryRun := range []bool{true, false} {
				run := map[bool]string{true: "preview", false: "restore"}[dryRun]
				result, envErr := RunRestore(RestoreFlags{Manifest: setup, EnableRestore: !c.off, DryRun: dryRun, RestoreFilter: c.filter})
				if envErr != nil {
					t.Fatalf("%s: %+v", run, envErr)
				}
				check(run, row(result.(*RestoreData).ConfigResolutions))
				want := after
				if dryRun {
					want = before
				}
				if got := readTree(t, user); !maps.Equal(got, want) {
					t.Errorf("%s: the profile has %v, want %v", run, got, want)
				}
			}
			if !c.waits {
				return
			}

			// apply and rebuild say the same, write nothing and are not complete.
			withMockDriver(&mockDriver{}, func() {
				for _, dryRun := range []bool{true, false} {
					run := map[bool]string{true: "preview of ", false: ""}[dryRun]
					result, envErr := RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, RestoreFilter: c.filter, DryRun: dryRun})
					if envErr != nil {
						t.Fatalf("%sapply: %+v", run, envErr)
					}
					applied := result.(*ApplyResult)
					check(run+"apply", row(applied.ConfigResolutions))
					if applied.Outcome != "partial" {
						t.Errorf("%sapply: outcome %q, want partial", run, applied.Outcome)
					}
					result, envErr = RunRebuild(RebuildFlags{From: setup, RestoreFilter: c.filter, DryRun: dryRun, Confirm: true})
					if envErr != nil {
						t.Fatalf("%srebuild: %+v", run, envErr)
					}
					check(run+"rebuild", row(result.(*RebuildResult).ConfigResolutions))
					if got := readTree(t, user); !maps.Equal(got, before) {
						t.Errorf("%sapply or rebuild: the profile has %v, want %v", run, got, before)
					}
				}
			})

			// After the first start, the command of the row restores the files.
			writeTree(t, user, map[string]string{optionsOfLibreOffice: optionsAfterFirstStart, "autotext/mytexts.bau": "preset"})
			if _, envErr := RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true, RestoreFilter: "apps.libreoffice"}); envErr != nil {
				t.Fatalf("after the start: %+v", envErr)
			}
			if got := readTree(t, user)["autotext/mytexts.bau"]; got != "saved" {
				t.Errorf("after the start the AutoText is %q", got)
			}
		})
	}
}

// The files of a save from Windows wait for the same start on Linux, in the copy that is there.
// restore writes none of them, so their row sends the person back to apply or rebuild.
func TestFilesOfLibreOfficeFromWindowsWaitForItsFirstStart(t *testing.T) {
	catalog := map[string]*modules.Module{"apps.libreoffice": loadShippedModule(t, "libreoffice")}
	for name, c := range map[string]struct{ user, options string }{
		"the Flatpak": {user: ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user"},
		"the Flatpak, with a file that is not understood": {user: ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user", options: "<oor:items"},
		"a package of the distribution":                   {user: "settings/libreoffice/4/user"}, // with XDG_CONFIG_HOME
	} {
		t.Run(name, func(t *testing.T) {
			home := linuxWith(t, catalog, "libreoffice")
			if strings.HasPrefix(c.user, "settings/") {
				withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
					fakeHostPackages{manager: distro.APT, installed: map[string]bool{"libreoffice-core": true}})
			}
			setup := writeTempManifest(t, `{ "version": 1, "name": "saved", "captureOs": "windows", "apps": [{ "id": "office", "refs": { "windows": "TheDocumentFoundation.LibreOffice" } }], "restore": [
				{ "type": "copy", "source": "./configs/libreoffice/autotext", "target": "%APPDATA%\\LibreOffice\\4\\user\\autotext", "backup": true, "optional": true, "fromModule": "apps.libreoffice" } ] }`)
			putHome(t, filepath.Dir(setup), map[string]string{"configs/libreoffice/autotext/mytexts.bau": "saved"})
			own := map[string]string{c.user + "/wordbook/own.dic": "own"}
			if c.options != "" {
				own[c.user+"/"+optionsOfLibreOffice] = c.options
			}
			putHome(t, home, own)
			before := readTree(t, home)

			waits := func(run string, rows []planner.ConfigResolution) {
				t.Helper()
				if len(rows) != 1 || rows[0].Reason == nil || *rows[0].Reason != planner.ReasonFirstStartNeeded || rows[0].Remediation == nil {
					t.Fatalf("%s: rows %+v", run, rows)
				}
				said := *rows[0].Remediation
				if !strings.HasSuffix(said, " apply again. With --restore-filter apps.libreoffice it brings these settings alone.") || strings.Contains(said, "endstate restore") ||
					!strings.HasPrefix(said, "Start LibreOffice once") || strings.Contains(said, "can write the file anew") != (c.options != "") {
					t.Errorf("%s says %q", run, said)
				}
				if got := readTree(t, home); !maps.Equal(got, before) {
					t.Errorf("%s: the home folder has %v", run, got)
				}
			}
			for _, dryRun := range []bool{true, false} {
				raw, envErr := RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, DryRun: dryRun})
				if envErr != nil {
					t.Fatalf("apply: %+v", envErr)
				}
				applied := raw.(*ApplyResult)
				waits(fmt.Sprintf("apply, preview %v", dryRun), applied.ConfigResolutions)
				if applied.Outcome != "partial" {
					t.Errorf("outcome %q, want partial", applied.Outcome)
				}
			}
			raw, envErr := RunRebuild(RebuildFlags{From: setup, Confirm: true})
			if envErr != nil {
				t.Fatalf("rebuild: %+v", envErr)
			}
			waits("rebuild", raw.(*RebuildResult).ConfigResolutions)
			if raw, envErr = RunPlan(PlanFlags{Manifest: setup, Target: "linux"}); envErr != nil {
				t.Fatalf("plan --target linux: %+v", envErr)
			}
			if said := raw.(*PlanResult).Warnings; !slices.ContainsFunc(said, func(w CommandWarning) bool {
				return w.Code == string(planner.ReasonFirstStartNeeded) && w.ModuleID == "apps.libreoffice" && strings.HasPrefix(w.Message, "LibreOffice has to be started once and closed")
			}) {
				t.Errorf("plan --target linux says %+v", said)
			}
			skip := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:TheDocumentFoundation.LibreOffice":{"skip":true}}}`)
			if raw, envErr = RunPlan(PlanFlags{Manifest: setup, Target: "linux", Choices: skip}); envErr != nil {
				t.Fatalf("plan --target linux without LibreOffice: %+v", envErr)
			}
			if said := raw.(*PlanResult).Warnings; slices.ContainsFunc(said, func(w CommandWarning) bool { return w.Code == string(planner.ReasonFirstStartNeeded) }) {
				t.Errorf("LibreOffice is left out, and plan --target linux says %+v", said)
			}

			// After the start the same run with the filter brings them, over the preset.
			putHome(t, home, map[string]string{c.user + "/" + optionsOfLibreOffice: optionsAfterFirstStart, c.user + "/autotext/mytexts.bau": "preset"})
			raw, envErr = RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, RestoreFilter: "apps.libreoffice"})
			if envErr != nil {
				t.Fatalf("after the start: %+v", envErr)
			}
			if applied := raw.(*ApplyResult); applied.Outcome != "complete" {
				t.Errorf("after the start: outcome %q, rows %+v", applied.Outcome, applied.ConfigResolutions)
			}
			want := map[string]string{c.user + "/wordbook/own.dic": "own", c.user + "/" + optionsOfLibreOffice: optionsAfterFirstStart, c.user + "/autotext/mytexts.bau": "saved"}
			if got := readTree(t, home); !maps.Equal(got, want) {
				t.Errorf("after the start the home folder has %v", got)
			}
		})
	}
}

// freshProfileOfLibreOffice gives the profile on an invented Windows computer where
// LibreOffice was never started.
func freshProfileOfLibreOffice(t *testing.T) string {
	t.Helper()
	inventedHome(t)
	user := filepath.Join(computerOf(t, "windows"), "AppData", "Roaming", "LibreOffice", "4", "user")
	catalog, root := catalogOf(t), t.TempDir()
	originalCatalog, originalRoot := loadPlacementCatalogFn, resolveRepoRootFn
	t.Cleanup(func() { loadPlacementCatalogFn, resolveRepoRootFn = originalCatalog, originalRoot })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	resolveRepoRootFn = func() string { return root }
	return user
}

// savedLibreOffice is a save of the AutoText and a dictionary that the capture code made.
func savedLibreOffice(t *testing.T, name string, more ...*modules.Module) string {
	t.Helper()
	profile, inHome := t.TempDir(), strings.NewReplacer(`%APPDATA%`, "~/AppData/Roaming", `\`, "/")
	writeTree(t, profile, map[string]string{"autotext/mytexts.bau": "saved", "wordbook/own.dic": "saved"})
	module := loadShippedModule(t, "libreoffice")
	for i := range module.Capture.Files {
		below := strings.TrimPrefix(inHome.Replace(module.Capture.Files[i].Source), "~/AppData/Roaming/LibreOffice/4/user/")
		module.Capture.Files[i].Source = filepath.Join(profile, filepath.FromSlash(below))
	}
	for i := range module.Restore {
		module.Restore[i].Target = inHome.Replace(module.Restore[i].Target) // every system knows this spelling
	}
	for i := range module.Verify {
		module.Verify[i].Path = placesOf(module.Verify[i].Path)
	}
	save := filepath.Join(t.TempDir(), name)
	if _, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: writeTempManifest(t, `{ "version": 1, "name": "saved", "apps": [] }`), OutputPath: save,
		EndstateVersion: "test", OS: "windows", Modules: append([]*modules.Module{module}, more...),
	}); err != nil {
		t.Fatal(err)
	}
	return save
}

// Whatever file a person has, the command that the waiting row names restores the files from
// it after the first start.
func TestTheNamedCommandRestoresFromTheFileThatThePersonHas(t *testing.T) {
	unpacked := func(t *testing.T, name string) string {
		folder := t.TempDir()
		manifestPath, err := bundle.ExtractBundle(savedLibreOffice(t, "save.zip"))
		if err != nil {
			t.Fatal(err)
		}
		writeTree(t, folder, readTree(t, filepath.Dir(manifestPath)))
		if err := errors.Join(os.RemoveAll(filepath.Dir(manifestPath)), os.Rename(filepath.Join(folder, "manifest.jsonc"), filepath.Join(folder, name))); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(folder, name)
	}
	for name, file := range map[string]func(t *testing.T) string{
		"a save":             func(t *testing.T) string { return savedLibreOffice(t, "my computer.endstate") },
		"an older save":      func(t *testing.T) string { return savedLibreOffice(t, "save.zip") },
		"an unpacked save":   func(t *testing.T) string { return unpacked(t, "manifest.jsonc") },
		"a plain setup file": func(t *testing.T) string { return unpacked(t, "setup.jsonc") },
	} {
		t.Run(name, func(t *testing.T) {
			setup := file(t)
			user := freshProfileOfLibreOffice(t)
			temporary := t.TempDir()
			t.Setenv("TMPDIR", temporary)
			t.Setenv("TMP", temporary)
			withMockDriver(&mockDriver{}, func() {
				raw, envErr := RunRebuild(RebuildFlags{From: setup, Confirm: true})
				if envErr != nil {
					t.Fatalf("rebuild: %+v", envErr)
				}
				rows := raw.(*RebuildResult).ConfigResolutions
				if len(rows) != 1 || rows[0].Reason == nil || *rows[0].Reason != planner.ReasonFirstStartNeeded || rows[0].Remediation == nil {
					t.Fatalf("rows = %+v", rows)
				}
				verified := raw.(*RebuildResult).Verify.(*VerifyResult)
				if len(verified.Results) != 1 || verified.Results[0].Status != "skipped" || verified.Results[0].Reason != "first_start_needed" || verified.Summary.Fail != 0 ||
					!strings.HasSuffix(verified.Results[0].Message, " is not there yet. LibreOffice makes it at its first start.") {
					t.Errorf("verify = %+v", verified)
				}
				if _, err := os.Stat(user); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("before the start the profile is there: %v", err)
				}
				_, command, _ := strings.Cut(*rows[0].Remediation, "alone: ")
				words := strings.Fields(command)
				if want := []string{"endstate", "restore", "--manifest", "<setup>", "--enable-restore", "--restore-filter", "apps.libreoffice"}; !slices.Equal(words, want) {
					t.Fatalf("the row names %q", command)
				}

				writeTree(t, user, map[string]string{optionsOfLibreOffice: optionsAfterFirstStart, "autotext/mytexts.bau": "preset"})
				for _, dryRun := range []bool{true, false} {
					if raw, envErr = RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true, RestoreFilter: words[6], DryRun: dryRun}); envErr != nil {
						t.Fatalf("restore, preview %v: %+v", dryRun, envErr)
					}
				}
				for _, result := range raw.(*RestoreData).Results {
					if result.Status == "failed" {
						t.Errorf("result %+v", result)
					}
				}
			})
			if got, want := readTree(t, user), map[string]string{optionsOfLibreOffice: optionsAfterFirstStart, "autotext/mytexts.bau": "saved", "wordbook/own.dic": "saved"}; !maps.Equal(got, want) {
				t.Errorf("after the command the profile has %v", got)
			}
			if left := readTree(t, temporary); len(left) != 0 {
				t.Errorf("left behind: %v", slices.Collect(maps.Keys(left)))
			}
			if left, _ := os.ReadDir(bundle.UnpackPlace()); len(left) != 0 {
				t.Errorf("left unpacked: %v", left)
			}
		})
	}
}

// A save whose files cannot be read is an error and never a restore of nothing.
func TestRestoreFailsForASaveThatItCannotRead(t *testing.T) {
	save := savedLibreOffice(t, "save.endstate")
	reader, err := zip.OpenReader(save)
	if err != nil {
		t.Fatal(err)
	}
	at := int64(-1)
	for _, member := range reader.File {
		if strings.HasSuffix(member.Name, "mytexts.bau") {
			if at, err = member.DataOffset(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := reader.Close(); err != nil || at < 0 {
		t.Fatalf("the save has no AutoText: %v", err)
	}
	data, err := os.ReadFile(save)
	if err != nil {
		t.Fatal(err)
	}
	broken := slices.Clone(data)
	broken[at+1] ^= 0xff
	for name, content := range map[string][]byte{"one file is damaged": broken, "the end is missing": data[:len(data)/2]} {
		t.Run(name, func(t *testing.T) {
			user := freshProfileOfLibreOffice(t)
			started := map[string]string{optionsOfLibreOffice: optionsAfterFirstStart}
			writeTree(t, user, started)
			damaged := filepath.Join(t.TempDir(), "save.endstate")
			putFile(t, damaged, string(content))
			for _, dryRun := range []bool{true, false} {
				if _, envErr := RunRestore(RestoreFlags{Manifest: damaged, EnableRestore: true, DryRun: dryRun}); envErr == nil || envErr.Code != envelope.ErrManifestParseError {
					t.Errorf("preview %v: %+v", dryRun, envErr)
				}
			}
			if got := readTree(t, user); !maps.Equal(got, started) {
				t.Errorf("the profile has %v", got)
			}
		})
	}
}

// Each module of an older save has exactly one final event, also when nothing is written.
func TestAWaitingRowHasOneEvent(t *testing.T) {
	generations := filepath.Join("..", "..", "testdata", "config-generations", "bundles", "generation-v2")
	raw, err := os.ReadFile(filepath.Join(generations, "manifest.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	var sets struct {
		ConfigCaptures json.RawMessage `json:"configCaptures"`
	}
	if err := json.Unmarshal(manifest.StripJsoncComments(raw), &sets); err != nil {
		t.Fatal(err)
	}
	office, other := bundle.LegacyCaptureID("apps.libreoffice"), bundle.LegacyCaptureID("apps.mgba")
	for _, schema := range []int{1, 2} {
		for _, second := range []bool{false, true} {
			for _, dryRun := range []bool{true, false} {
				t.Run(fmt.Sprintf("schema %d, second module %v, preview %v", schema, second, dryRun), func(t *testing.T) {
					freshProfileOfLibreOffice(t)
					entries, lanes, ids, want := []string{}, []string{}, []string{}, map[string]string{office: string(planner.ReasonFirstStartNeeded)}
					add := func(id, capture, place, target string) {
						lane := ""
						if schema == 2 {
							ids = append(ids, `"`+id+`"`)
							lane = `, "legacyCaptureId": "` + capture + `"`
							lanes = append(lanes, `{ "captureId": "`+capture+`", "moduleId": "`+id+`", "moduleSchemaVersion": 1, "payloadRoot": "configs/`+strings.TrimPrefix(id, "apps.")+`" }`)
						}
						entries = append(entries, `{ "type": "copy", "source": "./configs/`+place+`", "target": "~/AppData/Roaming/`+target+`", "fromModule": "`+id+`"`+lane+` }`)
					}
					add("apps.libreoffice", office, "libreoffice/autotext", "LibreOffice/4/user/autotext")
					if second {
						add("apps.mgba", other, "mgba/config.ini", "mGBA/config.ini")
						want[other] = ""
					}
					more := ""
					if schema == 2 { // a file of version 2 holds at least one config set
						more = `, "configModules": [` + strings.Join(ids, ",") + `], "legacyConfigLanes": [` + strings.Join(lanes, ",") + `], "configCaptures": ` + string(sets.ConfigCaptures)
					}
					setup := writeTempManifest(t, fmt.Sprintf(`{ "version": %d, "name": "saved", "apps": [], "restore": [%s]%s }`, schema, strings.Join(entries, ","), more))
					if err := os.CopyFS(filepath.Join(filepath.Dir(setup), "configs"), os.DirFS(filepath.Join(generations, "configs"))); err != nil {
						t.Fatal(err)
					}
					writeTree(t, filepath.Dir(setup), map[string]string{"configs/libreoffice/autotext/mytexts.bau": "saved", "configs/mgba/config.ini": "saved"})

					text := captureStderr(t, func() {
						if _, envErr := RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true, DryRun: dryRun, Events: "jsonl"}); envErr != nil {
							t.Fatalf("restore: %+v", envErr)
						}
					})
					got, count := map[string]string{}, 0
					for line := range strings.Lines(text) {
						var event struct{ Event, CaptureID, Reason string }
						if err := json.Unmarshal([]byte(line), &event); err != nil {
							t.Fatalf("%v: %s", err, line)
						}
						if event.Event != "config-resolution" || event.CaptureID != office && event.CaptureID != other {
							continue
						}
						count++
						got[event.CaptureID] = event.Reason
					}
					if count != len(want) || !maps.Equal(got, want) {
						t.Errorf("%d events %v, want one of each of %v\n%s", count, got, want, text)
					}
				})
			}
		}
	}
}

// An entry that names no module is the person's own. A restore writes it as its author wants,
// and one warning says that the first start can replace it.
func TestOwnEntryInTheProfileOfLibreOfficeDoesNotWait(t *testing.T) {
	for name, c := range map[string]struct {
		there, saved string // the options file on the computer and in the setup
		warns        bool
	}{
		"a fresh computer":              {warns: true},
		"a file that is not understood": {there: "<oor:items", warns: true},
		"the app was started":           {there: optionsAfterFirstStart},
		"the setup brings the sign":     {saved: optionsAfterFirstStart},
	} {
		t.Run(name, func(t *testing.T) {
			user := freshProfileOfLibreOffice(t)
			entry := func(file string) string {
				return `{ "type": "copy", "source": "./` + path.Base(file) + `", "target": "~/AppData/Roaming/LibreOffice/4/user/` + file + `", "backup": true }`
			}
			entries, want := []string{entry("autotext/own.bau"), entry("wordbook/own.dic")}, map[string]string{"autotext/own.bau": "own", "wordbook/own.dic": "own"}
			setup := map[string]string{"own.bau": "own", "own.dic": "own"}
			if c.there != "" {
				writeTree(t, user, map[string]string{optionsOfLibreOffice: c.there})
				want[optionsOfLibreOffice] = c.there
			}
			if c.saved != "" {
				entries, setup[optionsOfLibreOffice], want[optionsOfLibreOffice] = append(entries, entry(optionsOfLibreOffice)), c.saved, c.saved
			}
			file := writeTempManifest(t, `{ "version": 1, "name": "own", "apps": [], "restore": [`+strings.Join(entries, ",")+`] }`)
			writeTree(t, filepath.Dir(file), setup)
			for _, dryRun := range []bool{true, false} {
				raw, envErr := RunRestore(RestoreFlags{Manifest: file, EnableRestore: true, DryRun: dryRun})
				if envErr != nil {
					t.Fatal(envErr)
				}
				warnings := slices.DeleteFunc(raw.(*RestoreData).Warnings, func(w CommandWarning) bool { return w.Code != WarningBeforeFirstStart })
				if (len(warnings) == 1) != c.warns || len(warnings) > 1 {
					t.Fatalf("preview %v: warnings %+v", dryRun, warnings)
				}
				if c.warns && (!strings.Contains(warnings[0].Message, "autotext/own.bau, ~/AppData") || !strings.HasSuffix(warnings[0].TerminalHint, "--restore-filter _manifest")) {
					t.Errorf("preview %v: warning %+v", dryRun, warnings[0])
				}
			}
			if got := readTree(t, user); !maps.Equal(got, want) {
				t.Errorf("the profile has %v, want %v", got, want)
			}
		})
	}
}
