// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

type profileFlatpak struct {
	fakeBrewDriver
	installed   []flatpak.ConfigInstallation
	launcher    string
	launcherErr error
	accessible  bool
	askedPaths  []string
	askedEnv    []string
}

func (d *profileFlatpak) ConfigInstallations(context.Context, string) ([]flatpak.ConfigInstallation, error) {
	return d.installed, nil
}

func (d *profileFlatpak) ConfigProfileLauncher(context.Context, flatpak.ConfigInstallation) (string, error) {
	return d.launcher, d.launcherErr
}

func packagedProfileLauncher(t *testing.T, appID string) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, appID+".desktop")
	entry := "[Desktop Entry]\nType=Application\nName=Paint\nName[de]=Zeichnen\nComment[de]=Bilder bearbeiten\nExec=flatpak run " + appID + "\n"
	if err := os.WriteFile(path, []byte(entry), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	return path
}

func (d *profileFlatpak) DefaultConfigAccessible(_ context.Context, _ flatpak.ConfigInstallation, paths, redirects []string) (bool, error) {
	d.askedPaths, d.askedEnv = paths, redirects
	return d.accessible, nil
}

func TestConfigEvidenceUsesTheQualifiedFlatpakProfile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux XDG coordinates")
	}
	const id = "apps.paint"
	const ref = "org.example.Paint"
	available := flatpak.ConfigInstallation{Ref: ref + "/x86_64/stable", Version: "3.2.8", Scope: "user"}
	other := flatpak.ConfigInstallation{Ref: ref + "/x86_64/stable", Version: "3.2.8", Scope: "system"}
	future := flatpak.ConfigInstallation{Ref: ref + "/x86_64/stable", Version: "3.4.0", Scope: "user"}
	mod := &modules.Module{ID: id, FlatpakProfileRef: ref, Config: &modules.ConfigDef{
		InstanceDetectors: []modules.InstanceDetectorDef{{Type: "path", Glob: "${xdg.config}/paint/3.2", ProfileMarker: "settings.ini", ProfileOverrideEnv: "EXAMPLE_PAINT_PROFILE"}},
		Sets: []modules.ConfigSetDef{{ID: "assets", Generations: []modules.GenerationDef{{ID: "g1", Matches: []modules.VersionSelectorDef{{VersionRange: ">=3.2 <3.3"}},
			Restore: []modules.RestoreDef{{Target: "${xdg.config}/paint/3.2/palette.dat"}},
		}}}},
	}}
	ctx := context.Background()
	launcher := packagedProfileLauncher(t, ref)
	root := filepath.Join(t.TempDir(), "config")
	profile := filepath.Join(root, "paint", "3.2")
	oldDriver := newFlatpakDriverFn
	t.Cleanup(func() { newFlatpakDriverFn = oldDriver })
	base := configRestoreEvidenceSourceFunc(func(_ context.Context, request configRestoreDetectionRequest) (configRestoreDetectionEvidence, error) {
		if _, present := request.Modules[id]; present || request.Modules["apps.other"] == nil {
			t.Errorf("qualified profile used ordinary evidence: %v", request.Modules)
		}
		return configRestoreDetectionEvidence{}, nil
	})
	request := configRestoreDetectionRequest{Modules: map[string]*modules.Module{id: mod, "apps.other": {ID: "apps.other"}}}
	for _, tc := range []struct {
		name       string
		installed  []flatpak.ConfigInstallation
		launcher   string
		accessible bool
		redirected bool
		unstarted  bool
		failure    string
	}{
		{name: "active default", installed: []flatpak.ConfigInstallation{available}, accessible: true},
		{name: "settings folder not made", installed: []flatpak.ConfigInstallation{available}, accessible: true, unstarted: true},
		{name: "absent"},
		{name: "unsupported release series", installed: []flatpak.ConfigInstallation{future}, failure: "no supported profile"},
		{name: "ambiguous copies", installed: []flatpak.ConfigInstallation{available, other}, failure: "more than one"},
		{name: "sandbox cannot use default profile", installed: []flatpak.ConfigInstallation{available}, failure: "writable default profile"},
		{name: "host override", installed: []flatpak.ConfigInstallation{available}, redirected: true, failure: "overridden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &profileFlatpak{installed: tc.installed, launcher: launcher, accessible: tc.accessible}
			newFlatpakDriverFn = func() (driver.Driver, error) { return backend, nil }
			if tc.redirected {
				t.Setenv("EXAMPLE_PAINT_PROFILE", "redirected")
			}
			if tc.unstarted {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "missing"))
			} else {
				t.Setenv("XDG_CONFIG_HOME", root)
				if err := os.MkdirAll(profile, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(profile, "settings.ini"), []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := readConfigEvidence(ctx, base, request)
			if err != nil {
				t.Fatal(err)
			}
			packages := got.PackagesByModule[id]
			if tc.accessible && len(tc.installed) == 1 {
				if len(packages) != 1 || packages[0].DefaultProfile == tc.unstarted || packages[0].RawVersion != available.Version {
					t.Fatalf("qualified evidence: %+v", packages)
				}
				want := []string{profile, filepath.Join(profile, "palette.dat")}
				if tc.unstarted {
					want = nil
				}
				if !slices.Equal(backend.askedPaths, want) || !slices.Contains(backend.askedEnv, "EXAMPLE_PAINT_PROFILE") {
					t.Fatalf("default profile checked paths %q and env %v; want paths %q and the profile override variable", backend.askedPaths, backend.askedEnv, want)
				}
			} else if len(packages) != 0 {
				t.Fatalf("unqualified installation became evidence: %+v", packages)
			}
			if tc.failure != "" {
				if len(got.Failures) != 1 || !strings.Contains(got.Failures[0].Detail, tc.failure) {
					t.Errorf("failure = %+v, want %q", got.Failures, tc.failure)
				}
			} else if len(got.Failures) != 0 {
				t.Errorf("unexpected failures: %+v", got.Failures)
			}
		})
	}
}
