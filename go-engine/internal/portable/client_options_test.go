// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// TestOptionsInOneJSONFile takes single preferences out of a file that also holds
// places, tokens and passwords, and adds them to the file of the same app on Linux.
func TestOptionsInOneJSONFile(t *testing.T) {
	for module, app := range map[string]struct {
		winget, flatpak, windows, linux, source string
		closed                                  string
		want                                    map[string]string
	}{
		"apps.losslesscut": {"ch.LosslessCut", "no.mifi.losslesscut",
			"AppData/Roaming/LosslessCut/config.json", ".var/app/no.mifi.losslesscut/config/LosslessCut/config.json",
			`{
	"version": 1,
	"captureFormat": "png",
	"customFfPath": "C:\\local-only",
	"recentCustomOutDirs": ["C:\\local-only"],
	"outSegTemplate": "local-only",
	"keyBindings": [{"keys": "KeyQ", "action": "togglePlayResetSpeed"}],
	"keyboardSeekSpeed2": 15,
	"keyframeCut": false,
	"language": "local-only",
	"theme": "dark",
	"windowBounds": {"x": 1, "y": 2, "width": 3, "height": 4}
}`, "LosslessCut.exe,losslesscut",
			map[string]string{"captureFormat": `"png"`, "keyboardSeekSpeed2": `15`, "keyframeCut": `false`, "theme": `"dark"`}},
		"apps.transmission": {"Transmission.Transmission", "com.transmissionbt.Transmission",
			"AppData/Local/transmission/settings.json", ".var/app/com.transmissionbt.Transmission/config/transmission/settings.json",
			`{
    "alt-speed-down": 77,
    "blocklist-url": "local-only",
    "download-dir": "C:/local-only",
    "encryption": 2,
    "peer-port": 51413,
    "remote-session-password": "local-only",
    "rpc-password": "local-only",
    "script-torrent-done-filename": "local-only",
    "sort-mode": "sort-by-size",
    "speed-limit-down-enabled": true
}`, "transmission-qt.exe,transmission-daemon.exe,transmission-gt*,transmission-qt",
			map[string]string{"alt-speed-down": `77`, "encryption": `2`, "sort-mode": `"sort-by-size"`, "speed-limit-down-enabled": `true`}},
		"apps.marktext": {"MarkText.MarkText", "com.github.marktext.marktext",
			"AppData/Roaming/marktext/preferences.json", ".var/app/com.github.marktext.marktext/config/marktext/preferences.json",
			`{
	"codeFontFamily": "local-only",
	"customCss": "local-only",
	"defaultDirectoryToOpen": "C:\\local-only",
	"editorLineWidth": "80ch",
	"fontSize": 18,
	"lineHeight": 1.6,
	"plantumlServer": "https://local-only.invalid",
	"startUpAction": "folder",
	"theme": "tokyo-night",
	"trimTrailingNewline": 1,
	"wordWrapInToc": true
}`, "MarkText.exe,marktext",
			map[string]string{"fontSize": `18`, "theme": `"tokyo-night"`, "trimTrailingNewline": `1`, "wordWrapInToc": `true`}},
		"apps.joplin": {"Joplin.Joplin", "net.cozic.joplin_desktop",
			".config/joplin-desktop/settings.json", ".config/joplin-desktop/settings.json",
			`{
	"$schema": "https://joplinapp.org/schema/settings.json",
	"api.token": "local-only",
	"editor": "C:\\local-only",
	"editor.keyboardMode": "vim",
	"locale": "local-only",
	"net.proxyUrl": "http://local-only.invalid",
	"style.editor.fontSize": 17,
	"sync.8.username": "local-only",
	"theme": 22,
	"timeFormat": "h:mm A",
	"trash.ttlDays": 120
}`, "Joplin.exe,joplin",
			map[string]string{"editor.keyboardMode": `"vim"`, "style.editor.fontSize": `17`, "theme": `22`, "timeFormat": `"h:mm A"`, "trash.ttlDays": `120`}},
	} {
		t.Run(module, func(t *testing.T) {
			catalog, home := shippedCatalog(t), t.TempDir()
			// None of these files moves with it: Joplin does not ask for it, and a Flatpak has its own.
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "elsewhere"))
			putSettings(t, home, app.windows, app.source)
			source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": app.winget}}}
			values, issues := catalog.Capture(home, "windows", source, nil)
			got := map[string]string{}
			for _, v := range values {
				got[v.ID] = string(v.Value)
			}
			if len(issues) != 0 || !maps.Equal(got, app.want) {
				t.Fatalf("captured %v, issues %+v", got, issues)
			}
			m := catalog[module]
			if closed := strings.Join(append(m.ProcessNames("windows"), m.ProcessNames("linux")...), ","); !m.PortableSettingsRequireAppClosed || closed != app.closed {
				t.Fatalf("must be closed: %v, %s", m.PortableSettingsRequireAppClosed, closed)
			}

			const own = "{\n    \"rpc-password\": \"own-password\",\n    \"windowBounds\": {\"x\": 9}\n}\n"
			putSettings(t, home, app.linux, own)
			apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": app.flatpak}}}
			changes := applyAll(t, catalog, home, apps, values)
			data, err := os.ReadFile(filepath.Join(home, app.linux))
			if err != nil {
				t.Fatal(err)
			}
			written := map[string]json.RawMessage{}
			if err := json.Unmarshal(data, &written); err != nil || strings.Contains(string(data), "local-only") {
				t.Fatalf("wrote %s (%v)", data, err)
			}
			if string(written["rpc-password"]) != `"own-password"` || string(written["windowBounds"]) != `{"x": 9}` {
				t.Fatalf("lost what the app had: %s", data)
			}
			for key, value := range app.want {
				if string(written[key]) != value {
					t.Fatalf("%s = %s, want %s", key, written[key], value)
				}
			}
			undoAll(t, catalog, home, changes)
			if data, err := os.ReadFile(filepath.Join(home, app.linux)); err != nil || string(data) != own {
				t.Fatalf("undo left %s (%v)", data, err)
			}
		})
	}
}

