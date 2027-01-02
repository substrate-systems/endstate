// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
	"github.com/Artexis10/endstate/go-engine/internal/verifier"
)

// throughLink gives a path that leads to file through a link whose text is a network path.
// The path itself names no share.
func throughLink(t *testing.T, file string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a link to a share needs a share here")
	}
	near := filepath.Join(t.TempDir(), "near")
	if err := os.Symlink("/"+filepath.Dir(file), near); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(near, filepath.Base(file))
}

// manualToolOnShare returns a manifest whose manual app names an existing file in
// the form of a network path. A lookup would find the file outside Windows, which
// has no such name for a local file; there the path has no server.
func manualToolOnShare(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := "/" + file
	if runtime.GOOS == "windows" {
		path = `\\server.invalid\share\tool.exe`
	}
	return `{"version": 1, "name": "demo", "apps": [
  {"id": "tool", "manual": {"verifyPath": ` + strconv.Quote(path) + `, "instructions": "Install it"}}
]}`
}

func TestRunPlan_LeavesANetworkVerifyPathUnchecked(t *testing.T) {
	withMockDriver(&mockDriver{}, func() {
		plan := planForRows(t, manualToolOnShare(t))
		if len(plan.Actions) != 1 {
			t.Fatalf("actions = %+v, want one", plan.Actions)
		}
		got := plan.Actions[0]
		if got.CurrentStatus != driver.StatusSkipped || got.PlannedAction != "skip" || got.Reason != restore.ReasonNetworkPathNotChecked {
			t.Errorf("action = %+v, want skipped, skip, %s", got, restore.ReasonNetworkPathNotChecked)
		}
		if plan.Plan.Skipped != 1 || plan.Plan.ToInstall != 0 || plan.Plan.AlreadyPresent != 0 {
			t.Errorf("summary = %+v, want one skipped app", plan.Plan)
		}
	})
}

// With --target a plan looks at no path, so one on a network share is like any other
// there: the person installs the app.
func TestRunPlan_ATargetAsksForNoVerifyPath(t *testing.T) {
	writeTargetCatalogue(t)
	path := writeTempManifest(t, manualToolOnShare(t))
	for _, goos := range modules.PlatformOSes() {
		newComputer(t, goos)
		if a := runTargetPlan(t, PlanFlags{Manifest: path}).row("tool"); a.Driver != "manual" || a.PlannedAction != "skip" || a.Reason != restore.ReasonNetworkPathNotChecked {
			t.Errorf("plan on %s: %+v, want a skip with %s", goos, a, restore.ReasonNetworkPathNotChecked)
		}
		for _, target := range modules.PlatformOSes() {
			plan := runTargetPlan(t, PlanFlags{Manifest: path, Target: target})
			if a := plan.row("tool"); a.Driver != "manual" || a.CurrentStatus != "missing" || a.PlannedAction != "install" || a.Reason != "" {
				t.Errorf("plan --target %s on %s: %+v, want an install by hand", target, goos, a)
			}
			if plan.Plan.ToInstall != 1 || plan.Plan.Skipped != 0 {
				t.Errorf("plan --target %s on %s: summary %+v, want one install", target, goos, plan.Plan)
			}
		}
	}
}

func TestRunApply_PreviewLeavesANetworkVerifyPathUnchecked(t *testing.T) {
	path := writeTempManifest(t, manualToolOnShare(t))
	mf, envErr := loadManifest(path)
	if envErr != nil {
		t.Fatalf("loadManifest: %+v", envErr)
	}
	flags := ApplyFlags{Manifest: path, DryRun: true}
	for name, preview := range map[string]func() (interface{}, *envelope.Error){
		"driver lanes": func() (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() { raw, envErr = RunApply(flags) })
			return raw, envErr
		},
		"realizer lane": func() (interface{}, *envelope.Error) {
			return runApplyRealizer(flags, mf, &fakeRealizer{}, noopEmitter(), "preview", nil, nil, nil, nil, nil)
		},
		"without a realizer": func() (interface{}, *envelope.Error) {
			return runApplyBrewOnly(flags, mf, mf.Apps, nil, nil, noopEmitter(), "preview", nil, nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw, envErr := preview()
			if envErr != nil {
				t.Fatalf("apply: %+v", envErr)
			}
			result := raw.(*ApplyResult)
			if len(result.Actions) != 1 {
				t.Fatalf("actions = %+v, want one", result.Actions)
			}
			got := result.Actions[0]
			if got.Status != driver.StatusSkipped || got.Reason != restore.ReasonNetworkPathNotChecked || got.Manual == nil {
				t.Errorf("action = %+v, want skipped with %s and the manual steps", got, restore.ReasonNetworkPathNotChecked)
			}
			if result.Summary.Skipped != 1 {
				t.Errorf("summary = %+v, want one skipped app", result.Summary)
			}
		})
	}
}

