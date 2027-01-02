// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// A place that the engine found itself is a path already. A restore takes it as it is.
func TestAPlaceThatTheEngineFoundIsNotExpanded(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home$ENDSTATE_TEST_BC")
	t.Setenv("ENDSTATE_TEST_BC", "wrong")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	declared, ok := declaredTarget(modules.RestoreDef{Type: "copy", Target: "${home}/x"}, restore.NewTargetNames())
	written, found := restore.WriteTargetOf(restore.RestoreAction{Type: "copy", Target: "~/x"})
	if !ok || !found || !declared.Same(written) {
		t.Errorf("the target of a module is %+v (%v), the entry of a setup writes %+v (%v)", declared, ok, written, found)
	}

	// On Linux the files of a Flatpak go to the folder that another copy of the app reads.
	placeOnHostOS(t, "linux")
	demo := &modules.Module{ID: "apps.demo", Platforms: map[string]modules.PlatformVariant{"linux": {
		Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "org.example.Demo"}, Equivalents: map[string][]string{"apt": {"demo"}},
	}}}
	entries := []manifest.RestoreEntry{{Type: "copy", Source: "x", Target: "~/.var/app/org.example.Demo/config/demo/a.json"}}
	lanes := []configRestoreLegacyLane{{moduleID: "apps.demo", selected: true, restoreEntries: entries}}
	sources := demo.SourceIdentities()
	copied := ApplyAction{Status: "present", Copy: manifest.InstalledCopy{Package: sources[len(sources)-1]}}
	sideLanes{catalog: map[string]*modules.Module{"apps.demo": demo}}.placeFiles(lanes, []ApplyAction{copied}, false)
	action := convertToActions(lanes[0].restoreEntries)[0]
	if got, want := restore.DescribeTarget(action), filepath.Join(home, ".config", "demo", "a.json"); got != want {
		t.Errorf("a restore writes %s, want %s", got, want)
	}
}
