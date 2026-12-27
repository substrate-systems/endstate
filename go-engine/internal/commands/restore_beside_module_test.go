// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// An entry without a module that meets a place of a module waits and is named, and the module is restored.
// It does not matter how the setup came to have both, nor whether the module has config sets.
func TestAnEntryWithoutAModuleNeverStopsAModule(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	at := func(name string) string { return filepath.Join(home, filepath.FromSlash(name)) }
	copied := func(name string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "copy", Source: "own", Target: at(name)}
	}
	deletes := func(name string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "delete-glob", Target: at(name), Pattern: "*.old"}
	}
	setup := t.TempDir() // a file of a module that the setup lacks would let nothing wait
	options := configRestoreExecutionOptions{ManifestDir: setup}
	write(t, filepath.Join(setup, "own"), "own")
	key := func(name string) manifest.RestoreEntry {
		file := filepath.Base(strings.ReplaceAll(name, `\`, "/")) + ".reg"
		write(t, filepath.Join(setup, file), "Windows Registry Editor Version 5.00\r\n\r\n["+strings.Replace(name, "HKCU", "HKEY_CURRENT_USER", 1)+"]\r\n\"Word\"=\"a\"\r\n")
		return manifest.RestoreEntry{Type: "registry-import", Source: file, Target: name, Optional: true}
	}
	value := func(name string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "registry-set", Key: `HKCU\Software\Example\App`, ValueName: name, ValueType: "REG_SZ"}
	}
	clock := desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"}
	folder := []manifest.RestoreEntry{copied("app/user")}
	for name, test := range map[string]struct {
		module []manifest.RestoreEntry
		own    manifest.RestoreEntry
		waits  bool
	}{
		"the same place":               {folder, copied("app/user"), true},
		"in the folder":                {folder, copied("app/user/own.lua"), true},
		"in a new folder in it":        {folder, copied("app/user/new/own.lua"), true},
		"around it":                    {folder, copied("app"), true},
		"beside it":                    {folder, copied("app/themes"), false},
		"another name with that start": {folder, copied("app/user2"), false},
		"deletes in it":                {folder, deletes("app/user/cache"), true},
		"deletes around it":            {folder, deletes("app"), true},
		"deletes beside it":            {folder, deletes("app/cache"), false},
		"the module deletes there":     {[]manifest.RestoreEntry{deletes("app/cache")}, copied("app/cache/own.lua"), true},
		"the same value":               {[]manifest.RestoreEntry{value("Word")}, value("word"), true},
		"another value":                {[]manifest.RestoreEntry{value("Word")}, value("Own"), false},
		"the key of a value":           {[]manifest.RestoreEntry{value("Word")}, key(`HKCU\Software\Example\App`), true},
		"a value in a key":             {[]manifest.RestoreEntry{key(`HKCU\Software\Example`)}, value("Word"), true},
		"a key around a key":           {[]manifest.RestoreEntry{key(`HKCU\Software\Example\App`)}, key(`HKCU\Software\Example`), true},
		"a key in a key":               {[]manifest.RestoreEntry{key(`HKCU\Software\Example`)}, key(`HKCU\Software\Example\Own`), true},
		"a key beside a key":           {[]manifest.RestoreEntry{key(`HKCU\Software\Example\App`)}, key(`HKCU\Software\Example\App2`), false},
		"the file of a desktop value":  {nil, copied(".config/dconf/user"), true},
		"the folder of that file":      {nil, copied(".config/dconf"), true},
		"a file beside that file":      {nil, copied(".config/dconf/own"), false},
	} {
		if test.module == nil && runtime.GOOS != "linux" {
			continue // no desktop value is there
		}
		for _, sets := range []bool{false, true} {
			if !sets && test.module == nil || sets && test.module != nil && strings.HasPrefix(test.module[0].Type, "registry") {
				continue // only a config set has a desktop value, and the registry is one check for both
			}
			t.Run(name+map[bool]string{false: ", without config sets", true: ", with config sets"}[sets], func(t *testing.T) {
				plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
				inputs := configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{test.own, copied("other/own")}}
				var prepared []preparedConfigRestoreExecution
				if sets {
					action := configrestore.Action{Kind: configrestore.ActionDesktopValue, Target: clock.Identity(), DesktopTarget: &clock}
					if test.module != nil {
						action = configrestore.Action{Kind: configrestore.ActionCopy, Target: test.module[0].Target}
					}
					prepared = []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{Actions: []configrestore.Action{action}}}}
				} else {
					inputs.legacyLanes = []configRestoreLegacyLane{{captureID: "module", selected: true, restoreEntries: test.module}}
				}
				state := applyUnifiedConcreteConfigRestoreCollisions(&plan, prepared, inputs, options, nil, nil)
				if reason := plan.Sets[0].Resolution.Reason; reason != nil || len(state.legacyCaptures) > 0 {
					t.Errorf("the module is not restored: %v, %+v", reason, state.legacyCaptures)
				}
				block, waits := state.ordinaryActions[0]
				if waits != test.waits || waits && block.reason != planner.ReasonTargetCollision || len(state.heldItemWarnings) != len(state.ordinaryActions) {
					t.Errorf("the entry waits: %+v, %+v, want %v", state.ordinaryActions, state.heldItemWarnings, test.waits)
				}
				if _, other := state.ordinaryActions[1]; other {
					t.Error("an entry at another place waits too")
				}
			})
		}
	}

	// Two modules at one place stop each other as before. An entry there waits and changes nothing for them.
	lanes := []configRestoreLegacyLane{{captureID: "one", selected: true, restoreEntries: folder}, {captureID: "two", selected: true, restoreEntries: []manifest.RestoreEntry{copied("app")}}}
	for _, own := range [][]manifest.RestoreEntry{nil, {copied("app/user/own.lua")}} {
		state := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, configRestoreInputs{legacyLanes: lanes, ordinaryRestores: own}, options, nil, nil)
		if len(state.legacyCaptures) != 2 || len(state.ordinaryActions) != len(own) {
			t.Errorf("of two modules %+v are stopped, and of %d entries %+v", state.legacyCaptures, len(own), state.ordinaryActions)
		}
	}
	// So do two entries without a module.
	state := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{copied("app"), copied("app/own.lua")}}, options, nil, nil)
	if len(state.ordinaryActions) != 2 || len(state.heldItemWarnings) != 0 {
		t.Errorf("of two entries without a module %+v are stopped, warnings %+v", state.ordinaryActions, state.heldItemWarnings)
	}
	// The word of the hint does not select an entry that belongs to a module by the folder of its source.
	for source, hint := range map[string]bool{"./mine/own.lua": true, "./configs/other/own.lua": false, `configs\other`: false} {
		own := copied("app/user/own.lua")
		own.Source = source
		state := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, configRestoreInputs{legacyLanes: lanes[:1], ordinaryRestores: []manifest.RestoreEntry{own}}, options, nil, nil)
		if len(state.heldItemWarnings) != 1 || strings.Contains(state.heldItemWarnings[0].TerminalHint, "_manifest") != hint {
			t.Errorf("%s: the warnings are %+v, want a hint: %v", source, state.heldItemWarnings, hint)
		}
	}
}

// A restore that holds back an entry of the person can stop at every step, and so can its revert. What a
// revert then leaves is the home of before.
func TestEveryStopOfARestoreBesideAnEntryThatWaitsComesBack(t *testing.T) {
	before := map[string]string{"app/user/there.txt": "there", "app/user/own.lua": "before", "app/cache/a.old": "before"}
	f := newStopFixture(t, before, map[string]string{"configs/x/user/a.json": "module", "mine/own.lua": "own"},
		manifest.RestoreEntry{Type: "copy", Source: "./configs/x/user", Target: "app/user", FromModule: "apps.x"},
		manifest.RestoreEntry{Type: "delete-glob", Target: "app/cache", Pattern: "*.old", FromModule: "apps.x"},
		manifest.RestoreEntry{Type: "delete-glob", Target: "app/cache", Pattern: "*.old"}, // has the ID of the one before
		manifest.RestoreEntry{Type: "copy", Source: "./mine/own.lua", Target: "app/user/own.lua"},
		manifest.RestoreEntry{Type: "copy", Source: "./mine", Target: "app/user/new"},
		manifest.RestoreEntry{Type: "copy", Source: "./mine/own.lua", Target: "app/beside.lua"})
	load := loadConfigRestoreCatalogFn
	t.Cleanup(func() { loadConfigRestoreCatalogFn = load })
	loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return map[string]*modules.Module{"apps.x": {ID: "apps.x", DisplayName: "X",
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/x/user", Target: filepath.Join(f.home, "app", "user")},
				{Type: "delete-glob", Target: filepath.Join(f.home, "app", "cache"), Pattern: "*.old"}}}}, nil, nil
	}
	var data *RestoreData
	stops := f.observe(func() { data = f.restore(f.manifest) })
	restored := f.tree()
	if restored["app/user/a.json"] != "module" || restored["app/user/own.lua"] != "before" || restored["app/beside.lua"] != "own" || restored["app/cache/a.old"] != "" {
		t.Fatalf("the restore gives %q", restored)
	}
	if held := slices.DeleteFunc(slices.Clone(data.Warnings), func(w CommandWarning) bool { return w.Code != WarningRestoreEntryBesideModule }); len(held) != 3 {
		t.Fatalf("the restore names %+v", held)
	}
	finished := stop{dir: filepath.Join(t.TempDir(), "finished")}
	copyStopTree(t, f.root, finished.dir)
	reverts := f.observe(func() { f.revert() })
	f.homeIs("the revert", f.before)
	for _, s := range slices.Concat(stops, reverts) {
		f.at(s)
		for range 3 {
			if maps.Equal(f.tree(), f.before) {
				break // the next revert would take back the restore before this one
			}
			f.revert()
		}
		f.homeIs(s.name, f.before)
	}
	if _, err := os.Lstat(filepath.Join(f.home, "app", "user", "new")); !os.IsNotExist(err) {
		t.Errorf("the entry that waited left something: %v", err)
	}
}