// A preview opens nothing that lies on another computer, however the place is written. The
// run looks. Behind a link that leads nowhere there is no app, for both.
func TestAPreviewLooksBehindNoLinkToAShare(t *testing.T) {
	tool, dir := filepath.Join(t.TempDir(), "tool"), t.TempDir()
	if err := os.WriteFile(tool, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	linked, round := throughLink(t, tool), filepath.Join(dir, "round")
	if err := os.Symlink("round", round); err != nil {
		t.Fatal(err)
	}
	quoted, near := strconv.Quote(linked), filepath.Dir(linked)
	path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [
  {"id": "tool", "manual": {"verifyPath": `+quoted+`}},
  {"id": "round", "manual": {"verifyPath": `+strconv.Quote(round)+`}}
], "verify": [
  {"type": "file-exists", "path": `+quoted+`},
  {"type": "command-exists", "command": `+strconv.Quote(filepath.Dir(near)+"/../"+filepath.Base(filepath.Dir(near))+"/near/tool")+`}
]}`)
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunPlan(PlanFlags{Manifest: path})
		if envErr != nil {
			t.Fatal(envErr)
		}
		plan := raw.(*PlanResult)
		if a := plan.Actions; len(a) != 2 || a[0].Reason != restore.ReasonNetworkPathNotChecked || a[0].CurrentStatus != driver.StatusSkipped ||
			a[1].Reason != "manual" && a[1].CurrentStatus != "missing" {
			t.Errorf("plan: %+v, want the first app not checked and the second one missing", a)
		}
		if len(plan.NetworkPaths) != 2 || plan.NetworkPaths[0] != linked {
			t.Errorf("networkPaths = %q, want both checks", plan.NetworkPaths)
		}
		for _, dryRun := range []bool{true, false} {
			raw, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: dryRun})
			if envErr != nil {
				t.Fatal(envErr)
			}
			status, reason := driver.StatusPresent, driver.ReasonAlreadyInstalled
			if dryRun {
				status, reason = driver.StatusSkipped, restore.ReasonNetworkPathNotChecked
			}
			if a := raw.(*ApplyResult).Actions; len(a) != 2 || a[0].Status != status || a[0].Reason != reason || a[1].Reason != "manual_required" {
				t.Errorf("apply, dry run %v: %+v, want %s with %s and an app to install by hand", dryRun, a, status, reason)
			}
		}
		for noRestore, want := range map[bool]VerifySummary{true: {Skipped: 2}, false: {Pass: 2}} {
			raw, envErr := RunVerify(VerifyFlags{Manifest: path, NoRestore: noRestore})
			if envErr != nil {
				t.Fatal(envErr)
			}
			var got VerifySummary
			for _, item := range raw.(*VerifyResult).Results {
				if item.Type != "file-exists" && item.Type != "command-exists" {
					continue
				}
				switch item.Status {
				case "pass":
					got.Pass++
				case "fail":
					got.Fail++
				default:
					got.Skipped++
				}
			}
			if got != want {
				t.Errorf("verify, no restore %v: checks %+v, want %+v", noRestore, got, want)
			}
		}
	})
}

// Windows starts tool.exe for the command tool, so the check looks for that file as well.
func TestVerifySharePathTriesTheEndingsOfACommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("//files.example/setups/tool.exe", filepath.Join(dir, "tool.exe")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink("//files.example/apps", filepath.Join(dir, "apps")); err != nil {
		t.Fatal(err)
	}
	versions := filepath.Join(dir, "apps", "Studio *", "studio.exe")
	t.Setenv("PATHEXT", ".COM;.exe")
	tool, loop := filepath.Join(dir, "tool"), filepath.Join(dir, "loop", "tool")
	if err := os.Symlink("loop", filepath.Join(dir, "loop")); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		entry manifest.VerifyEntry
		want  string
	}{
		{manifest.VerifyEntry{Type: "command-exists", Command: tool}, tool},
		{manifest.VerifyEntry{Type: "command-exists", Command: tool + ".exe"}, tool + ".exe"},
		{manifest.VerifyEntry{Type: "command-exists", Command: "tool"}, ""},
		{manifest.VerifyEntry{Type: "file-exists", Path: tool}, ""},
		{manifest.VerifyEntry{Type: "file-exists", Path: tool + ".exe"}, tool + ".exe"},
		{manifest.VerifyEntry{Type: "file-exists", Path: versions}, versions},
		{manifest.VerifyEntry{Type: "registry-key-exists", Path: tool + ".exe"}, ""},
		{manifest.VerifyEntry{Type: "file-exists", Path: loop}, loop},
	} {
		if got := verifySharePath(test.entry); got != test.want {
			t.Errorf("path of %+v = %q, want %q", test.entry, got, test.want)
		}
	}
}

// The files beside a setup that tell of it are read like its includes: not on another
// computer.
func TestNothingBesideASetupIsReadOnAShare(t *testing.T) {
	away, dir := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{"metadata.json": `{"capturedAt": "2026-01-01T00:00:00Z"}`, "work.meta.json": `{"displayName": "Away"}`} {
		if err := os.WriteFile(filepath.Join(away, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		share := "/" + filepath.Join(away, name)
		if runtime.GOOS == "windows" {
			share = `\\server.invalid\share\` + name
		}
		if err := os.Symlink(share, filepath.Join(dir, name)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	read := func(path string) ([]byte, error) {
		t.Errorf("%s was opened", path)
		return os.ReadFile(path)
	}
	if _, warnings := readProfileInspectMetadata(dir, read); len(warnings) != 1 || !strings.Contains(warnings[0].Message, "could not be read") {
		t.Errorf("warnings = %+v, want that the metadata could not be read", warnings)
	}
	if name := readMetaDisplayName(filepath.Join(dir, "work.jsonc")); name != "" {
		t.Errorf("display name = %q, want none", name)
	}
}

// The preview of an export and the check of one do not look on another computer either. Both
// say so, and a source that nobody looked at does not count as there.
func TestAnExportIsNotLookedUpOnAShare(t *testing.T) {
	away, dir := t.TempDir(), t.TempDir()
	putFile(t, filepath.Join(away, "there.json"), "{}")
	putFile(t, filepath.Join(dir, "export", "own.json"), "{}")
	share := "/" + filepath.Join(away, "there.json")
	if runtime.GOOS == "windows" {
		share = `\\server.invalid\share\there.json`
	}
	for _, name := range []string{"linked.json", "optional.json"} {
		if err := os.Symlink(share, filepath.Join(dir, "export", name)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	missing := strconv.Quote(strings.Replace(share, "there", "missing", 1))
	path := filepath.Join(dir, "demo.jsonc")
	putFile(t, path, `{"version": 1, "name": "demo", "apps": [], "restore": [
  {"type": "copy", "source": "./own.json", "target": `+missing+`},
  {"type": "copy", "source": "./linked.json", "target": `+missing+`},
  {"type": "copy", "source": "./optional.json", "target": `+missing+`, "optional": true}]}`)
	answers := func(run func() (any, *envelope.Error)) (data any, items []string) {
		t.Helper()
		var stream bytes.Buffer
		defer events.ActivateDefaultWriter(&stream)()
		data, err := run()
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range roundTripParseJSONL(t, stream.String()) {
			if event["event"] == "item" {
				items = append(items, fmt.Sprint(event["status"], " ", event["reason"]))
			}
		}
		return data, items
	}
	data, items := answers(func() (any, *envelope.Error) {
		return RunExport(ExportFlags{Manifest: path, DryRun: true, Events: "jsonl"})
	})
	// The links lead out of the export folder, so the run writes nothing through them.
	outside := "skipped " + reasonOutsideExport
	if want := []string{"would_export " + restore.ReasonNetworkPathNotChecked, outside, outside}; !slices.Equal(items, want) || data.(*ExportData).ExportCount != 1 {
		t.Errorf("the preview of an export says %q, %+v", items, data)
	}
	data, items = answers(func() (any, *envelope.Error) {
		return RunValidateExport(ValidateExportFlags{Manifest: path, Events: "jsonl"})
	})
	want := []string{"valid ", "fail " + restore.ReasonNetworkPathNotChecked, "fail " + restore.ReasonNetworkPathNotChecked}
	if got := data.(*ValidateExportData); !slices.Equal(items, want) || got.Valid || got.ValidCount != 1 || len(got.Errors) != 2 || len(got.Warnings) != 0 {
		t.Errorf("the check of an export says %q, %+v", items, data)
	}
}

// The run itself looks, so a manual app that is there counts as present.
func TestRunApply_ARunChecksANetworkVerifyPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a local file has no network name here")
	}
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunApply(ApplyFlags{Manifest: writeTempManifest(t, manualToolOnShare(t))})
		if envErr != nil {
			t.Fatalf("RunApply: %+v", envErr)
		}
		if got := raw.(*ApplyResult).Actions; len(got) != 1 || got[0].Status != driver.StatusPresent {
			t.Errorf("actions = %+v, want one present app", got)
		}
	})
}

// A restore preview lists an entry on a network share as planned and says that it
// did not check it.
func TestRunRestore_PreviewNamesAnUncheckedNetworkTarget(t *testing.T) {
	dir := t.TempDir()
	content := []byte(`{}`)
	for _, name := range []string{"a.json", "there.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	target := "/" + filepath.Join(dir, "there.json")
	if runtime.GOOS == "windows" {
		target = `\\server.invalid\share\there.json`
	}
	path := filepath.Join(dir, "demo.jsonc")
	text := `{"version": 1, "name": "demo", "apps": [], "restore": [
  {"type": "copy", "source": "./a.json", "target": ` + strconv.Quote(target) + `}
]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: true})
	if envErr != nil {
		t.Fatalf("RunRestore: %+v", envErr)
	}
	got := raw.(*RestoreData).Results
	if len(got) != 1 || got[0].Status != "restored" || got[0].Reason != restore.ReasonNetworkPathNotChecked {
		t.Errorf("results = %+v, want one restored with %s", got, restore.ReasonNetworkPathNotChecked)
	}
}

