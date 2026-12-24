// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// An owner declared outside the settings catalog keeps its configuration; the
// independently detected files are dropped and the user is told why.
func TestProjectCaptureHomeManagerPreservesDeclaredExternalOwner(t *testing.T) {
	old := captureGOOSFn
	t.Cleanup(func() { captureGOOSFn = old })
	captureGOOSFn = func() string { return "linux" }
	home := &manifest.HomeManagerConfig{Flake: "github:owner/dots#me"}
	flags := &CaptureFlags{linuxUnreadSettings: []string{"apps.ripgrep"}, linuxConfigFiles: []bundle.SettingsFileCapturePlan{{CandidateID: "apps.ripgrep", Target: "${home}/.ripgreprc"}}}

	got, warnings := projectCaptureHomeManager(home, flags, captureSelection{})

	if got == nil || got.Flake != "github:owner/dots#me" || got.Settings != nil {
		t.Fatalf("external owner was changed: %+v", got)
	}
	if len(flags.linuxConfigFiles) != 0 {
		t.Fatalf("detected files were added beside the external owner: %+v", flags.linuxConfigFiles)
	}
	if len(flags.linuxUnreadSettings) != 0 {
		t.Fatalf("the kept configuration reads as lost: %q", flags.linuxUnreadSettings)
	}
	if len(warnings) != 1 || warnings[0].Code != "home_manager_ownership_preserved" {
		t.Fatalf("warnings = %+v", warnings)
	}
}

// Home Manager places its files as links, and discovery takes no link. A save that keeps the
// recorded settings of a program did not lose them.
func TestSettingsThatHomeManagerKeepsAreNotLost(t *testing.T) {
	old := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = old })
	resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
	flags := &CaptureFlags{linuxUnreadSettings: []string{"apps.poetry", "apps.ripgrep"}}
	home := &manifest.HomeManagerConfig{Settings: &manifest.HomeManagerSettings{Programs: map[string]any{"ripgrep": map[string]any{"enable": true}}}}
	if got, _ := limitHomeManager(home, flags, captureSelection{}); got == nil {
		t.Fatal("the recorded settings are gone")
	}
	if !slices.Equal(flags.linuxUnreadSettings, []string{"apps.poetry"}) {
		t.Errorf("lost: %q, want only the one that Home Manager does not have", flags.linuxUnreadSettings)
	}
	// Nobody can say what a whole configuration holds.
	for _, home := range []*manifest.HomeManagerConfig{{Config: "./home.nix"}, {Flake: "github:example/home"}} {
		flags.linuxUnreadSettings = []string{"apps.poetry"}
		if got, _ := limitHomeManager(home, flags, captureSelection{}); got == nil || flags.linuxUnreadSettings != nil {
			t.Errorf("%+v: lost %q, want nothing beside the kept configuration %v", home, flags.linuxUnreadSettings, got)
		}
	}
}
