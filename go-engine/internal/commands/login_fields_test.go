// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const textWithLogin = "https://user:sample-word@example.com/x"

// forEachText calls visit for each text inside value with the names of the fields above it. set puts a text there.
func forEachText(value reflect.Value, name string, visit func(name string, set func(string))) {
	value = reflect.NewAt(value.Type(), unsafe.Pointer(value.UnsafeAddr())).Elem() // also a field without a capital
	switch value.Kind() {
	case reflect.String:
		visit(name, value.SetString)
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		forEachText(value.Elem(), name, visit)
	case reflect.Slice:
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		forEachText(value.Index(0), name, visit)
	case reflect.Map:
		inner := reflect.New(value.Type().Elem()).Elem()
		forEachText(inner, name, func(at string, set func(string)) {
			visit(at, func(text string) {
				set(text)
				value.Set(reflect.MakeMap(value.Type()))
				value.SetMapIndex(reflect.ValueOf("windows"), inner)
			})
		})
	case reflect.Struct:
		for i := range value.NumField() {
			forEachText(value.Field(i), strings.TrimPrefix(name+"."+value.Type().Field(i).Name, "."), visit)
		}
	}
}

// A new field of an app is checked for a login, or it stands here with the reason why not.
func TestEachTextOfAnAppIsCheckedForALogin(t *testing.T) {
	notChecked := map[string]string{
		"Manual.Launch": "a person wrote it", "Manual.Instructions": "a person wrote it", "Manual.Fallback": "a person wrote it",
		"Manual.Copies.ID": "a row of its own has it", "Manual.Copies.Path": "a row of its own has it",
		"storePaths": "only for a comparison", "likeness": "the engine writes it", "macApp.app.IconFile": "only to find the icon", "macCask.app.IconFile": "only to find the icon",
		"entries.InstallLocation": "only to find the maker and the icon", "entries.DisplayIcon": "only to find the maker and the icon",
		"namesakes.InstallLocation": "only to find the maker and the icon", "namesakes.DisplayIcon": "only to find the maker and the icon",
	}
	var app capturedApp
	seen := 0
	forEachText(reflect.ValueOf(&app).Elem(), "", func(name string, set func(string)) {
		seen++
		set(textWithLogin)
		if reason := notChecked[name]; appHoldsLogin(app) == (reason != "") {
			t.Errorf("a login in %s: found is %v, and the reason to leave it is %q", name, appHoldsLogin(app), reason)
		}
		delete(notChecked, name)
		set("")
	})
	if seen < 40 || len(notChecked) != 0 {
		t.Errorf("%d texts, and none has the names %v", seen, notChecked)
	}
}

