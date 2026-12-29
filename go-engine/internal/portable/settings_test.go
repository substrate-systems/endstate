// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func TestTransferCapturesOnlyDeclaredValuesAndUndoesOneKey(t *testing.T) {
	home := t.TempDir()
	const mod = "apps.editor"
	const key = "wrap"
	def := modules.PortableSettingDef{Type: "boolean", Targets: map[string]modules.SettingTarget{
		"windows": {File: "origin.json", Key: "softWrap", Format: "jsonc"},
		"linux":   {File: "dest.json", Key: "lineWrap", Format: "jsonc"},
	}}
	catalog := Catalog{mod: {ID: mod, Matches: modules.MatchCriteria{Winget: []string{"Example.Editor"}}, Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: "editor"}}}, PortableSettings: map[string]modules.PortableSettingDef{key: def}}}
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("origin.json", `{"softWrap":true,"other":"local-only"}`)
	src := []manifest.App{{ID: "editor", Installed: true, Refs: map[string]string{"windows": "Example.Editor"}}}
	values, issues := catalog.Capture(home, "windows", src, nil)
	raw, _ := json.Marshal(values)
	if len(issues) != 0 || len(values) != 1 || string(values[0].Value) != "true" || bytes.Contains(raw, []byte("local-only")) {
		t.Fatalf("unexpected capture %s (%v)", raw, issues)
	}
	apps := modules.ResolveAppsForHost(catalog, src, nil, "linux").Apps
	r, c := catalog.Inspect(home, "linux", apps, values[0])
	if r.Status != "drift" || c == nil || !c.Created {
		t.Fatalf("expected missing file, got %+v", r)
	}
	if err := catalog.Execute(home, "linux", *c, false, false); err != nil {
		t.Fatal(err)
	}
	write("dest.json", `{/* keep */"other":25,"lineWrap":false}`)
	if err := catalog.Execute(home, "linux", *c, true, false); err == nil {
		t.Fatal("overwrote intervening edit")
	}
	write("dest.json", `{/* keep */"other":25,"lineWrap":true}`)
	if err := catalog.Execute(home, "linux", *c, true, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, "dest.json"))
	if err != nil || !bytes.Contains(data, []byte("keep")) || !bytes.Contains(data, []byte("25")) || bytes.Contains(data, []byte("lineWrap")) {
		t.Fatalf("undo affected another key: %s (%v)", data, err)
	}
	for _, value := range []string{`"true"`, `null`, `42`} {
		invalid := values[0]
		invalid.Value = json.RawMessage(value)
		if r, c := catalog.Inspect(home, "linux", apps, invalid); r.Status != "failed" || c != nil {
			t.Fatalf("accepted %s", value)
		}
	}
	apps[0].Substitute = true
	if _, c := catalog.Inspect(home, "linux", apps, values[0]); c != nil {
		t.Fatal("transferred preferences to a substitute")
	}
}

func TestZedReturnTransferKeepsFalseAndPreservesUnrelatedWindowsEdits(t *testing.T) {
	modulesByID, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	catalog := Catalog(modulesByID)
	home := t.TempDir()
	put := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := []manifest.App{{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "dev.zed.Zed"}}}
	put(filepath.Join(home, ".var/app/dev.zed.Zed/config/zed/settings.json"),
		`{"hard_tabs":false,"tab_size":2,"show_wrap_guides":true,"ui_font_family":"local"}`)
	values, problems := catalog.Capture(home, "linux", source, nil)
	if len(problems) != 0 || len(values) != 3 {
		t.Fatalf("capture: %+v, issues: %+v", values, problems)
	}
	dest := filepath.Join(home, "AppData/Roaming/Zed/settings.json")
	put(dest, `{"tab_size":8}`)
	apps := modules.ResolveAppsForHost(catalog, source, nil, "windows").Apps
	changes := catalog.InspectAll(home, "windows", apps, values)
	for _, obs := range changes {
		if obs.Change == nil {
			t.Fatalf("missing Windows change: %+v", obs.Result)
		}
		if err := catalog.Execute(home, "windows", *obs.Change, false, false); err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]any {
		t.Helper()
		data, err := os.ReadFile(dest)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); len(got) != 3 || got["hard_tabs"] != false || got["tab_size"] != float64(2) || got["show_wrap_guides"] != true {
		t.Fatalf("transferred preferences: %v", got)
	}
	put(dest, `{"tab_size":2,"hard_tabs":false,"show_wrap_guides":true,"theme":"new"}`)
	for i := len(changes) - 1; i >= 0; i-- {
		if err := catalog.Execute(home, "windows", *changes[i].Change, true, false); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(); len(got) != 2 || got["tab_size"] != float64(8) || got["theme"] != "new" {
		t.Fatalf("after undo: %v", got)
	}
}

