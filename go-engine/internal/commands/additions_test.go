// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// addedWorld is an invented Mac with VS Code and uv, and the public shop of uv.
type addedWorld struct {
	t    *testing.T
	host additions.Host
	// shop has the tools as name/version.
	shop map[string]bool
	// extensions is the list of the editor, and packs what an extension brings and takes along.
	extensions map[string]string
	packs      map[string][]string
	// missing are names that the shop does not have, and broken names with which the program fails. kept are
	// names that the program does not remove.
	missing, broken, kept map[string]bool
	// fromFile are extensions that came from a file and not from the shop.
	fromFile map[string]bool
	// before runs before each command.
	before func(name string)
	log    []string
	asked  sync.Mutex // the shop hears several questions at once
}

func newAddedWorld(t *testing.T) *addedWorld {
	t.Helper()
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &addedWorld{t: t, shop: map[string]bool{}, extensions: map[string]string{}, packs: map[string][]string{},
		missing: map[string]bool{}, broken: map[string]bool{}, kept: map[string]bool{}}
	w.host = additions.Host{GOOS: "darwin", Home: filepath.Join(root, "home"), Root: filepath.Join(root, "system"), State: filepath.Join(root, "state"),
		Getenv: func(string) string { return "" }, Environ: func() []string { return nil }, Run: w.run}
	w.put("", w.host.Root, "opt", "homebrew", "bin", "code")
	w.put("", w.host.Root, "opt", "homebrew", "bin", "uv")
	oldHost, oldShops := additionsHostFn, additionsShopsFn
	additionsHostFn = func() additions.Host { return w.host }
	additionsShopsFn = func() additions.Shops {
		return additions.Shops{Client: &http.Client{Transport: w}, NPM: "https://npm.invalid", PyPI: "https://pypi.invalid"}
	}
	oldCatalog := loadPlacementCatalogFn
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return addedCatalog(), nil }
	t.Cleanup(func() { additionsHostFn, additionsShopsFn, loadPlacementCatalogFn = oldHost, oldShops, oldCatalog })
	return w
}

func (w *addedWorld) put(text string, names ...string) {
	w.t.Helper()
	place := filepath.Join(names...)
	if err := errors.Join(os.MkdirAll(filepath.Dir(place), 0o755), os.WriteFile(place, []byte(text), 0o755)); err != nil {
		w.t.Fatal(err)
	}
}

// RoundTrip is the shop.
func (w *addedWorld) RoundTrip(r *http.Request) (*http.Response, error) {
	code := http.StatusNotFound
	if name, ok := strings.CutPrefix(r.URL.Path, "/pypi/"); ok && w.shop[strings.TrimSuffix(name, "/json")] {
		code = http.StatusOK
	}
	w.asked.Lock()
	w.log = append(w.log, "ask "+r.URL.Path)
	w.asked.Unlock()
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}, Request: r}, nil
}

func (w *addedWorld) writeList() {
	var entries []string
	for name, version := range w.extensions {
		source := "gallery"
		if w.fromFile[name] {
			source = "vsix"
		}
		entries = append(entries, fmt.Sprintf(`{"identifier":{"id":%q},"version":%q,"metadata":{"source":%q}}`, name, version, source))
	}
	slices.Sort(entries)
	w.put("["+strings.Join(entries, ",")+"]", w.host.Home, ".vscode", "extensions", "extensions.json")
}

func (w *addedWorld) has(name, version string) {
	w.extensions[name] = version
	w.writeList()
}

func (w *addedWorld) toolFolder(name string) string {
	return filepath.Join(w.host.Home, ".local", "share", "uv", "tools", name)
}

func (w *addedWorld) hasTool(name, version string) {
	_ = os.RemoveAll(w.toolFolder(name))
	w.put(fmt.Sprintf("[tool]\nrequirements = [{ name = %q }]\n", name), w.toolFolder(name), "uv-receipt.toml")
	w.put("", w.toolFolder(name), "lib", "python3.12", "site-packages", name+"-"+version+".dist-info", "METADATA")
}

func (w *addedWorld) pipxFolder() string { return filepath.Join(w.host.Home, ".local", "pipx") }

