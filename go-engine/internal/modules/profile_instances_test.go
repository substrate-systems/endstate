// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVersionedProfileNeedsTheInstalledVersionAndItsMarker(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux XDG coordinates")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	profiles := filepath.Join(home, "config", "paint")
	for _, version := range []string{"3.0", "3.2"} {
		if err := os.MkdirAll(filepath.Join(profiles, version), 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := func(version string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(profiles, version, "settings.ini"), []byte("fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	marker("3.0")
	mod := &Module{
		ID: "apps.paint", ModuleSchemaVersion: 2, SourceSchemaVersion: 3, Platform: PlatformLinux,
		Config: &ConfigDef{InstanceDetectors: []InstanceDetectorDef{{
			ID: "profiles", Type: "path", Glob: "${xdg.config}/paint/*", VersionPattern: `^(?P<version>3\.[0-9]+)$`,
			ProfileMarker: "settings.ini",
		}}},
	}
	qualified := PackageEvidence{Backend: "flatpak", Ref: "org.example.Paint", RawVersion: "3.2.8", DefaultProfile: true}
	check := func(packages []PackageEvidence, wantVersion string) {
		t.Helper()
		got, err := DiscoverInstances(mod, packages, DiscoveryOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if wantVersion == "" {
			if len(got) > 0 {
				t.Errorf("unexpected usable profile: %+v", got[0].Version)
			}
		} else if len(got) != 1 || got[0].Version.Raw != wantVersion {
			t.Errorf("instances = %+v; want only %s", got, wantVersion)
		}
	}
	check(nil, "")
	check([]PackageEvidence{qualified}, "")
	marker("3.2")
	check([]PackageEvidence{qualified}, "3.2")
	check([]PackageEvidence{qualified, qualified}, "")
	qualified.RawVersion = "3.0.6"
	check([]PackageEvidence{qualified}, "3.0")
	qualified.RawVersion = "3"
	check([]PackageEvidence{qualified}, "")
	qualified.RawVersion = "3.2.8"
	qualified.DefaultProfile = false
	check([]PackageEvidence{qualified}, "")
}
