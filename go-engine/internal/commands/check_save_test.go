// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// aWindowsComputer has the app First, whose settings are a config set, and the apps of definitions, by the
// name of the module. The restore takes the modules for Windows on each system.
func aWindowsComputer(t *testing.T, packages map[string]string) (take func(CaptureFlags) savedSetup, define func(name, text string), put func(names ...string)) {
	t.Helper()
	programs := []aProgram{{id: "first", name: "First", named: map[string][]string{"windows winget": {"Ex.First"}}}}
	for name, ref := range packages {
		programs = append(programs, aProgram{id: name, name: name, named: map[string][]string{"windows winget": {ref}}})
	}
	install, capture := computerWith(t, "windows", programs)
	load := loadConfigRestoreCatalogFn
	t.Cleanup(func() { loadConfigRestoreCatalogFn = load })
	loadConfigRestoreCatalogFn = func(root string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
		return modules.FilterCatalogForPlatform(catalog, "windows"), diagnostics, err
	}
	root := os.Getenv("ENDSTATE_ROOT")
	putHome(t, os.Getenv("HOME"), map[string]string{".first/settings.json": `{"first":true}`})
	return func(flags CaptureFlags) savedSetup {
			t.Helper()
			saved, err := capture(flags)
			if err != nil {
				t.Fatalf("%+v", err)
			}
			return saved
		}, func(name, text string) {
			writeRepoFile(t, root, "modules/apps/"+name+"/module.jsonc", text)
		}, func(names ...string) {
			copies := []aCopy{{"winget", "Ex.First", "First"}}
			for _, name := range names {
				copies = append(copies, aCopy{"winget", packages[name], name})
			}
			install(copies)
		}
}

// comesBack restores and applies the save on an empty computer, and gives the refusals.
func comesBack(t *testing.T, path string, packages map[string]string) (refused []string) {
	t.Helper()
	extracted, err := bundle.ExtractBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(extracted))
	was := os.Getenv("HOME")
	home := emptyHome(t)
	defer func() {
		t.Setenv("HOME", was)
		t.Setenv("USERPROFILE", was)
	}()
	putHome(t, home, map[string]string{".first/settings.json": "of the new computer"})
	installed := map[string]bool{"Ex.First": true}
	for _, ref := range packages {
		installed[ref] = true
	}
	withMockDriver(&mockDriver{installed: installed}, func() {
		for _, settings := range []bool{false, true} {
			if _, err := RunApply(ApplyFlags{Manifest: extracted, DryRun: true, EnableRestore: settings}); err != nil {
				refused = append(refused, fmt.Sprintf("apply, with settings %v: %+v", settings, err))
			}
		}
		if _, err := RunRestore(RestoreFlags{Manifest: extracted, EnableRestore: true}); err != nil {
			refused = append(refused, fmt.Sprintf("restore: %+v", err))
		}
	})
	if data, _ := os.ReadFile(filepath.Join(home, ".first", "settings.json")); string(data) != `{"first":true}` {
		refused = append(refused, fmt.Sprintf("the settings of the other app are %q", data))
	}
	return refused
}

