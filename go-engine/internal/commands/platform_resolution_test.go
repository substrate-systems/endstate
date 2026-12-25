// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A Windows capture applied on Linux: the dry-run preview shows each app's
// placement, a lossy app's events carry the module's note, and an app the
// catalogue cannot place is a counted skip, never a guess.
func TestRunApply_DryRunPlacesWindowsCaptureOnLinux(t *testing.T) {
	mfPath := writeTempManifest(t, `{
  "version": 1, "name": "from-windows",
  "apps": [
    { "id": "obsidian", "displayName": "Obsidian", "refs": { "windows": "Obsidian.Obsidian" } },
    { "id": "winonly", "displayName": "Windows Only", "refs": { "windows": "Vendor.WindowsOnly" } }
  ]
}`)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF})

	placeOnHostOS(t, "linux")
	origCatalog, origEmitter := loadPlacementCatalogFn, newApplyEmitterFn
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{"apps.obsidian": {
			ID: "apps.obsidian", DisplayName: "Obsidian",
			Matches: modules.MatchCriteria{Winget: []string{"Obsidian.Obsidian"}},
			Platforms: map[string]modules.PlatformVariant{"linux": {
				Class: modules.ClassLossy, Note: "plugins stay behind",
				Install: &modules.PlatformInstall{Ref: "md.obsidian.Obsidian", Driver: "flatpak"},
			}},
		}}, nil
	}
	var stream bytes.Buffer
	newApplyEmitterFn = func(string, bool) *events.Emitter { return events.NewEmitterWithWriter("apply-fixed", true, &stream) }
	t.Cleanup(func() { loadPlacementCatalogFn, newApplyEmitterFn = origCatalog, origEmitter })

	var result interface{}
	withRealizerOnly(&fakeRealizer{}, func() {
		r, e := RunApply(ApplyFlags{Manifest: mfPath, Choices: writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Obsidian.Obsidian":{"allowLossy":true}}}`), DryRun: true, Events: "jsonl"})
		if e != nil {
			t.Fatalf("RunApply error: %v", e)
		}
		result = r
	})

	ar := result.(*ApplyResult)
	var obsidian, winonly *ApplyAction
	for i := range ar.Actions {
		switch ar.Actions[i].ID {
		case "obsidian":
			obsidian = &ar.Actions[i]
		case "winonly":
			winonly = &ar.Actions[i]
		}
	}
	if obsidian == nil || obsidian.Driver != "flatpak" || obsidian.Mapping == nil ||
		obsidian.Mapping.Class != modules.ClassLossy || obsidian.Mapping.ModuleID != "apps.obsidian" {
		t.Fatalf("obsidian action = %+v, want a flatpak action with a lossy mapping from apps.obsidian", obsidian)
	}
	if winonly == nil || winonly.Status != driver.StatusSkipped || winonly.Reason != "unsupported_on_linux" {
		t.Fatalf("winonly action = %+v, want skipped with unsupported_on_linux", winonly)
	}
	if ar.Summary.Total != 2 || ar.Summary.Skipped < 1 {
		t.Errorf("summary = %+v, want both apps counted and the unmapped one skipped", ar.Summary)
	}

	var noteSeen, skipSeen bool
	for _, event := range parseEvents(&stream) {
		// The skip is emitted in the plan phase, so that phase's summary
		// must count it.
		if event["event"] == "summary" && event["phase"] == "plan" && event["total"] != float64(2) {
			t.Errorf("plan summary event = %v, want total 2 including the placement skip", event)
		}
		if event["event"] != "item" {
			continue
		}
		message, _ := event["message"].(string)
		if event["id"] == "md.obsidian.Obsidian" && strings.Contains(message, "plugins stay behind") {
			noteSeen = true
		}
		if event["id"] == "winonly" && event["reason"] == "unsupported_on_linux" {
			skipSeen = true
		}
	}
	if !noteSeen || !skipSeen {
		t.Errorf("events: lossy note seen=%v, unmapped skip seen=%v; want both", noteSeen, skipSeen)
	}
}

// On Windows, a Windows manifest must act exactly as before placement
// existed, and an app found only in the uninstall list must be a visible
// skip rather than the silent drop it used to be.
func TestRunApply_WindowsHostKeepsWindowsManifest(t *testing.T) {
	windowsOnly := writeTempManifest(t, `{
  "version": 1, "name": "windows",
  "apps": [
    { "id": "vscode", "refs": { "windows": "Microsoft.VisualStudioCode" } },
    { "id": "git", "refs": { "windows": "Git.Git" } }
  ]
}`)
	withARPOnly := writeTempManifest(t, `{
  "version": 1, "name": "windows",
  "apps": [
    { "id": "vscode", "refs": { "windows": "Microsoft.VisualStudioCode" } },
    { "id": "arp-tool", "displayName": "ARP Tool" }
  ]
}`)
	run := func(goos, manifestPath string) *ApplyResult {
		t.Helper()
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		placeOnHostOS(t, goos)
		var result *ApplyResult
		withMockDriver(&mockDriver{installed: map[string]bool{"Microsoft.VisualStudioCode": true}}, func() {
			r, e := RunApply(ApplyFlags{Manifest: manifestPath, DryRun: true})
			if e != nil {
				t.Fatalf("RunApply error: %v", e)
			}
			result = r.(*ApplyResult)
		})
		return result
	}

	before, after := run("", windowsOnly), run("windows", windowsOnly)
	if !jsonEqual(t, before, after) {
		t.Errorf("placement on Windows changed a Windows manifest's result:\nbefore %+v\nafter  %+v", before, after)
	}

	got := run("windows", withARPOnly)
	var arp *ApplyAction
	for i := range got.Actions {
		if got.Actions[i].ID == "arp-tool" {
			arp = &got.Actions[i]
		}
	}
	if arp == nil || arp.Status != driver.StatusSkipped || arp.Reason != modules.ReasonNoPackageIdentity {
		t.Fatalf("arp-tool action = %+v, want skipped with %s", arp, modules.ReasonNoPackageIdentity)
	}
}

// A pinned Windows app verified on macOS through Homebrew: the winget version
// names no Homebrew release, so a different installed version is not drift.
// (On Linux an installed Flatpak passes as host_provided before any version
// check, so the per-package lane's drift check is reached here through brew.)
func TestRunVerify_MappedAppCarriesNoVersionPin(t *testing.T) {
	mfPath := writeTempManifest(t, `{
  "version": 1, "name": "from-windows",
  "apps": [
    { "id": "jq", "displayName": "jq", "version": "1.7.1", "refs": { "windows": "jqlang.jq" } }
  ]
}`)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	placeOnHostOS(t, "darwin")
	origCatalog := loadPlacementCatalogFn
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{"apps.jq": {
			ID: "apps.jq", DisplayName: "jq",
			Matches: modules.MatchCriteria{Winget: []string{"jqlang.jq"}},
			Platforms: map[string]modules.PlatformVariant{"darwin": {
				Class:   modules.ClassExact,
				Install: &modules.PlatformInstall{Ref: "jq", Driver: "brew"},
			}},
		}}, nil
	}
	t.Cleanup(func() { loadPlacementCatalogFn = origCatalog })

	var result interface{}
	brew := &fakeBrewDriver{installed: map[string]bool{"jq": true}, versions: map[string]string{"jq": "1.8.0"}}
	withVerifyPlanRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return brew, nil }, func() {
		r, e := RunVerify(VerifyFlags{Manifest: mfPath})
		if e != nil {
			t.Fatalf("RunVerify error: %v", e)
		}
		result = r
	})

	found := false
	for _, item := range result.(*VerifyResult).Results {
		if item.ID != "jq" {
			continue
		}
		found = true
		if item.Status != "pass" || item.Driver != "brew" {
			t.Errorf("jq verify item = %+v, want a brew pass without version_drift", item)
		}
	}
	if !found {
		t.Errorf("jq missing from verify results %+v", result.(*VerifyResult).Results)
	}
}

