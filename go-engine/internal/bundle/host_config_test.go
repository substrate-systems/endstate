// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/verifier"
)

// A Windows capture's config entries on Linux: a module with platforms.linux
// restores from the same captured payload to its Linux target, a module
// without one keeps only its portable entries, and a module left with no
// entry loses its schema-v2 lane so the restore inputs stay valid.
func TestProjectConfigForHost(t *testing.T) {
	catalog := map[string]*modules.Module{
		"apps.vscode": {ID: "apps.vscode", Platforms: map[string]modules.PlatformVariant{"linux": {
			Class: modules.ClassExact,
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/vscode/settings.json",
				Target: "~/.var/app/com.visualstudio.code/config/Code/User/settings.json", Backup: true}},
			Verify: []modules.VerifyDef{{Type: "file-exists", Path: "~/.var/app/com.visualstudio.code/config/Code/User/settings.json"}},
		}}},
		"apps.git":     {ID: "apps.git"},
		"apps.notepad": {ID: "apps.notepad"},
	}
	mf := &manifest.Manifest{
		Version: 2,
		LegacyConfigLanes: []manifest.LegacyConfigLane{
			{CaptureID: "legacy-vscode", ModuleID: "apps.vscode", PayloadRoot: "configs/vscode-legacy"},
			{CaptureID: "legacy-notepad", ModuleID: "apps.notepad", PayloadRoot: "configs/notepad-legacy"},
		},
		Restore: []manifest.RestoreEntry{
			{Type: "copy", Source: "./configs/vscode-legacy/settings.json", Target: `%APPDATA%\Code\User\settings.json`,
				FromModule: "apps.vscode", LegacyCaptureID: "legacy-vscode"},
			{Type: "copy", Source: "./configs/git/.gitconfig", Target: "~/.gitconfig", FromModule: "apps.git"},
			{Type: "copy", Source: "./configs/git/system", Target: `%PROGRAMDATA%\Git\config`, FromModule: "apps.git"},
			{Type: "copy", Source: "./configs/notepad-legacy/a", Target: `%APPDATA%\Notepad\a`,
				FromModule: "apps.notepad", LegacyCaptureID: "legacy-notepad"},
		},
		Verify: []manifest.VerifyEntry{{Type: "file-exists", Path: `%APPDATA%\Code\User\settings.json`}},
	}

	report := ProjectConfigForHost(mf, catalog, "linux")

	byModule := map[string][]manifest.RestoreEntry{}
	for _, entry := range mf.Restore {
		if modules.HasWindowsVariable(entry.Target) || modules.HasWindowsVariable(entry.Source) {
			t.Errorf("entry %+v names a Windows path on Linux", entry)
		}
		byModule[entry.FromModule] = append(byModule[entry.FromModule], entry)
	}
	vscode := byModule["apps.vscode"]
	if len(vscode) != 1 || vscode[0].Source != "./configs/vscode-legacy/settings.json" ||
		vscode[0].LegacyCaptureID != "legacy-vscode" || vscode[0].Target == "" || !vscode[0].Backup {
		t.Errorf("vscode entries = %+v, want the Linux entry reading the captured payload under its lane", vscode)
	}
	if git := byModule["apps.git"]; len(git) != 1 || git[0].Target != "~/.gitconfig" {
		t.Errorf("git entries = %+v, want only the portable entry", git)
	}
	if len(byModule["apps.notepad"]) != 0 || len(mf.LegacyConfigLanes) != 1 || mf.LegacyConfigLanes[0].ModuleID != "apps.vscode" {
		t.Errorf("notepad entries = %+v, lanes = %+v; want notepad dropped with its lane", byModule["apps.notepad"], mf.LegacyConfigLanes)
	}
	if len(mf.Verify) != 1 || mf.Verify[0].Path != "~/.var/app/com.visualstudio.code/config/Code/User/settings.json" {
		t.Errorf("verify = %+v, want only the Linux verify entry", mf.Verify)
	}
	if len(report.NotCarried) != 1 || report.NotCarried[0] != "apps.notepad" {
		t.Errorf("not carried = %v, want [apps.notepad]", report.NotCarried)
	}

	untouched := &manifest.Manifest{Restore: []manifest.RestoreEntry{{Type: "copy", Target: `%APPDATA%\x`, FromModule: "apps.git"}}}
	ProjectConfigForHost(untouched, catalog, "windows")
	if len(untouched.Restore) != 1 {
		t.Errorf("windows projection changed the entries: %+v", untouched.Restore)
	}
}

