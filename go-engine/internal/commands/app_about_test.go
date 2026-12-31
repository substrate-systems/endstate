// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestToolsAreToldFromApps(t *testing.T) {
	was := nixToolFn
	t.Cleanup(func() { nixToolFn = was })
	nixToolFn = func(paths []string) bool { return len(paths) == 1 && paths[0] == "a tool" }
	for _, row := range []struct {
		source, ref, name string
		paths             []string
		tool              bool
	}{
		{source: "uninstall_list", name: "Example C++ 2022 Redistributable (x64) - 14.38.33130", tool: true},
		{source: "uninstall_list", name: "Example Desktop Runtime - 8.0.1 (x64)", tool: true},
		{source: "uninstall_list", name: "Example Graphics Driver 551.23", tool: true},
		{source: "winget", ref: "Example.SDK", name: "Example SDK 9", tool: true},
		{source: "winget", ref: "Microsoft.VCRedist.2015+.x64", tool: true},
		{source: "winget", ref: "Example.Runtime", name: "Runtime"},
		{source: "uninstall_list", name: "Example Display Driver Uninstaller"},
		{source: "uninstall_list", name: "Example Truck Driver 2"},
		{source: "uninstall_list", name: "Example Audio Editor"},
		{source: "chocolatey", ref: "example-core.extension", tool: true},
		{source: "chocolatey", ref: "KB1234567", tool: true},
		{source: "chocolatey", ref: "example-notes"},
		{source: "brew", ref: "example", tool: true},
		{source: "brew", ref: "cask:example"},
		{source: "brew", ref: "cask:example", name: "Example SDK"},
		{source: "brew", name: "Example"}, // which of the two it is, nothing says
		{source: "nix", ref: "example", paths: []string{"a tool"}, tool: true},
		{source: "nix", ref: "example", paths: []string{"an app"}},
		{source: "flatpak", ref: "org.example.Notes", name: "Notes"},
	} {
		if got := kindOf(row.source, row.ref, row.name, row.paths) == "tool"; got != row.tool {
			t.Errorf("%s %s %q: a tool: %v", row.source, row.ref, row.name, got)
		}
	}
}

func TestTheKindOfASavedAppIsThatOfItsPackageHere(t *testing.T) {
	was := hostOSFn
	t.Cleanup(func() { hostOSFn = was })
	both := manifest.App{Refs: map[string]string{"windows": "Example.Git", "darwin": "example-git"}, Driver: "brew"}
	hostOSFn = func() string { return "darwin" }
	for ref, kind := range map[string]string{"cask:example": "", "cask:homebrew/cask/example": "", "example": "tool"} { // without a driver
		if got := kindOfSaved(manifest.App{DisplayName: "Example SDK", Refs: map[string]string{"darwin": ref}}); got != kind {
			t.Errorf("%s has the kind %q, want %q", ref, got, kind)
		}
	}
	if kindOfSaved(both) != "tool" || kindOfSaved(manifest.App{Refs: map[string]string{"windows": "Example.Git"}}) != "" {
		t.Error("a Mac shows another kind")
	}
}