// hasPipxTool puts pipx and a tool of it there.
func (w *addedWorld) hasPipxTool(name, version string) {
	w.put("", w.host.Root, "opt", "homebrew", "bin", "pipx")
	w.put(fmt.Sprintf(`{"main_package":{"package":%q,"package_or_url":%q,"package_version":%q,"pip_args":[],"suffix":""},"injected_packages":{},"pipx_metadata_version":"0.5"}`, name, name, version),
		w.pipxFolder(), "venvs", name, "pipx_metadata.json")
}

func (w *addedWorld) toolIsThere(name string) bool {
	_, err := os.Stat(w.toolFolder(name))
	return err == nil
}

// run is VS Code and uv.
func (w *addedWorld) run(_ context.Context, c additions.Command) (string, int, error) {
	name := c.Args[len(c.Args)-1]
	install := slices.Contains(c.Args, "install") || slices.Contains(c.Args, "--install-extension")
	word := "remove "
	if install {
		word = "install "
	}
	w.log = append(w.log, word+name)
	if w.before != nil {
		w.before(name)
	}
	switch {
	case w.broken[name]:
		return "failed at https://someone:s3cret@example.com/x", 1, nil
	case w.kept[name] && !install:
		return "", 0, nil
	case w.missing[name]:
		return "Extension '" + name + "' not found.", 1, nil
	}
	if filepath.Base(c.Path) == "pipx" {
		_ = os.RemoveAll(filepath.Join(w.pipxFolder(), "venvs", name))
		return "", 0, nil
	}
	if filepath.Base(c.Path) == "uv" {
		if install {
			w.hasTool(name, "9.0.0")
		} else {
			_ = os.RemoveAll(w.toolFolder(name))
		}
		return "", 0, nil
	}
	for _, one := range append([]string{name}, w.packs[name]...) {
		if !install {
			delete(w.extensions, one)
		} else if w.extensions[one] == "" {
			w.extensions[one] = "9.0.0"
		}
	}
	w.writeList()
	return "", 0, nil
}

func addedCatalog() map[string]*modules.Module {
	return map[string]*modules.Module{
		"apps.vscode": {ID: "apps.vscode", DisplayName: "Visual Studio Code", Additions: additions.VSCode, Matches: modules.MatchCriteria{Winget: []string{"Microsoft.VisualStudioCode"}}},
		"apps.uv":     {ID: "apps.uv", DisplayName: "uv", Additions: additions.UV, Matches: modules.MatchCriteria{Winget: []string{"astral-sh.uv"}}},
	}
}

// addedSave has both apps, one extension and two tools.
const addedSave = `{"version": 1, "name": "example",
  "apps": [
    {"id": "code", "refs": {"windows": "Microsoft.VisualStudioCode"}},
    {"id": "uv", "refs": {"windows": "astral-sh.uv"}}
  ],
  "additions": [
    {"kind": "vscode", "name": "example.linter", "version": "1.0.0", "source": "shop"},
    {"kind": "uv", "name": "example-tool", "version": "1.0.0", "source": "unknown"},
    {"kind": "uv", "name": "private-tool", "version": "1.0.0", "source": "unknown"},
    {"kind": "uv", "name": "fetched-tool", "source": "other"}
  ]}`

func saveFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "save.jsonc")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func bothAppsThere() *mockDriver {
	return &mockDriver{installed: map[string]bool{"Microsoft.VisualStudioCode": true, "astral-sh.uv": true}}
}

func applyAdded(t *testing.T, flags ApplyFlags) (*ApplyResult, *envelope.Error) {
	t.Helper()
	var result *ApplyResult
	var failure *envelope.Error
	withMockCatalog(addedCatalog(), nil, func() {
		withMockDriver(bothAppsThere(), func() {
			var data interface{}
			data, failure = RunApply(flags)
			result, _ = data.(*ApplyResult)
		})
	})
	return result, failure
}

func wantAdded(t *testing.T, rows []AdditionRow, want ...string) {
	t.Helper()
	var got []string
	for _, row := range rows {
		got = append(got, strings.TrimSpace(row.Kind+":"+row.Name+" "+row.Status+" "+row.Reason))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rows\n got %q\nwant %q", got, want)
	}
}