// The lossy note must reach every item event of a lossy app, not only the
// install events: a verify that finds the app missing, or a lane that skips
// it as filtered, is where a person most needs to know settings stay behind.
func TestRunVerify_LossyNoteOnMissingAndFilteredEvents(t *testing.T) {
	mfPath := writeTempManifest(t, `{
  "version": 1, "name": "from-windows",
  "apps": [
    { "id": "obsidian", "displayName": "Obsidian", "refs": { "windows": "Obsidian.Obsidian" } },
    { "id": "gh", "displayName": "GitHub CLI", "refs": { "windows": "GitHub.cli" } }
  ]
}`)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	// No Flatpak driver: the Flatpak lane skips obsidian as filtered.
	withLinuxLanes(t, func() (driver.Driver, error) { return nil, errors.New("flatpak missing") },
		fakeHostPackages{manager: distro.DNF})

	placeOnHostOS(t, "linux")
	origCatalog := loadPlacementCatalogFn
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{
			"apps.obsidian": {
				ID: "apps.obsidian", DisplayName: "Obsidian",
				Matches: modules.MatchCriteria{Winget: []string{"Obsidian.Obsidian"}},
				Platforms: map[string]modules.PlatformVariant{"linux": {
					Class: modules.ClassLossy, Note: "plugins stay behind",
					Install: &modules.PlatformInstall{Ref: "md.obsidian.Obsidian", Driver: "flatpak"},
				}},
			},
			"apps.gh": {
				ID: "apps.gh", DisplayName: "GitHub CLI",
				Matches: modules.MatchCriteria{Winget: []string{"GitHub.cli"}},
				Platforms: map[string]modules.PlatformVariant{"linux": {
					Class: modules.ClassLossy, Note: "login stays behind",
					Install: &modules.PlatformInstall{Ref: "gh"},
				}},
			},
		}, nil
	}
	t.Cleanup(func() { loadPlacementCatalogFn = origCatalog })

	var stream bytes.Buffer
	restore := events.ActivateDefaultWriter(&stream)
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		if _, e := RunVerify(VerifyFlags{Manifest: mfPath, Choices: writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Obsidian.Obsidian":{"allowLossy":true},"winget:GitHub.cli":{"allowLossy":true}}}`), Events: "jsonl"}); e != nil {
			t.Fatalf("RunVerify error: %v", e)
		}
	})
	restore()

	seen := map[string]string{}
	for _, event := range parseEvents(&stream) {
		if event["event"] == "item" {
			id, _ := event["id"].(string)
			message, _ := event["message"].(string)
			seen[id] = fmt.Sprintf("%v/%v: %s", event["status"], event["reason"], message)
		}
	}
	if got := seen["md.obsidian.Obsidian"]; !strings.Contains(got, "filtered") || !strings.Contains(got, "plugins stay behind") {
		t.Errorf("filtered obsidian event = %q, want the lossy note", got)
	}
	if got := seen["gh"]; !strings.Contains(got, "missing") || !strings.Contains(got, "login stays behind") {
		t.Errorf("missing gh event = %q, want the lossy note", got)
	}
}

