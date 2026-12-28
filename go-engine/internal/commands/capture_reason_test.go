// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// savedModule builds a plain-files module over a folder of its own. Each file
// that restored names gets a restore entry.
func savedModule(t *testing.T, dir, id string, files []string, restored ...string) *modules.Module {
	t.Helper()
	short := moduleDirName(id)
	mod := &modules.Module{ID: id, DisplayName: id, Matches: modules.MatchCriteria{PathExists: []string{dir}}, Capture: &modules.CaptureDef{}}
	for _, name := range files {
		source := filepath.Join(dir, short, name)
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		mod.Capture.Files = append(mod.Capture.Files, modules.CaptureFile{Source: source, Dest: "apps/" + short + "/" + name})
	}
	for _, name := range restored {
		mod.Restore = append(mod.Restore, modules.RestoreDef{Type: "copy", Source: "./payload/apps/" + short + "/" + name, Target: filepath.Join(dir, short, name)})
	}
	return mod
}

// captureModules runs the finalizer over a catalogue and returns its entries by
// module ID.
func captureModules(t *testing.T, flags CaptureFlags, mods ...*modules.Module) (map[string]CaptureModuleResult, *captureConfigFinalization) {
	t.Helper()
	dir := t.TempDir()
	catalog := map[string]*modules.Module{}
	for _, mod := range mods {
		catalog[mod.ID] = mod
	}
	withCaptureCatalogLoader(t, catalog, nil)
	path := writeCaptureInputManifest(t, dir)
	flags.Out = path
	got, err := finalizeCaptureConfig(captureConfigFinalizeRequest{
		Flags: flags, ManifestPath: path, Apps: []manifest.App{{ID: "example-app", Refs: map[string]string{"windows": "Example.App"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]CaptureModuleResult{}
	for _, entry := range got.ConfigModules {
		entries[entry.ID] = entry
	}
	return entries, got
}

func wantEntry(t *testing.T, entry CaptureModuleResult, status, reason string, byHand ...string) {
	t.Helper()
	if entry.Status != status || entry.Reason != reason || !slices.Equal(entry.ByHand, byHand) {
		t.Errorf("%s: status %q reason %q byHand %v, want %q %q %v", entry.ID, entry.Status, entry.Reason, entry.ByHand, status, reason, byHand)
	}
}

// The result says before anything is shared which modules a shared file leaves
// out, and says the same as the shared file does.
func TestCaptureSaysWhatIsNeverShared(t *testing.T) {
	dir := t.TempDir()
	mail := savedModule(t, dir, "apps.thunderbird", []string{"prefs.json"}, "prefs.json")
	notes := savedModule(t, dir, "apps.example-notes", []string{"settings.json"}, "settings.json")
	for _, share := range []bool{false, true} {
		entries, got := captureModules(t, CaptureFlags{Share: share}, mail, notes)
		if !entries[mail.ID].NeverShared || entries[notes.ID].NeverShared {
			t.Errorf("share %v: neverShared mail %v, notes %v", share, entries[mail.ID].NeverShared, entries[notes.ID].NeverShared)
		}
		if share {
			wantEntry(t, entries[mail.ID], "skipped", bundle.CaptureReasonAccountBound)
		} else {
			wantEntry(t, entries[mail.ID], "captured", "")
		}
		wantEntry(t, entries[notes.ID], "captured", "")
		raw, err := json.Marshal(got.ConfigModules)
		if err != nil || strings.Count(string(raw), `"neverShared":`) != 2 {
			t.Errorf("share %v: not every entry says it: %s %v", share, raw, err)
		}
	}
}

func TestCaptureNamesWhyAFileCouldNotBeSaved(t *testing.T) {
	dir := t.TempDir()
	unreadable := savedModule(t, dir, "apps.example-locked", []string{"settings.json"}, "settings.json")
	locked := unreadable.Capture.Files[0].Source
	// A folder where the module expects a file cannot be read as one, on every
	// system and for every user.
	unreadable.Capture.Files[0].Source = filepath.Join(locked, "settings.json")
	missing := savedModule(t, dir, "apps.example-missing", []string{"settings.json"}, "settings.json")
	if err := os.Remove(missing.Capture.Files[0].Source); err != nil {
		t.Fatal(err)
	}
	absent := savedModule(t, dir, "apps.example-absent", []string{"settings.json"}, "settings.json")
	absent.Capture.Files[0].Optional = true
	if err := os.Remove(absent.Capture.Files[0].Source); err != nil {
		t.Fatal(err)
	}
	private := savedModule(t, dir, "apps.example-private", []string{"login.json"}, "login.json")
	private.Secrets = &modules.SecretsDef{Files: []string{private.Capture.Files[0].Source}}

	entries, got := captureModules(t, CaptureFlags{}, unreadable, missing, absent, private)
	if runtime.GOOS == "windows" {
		// Windows answers "not found" for a path below a file.
		wantEntry(t, entries[unreadable.ID], "error", bundle.CaptureReasonRequiredFileMissing)
	} else {
		wantEntry(t, entries[unreadable.ID], "error", bundle.CaptureReasonNotReadable)
	}
	wantEntry(t, entries[missing.ID], "error", bundle.CaptureReasonRequiredFileMissing)
	wantEntry(t, entries[absent.ID], "skipped", bundle.CaptureReasonNotFound)
	wantEntry(t, entries[private.ID], "skipped", bundle.CaptureReasonWithheld)

	raw, err := json.Marshal(got.ConfigModules)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), strconv.Quote(dir)[1:]) || strings.Contains(string(raw), filepath.Base(dir)) {
		t.Errorf("an entry names a path of the computer: %s", raw)
	}
	// The text goes into the save, so it names the file without the place of the account.
	named, err := filepath.Rel(dir, missing.Capture.Files[0].Source)
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(got.ConfigsCaptureErrors, "\n"); !strings.Contains(text, named) || strings.Contains(text, missing.Capture.Files[0].Source) {
		t.Errorf("configsCaptureErrors = %s, want %s and no full path", text, named)
	}
}

func TestCaptureLeavesOutByRuleWithoutAFailure(t *testing.T) {
	dir := t.TempDir()
	place := filepath.Join(dir, "shared.json")
	first := savedModule(t, dir, "apps.example-a", []string{"settings.json"}, "settings.json")
	second := savedModule(t, dir, "apps.example-b", []string{"settings.json"}, "settings.json")
	first.Restore[0].Target, second.Restore[0].Target = place, place
	bound := savedModule(t, dir, "apps.anydesk", []string{"account.conf"}, "account.conf")
	plain := savedModule(t, dir, "apps.example-plain", []string{"notes.txt"})

	entries, _ := captureModules(t, CaptureFlags{Share: true}, first, second, bound, plain)
	wantEntry(t, entries[first.ID], "captured", "")
	wantEntry(t, entries[second.ID], "skipped", bundle.CaptureReasonDuplicateSettings)
	wantEntry(t, entries[bound.ID], "skipped", bundle.CaptureReasonAccountBound)
	wantEntry(t, entries[plain.ID], "captured", "", "configs/example-plain/notes.txt")

	entries, _ = captureModules(t, CaptureFlags{}, plain, configSetModule(t, dir, "apps.example-set", ">=1"))
	wantEntry(t, entries[plain.ID], "skipped", bundle.CaptureReasonNoRestore)
	wantEntry(t, entries["apps.example-set"], "captured", "")
}

// configSetModule builds a versioned module whose set is found by the folder
// "Example 27" and takes prefs.json from it.
func configSetModule(t *testing.T, dir, id, versions string) *modules.Module {
	t.Helper()
	root := filepath.Join(dir, moduleDirName(id), "Example 27")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "prefs.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return testCaptureGenerationModule(t, captureGenerationModuleSpec{
		ID: id, PathMatch: root,
		Detectors: []modules.InstanceDetectorDef{{ID: "profiles", Type: "path", Glob: filepath.Join(dir, moduleDirName(id), "Example *"), VersionPattern: `^Example (?P<version>[0-9.]+)$`}},
		Sets:      []testCaptureSet{{ID: "preferences", Generations: []testCaptureGeneration{{ID: "g1", Range: versions, Capture: true}}}},
	})
}

