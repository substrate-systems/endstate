// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// seedAdditions writes the record of a run that added these, as kind:name@version.
func (w *addedWorld) seedAdditions(run string, list ...string) {
	w.t.Helper()
	g := &provision.Generation{Backend: additionsBackend, RunID: run, Items: []provision.ProvItem{}}
	for _, one := range list {
		id, version, _ := strings.Cut(one, "@")
		kind, name, _ := strings.Cut(id, ":")
		place := filepath.Join(w.host.Home, ".vscode", "extensions")
		switch kind {
		case "uv":
			place = filepath.Dir(w.toolFolder("x"))
		case "pipx":
			place = w.pipxFolder()
		}
		g.AddedRefs = append(g.AddedRefs, id)
		g.Additions = append(g.Additions, provision.AdditionRecord{Kind: kind, Name: name, Version: version, Place: place})
	}
	if err := provision.Write(g); err != nil {
		w.t.Fatal(err)
	}
}

func rollBack(t *testing.T, d driver.Driver, flags RollbackFlags) (*RollbackResult, *envelope.Error) {
	t.Helper()
	var result *RollbackResult
	var failure *envelope.Error
	withDriverOnly(d, func() {
		var data interface{}
		data, failure = RunRollback(flags)
		result, _ = data.(*RollbackResult)
	})
	return result, failure
}

func wantUndo(t *testing.T, r *RollbackResult, want ...string) {
	t.Helper()
	if r == nil {
		t.Fatal("there is no answer")
	}
	var got []string
	for _, row := range r.Additions {
		got = append(got, strings.TrimSpace(row.Kind+":"+row.Name+" "+row.Status+" "+row.Reason))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("undo\n got %q\nwant %q", got, want)
	}
}

