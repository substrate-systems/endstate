// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"encoding/json"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"testing"
)

// Only an explicit Linux generation with a real desktop detector grants this lane.
func TestDesktopGenerationRequiresLinuxRestoreAndDesktopDetector(t *testing.T) {
	for _, test := range []struct {
		name, platform, strategy, detector string
		valid                              bool
	}{
		{"supported", "linux", "endstate-restore", "desktop", true},
		{"other-platform", "darwin", "endstate-restore", "desktop", false},
		{"other-strategy", "linux", "home-manager", "desktop", false},
		{"fake-path", "linux", "endstate-restore", "path", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"}
			detector := InstanceDetectorDef{ID: "session", Type: test.detector}
			if test.detector == "desktop" {
				detector.Desktop = &target
			} else {
				detector.Glob = "${home}"
			}
			module := Module{ModuleSchemaVersion: 3, ID: "desktop.clock", DisplayName: "Clock preference", Sensitivity: "low", Platforms: map[string]PlatformVariant{test.platform: {Realization: test.strategy, Config: &ConfigDef{InstanceDetectors: []InstanceDetectorDef{detector}, Sets: []ConfigSetDef{{ID: "preferences", Generations: []GenerationDef{{ID: "g1", Order: 1, Capture: &CaptureDef{DesktopValues: []CaptureDesktopValue{{Target: target, Dest: "clock.json"}}}, Restore: []RestoreDef{{Type: "desktop-value", Source: "clock.json", Desktop: &target}}}}}}}}}}
			raw, err := json.Marshal(module)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := ParseModuleJSON(raw)
			if err == nil {
				err = validateModule(parsed, "fixture/module.jsonc")
			}
			if (err == nil) != test.valid {
				t.Fatalf("desktop validation: %v", err)
			}
			if test.valid {
				projected := ProjectModuleForPlatform(parsed, "linux")
				instances, err := DiscoverInstances(projected, nil, DiscoveryOptions{})
				if err == nil || len(instances) != 0 {
					t.Fatalf("unavailable production desktop fabricated an instance: %+v %v", instances, err)
				}
			}
		})
	}
}

func lockGraceModule(detector, capture, restore desktopsettings.Target) Module {
	return Module{ModuleSchemaVersion: 3, ID: "desktop.lock-grace", DisplayName: "Lock grace", Sensitivity: "low", Platforms: map[string]PlatformVariant{"linux": {Realization: "endstate-restore", Config: &ConfigDef{
		InstanceDetectors: []InstanceDetectorDef{{ID: "session", Type: "desktop", Desktop: &detector}},
		Sets: []ConfigSetDef{{ID: "preferences", Generations: []GenerationDef{{ID: "g1", Order: 1,
			Capture: &CaptureDef{DesktopValues: []CaptureDesktopValue{{Target: capture, Dest: "lock-grace.json"}}},
			Restore: []RestoreDef{{Type: "desktop-value", Source: "lock-grace.json", Desktop: &restore}}}}}}}}}}
}

func validateLockGraceModule(t *testing.T, module Module) error {
	t.Helper()
	raw, err := json.Marshal(module)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseModuleJSON(raw)
	if err != nil {
		return err
	}
	return validateModule(parsed, "fixture/module.jsonc")
}

// One key is one target. A bound or a format that differs between the detector, the
// capture read and the restore write would let a payload pass a check it was never
// held to. kdeglobals is a valid target file, and a nested group is its own key.
func TestIntegerDesktopTargetKeepsOneDefinitionAcrossItsUses(t *testing.T) {
	bound := func(n int64) *int64 { return &n }
	lockGrace := func(min, max *int64) desktopsettings.Target {
		return desktopsettings.Target{File: "kscreenlockerrc", Group: "Daemon", Key: "LockGrace", Type: "integer", Min: min, Max: max}
	}
	same := lockGrace(bound(0), bound(3600))
	terminal := func(format string) desktopsettings.Target {
		return desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "TerminalApplication", Type: "string", Format: format}
	}
	nested := desktopsettings.Target{File: "powerdevilrc", Group: "AC", Subgroups: []string{"Display"}, Key: "TurnOffDisplayIdleTimeoutSec", Type: "integer", Min: bound(0), Max: bound(7200)}
	for _, test := range []struct {
		name                       string
		detector, capture, restore desktopsettings.Target
		valid                      bool
	}{
		{"one definition, a zero minimum", same, same, same, true},
		{"restore widens the maximum", same, same, lockGrace(bound(0), bound(99999)), false},
		{"capture raises the minimum", same, lockGrace(bound(1), bound(3600)), same, false},
		{"detector disagrees", lockGrace(bound(0), bound(60)), same, same, false},
		{"integer target without bounds", lockGrace(nil, nil), lockGrace(nil, nil), lockGrace(nil, nil), false},
		{"integer target without a maximum", lockGrace(bound(0), nil), lockGrace(bound(0), nil), lockGrace(bound(0), nil), false},
		{"inverted range", lockGrace(bound(10), bound(5)), lockGrace(bound(10), bound(5)), lockGrace(bound(10), bound(5)), false},
		{"one string definition in kdeglobals", terminal("program-name"), terminal("program-name"), terminal("program-name"), true},
		{"restore changes the string format", terminal("program-name"), terminal("program-name"), terminal("plugin-id"), false},
		{"string target without a format", terminal(""), terminal(""), terminal(""), false},
		{"one nested definition", nested, nested, nested, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateLockGraceModule(t, lockGraceModule(test.detector, test.capture, test.restore)); (err == nil) != test.valid {
				t.Fatalf("valid=%v want %v: %v", err == nil, test.valid, err)
			}
		})
	}
}
