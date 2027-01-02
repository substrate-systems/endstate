// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	gnomeModuleID = "desktop.gnome-clock-show-date"
	kdeModuleID   = "desktop.kde-electric-border-maximize"
)

// gnomeRepo and kdeRepo install one shipped desktop module into a fresh repository
// root, and point the capture seams at it.
func gnomeRepo(t *testing.T) string {
	return desktopRepo(t, filepath.Join("..", "..", "..", "modules", "desktop", "gnome-clock-show-date"), "gnome-clock-show-date", gnomeModuleID)
}

func kdeRepo(t *testing.T) string {
	return desktopRepo(t, filepath.Join("..", "..", "..", "modules", "desktop", "kde-electric-border-maximize"), "kde-electric-border-maximize", kdeModuleID)
}

// allowlistRepo does that for a module that is not shipped yet, in testdata/<fixtureDir>.
func allowlistRepo(t *testing.T, fixtureDir, moduleDir, moduleID string) string {
	return desktopRepo(t, filepath.Join("testdata", fixtureDir), moduleDir, moduleID)
}

// beside names the folders of shipped modules that the module refers to.
func desktopRepo(t *testing.T, sourceDir, moduleDir, moduleID string, beside ...string) string {
	t.Helper()
	root := t.TempDir()
	copies := map[string]string{filepath.Join("desktop", moduleDir): sourceDir}
	for _, folder := range beside {
		copies[folder] = filepath.Join("..", "..", "..", "modules", folder)
	}
	for to, from := range copies {
		fixture, err := os.ReadFile(filepath.Join(from, "module.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "modules", to)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), fixture, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldLoader, oldBackend := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn, desktopSettingsBackend
	oldShell := desktopShellInstalledFn
	t.Cleanup(func() {
		resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn, desktopSettingsBackend = oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldLoader, oldBackend
		desktopShellInstalledFn = oldShell
	})
	desktopShellInstalledFn = func(string) bool { return false }
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		// Application discovery never lists a desktop value, as on a real machine.
		return discovery.Result{}, nil
	}
	if catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root); err != nil || len(diagnostics) != 0 || catalog[moduleID] == nil {
		t.Fatalf("not a valid desktop module: %v %+v %+v", err, diagnostics, catalog)
	}
	return root
}

// The shipped modules start at the releases that passed the live acceptance and keep a
// setting across a desktop upgrade. An ordinary capture passes over any other release,
// and a capture that names the module says which releases it serves.
func TestShippedDesktopModulesServeTheirReleases(t *testing.T) {
	for _, test := range []struct {
		module, version string
		// unserved is the cause for a release outside the range, or "".
		unserved string
	}{
		{gnomeModuleID, "50.0", ""}, {gnomeModuleID, "50.1", ""}, {gnomeModuleID, "51.2", ""}, {gnomeModuleID, "52.0", ""}, {gnomeModuleID, "60.1", ""},
		{gnomeModuleID, "49.4", "This computer runs GNOME 49.4, and Endstate supports this setting on GNOME 50 or later. If yours is newer than the supported releases, update Endstate."},
		{gnomeModuleID, "51.beta", "This computer runs GNOME 51.beta, "},
		{kdeModuleID, "6.6.0", ""}, {kdeModuleID, "6.6.7", ""}, {kdeModuleID, "6.7.5", ""}, {kdeModuleID, "6.8.0", ""}, {kdeModuleID, "6.8.4", ""}, {kdeModuleID, "6.8.80", ""}, {kdeModuleID, "6.9.0", ""},
		{kdeModuleID, "6.5.4", "This computer runs KDE Plasma 6.5.4, and Endstate supports this setting on KDE Plasma 6.6 or later, before 7. If yours is newer than the supported releases, update Endstate."},
		{kdeModuleID, "5.27.11", "This computer runs KDE Plasma 5.27.11, "}, {kdeModuleID, "7.0.0", "This computer runs KDE Plasma 7.0.0, "},
	} {
		t.Run(test.module+" on "+test.version, func(t *testing.T) {
			root := map[string]func(*testing.T) string{gnomeModuleID: gnomeRepo, kdeModuleID: kdeRepo}[test.module](t)
			desktopSettingsBackend = versionedDesktop(test.version)
			discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
				return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}}, nil
			}
			capture := func(only string) *CaptureConfigSummary {
				t.Helper()
				raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "versions.jsonc"), Only: only}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
				if err != nil {
					t.Fatalf("runCaptureLinux: %+v", err)
				}
				return raw.(*CaptureResult).ConfigCapture
			}
			config := capture("")
			if test.unserved == "" {
				if config == nil || config.Counts.Captured != 1 || len(config.Diagnostics) != 0 {
					t.Fatalf("a supported release was not captured: %+v", config)
				}
				return
			}
			if config != nil && config.Counts.Captured+len(config.Diagnostics) != 0 {
				t.Fatalf("an ordinary capture reported an unsupported release: %+v", config)
			}
			config = capture("ripgrep," + test.module)
			if config == nil || config.Counts.Captured != 0 || len(config.Diagnostics) != 1 || config.Diagnostics[0].Status != bundle.CaptureBundleStatusSkipped || !strings.Contains(config.Diagnostics[0].Detail, test.unserved) {
				t.Fatalf("an unsupported release must be skipped with a cause and a next step: %+v", config)
			}
		})
	}
}