func wantWarnings(t *testing.T, warnings []CommandWarning, want ...string) {
	t.Helper()
	var got []string
	for _, one := range warnings {
		if strings.HasPrefix(one.Code, "additions_") {
			got = append(got, one.Code)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("warnings = %v, want %v", got, want)
	}
}

func TestParseInstallAdded(t *testing.T) {
	list := []manifest.Addition{{Kind: "npm", Name: "@example/tool"}, {Kind: "uv", Name: "my-tool"}}
	for value, want := range map[string]string{
		"all":                           "all",
		" ALL ":                         "all",
		"npm:@example/tool":             "npm:@example/tool",
		"uv:My_Tool, npm:@example/tool": "npm:@example/tool uv:my-tool",
		"npm:other":                     "error",
		"my-tool":                       "error",
		"npm:@example/tool,uv:other":    "error",
		" , ":                           "error",
		"all,npm:@example/tool":         "error",
	} {
		asked, failure := parseInstallAdded(value, list)
		var got []string
		for _, one := range list {
			if asked.has(one) {
				got = append(got, additions.Key(one))
			}
		}
		text := strings.Join(got, " ")
		switch {
		case failure != nil:
			text = "error"
			if failure.Code != envelope.ErrManifestValidationError {
				t.Errorf("%q: code %s", value, failure.Code)
			}
		case asked.all:
			text = "all"
		}
		if text != want {
			t.Errorf("%q gives %q, want %q", value, text, want)
		}
	}
	if asked, failure := parseInstallAdded("", list); asked.given || failure != nil {
		t.Error("without the option nothing is asked for")
	}
}

func TestPlanOfAdditions(t *testing.T) {
	w := newAddedWorld(t)
	w.shop["example-tool/1.0.0"] = true
	w.has("example.other", "1.0.0")
	save := saveFile(t, addedSave)
	withMockCatalog(addedCatalog(), nil, func() {
		withMockDriver(bothAppsThere(), func() {
			data, failure := RunPlan(PlanFlags{Manifest: save})
			if failure != nil {
				t.Fatal(failure)
			}
			p := data.(*PlanResult)
			wantAdded(t, p.Additions, "vscode:example.linter can_install", "uv:example-tool can_install shop_not_asked",
				"uv:private-tool can_install shop_not_asked", "uv:fetched-tool by_hand other_source")
			wantWarnings(t, p.Warnings, WarningAdditionsPrograms)
			text := strings.ReplaceAll(p.String(), `"`, "") + "\n"
			for _, want := range []string{"--install-added vscode:example.linter\n", "--install-added uv:example-tool,uv:private-tool\n", "only when you install it"} {
				if !strings.Contains(text, want) {
					t.Errorf("the text does not have %q:\n%s", want, text)
				}
			}
		})
	})
	if len(w.log) != 0 {
		t.Errorf("a plan started a program, or asked a shop before the person took a tool: %v", w.log)
	}
}

// Nobody took a tool yet, so its name stays here.
func TestPreviewWithoutTheOptionAsksNobody(t *testing.T) {
	w := newAddedWorld(t)
	r, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, addedSave), DryRun: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter can_install", "uv:example-tool can_install shop_not_asked",
		"uv:private-tool can_install shop_not_asked", "uv:fetched-tool by_hand other_source")
	wantWarnings(t, r.Warnings, WarningAdditionsPrograms)
	if len(w.log) != 0 {
		t.Errorf("log = %v", w.log)
	}
}

func TestPreviewOfAllAsksAboutEachUnknownTool(t *testing.T) {
	w := newAddedWorld(t)
	w.shop["example-tool/1.0.0"] = true
	r, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, addedSave), DryRun: true, InstallAdded: "all"})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter can_install", "uv:example-tool can_install",
		"uv:private-tool by_hand not_confirmed", "uv:fetched-tool by_hand other_source")
	wantWarnings(t, r.Warnings, WarningAdditionsShopAsked, WarningAdditionsPrograms)
	if !sameSet(w.log, []string{"ask /pypi/example-tool/1.0.0/json", "ask /pypi/private-tool/1.0.0/json"}) {
		t.Errorf("log = %v", w.log)
	}
}