func TestUndoOfAdditionsComesBeforeTheApps(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "2.0.0") // the editor updated it by itself
	w.has("example.mine", "1.0.0")
	w.hasTool("example-tool", "9.0.0")
	w.hasTool("newer-tool", "9.1.0")
	if err := provision.Write(&provision.Generation{Backend: "winget", RunID: "run-1", AddedRefs: []string{"Microsoft.VisualStudioCode"}}); err != nil {
		t.Fatal(err)
	}
	w.seedAdditions("run-1", "vscode:example.linter@1.0.0", "vscode:example.gone@1.0.0", "uv:example-tool@9.0.0", "uv:newer-tool@9.0.0")
	apps := &fakeUninstaller{}

	if _, failure := rollBack(t, apps, RollbackFlags{}); failure == nil || failure.Code != envelope.ErrConfirmationRequired || len(w.log)+len(apps.calls) != 0 {
		t.Fatalf("without a word of the person: %v, %v %v", failure, w.log, apps.calls)
	}
	r, failure := rollBack(t, apps, RollbackFlags{DryRun: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.linter planned", "vscode:example.gone removed already_gone", "uv:example-tool planned", "uv:newer-tool left another_version")
	if len(w.log)+len(apps.calls) != 0 {
		t.Fatalf("a preview removed something: %v %v", w.log, apps.calls)
	}

	r, failure = rollBack(t, apps, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.linter removed", "vscode:example.gone removed already_gone", "uv:example-tool removed", "uv:newer-tool left another_version")
	if w.extensions["example.linter"] != "" || w.extensions["example.mine"] == "" || w.toolIsThere("example-tool") || !w.toolIsThere("newer-tool") {
		t.Errorf("extensions %v", w.extensions)
	}
	if len(apps.calls)+len(r.RemovedRefs) != 0 || !slices.ContainsFunc(r.Warnings, func(w CommandWarning) bool {
		return w.Code == warningAppLeft && w.Ref == "Microsoft.VisualStudioCode"
	}) {
		t.Errorf("the undo removed %v, or does not say that the app stays: %+v", apps.calls, r)
	}
	if _, failure = rollBack(t, apps, RollbackFlags{Confirm: true}); failure == nil || failure.Code != envelope.ErrGenerationNotFound {
		t.Errorf("the run is undone, and a second undo says %v", failure)
	}
}

// One member of the pack was there before the run. The editor removes it with the pack.
func TestUndoOfAPackPutsBackWhatWasThereBefore(t *testing.T) {
	w := newAddedWorld(t)
	w.packs["example.pack"] = []string{"example.mine", "example.member"}
	w.has("example.mine", "1.0.0")
	save := saveFile(t, `{"version": 1, "name": "example", "apps": [{"id": "code", "refs": {"windows": "Microsoft.VisualStudioCode"}}],
	  "additions": [{"kind": "vscode", "name": "example.pack", "source": "shop"}]}`)
	if _, failure := applyAdded(t, ApplyFlags{Manifest: save, InstallAdded: "all"}); failure != nil {
		t.Fatal(failure)
	}
	if len(w.extensions) != 3 {
		t.Fatalf("extensions = %v", w.extensions)
	}
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.pack removed", "vscode:example.member removed", "vscode:example.mine put_back")
	if len(w.extensions) != 1 || w.extensions["example.mine"] == "" {
		t.Errorf("extensions = %v", w.extensions)
	}
	if r.Backend != additionsBackend || r.NewGeneration == 0 {
		t.Errorf("result = %+v", r)
	}
}

// An extension from a file can have the name of another one in the shop, so its name does not go there.
func TestUndoAsksNoShopAboutAnExtensionFromElsewhere(t *testing.T) {
	w := newAddedWorld(t)
	w.fromFile = map[string]bool{"example.mine": true}
	w.packs["example.pack"] = []string{"example.mine"}
	w.has("example.mine", "1.0.0")
	w.has("example.pack", "9.0.0")
	w.seedAdditions("run-1", "vscode:example.pack@9.0.0")
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.pack removed", "vscode:example.mine not_put_back")
	if slices.Contains(w.log, "install example.mine") || slices.ContainsFunc(r.Additions, func(row RollbackAddition) bool { return row.Command != "" }) {
		t.Errorf("log %v, rows %+v", w.log, r.Additions)
	}
}

func TestUndoNamesWhatItCouldNotPutBack(t *testing.T) {
	w := newAddedWorld(t)
	w.packs["example.pack"] = []string{"example.mine"}
	w.has("example.mine", "1.0.0")
	w.has("example.pack", "9.0.0")
	w.missing["example.mine"] = true
	w.seedAdditions("run-1", "vscode:example.pack@9.0.0")
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.pack removed", "vscode:example.mine not_put_back")
	at := slices.IndexFunc(r.Additions, func(row RollbackAddition) bool { return row.Status == undoNotPutBack })
	if at < 0 || r.Additions[at].Command != "code --install-extension example.mine" {
		t.Errorf("rows = %+v", r.Additions)
	}
}

func TestAnAdditionThatStaysKeepsItsApp(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0")
	w.hasTool("example-tool", "9.0.0")
	w.kept["example.linter"] = true
	if err := provision.Write(&provision.Generation{Backend: "brew", RunID: "run-1", AddedRefs: []string{"visual-studio-code"}}); err != nil {
		t.Fatal(err)
	}
	w.seedAdditions("run-1", "vscode:example.linter@1.0.0", "uv:example-tool@9.0.0")
	apps := &fakeUninstaller{}
	origin := rollbackDriverFn
	rollbackDriverFn = func(string) (driver.Driver, error) { return apps, nil }
	t.Cleanup(func() { rollbackDriverFn = origin })
	r, failure := rollBack(t, apps, RollbackFlags{Confirm: true})
	if failure == nil || failure.Code != envelope.ErrRollbackFailed || len(apps.calls) != 0 {
		t.Fatalf("failure %v, apps %v", failure, apps.calls)
	}
	wantUndo(t, r, "vscode:example.linter failed still_there", "uv:example-tool removed")
	if !r.Partial {
		t.Error("the answer does not say that the undo is not complete")
	}

	w.kept["example.linter"] = false
	r, failure = rollBack(t, apps, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.linter removed")
	if len(apps.calls) != 1 {
		t.Errorf("apps = %v", apps.calls)
	}
}

// The list of the editor cannot be read, so nobody knows what is there, and nothing is removed.
func TestUndoWithAnUnreadableList(t *testing.T) {
	w := newAddedWorld(t)
	w.put("damaged", w.host.Home, ".vscode", "extensions", "extensions.json")
	w.seedAdditions("run-1", "vscode:example.linter@1.0.0")
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure == nil || failure.Code != envelope.ErrRollbackFailed {
		t.Fatalf("failure = %v", failure)
	}
	wantUndo(t, r, "vscode:example.linter failed list_unreadable")
	if len(w.log) != 0 {
		t.Errorf("log = %v", w.log)
	}
}

func TestUndoWithoutTheProgram(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0")
	w.seedAdditions("run-1", "vscode:example.linter@1.0.0")
	if err := os.Remove(filepath.Join(w.host.Root, "opt", "homebrew", "bin", "code")); err != nil {
		t.Fatal(err)
	}
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "vscode:example.linter left no_tool")
}

// The preferences of the run need a word of their own. Until then no addition goes either.
func TestUndoRefusesBeforeItRemoves(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0")
	if err := provision.Write(&provision.Generation{Backend: settingsBackend, RunID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	w.seedAdditions("run-1", "vscode:example.linter@1.0.0")
	if _, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true}); failure == nil || failure.Code != envelope.ErrConfirmationRequired {
		t.Fatalf("failure = %v", failure)
	}
	if w.extensions["example.linter"] == "" || len(w.log) != 0 {
		t.Errorf("log = %v", w.log)
	}
}

func captureAdded(t *testing.T, flags CaptureFlags) *CaptureResult {
	t.Helper()
	withCaptureEnumerators(t, twoAppEnumerator(), nil)
	if flags.Out == "" {
		flags.Out = filepath.Join(t.TempDir(), "captured.jsonc")
	}
	var result *CaptureResult
	withMockCatalog(addedCatalog(), nil, func() {
		data, failure := RunCapture(flags)
		if failure != nil {
			t.Fatal(failure)
		}
		result = data.(*CaptureResult)
	})
	return result
}

func names(list []manifest.Addition) (got []string) {
	for _, one := range list {
		got = append(got, one.Kind+":"+one.Name)
	}
	return got
}

func TestCaptureNamesWhatThePersonAdded(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0")
	w.hasTool("example-tool", "1.0.0")
	r := captureAdded(t, CaptureFlags{})
	want := []manifest.Addition{
		{Kind: "vscode", Name: "example.linter", Version: "1.0.0", Source: "shop", App: "apps.vscode"},
		{Kind: "uv", Name: "example-tool", Version: "1.0.0", Source: "unknown", App: "apps.uv"},
	}
	if !slices.Equal(r.Additions, want) && !slices.Equal(r.Additions, []manifest.Addition{want[1], want[0]}) {
		t.Errorf("additions = %+v", r.Additions)
	}
	saved, failure := loadManifest(r.OutputPath) // an archive, with the setup in it
	if failure != nil {
		t.Fatal(failure)
	}
	if !slices.Equal(saved.Additions, r.Additions) {
		t.Errorf("the file has %+v", saved.Additions)
	}
	if len(w.log) != 0 {
		t.Errorf("a save started or asked %v", w.log)
	}

	// An update keeps what went away since, and takes the version that is there now.
	w.has("example.linter", "1.1.0")
	_ = os.RemoveAll(w.toolFolder("example-tool"))
	r = captureAdded(t, CaptureFlags{Manifest: r.OutputPath, Update: true})
	if !sameSet(names(r.Additions), []string{"vscode:example.linter", "uv:example-tool"}) ||
		!slices.ContainsFunc(r.Additions, func(a manifest.Addition) bool { return a.Version == "1.1.0" }) {
		t.Errorf("after the update: %+v", r.Additions)
	}
}

func TestCaptureLeavesAdditionsOut(t *testing.T) {
	w := newAddedWorld(t)
	w.has("example.linter", "1.0.0")
	w.hasTool("example-tool", "1.0.0")
	for _, test := range []struct {
		name  string
		flags CaptureFlags
		want  []string
	}{
		{"an app that is left out", CaptureFlags{Exclude: "microsoft-visualstudiocode"}, []string{"uv:example-tool"}},
		{"a module that is left out", CaptureFlags{Exclude: "apps.vscode"}, []string{"uv:example-tool"}},
		{"another app that is chosen", CaptureFlags{Only: "git-git"}, nil},
		{"its app that is chosen", CaptureFlags{Only: "microsoft-visualstudiocode"}, []string{"vscode:example.linter"}},
		{"a file for everybody", CaptureFlags{Sanitize: true}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := names(captureAdded(t, test.flags).Additions); !slices.Equal(got, test.want) {
				t.Errorf("additions = %v, want %v", got, test.want)
			}
		})
	}
}

func TestCaptureSaysWhatItCouldNotRead(t *testing.T) {
	w := newAddedWorld(t)
	w.put("damaged", w.host.Home, ".vscode", "extensions", "extensions.json")
	w.hasTool("example-tool", "1.0.0")
	w.put("[tool", w.toolFolder("--private"), "uv-receipt.toml")
	r := captureAdded(t, CaptureFlags{})
	if got := names(r.Additions); !slices.Equal(got, []string{"uv:example-tool"}) {
		t.Errorf("one damaged list stopped another one: %v", got)
	}
	wantWarnings(t, r.Warnings, WarningAdditionsUnread, WarningAdditionsRefused)

	// The folder of uv goes away: the next save says it, and the one after that does not.
	if err := os.RemoveAll(filepath.Dir(w.toolFolder("x"))); err != nil {
		t.Fatal(err)
	}
	wantWarnings(t, captureAdded(t, CaptureFlags{}).Warnings, WarningAdditionsUnread, WarningAdditionsGone)
	wantWarnings(t, captureAdded(t, CaptureFlags{}).Warnings, WarningAdditionsUnread)
}

// The daily look makes one new save when the last extension goes, and not one each day. The save of an earlier
// engine keeps its own list among the settings.
func TestTheLastAdditionGoesOnce(t *testing.T) {
	w := newAddedWorld(t)
	w.writeList()
	save := saveFile(t, `{"version": 1, "name": "example", "apps": []}`)
	w.put(`[{"identifier":{"id":"example.linter"},"version":"1.0.0","metadata":{"source":"gallery"}}]`, filepath.Dir(save), "configs", "vscode", "extensions.json")
	look := func() []byte {
		mf, err := manifest.LoadManifest(save)
		if err != nil {
			t.Fatal(err)
		}
		change, err := refreshedAdditions(keptSave{path: save, save: mf})
		if err != nil {
			t.Fatal(err)
		}
		return change
	}
	first := look()
	if first == nil {
		t.Fatal("the look did not see that the extension is gone")
	}
	before, err := os.ReadFile(save)
	if err != nil {
		t.Fatal(err)
	}
	after, err := bundle.ChangeApps(before, bundle.AppChanges{Record: map[string]json.RawMessage{"additions": first}})
	if err != nil {
		t.Fatal(err)
	}
	w.put(string(after), save)
	if second := look(); second != nil {
		t.Errorf("the second look writes again: %s", second)
	}
	w.has("example.other", "1.0.0")
	if look() == nil {
		t.Error("an extension that came later is not seen")
	}
}

// The run ended while pipx or uv put a tool there, so only the first record of it exists.
func TestUndoFindsAToolOfAnInterruptedRun(t *testing.T) {
	save := `{"version": 1, "name": "example", "apps": [{"id": "uv", "refs": {"windows": "astral-sh.uv"}}],
	  "additions": [{"kind": "uv", "name": "example-tool", "version": "1.0.0", "source": "unknown"}, {"kind": "pipx", "name": "other-tool", "version": "1.0.0", "source": "unknown"}]}`
	for _, named := range []bool{false, true} {
		w := newAddedWorld(t)
		w.put("", w.host.Root, "opt", "homebrew", "bin", "pipx")
		w.shop["example-tool/1.0.0"], w.shop["other-tool/1.0.0"] = true, true
		variables := map[string]string{}
		if named {
			variables["UV_TOOL_DIR"], variables["PIPX_HOME"] = filepath.Dir(w.toolFolder("x")), w.pipxFolder()
		}
		w.host.Getenv = func(name string) string { return variables[name] }
		places := map[string]string{}
		w.before = func(name string) { // what the history has while the program works
			history, _ := provision.List()
			for _, g := range history {
				for _, one := range g.Additions {
					if one.Name == name {
						places[one.Kind] = one.Place
					}
				}
			}
		}
		if _, failure := applyAdded(t, ApplyFlags{Manifest: saveFile(t, save), InstallAdded: "all"}); failure != nil {
			t.Fatal(failure)
		}
		if want := map[string]string{"uv": variables["UV_TOOL_DIR"], "pipx": variables["PIPX_HOME"]}; !maps.Equal(places, want) {
			t.Errorf("the record before the installation has the places %v, want %v", places, want)
		}
		w.before = nil

		t.Setenv("ENDSTATE_ROOT", t.TempDir()) // only the record of a run that ended in the middle
		w.hasTool("example-tool", "9.0.0")
		w.hasPipxTool("other-tool", "1.0.0")
		g := &provision.Generation{Backend: additionsBackend, RunID: "run-1", Items: []provision.ProvItem{}, AddedRefs: []string{"uv:example-tool", "pipx:other-tool", "uv:gone-tool"},
			Additions: []provision.AdditionRecord{{Kind: "uv", Name: "example-tool", Place: places["uv"]}, {Kind: "pipx", Name: "other-tool", Place: places["pipx"]}, {Kind: "uv", Name: "gone-tool"}}}
		if err := provision.Write(g); err != nil {
			t.Fatal(err)
		}
		variables = map[string]string{} // the undo starts without them
		r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
		if failure != nil {
			t.Fatal(failure)
		}
		wantUndo(t, r, "uv:example-tool removed", "pipx:other-tool removed", "uv:gone-tool removed already_gone")
		if w.toolIsThere("example-tool") {
			t.Error("the tool is still there")
		}
	}
}

// The variables name other folders of uv and pipx than on the day of the run. That stops neither the two tools nor
// the rest of the run.
func TestUndoOfAToolUsesTheFolderOfTheRun(t *testing.T) {
	w := newAddedWorld(t)
	w.hasTool("example-tool", "9.0.0")
	w.hasPipxTool("other-tool", "1.0.0")
	w.has("example.linter", "1.0.0")
	w.seedAdditions("run-1", "uv:example-tool@9.0.0", "pipx:other-tool@1.0.0", "vscode:example.linter@1.0.0")
	today := filepath.Join(w.host.Home, "elsewhere")
	w.host.Getenv = func(name string) string {
		return map[string]string{"UV_TOOL_DIR": today, "PIPX_HOME": today}[name]
	}
	var folders []string
	w.host.Run = func(ctx context.Context, c additions.Command) (string, int, error) {
		for _, one := range c.Env {
			if name, _, _ := strings.Cut(one, "="); name == "UV_TOOL_DIR" || name == "PIPX_HOME" {
				folders = append(folders, one)
			}
		}
		return w.run(ctx, c)
	}
	r, failure := rollBack(t, &fakeUninstaller{}, RollbackFlags{Confirm: true})
	if failure != nil {
		t.Fatal(failure)
	}
	wantUndo(t, r, "uv:example-tool removed", "pipx:other-tool removed", "vscode:example.linter removed")
	slices.Sort(folders)
	if want := []string{"PIPX_HOME=" + w.pipxFolder(), "UV_TOOL_DIR=" + filepath.Dir(w.toolFolder("x"))}; !slices.Equal(folders, want) {
		t.Errorf("the programs worked in %v, want %v", folders, want)
	}
}