// Everything that the save has of an app may not be in a save any more, and another place of the app was
// never there. The app leaves the save, which says so, and the save still brings back all else.
func TestASaveComesBackWithoutTheSettingsThatLeft(t *testing.T) {
	for _, app := range []struct{ name, ref, folder, file, kept, label string }{
		{"audacity", "Audacity.Audacity", "audacity", "audacity.cfg", "Macros", "Audacity"},
		{"dbeaver", "DBeaver.DBeaver.Community", "DBeaverData", "workspace6/General/.dbeaver/data-sources.json", "settings/global-settings.ini", "DBeaver Community"},
	} {
		packages := map[string]string{app.name: app.ref}
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", app.name, "module.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.ReplaceAll(string(data), `%APPDATA%\\`, "~/AppData/Roaming/"), "\n")
		for i, line := range lines {
			if strings.Contains(line, "~/AppData") {
				lines[i] = strings.ReplaceAll(line, `\\`, "/")
			}
		}
		var files, restores []string
		for _, name := range []string{app.file, app.kept} {
			at := "~/AppData/Roaming/" + app.folder + "/" + name
			saved := app.name + "/" + filepath.Base(name)
			files = append(files, fmt.Sprintf(`{"source":%q,"dest":%q,"optional":true}`, at, "apps/"+saved))
			restores = append(restores, fmt.Sprintf(`{"type":"copy","source":%q,"target":%q,"backup":true,"optional":true}`, "./payload/apps/"+saved, at))
		}
		released := fmt.Sprintf(`{"id":"apps.%s","displayName":%q,"sensitivity":"low","matches":{"winget":[%q]},"capture":{"files":[%s]},"restore":[%s]}`,
			app.name, app.label, app.ref, strings.Join(files, ","), strings.Join(restores, ","))
		for _, here := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, on this computer %v", app.name, here), func(t *testing.T) {
				take, define, put := aWindowsComputer(t, packages)
				put(app.name)
				putHome(t, os.Getenv("HOME"), map[string]string{"AppData/Roaming/" + app.folder + "/" + app.file: `{"file":"of the app"}`})
				define(app.name, released)
				save := take(CaptureFlags{})
				if refused := comesBack(t, save.Path, packages); !slices.Contains(save.Files, "the app") || len(refused) > 0 {
					t.Fatalf("the first save has %q; %q", save.Files, refused)
				}
				define(app.name, strings.Join(lines, "\n"))
				if !here {
					put()
				}
				for _, update := range []string{"the update", "the next update"} {
					save = take(CaptureFlags{Update: true, Manifest: save.Path})
					said := ""
					for _, w := range save.Warnings {
						if strings.HasPrefix(w.Code, "earlier_settings") && w.ModuleID == "apps."+app.name {
							said += w.Message
						}
					}
					if gone := strings.Contains(said, "No settings files of "+app.label+" are left in the new save."); gone != (update == "the update") || strings.Contains(said, "keeps") {
						t.Errorf("%s says %q", update, said)
					}
					if slices.Contains(save.Files, "the app") {
						t.Errorf("%s has %q", update, save.Files)
					}
					if refused := comesBack(t, save.Path, packages); len(refused) > 0 {
						t.Errorf("%s does not come back: %q", update, refused)
					}
				}
			})
		}
	}
}

// Each way to write a save prepares a restore of it first. When that is refused, the earlier save stays as
// it was, and the error says why.
func TestEachSaveIsCheckedBeforeItReplacesAnother(t *testing.T) {
	check := bundle.CheckSave
	t.Cleanup(func() { bundle.CheckSave = check })
	checked, refuse := 0, false
	bundle.CheckSave = func(save string) error {
		checked++
		if refuse {
			return &bundle.SaveRefusedError{Reason: "an example reason"}
		}
		return check(save)
	}
	holds := func(t *testing.T, err any, before, after any) {
		t.Helper()
		if text, _ := json.Marshal(err); !strings.Contains(string(text), "an example reason") || !strings.Contains(string(text), "was not written") {
			t.Errorf("the error is %s", text)
		}
		if fmt.Sprint(before) != fmt.Sprint(after) {
			t.Error("the earlier save is another one")
		}
	}

	packages := map[string]string{"other": "Ex.Other"}
	take, _, put := aWindowsComputer(t, packages)
	put("other")
	first := take(CaptureFlags{})
	path, other := first.Path, first.IDs["Ex.Other"]
	for name, flags := range map[string]CaptureFlags{
		"a first save": {}, "an update": {Update: true, Manifest: path},
		"without an app": {Update: true, Manifest: path, Exclude: other}, "one app": {Update: true, Manifest: path, Only: other},
	} {
		t.Run(name, func(t *testing.T) {
			flags.Out, flags.Drivers = filepath.Join(t.TempDir(), "save.endstate"), []string{"winget"}
			checked, refuse = 0, false
			take(flags)
			if checked == 0 {
				t.Error("nobody checked the save")
			}
			before, _ := os.ReadFile(flags.Out)
			refuse = true
			_, err := RunCapture(flags)
			after, _ := os.ReadFile(flags.Out)
			if err == nil || len(before) == 0 {
				t.Fatalf("the save is written: %v", err)
			}
			holds(t, err, before, after)
		})
	}
	refuse = false

	t.Run("the kept saves", func(t *testing.T) {
		paint := winApp("winget", "Paint", "3.1")
		c := newPC(t, paint)
		c.byHand(nil)
		c.switchOn(true)
		paint.version = "3.2"
		before := c.tree()
		refuse = true
		_, err := RunSaves(SavesFlags{Subcommand: "refresh"})
		if err == nil {
			t.Fatal("the save is written")
		}
		holds(t, err, before, c.tree())
		if strings.Contains(err.Remediation, "free space") || !strings.Contains(err.Remediation, "Save this computer again") {
			t.Errorf("the next step is %q", err.Remediation)
		}
		refuse, checked = false, 0
		if result := c.refresh(SavesFlags{}); result.Status != refreshSaved || checked == 0 {
			t.Errorf("%+v, checked %d times", result, checked)
		}
	})
}