// placeOnHostOS runs every lane as host goos, with placement on, whatever OS
// runs the test.
func TestPortablePreferenceRequiresItsInstallationAndSharesVerifyScope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	mf := writeTempManifest(t, `{"version":1,"name":"selected","apps":[{"id":"editor","driver":"flatpak","refs":{"linux":"org.example.Editor"},"equivalents":{"dnf":["editor"]}}],
	"settings":[{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"wrap","value":true}]}`)
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{"apps.editor": {
			ID: "apps.editor", Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "org.example.Editor"}}},
			PortableSettings: map[string]modules.PortableSettingDef{"wrap": {Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": {File: "editor.json", Format: "jsonc", Key: "wrap"}}}},
		}}, nil
	}
	host := fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"editor": true}}
	var fp driver.Driver
	withLinuxLanes(t, func() (driver.Driver, error) {
		if fp == nil {
			return nil, errors.New("flatpak missing")
		}
		return fp, nil
	}, host)
	placeOnHostOS(t, "linux")
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		for _, dry := range []bool{false, true} {
			raw, e := RunApply(ApplyFlags{Manifest: mf, DryRun: dry, EnableRestore: true})
			if e != nil {
				t.Fatal(e)
			}
			s := raw.(*ApplyResult).Settings
			if len(s) != 1 || s[0].Status != "skipped" {
				t.Fatalf("unavailable package preference: %+v", s)
			}
			delete(host.installed, "editor")
		}
		fp = &fakeBrewDriver{installed: map[string]bool{"org.example.Editor": true}}
		var stream bytes.Buffer
		restore := events.ActivateDefaultWriter(&stream)
		defer restore()
		raw, e := RunVerify(VerifyFlags{Manifest: mf, Events: "jsonl"})
		if e != nil {
			t.Fatal(e)
		}
		v := raw.(*VerifyResult)
		rows := parseEvents(&stream)
		if len(rows) < 2 || v.Summary.Total != 2 || v.Summary.Fail != 1 || v.Results[1].Reason != "config_drift" {
			t.Fatalf("expected one installed app and one preference mismatch: %+v", v)
		}
		last, item := rows[len(rows)-1], rows[len(rows)-2]
		if item["reason"] != "config_drift" || last["event"] != "summary" || last["total"] != float64(2) || last["failed"] != float64(1) {
			t.Fatalf("stream disagrees with verification: %+v", rows)
		}
		raw, e = RunVerify(VerifyFlags{Manifest: mf, RestoreFilter: "apps.other"})
		if e != nil || raw.(*VerifyResult).Summary.Total != 1 {
			t.Fatalf("unselected preference verified: %+v, %+v", raw, e)
		}
	})
}

func placeOnHostOS(t *testing.T, goos string) {
	t.Helper()
	origOS, origOff := hostOSFn, hostPlacementOff
	hostOSFn, hostPlacementOff = func() string { return goos }, false
	t.Cleanup(func() { hostOSFn, hostPlacementOff = origOS, origOff })
}