func TestCaptureNamesWhyAConfigSetWasNotSaved(t *testing.T) {
	dir := t.TempDir()
	old := configSetModule(t, dir, "apps.example-old", ">=40 <41")
	empty := configSetModule(t, dir, "apps.example-empty", ">=1")
	if err := os.Remove(filepath.Join(dir, "example-empty", "Example 27", "prefs.json")); err != nil {
		t.Fatal(err)
	}
	linked := configSetModule(t, dir, "apps.example-linked", ">=1")
	prefs := filepath.Join(dir, "example-linked", "Example 27", "prefs.json")
	if err := os.Rename(prefs, prefs+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(prefs+".real", prefs); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	entries, _ := captureModules(t, CaptureFlags{}, old, empty, linked)
	wantEntry(t, entries[old.ID], "skipped", bundle.CaptureReasonVersionNotSupported)
	wantEntry(t, entries[empty.ID], "skipped", bundle.CaptureReasonNotFound)
	wantEntry(t, entries[linked.ID], "error", bundle.CaptureReasonUnsafeLocation)
}

func TestCaptureListsSavedPathsThatNothingRestores(t *testing.T) {
	dir := t.TempDir()
	files := []string{"keys.json", "settings.json"}
	none := savedModule(t, dir, "apps.example-none", files)
	one := savedModule(t, dir, "apps.example-one", files, "settings.json")
	both := savedModule(t, dir, "apps.example-both", files, files...)
	// Another saved module restores the place of keys.json.
	helped := savedModule(t, dir, "apps.example-helped", files)
	helper := savedModule(t, dir, "apps.example-helper", []string{"keys.json"}, "keys.json")
	helper.Restore[0].Target = helped.Capture.Files[0].Source

	entries, _ := captureModules(t, CaptureFlags{}, none, one, both, helped, helper)
	wantEntry(t, entries[none.ID], "captured", "", "configs/example-none/keys.json", "configs/example-none/settings.json")
	wantEntry(t, entries[one.ID], "captured", "", "configs/example-one/keys.json")
	wantEntry(t, entries[both.ID], "captured", "")
	wantEntry(t, entries[helped.ID], "captured", "", "configs/example-helped/settings.json")
	wantEntry(t, entries[helper.ID], "captured", "")

	entries, _ = captureModules(t, CaptureFlags{}, configSetModule(t, dir, "apps.example-set", ">=1"))
	wantEntry(t, entries["apps.example-set"], "captured", "")
}

// Every code that planning or collection can give a module must have a public
// reason, so the constants are read from the source and not from a list here.
func TestEveryCaptureCauseHasAReason(t *testing.T) {
	sources := map[string][]string{
		filepath.Join("..", "bundle", "config_capture.go"):   {"ConfigCapture"},
		filepath.Join("..", "bundle", "capture_bundle.go"):   {"CaptureBundleDiagnostic"},
		filepath.Join("..", "bundle", "payload_manifest.go"): {"Integrity"},
		filepath.Join("..", "modules", "version.go"):         {"Generation"},
		"capture_config.go": {"CapturePlanning"},
	}
	seen := 0
	for file, prefixes := range sources {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			spec, ok := node.(*ast.ValueSpec)
			if !ok || len(spec.Values) != len(spec.Names) {
				return true
			}
			for index, name := range spec.Names {
				literal, ok := spec.Values[index].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING || !strings.HasPrefix(name.Name, prefixes[0]) {
					continue
				}
				code, _ := strconv.Unquote(literal.Value)
				seen++
				if captureReasons[code] == "" {
					t.Errorf("%s (%s) has no reason", name.Name, code)
				}
			}
			return true
		})
	}
	if seen < 25 {
		t.Fatalf("read only %d codes: the test no longer sees the constants", seen)
	}
}