// A refused capture writes nothing, whatever the name says: no save, and no plain setup file beside it.
func TestARefusedCaptureLeavesNoFile(t *testing.T) {
	check, profiles := bundle.CheckSave, resolveProfileDirFn
	t.Cleanup(func() { bundle.CheckSave, resolveProfileDirFn = check, profiles })
	for goos, first := range map[string]aCopy{
		"windows": {"winget", "Ex.First", "First"}, "linux": {"nix", "first", "First"}, "darwin": {"nix", "first", "First"},
	} {
		put, _ := computerWith(t, goos, []aProgram{{id: "first", name: "First", named: map[string][]string{
			"windows winget": {"Ex.First"}, "linux nix": {"first"}, "darwin nix": {"first"},
		}}})
		put([]aCopy{first})
		for name, test := range map[string]struct {
			flags CaptureFlags
			save  string
		}{
			"no name": {CaptureFlags{}, "captured-*.endstate"}, "a profile": {CaptureFlags{Profile: "mine"}, "mine.endstate"},
			"a plain file": {CaptureFlags{Out: "plain.jsonc"}, "plain.endstate"}, "a save": {CaptureFlags{Out: "save.endstate"}, "save.endstate"},
		} {
			t.Run(goos+", "+name, func(t *testing.T) {
				folder := t.TempDir()
				t.Chdir(folder)
				resolveProfileDirFn = func() string { return folder }
				if goos == "windows" {
					test.flags.Drivers = []string{"winget"}
				}
				files := func() (names []string) {
					entries, _ := os.ReadDir(folder)
					for _, entry := range entries {
						names = append(names, entry.Name())
					}
					return names
				}
				bundle.CheckSave = func(string) error { return errors.New("an example reason") }
				if _, err := RunCapture(test.flags); err == nil || !strings.Contains(err.Message, "an example reason") {
					t.Fatalf("the save is written: %+v", err)
				}
				if left := files(); len(left) != 0 {
					t.Errorf("the refused capture left %q", left)
				}
				bundle.CheckSave = check
				if _, err := RunCapture(test.flags); err != nil {
					t.Fatalf("%+v", err)
				}
				left := files()
				if len(left) != 1 {
					t.Fatalf("the capture left %q", left)
				}
				if match, _ := filepath.Match(test.save, left[0]); !match {
					t.Errorf("the save is %q, want %q", left[0], test.save)
				}
			})
		}
	}
}

// The check gives the reason of the restore, and it leaves nothing behind.
func TestTheCheckOfASave(t *testing.T) {
	take, _, put := aWindowsComputer(t, map[string]string{"other": "Ex.Other"})
	put("other")
	save := take(CaptureFlags{}).Path
	lane := bundle.ConfigPayloadRoot("apps.other", bundle.LegacyCaptureID("apps.other"))
	for name, test := range map[string]struct {
		change func(t *testing.T, folder string) error
		want   string
	}{
		"whole": {func(*testing.T, string) error { return nil }, ""},
		"a lane without its folder": {func(t *testing.T, folder string) error {
			if _, err := os.Stat(filepath.Join(folder, lane)); err != nil {
				t.Fatal(err)
			}
			return os.RemoveAll(filepath.Join(folder, lane))
		}, "legacyConfigLanes[0].payloadRoot"},
		"a manifest of another kind": {func(_ *testing.T, folder string) error {
			return os.WriteFile(filepath.Join(folder, "manifest.jsonc"), []byte(`{"version":9}`), 0o600)
		}, "version"},
	} {
		t.Run(name, func(t *testing.T) {
			extracted, err := bundle.ExtractBundle(save)
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Dir(extracted)
			defer os.RemoveAll(folder)
			if err := test.change(t, folder); err != nil {
				t.Fatal(err)
			}
			changed, temporary := zipFolder(t, folder), t.TempDir()
			for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(name, temporary)
			}
			err = checkSave(changed)
			if (err == nil) != (test.want == "") || err != nil && (!strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "endstate-save-")) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
			if refused := new(bundle.SaveRefusedError); err != nil && !errors.As(err, &refused) {
				t.Errorf("%v is no refusal", err)
			}
			if rest, _ := os.ReadDir(temporary); len(rest) != 0 {
				t.Errorf("the check left %q", rest)
			}
		})
	}
}

