// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// paintModule has one file, one folder, a second place for the folder, and rules for both.
func paintModule() *Module {
	place := func(at string) map[string]string { return map[string]string{PlatformLinux: at} }
	return &Module{
		ID: "apps.paint", DisplayName: "Paint",
		Matches: MatchCriteria{Winget: []string{"Example.Paint"}, PathExists: []string{`%ProgramFiles%\Paint\paint.exe`}},
		Verify:  []VerifyDef{{Type: "file-exists", Path: `%APPDATA%\Paint`}},
		Capture: &CaptureDef{
			Files: []CaptureFile{
				{Source: `%APPDATA%\Paint\keys.ini`, Dest: "apps/paint/keys.ini", Optional: true, Across: place("${xdg.config}/paint/keys.ini")},
				{Source: `%APPDATA%\Paint\Config\Brushes`, Dest: "apps/paint/Brushes", Optional: true, IncludeGlobs: []string{"*.brush"}, Across: place("${xdg.data}/paint/brushes")},
				{Source: `%LOCALAPPDATA%\Paint\Brushes`, Dest: "apps/paint/Brushes-local", Optional: true, Across: place("${xdg.data}/paint/brushes")},
				{Source: `%APPDATA%\Paint\windows.ini`, Dest: "apps/paint/windows.ini", Optional: true},
			},
			ExcludeGlobs:   []string{`**\*.log`, `**\Config\Brushes\old\**`},
			RegistryValues: []CaptureRegistryValue{{Key: `HKCU\Software\Paint`, ValueName: "Colour"}},
		},
		Restore: []RestoreDef{
			{Type: "merge-ini", Source: "./payload/apps/paint/keys.ini", Target: `%APPDATA%\Paint\keys.ini`, Backup: true, Optional: true},
			{Type: "copy", Source: "./payload/apps/paint/Brushes", Target: `%APPDATA%\Paint\Config\Brushes`, Backup: true, Optional: true, Exclude: []string{`**\*.lock`}},
			{Type: "copy", Source: "./payload/apps/paint/Brushes-local", Target: `%LOCALAPPDATA%\Paint\Brushes`, Optional: true},
			{Type: "copy", Source: "./payload/apps/paint/windows.ini", Target: `%APPDATA%\Paint\windows.ini`, Optional: true},
		},
		Secrets: &SecretsDef{Files: []string{`%APPDATA%\Paint\login.ini`, `%APPDATA%\Paint\Config\Brushes\shop\*`, `%APPDATA%\Paint\**\token.txt`, `%USERPROFILE%\.paint-login`}, RegistryKeys: []string{`HKCU\Software\Paint\Shop`}},
		Platforms: map[string]PlatformVariant{PlatformLinux: {Class: ClassExact, Install: &PlatformInstall{Ref: "paint"},
			Equivalents: map[string][]string{"apt": {"paint"}}}},
	}
}

func TestTheFormOfAModuleOnLinuxHasOnlyItsFilesForLinux(t *testing.T) {
	m := paintModule()
	form := FilterCatalogForPlatform(map[string]*Module{m.ID: m}, PlatformLinux)[m.ID]
	if form == nil || form == m {
		t.Fatalf("form = %+v", form)
	}
	var files, targets []string
	for _, file := range form.Capture.Files {
		files = append(files, file.Source+" as "+file.Dest)
	}
	for _, entry := range form.Restore {
		targets = append(targets, entry.Type+" "+entry.Source+" to "+entry.Target)
	}
	// Two files with one place on Linux: the save has the first.
	if want := []string{"${xdg.config}/paint/keys.ini as apps/paint/keys.ini", "${xdg.data}/paint/brushes as apps/paint/Brushes"}; !slices.Equal(files, want) {
		t.Errorf("files = %q", files)
	}
	// An older engine does not know the short forms.
	if want := []string{"merge-ini ./payload/apps/paint/keys.ini to ~/.config/paint/keys.ini", "copy ./payload/apps/paint/Brushes to ~/.local/share/paint/brushes"}; !slices.Equal(targets, want) {
		t.Errorf("targets = %q", targets)
	}
	if len(form.Verify)+len(form.Matches.PathExists)+len(form.Capture.RegistryKeys)+len(form.Capture.RegistryValues)+len(form.Secrets.RegistryKeys) != 0 {
		t.Errorf("the form has something of Windows: %+v", form)
	}
	if !slices.Equal(form.Capture.Files[1].IncludeGlobs, []string{"*.brush"}) || !form.Restore[1].Backup || !slices.Contains(form.Restore[1].Exclude, `**\*.lock`) {
		t.Errorf("the options of the folder are lost: %+v, %+v", form.Capture.Files[1], form.Restore[1])
	}
	for _, secret := range []string{"${xdg.config}/paint/login.ini", "~/.config/paint/login.ini", "${xdg.data}/paint/brushes/shop/*", "~/.local/share/paint/brushes/shop/*",
		"${xdg.data}/paint/brushes/**/token.txt", "${xdg.config}/paint/**/token.txt", "~/.paint-login"} {
		if !slices.Contains(form.Secrets.Files, secret) {
			t.Errorf("no secret %s in %q", secret, form.Secrets.Files)
		}
	}
	if !slices.Contains(form.Capture.ExcludeGlobs, `**\*.log`) || !slices.Contains(form.Capture.ExcludeGlobs, "**/paint/brushes/old/**") {
		t.Errorf("excludes = %q", form.Capture.ExcludeGlobs)
	}
	if again := FilterCatalogForPlatform(map[string]*Module{m.ID: form}, PlatformLinux)[m.ID]; again != form {
		t.Error("the form of a form is another one")
	}
	if len(m.Capture.Files) != 4 || len(m.Capture.ExcludeGlobs) != 2 || m.Restore[1].Target != `%APPDATA%\Paint\Config\Brushes` || len(m.Secrets.Files) != 4 {
		t.Error("the module itself changed")
	}
}

