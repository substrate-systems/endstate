// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

const editorUnwritten, notesUnwritten = "{\"wrap\": false, \"ruler\": false}\n", "{\"tabs\": false}\n"

// An app that keeps its settings in memory and writes the whole file loses a
// value written while it runs. Apply, its previews and undo leave that app
// alone and say so, other apps go on, and an undo keeps its record until the
// app is closed.
func TestRunningAppIsLeftAloneUntilItIsClosed(t *testing.T) {
	withEditorHost(t, func(_, editor string, _ *fakeBrewDriver) {
		notes := filepath.Join(filepath.Dir(editor), "notes.json")
		put := func(path, text string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		text := func(path string) string {
			t.Helper()
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		put(notes, notesUnwritten)

		load := loadPlacementCatalogFn
		loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
			catalog, err := load(root)
			if err != nil {
				return nil, err
			}
			held := catalog["apps.editor"]
			held.DisplayName, held.PortableSettingsRequireAppClosed = "Editor", true
			variant := held.Platforms["linux"]
			variant.Matches.Exe = []string{"editor"}
			held.Platforms["linux"] = variant
			catalog["apps.notes"] = &modules.Module{
				ID: "apps.notes", Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "org.example.Notes"}}},
				PortableSettings: map[string]modules.PortableSettingDef{
					"tabs": {Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": {File: "notes.json", Format: "jsonc", Key: "tabs"}}},
				},
			}
			return catalog, nil
		}
		var running []string
		var listError error
		original := settingProcesses
		t.Cleanup(func() { settingProcesses = original })
		settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return running, listError })

		mf := writeTempManifest(t, `{"version":1,"name":"selected","apps":[
		{"id":"editor","driver":"flatpak","refs":{"linux":"org.example.Editor"}},
		{"id":"notes","driver":"flatpak","refs":{"linux":"org.example.Notes"}}],
		"settings":[{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"wrap","value":true},
		{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"ruler","value":true},
		{"appId":"notes","moduleId":"apps.notes","sourceOs":"linux","id":"tabs","value":true}]}`)

		check := func(step string, results []portable.Result, warnings []CommandWarning, editorWant, notesWant string) {
			t.Helper()
			got := map[string]string{}
			for _, r := range results {
				got[r.ID] = r.Status + "/" + r.Reason
			}
			// An empty notesWant says that an earlier undo gave that value back.
			if want := map[bool]int{true: 2, false: 3}[notesWant == ""]; len(results) != want || got["wrap"] != editorWant || got["ruler"] != editorWant || got["tabs"] != notesWant {
				t.Fatalf("%s: results %v", step, got)
			}
			said := 0
			for _, w := range warnings {
				if w.Code == "app_running" && w.ModuleID == "apps.editor" && w.Message != "" {
					said++
				}
			}
			if want := map[bool]int{true: 1}[editorWant == "skipped/app_running"]; said != want {
				t.Fatalf("%s: warnings %+v", step, warnings)
			}
			unknown := slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.Code != "process_observation_failed" })
			if editorWant != "skipped/process_observation_failed" {
				if len(unknown) != 0 {
					t.Fatalf("%s: warnings %+v", step, unknown)
				}
				return
			}
			// To close the app does not help here: the list still cannot be read.
			if len(unknown) != 1 || unknown[0].ModuleID != "apps.editor" || !strings.Contains(unknown[0].Message, "whether Editor is closed") ||
				!strings.Contains(unknown[0].Message, "Restart the computer") || strings.Contains(unknown[0].Message, "%!") {
				t.Fatalf("%s: warnings %+v", step, warnings)
			}
		}
		apply := func(dryRun bool) *ApplyResult {
			t.Helper()
			raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true, DryRun: dryRun})
			if e != nil {
				t.Fatal(e)
			}
			return raw.(*ApplyResult)
		}

		// The process list compares names without their case.
		running = []string{"Editor"}
		preview := apply(true)
		check("apply preview", preview.Settings, preview.Warnings, "skipped/app_running", "planned/")
		raw, e := RunPlan(PlanFlags{Manifest: mf})
		if e != nil {
			t.Fatal(e)
		}
		plan := raw.(*PlanResult)
		check("plan", plan.Settings, plan.Warnings, "skipped/app_running", "drift/")
		first := apply(false)
		check("apply while running", first.Settings, first.Warnings, "skipped/app_running", "applied/")
		if first.Outcome != "partial" || text(editor) != editorUnwritten {
			t.Fatalf("apply while running: outcome %q, editor file %q", first.Outcome, text(editor))
		}

		running = nil
		put(notes, notesUnwritten)
		second := apply(false)
		check("apply after closing", second.Settings, second.Warnings, "applied/", "applied/")

		running = []string{"editor"}
		written := text(editor)
		undo := func(dryRun bool) (*RollbackResult, bool) {
			t.Helper()
			raw, e := RunRollback(RollbackFlags{RunID: second.StateRunID, EnableRestore: true, Confirm: !dryRun, DryRun: dryRun})
			result, _ := raw.(*RollbackResult)
			if result == nil {
				t.Fatalf("undo returned no result: %+v", e)
			}
			return result, e == nil
		}
		held, ok := undo(true)
		check("undo preview", held.Settings, held.Warnings, "skipped/app_running", "planned/")
		if !ok {
			t.Fatal("the undo preview failed")
		}
		held, ok = undo(false)
		check("undo while running", held.Settings, held.Warnings, "skipped/app_running", "reverted/")
		if ok || !held.Partial || text(editor) != written || text(notes) != notesUnwritten {
			t.Fatalf("undo while running: ok %v, partial %v, editor %q, notes %q", ok, held.Partial, text(editor), text(notes))
		}

		running = nil
		done, ok := undo(false)
		check("undo after closing", done.Settings, done.Warnings, "reverted/", "")
		if !ok || text(editor) != editorUnwritten {
			t.Fatalf("undo after closing: ok %v, editor %q", ok, text(editor))
		}

		// Without a process list nobody can tell whether the app would write over
		// a value. Apply and undo then give the same answer: they do not write.
		listError = errors.New("no process list")
		put(notes, notesUnwritten)
		preview = apply(true)
		check("apply preview without a process list", preview.Settings, preview.Warnings, "skipped/process_observation_failed", "planned/")
		raw, e = RunPlan(PlanFlags{Manifest: mf})
		if e != nil {
			t.Fatal(e)
		}
		plan = raw.(*PlanResult)
		check("plan without a process list", plan.Settings, plan.Warnings, "skipped/process_observation_failed", "drift/")
		blind := apply(false)
		check("apply without a process list", blind.Settings, blind.Warnings, "skipped/process_observation_failed", "applied/")
		if blind.Outcome != "partial" || text(editor) != editorUnwritten {
			t.Fatalf("apply without a process list: outcome %q, editor file %q", blind.Outcome, text(editor))
		}

		listError = nil
		put(notes, notesUnwritten)
		second = apply(false)
		check("apply with the list back", second.Settings, second.Warnings, "applied/", "applied/")
		written, listError = text(editor), errors.New("no process list")
		for _, dryRun := range []bool{true, false} {
			held, ok = undo(dryRun)
			check("undo without a process list", held.Settings, held.Warnings, "skipped/process_observation_failed", map[bool]string{true: "planned/", false: "reverted/"}[dryRun])
			if ok != dryRun || text(editor) != written {
				t.Fatalf("undo without a process list: ok %v, editor %q", ok, text(editor))
			}
		}

		listError, running = nil, nil
		done, ok = undo(false)
		check("undo with the list back", done.Settings, done.Warnings, "reverted/", "")
		if !ok || text(editor) != editorUnwritten {
			t.Fatalf("undo with the list back: ok %v, editor %q", ok, text(editor))
		}
	})
}