func TestExclusiveHandlersRespectMissingAppsCompetingClaimsAndScopedUpdates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows path is not a Linux configuration directory")
	}
	home := t.TempDir()
	data := filepath.Join(home, "data")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", data)
	if err := os.MkdirAll(filepath.Join(data, "applications"), 0700); err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{}
	var apps []manifest.App
	var settings []manifest.PortableSetting
	for _, id := range []string{"first", "second"} {
		target := modules.SettingTarget{Format: "xdg-default", Key: "x-scheme-handler/https", Handler: id + ".desktop"}
		catalog[id] = &modules.Module{ID: id, Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: id}}}, PortableSettings: map[string]modules.PortableSettingDef{"web": {Type: "default-handler", Targets: map[string]modules.SettingTarget{"linux": target}}}}
		apps = append(apps, manifest.App{ID: id, Installed: true, Refs: map[string]string{"linux": id}})
		settings = append(settings, manifest.PortableSetting{AppID: id, ModuleID: id, ID: "web", SourceOS: "linux", Value: json.RawMessage("true")})
	}
	if o := catalog.InspectAll(home, "linux", apps, settings); o[0].Change != nil || o[0].Reason != "handler_unavailable" {
		t.Fatalf("missing desktop entry: %+v", o)
	}
	for _, app := range apps {
		if err := os.WriteFile(filepath.Join(data, "applications", app.ID+".desktop"), []byte("[Desktop Entry]\nType=Application\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range catalog.InspectAll(home, "linux", apps, settings) {
		if o.Change != nil || o.Reason != "conflicting_handlers" {
			t.Fatalf("input order picked a winner: %+v", o)
		}
	}
	// The desktop's file is there and names no default for the first app.
	putSettings(t, home, "config/mimeapps.list", "[Default Applications]\n")
	updated, issues := catalog.Capture(home, "linux", apps[:1], settings)
	if len(issues) != 1 || issues[0].Reason != ReasonNoCopy || len(updated) != 1 || updated[0].AppID != "second" {
		t.Fatalf("update retained a cleared default or lost an unselected app: %+v %+v", updated, issues)
	}
}

// Windows keeps the choice of the default browser itself. The uninstall entry that the module
// recognises is enough to say which app it is, and a browser that is not the default has nothing to
// report.
func TestADefaultBrowserNeedsNoPackage(t *testing.T) {
	saved := readRegistry
	t.Cleanup(func() { readRegistry = saved })
	const module = "apps.browser"
	web := func(scheme string) modules.PortableSettingDef {
		return modules.PortableSettingDef{Type: "default-handler", Targets: map[string]modules.SettingTarget{"windows": {Format: "url-choice", Key: scheme, Handler: "ExampleHTML"}}}
	}
	catalog := Catalog{module: {ID: module, Matches: modules.MatchCriteria{Winget: []string{"Example.Browser"}, UninstallDisplayName: []string{"^Example Browser"}},
		PortableSettings: map[string]modules.PortableSettingDef{"default.http": web("http"), "default.https": web("https")}}}
	listed := manifest.App{ID: "example-browser", DisplayName: "Example Browser", Installed: true}
	unnamed := listed
	unnamed.ID = "" // of an uninstall list that the save does not have
	both := `[{"appId":"example-browser","moduleId":"apps.browser","id":"default.http","sourceOs":"windows","value":true},{"appId":"example-browser","moduleId":"apps.browser","id":"default.https","sourceOs":"windows","value":true}]`
	ids := []string{"default.http", "default.https"}
	for name, test := range map[string]struct {
		app    manifest.App
		choice string
		err    error
		prior  bool // an earlier save has both preferences
		want   string
		unread string
	}{
		"the default":                          {app: listed, choice: "ExampleHTML", want: both},
		"another browser is the default":       {app: listed, choice: "OtherHTML", want: "null"},
		"the choice cannot be read":            {app: listed, err: errors.New("access is denied"), want: "null", unread: ReasonUnreadable},
		"the default, and no row for the app":  {app: unnamed, choice: "ExampleHTML", want: "null", unread: ReasonNoIdentity},
		"not the default, no row for the app":  {app: unnamed, choice: "OtherHTML", want: "null"},
		"an update that has no row for it":     {app: unnamed, choice: "OtherHTML", prior: true, want: both, unread: ReasonNoCopy},
		"an update with another default":       {app: listed, choice: "OtherHTML", prior: true, want: "null"},
		"another program with a similar title": {app: manifest.App{ID: "other", DisplayName: "An Example Browser", Installed: true}, choice: "ExampleHTML", want: "null"},
	} {
		t.Run(name, func(t *testing.T) {
			readRegistry = func(string, string) (registryvalue.Value, bool, bool, error) {
				return registryvalue.Value{Type: "REG_SZ", Data: test.choice}, true, true, test.err
			}
			var prior []manifest.PortableSetting
			if test.prior {
				if err := json.Unmarshal([]byte(both), &prior); err != nil {
					t.Fatal(err)
				}
			}
			values, unread := catalog.Capture(t.TempDir(), "windows", []manifest.App{test.app}, prior)
			if got, err := json.Marshal(values); err != nil || string(got) != test.want {
				t.Errorf("captured %s (%v), want %s", got, err, test.want)
			}
			if test.unread == "" && len(unread) != 0 || test.unread != "" && (len(unread) != 1 || unread[0].Reason != test.unread || !slices.Equal(unread[0].IDs, ids)) {
				t.Errorf("not read: %+v, want %q", unread, test.unread)
			}
			// The same app on this computer still owns the choice when the save comes back.
			if len(values) > 0 && !test.prior {
				value := values[0]
				if got, change := catalog.Inspect(t.TempDir(), "windows", []manifest.App{test.app}, value); got.Status != "present" || change != nil {
					t.Errorf("a run says %+v", got)
				}
				readRegistry = func(string, string) (registryvalue.Value, bool, bool, error) {
					return registryvalue.Value{Type: "REG_SZ", Data: "OtherHTML"}, true, true, nil
				}
				if got, change := catalog.Inspect(t.TempDir(), "windows", []manifest.App{test.app}, value); got.Reason != "choose_in_system_settings" || change != nil {
					t.Errorf("with another default a run says %+v", got)
				}
				if got := catalog.InspectNew("windows", []manifest.App{test.app}, []manifest.PortableSetting{value}); got[0].Reason != "choose_in_system_settings" {
					t.Errorf("a plan for another computer says %+v", got[0])
				}
			}
		})
	}
}

func TestTransferOmitsHardwareNamesAndKeepsLaterRouteEdits(t *testing.T) {
	home := t.TempDir()
	target := modules.SettingTarget{Format: "alsa-device", File: "player.conf", Section: "Audio", Key: "route", ActivateKey: "sink", ActivateValue: "direct"}
	const module = "apps.player"
	def := modules.PortableSettingDef{Type: "direct-playback", Targets: map[string]modules.SettingTarget{"linux": target}}
	catalog := Catalog{module: {ID: module, Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: "player"}}}, PortableSettings: map[string]modules.PortableSettingDef{"playback": def}}}
	path := filepath.Join(home, target.File)
	data := []byte("[Audio]\nsink=direct\nroute=\"hw:Original,0\"\nother=keep\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	apps := []manifest.App{{ID: "player", Installed: true, Refs: map[string]string{"linux": "player"}}}
	settings, issues := catalog.Capture(home, "linux", apps, nil)
	if len(issues) != 0 || len(settings) != 1 || string(settings[0].Value) != "true" {
		t.Fatalf("capture %+v, issues %+v", settings, issues)
	}
	settings[0].Value = json.RawMessage(`"hw:Original,0"`)
	if r, c := catalog.Inspect(home, "linux", apps, settings[0]); c != nil || r.Reason != "invalid_setting" {
		t.Fatal("the transfer selected the output")
	}
	settings[0].Value = json.RawMessage("true")
	before := playbackRoute{}.encode()
	change := Change{Binding: binding(target), Previous: before, Setting: settings[0], PlaybackDevice: "hw:Replacement,0"}
	if err := catalog.Execute(home, "linux", change, true, false); err == nil {
		t.Fatal("undo overwrote another device")
	}
	change.PlaybackDevice = "hw:Original,0"
	if err := catalog.Execute(home, "linux", change, true, false); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != "[Audio]\nother=keep\n" {
		t.Fatalf("undo affected another key: %s (%v)", after, err)
	}

	// A section that apply added leaves with its two keys.
	saved := SoundRoot
	t.Cleanup(func() { SoundRoot = saved })
	SoundRoot = t.TempDir()
	if err := os.MkdirAll(filepath.Join(SoundRoot, "card0", "pcm0p"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(SoundRoot, "card0", "id"), []byte("Original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const other = "[Other]\nx=1"
	if err := os.WriteFile(path, []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	apps[0].PlaybackDevice = "hw:Original,0"
	r, added := catalog.Inspect(home, "linux", apps, settings[0])
	if added == nil {
		t.Fatalf("no change: %+v", r)
	}
	for _, undo := range []bool{false, true} {
		if err := catalog.Execute(home, "linux", *added, undo, false); err != nil {
			t.Fatal(err)
		}
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != other {
		t.Fatalf("undo left %q (%v)", after, err)
	}
}

// XDG allows a config root outside HOME; a default handler there must still be
// read for planning instead of reporting the setting as unreadable.
func TestDefaultHandlerFollowsAnXDGConfigRootOutsideHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows path is not a Linux configuration directory")
	}
	home, config, data := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", data)
	if err := os.MkdirAll(filepath.Join(data, "applications"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "applications", "browser.desktop"), []byte("[Desktop Entry]\nType=Application\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := modules.SettingTarget{Format: "xdg-default", Key: "x-scheme-handler/https", Handler: "browser.desktop"}
	catalog := Catalog{"browser": {ID: "browser", Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: "browser"}}}, PortableSettings: map[string]modules.PortableSettingDef{"web": {Type: "default-handler", Targets: map[string]modules.SettingTarget{"linux": target}}}}}
	apps := []manifest.App{{ID: "browser", Installed: true, Refs: map[string]string{"linux": "browser"}}}
	setting := manifest.PortableSetting{AppID: "browser", ModuleID: "browser", ID: "web", SourceOS: "linux", Value: json.RawMessage("true")}
	r, change := catalog.Inspect(home, "linux", apps, setting)
	if change == nil || r.Reason != "" {
		t.Fatalf("handler outside HOME was not planned: %+v", r)
	}
	if at, err := catalog.Destination(home, "linux", *change); err != nil || at.File != filepath.Join(config, "mimeapps.list") {
		t.Errorf("the change goes to %+v, %v", at, err)
	}
}

// A guard asks for the one place that a change writes, and has to get the file that
// Execute then writes, in the directory of the copy that the change is for.
func TestDestinationIsWhatExecuteWrites(t *testing.T) {
	catalog := shippedCatalog(t)
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.vscode", ID: "editor.tabSize", SourceOS: "windows", Value: json.RawMessage("3")}
	for copied, want := range map[string]string{
		"":         ".var/app/com.visualstudio.code/config/Code/User/settings.json",
		"dnf:code": ".config/Code/User/settings.json",
	} {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		apps := []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "com.visualstudio.code"}, Copy: manifest.InstalledCopy{Package: copied}}}
		_, change := catalog.Inspect(home, "linux", apps, setting)
		if change == nil {
			t.Fatalf("%q: nothing to change", copied)
		}
		at, err := catalog.Destination(home, "linux", *change)
		if err != nil || at != (Destination{File: filepath.Join(home, filepath.FromSlash(want))}) {
			t.Fatalf("%q: the change goes to %+v, %v", copied, at, err)
		}
		if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(at.File); err != nil {
			t.Errorf("%q: Execute wrote another file: %v", copied, err)
		}
		change.Binding = "another place"
		if at, err := catalog.Destination(home, "linux", *change); err == nil {
			t.Errorf("%q: a change without a place goes to %+v", copied, at)
		}
	}
	target := modules.SettingTarget{Format: "registry-dword", RegistryKey: `HKCU\Software\Editor`, Key: "Wrap"}
	registry := Catalog{"editor": {ID: "editor", PortableSettings: map[string]modules.PortableSettingDef{"wrap": {Type: "integer", Targets: map[string]modules.SettingTarget{"windows": target}}}}}
	change := Change{Setting: manifest.PortableSetting{ModuleID: "editor", ID: "wrap"}, Binding: binding(target)}
	if at, err := registry.Destination(t.TempDir(), "windows", change); err != nil || at != (Destination{RegistryKey: target.RegistryKey, RegistryValue: target.Key}) {
		t.Errorf("the registry change goes to %+v, %v", at, err)
	}
}

