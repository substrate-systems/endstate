// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestPrismLauncherPreferences(t *testing.T) {
	catalog := shippedCatalog(t)
	const moduleID = "apps.prism-launcher"
	module := catalog[moduleID]
	if module == nil {
		t.Fatal("Prism Launcher module is missing")
	}
	if module.Capture.HasCaptureWork() || len(module.Restore) != 0 {
		t.Fatal("Prism Launcher stores private data alongside its preferences")
	}
	if !module.PortableSettingsRequireAppClosed ||
		!slices.Contains(module.ProcessNames("windows"), "prismlauncher.exe") ||
		!slices.Contains(module.ProcessNames("linux"), "prismlauncher") {
		t.Fatal("Prism Launcher must be closed before its settings file is edited")
	}

	type installation struct {
		os, driver, ref, file string
		copy                  manifest.InstalledCopy
	}
	windows := installation{"windows", "winget", "PrismLauncher.PrismLauncher", "AppData/Roaming/PrismLauncher/prismlauncher.cfg", manifest.InstalledCopy{}}
	chocolatey := windows
	chocolatey.driver, chocolatey.ref = "chocolatey", "prismlauncher"
	flatpak := installation{"linux", "flatpak", "org.prismlauncher.PrismLauncher", ".var/app/org.prismlauncher.PrismLauncher/data/PrismLauncher/prismlauncher.cfg", manifest.InstalledCopy{}}
	native := flatpak
	native.file = ".local/share/PrismLauncher/prismlauncher.cfg"
	native.copy.Package = "pacman:prismlauncher"
	apps := func(i installation) []manifest.App {
		return []manifest.App{{ID: "example", Installed: true, Driver: i.driver, Refs: map[string]string{i.os: i.ref}, Copy: i.copy}}
	}

	const preferences = `[General]
ApplicationTheme=dark
IconTheme=pe_blue
InstRenamingMode=MetadataOnly
InstSortMode=LastLaunch
Language=pt_BR
MenuBarInsteadOfToolBar=true
ShowConsoleOnError=false
StatusBarVisible=false
`
	const sourceOnly = `ConfigVersion=1.3
InstanceDir=Z:/source-only
JsonEditor=source-only
LastHostname=source-only
MainWindowGeometry=source-only
ModrinthToken=source-only
ProxyPass=source-only
SelectedInstance=source-only
`
	const destinationOnly = `ConfigVersion=1.3
MainWindowGeometry=destination-only
ProxyPass=destination-only

[UI]
InstancePath=destination-only
`
	const original = `[General]
ApplicationTheme=bright
IconTheme=flat
InstRenamingMode=AskEverytime
InstSortMode=Name
Language=de
MenuBarInsteadOfToolBar=false
ShowConsoleOnError=true
StatusBarVisible=true
` + destinationOnly
	want := map[string]string{
		"appearance.theme": `"dark"`, "appearance.icons": `"pe_blue"`,
		"instances.rename": `"MetadataOnly"`, "instances.sort": `"LastLaunch"`,
		"language": `"pt_BR"`, "view.menuBar": "true",
		"console.showOnError": "false", "view.statusBar": "false",
	}

	for _, route := range []struct {
		name     string
		from, to installation
	}{
		{"Winget to Flatpak", windows, flatpak},
		{"Flatpak to Winget", flatpak, windows},
		{"Chocolatey to native Linux", chocolatey, native},
		{"native Linux to Winget", native, windows},
	} {
		t.Run(route.name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", "")
			sourceHome, destHome := t.TempDir(), t.TempDir()
			source := preferences + sourceOnly
			if route.from.os == "windows" {
				source = strings.ReplaceAll(source, "\n", "\r\n")
			}
			putSettings(t, sourceHome, route.from.file, source)
			accountsFile := filepath.Join(filepath.Dir(route.from.file), "accounts.json")
			putSettings(t, sourceHome, accountsFile, `{"token":"source-only"}`)
			putSettings(t, destHome, route.to.file, original)

			values, issues := catalog.Capture(sourceHome, route.from.os, apps(route.from), nil)
			captured := make(map[string]string)
			for _, value := range values {
				captured[value.ID] = string(value.Value)
			}
			if len(issues) != 0 || len(values) != len(want) || !maps.Equal(captured, want) {
				t.Fatalf("captured %+v, issues %+v", values, issues)
			}

			observations := catalog.InspectAll(destHome, route.to.os, apps(route.to), values)
			if len(observations) != len(want) {
				t.Fatalf("got %d observations, want %d", len(observations), len(want))
			}
			var changes []Change
			for _, obs := range observations {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				if err := catalog.Execute(destHome, route.to.os, *obs.Change, false, false); err != nil {
					t.Fatal(err)
				}
				changes = append(changes, *obs.Change)
			}

			file := filepath.Join(destHome, route.to.file)
			if data, err := os.ReadFile(file); err != nil || string(data) != preferences+destinationOnly {
				t.Fatalf("wrote %q (%v), want %q", data, err, preferences+destinationOnly)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(file), "accounts.json")); !os.IsNotExist(err) {
				t.Fatalf("expected no destination accounts file, got %v", err)
			}
			for _, change := range slices.Backward(changes) {
				if err := catalog.Execute(destHome, route.to.os, change, true, false); err != nil {
					t.Fatal(err)
				}
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != original {
				t.Fatalf("undo left %q (%v), want %q", data, err, original)
			}
		})
	}
}