// An older save keeps the entry whose place the module had on this system then. It does
// not keep one that the module had on another system.
func TestProjectConfigForHostKeepsAFormerTarget(t *testing.T) {
	former := func(goos, target string) modules.FormerTarget {
		return modules.FormerTarget{On: []string{goos}, Type: "copy", Target: target, Module: "apps.demo"}
	}
	catalog := map[string]*modules.Module{"apps.demo": {ID: "apps.demo",
		Platforms: map[string]modules.PlatformVariant{"linux": {Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/now", Target: "~/.now"}}}},
		Former:    []modules.FormerTarget{former("linux", "~/.old"), former("darwin", "~/.other"), former("linux", `%APPDATA%\Demo`)},
	}}
	mf := &manifest.Manifest{Version: 1}
	for _, target := range []string{"~/.old", "~/.other", "~/.old/below", `%APPDATA%\Demo`} {
		mf.Restore = append(mf.Restore, manifest.RestoreEntry{Type: "copy", Source: "./configs/demo/file", Target: target, FromModule: "apps.demo"})
	}
	ProjectConfigForHost(mf, catalog, "linux")
	var targets []string
	for _, entry := range mf.Restore {
		targets = append(targets, entry.Target)
	}
	if want := []string{"~/.now", "~/.old"}; !slices.Equal(targets, want) {
		t.Errorf("targets = %v, want %v", targets, want)
	}
}

// A mapped module's own Windows verify entry reaches the manifest without a
// module mark; on Linux it must give way to the platforms.linux verify, or
// verify reports a Windows-only check as drift.
func TestProjectConfigForHost_ReplacesModuleVerify(t *testing.T) {
	catalog := map[string]*modules.Module{"apps.vscode": {
		ID:     "apps.vscode",
		Verify: []modules.VerifyDef{{Type: "command-exists", Command: "code"}},
		Platforms: map[string]modules.PlatformVariant{"linux": {
			Class:   modules.ClassExact,
			Install: &modules.PlatformInstall{Ref: "com.visualstudio.code", Driver: "flatpak"},
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/vscode/settings.json",
				Target: "~/.var/app/com.visualstudio.code/config/Code/User/settings.json"}},
			Verify: []modules.VerifyDef{{Type: "file-exists", Path: "~/.var/app/com.visualstudio.code/config/Code/User/settings.json"}},
		}},
	}}
	mf := &manifest.Manifest{
		Restore: []manifest.RestoreEntry{{Type: "copy", Source: "./configs/vscode/settings.json",
			Target: `%APPDATA%\Code\User\settings.json`, FromModule: "apps.vscode"}},
		Verify: []manifest.VerifyEntry{
			{Type: "command-exists", Command: "code"},
			{Type: "command-exists", Command: "git"},
		},
	}
	ProjectConfigForHost(mf, catalog, "linux")
	want := []manifest.VerifyEntry{
		{Type: "command-exists", Command: "git"},
		{Type: "file-exists", Path: "~/.var/app/com.visualstudio.code/config/Code/User/settings.json"},
	}
	if len(mf.Verify) != len(want) || mf.Verify[0] != want[0] || mf.Verify[1] != want[1] {
		t.Errorf("verify = %+v, want %+v", mf.Verify, want)
	}
}

// A module that keeps its config in the registry has nothing to restore on
// Linux. Its registry restore and verify entries must be dropped and the
// module named, or restore and verify report failures for a Windows store.
func TestProjectConfigForHost_DropsRegistryEntries(t *testing.T) {
	catalog := map[string]*modules.Module{"apps.putty": {ID: "apps.putty"}}
	mf := &manifest.Manifest{
		Restore: []manifest.RestoreEntry{{Type: "registry-import", Source: "./configs/putty/PuTTY.reg",
			Target: `HKCU\Software\SimonTatham\PuTTY`, FromModule: "apps.putty"}},
		Verify: []manifest.VerifyEntry{
			{Type: "registry-key-exists", Path: `HKCU\Software\SimonTatham\PuTTY`},
			{Type: "registry-value-equals", Path: `HKCU\Software\SimonTatham\PuTTY`, ValueName: "Version", ValueType: "REG_SZ", Data: "1"},
		},
	}

	report := ProjectConfigForHost(mf, catalog, "linux")

	if len(mf.Restore) != 0 || len(mf.Verify) != 0 {
		t.Errorf("restore = %+v, verify = %+v; want both empty", mf.Restore, mf.Verify)
	}
	if len(report.NotCarried) != 1 || report.NotCarried[0] != "apps.putty" {
		t.Errorf("not carried = %v, want [apps.putty]", report.NotCarried)
	}
	for _, result := range verifier.RunVerify(mf.Verify) {
		if !result.Pass {
			t.Errorf("verify result %+v failed on the projected manifest", result)
		}
	}
}