// An undo record of v2.36.0 names its file by a hash of the target as that
// version wrote it. The same file must still be found, or the run can no longer
// be undone.
func TestUndoRecordsOfTheReleasedVersionStillMatch(t *testing.T) {
	catalog := shippedCatalog(t)
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	mimeapps, err := json.Marshal(filepath.Join(home, ".config", "mimeapps.list"))
	if err != nil {
		t.Fatal(err)
	}
	const strawberry = ".var/app/org.strawberrymusicplayer.strawberry/config/strawberry/strawberry.conf"
	for _, record := range []struct{ module, id, target, file, applied, value, previous, undone string }{
		{"apps.zed", "tab_size", `{"format":"jsonc","file":".var/app/dev.zed.Zed/config/zed/settings.json","key":"tab_size"}`,
			".var/app/dev.zed.Zed/config/zed/settings.json", `{"tab_size": 2}`, "2", "8", `{"tab_size": 8}`},
		{"apps.vscodium", "editor.fontSize", `{"format":"jsonc","file":".var/app/com.vscodium.codium/config/VSCodium/User/settings.json","key":"editor.fontSize"}`,
			".var/app/com.vscodium.codium/config/VSCodium/User/settings.json", `{"editor.fontSize": 18}`, "18", "14", `{"editor.fontSize": 14}`},
		{"apps.strawberry", "audio.fadeout", `{"format":"ini","file":"` + strawberry + `","section":"Backend","key":"fadeout_enabled"}`,
			strawberry, "[Backend]\nfadeout_enabled=true\n", "true", "false", "[Backend]\nfadeout_enabled=false\n"},
		{"apps.firefox", "default.http", `{"format":"xdg-default","file":` + string(mimeapps) + `,"key":"x-scheme-handler/http","handler":"org.mozilla.firefox.desktop"}`,
			".config/mimeapps.list", "[Default Applications]\nx-scheme-handler/http=org.mozilla.firefox.desktop;\n", "true", `"other.desktop"`, "[Default Applications]\nx-scheme-handler/http=other.desktop\n"},
	} {
		putSettings(t, home, record.file, record.applied)
		change := Change{
			Setting:  manifest.PortableSetting{AppID: "app", ModuleID: record.module, ID: record.id, SourceOS: "linux", Value: json.RawMessage(record.value)},
			Previous: json.RawMessage(record.previous),
			Binding:  fmt.Sprintf("%x", sha256.Sum256([]byte(record.target))),
		}
		if err := catalog.Execute(home, "linux", change, true, false); err != nil {
			t.Errorf("%s %s: %v", record.module, record.id, err)
			continue
		}
		if data, _ := os.ReadFile(filepath.Join(home, record.file)); string(data) != record.undone {
			t.Errorf("%s %s: undo left %q", record.module, record.id, data)
		}
	}
}

