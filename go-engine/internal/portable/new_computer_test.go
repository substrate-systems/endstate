// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func exampleValue(t *testing.T, def modules.PortableSettingDef) json.RawMessage {
	t.Helper()
	value := "true"
	switch def.Type {
	case "integer":
		value = fmt.Sprint(*def.Minimum)
	case "choice":
		value = `"` + def.Values[0] + `"`
	}
	if !def.Accepts(json.RawMessage(value)) {
		t.Fatalf("%s does not accept %s", def.Type, value)
	}
	return json.RawMessage(value)
}

// What InspectNew says without a look at the computer is what InspectAll sees on an
// empty one, for every preference of the catalogue. Only the browser that is not
// there yet differs: its preference is written after the install.
func TestInspectNewAgreesWithAnEmptyComputer(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(name, "")
	}
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "none"))
	savedRegistry, savedRoot := readRegistry, SoundRoot
	t.Cleanup(func() { readRegistry, SoundRoot = savedRegistry, savedRoot })
	readRegistry = func(string, string) (registryvalue.Value, bool, bool, error) {
		return registryvalue.Value{}, false, false, nil
	}
	SoundRoot = t.TempDir()
	if err := os.MkdirAll(filepath.Join(SoundRoot, "card0", "pcm0p"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(SoundRoot, "card0", "id"), []byte("Example\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	catalog, seen := shippedCatalog(t), map[string]int{}
	for _, platform := range modules.PlatformOSes() {
		for _, m := range catalog {
			app := manifest.App{ID: "example", Refs: map[string]string{}}
			if p := m.PlatformFor(platform); p != nil && p.Install != nil {
				app.Driver, app.Refs[platform] = p.Install.Driver, p.Install.Ref
			} else if platform == modules.PlatformWindows && len(m.Matches.Winget) > 0 {
				app.Refs[platform] = m.Matches.Winget[0]
			}
			for id, def := range m.PortableSettings {
				for source := range def.Targets {
					for _, device := range []string{"", "hw:Example,0"} {
						app.PlaybackDevice = device
						s := []manifest.PortableSetting{{AppID: "example", ModuleID: m.ID, ID: id, SourceOS: source, Value: exampleValue(t, def)}}
						said := catalog.InspectNew(platform, []manifest.App{app}, s)[0].Result
						found := catalog.InspectAll(home, platform, []manifest.App{app}, s)[0].Result
						seen[platform+" "+said.Status+" "+said.Reason]++
						if found.Reason == "handler_unavailable" {
							found.Status, found.Reason = "drift", ""
						}
						if said.Status != found.Status || said.Reason != found.Reason || said.SourceID != found.SourceID || said.Class != found.Class {
							t.Errorf("%s of %s from %s on %s: %+v, an empty computer gives %+v", id, m.ID, source, platform, said, found)
						}
					}
				}
			}
		}
	}
	for _, want := range []string{
		"linux drift ", "windows drift ", "linux skipped choose_playback_device", "windows skipped choose_in_system_settings",
		"darwin skipped setting_unavailable",
	} {
		if seen[want] == 0 {
			t.Errorf("no preference of the catalogue gave %q: %v", want, seen)
		}
	}
}

// Two browsers cannot both be the default, also before one of them is there.
func TestInspectNewRefusesTwoDefaultBrowsers(t *testing.T) {
	browser := func(id string) *modules.Module {
		return &modules.Module{
			ID:        id,
			Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: id}}},
			PortableSettings: map[string]modules.PortableSettingDef{"web": {Type: "default-handler", Targets: map[string]modules.SettingTarget{
				"linux": {Format: "xdg-default", Key: "x-scheme-handler/https", Handler: id + ".desktop"},
			}}},
		}
	}
	catalog := Catalog{"one": browser("one"), "two": browser("two")}
	var apps []manifest.App
	var settings []manifest.PortableSetting
	for _, id := range []string{"one", "two"} {
		apps = append(apps, manifest.App{ID: id, Refs: map[string]string{"linux": id}})
		settings = append(settings, manifest.PortableSetting{AppID: id, ModuleID: id, ID: "web", SourceOS: "linux", Value: json.RawMessage("true")})
	}
	if got := catalog.InspectNew("linux", apps[:1], settings[:1]); got[0].Status != "drift" {
		t.Errorf("one browser: %+v, want drift", got)
	}
	for _, got := range catalog.InspectNew("linux", apps, settings) {
		if got.Status != "failed" || got.Reason != "conflicting_handlers" {
			t.Errorf("two browsers: %+v, want conflicting_handlers", got)
		}
	}
}