func TestCaptureReasonNamesTheMostUsefulLoss(t *testing.T) {
	planning := captureConfigPlanning{Modules: []*modules.Module{{ID: "apps.example"}}}
	reason := func(codes ...string) string {
		result := &bundle.CaptureBundleResult{ConfigCaptures: []manifest.ConfigCapture{{ModuleID: "apps.example"}}}
		for _, code := range codes {
			result.Diagnostics = append(result.Diagnostics, bundle.CaptureBundleDiagnostic{CaptureID: code, ModuleID: "apps.example", Code: code})
		}
		entries, _, _, _, _ := buildCaptureModuleResults(planning, result, nil)
		if entries[0].Status != "captured" {
			t.Fatalf("status = %q", entries[0].Status)
		}
		return entries[0].Reason
	}
	if got := reason(bundle.CaptureBundleDiagnosticEmpty, CapturePlanningUnknownGeneration, bundle.ConfigCaptureIO); got != bundle.CaptureReasonNotReadable {
		t.Errorf("reason = %q, want the loss that the person can act on", got)
	}
	// A set that is not on this computer was not lost.
	if got := reason(bundle.CaptureBundleDiagnosticEmpty); got != "" {
		t.Errorf("reason = %q for a set that this computer does not have", got)
	}
}

func TestCaptureRestoreLeavesOutAFolderWithoutSettings(t *testing.T) {
	home := emptyHome(t)
	mod := savedModule(t, home, "apps.example", []string{"scripts/sub/run.lua", "plugins/draft.txt"})
	mod.Capture.Files = nil
	for _, name := range []string{"scripts", "plugins"} {
		mod.Capture.Files = append(mod.Capture.Files, modules.CaptureFile{
			Source: filepath.Join(home, "example", name), Dest: "apps/example/" + name, IncludeGlobs: []string{"*.lua"},
		})
		mod.Restore = append(mod.Restore, modules.RestoreDef{
			Type: "copy", Source: "./payload/apps/example/" + name, Target: "~/example/" + name,
		})
	}
	entries, save := captureModules(t, CaptureFlags{}, mod)
	got := entries[mod.ID]
	wantEntry(t, got, "captured", "")
	if !slices.Equal(got.Paths, []string{"configs/example/scripts"}) {
		t.Errorf("captured paths = %v", got.Paths)
	}

	clean := emptyHome(t)
	if _, err := RunRestore(RestoreFlags{Manifest: save.OutputPath, EnableRestore: true}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(clean, "example", "scripts", "sub", "run.lua")
	if data, err := os.ReadFile(file); err != nil || string(data) != "scripts/sub/run.lua" {
		t.Errorf("restored file = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(clean, "example", "plugins")); !os.IsNotExist(err) {
		t.Errorf("the empty folder was restored or could not be checked: %v", err)
	}
	mf, err := manifest.LoadManifestOrBundle(save.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(mf.Restore) != 1 || mf.Restore[0].Source != "./configs/example/scripts" {
		t.Errorf("restore entries = %+v", mf.Restore)
	}
}