func TestPlanOfAdditionsForAnotherComputerAsksNobody(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0") // what is on this computer says nothing about another one
	setup := additionSetup{preview: true, newComputer: "linux", catalog: addedCatalog(),
		list:    []manifest.Addition{{Kind: "vscode", Name: "example.linter", Source: "shop"}, {Kind: "uv", Name: "example-tool", Version: "1.0.0", Source: "unknown"}},
		rows:    map[string][]string{"apps.vscode": {"code"}, "apps.uv": {"uv"}},
		actions: []ApplyAction{{ID: "code", Status: "to_install"}, {ID: "uv", Status: "to_install"}}}
	rows, _, _ := setup.look(w.host)
	wantAdded(t, rows, "vscode:example.linter can_install", "uv:example-tool can_install shop_not_asked")
	if rows[0].AfterApp != "code" || len(w.log) != 0 {
		t.Errorf("after %q, log %v", rows[0].AfterApp, w.log)
	}
}

// The program of an addition is not there. What the run does with its app decides.
func TestAdditionWithoutItsProgram(t *testing.T) {
	w := newAddedWorld(t)
	w.host.Root = filepath.Join(w.host.Root, "empty")
	linter := []manifest.Addition{{Kind: "vscode", Name: "example.linter", Source: "shop"}}
	for _, test := range []struct {
		name    string
		preview bool
		rows    []string
		action  ApplyAction
		want    string
	}{
		{"a preview of a run that installs the app", true, []string{"code"}, ApplyAction{ID: "code", Status: "to_install"}, "can_install"},
		{"the app failed", false, []string{"code"}, ApplyAction{ID: "code", Status: "failed"}, "waiting_for_app"},
		{"the person installs the app", true, []string{"code"}, ApplyAction{ID: "code", Status: "to_install", Reason: "manual_required"}, "waiting_for_app"},
		{"the selection leaves the app out", false, []string{"code"}, ApplyAction{ID: "other", Status: "present"}, "waiting_for_app"},
		{"the save has no such app", false, nil, ApplyAction{ID: "other", Status: "present"}, "by_hand no_tool"},
		{"the app is there in another form", false, []string{"code"}, ApplyAction{ID: "code", Status: "present"}, "by_hand no_tool"},
	} {
		t.Run(test.name, func(t *testing.T) {
			setup := additionSetup{preview: test.preview, list: linter, catalog: addedCatalog(), asked: askedAdditions{given: true, all: true},
				rows: map[string][]string{"apps.vscode": test.rows}, actions: []ApplyAction{test.action}}
			rows, _, _ := setup.look(w.host)
			wantAdded(t, rows, "vscode:example.linter "+test.want)
		})
	}
}

func TestAdditionsThatNobodyCanInstall(t *testing.T) {
	w := newAddedWorld(t)
	setup := additionSetup{preview: true, catalog: addedCatalog(), asked: askedAdditions{given: true, all: true}, list: []manifest.Addition{
		{Kind: "future", Name: "thing", Source: "shop"},
		{Kind: "vscode", Name: "--install-extension", Source: "shop"},
		{Kind: "cargo", Name: "example-tool", Source: "shop"},
		{Kind: "cargo", Name: "fetched-tool", Source: "other"},
		{Kind: "uv", Name: "no-version", Source: "unknown"},
		{Kind: "vscode", Name: "example.silent", Version: "1.0.0", Source: "unknown"},
		{Kind: "uv", Name: "later-source", Version: "1.0.0", Source: "future"},
		{Kind: "uv", Name: "says-shop", Version: "1.0.0", Source: "shop"},
	}}
	rows, _, warnings := setup.look(w.host)
	wantAdded(t, rows, "future:thing by_hand unknown_kind", "vscode:--install-extension refused invalid_name",
		"cargo:example-tool by_hand not_installed_by_endstate", "cargo:fetched-tool by_hand other_source",
		"vscode:example.silent by_hand unknown_source", "uv:later-source by_hand unknown_source",
		"uv:no-version by_hand no_version", "uv:says-shop by_hand not_confirmed")
	if rows[2].Command != "cargo install example-tool" || rows[1].Command+rows[3].Command+rows[4].Command+rows[5].Command+rows[5].Shop != "" {
		t.Errorf("commands: %+v", rows)
	}
	wantWarnings(t, warnings, WarningAdditionsShopAsked)
	if !slices.Equal(w.log, []string{"ask /pypi/says-shop/1.0.0/json"}) {
		t.Errorf("the shop heard of more than one name: %v", w.log)
	}
}

