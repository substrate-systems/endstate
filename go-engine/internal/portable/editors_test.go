// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func shippedCatalog(t *testing.T) Catalog {
	t.Helper()
	loaded, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return Catalog(loaded)
}

func putSettings(t *testing.T, home, name, content string) {
	t.Helper()
	path := filepath.Join(home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

// Each shipped editor carries its listed preferences from its Windows settings
// file to the file that its Linux package reads.
func TestShippedEditorsCarryPreferencesFromWindowsToLinux(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "") // of the shell
	catalog := shippedCatalog(t)
	family := `{
  // stays on Windows
  "editor.tabSize": 2,
  "editor.insertSpaces": false,
  "editor.wordWrap": "wordWrapColumn",
  "editor.minimap.enabled": false,
  "editor.formatOnSave": true,
  "editor.lineNumbers": "relative",
  "editor.fontSize": 15,
  "editor.renderWhitespace": "boundary",
  "files.autoSave": "onFocusChange",
  "terminal.integrated.defaultProfile.windows": "local-only",
}`
	familyWant := map[string]string{
		"editor.tabSize": `2`, "editor.insertSpaces": `false`, "editor.wordWrap": `"wordWrapColumn"`,
		"editor.minimap.enabled": `false`, "editor.formatOnSave": `true`, "editor.lineNumbers": `"relative"`,
		"editor.fontSize": `15`, "editor.renderWhitespace": `"boundary"`, "files.autoSave": `"onFocusChange"`,
	}
	zed := `{
  "tab_size": 2,
  "hard_tabs": false,
  "show_wrap_guides": false,
  "soft_wrap": "editor_width",
  "format_on_save": "modifications",
  "show_whitespaces": "boundary",
  "autosave": "on_focus_change",
  "buffer_font_size": 16.0, // Zed writes its font size with a fraction
  "relative_line_numbers": "enabled",
  "theme": "Gruvbox Dark",
  "base_keymap": "JetBrains",
  "vim_mode": true,
  "restore_on_startup": "last_workspace",
  "hover_popover_delay": 500,
  "ui_font_family": "local-only",
}`
	zedWant := map[string]string{
		"tab_size": `2`, "hard_tabs": `false`, "show_wrap_guides": `false`, "soft_wrap": `"editor_width"`,
		"format_on_save": `"modifications"`, "show_whitespaces": `"boundary"`, "autosave": `"on_focus_change"`,
		"buffer_font_size": `16`, "relative_line_numbers": `"enabled"`,
		"theme": `"Gruvbox Dark"`, "base_keymap": `"JetBrains"`, "vim_mode": `true`,
		"restore_on_startup": `"last_workspace"`, "hover_popover_delay": `500`,
	}

	for _, editor := range []struct {
		module, winget, driver, ref, windows, linux, source string
		want                                                map[string]string
	}{
		{"apps.vscode", "Microsoft.VisualStudioCode", "flatpak", "com.visualstudio.code",
			"AppData/Roaming/Code/User/settings.json", ".var/app/com.visualstudio.code/config/Code/User/settings.json", family, familyWant},
		{"apps.vscodium", "VSCodium.VSCodium", "flatpak", "com.vscodium.codium",
			"AppData/Roaming/VSCodium/User/settings.json", ".var/app/com.vscodium.codium/config/VSCodium/User/settings.json", family, familyWant},
		{"apps.cursor", "Anysphere.Cursor", "", "code-cursor",
			"AppData/Roaming/Cursor/User/settings.json", ".config/Cursor/User/settings.json", family, familyWant},
		{"apps.zed", "ZedIndustries.Zed", "flatpak", "dev.zed.Zed",
			"AppData/Roaming/Zed/settings.json", ".var/app/dev.zed.Zed/config/zed/settings.json", zed, zedWant},
	} {
		home := t.TempDir()
		putSettings(t, home, editor.windows, editor.source)
		source := []manifest.App{{ID: "editor", Installed: true, Refs: map[string]string{"windows": editor.winget}}}
		values, issues := catalog.Capture(home, "windows", source, nil)
		got := map[string]string{}
		for _, v := range values {
			got[v.ID] = string(v.Value)
		}
		if len(issues) != 0 || !maps.Equal(got, editor.want) {
			t.Fatalf("%s captured %v, issues %+v", editor.module, got, issues)
		}

		dest := []manifest.App{{ID: "editor", Driver: editor.driver, Refs: map[string]string{"linux": editor.ref}}}
		for _, obs := range catalog.InspectAll(home, "linux", dest, values) {
			if obs.Change == nil {
				t.Fatalf("%s: no change for %+v", editor.module, obs.Result)
			}
			if err := catalog.Execute(home, "linux", *obs.Change, false, false); err != nil {
				t.Fatalf("%s: write %s: %v", editor.module, obs.ID, err)
			}
		}
		data, err := os.ReadFile(filepath.Join(home, editor.linux))
		if err != nil {
			t.Fatalf("%s: %v", editor.module, err)
		}
		var written map[string]json.RawMessage
		if err := json.Unmarshal(data, &written); err != nil || len(written) != len(editor.want) {
			t.Fatalf("%s wrote %s (%v)", editor.module, data, err)
		}
		for key, value := range editor.want {
			if string(written[key]) != value {
				t.Fatalf("%s wrote %s = %s, want %s", editor.module, key, written[key], value)
			}
		}
	}
}

// A word that the module does not list, or a value of another shape, makes that
// key alone unreadable. Neither capture nor apply changes it.
func TestEditorValueOutsideTheListStaysAsItIs(t *testing.T) {
	catalog := shippedCatalog(t)
	home := t.TempDir()
	const windows = "AppData/Roaming/Zed/settings.json"
	const linux = ".var/app/dev.zed.Zed/config/zed/settings.json"
	putSettings(t, home, windows, `{"tab_size":4,"autosave":{"after_delay":{"milliseconds":500}},"soft_wrap":"column","buffer_font_size":14.5}`)
	source := []manifest.App{{ID: "editor", Installed: true, Refs: map[string]string{"windows": "ZedIndustries.Zed"}}}
	values, issues := catalog.Capture(home, "windows", source, nil)
	if len(issues) != 1 || issues[0].Reason != ReasonNotCarried || !slices.Equal(issues[0].IDs, []string{"autosave", "buffer_font_size", "soft_wrap"}) || len(values) != 1 || values[0].ID != "tab_size" {
		t.Fatalf("captured %+v, issues %+v", values, issues)
	}

	const kept = `{"autosave":{"after_delay":{"milliseconds":500}}}`
	putSettings(t, home, linux, kept)
	apps := []manifest.App{{ID: "editor", Driver: "flatpak", Refs: map[string]string{"linux": "dev.zed.Zed"}}}
	setting := manifest.PortableSetting{AppID: "editor", ModuleID: "apps.zed", ID: "autosave", SourceOS: "windows"}
	for value, reason := range map[string]string{
		`"off"`:                              "setting_unreadable",
		`"after_delay"`:                      "invalid_setting",
		`"../off"`:                           "invalid_setting",
		`{"after_delay":{"milliseconds":1}}`: "invalid_setting",
	} {
		setting.Value = json.RawMessage(value)
		r, change := catalog.Inspect(home, "linux", apps, setting)
		if change != nil || r.Status != "failed" || r.Reason != reason {
			t.Fatalf("%s: %+v", value, r)
		}
		forged := Change{Setting: setting, Binding: bindingFor(home, catalog["apps.zed"].PortableSettings["autosave"].Targets["linux"])}
		if err := catalog.Execute(home, "linux", forged, false, false); err == nil {
			t.Fatalf("%s was written", value)
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, linux)); err != nil || !bytes.Equal(data, []byte(kept)) {
		t.Fatalf("destination changed: %s (%v)", data, err)
	}
}

// VS Code is also known by its Nix package, which reads the person's own
// configuration directory and not the Flatpak's.
func TestNixCopyDoesNotReadTheFlatpakFile(t *testing.T) {
	catalog := shippedCatalog(t)
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	const inFlatpak, personal = ".var/app/com.visualstudio.code/config/Code/User/settings.json", ".config/Code/User/settings.json"
	putSettings(t, home, inFlatpak, `{"editor.tabSize":2}`)
	putSettings(t, home, personal, `{"editor.tabSize":5}`)
	nix := manifest.App{ID: "code-nix", Installed: true, Driver: "nix", Refs: map[string]string{"linux": "vscode"}}
	flatpak := manifest.App{ID: "code", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "com.visualstudio.code"}}
	if !slices.Contains(catalog["apps.vscode"].SourceIdentities(), modules.PackageIdentity("linux", nix.Driver, nix.Refs["linux"])) {
		t.Fatal("the Nix package is no longer known as VS Code, so this test proves nothing")
	}

	values, issues := catalog.Capture(home, "linux", []manifest.App{nix}, nil)
	if len(issues) != 0 || len(values) != 1 || string(values[0].Value) != "5" {
		t.Fatalf("the Nix package read %+v, issues %+v", values, issues)
	}
	for _, file := range []string{inFlatpak, personal} { // no copy has the newer file
		if err := os.Chtimes(filepath.Join(home, file), time.Unix(1, 0), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	values, issues = catalog.Capture(home, "linux", []manifest.App{nix, flatpak}, nil)
	if len(issues) != 1 || issues[0].Reason != ReasonTwoCopies || len(values) != 1 || values[0].AppID != "code" || string(values[0].Value) != "2" {
		t.Fatalf("the Flatpak file was not read: %+v, issues %+v", values, issues)
	}

	setting := manifest.PortableSetting{AppID: "code-nix", ModuleID: "apps.vscode", ID: "editor.tabSize", SourceOS: "windows", Value: json.RawMessage("4")}
	_, change := catalog.Inspect(home, "linux", []manifest.App{nix}, setting)
	if change == nil {
		t.Fatal("no change for the Nix package")
	}
	if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{inFlatpak: `{"editor.tabSize":2}`, personal: `{"editor.tabSize":4}`} {
		if data, err := os.ReadFile(filepath.Join(home, file)); err != nil || string(data) != want {
			t.Fatalf("%s holds %s (%v), want %s", file, data, err, want)
		}
	}
}

// capture --update carries an earlier value only when nothing was read: the app
// or its settings file is not there, or cannot be read. A file that was read and holds no value that the setting can
// carry retires it, so a destination never gets a preference the person left.
func TestEarlierPreferenceSurvivesOnlyAnUnreadSource(t *testing.T) {
	catalog := shippedCatalog(t)
	zed := manifest.App{ID: "zed", Installed: true, Refs: map[string]string{"windows": "ZedIndustries.Zed"}}
	gone, channel, otherSource := zed, zed, zed
	gone.Installed = false
	channel.Refs = map[string]string{"windows": "ZedIndustries.Zed.Preview"}
	otherSource.Refs = map[string]string{"windows": "Vendor.Other"}
	prior := []manifest.PortableSetting{{AppID: "zed", ModuleID: "apps.zed", ID: "autosave", SourceOS: "windows", Value: json.RawMessage(`"on_focus_change"`)}}

	for name, source := range map[string]struct {
		app      manifest.App
		file     string // empty: no settings file
		zero     bool   // a settings file of zero bytes
		survives bool
	}{
		"value in a form the setting does not carry": {app: zed, file: `{"autosave":{"after_delay":{"milliseconds":500}}}`},
		"word outside the list":                      {app: zed, file: `{"autosave":"later"}`},
		"the key twice":                              {app: zed, file: `{"autosave":"off","autosave":"off"}`},
		"the person removed the key":                 {app: zed, file: `{}`},
		"no settings file":                           {app: zed, survives: true},
		"a file of zero bytes":                       {app: zed, zero: true},
		"a file of comments":                         {app: zed, file: "// nothing\n/* here */\n"},
		"null":                                       {app: zed, file: "null\n"},
		"an empty list":                              {app: zed, file: "[ ]"},
		"a list with entries":                        {app: zed, file: `["off"]`, survives: true},
		"comments before a broken object":            {app: zed, file: "// x\n{", survives: true},
		"a file that does not parse":                 {app: zed, file: `{"autosave":`, survives: true},
		"the app is not installed":                   {app: gone, file: `{}`, survives: true},
		"another channel of the package":             {app: channel, file: `{}`},
		"a package the module does not name":         {app: otherSource, file: `{}`, survives: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			if source.file != "" || source.zero {
				putSettings(t, home, "AppData/Roaming/Zed/settings.json", source.file)
			}
			values, _ := catalog.Capture(home, "windows", []manifest.App{source.app}, prior)
			if source.survives != (len(values) == 1) || len(values) > 1 {
				t.Fatalf("captured %+v, want the earlier value kept: %v", values, source.survives)
			}
		})
	}
}

// The same holds for the INI and registry formats, and a preference that the
// catalogue no longer places on this system leaves the capture with a notice.
func TestEarlierPreferenceInOtherFormats(t *testing.T) {
	saved := readRegistry
	t.Cleanup(func() { readRegistry = saved })
	at := func(os, format string) map[string]modules.SettingTarget {
		return map[string]modules.SettingTarget{os: {Format: format, File: "app.ini", Section: "GUI", Key: "theme"}}
	}
	registry := map[string]modules.SettingTarget{"windows": {Format: "registry-dword", RegistryKey: `HKCU\Software\App`, Key: "theme"}}
	for name, source := range map[string]struct {
		targets  map[string]modules.SettingTarget
		file     string
		registry error
		kind     string
		survives bool
		reason   string
	}{
		"INI word outside the list":      {targets: at("windows", "ini"), file: "[GUI]\ntheme=solarized\n", reason: ReasonNotCarried},
		"INI file that does not parse":   {targets: at("windows", "ini"), file: "[GUI\n", survives: true, reason: ReasonUnreadable},
		"registry value of another type": {targets: registry, kind: "REG_SZ", reason: ReasonNotCarried},
		"registry that cannot be read":   {targets: registry, registry: errors.New("denied"), survives: true, reason: ReasonUnreadable},
		"no target on this system":       {targets: at("linux", "ini"), reason: ReasonUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			readRegistry = func(string, string) (registryvalue.Value, bool, bool, error) {
				return registryvalue.Value{Type: source.kind, Data: "1"}, true, true, source.registry
			}
			home := t.TempDir()
			if source.file != "" {
				putSettings(t, home, "app.ini", source.file)
			}
			def := modules.PortableSettingDef{Type: "boolean", Targets: source.targets}
			catalog := Catalog{"apps.app": {ID: "apps.app", Platforms: map[string]modules.PlatformVariant{"windows": {Class: "exact", Install: &modules.PlatformInstall{Ref: "app"}}}, PortableSettings: map[string]modules.PortableSettingDef{"theme": def}}}
			apps := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "app"}}}
			prior := []manifest.PortableSetting{{AppID: "app", ModuleID: "apps.app", ID: "theme", SourceOS: "windows", Value: json.RawMessage("true")}}
			values, issues := catalog.Capture(home, "windows", apps, prior)
			if source.survives != (len(values) == 1) || len(values) > 1 {
				t.Fatalf("captured %+v, want the earlier value kept: %v", values, source.survives)
			}
			if len(issues) != 1 || issues[0].Reason != source.reason || !slices.Equal(issues[0].IDs, []string{"theme"}) || issues[0].ModuleID != "apps.app" || source.survives != (len(issues[0].Kept) == 1) {
				t.Fatalf("issues %+v", issues)
			}
		})
	}
}