// No source brings a login into a save, an answer or an event, whichever of its texts has it. The app is left out with a
// warning, and the other apps stay.
func TestNoSourceBringsALogin(t *testing.T) {
	enumerate, discover, listed := resolveCaptureEnumeratorFn, discoverLinuxFn, readARPInventoryFn
	t.Cleanup(func() { resolveCaptureEnumeratorFn, discoverLinuxFn, readARPInventoryFn = enumerate, discover, listed })
	packages := func(field string) []driver.InstalledPackage {
		with := driver.InstalledPackage{Ref: "Example.Tool", DisplayName: "Example Tool", Version: "1.0", InventoryRelationshipKnown: true}
		forEachText(reflect.ValueOf(&with).Elem(), "", func(name string, set func(string)) {
			if name == field {
				set(textWithLogin)
			} else if name == "InventoryLocalIdentifiers" || name == "FormerRefs" {
				set("Example.Other")
			}
		})
		return []driver.InstalledPackage{{Ref: "Example.Kept", DisplayName: "kept", Version: "2.0", InventoryRelationshipKnown: true}, with}
	}
	ofPackage := []string{"Ref", "DisplayName", "Version"}
	windows := func(manager string) func(*testing.T, string) {
		return func(t *testing.T, field string) {
			newComputer(t, "windows")
			byManager := map[string][]driver.InstalledPackage{"winget": {{Ref: "Example.Base", DisplayName: "base", Version: "1", InventoryRelationshipKnown: true}}}
			byManager[manager] = append(byManager[manager], packages(field)...)
			resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
				return fakeInstalledEnumerator{packages: byManager[name]}, nil
			}
		}
	}
	sources := map[string]struct {
		fields []string
		put    func(t *testing.T, field string)
		leave  string // with an app left out, a warning names the entries that no package says it has
	}{
		"winget":     {fields: append(ofPackage, "StorePackage"), put: windows("winget")},
		"chocolatey": {fields: ofPackage, put: windows("chocolatey")},
		"uninstall_list": {fields: []string{"Key", "DisplayName", "DisplayVersion", "Publisher"}, put: func(t *testing.T, field string) {
			windows("winget")(t, "")
			entry := arp.Entry{Key: "Tool_is1", DisplayName: "Example Tool", DisplayVersion: "1", Publisher: "Example"}
			reflect.ValueOf(&entry).Elem().FieldByName(field).SetString(textWithLogin)
			readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
		}},
		"uninstall_list beside a package without details": {leave: "winget:Example.Base", fields: []string{"Key", "DisplayName", "DisplayVersion", "Publisher"}, put: func(t *testing.T, field string) {
			newComputer(t, "windows")
			byManager := map[string][]driver.InstalledPackage{"winget": {{Ref: "Example.Kept", DisplayName: "kept", Version: "1"}, {Ref: "Example.Base", DisplayName: "base", Version: "1"}}}
			resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
				return fakeInstalledEnumerator{packages: byManager[name]}, nil
			}
			entry := arp.Entry{Key: "Tool_is1", DisplayName: "Example Tool", DisplayVersion: "1", Publisher: "Example"}
			reflect.ValueOf(&entry).Elem().FieldByName(field).SetString(textWithLogin)
			readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
		}},
		"brew": {fields: append(ofPackage, "FormerRefs"), put: func(t *testing.T, field string) {
			recordMac(t, noNix(), nil)
			newBrewDriverFn = func() (driver.Driver, error) { return &fakeBrewEnumerator{apps: packages(field)}, nil }
		}},
		"flatpak": {fields: ofPackage, put: func(t *testing.T, field string) {
			newComputer(t, "linux")
			discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) { // never this computer
				return discovery.Result{SchemaVersion: discovery.SchemaVersion, Sources: []discovery.SourceStatus{{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceSucceeded}}}, nil
			}
			newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewEnumerator{apps: packages(field)}, nil }
		}},
		"other": {fields: []string{"CFBundleName", "CFBundleShortVersionString"}, put: func(t *testing.T, field string) {
			folder := macWithApps(t, noBrew(), map[string]string{"kept.app": "org.example.kept 1", "Tool.app": "org.example.tool 1"})
			putFile(t, filepath.Join(folder, "Tool.app", "Contents", "Info.plist"),
				`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>org.example.tool</string><key>`+field+`</key><string>`+textWithLogin+`</string></dict></plist>`)
		}},
		"nix": {fields: []string{"Key", "Name", "ID", "ObservedVersion"}, put: func(t *testing.T, field string) {
			set, element, key := nixSet("kept"), realizer.Element{Name: "tool"}, "tool"
			switch field {
			case "Key":
				key = textWithLogin
			case "ID": // such an element is from an address that can be pinned
				element.ID = textWithLogin
			default:
				reflect.ValueOf(&element).Elem().FieldByName(field).SetString(textWithLogin)
			}
			set.Elements[key] = element
			recordMac(t, &fakeRealizer{currentSet: set}, nil)
			newBrewDriverFn = noBrewDriver
		}},
		"linux": {fields: []string{"ID", "DisplayName", "Installable", "Version"}, put: func(t *testing.T, field string) {
			newComputer(t, "linux")
			evidence := discovery.Evidence{Source: "rpm", Kind: discovery.EvidencePackage, Ref: "tool", Version: "1"}
			intent := discovery.ResolvedIntent{ID: "tool", DisplayName: "Tool", Installable: "tool"}
			if field == "Version" {
				evidence.Version = textWithLogin
			} else {
				reflect.ValueOf(&intent).Elem().FieldByName(field).SetString(textWithLogin)
			}
			intent.Evidence = []discovery.Evidence{evidence}
			warned := []discovery.Warning{{Code: "input_provenance_unavailable", Source: "nix_profile", ItemID: intent.ID, Message: "x"}}
			discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
				return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "kept", Installable: "kept"}, intent}, Warnings: warned,
					Sources: []discovery.SourceStatus{{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceSucceeded}}}, nil
			}
		}},
	}
	for source, test := range sources {
		for _, field := range test.fields {
			t.Run(source+"/"+field, func(t *testing.T) {
				test.put(t, field)
				out := filepath.Join(t.TempDir(), "setup.jsonc")
				var result interface{}
				var failure *envelope.Error
				said := captureStderr(t, func() {
					withFakeGenerations(nil, nil, func() { result, failure = RunCapture(CaptureFlags{Out: out, Events: "jsonl", Exclude: test.leave}) })
				})
				if failure != nil {
					t.Fatal(failure)
				}
				warnings := noLoginIn(t, out, result)
				if strings.Contains(said, "sample-word") || !strings.Contains(said, `"event"`) {
					t.Errorf("an event has the login, or there is none: %s", said)
				}
				apps := macRows(t, out)
				if !strings.Contains(strings.Join(slices.Collect(maps.Keys(apps)), " "), "kept") {
					t.Errorf("the other app is gone: %v", apps)
				}
				if len(warnings) == 0 && !(source == "linux" && field == "DisplayName") { // a save takes the name of the catalogue
					t.Errorf("no warning says that the app was left out, and the save has %v", apps)
				}
			})
		}
	}
}

func noBrewDriver() (driver.Driver, error) { return noBrew(), nil }
