// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// refsOf are packages of each system, with the drivers that a file can name for them.
var refsOf = []struct {
	goos, ref string
	drivers   []string
}{
	{"windows", "Example.Tool", []string{"winget", "chocolatey"}},
	{"windows", "Example.Unknown", nil},
	{"linux", "hello", nil},
	{"linux", "nixpkgs#jq", nil},
	{"linux", "org.example.Tool", []string{"flatpak"}},
	{"darwin", "jq", []string{"brew"}},
	{"darwin", "cask:jq", []string{"brew"}},
	{"darwin", "Cask:example-tool", nil},
}

// The packages of one system decide how an app installs there, whatever the file has
// for another system. For each pair of packages of two systems, each of the three
// systems does what it does without the package that is not its own.
func TestThePackageOfAnotherSystemDecidesNothing(t *testing.T) {
	root := t.TempDir()
	writeRepoFile(t, root, "modules/apps/example-tool/module.jsonc", `{"id":"apps.example-tool","displayName":"Example Tool","sensitivity":"none",
  "matches":{"winget":["Example.Tool"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"exact","install":{"ref":"ripgrep"}},"darwin":{"class":"exact","install":{"driver":"brew","ref":"cask:ripgrep"}}}}`)
	t.Setenv("ENDSTATE_ROOT", root)
	file := func(driver string, refs map[string]string) string {
		app, err := json.Marshal(manifest.App{ID: "tool", Driver: driver, Refs: refs})
		if err != nil {
			t.Fatal(err)
		}
		return writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+string(app)+`]}`)
	}
	was := captureGOOSFn
	t.Cleanup(func() { captureGOOSFn = was })
	for _, goos := range modules.PlatformOSes() {
		newComputer(t, goos)
		captureGOOSFn = func() string { return goos }
		commands := map[string]func(path string) onlyRow{
			"plan": func(path string) onlyRow { return rowOf(t, onlyCommands["plan"], path) },
			"plan --target": func(path string) onlyRow {
				a := runTargetPlan(t, PlanFlags{Manifest: path, Target: goos}).row("tool")
				return onlyRow{a.ID, a.Driver, a.Ref, a.CurrentStatus + "/" + a.PlannedAction, a.Reason, a.Mapping}
			},
			"apply --dry-run": func(path string) onlyRow { return rowOf(t, onlyCommands["dry run"], path) },
			"verify":          func(path string) onlyRow { return rowOf(t, onlyCommands["verify"], path) },
		}
		for i, one := range refsOf {
			for _, two := range refsOf[i+1:] {
				if one.goos == two.goos {
					continue
				}
				refs := map[string]string{one.goos: one.ref, two.goos: two.ref}
				for _, driver := range slices.Concat([]string{""}, one.drivers, two.drivers) {
					for name, run := range commands {
						checkForeignRefs(t, goos+" "+name, run, file, driver, refs, goos)
					}
				}
			}
		}
	}
}

func rowOf(t *testing.T, run func(path, choices, only string) ([]onlyRow, *envelope.Error), path string) onlyRow {
	t.Helper()
	rows, err := run(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "tool" {
		t.Fatalf("rows %+v, want one for the app", rows)
	}
	return rows[0]
}

func checkForeignRefs(t *testing.T, what string, run func(string) onlyRow, file func(string, map[string]string) string, driverName string, refs map[string]string, goos string) {
	t.Helper()
	got := run(file(driverName, refs))
	installs := slices.Contains([]string{"missing/install", "to_install", "fail"}, got.Status)
	switch own := refs[goos]; {
	case own != "" && (driverName == "" || manifest.AppDriverOS(driverName) == goos):
		if want := run(file(driverName, map[string]string{goos: own})); !reflect.DeepEqual(got, want) || !installs || got.Ref != own {
			t.Errorf("%s, driver %q, %v: %+v, want what %s does alone: %+v", what, driverName, refs, got, own, want)
		}
	case own != "":
		// A driver that the file names is the only one. The contract wants a visible skip.
		if installs || got.Mapping != nil {
			t.Errorf("%s, driver %q, %v: %+v, want a skip that promises nothing", what, driverName, refs, got)
		}
	default:
		// Only the catalogue can give this system a package.
		m := got.Mapping
		if installs != (m != nil && m.Outcome == modules.OutcomeSameApp) || !installs && got.Status != driver.StatusSkipped && got.Status != "skipped/skip" {
			t.Errorf("%s, driver %q, %v: %+v %+v, want a package of the catalogue or a skip", what, driverName, refs, got, m)
		}
	}
}

// What the settings of an app are matched with is the package of this computer.
func TestTheEvidenceOfAnAppIsThePackageOfThisSystem(t *testing.T) {
	module := &modules.Module{ID: "apps.tool", Matches: modules.MatchCriteria{Winget: []string{"Example.Tool"}}}
	for _, c := range []struct {
		goos, backend string
		refs          map[string]string
	}{
		{"linux", "nix", map[string]string{"linux": "tool", "darwin": "cask:tool"}},
		{"darwin", "brew", map[string]string{"linux": "tool", "darwin": "cask:tool"}},
		{"linux", "flatpak", map[string]string{"linux": "org.example.Tool", "windows": "Example.Other"}},
		{"linux", "packagekit", map[string]string{"linux": "tool", "windows": "Example.Other"}},
		{"windows", "winget", map[string]string{"linux": "tool", "windows": "Example.Tool"}},
	} {
		placeOnHostOS(t, c.goos)
		found := capturePackageEvidence(module, []manifest.App{{ID: "tool", Refs: c.refs, Installed: true, Backend: c.backend}})
		if len(found) != 1 || found[0].Platform != c.goos || found[0].Ref != c.refs[c.goos] {
			t.Errorf("on %s with %v: %+v, want the package of %[1]s", c.goos, c.refs, found)
		}
	}
}