// Undo gives back the bytes that apply found: comments, trailing commas, key
// order, line endings and the spelling of a replaced number. Apply puts each
// added key on its own line in the file's own style.
func TestUndoGivesBackTheSettingsFileByteForByte(t *testing.T) {
	catalog := shippedCatalog(t)
	const linux = ".var/app/dev.zed.Zed/config/zed/settings.json"
	apps := []manifest.App{{ID: "editor", Driver: "flatpak", Refs: map[string]string{"linux": "dev.zed.Zed"}}}
	var settings []manifest.PortableSetting
	for _, s := range [][2]string{{"buffer_font_size", `14`}, {"tab_size", `4`}, {"hard_tabs", `true`}, {"soft_wrap", `"bounded"`}} {
		settings = append(settings, manifest.PortableSetting{AppID: "editor", ModuleID: "apps.zed", ID: s[0], SourceOS: "windows", Value: json.RawMessage(s[1])})
	}

	for name, file := range map[string]struct{ before, applied string }{
		"CRLF, comments, a trailing comma and a float": {
			"{\r\n  // chosen on this machine\r\n  \"theme\": \"local\",\r\n  \"buffer_font_size\": 16.0, // points\r\n  \"tab_size\": 8, // spaces\r\n}\r\n",
			"{\r\n  // chosen on this machine\r\n  \"theme\": \"local\",\r\n  \"buffer_font_size\": 14, // points\r\n  \"tab_size\": 4, // spaces\r\n  \"hard_tabs\": true,\r\n  \"soft_wrap\": \"bounded\",\r\n}\r\n",
		},
		"tabs and a comment after the last entry": {
			"{\n\t\"tab_size\": 8 // spaces\n}\n",
			"{\n\t\"tab_size\": 4, // spaces\n\t\"buffer_font_size\": 14,\n\t\"hard_tabs\": true,\n\t\"soft_wrap\": \"bounded\"\n}\n",
		},
		"a blank line before the closing brace": {
			"{\n  \"tab_size\": 8\n\n}",
			"{\n  \"tab_size\": 4,\n\n  \"buffer_font_size\": 14,\n  \"hard_tabs\": true,\n  \"soft_wrap\": \"bounded\"\n}",
		},
		"the closing brace after the last value": {
			"{\n  \"tab_size\": 8}",
			"{\n  \"tab_size\": 4,\n  \"buffer_font_size\": 14,\n  \"hard_tabs\": true,\n  \"soft_wrap\": \"bounded\"}",
		},
		"a block comment over two lines before the closing brace": {
			"{\n  \"tab_size\": 8 /* two\n  lines */}",
			"{\n  \"tab_size\": 4,\n  \"buffer_font_size\": 14,\n  \"hard_tabs\": true,\n  \"soft_wrap\": \"bounded\" /* two\n  lines */}",
		},
		"an empty object on one line": {
			"{}\n",
			"{\n    \"buffer_font_size\": 14,\n    \"tab_size\": 4,\n    \"hard_tabs\": true,\n    \"soft_wrap\": \"bounded\"}\n",
		},
		"an empty object with a comment": {
			"{\n  // nothing yet\n}\n",
			"{\n  // nothing yet\n    \"buffer_font_size\": 14,\n    \"tab_size\": 4,\n    \"hard_tabs\": true,\n    \"soft_wrap\": \"bounded\"\n}\n",
		},
		"a file written on one line": {
			`{"theme":"local","tab_size":8}`,
			`{"theme":"local","tab_size":4,"buffer_font_size":14,"hard_tabs":true,"soft_wrap":"bounded"}`,
		},
		"no file": {
			"",
			"{\n    \"buffer_font_size\": 14,\n    \"tab_size\": 4,\n    \"hard_tabs\": true,\n    \"soft_wrap\": \"bounded\"\n}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, linux)
			if file.before != "" {
				putSettings(t, home, linux, file.before)
			}
			changes := applyAll(t, catalog, home, apps, settings)
			if data, err := os.ReadFile(path); err != nil || string(data) != file.applied {
				t.Fatalf("applied %q (%v)\nwant    %q", data, err, file.applied)
			}
			undoAll(t, catalog, home, changes)
			data, err := os.ReadFile(path)
			if file.before == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("undo left the file that apply created: %q (%v)", data, err)
				}
			} else if err != nil || string(data) != file.before {
				t.Fatalf("undone %q (%v)\nwant   %q", data, err, file.before)
			}
		})
	}

	// What the person writes after apply stays: a later key, and the comments
	// above the key that undo removes. A comment on that key's own line leaves
	// with it and never leaves half a comment behind.
	for name, file := range map[string]struct{ edited, undone string }{
		"a later key": {
			"{\n  \"theme\": \"local\", // keep\n  \"tab_size\": 4,\n  \"added\": 1\n}\n",
			"{\n  \"theme\": \"local\", // keep\n  \"added\": 1\n}\n",
		},
		"comments above and beside the added key": {
			"{\n  \"theme\": \"local\",\n  // above\n  /* two\n  lines */ \"tab_size\": 4\n}\n",
			"{\n  \"theme\": \"local\"\n  // above\n}\n",
		},
	} {
		home := t.TempDir()
		putSettings(t, home, linux, "{\n  \"theme\": \"local\" // keep\n}\n")
		changes := applyAll(t, catalog, home, apps, settings[1:2])
		putSettings(t, home, linux, file.edited)
		undoAll(t, catalog, home, changes)
		if data, err := os.ReadFile(filepath.Join(home, linux)); err != nil || string(data) != file.undone {
			t.Fatalf("%s: undone %q (%v)\nwant   %q", name, data, err, file.undone)
		}
	}
}

// applyAll writes every setting and returns the changes as undo reads them back
// from the run record.
func applyAll(t *testing.T, catalog Catalog, home string, apps []manifest.App, settings []manifest.PortableSetting) []Change {
	t.Helper()
	var changes []Change
	for _, obs := range catalog.InspectAll(home, "linux", apps, settings) {
		if obs.Change == nil {
			t.Fatalf("no change for %+v", obs.Result)
		}
		changes = append(changes, *obs.Change)
	}
	record, err := json.Marshal(changes)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range changes {
		if err := catalog.Execute(home, "linux", change, false, false); err != nil {
			t.Fatalf("write %s: %v", change.Setting.ID, err)
		}
	}
	var recorded []Change
	if err := json.Unmarshal(record, &recorded); err != nil {
		t.Fatal(err)
	}
	return recorded
}

func undoAll(t *testing.T, catalog Catalog, home string, changes []Change) {
	t.Helper()
	for i := len(changes) - 1; i >= 0; i-- {
		if err := catalog.Execute(home, "linux", changes[i], true, false); err != nil {
			t.Fatalf("undo %s: %v", changes[i].Setting.ID, err)
		}
	}
}