func TestAModuleWithoutAPlaceStaysOut(t *testing.T) {
	m := paintModule()
	for i := range m.Capture.Files {
		m.Capture.Files[i].Across = nil
	}
	if found := FilterCatalogForPlatform(map[string]*Module{m.ID: m}, PlatformLinux); len(found) != 0 {
		t.Errorf("found = %v", found)
	}
	if found := FilterCatalogForPlatform(map[string]*Module{"apps.paint": paintModule()}, PlatformDarwin); len(found) != 0 {
		t.Errorf("no file names a place on a Mac, and found = %v", found)
	}
}

func TestOnLinuxOnlyAPackageProvesTheApp(t *testing.T) {
	m := paintModule()
	catalog := FilterCatalogForPlatform(map[string]*Module{m.ID: m}, PlatformLinux)
	for name, test := range map[string]struct {
		app  manifest.App
		want int
	}{
		"its package":         {manifest.App{ID: "p", Refs: map[string]string{"linux": "paint"}, Installed: true}, 1},
		"another package":     {manifest.App{ID: "paint", DisplayName: "Paint", Refs: map[string]string{"linux": "paint-classic"}, Installed: true}, 0},
		"another source":      {manifest.App{ID: "paint", Driver: "flatpak", Refs: map[string]string{"linux": "paint"}, Installed: true}, 0},
		"its name":            {manifest.App{ID: "paint", DisplayName: "Paint", Installed: true}, 0},
		"its Windows package": {manifest.App{ID: "paint", Refs: map[string]string{"windows": "Example.Paint"}, Installed: true}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			for _, match := range []func(map[string]*Module, []manifest.App) []*Module{MatchModulesForApps, MatchModulesForAppsSelective, MatchModulesForAppsIncludingInstall} {
				if found := match(catalog, []manifest.App{test.app}); len(found) != test.want {
					t.Errorf("found = %v", found)
				}
			}
		})
	}
}

func TestACopyOfTheAppKeepsTargetsAndSecrets(t *testing.T) {
	m := paintModule()
	form := m.SavedOn(PlatformLinux)
	moved := form.ReadFrom(func(declared string) string { return strings.Replace(declared, "${xdg.config}/", "~/other/", 1) })
	if moved.Capture.Files[0].Source != "~/other/paint/keys.ini" || moved.Restore[0].Target != "~/.config/paint/keys.ini" {
		t.Errorf("moved = %+v, %+v", moved.Capture.Files[0], moved.Restore[0])
	}
	for _, secret := range []string{"~/other/paint/login.ini", "${xdg.config}/paint/login.ini"} {
		if !slices.Contains(moved.Secrets.Files, secret) {
			t.Errorf("no secret %s in %q", secret, moved.Secrets.Files)
		}
	}
	if form.Capture.Files[0].Source != "${xdg.config}/paint/keys.ini" {
		t.Error("the form itself changed")
	}
}

// Every shipped place keeps its file: no rule that was written for Linux names it.
func TestNoShippedFileForLinuxIsALogin(t *testing.T) {
	catalog, problems, err := GetCatalogWithDiagnostics("../../..")
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	forms := 0
	for id, m := range catalog {
		form := FilterCatalogForPlatform(map[string]*Module{id: m}, PlatformLinux)[id]
		crossings := m.Crossings(PlatformLinux)
		if m.EffectiveSchemaVersion() != 1 {
			continue
		}
		if (form != nil) != (len(crossings) > 0) {
			t.Errorf("%s: %d files and the form %v", id, len(crossings), form)
		}
		if form == nil {
			continue
		}
		forms++
		if len(form.Capture.Files) != len(form.Restore) {
			t.Errorf("%s: %d files and %d entries", id, len(form.Capture.Files), len(form.Restore))
		}
		for _, file := range form.Capture.Files {
			if form.holdsLogin(file.Source) {
				t.Errorf("%s: %s is withheld by %q", id, file.Source, form.Secrets.Files)
			}
		}
	}
	if forms == 0 {
		t.Error("the catalogue has no file for Linux")
	}
}