// checksOnShare returns a manifest with two checks of its own that name existing files in
// the form of a network path, as manualToolOnShare does, and those two paths.
func checksOnShare(t *testing.T) (text string, paths []string) {
	t.Helper()
	paths = []string{`\\server.invalid\share\settings.json`, `\\server.invalid\share\tool.exe`}
	if runtime.GOOS != "windows" {
		for i, name := range []string{"settings.json", "tool"} {
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, []byte("x"), 0o700); err != nil {
				t.Fatal(err)
			}
			paths[i] = "/" + file
		}
	}
	return `{"version": 1, "name": "demo", "apps": [], "verify": [
  {"type": "file-exists", "path": ` + strconv.Quote(paths[0]) + `},
  {"type": "command-exists", "command": ` + strconv.Quote(paths[1]) + `}
]}`, paths
}

// An entry of verify comes with the module of the catalogue that has the same check. Every
// other one is part of the setup's own part, on a network share or not: with --only or a
// filter it comes only when the filter names that part. A place on a share is always own.
func TestVerifyChecksWhatTheListsSelect(t *testing.T) {
	root, there := t.TempDir(), t.TempDir()
	place := func(name string) string { return filepath.ToSlash(filepath.Join(there, name)) }
	verify := func(names ...string) string {
		var entries []string
		for _, name := range names {
			entries = append(entries, `{"type":"file-exists","path":`+strconv.Quote(place(name))+`}`)
		}
		return strings.Join(entries, ",")
	}
	module := func(id, ref, body string) {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", `{"id":"apps.`+id+`","displayName":"`+ref+`","sensitivity":"none","matches":{"winget":["`+ref+`"]},`+body+`,
  "capture":{"files":[{"source":"x","dest":"s.json"}]}}`)
	}
	const onShare = `{"type":"file-exists","path":"//files.example/setups/a.json"}`
	// Another value is the same check: a capture writes what the computer has.
	value := func(data string) string {
		return `{"type":"registry-value-equals","path":"HKCU\\Software\\Example","valueName":"Size","valueType":"REG_DWORD","data":"` + data + `"}`
	}
	module("one", "Example.One", `"verify":[`+verify("one", "both")+`,`+value("1")+`,`+onShare+`]`)
	module("two", "Example.Two", `"verify":[`+verify("both")+`],"platforms":{"linux":{"class":"exact","equivalents":{"apt":["example-two"]},"verify":[`+verify("two")+`]}}`)
	t.Setenv("ENDSTATE_ROOT", root)
	onWindows(t)
	path := writeTempManifest(t, `{"version":1,"name":"demo","apps":[
  {"id":"one","refs":{"windows":"Example.One"}}, {"id":"two","refs":{"windows":"Example.Two"}}],
"verify":[`+verify("one")+`,`+value("2")+`,`+verify("both", "two", "own")+`,`+onShare+`,
  {"type":"command-exists","command":"//files.example/setups/tool"}]}`)

	var looked []string
	original := runVerifierFn
	t.Cleanup(func() { runVerifierFn = original })
	runVerifierFn = func(entries []manifest.VerifyEntry, _ *validationmode.Context) ([]verifier.VerifyResult, error) {
		results := make([]verifier.VerifyResult, len(entries))
		for i, entry := range entries {
			looked = append(looked, strings.TrimPrefix(entry.Path+entry.Command, filepath.ToSlash(there)+"/"))
			results[i] = verifier.VerifyResult{Type: entry.Type, Pass: true}
		}
		return results, nil
	}
	lanes := map[string]func(only, filter string) (interface{}, *envelope.Error){
		"driver lanes": func(only, filter string) (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() { raw, envErr = RunVerify(VerifyFlags{Manifest: path, Only: only, RestoreFilter: filter}) })
			return raw, envErr
		},
		"realizer lane": func(only, filter string) (raw interface{}, envErr *envelope.Error) {
			withRealizerAndBrew(&fakeRealizer{}, nil, func() { raw, envErr = RunVerify(VerifyFlags{Manifest: path, Only: only, RestoreFilter: filter}) })
			return raw, envErr
		},
		"rebuild": func(only, filter string) (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() {
				raw, envErr = RunRebuild(RebuildFlags{From: path, Confirm: true, Only: only, RestoreFilter: filter})
			})
			if envErr != nil {
				return nil, envErr
			}
			return raw.(*RebuildResult).Verify, nil
		},
	}
	own := []string{"own", "//files.example/setups/a.json", "//files.example/setups/tool"}
	for _, test := range []struct {
		only, filter string
		want         []string
	}{
		{"", "", append([]string{"one", `HKCU\Software\Example`, "both", "two"}, own...)},
		{"", "_manifest", own},
		{"", "apps.one", []string{"one", `HKCU\Software\Example`, "both"}},
		{"", "apps.two", []string{"both", "two"}},
		{"", "apps.one,apps.two,_manifest", append([]string{"one", `HKCU\Software\Example`, "both", "two"}, own...)},
		{"", "apps.other", nil},
		{"one", "", []string{"one", `HKCU\Software\Example`, "both"}},
		{"two", "", []string{"both", "two"}},
		{"one,two", "", []string{"one", `HKCU\Software\Example`, "both", "two"}},
		{"one", "apps.two", nil},
		{"one", "apps.one,apps.two,_manifest", append([]string{"one", `HKCU\Software\Example`, "both"}, own...)},
		{"one", "_manifest", own},
	} {
		for name, run := range lanes {
			looked = nil
			raw, envErr := run(test.only, test.filter)
			if envErr != nil {
				t.Fatalf("%s: --only %q --restore-filter %q: %+v", name, test.only, test.filter, envErr)
			}
			if !slices.Equal(looked, test.want) {
				t.Errorf("%s: --only %q --restore-filter %q checks %q, want %q", name, test.only, test.filter, looked, test.want)
			}
			var rows int
			for _, item := range raw.(*VerifyResult).Results {
				if item.Type != "app" {
					rows++
				}
			}
			if rows != len(test.want) {
				t.Errorf("%s: --only %q --restore-filter %q lists %d checks, want %d", name, test.only, test.filter, rows, len(test.want))
			}
		}
	}
}

// A run without a restore leaves the checks of paths on a network share out as well.
func TestRunVerify_NoRestoreLeavesChecksOnANetworkShareOut(t *testing.T) {
	text, _ := checksOnShare(t)
	manifestPath := writeTempManifest(t, text)
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunVerify(VerifyFlags{Manifest: manifestPath, NoRestore: true})
		if envErr != nil {
			t.Fatalf("verify: %+v", envErr)
		}
		if got := raw.(*VerifyResult).Summary; got.Skipped != 2 || got.Pass+got.Fail != 0 {
			t.Errorf("verify: summary = %+v, want two skipped checks", got)
		}
		raw, envErr = RunRebuild(RebuildFlags{From: manifestPath, NoRestore: true})
		if envErr != nil {
			t.Fatalf("rebuild: %+v", envErr)
		}
		if got := raw.(*RebuildResult).Verify.(*VerifyResult).Summary; got.Skipped != 2 || got.Pass+got.Fail != 0 {
			t.Errorf("rebuild: summary = %+v, want two skipped checks", got)
		}
	})
}

// A plan checks nothing of the verify part, and names each of its paths that a verify
// looks for on a network share.
func TestRunPlan_NamesTheChecksOnANetworkShare(t *testing.T) {
	text, paths := checksOnShare(t)
	withMockDriver(&mockDriver{}, func() {
		var got []CommandWarning
		plan := planForRows(t, text)
		if !slices.Equal(plan.NetworkPaths, paths) {
			t.Errorf("networkPaths = %q, want %q", plan.NetworkPaths, paths)
		}
		for _, warning := range plan.Warnings {
			if warning.Code == restore.ReasonNetworkPathNotChecked {
				got = append(got, warning)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0].Message, paths[0]) || !strings.Contains(got[0].Message, paths[1]) {
			t.Errorf("warnings = %+v, want one that names %v", got, paths)
		}
	})
}

// The check after a run contacts these places, so the preview of the run names them as plan
// does, whatever --only and a filter select. The run itself does not contact them.
func TestApplyPreviewNamesTheChecksOnANetworkShare(t *testing.T) {
	text, paths := checksOnShare(t)
	path := writeTempManifest(t, strings.Replace(text, `"apps": []`, `"apps": [{"id": "tool", "refs": {"windows": "Demo.Tool", "linux": "tool", "darwin": "tool"}}]`, 1))
	want := verifyShareWarning(paths)
	if len(want) != 1 {
		t.Fatalf("warnings of a plan = %+v, want one", want)
	}
	for name, run := range map[string]struct {
		flags ApplyFlags
		want  []CommandWarning
	}{
		"preview":               {ApplyFlags{DryRun: true}, want},
		"preview with settings": {ApplyFlags{DryRun: true, EnableRestore: true}, want},
		"preview with --only":   {ApplyFlags{DryRun: true, Only: "tool"}, want},
		"preview of every row":  {ApplyFlags{DryRun: true, Only: "tool", ShowLeftOut: true}, want},
		"run":                   {ApplyFlags{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			withMockDriver(&mockDriver{installed: map[string]bool{"Demo.Tool": true, "tool": true}}, func() {
				run.flags.Manifest = path
				raw, envErr := RunApply(run.flags)
				if envErr != nil {
					t.Fatal(envErr)
				}
				var got []CommandWarning
				for _, warning := range raw.(*ApplyResult).Warnings {
					if warning.Code == restore.ReasonNetworkPathNotChecked {
						got = append(got, warning)
					}
				}
				if !slices.EqualFunc(got, run.want, sameWarning) {
					t.Errorf("warnings = %+v, want %+v", got, run.want)
				}
				var named []string
				if run.flags.DryRun {
					named = paths
				}
				if got := raw.(*ApplyResult).NetworkPaths; !slices.Equal(got, named) {
					t.Errorf("networkPaths = %q, want %q", got, named)
				}
			})
		})
	}
}
