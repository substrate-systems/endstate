// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A save from Windows can name a program only by its uninstall entry. The package of its module
// then finds the Linux version or the replacements, as for a program with a package.
func TestAnAppInstalledByHandFindsItsWayToLinux(t *testing.T) {
	catalog := readableCatalog(t)
	named := []string{"FileZilla Client 3.60.2", "Zotero 6", "RustDesk", "Equalizer APO", "Keypirinha 2.27", "Example Notes 4"}
	var listed []arp.Entry
	for _, name := range named {
		listed = append(listed, listedAs(name))
	}
	saved := oldComputer(t, catalog, listed)
	saved.CaptureOS = modules.PlatformWindows
	idOf := func(name string) string {
		for _, app := range saved.Apps {
			if app.DisplayName == name {
				return app.ID
			}
		}
		t.Fatalf("the save has no %s: %+v", name, saved.Apps)
		return ""
	}
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		plan := pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", saved), Target: "linux"})
		rows := map[string]handRow{}
		for _, name := range named {
			rows[name] = one(t, plan, idOf(name))
		}
		for name, ref := range map[string]string{"FileZilla Client 3.60.2": "org.filezillaproject.Filezilla", "Zotero 6": "org.zotero.Zotero"} {
			if row := rows[name]; row.Status != "to_install" || row.Driver != "flatpak" || row.Ref != ref {
				t.Errorf("%s: %+v", name, row)
			}
		}
		if row := rows["RustDesk"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != "consent_required" {
			t.Errorf("RustDesk: %+v", row)
		}
		if row := rows["Equalizer APO"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.SourceID != "chocolatey:equalizerapo" { // its replacements are listed under it
			t.Errorf("Equalizer APO: %+v %+v", row, row.Mapping)
		}
		if row := rows["Example Notes 4"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity {
			t.Errorf("an unknown program: %+v", row)
		}

		// What the save leaves out does not come back under its uninstall entry.
		out := saved
		out.LeftOut = []manifest.LeftOutApp{{Source: "winget", Ref: "DigitalScholar.Zotero", Name: "Zotero"}}
		row := one(t, pc.plan(PlanFlags{Manifest: pc.write("left-out.jsonc", out), Target: "linux"}), idOf("Zotero 6"))
		if row.Status != driver.StatusSkipped || row.Mapping == nil || !strings.Contains(row.Mapping.Note, "leaves out") {
			t.Errorf("an app that the save leaves out: %+v %+v", row, row.Mapping)
		}
	})
}

// apply and verify of a Linux computer go the same way, and a person's own manual app stays manual.
func TestTheWayToLinuxNeedsTheWholeCatalogue(t *testing.T) {
	catalog := readableCatalog(t)
	print := func(name string) *manifest.InstallFingerprint { return &manifest.InstallFingerprint{Key: name} }
	for _, test := range []struct {
		from, want string
		app        manifest.App
	}{
		{"windows", "chocolatey:filezilla", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client")}},
		{"windows", "", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client"), Manual: &manifest.ManualApp{VerifyPath: "x"}}},
		{"windows", "", manifest.App{ID: "a", DisplayName: "FileZilla"}},
		{"darwin", "", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client")}},
	} {
		mf := &manifest.Manifest{Version: 1, CaptureOS: test.from, Apps: []manifest.App{test.app}}
		projectTransfer(mf, "linux")
		addModuleRows(mf, catalog, nil, "", "linux")
		if got := mf.Apps[0].OwnPackage; got != test.want {
			t.Errorf("from %s, %+v: %q, want %q", test.from, test.app, got, test.want)
		}
	}
}

// Most modules name no package to install on Windows and recognise their app by one. That package
// is enough on the way to Linux, and changes nothing on Windows.
func TestTheOnlyPackageOfAModuleNamesTheAppOnLinux(t *testing.T) {
	catalog := readableCatalog(t)
	catalog["apps.linux-only"] = &modules.Module{ID: "apps.linux-only", DisplayName: "Linux Only", SourceSchemaVersion: 3, Platform: "linux"}
	placed := func(from, goos, name string) manifest.App {
		mf := &manifest.Manifest{Version: 1, CaptureOS: from, Apps: []manifest.App{{ID: "example", DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: "Example"}}}}
		projectTransfer(mf, goos)
		addModuleRows(mf, catalog, nil, filepath.Join("..", "..", ".."), goos)
		return mf.Apps[0]
	}
	var missed []string
	for id, m := range modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows) {
		listed := m.Matches.UninstallDisplayName
		if !strings.HasPrefix(id, "apps.") || strings.HasPrefix(m.WindowsPackage(), modules.CatalogPrefix) && len(listed) == 0 || len(listed) > 0 &&
			!slices.ContainsFunc(listed, func(pattern string) bool { return installedName(pattern).MatchString(m.DisplayName) }) {
			continue // nothing on Windows names the app, or a display name that no uninstall entry has
		}
		app := placed("windows", "linux", m.DisplayName)
		if app.OwnPackage == "" {
			missed = append(missed, id)
			continue
		}
		if app.OwnPackage != m.WindowsPackage() {
			t.Errorf("%s is placed as %s, want %s", m.DisplayName, app.OwnPackage, m.WindowsPackage())
		}
		if app := placed("windows", "windows", m.DisplayName); app.OwnPackage != m.OwnWindowsPackage() {
			t.Errorf("%s gets %q on Windows", m.DisplayName, app.OwnPackage)
		}
	}
	slices.Sort(missed)
	if want := []string{ // three of them only by the major version of their package
		"apps.fences", "apps.gpg4win", "apps.mediamonkey", "apps.pycharm", "apps.python-3-14", "apps.royal-ts", "apps.temurin-8-jre", "apps.yubikey-manager-cli",
	}; !slices.Equal(missed, want) {
		t.Errorf("not found by their own name: %q, want %q", missed, want)
	}
	for name, want := range map[string]string{
		"VLC media player": "winget:VideoLAN.VLC", "Krita (x64) 5.2.2": "winget:KDE.Krita",
		"Git": "winget:Git.Git", "Plex Media Server": "winget:Plex.PlexMediaServer", "Plex": "",
		"GIMP 3.0.4": "winget:GIMP.GIMP.3", "GIMP 2.10.38": "winget:GIMP.GIMP", "Aria 2.1": "",
		"Microsoft Visual Studio Code (User)": "winget:Microsoft.VisualStudioCode", "KeePass Password Safe 1.43": "", "Rust": "",
		"PuTTY release 0.81 (64-bit)": "winget:PuTTY.PuTTY", "FreeCAD 1.0.0 (Installed for Current User)": "winget:FreeCAD.FreeCAD",
		"Microsoft Visual Studio Code Insiders (User)": "", "PuTTY Tray": "", "Git LFS version 3.5.1": "",
		// No module is for these, and catalog/app-facts.json names them.
		"Epic Games Launcher": "winget:EpicGames.EpicGamesLauncher", "GOG GALAXY": "winget:GOG.Galaxy", "ImgBurn": "winget:LIGHTNINGUK.ImgBurn",
		"SyncTrayzor (x64) version 1.1.29": "winget:GermanCoding.SyncTrayzor", "CrystalDiskMark 8.0.5": "winget:CrystalDewWorld.CrystalDiskMark",
		"Epic Games Launcher Prerequisites (x64)": "", "Google Drive Plug-in": "", "Focusrite Control 2": "",
		"VLC media player skin pack": "", "Firefox Developer Edition": "",
	} {
		if got := placed("windows", "linux", name).OwnPackage; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// What a save leaves out stays out under every name that brings the app, also for an app without a module.
func TestAnAppThatIsLeftOutStaysOutOnLinux(t *testing.T) {
	catalog := readableCatalog(t)
	for _, test := range []struct{ entry, source, ref, name string }{
		{"Microsoft Visual Studio Code (User)", "msstore", "XPEXAMPLE", "Microsoft Visual Studio Code (User)"},
		{"Microsoft Visual Studio Code (User)", "chocolatey", "vscode.install", "Microsoft Visual Studio Code (User)"},
		{"Microsoft Visual Studio Code (User)", "winget", "Microsoft.VisualStudioCode", ""},
		{"PuTTY release 0.81 (64-bit)", "chocolatey", "putty.install", "PuTTY release 0.81 (64-bit)"},
		{"GIMP 3.0.4", "msstore", "XPEXAMPLE", "GIMP 3"},
		{"Epic Games Launcher", "winget", "EpicGames.EpicGamesLauncher", ""},
		{"Epic Games Launcher", "msstore", "XPEXAMPLE", "Epic Games Launcher"},
	} {
		mf := &manifest.Manifest{Version: 1, CaptureOS: "windows", Apps: []manifest.App{{ID: "example", DisplayName: test.entry, Fingerprint: &manifest.InstallFingerprint{Key: "Example"}}}}
		mf.LeftOut = []manifest.LeftOutApp{{Source: test.source, Ref: test.ref, Name: test.name}}
		projectTransfer(mf, "linux")
		addModuleRows(mf, catalog, nil, filepath.Join("..", "..", ".."), "linux")
		if app := mf.Apps[0]; app.OwnPackage != "" || app.NoPackage == "" {
			t.Errorf("%s, left out as %s:%s, is placed as %q", test.entry, test.source, test.ref, app.OwnPackage)
		}
	}
}

// Whatever is not the app on Windows is not the app on Linux either.
func TestOtherProgramsOfTheSameNameBringNothingOnLinux(t *testing.T) {
	catalog := readableCatalog(t)
	for id, want := range modulesByHand {
		for name := range strings.SplitSeq(want.other, ", ") {
			entry := installedAs(name)
			mf := &manifest.Manifest{Version: 1, CaptureOS: "windows", Apps: []manifest.App{{ID: "example", DisplayName: entry.DisplayName, Fingerprint: &manifest.InstallFingerprint{Key: "Example", Version: entry.DisplayVersion}}}}
			projectTransfer(mf, "linux")
			addModuleRows(mf, catalog, nil, filepath.Join("..", "..", ".."), "linux")
			if got := mf.Apps[0].OwnPackage; got == want.pack {
				t.Errorf("%s is taken for %s", name, id)
			}
		}
	}
}