// TestMoonlightPreferences writes every preference into the file of the Linux
// client. Windows keeps them in the registry, where Qt stores a boolean as text
// and a number as DWORD.
func TestMoonlightPreferences(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	const file = ".var/app/com.moonlight_stream.Moonlight/config/Moonlight Game Streaming Project/Moonlight.conf"
	m := catalog["apps.moonlight"]
	var values []manifest.PortableSetting
	for id, def := range m.PortableSettings {
		value, form := "false", "registry-string"
		if def.Type == "integer" {
			value, form = "2", "registry-dword"
		}
		if windows := def.Targets["windows"]; windows.Format != form || windows.RegistryKey != `HKCU\Software\Moonlight Game Streaming Project\Moonlight` || windows.Key != id {
			t.Errorf("%s on Windows: %+v", id, windows)
		}
		for _, private := range []string{"key", "certificate", "uniqueid", "hosts", "defaultver"} {
			if id == private {
				t.Errorf("%s must stay", id)
			}
		}
		values = append(values, manifest.PortableSetting{AppID: "app", ModuleID: "apps.moonlight", ID: id, SourceOS: "windows", Value: json.RawMessage(value)})
	}
	if len(values) == 0 || !m.PortableSettingsRequireAppClosed {
		t.Fatalf("%d preferences, closed %v", len(values), m.PortableSettingsRequireAppClosed)
	}

	const own = "[General]\ncertificate=own-certificate\nfps=60\n\n[hosts]\n1\\hostname=own-host\nsize=1\n"
	putSettings(t, home, file, own)
	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "com.moonlight_stream.Moonlight"}}}
	changes := applyAll(t, catalog, home, apps, values)
	data, err := os.ReadFile(filepath.Join(home, file))
	if err != nil {
		t.Fatal(err)
	}
	head, hosts, found := strings.Cut(string(data), "\n[hosts]\n")
	if !found || hosts != "1\\hostname=own-host\nsize=1\n" || !strings.HasPrefix(head, "[General]\n") || !strings.Contains(head, "\ncertificate=own-certificate\n") || strings.Contains(head, "fps=60") {
		t.Fatalf("wrote %s", data)
	}
	for _, value := range values {
		if !strings.Contains(head+"\n", "\n"+value.ID+"="+string(value.Value)+"\n") {
			t.Errorf("no %s=%s in %s", value.ID, value.Value, head)
		}
	}
	undoAll(t, catalog, home, changes)
	if data, err := os.ReadFile(filepath.Join(home, file)); err != nil || string(data) != own {
		t.Fatalf("undo left %s (%v)", data, err)
	}
}

// TestMGBAPreferences takes the options of the settings window out of a file that
// also names folders and holds the options of single games.
func TestMGBAPreferences(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	const linux = ".var/app/io.mgba.mGBA/config/mgba/config.ini"
	putSettings(t, home, "AppData/Roaming/mGBA/config.ini", `[override.AGB-LOCAL]
savetype=1

[ports.qt]
gba.bios=C:/local-only/bios.bin
idleOptimization=detect
lockIntegerScaling=1
savegamePath=C:/local-only
volume=128
fpsTarget=59.7275
`)
	source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "JeffreyPfau.mGBA"}}}
	values, issues := catalog.Capture(home, "windows", source, nil)
	if len(issues) != 0 || len(values) != 3 {
		t.Fatalf("captured %+v, issues %+v", values, issues)
	}
	if m := catalog["apps.mgba"]; !m.PortableSettingsRequireAppClosed || strings.Join(m.ProcessNames("linux"), ",") != "mgba-qt" {
		t.Fatalf("must be closed: %v", m.ProcessNames("linux"))
	}
	const own = "[ports.qt]\nvolume=256\nsavegamePath=/own\n\n"
	putSettings(t, home, linux, own)
	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "io.mgba.mGBA"}}}
	changes := applyAll(t, catalog, home, apps, values)
	data, err := os.ReadFile(filepath.Join(home, linux))
	if err != nil || strings.Contains(string(data), "local-only") || strings.Contains(string(data), "volume=256") {
		t.Fatalf("wrote %s (%v)", data, err)
	}
	for _, line := range []string{"idleOptimization=detect", "lockIntegerScaling=1", "volume=128", "savegamePath=/own"} {
		if strings.Count(string(data), line+"\n") != 1 {
			t.Fatalf("no line %q in %s", line, data)
		}
	}
	undoAll(t, catalog, home, changes)
	if data, err := os.ReadFile(filepath.Join(home, linux)); err != nil || string(data) != own {
		t.Fatalf("undo left %s (%v)", data, err)
	}
}
