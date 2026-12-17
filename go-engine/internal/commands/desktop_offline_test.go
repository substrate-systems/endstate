// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	gnomeModuleID = "desktop.gnome-clock-show-date"
	kdeModuleID   = "desktop.kde-electric-border-maximize"
)

// gnomeRepo installs the reviewed GNOME allowlist fixture into a fresh repository
// root, and points the capture seams at it. The shipped catalogue stays untouched.
func gnomeRepo(t *testing.T) string {
	return allowlistRepo(t, "gnome-allowlist", "gnome-clock-show-date", gnomeModuleID, "GNOME clock shows the date")
}

// allowlistRepo does that for the reviewed allowlist fixture in testdata/<fixtureDir>.
func allowlistRepo(t *testing.T, fixtureDir, moduleDir, moduleID, displayName string) string {
	t.Helper()
	root := t.TempDir()
	fixture, err := os.ReadFile(filepath.Join("testdata", fixtureDir, "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "modules", "desktop", moduleDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldLoader, oldBackend := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn, desktopSettingsBackend
	t.Cleanup(func() {
		resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn, desktopSettingsBackend = oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldLoader, oldBackend
	})
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{Counts: discovery.Counts{Discovered: 1, Selected: 1, Settings: 1, SettingsOnly: 1}, Settings: []discovery.SettingsCandidate{{ID: moduleID, ModuleID: moduleID, DisplayName: displayName, Portability: discovery.PortabilityConfigOnly, Actions: []discovery.SettingsAction{discovery.SettingsCapture}}}}, nil
	}
	if catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root); err != nil || len(diagnostics) != 0 || len(catalog) != 1 {
		t.Fatalf("allowlist fixture is not a valid module: %v %+v %+v", err, diagnostics, catalog)
	}
	return root
}

// kdeRepo installs the reviewed KDE allowlist fixture into a fresh repository root.
func kdeRepo(t *testing.T) string {
	return allowlistRepo(t, "kde-allowlist", "kde-electric-border-maximize", kdeModuleID, "KDE maximizes a window dragged to the top edge")
}

// A headless capture must keep the package and report the unavailable desktop.
// Exercise the system adapters without access to a session bus or desktop tools.
func TestHeadlessCaptureKeepsPackages(t *testing.T) {
	t.Setenv("HOME", "/isolated")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("PATH", t.TempDir())
	for _, test := range []struct {
		name    string
		repo    func(*testing.T) string
		backend desktopsettings.Mutator
		fix     string
	}{
		{"GNOME without tools", gnomeRepo, dconf.NewSystem(), "install the dconf command line tools"},
		{"Plasma without a bus", kdeRepo, kconfig.NewSystem(), "logged-in Plasma session"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := test.repo(t)
			desktopSettingsBackend = test.backend
			oldDiscovery := discoverLinuxFn
			discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
				result, err := oldDiscovery(ctx, request, r)
				result.SchemaVersion = discovery.SchemaVersion
				result.Resolved = []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}
				return result, err
			}
			raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "offline.jsonc")}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
			if err != nil {
				t.Fatalf("a missing desktop session failed the whole capture: %+v", err)
			}
			result := raw.(*CaptureResult)
			if len(result.AppsIncluded) != 1 || result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 0 {
				t.Fatalf("package capture was affected: %+v", result)
			}
			diagnostics := result.ConfigCapture.Diagnostics
			if len(diagnostics) != 1 || diagnostics[0].Status != bundle.CaptureBundleStatusFailed || diagnostics[0].Code != CapturePlanningDiscoveryFailed ||
				!strings.Contains(diagnostics[0].Detail, "desktop_runtime_unavailable") || !strings.Contains(diagnostics[0].Detail, test.fix) {
				t.Fatalf("desktop failure is not scoped, named and actionable: %+v", diagnostics)
			}
		})
	}
}