func TestApplyInstallsOnlyWhatWasAskedFor(t *testing.T) {
	w := newAddedWorld(t)
	w.shop["example-tool/1.0.0"] = true
	save := saveFile(t, addedSave)

	r, failure := applyAdded(t, ApplyFlags{Manifest: save})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter not_asked", "uv:example-tool not_asked", "uv:private-tool not_asked", "uv:fetched-tool not_asked")
	if len(w.log) != 0 || r.Outcome != "complete" {
		t.Errorf("outcome %s, log %v", r.Outcome, w.log)
	}

	if _, failure = applyAdded(t, ApplyFlags{Manifest: save, InstallAdded: "vscode:example.linter,vscode:unknown.one"}); failure == nil || failure.Code != envelope.ErrManifestValidationError || len(w.log) != 0 {
		t.Errorf("an unknown name: %v, log %v", failure, w.log)
	}

	lines := captureEvents(t)
	r, failure = applyAdded(t, ApplyFlags{Manifest: save, InstallAdded: "all", Events: "jsonl"})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter installed", "uv:example-tool installed",
		"uv:private-tool by_hand not_confirmed", "uv:fetched-tool by_hand other_source")
	if r.Outcome != "complete" {
		t.Errorf("outcome %s: what nobody can install is no gap with all", r.Outcome)
	}
	wantWarnings(t, r.Warnings)
	for _, row := range r.Additions {
		if row.Status == additionInstalled && (row.Version != "9.0.0" || row.Place == "") {
			t.Errorf("the row does not say what is there now: %+v", row)
		}
	}
	var seen []string
	for phase := ""; len(lines) > 0; {
		event := <-lines
		if event["event"] == "phase" {
			phase, _ = event["phase"].(string)
		}
		if phase == additionsPhase && event["event"] == "item" {
			seen = append(seen, fmt.Sprint(event["id"], " ", event["driver"], " ", event["status"]))
		}
	}
	if want := []string{"vscode:example.linter vscode installing", "vscode:example.linter vscode installed", "uv:example-tool uv installing", "uv:example-tool uv installed"}; !sameSet(seen, want) {
		t.Errorf("events = %q", seen)
	}

	history, err := provision.List()
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(history, func(g *provision.Generation) bool { return g.Backend == additionsBackend })
	if at < 0 || history[at].RunID != r.StateRunID || !sameSet(history[at].AddedRefs, []string{"vscode:example.linter", "uv:example-tool"}) {
		t.Errorf("history = %+v", history)
	}

	r, _ = applyAdded(t, ApplyFlags{Manifest: save, InstallAdded: "vscode:example.linter,uv:private-tool"})
	wantAdded(t, r.Additions, "vscode:example.linter present", "uv:example-tool present", "uv:private-tool by_hand not_confirmed", "uv:fetched-tool not_asked")
	if r.Outcome != "partial" {
		t.Errorf("outcome %s: the person named one that did not come", r.Outcome)
	}
}

func TestOneFailedAdditionStopsNoOther(t *testing.T) {
	w := newAddedWorld(t)
	w.broken["example.first"], w.missing["example.gone"] = true, true
	w.packs["example.pack"] = []string{"example.member"}
	w.has("example.here", "1.0.0")
	save := saveFile(t, `{"version": 1, "name": "example", "apps": [{"id": "code", "refs": {"windows": "Microsoft.VisualStudioCode"}}], "additions": [
	  {"kind": "vscode", "name": "example.first", "source": "shop"}, {"kind": "vscode", "name": "example.gone", "source": "shop"},
	  {"kind": "vscode", "name": "example.here", "source": "shop"}, {"kind": "vscode", "name": "example.pack", "source": "shop"}]}`)
	r, failure := applyAdded(t, ApplyFlags{Manifest: save, InstallAdded: "all"})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.first failed tool_failed", "vscode:example.gone not_in_shop", "vscode:example.here present", "vscode:example.pack installed")
	if r.Outcome != "partial" {
		t.Errorf("outcome = %s", r.Outcome)
	}
	if strings.Contains(fmt.Sprintf("%+v %+v", r.Additions, r.Warnings), "s3cret") || strings.Contains(r.String(), "s3cret") {
		t.Error("the answer has what the program wrote")
	}
	history, _ := provision.List()
	at := slices.IndexFunc(history, func(g *provision.Generation) bool { return g.Backend == additionsBackend })
	if at < 0 || !sameSet(history[at].AddedRefs, []string{"vscode:example.pack", "vscode:example.member"}) {
		t.Errorf("the record has to have the members of the pack and nothing that failed: %+v", history)
	}
}