// Under another XDG_CONFIG_HOME an undo waits for the directory of the run. A
// record of v2.36.0 does not say that the directory is the reason, so its undo
// closes, as that version closed it.
func TestUndoUnderAnotherConfigurationDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows path is not a Linux configuration directory")
	}
	catalog, home := shippedCatalog(t), t.TempDir()
	apps := []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "com.visualstudio.code"}, Copy: manifest.InstalledCopy{Package: "dnf:code"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.vscode", ID: "editor.tabSize", SourceOS: "windows", Value: json.RawMessage("3")}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	_, change := catalog.Inspect(home, "linux", apps, setting)
	if change == nil {
		t.Fatal("nothing to change")
	}
	if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if err := catalog.Execute(home, "linux", *change, true, true); !errors.Is(err, ErrElsewhere) {
		t.Errorf("a record with its place: %v", err)
	}
	change.Place = ""
	if err := catalog.Execute(home, "linux", *change, true, true); !errors.Is(err, ErrRetired) {
		t.Errorf("a record of v2.36.0: %v", err)
	}
}

// A file that does not parse says nothing about the value in it. Undo reports an
// error that keeps the run open, not a change by the person that closes it.
func TestUndoOfAFileThatDoesNotParseIsNotAConflict(t *testing.T) {
	catalog := shippedCatalog(t)
	for _, app := range []struct {
		module, ref, id, value, file string
		broken                       []string
	}{
		{"apps.vscode", "com.visualstudio.code", "editor.tabSize", "2", ".var/app/com.visualstudio.code/config/Code/User/settings.json", []string{`{"editor.tabSize":`, `["editor.tabSize"]`}},
		{"apps.keepassxc", "org.keepassxc.KeePassXC", "appearance.compact", "true", ".var/app/org.keepassxc.KeePassXC/config/keepassxc/keepassxc.ini", []string{"[GUI\nCompactMode=true\n"}},
	} {
		home := t.TempDir()
		apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": app.ref}}}
		_, change := catalog.Inspect(home, "linux", apps, manifest.PortableSetting{AppID: "app", ModuleID: app.module, ID: app.id, SourceOS: "windows", Value: json.RawMessage(app.value)})
		if change == nil {
			t.Fatalf("%s: nothing to apply", app.module)
		}
		if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
			t.Fatal(err)
		}
		for _, broken := range app.broken {
			putSettings(t, home, app.file, broken)
			if err := catalog.Execute(home, "linux", *change, true, true); err == nil || IsConflict(err) {
				t.Errorf("%s with %q: %v", app.module, broken, err)
			}
		}
	}
}