// When the check cannot make its own folder, nobody knows what a restore would do, and no text says so.
func TestASaveThatNobodyCouldCheck(t *testing.T) {
	c := newSavesComputer(t, "windows")
	take, _, put := aWindowsComputer(t, map[string]string{"other": "Ex.Other"})
	put("other")
	save := take(CaptureFlags{}).Path
	check := bundle.CheckSave
	t.Cleanup(func() { bundle.CheckSave = check })
	bundle.CheckSave = func(save string) error {
		t.Setenv("ENDSTATE_STATE_ROOT", save) // a file, so no folder can be made in it
		return check(save)
	}
	refusal := c.refused(SavesFlags{Subcommand: "keep", From: save}, envelope.ErrManifestWriteFailed)
	if text, _ := json.Marshal(refusal); strings.Contains(string(text), "would refuse") || !strings.Contains(refusal.Remediation, "free space") {
		t.Errorf("the error is %s", text)
	}
}

// The folder where the check unpacks can lie behind a link to another drive, and the save is as good.
func TestTheCheckOfASaveBehindALink(t *testing.T) {
	take, _, put := aWindowsComputer(t, map[string]string{"other": "Ex.Other"})
	put("other")
	save := take(CaptureFlags{})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("this computer makes no links: %v", err)
	}
	plain := filepath.Join(t.TempDir(), "again.endstate")
	t.Setenv("ENDSTATE_STATE_ROOT", link)
	if err := checkSave(save.Path); err != nil {
		t.Errorf("the check refuses the save: %v", err)
	}
	if rest, _ := os.ReadDir(bundle.UnpackPlace()); len(rest) != 0 {
		t.Errorf("the check left %q", rest)
	}
	again := take(CaptureFlags{Update: true, Manifest: save.Path, Out: plain})
	if len(save.Files) == 0 || !slices.Equal(again.Files, save.Files) {
		t.Errorf("the update has %q, the save %q", again.Files, save.Files)
	}
}

// Neither does the link stop a restore of a save with config sets.
func TestARestoreOfConfigSetsBehindALink(t *testing.T) {
	generations, err := filepath.Abs(filepath.Join("..", "..", "testdata", "config-generations", "bundles", "generation-v2"))
	if err != nil {
		t.Fatal(err)
	}
	save := zipFolder(t, generations)
	freshProfileOfLibreOffice(t)
	holds := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(holds, link); err != nil {
		t.Skipf("this computer makes no links: %v", err)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, link)
	}
	for _, dryRun := range []bool{true, false} {
		data, envErr := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true, DryRun: dryRun})
		if envErr != nil {
			t.Fatalf("preview %v: %+v", dryRun, envErr)
		}
		if rows := savedResolutions(data.(*RestoreData).ConfigResultFields); len(rows) == 0 {
			t.Errorf("preview %v: no config set", dryRun)
		}
	}
	if rest, _ := os.ReadDir(holds); len(rest) != 0 {
		t.Errorf("the restore left %q", rest)
	}
}

// saves keep copies the file of the person as it is when it has nothing to add. A file that no restore takes
// gives no safety, so it is refused with the reason, and the save before stays the newest one.
func TestKeepRefusesAFileThatNoRestoreTakes(t *testing.T) {
	c := newSavesComputer(t, "windows")
	take, _, put := aWindowsComputer(t, map[string]string{"other": "Ex.Other"})
	put("other")
	whole := take(CaptureFlags{}).Path
	kept := c.keep(whole)
	extracted, err := bundle.ExtractBundle(whole)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Dir(extracted)
	defer os.RemoveAll(folder)
	if err := os.RemoveAll(filepath.Join(folder, bundle.ConfigPayloadRoot("apps.other", bundle.LegacyCaptureID("apps.other")))); err != nil {
		t.Fatal(err)
	}
	broken := zipFolder(t, folder)
	before, _ := os.ReadFile(broken)
	refusal := c.refused(SavesFlags{Subcommand: "keep", From: broken}, envelope.ErrManifestValidationError)
	if !strings.Contains(refusal.Message, "legacyConfigLanes[0].payloadRoot") {
		t.Errorf("the refusal has no reason: %+v", refusal)
	}
	if after, _ := os.ReadFile(broken); !bytes.Equal(before, after) {
		t.Error("the file of the person is another one")
	}
	if newest := c.list().Newest; newest == nil || newest.ID != kept.ID {
		t.Errorf("the newest save is %+v, want %s", newest, kept.ID)
	}
}
