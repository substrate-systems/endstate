// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/formertargets"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// placesOf writes the Windows paths of target as this system reads them.
func placesOf(target string) string {
	if name, rest, found := strings.Cut(strings.TrimPrefix(target, "%"), "%"); found && runtime.GOOS != "windows" {
		return "$" + strings.ToUpper(strings.NewReplacer("(", "_", ")", "").Replace(name)) + strings.ReplaceAll(rest, `\`, "/")
	}
	return strings.NewReplacer("${windows.appdata}", "$APPDATA", "${windows.localAppData}", "$LOCALAPPDATA").Replace(target)
}

// catalogOf is the shipped catalogue with its Windows paths as this system reads them.
func catalogOf(t *testing.T) map[string]*modules.Module {
	t.Helper()
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range catalog {
		places := func(restores []modules.RestoreDef) {
			for i := range restores {
				restores[i].Target = placesOf(restores[i].Target)
			}
		}
		configs := []*modules.ConfigDef{module.Config}
		places(module.Restore)
		for _, platform := range module.Platforms {
			places(platform.Restore)
			configs = append(configs, platform.Config)
		}
		for _, config := range configs {
			if config != nil {
				for _, set := range config.Sets {
					for _, generation := range set.Generations {
						places(generation.Restore)
					}
				}
			}
		}
		for i := range module.Former {
			module.Former[i].Target = placesOf(module.Former[i].Target)
		}
	}
	return catalog
}

// computerOf makes this process see a computer of goos with folders of its own.
func computerOf(t *testing.T, goos string) string {
	t.Helper()
	home := t.TempDir()
	for name, folder := range map[string]string{
		"HOME": "", "USERPROFILE": "", "APPDATA": "AppData/Roaming", "LOCALAPPDATA": "AppData/Local", "PROGRAMDATA": "ProgramData", "PROGRAMFILES_X86": "Program Files (x86)",
		"XDG_CONFIG_HOME": ".config",
	} {
		t.Setenv(name, filepath.Join(home, folder))
	}
	original := hostOSFn
	t.Cleanup(func() { hostOSFn = original })
	hostOSFn = func() string { return goos }
	return home
}

// savedEntry is what a save of an earlier release has for a target of a module.
func savedEntry(id string, target modules.FormerTarget) manifest.RestoreEntry {
	return manifest.RestoreEntry{
		Type: target.Type, Source: "./configs/" + strings.TrimPrefix(id, "apps.") + "/saved", Target: placesOf(target.Target),
		Pattern: target.Pattern, Key: target.Key, ValueName: target.ValueName, FromModule: id,
	}
}

// Every target that a released module had still belongs to a module, so a filter with the
// module of the save brings it back. Only the exceptions of the catalogue do not.
func TestAFilterBringsBackEverythingThatAReleasedModuleSaved(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	catalog := catalogOf(t)
	recorded, err := formertargets.ReadRecorded(root)
	if err != nil {
		t.Fatal(err)
	}
	former, err := modules.ReadFormerTargets(filepath.Join(root, formertargets.FormerFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range modules.PlatformOSes() {
		if (runtime.GOOS == "windows") != (goos == "windows") && runtime.GOOS == "windows" {
			continue // Windows does not know the folders of another system
		}
		t.Run(goos, func(t *testing.T) {
			computerOf(t, goos)
			lost, count := map[string]bool{}, 0
			owners := newRestoreEntryOwners(catalog, filepath.Join(t.TempDir(), "setup.jsonc"), "")
			for _, id := range slices.Sorted(maps.Keys(recorded.Modules)) {
				selection := &restoreEntrySelection{filter: map[string]struct{}{id: {}}, owners: owners}
				for _, target := range recorded.Modules[id] {
					if !slices.Contains(target.On, goos) {
						continue
					}
					excepted := slices.ContainsFunc(former.Exceptions, func(e modules.FormerException) bool {
						return e.Module == id && strings.EqualFold(e.Target, target.Target)
					})
					count++
					entry := savedEntry(id, target)
					rows := hostRestoreRows(&manifest.Manifest{Restore: []manifest.RestoreEntry{entry}}, owners, nil)
					if selected := selection.selects(entry); selected == excepted || (rows[0].Module == "") != excepted {
						lost[id] = true
						t.Errorf("%s %s%s of %s: selected = %v, the row names %q", id, target.Target, target.Key, target.Last, selected, rows[0].Module)
					}
				}
			}
			t.Logf("%d targets, %d modules lose settings", count, len(lost))
		})
	}
}

// formerCatalog has a module that lost a target, one that took over a target, one of a
// module that is gone, and one that is left alone.
func formerCatalog(t *testing.T) map[string]*modules.Module {
	t.Helper()
	all := modules.PlatformOSes()
	elsewhere := slices.DeleteFunc(slices.Clone(all), func(goos string) bool { return goos == hostOSFn() })
	former := func(module, name, now, reason string) modules.FormerTarget {
		return modules.FormerTarget{On: all, Type: "copy", Target: "$ENDSTATE_TEST_CONFIG/" + name, Module: module, Now: now, Reason: reason}
	}
	catalog := ownerCatalog()
	catalog["apps.demo"].Former = []modules.FormerTarget{
		former("apps.demo", "demo/lost", "", ""), former("apps.demo", "demo/accounts", "", "It holds the accounts of this computer."),
		{On: elsewhere, Type: "copy", Target: "$ENDSTATE_TEST_CONFIG/demo/elsewhere", Module: "apps.demo"},
	}
	catalog["apps.other"].Former = []modules.FormerTarget{former("apps.demo", "other/b", "apps.other", ""), former("apps.gone", "other/b", "apps.other", "")}
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	return catalog
}

// A run writes what the filter or --only names, by the module of the save and by the one
// that has the target now, and says what it leaves out and why.
func TestARunBringsBackAnOlderSave(t *testing.T) {
	const (
		lost      = `{ "type": "copy", "source": "./configs/demo/lost", "target": "$ENDSTATE_TEST_CONFIG/demo/lost", "fromModule": "apps.demo" }`
		moved     = `{ "type": "copy", "source": "./configs/demo/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "fromModule": "apps.demo" }`
		gone      = `{ "type": "copy", "source": "./configs/gone/b", "target": "$ENDSTATE_TEST_CONFIG/other/b" }` // its folder names the module
		accounts  = `{ "type": "copy", "source": "./configs/demo/accounts", "target": "$ENDSTATE_TEST_CONFIG/demo/accounts", "fromModule": "apps.demo" }`
		below     = `{ "type": "copy", "source": "./configs/demo/below", "target": "$ENDSTATE_TEST_CONFIG/demo/lost/below", "fromModule": "apps.demo" }`
		above     = `{ "type": "copy", "source": "./configs/demo/above", "target": "$ENDSTATE_TEST_CONFIG/demo", "fromModule": "apps.demo" }`
		elsewhere = `{ "type": "copy", "source": "./configs/demo/elsewhere", "target": "$ENDSTATE_TEST_CONFIG/demo/elsewhere", "fromModule": "apps.demo" }`
		outside   = `{ "type": "copy", "source": "../demo/lost", "target": "$ENDSTATE_TEST_CONFIG/demo/lost", "fromModule": "apps.demo", "optional": true }`
		foreign   = `{ "type": "copy", "source": "./configs/other/lost", "target": "$ENDSTATE_TEST_CONFIG/demo/lost", "fromModule": "apps.other" }`
		withheld  = "This run does not restore these settings of demo. $ENDSTATE_TEST_CONFIG/demo/accounts: It holds the accounts of this computer. They stay in the setup, and you can copy them from there yourself."
		unknown   = "This run does not restore 1 of the settings in the setup, because Endstate does not know them as settings of an app."
	)
	for name, test := range map[string]struct {
		entries, filter, only string
		want                  []string // what the run writes
		module                string   // of the first row
		offered               string   // the modules on offer, with their number of entries
		warns                 []string
	}{
		"lost":                        {entries: lost, filter: "apps.demo", want: []string{"demo/lost"}, module: "apps.demo", offered: "apps.demo:1"},
		"lost, only":                  {entries: lost, only: "apps.demo", want: []string{"demo/lost"}, module: "apps.demo", offered: "apps.demo:1"},
		"lost, another filter":        {entries: lost, filter: "apps.other", module: "apps.demo", offered: "apps.demo:1"},
		"lost, the reserved word":     {entries: lost, filter: "_manifest", module: "apps.demo", offered: "apps.demo:1"},
		"moved, module of the save":   {entries: moved, filter: "demo", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"moved, module of today":      {entries: moved, filter: "apps.other", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"moved, only the save's":      {entries: moved, only: "apps.demo", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"moved, only that of today":   {entries: moved, only: "apps.other", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"gone":                        {entries: gone, filter: "apps.gone", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"gone, module of today":       {entries: gone, filter: "apps.other", want: []string{"other/b"}, module: "apps.other", offered: "apps.other:1"},
		"withheld":                    {entries: lost + "," + accounts, filter: "apps.demo", want: []string{"demo/lost"}, module: "apps.demo", offered: "apps.demo:2", warns: []string{withheld}},
		"withheld, not chosen":        {entries: lost + "," + accounts, filter: "apps.other", module: "apps.demo", offered: "apps.demo:2"},
		"withheld, nothing to choose": {entries: accounts, filter: "apps.other", offered: "apps.demo:1", warns: []string{withheld}},
		"withheld, only":              {entries: lost + "," + accounts, only: "apps.demo", want: []string{"demo/lost"}, module: "apps.demo", offered: "apps.demo:2", warns: []string{withheld}},
		"withheld, the reserved word": {entries: accounts, filter: "_manifest", offered: "apps.demo:1", want: []string{"demo/accounts"}},
		"withheld, no filter":         {entries: accounts, offered: "apps.demo:1", want: []string{"demo/accounts"}},
		"below a former target":       {entries: below, filter: "apps.demo", offered: "apps.demo:1", warns: []string{unknown}},
		"above a former target":       {entries: above, filter: "apps.demo", offered: "apps.demo:1", warns: []string{unknown}},
		"a source outside the setup":  {entries: outside, filter: "apps.demo", offered: "apps.demo:1", warns: []string{unknown}},
		"a target of another system":  {entries: elsewhere, filter: "apps.demo", offered: "apps.demo:1", warns: []string{unknown}},
		"the target of another":       {entries: foreign, filter: "apps.other,apps.demo", offered: "apps.other:1", warns: []string{unknown}},
	} {
		t.Run(name, func(t *testing.T) {
			formerCatalog(t)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			config, home := t.TempDir(), t.TempDir()
			t.Setenv("ENDSTATE_TEST_CONFIG", config)
			for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
				t.Setenv(name, home)
			}
			setup := writeTempManifest(t, `{ "version": 1, "name": "demo", "apps": [], "restore": [`+test.entries+`] }`)
			for _, source := range []string{"demo/lost", "demo/b", "gone/b", "demo/accounts", "demo/below", "demo/above", "demo/elsewhere", "other/lost"} {
				putFile(t, filepath.Join(filepath.Dir(setup), "configs", filepath.FromSlash(source)), source)
			}
			withMockDriver(&mockDriver{}, func() {
				result, envErr := RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, RestoreFilter: test.filter, Only: test.only})
				if envErr != nil {
					t.Fatalf("RunApply: %+v", envErr)
				}
				applied := result.(*ApplyResult)
				if got := slices.Sorted(maps.Keys(readTree(t, config))); !slices.Equal(got, test.want) {
					t.Errorf("wrote %v, want %v", got, test.want)
				}
				if got := applied.RestoreEntries[0].Module; got != test.module {
					t.Errorf("the row names %q, want %q", got, test.module)
				}
				offered := ""
				for _, module := range applied.RestoreModulesAvailable {
					offered += module.ID + ":" + strconv.Itoa(module.EntryCount)
				}
				if offered != test.offered {
					t.Errorf("offered %q, want %q", offered, test.offered)
				}
				var warns []string
				for _, warning := range applied.Warnings {
					if warning.Code == WarningRestoreEntriesNotSelected || warning.Code == WarningOnlySettingsLeftOut {
						warns = append(warns, warning.Message)
					}
				}
				if !slices.EqualFunc(warns, test.warns, strings.HasPrefix) {
					t.Errorf("warnings = %q, want %q", warns, test.warns)
				}
			})
		})
	}
}

// A registry key below a target that a module still has stays behind in a run with a filter
// or with --only. A run without either restores the save as it is.
func TestASelectionLeavesAWithheldRegistryKeyAlone(t *testing.T) {
	computerOf(t, "windows")
	catalog := catalogOf(t)
	owners := newRestoreEntryOwners(catalog, filepath.Join(t.TempDir(), "setup.jsonc"), "")
	const sessions = `HKCU\Software\SimonTatham\PuTTY`
	entry := savedEntry("apps.putty", modules.FormerTarget{Type: "registry-import", Target: sessions})
	leavesOut := func(entries []manifest.RestoreEntry, want ...string) {
		t.Helper()
		if len(entries) != 1 {
			t.Fatalf("entries = %+v", entries)
		}
		var got []string
		for _, left := range convertToActions(entries)[0].LeaveOut {
			got = append(got, left.Key)
			if left.Reason == "" {
				t.Errorf("%s has no reason", left.Key)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("leaves out %q, want %q", got, want)
		}
	}
	keys := []string{sessions + `\SshHostKeys`, sessions + `\SshHostCAs`}
	inputs := configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{entry}, legacyLanes: []configRestoreLegacyLane{{restoreEntries: []manifest.RestoreEntry{entry}}}}
	leavesOut(inputs.ordinaryRestores)
	(&restoreEntrySelection{filter: map[string]struct{}{"apps.putty": {}}, owners: owners}).apply(&inputs)
	leavesOut(inputs.ordinaryRestores, keys...)
	leavesOut(inputs.legacyLanes[0].restoreEntries, keys...)
	leavesOut(onlySettings{modules: map[string]bool{"apps.putty": true}, catalog: catalog, owners: owners}.entries([]manifest.RestoreEntry{entry}), keys...)
}