// On image-based Linux desktops /home is a link to /var/home. A preference file
// under such a home must stay readable and writable, while a link at or below
// the preference's own path keeps being refused.
func TestSettingsWorkThroughLinkedHomeAncestryButNotLinksBelowIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows rule refuses every reparse point")
	}
	realParent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(realParent, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realParent, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	home := filepath.Join(link, "home")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "") // of the shell

	const mod = "apps.editor"
	def := modules.PortableSettingDef{Type: "boolean", Targets: map[string]modules.SettingTarget{
		"linux": {File: ".config/editor/settings.json", Key: "wrap", Format: "jsonc"},
	}}
	catalog := Catalog{mod: {ID: mod, Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: "editor", Driver: "flatpak"}}}, PortableSettings: map[string]modules.PortableSettingDef{"size": def}}}
	apps := []manifest.App{{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "editor"}}}
	setting := manifest.PortableSetting{AppID: "editor", ModuleID: mod, ID: "size", SourceOS: "linux", Value: json.RawMessage("true")}

	result, change := catalog.Inspect(home, "linux", apps, setting)
	if result.Status != "drift" || change == nil {
		t.Fatalf("inspect through a linked home ancestor = %+v", result)
	}
	if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
		t.Fatalf("write through a linked home ancestor: %v", err)
	}
	if written, err := os.ReadFile(filepath.Join(realParent, "home", ".config", "editor", "settings.json")); err != nil || !bytes.Contains(written, []byte(`"wrap"`)) {
		t.Fatalf("written file = %q, %v", written, err)
	}
	if err := catalog.Execute(home, "linux", *change, true, false); err != nil {
		t.Fatalf("undo through a linked home ancestor: %v", err)
	}

	// A link inside home, on the preference's own path, is still refused.
	elsewhere := t.TempDir()
	if err := os.RemoveAll(filepath.Join(realParent, "home", ".config")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(realParent, "home", ".config")); err != nil {
		t.Fatal(err)
	}
	if result, change := catalog.Inspect(home, "linux", apps, setting); result.Status != "failed" || change != nil {
		t.Fatalf("a link below home was followed: %+v", result)
	}
}

