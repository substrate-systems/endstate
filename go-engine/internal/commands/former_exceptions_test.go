// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/formertargets"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

const puttyKey = `HKCU\Software\SimonTatham\PuTTY`

// registryFileOf is an export of key and of the keys below it in names.
func registryFileOf(key string, names ...string) string {
	text := "Windows Registry Editor Version 5.00\r\n\r\n"
	for _, name := range append([]string{""}, names...) {
		text += "[" + strings.TrimSuffix(strings.Replace(key, "HKCU", "HKEY_CURRENT_USER", 1)+`\`+name, `\`) + "]\r\n\"Value\"=\"1\"\r\n\r\n"
	}
	return string(encodeUTF16(text))
}

// exceptionsHere gives a Windows computer with the shipped catalogue, and what its registry
// gets from a restore.
func exceptionsHere(t *testing.T) (map[string]*modules.Module, *[]string) {
	t.Helper()
	computerOf(t, "windows")
	t.Setenv("ENDSTATE_ROOT", filepath.Join("..", "..", ".."))
	t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
	catalog, load := catalogOf(t), loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = load })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	imported := &[]string{}
	t.Cleanup(restore.ReplaceRegistryImportForTest(func(file []byte) {
		*imported = append(*imported, string(bytes.ReplaceAll(file, []byte{0}, nil)))
	}))
	return catalog, imported
}

// writeSetup writes a setup with the app and the entries, and gives its path.
func writeSetup(t *testing.T, app manifest.App, entries []manifest.RestoreEntry, sets ...string) string {
	t.Helper()
	folder := t.TempDir()
	setup := manifest.Manifest{Version: 1, Name: "demo", Apps: []manifest.App{app}, Restore: entries}
	for _, set := range sets {
		module, name, _ := strings.Cut(set, "/")
		setup.Version = 2
		setup.ConfigCaptures = append(setup.ConfigCaptures, commandTestConfigCapture(t, folder, "capture-"+name, module, name))
	}
	data, err := json.Marshal(setup)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(folder, "manifest.jsonc"), string(data))
	return filepath.Join(folder, "manifest.jsonc")
}

// restoringCommands are the commands that restore a setup or show a restore.
var restoringCommands = map[string]func(setup, filter, only string) (any, *envelope.Error){
	"plan": func(setup, filter, only string) (any, *envelope.Error) {
		return RunPlan(PlanFlags{Manifest: setup, RestoreFilter: filter, Only: only})
	},
	"apply": func(setup, filter, only string) (any, *envelope.Error) {
		return RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, RestoreFilter: filter, Only: only})
	},
	"apply --dry-run": func(setup, filter, only string) (any, *envelope.Error) {
		return RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, DryRun: true, RestoreFilter: filter, Only: only})
	},
	"rebuild": func(setup, filter, only string) (any, *envelope.Error) {
		return RunRebuild(RebuildFlags{From: setup, Confirm: true, RestoreFilter: filter, Only: only})
	},
	"restore": func(setup, filter, _ string) (any, *envelope.Error) {
		return RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true, RestoreFilter: filter})
	},
}

// keptBack runs a command and gives the top-level warnings of code about module.
func keptBack(t *testing.T, command, setup, filter, only, module string) (messages []string) {
	t.Helper()
	code := WarningRestoreEntriesNotSelected
	if filter == "" {
		code = WarningOnlySettingsLeftOut
	}
	withMockDriver(&mockDriver{}, func() {
		result, envErr := restoringCommands[command](setup, filter, only)
		if envErr != nil {
			t.Fatalf("%+v", envErr)
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var answer struct {
			Warnings []CommandWarning
			Apply    struct{ Warnings []CommandWarning } // the place of a rebuild
		}
		if err := json.Unmarshal(data, &answer); err != nil {
			t.Fatal(err)
		}
		for _, warning := range append(answer.Warnings, answer.Apply.Warnings...) {
			if warning.Code == code && warning.ModuleID == module {
				messages = append(messages, warning.Message)
			}
		}
	})
	return messages
}

// Whatever a selection of apps keeps back because of an exception of the catalogue is named
// with its reason in the answer of each command, once for each module.
func TestEachExceptionIsNamedByEachCommand(t *testing.T) {
	catalog, imported := exceptionsHere(t)
	former, err := modules.ReadFormerTargets(filepath.Join("..", "..", "..", formertargets.FormerFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(former.Exceptions) == 0 {
		t.Fatal("the catalogue has no exception")
	}
	for _, exception := range former.Exceptions {
		for _, fromModule := range []string{exception.Module, ""} {
			app := manifest.App{ID: "chosen-app", Refs: map[string]string{"windows": catalog[exception.Module].Matches.Winget[0]}}
			var entries []manifest.RestoreEntry
			var sets []string
			file, named := "{}", placesOf(exception.Target)
			if exception.ConfigSet != "" {
				if fromModule == "" {
					continue // a config set always names its module
				}
				named, sets = exception.ConfigSet, []string{exception.Module + "/" + exception.ConfigSet}
			} else {
				target := modules.FormerTarget{Type: "copy", Target: exception.Target}
				if strings.HasPrefix(exception.Target, `HKCU\`) {
					target.Type, file = "registry-import", registryFileOf(exception.Target)
				}
				if below, found := strings.CutPrefix(exception.Target, puttyKey+`\`); found {
					target.Target, file = puttyKey, registryFileOf(puttyKey, "Sessions", below)
				}
				entry := savedEntry(exception.Module, target)
				entry.FromModule = fromModule
				entries = append(entries, entry)
			}
			setup := writeSetup(t, app, entries, sets...)
			if len(entries) > 0 {
				putFile(t, filepath.Join(filepath.Dir(setup), entries[0].Source), file)
			}
			for command := range restoringCommands {
				for name, flags := range map[string][2]string{
					"filter": {exception.Module, ""}, "only, by app": {"", "chosen-app"}, "only, by module": {"", exception.Module},
				} {
					if command == "restore" && flags[1] != "" {
						continue // it has no --only
					}
					label := strings.Join([]string{command, name, exception.Module, named, "fromModule=" + fromModule}, " | ")
					*imported = nil
					messages := keptBack(t, command, setup, flags[0], flags[1], exception.Module)
					if len(messages) != 1 || strings.Count(messages[0], named+": "+exception.Reason) != 1 {
						t.Errorf("%s: warnings = %q", label, messages)
					}
					for _, other := range former.Exceptions {
						if other.Reason != exception.Reason && strings.Contains(strings.Join(messages, " "), other.Reason) {
							t.Errorf("%s: names %s too, which the save does not have", label, other.Target)
						}
					}
					for _, file := range *imported {
						if strings.Contains(file, "SshHost") || !strings.Contains(file, `PuTTY\Sessions]`) {
							t.Errorf("%s: imported %q", label, file)
						}
					}
				}
			}
		}
	}
}

// Only an entry of PuTTY, that names it or not, loses the two keys. The warning is one for
// both keys and both entries, and only when the saved file has a key.
func TestOnlyAnEntryOfPuTTYLosesItsKeys(t *testing.T) {
	entry := func(source, fromModule string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "registry-import", Source: "./configs/" + source, Target: puttyKey, FromModule: fromModule}
	}
	both := registryFileOf(puttyKey, "Sessions", "SshHostKeys", "SshHostCAs")
	for name, test := range map[string]struct {
		entries      []manifest.RestoreEntry
		file         string
		filter, only string
		warnings     int
		written      int  // the files that come, and
		whole        bool // whether the files have the keys
	}{
		"names PuTTY":                   {entries: []manifest.RestoreEntry{entry("putty/a.reg", "apps.putty")}, file: both, filter: "apps.putty", warnings: 1, written: 1},
		"names no module":               {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, filter: "apps.putty", warnings: 1, written: 1},
		"names no module, only":         {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, only: "apps.putty", warnings: 1, written: 1},
		"two entries":                   {entries: []manifest.RestoreEntry{entry("putty/a.reg", ""), entry("putty/b.reg", "apps.putty")}, file: both, filter: "apps.putty", warnings: 1, written: 0},
		"with the reserved word":        {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, filter: "apps.putty,_manifest", warnings: 1, written: 1},
		"with the reserved word, only":  {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, filter: "apps.putty,_manifest", only: "apps.putty", warnings: 1, written: 1},
		"the file has none of the keys": {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: registryFileOf(puttyKey, "Sessions", "SshHostKeys2"), filter: "apps.putty", written: 1, whole: true},
		"no selection":                  {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, written: 1, whole: true},
		"another app chosen":            {entries: []manifest.RestoreEntry{entry("putty/a.reg", "")}, file: both, filter: "apps.kvirc"},
		"of another module":             {entries: []manifest.RestoreEntry{entry("kvirc/a.reg", "apps.kvirc")}, file: both, filter: "_manifest,apps.putty", written: 1, whole: true},
		"of no module":                  {entries: []manifest.RestoreEntry{entry("own/a.reg", "")}, file: both, filter: "_manifest,apps.putty", written: 1, whole: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, imported := exceptionsHere(t)
			setup := writeSetup(t, manifest.App{ID: "putty", Refs: map[string]string{"windows": "SimonTatham.PuTTY"}}, test.entries)
			for _, entry := range test.entries {
				putFile(t, filepath.Join(filepath.Dir(setup), entry.Source), test.file)
			}
			archive := zipFolder(t, filepath.Dir(setup))
			for command := range restoringCommands {
				if command == "restore" && test.only != "" {
					continue // it has no --only
				}
				*imported = nil
				messages := keptBack(t, command, setup, test.filter, test.only, "apps.putty")
				if len(messages) != test.warnings {
					t.Errorf("%s: warnings = %q, want %d", command, messages, test.warnings)
				}
				for _, message := range messages {
					if strings.Count(message, `\SshHostKeys: `) != 1 || strings.Count(message, `\SshHostCAs: `) != 1 {
						t.Errorf("%s: %q does not name each key once", command, message)
					}
				}
				if command == "plan" || command == "apply --dry-run" {
					if len(*imported) != 0 {
						t.Errorf("%s wrote %q", command, *imported)
					}
				} else if len(*imported) != test.written {
					t.Errorf("%s: %d files written, want %d", command, len(*imported), test.written)
				}
				for _, file := range *imported {
					if strings.Contains(file, "SshHost") != test.whole {
						t.Errorf("%s: imported %q, want the keys = %v", command, file, test.whole)
					}
				}
			}
			for _, command := range []string{"plan", "rebuild"} {
				if messages := keptBack(t, command, archive, test.filter, test.only, "apps.putty"); len(messages) != test.warnings {
					t.Errorf("%s of the archive: warnings = %q, want %d", command, messages, test.warnings)
				}
			}
		})
	}
}

// A file that the preview cannot look at may have the keys, so both are named.
func TestKeysOfAFileThatCannotBeReadAreNamed(t *testing.T) {
	exceptionsHere(t)
	entry := manifest.RestoreEntry{Type: "registry-import", Source: "./configs/putty/a.reg", Target: puttyKey}
	setup := writeSetup(t, manifest.App{ID: "putty"}, []manifest.RestoreEntry{entry})
	if messages := keptBack(t, "plan", setup, "apps.putty", "", "apps.putty"); len(messages) != 0 {
		t.Errorf("a file that is missing gives %q", messages)
	}
	putFile(t, filepath.Join(filepath.Dir(setup), entry.Source, "inside"), "") // a folder in its place
	if messages := keptBack(t, "plan", setup, "apps.putty", "", "apps.putty"); len(messages) != 1 {
		t.Errorf("warnings = %q", messages)
	}
}