// versionedDesktop is a desktop of one release that holds no user value.
type versionedDesktop string

func (v versionedDesktop) Read(_ context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	return desktopsettings.Observation{User: desktopsettings.Value{Type: target.Type}, Scope: "test", Version: string(v)}, nil
}

func (versionedDesktop) Write(context.Context, desktopsettings.Target, string, desktopsettings.Value) error {
	return errors.New("a capture must not write")
}

// A host without the desktop's session keeps its packages. An ordinary capture
// says nothing about the desktop, and a capture that names the module says why it
// has no value. Exercise the system adapters without a session bus.
func TestHeadlessCaptureKeepsPackages(t *testing.T) {
	t.Setenv("HOME", "/isolated")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("PATH", t.TempDir())
	for _, test := range []struct{ name, module, fix string }{
		{"GNOME", gnomeModuleID, "log in to a GNOME session"},
		{"Plasma", kdeModuleID, "log in to a Plasma session"},
	} {
		run := func(t *testing.T, only string) (interface{}, *envelope.Error) {
			root := map[string]func(*testing.T) string{gnomeModuleID: gnomeRepo, kdeModuleID: kdeRepo}[test.module](t)
			desktopSettingsBackend = desktopBackends{gsettings: dconf.NewSystem(), kconfig: kconfig.NewSystem()}
			discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
				return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}}, nil
			}
			return runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "offline.jsonc"), Only: only}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
		}
		capture := func(t *testing.T, only string) *CaptureResult {
			raw, err := run(t, only)
			if err != nil {
				t.Fatalf("a missing desktop session failed the whole capture: %+v", err)
			}
			result := raw.(*CaptureResult)
			if len(result.AppsIncluded) != 1 {
				t.Fatalf("package capture was affected: %+v", result)
			}
			return result
		}
		t.Run(test.name+" in an ordinary capture", func(t *testing.T) {
			result := capture(t, "")
			if len(result.CaptureWarnings) != 0 || result.ConfigCapture != nil && (len(result.ConfigCapture.Diagnostics) != 0 || len(result.ConfigCapture.Modules) != 0) {
				t.Fatalf("an ordinary capture reported a desktop that does not run: %+v %+v", result.CaptureWarnings, result.ConfigCapture)
			}
		})
		t.Run(test.name+" by name and nothing else", func(t *testing.T) {
			_, err := run(t, test.module)
			if err == nil || err.Code != envelope.ErrCaptureFailed || !strings.Contains(err.Message, test.module) || !strings.Contains(err.Message, test.fix) {
				t.Fatalf("an empty capture hides why the named setting has no value: %+v", err)
			}
		})
		t.Run(test.name+" by name", func(t *testing.T) {
			result := capture(t, "ripgrep,"+test.module)
			if result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 0 || len(result.ConfigCapture.Diagnostics) != 1 {
				t.Fatalf("want one diagnostic and no captured set: %+v", result.ConfigCapture)
			}
			diagnostic := result.ConfigCapture.Diagnostics[0]
			if diagnostic.Status != bundle.CaptureBundleStatusFailed || diagnostic.Code != CapturePlanningDiscoveryFailed ||
				!strings.Contains(diagnostic.Detail, "desktop_runtime_unavailable") || !strings.Contains(diagnostic.Detail, test.fix) {
				t.Fatalf("desktop failure is not scoped, named and actionable: %+v", diagnostic)
			}
		})
	}
}

// Every desktop has a value for a shipped module, often the inherited default. It must
// not turn a capture that found nothing else into a success, unless it was asked for.
func TestADesktopSettingAloneIsNoSetup(t *testing.T) {
	root := gnomeRepo(t)
	desktopSettingsBackend = versionedDesktop("51.2")
	if _, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "ordinary.endstate")}); err == nil || err.Code != envelope.ErrCaptureFailed || !strings.Contains(err.Message, "--only") {
		t.Fatalf("a desktop value alone made a setup: %+v", err)
	}
	raw, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "named.endstate"), Only: gnomeModuleID})
	if err != nil || raw.(*CaptureResult).ConfigCapture.Counts.Captured != 1 {
		t.Fatalf("the named setting was not captured: %+v %+v", raw, err)
	}

	// The same holds when a file set was planned and then gave no payload.
	create := createCaptureBundleFn
	t.Cleanup(func() { createCaptureBundleFn = create })
	createCaptureBundleFn = func(request bundle.CaptureBundleRequest) (*bundle.CaptureBundleResult, error) {
		request.RequireUsefulPayload = true
		return create(request)
	}
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}}, nil
	}
	for only, accepted := range map[string]bool{"": false, "ripgrep," + gnomeModuleID: true} {
		_, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "planned.jsonc"), Only: only}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
		if (err == nil) != accepted {
			t.Fatalf("bundle with --only %q: %+v", only, err)
		}
	}
}