// An app from its maker's site keeps its settings where its package does. So an installed one owns
// the preferences that a save has for it, and one that is not there owns none.
func TestAnInstalledAppWithoutAPackageOwnsItsPreferences(t *testing.T) {
	file := func(path string) modules.SettingTarget {
		return modules.SettingTarget{Format: "jsonc", File: path, Key: "tabs"}
	}
	catalog := Catalog{"apps.tuner": {ID: "apps.tuner", Matches: modules.MatchCriteria{Winget: []string{"Vendor.Tuner"}, UninstallDisplayName: []string{"^Example Tuner"}},
		PortableSettings: map[string]modules.PortableSettingDef{"tabs": {Type: "boolean", Targets: map[string]modules.SettingTarget{
			"windows": file("AppData/Roaming/tuner/s.json"), "linux": file(".config/tuner/s.json"),
		}}}}}
	app := manifest.App{ID: "tuner", DisplayName: "Example Tuner 4.6", Installed: true}
	saved := manifest.PortableSetting{AppID: "tuner", ModuleID: "apps.tuner", ID: "tabs", SourceOS: "windows", Value: []byte("true")}
	for name, test := range map[string]struct {
		platform string
		change   func(*manifest.App)
		owns     bool
	}{
		"installed":                      {platform: "windows", owns: true},
		"not installed":                  {platform: "windows", change: func(app *manifest.App) { app.Installed = false }},
		"another name":                   {platform: "windows", change: func(app *manifest.App) { app.DisplayName = "My Example Tuner" }},
		"a package that no module names": {platform: "windows", owns: true, change: func(app *manifest.App) { app.Refs = map[string]string{"windows": "Other.Tuner"} }},
		"such a package with more in its name": {platform: "windows", change: func(app *manifest.App) {
			app.DisplayName, app.Refs = "Example Tuner Pro", map[string]string{"windows": "Other.Tuner"}
		}},
		"on Linux": {platform: "linux"},
	} {
		t.Run(name, func(t *testing.T) {
			app := app
			if test.change != nil {
				test.change(&app)
			}
			home := t.TempDir()
			putSettings(t, home, catalog["apps.tuner"].PortableSettings["tabs"].Targets[test.platform].File, `{"tabs":false}`)
			got, change := catalog.Inspect(home, test.platform, []manifest.App{app}, saved)
			if (change != nil) != test.owns || !test.owns && got.Reason != "setting_owner_unavailable" {
				t.Errorf("%+v, a change: %v", got, change != nil)
			}
		})
	}
}
