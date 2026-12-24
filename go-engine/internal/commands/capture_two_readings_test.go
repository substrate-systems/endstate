// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// The fixtures are two captures of one unchanged computer for each system: one, and one more
// after a restart. They are real saves and discovery answers, cut to one row of each kind, with
// invented names and versions.

// twoReadingsFacts is what a comparison reads from one capture. Every key holds all its values,
// so a second row for one app cannot hide behind the first.
type twoReadingsFacts struct {
	sources map[string]string // discovery source -> state
	found   map[string]string // discovery row, evidence source and reference -> version
	apps    map[string]string // driver and reference in the save -> seen source and version
}

func readTwoReadingsFacts(t *testing.T, reading string) twoReadingsFacts {
	t.Helper()
	path := filepath.Join("testdata", "two-readings", reading)
	saved, err := manifest.LoadManifest(path + ".save.jsonc")
	if err != nil {
		t.Fatalf("load the save: %v", err)
	}
	answer, err := os.ReadFile(path + ".discovery.json")
	if err != nil {
		t.Fatalf("read the discovery: %v", err)
	}
	var result discovery.Result
	if err := json.Unmarshal(answer, &result); err != nil {
		t.Fatalf("decode the discovery: %v", err)
	}

	facts := twoReadingsFacts{sources: map[string]string{}, found: map[string]string{}, apps: map[string]string{}}
	for _, source := range result.Sources {
		facts.sources[source.ID] = string(source.State)
	}
	add := func(row string, evidence []discovery.Evidence) {
		for _, seen := range evidence {
			facts.found[row+" "+seen.Source+" "+seen.Ref] += "[" + seen.Version + "]"
		}
	}
	for _, intent := range result.Resolved {
		add(intent.ID, intent.Evidence)
	}
	for _, item := range result.Unresolved {
		add(item.ID, item.Evidence)
	}
	for _, app := range saved.Apps {
		facts.apps[app.Driver+" "+app.Refs["linux"]] += "[" + app.SeenSource + " " + app.SeenVersion + "]"
	}
	for manager, names := range saved.SourceInventory {
		for _, name := range names {
			facts.apps[manager+" package "+name] += "[inventory]"
		}
	}
	if len(facts.sources) == 0 || len(facts.found) == 0 || len(facts.apps) == 0 {
		t.Fatalf("%s holds nothing to compare", reading)
	}
	return facts
}

func TestTwoReadingsOfAnUnchangedComputerAgree(t *testing.T) {
	for _, system := range []string{"fedora", "ubuntu"} {
		t.Run(system, func(t *testing.T) {
			first := readTwoReadingsFacts(t, system+"-first")
			again := readTwoReadingsFacts(t, system+"-after-restart")
			for _, part := range []struct {
				name        string
				first, then map[string]string
			}{
				{"sources", first.sources, again.sources},
				{"discovery", first.found, again.found},
				{"save", first.apps, again.apps},
			} {
				keys := slices.Concat(slices.Collect(maps.Keys(part.first)), slices.Collect(maps.Keys(part.then)))
				slices.Sort(keys)
				for _, key := range slices.Compact(keys) {
					before, wasThere := part.first[key]
					after, isThere := part.then[key]
					if wasThere != isThere || before != after {
						t.Errorf("%s: %s differs: %q (present %t) -> %q (present %t)",
							part.name, key, before, wasThere, after, isThere)
					}
				}
			}
		})
	}
}

// readComputerOf reads the apps of the computer of a fixture as every command does. The save has
// the references and the packages that the discovery answer does not show.
func readComputerOf(t *testing.T, reading string) ([]foundApp, captureSources) {
	t.Helper()
	path := filepath.Join("testdata", "two-readings", reading)
	saved, err := manifest.LoadManifest(path + ".save.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	answer, err := os.ReadFile(path + ".discovery.json")
	if err != nil {
		t.Fatal(err)
	}
	var result discovery.Result
	if err := json.Unmarshal(answer, &result); err != nil {
		t.Fatal(err)
	}
	result.NativeInventory = saved.SourceInventory
	flatpaks := &fakeBrewEnumerator{} // one of its apps is installed twice, and discovery saw the other copy
	for _, app := range saved.Apps {
		if app.Driver == "flatpak" {
			flatpaks.apps = append(flatpaks.apps, driver.InstalledPackage{Ref: app.Refs["linux"], DisplayName: app.DisplayName, Version: app.SeenVersion})
		}
		for i, intent := range result.Resolved {
			if app.ID == intent.ID {
				result.Resolved[i].Installable = app.Refs["linux"]
			}
		}
	}

	withCaptureGOOS(t, "linux")
	oldRoot, oldRealizer, oldDiscovery, oldFlatpak := resolveRepoRootFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn
	t.Cleanup(func() {
		resolveRepoRootFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn = oldRoot, oldRealizer, oldDiscovery, oldFlatpak
	})
	resolveRepoRootFn = func() string { return "" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	newFlatpakDriverFn = func() (driver.Driver, error) { return flatpaks, nil }
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return result, nil
	}

	flags := CaptureFlags{}
	computer, readErr := readInstalledApps(&flags, events.NewEmitter("test", false))
	if readErr != nil {
		t.Fatalf("the apps could not be read: %+v", readErr)
	}
	return computer.withManualApps(nil), flags.sources
}

// A person who changed nothing must see no change.
func TestAComparisonOfTwoReadingsFindsNoChange(t *testing.T) {
	for _, system := range []string{"fedora", "ubuntu"} {
		for _, order := range [][2]string{{"-first", "-after-restart"}, {"-after-restart", "-first"}} {
			t.Run(system+order[1], func(t *testing.T) {
				save, err := manifest.LoadManifest(filepath.Join("testdata", "two-readings", system+order[0]+".save.jsonc"))
				if err != nil {
					t.Fatal(err)
				}
				var saved []savedApp
				var before []capturedApp
				for _, app := range save.Apps {
					saved = append(saved, savedAppOf(app))
					before = append(before, savedAppOf(app).capturedApp)
				}
				_, read := readComputerOf(t, system+order[0])
				save.CaptureRecord = captureRecord(CaptureFlags{sources: read}, before, before, &manifest.Manifest{})

				found, sources := readComputerOf(t, system+order[1])
				rows, changes := saveComparison{save: save, saved: saved, found: found, computer: save.ComputerID, sources: sources}.rows()
				checkRows(t, rows, changes)
				for _, row := range rows {
					if row.Change != "same" && row.Change != "not_checked" {
						t.Errorf("an unchanged app has the row %s", scanText(row))
					}
					if row.Change == "not_checked" && row.Source != "other" && row.Version != "" {
						t.Errorf("%s has a version and no comparison", scanText(row))
					}
				}
				// The app of the catalogue and its Flatpak are one app.
				if want := len(saved) - 1; len(rows) != want || changes.Counts.Same == 0 {
					t.Errorf("%d rows, %d of them the same; want %d rows", len(rows), changes.Counts.Same, want)
				}
			})
		}
	}
}
