// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// A program whose module installs the Flatpak is captured as that Flatpak, once,
// even when the package catalogue also knows a Nix attribute for it. A program
// that the person installed with Nix, and one whose module needs an
// administrator, keep the Nix reference.
func TestRunCaptureLinux_ModuleFlatpakReplacesTheCatalogueNixCopy(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ENDSTATE_ROOT", repo)
	oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn
	t.Cleanup(func() {
		resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn = oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak
	})
	resolveRepoRootFn = func() string { return repo }
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	newFlatpakDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "com.google.Chrome", DisplayName: "Google Chrome"}}}, nil
	}
	const pin = "github:NixOS/nixpkgs/1111111111111111111111111111111111111111#"
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{
			SchemaVersion: discovery.SchemaVersion,
			Sources:       []discovery.SourceStatus{{ID: "debian-explicit", State: discovery.SourceSucceeded}},
			Resolved: []discovery.ResolvedIntent{
				{ID: "alacritty", Installable: pin + "alacritty", Equivalents: map[string][]string{"apt": {"alacritty"}}},
				{ID: "firefox", Installable: pin + "firefox"},
				{ID: "google-chrome", Installable: pin + "google-chrome", Equivalents: map[string][]string{"apt": {"google-chrome-stable"}}},
				{ID: "ripgrep", Installable: pin + "ripgrep", Equivalents: map[string][]string{"apt": {"ripgrep"}}},
			},
			Counts: discovery.Counts{Discovered: 4, Resolved: 4, Selected: 4},
		}, nil
	}
	out := filepath.Join(t.TempDir(), "captured.jsonc")
	withFakeGenerations(nil, nil, func() {
		if _, captureErr := RunCapture(CaptureFlags{Out: out, Sanitize: true}); captureErr != nil {
			t.Fatalf("capture: %+v", captureErr)
		}
	})
	want := map[string][2]string{
		"alacritty":     {"", pin + "alacritty"},
		"firefox":       {"", pin + "firefox"},
		"google-chrome": {"flatpak", "com.google.Chrome"},
		"ripgrep":       {"", pin + "ripgrep"},
	}
	var written struct {
		Apps []struct {
			ID, Driver  string
			Refs        map[string]string
			Equivalents map[string][]string
		}
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, out), &written); err != nil {
		t.Fatal(err)
	}
	apps := written.Apps
	if len(apps) != len(want) {
		t.Fatalf("want %d apps without a second Chrome, got %+v", len(want), apps)
	}
	for _, app := range apps {
		if got := [2]string{app.Driver, app.Refs["linux"]}; got != want[app.ID] {
			t.Errorf("%s: captured as %v, want %v", app.ID, got, want[app.ID])
		}
		if app.ID == "google-chrome" && len(app.Equivalents["apt"]) != 1 {
			t.Errorf("Chrome lost its distribution names: %+v", app.Equivalents)
		}
	}
}