// The history names an addition before its program starts, so an undo knows it also when the run ends there.
func TestAdditionIsWrittenDownFirst(t *testing.T) {
	w := newAddedWorld(t)
	known := false
	w.before = func(name string) {
		history, _ := provision.List()
		known = slices.ContainsFunc(history, func(g *provision.Generation) bool { return slices.Contains(g.AddedRefs, "vscode:"+name) })
	}
	w.broken["example.linter"] = true
	if _, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, addedSave), InstallAdded: "vscode:example.linter"}); failure != nil {
		t.Fatal(failure)
	}
	if !known {
		t.Error("the program started before the history knew it")
	}
	if history, _ := provision.List(); slices.ContainsFunc(history, func(g *provision.Generation) bool { return g.Backend == additionsBackend }) {
		t.Error("nothing was added, and the history has a record of it")
	}
}

func TestPreviewInstallsNothing(t *testing.T) {
	w := newAddedWorld(t)
	w.shop["example-tool/1.0.0"] = true
	r, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, addedSave), DryRun: true, InstallAdded: "uv:example-tool"})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter not_asked", "uv:example-tool can_install", "uv:private-tool not_asked", "uv:fetched-tool not_asked")
	if w.toolIsThere("example-tool") || !slices.Equal(w.log, []string{"ask /pypi/example-tool/1.0.0/json"}) {
		t.Errorf("log = %v", w.log)
	}
}

func TestAllWithOnlyTakesWhatBelongsToTheChosenApps(t *testing.T) {
	w := newAddedWorld(t)
	w.shop["example-tool/1.0.0"] = true
	r, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, addedSave), Only: "uv", InstallAdded: "all"})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter not_asked", "uv:example-tool installed", "uv:private-tool by_hand not_confirmed", "uv:fetched-tool by_hand other_source")
}

// A save of an earlier engine has the list of the editor among its settings.
func TestAnOlderSaveNamesItsExtensions(t *testing.T) {
	newAddedWorld(t)
	save := saveFile(t, `{"version": 1, "name": "example", "apps": [{"id": "code", "refs": {"windows": "Microsoft.VisualStudioCode"}}]}`)
	list := filepath.Join(filepath.Dir(save), "configs", "vscode", "extensions.json")
	if err := errors.Join(os.MkdirAll(filepath.Dir(list), 0o755), os.WriteFile(list, []byte(`[{"identifier":{"id":"example.linter"},"version":"1.0.0","metadata":{"source":"gallery"}}]`), 0o644)); err != nil {
		t.Fatal(err)
	}
	r, failure := applyAdded(t, ApplyFlags{Manifest: save, DryRun: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantAdded(t, r.Additions, "vscode:example.linter can_install")

	if err := os.WriteFile(list, []byte("damaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, failure = applyAdded(t, ApplyFlags{Manifest: save, DryRun: true})
	if failure != nil || len(r.Additions) != 0 {
		t.Fatalf("a damaged list: %v %v", failure, r.Additions)
	}
	wantWarnings(t, r.Warnings, WarningAdditionsUnread)
}

func TestTextOfAdditions(t *testing.T) {
	r := &ApplyResult{DryRun: true, Additions: []AdditionRow{
		{Addition: manifest.Addition{Kind: "vscode", Name: "example.linter", Version: "1.0.0"}, Status: additionCanInstall},
		{Addition: manifest.Addition{Kind: "cargo", Name: "example-tool"}, Status: additionByHand, Message: "Install it yourself.", Command: "cargo install example-tool"},
		{Addition: manifest.Addition{Kind: "uv", Name: "here"}, Status: additionPresent},
	}}
	text := r.String()
	for _, want := range []string{"vscode:example.linter", "cargo:example-tool", "cargo install example-tool", "uv:here"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text does not have %q:\n%s", want, text)
		}
	}
}
