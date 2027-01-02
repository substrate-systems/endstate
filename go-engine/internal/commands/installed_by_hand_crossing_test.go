// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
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

// A Mac has answers for a program that no package names, as Linux does.
func TestAProgramWithoutAPackageHasAnAnswerOnAMac(t *testing.T) {
	catalog := readableCatalog(t)
	for name, want := range map[string]string{"FileZilla": "chocolatey:filezilla", "Waveform": "catalog:waveform"} {
		for _, goos := range []string{modules.PlatformLinux, modules.PlatformDarwin} {
			mf := &manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: []manifest.App{
				{ID: "a", DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: name, Publisher: map[string]string{"Waveform": "Tracktion Software"}[name]}}}}
			projectTransfer(mf, goos)
			addModuleRows(mf, catalog, nil, "", goos)
			if got := mf.Apps[0].OwnPackage; got != want {
				t.Errorf("%s on %s: %q, want %q", name, goos, got, want)
			}
		}
	}
}

// Most modules name no package to install on Windows and recognise their app by one. That package
// is enough on the way to Linux, and changes nothing on Windows.
func TestTheOnlyPackageOfAModuleNamesTheAppOnLinux(t *testing.T) {
	catalog := readableCatalog(t)
	catalog["apps.linux-only"] = &modules.Module{ID: "apps.linux-only", DisplayName: "Linux Only", SourceSchemaVersion: 3, Platform: "linux"}
	placedBy := func(publisher, from, goos, name string) manifest.App {
		mf := &manifest.Manifest{Version: 1, CaptureOS: from, Apps: []manifest.App{{ID: "example", DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: "Example", Publisher: publisher}}}}
		projectTransfer(mf, goos)
		addModuleRows(mf, catalog, nil, filepath.Join("..", "..", ".."), goos)
		return mf.Apps[0]
	}
	placed := func(from, goos, name string) manifest.App { return placedBy("", from, goos, name) }
	publishers := map[string]string{ // the modules that only say something about an app that no package names, and only about the one of this publisher
		"apps.3ds-max": "Autodesk", "apps.ableton-live": "Ableton", "apps.gpu-tweak-iii": "ASUSTeK COMPUTER INC.", "apps.maya": "Autodesk",
		"apps.after-effects": "Adobe Inc.", "apps.capture-one": "Capture One A/S", "apps.davinci-resolve": "Blackmagic Design", "apps.fastrawviewer": "LibRaw LLC",
		"apps.houdini": "Side Effects Software Inc.", "apps.lightroom-classic": "Adobe Inc.",
		"apps.nuke": "The Foundry", "apps.premiere-pro": "Adobe Inc.", "apps.substance-painter": "Adobe Inc.",
		"apps.vmware-workstation": "VMware, Inc.", "apps.waveform": "Tracktion Software", "apps.zbrush": "Maxon",
	}
	var missed []string
	for id, m := range modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows) {
		listed := m.Matches.UninstallDisplayName
		if !strings.HasPrefix(id, "apps.") || strings.HasPrefix(m.WindowsPackage(), modules.CatalogPrefix) && len(listed) == 0 || len(listed) > 0 &&
			!slices.ContainsFunc(listed, func(pattern string) bool { return modules.ListedName(pattern).MatchString(m.DisplayName) }) {
			continue // nothing on Windows names the app, or a display name that no uninstall entry has
		}
		app := placedBy(publishers[id], "windows", "linux", m.DisplayName)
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

// planOfEntries gives the rows of plan --target linux for a save from Windows that has these uninstall
// entries and nothing else. The ID of a row is the name of its entry.
func planOfEntries(t *testing.T, root string, entries ...manifest.InstallFingerprint) map[string]handRow {
	t.Helper()
	return planOfEntriesFor(t, "linux", root, entries...)
}

func planOfEntriesFor(t *testing.T, target, root string, entries ...manifest.InstallFingerprint) map[string]handRow {
	t.Helper()
	save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows}
	for _, entry := range entries {
		name, key, _ := strings.Cut(entry.Key, "|")
		save.Apps = append(save.Apps, manifest.App{ID: name, DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: entry.Publisher, Version: entry.Version}})
	}
	var rows map[string]handRow
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return root }
		rows = pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: target})
	})
	return rows
}

// What installs without a question is the app in the language that the person had.
func TestAnAppComesInItsLanguage(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	entry := func(form string) manifest.InstallFingerprint {
		return manifest.InstallFingerprint{Key: "Mozilla Firefox" + form + "|Mozilla Firefox" + form, Publisher: "Mozilla", Version: "162.0"}
	}
	packs := map[string]string{
		"": "", " (x64 en-US)": "", " 50.0 (x86 en-US)": "",
		" (x64 en-GB)": ".en-GB", " (x64 de)": ".de", " 50.0 (x86 de)": ".de", " (arm64 pt-BR)": ".pt-BR", " (x64 ast)": ".ast", " (x64 ca-valencia)": ".ca-valencia",
	}
	for form, language := range packs {
		name := "Mozilla Firefox" + form
		row := one(t, planOfEntriesFor(t, modules.PlatformWindows, root, entry(form)), name)
		if row.Status != "to_install" || row.Driver != "winget" || row.Ref != "Mozilla.Firefox"+language || row.Mapping == nil || row.Mapping.Class != modules.ClassExact || !strings.Contains(row.Mapping.Note, "Firefox Beta") {
			t.Errorf("%s does not bring Mozilla.Firefox%s: %+v %+v", name, language, row, row.Mapping)
		}
		linux := one(t, planOfEntriesFor(t, modules.PlatformLinux, root, entry(form)), name)
		if english := one(t, planOfEntriesFor(t, modules.PlatformLinux, root, entry(" (x64 en-US)")), "Mozilla Firefox (x64 en-US)"); linux.Status != "to_install" || linux.Ref != english.Ref {
			t.Errorf("%s does not bring Firefox on Linux: %+v", name, linux)
		}
	}
	for _, form := range []string{" (x64 bo)", " (x64 qq-QQ)"} { // without a package
		row := one(t, planOfEntriesFor(t, modules.PlatformWindows, root, entry(form)), "Mozilla Firefox"+form)
		if row.Status != driver.StatusSkipped || row.Mapping == nil || len(row.Mapping.Suggestions) != 1 || row.Mapping.Suggestions[0].Install.Ref != "Mozilla.Firefox" ||
			!strings.Contains(row.Mapping.Note, "another language ("+strings.Trim(form, " ()x64")) || !strings.Contains(row.Mapping.Note, "the English one only when you choose it") {
			t.Errorf("%s does not ask whether the English one comes: %+v %+v", form, row, row.Mapping)
		}
	}
	// Without a known publisher, the question is for the package of the language.
	nameless := entry(" (x64 de)")
	nameless.Publisher = ""
	if row := one(t, planOfEntriesFor(t, modules.PlatformWindows, root, nameless), "Mozilla Firefox (x64 de)"); row.Status != driver.StatusSkipped || len(row.Mapping.Suggestions) != 1 || row.Mapping.Suggestions[0].Install.Ref != "Mozilla.Firefox.de" {
		t.Errorf("without a publisher: %+v %+v", row, row.Mapping)
	}
	// The setup can have the app in one language already, or leave it out, as the package of any of them.
	british := manifest.App{ID: "british", DisplayName: "Mozilla Firefox (x64 en-GB)", Fingerprint: &manifest.InstallFingerprint{Key: "k", Publisher: "Mozilla"}}
	for _, ref := range []string{"Mozilla.Firefox", "Mozilla.Firefox.de"} {
		onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
			resolveRepoRootFn = func() string { return root }
			save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: []manifest.App{{ID: "packaged", Refs: map[string]string{modules.PlatformWindows: ref}}, british}}
			if row := one(t, pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save)}), "british"); row.Status != driver.StatusSkipped || !strings.Contains(row.Mapping.Note, "already has this app as winget:"+ref) {
				t.Errorf("beside %s: %+v %+v", ref, row, row.Mapping)
			}
			save.Apps, save.LeftOut = []manifest.App{british}, []manifest.LeftOutApp{{Source: "winget", Ref: ref}}
			if row := one(t, pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save)}), "british"); row.Status != driver.StatusSkipped || !strings.Contains(row.Mapping.Note, "leaves out ") || !strings.Contains(row.Mapping.Note, ref) {
				t.Errorf("%s is left out: %+v %+v", ref, row, row.Mapping)
			}
			save.LeftOut = nil
			for _, name := range []string{"Mozilla.Firefox", "Mozilla.Firefox.en-GB"} {
				choices := pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{"winget:" + name: map[string]any{"skip": true}}})
				if row := one(t, pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save), Choices: choices}), "british"); row.Status != driver.StatusSkipped {
					t.Errorf("the choice to skip %s: %+v", name, row)
				}
			}
		})
	}
}

// A computer that Endstate set up has the package of a language. It is the app wherever the English package is.
func TestTheLanguagePackagesAreTheirApp(t *testing.T) {
	root, catalog := filepath.Join("..", "..", ".."), readableCatalog(t)
	firefox := catalog["apps.firefox"]
	if packages := firefox.LanguagePackages(); len(packages) < 90 || packages["en-GB"] != "winget:Mozilla.Firefox.en-GB" || packages["ca-valencia"] == "" {
		t.Errorf("the packages of Firefox by language: %v", packages)
	}
	// A save of Windows cannot hold the preference of the real module, which only Linux has.
	kept := *firefox
	kept.PortableSettings = maps.Clone(firefox.PortableSettings)
	browser := kept.PortableSettings["default.http"]
	browser.Targets = maps.Clone(browser.Targets)
	browser.Targets[modules.PlatformWindows] = browser.Targets[modules.PlatformLinux]
	kept.PortableSettings["default.http"] = browser
	setting := manifest.PortableSetting{AppID: "browser", ModuleID: "apps.firefox", ID: "default.http", SourceOS: modules.PlatformWindows, Value: json.RawMessage("true")}

	for _, ref := range []string{"Mozilla.Firefox", "Mozilla.Firefox.en-GB"} {
		app := manifest.App{ID: "browser", DisplayName: "Mozilla Firefox", Driver: "winget", Refs: map[string]string{modules.PlatformWindows: ref}}
		onEmptyComputer(t, catalog, func(pc *emptyComputer) {
			resolveRepoRootFn = func() string { return root }
			path := pc.write("saved.jsonc", manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: []manifest.App{app}})
			for goos, want := range map[string]*modules.PlatformInstall{
				modules.PlatformWindows: {Driver: "winget", Ref: ref},
				modules.PlatformLinux:   firefox.PlatformFor(modules.PlatformLinux).Install,
				modules.PlatformDarwin:  firefox.PlatformFor(modules.PlatformDarwin).Install,
			} {
				if row := one(t, pc.plan(PlanFlags{Manifest: path, Target: goos}), "browser"); row.Ref != want.Ref || row.Driver != want.Driver {
					t.Errorf("%s on %s: %+v, want %+v", ref, goos, row, want)
				}
			}
		})
		linux := modules.ResolveAppsForHost(catalog, []manifest.App{app}, nil, modules.PlatformLinux).Apps
		if result, _ := (portable.Catalog{"apps.firefox": &kept}).Inspect(t.TempDir(), modules.PlatformLinux, linux, setting); result.Class != modules.ClassExact {
			t.Errorf("the preference of %s on Linux: %+v", ref, result)
		}
		// A new save on Windows finds the module by the package, beside those of the programs on this computer.
		matched, _, packages := matchApplyModuleOwnership(modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows), []manifest.App{app})
		if !firefox.Owns(app) || !slices.ContainsFunc(matched, func(m *modules.Module) bool { return m.ID == firefox.ID }) || !slices.Equal(packages["winget:"+ref], []string{"apps.firefox"}) {
			t.Errorf("%s belongs to %v", ref, packages["winget:"+ref])
		}
	}
	// Nothing about an uninstall entry stands on a row that has none.
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return root }
		linux := firefox.PlatformFor(modules.PlatformLinux).Install
		save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformLinux, Apps: []manifest.App{{ID: "browser", Driver: linux.Driver, Refs: map[string]string{modules.PlatformLinux: linux.Ref}}}}
		if row := one(t, pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: modules.PlatformWindows}), "browser"); row.Ref != "Mozilla.Firefox" || row.Mapping == nil || strings.Contains(row.Mapping.Note, "Beta") {
			t.Errorf("from Linux: %+v %+v", row, row.Mapping)
		}
	})
}

// Windows has programs that no package manager knows. The catalogue knows many of them by their
// uninstall entry, so each one gets an install, a replacement or a sentence.
func TestAProgramThatNoPackageNamesGetsAnAnswerOnLinux(t *testing.T) {
	entry := func(name, key, publisher string) manifest.InstallFingerprint {
		return manifest.InstallFingerprint{Key: name + "|" + key, Publisher: publisher}
	}
	rows := planOfEntries(t, filepath.Join("..", "..", ".."),
		entry("FreeFileSync [Supporter Edition]", "FreeFileSync_is1", "FreeFileSync.org"),
		entry("DaVinci Resolve", "{A}", "Blackmagic Design"),
		entry("DaVinci Resolve Renderer", "{B}", "Blackmagic Design"),
		entry("FastRawViewer", "{C}", "LibRaw LLC"),
		entry("Adobe Lightroom Classic", "LTRM_1", "Adobe Inc."),
		entry("VMware Workstation", "{D}", "VMware, Inc."),
		entry("Example Game", "Steam App 1234567", "Example Studio"),
		entry("Example Quest", "1234567890_is1", "GOG.com"),
		entry("Example Setup", "1234567890_is1", "Example Studio"),
		entry("Samsung Magician", "{E}", "Samsung Electronics"),
		entry("Windows Driver Package - Example (WinUsb) USBDevice  (01/01/2020 1.0)", "0123456789ABCDEF0123456789ABCDEF01234567", "Example"),
		entry("Windows Driver Package - Example (usbser) Ports  (01/01/2020 1.0)", "123456789ABCDEF0123456789ABCDEF012345678", "Example"),
		entry("Example Page", "0123456789abcdef0123456789abcdef", `Google\Chrome`),
		entry("Python 3.13.9", "pymanager-PythonCore-3.13-64", "Python Software Foundation"),
		entry("Capture One 16.1.0", "{X}", "Capture One A/S"),
		entry("Catalyst Browse", "{U}", "Sony Corporation"),
		entry("Fairlight Audio Accelerator Utility", "{G}", "Blackmagic Design"),
		entry("Focusrite Audio Drivers 4.1.0.2", "{H}", "Focusrite Audio Engineering, Ltd."),
		entry("Focusrite USB 2.0 Audio Driver 4.1.0.2", "{I}", "Focusrite Audio Engineering Limited."),
		entry("GearUP", "{J}", "GearUP Portal Pte. Ltd."),
		entry("GraphWorks EQ", "{K}", "Headphones.com"),
		entry("HttpToUsbBridge", "{Q}", "Brother Industries Ltd."),
		entry("Immerse Gamepack", "{V}", "Embody"),
		entry("Nefarius VirtualPad Driver Runtime", "{R}", "Nefarius Software Solutions e.U."),
		entry("NVIDIA FrameView SDK 2.0.1.1", "{S}", "NVIDIA Corporation"),
		entry("PACE License Support Win64", "{P}", "PACE Anti-Piracy, Inc."),
		entry("PlayStation(R) PC SDK Runtime", "{M}", "Sony Interactive Entertainment Inc."),
		entry("PlayStation™ PC SDK Runtime 2.1", "{N}", "Sony Interactive Entertainment Inc."),
		entry("Realtek USB Audio", "{O}", "Realtek Semiconductor Corp."),
		entry("Tidewave", "{L}", "tidewave"),
		entry("Virtuoso 2.0.1", "{T}", "Applied Psychoacoustics Laboratory, The University of Huddersfield"),
		entry("Virtuoso", "{Y}", "Other Ltd"),
		entry("ZBrush 2026", "{W}", "Maxon"),
		entry("Ableton Live 12 Suite", "{A1}", "Ableton"),
		entry("Autodesk 3ds Max 2026", "{A2}", "Autodesk, Inc."),
		entry("Autodesk Maya 2026", "{A3}", "Autodesk"),
		entry("ASUS GPU Tweak III", "{A4}", "ASUSTeK COMPUTER INC."),
		entry("DxO PhotoLab 9", "{A5}", "Example"),
		entry("Modo 17.1", "{A6}", "Example"),
		entry("Studio One 7", "{A7}", "Example"),
		entry("Example Unknown", "{F}", "Example"),
	)
	if row := one(t, rows, "FreeFileSync [Supporter Edition]"); row.Status != "to_install" || row.Driver != "flatpak" || row.Ref != "org.freefilesync.FreeFileSync" || row.Mapping.SourceID != "uninstall_list:FreeFileSync_is1" {
		t.Errorf("FreeFileSync: %+v %+v", row, row.Mapping)
	}
	for id, want := range map[string]struct {
		key, outcome, offers, says string
	}{
		"DaVinci Resolve":                        {"{A}", modules.OutcomeElsewhere, "", "Blackmagic"},
		"DaVinci Resolve Renderer":               {"{B}", modules.OutcomeNotNeeded, "", "comes with DaVinci Resolve"},
		"FastRawViewer":                          {"{C}", modules.OutcomeStandIn, "rapidraw darktable", "Windows and macOS"},
		"Adobe Lightroom Classic":                {"LTRM_1", modules.OutcomeStandIn, "rapidraw darktable", "Adobe"},
		"VMware Workstation":                     {"{D}", modules.OutcomeElsewhere, "", "Broadcom"},
		"Example Game":                           {"Steam App 1234567", modules.OutcomeElsewhere, "", "Steam"},
		"Example Quest":                          {"1234567890_is1", modules.OutcomeElsewhere, "heroic", "GOG"},
		"Samsung Magician":                       {"{E}", modules.OutcomeStandIn, "smartmontools gsmartcontrol", "Samsung"},
		"Example Page":                           {"0123456789abcdef0123456789abcdef", modules.OutcomeElsewhere, "", "Chrome"},
		"Capture One 16.1.0":                     {"{X}", modules.OutcomeStandIn, "rapidraw darktable", ""},
		"Catalyst Browse":                        {"{U}", modules.OutcomeNoMatch, "", "Catalyst Prepare"},
		"Fairlight Audio Accelerator Utility":    {"{G}", modules.OutcomeNoMatch, "", "card for sound work in DaVinci Resolve"},
		"Focusrite Audio Drivers 4.1.0.2":        {"{H}", "", "", "not for other Focusrite devices"},
		"Focusrite USB 2.0 Audio Driver 4.1.0.2": {"{I}", "", "", "not for other Focusrite devices"},
		"GearUP":                                 {"{J}", modules.OutcomeNoMatch, "", "Windows, phones and routers"},
		"GraphWorks EQ":                          {"{K}", modules.OutcomeElsewhere, "", "Linux version"},
		"HttpToUsbBridge":                        {"{Q}", modules.OutcomeNotNeeded, "", "iPrint&Scan"},
		"Immerse Gamepack":                       {"{V}", modules.OutcomeNoMatch, "", "Embody"},
		"Nefarius VirtualPad Driver Runtime":     {"{R}", modules.OutcomeNotNeeded, "", "game controller"},
		"NVIDIA FrameView SDK 2.0.1.1":           {"{S}", modules.OutcomeNoMatch, "", "FrameView"},
		"PACE License Support Win64":             {"{P}", modules.OutcomeNoMatch, "", "comes with iLok License Manager"},
		"PlayStation(R) PC SDK Runtime":          {"{M}", modules.OutcomeNotNeeded, "", "PlayStation games"},
		"PlayStation™ PC SDK Runtime 2.1":        {"{N}", modules.OutcomeNotNeeded, "", "PlayStation games"},
		"Realtek USB Audio":                      {"{O}", "", "", "most USB sound devices"},
		"Tidewave":                               {"{L}", modules.OutcomeElsewhere, "", "Linux version"},
		"Virtuoso 2.0.1":                         {"{T}", modules.OutcomeNoMatch, "", "Windows and macOS"},
		"ZBrush 2026":                            {"{W}", modules.OutcomeStandIn, "blender", "Maxon"},
		"Ableton Live 12 Suite":                  {"{A1}", modules.OutcomeNoMatch, "", "Windows and macOS"},
		"Autodesk 3ds Max 2026":                  {"{A2}", modules.OutcomeNoMatch, "", "Windows only"},
		"Autodesk Maya 2026":                     {"{A3}", modules.OutcomeElsewhere, "", "Linux version"},
		"ASUS GPU Tweak III":                     {"{A4}", "", "", "LACT"},
		"DxO PhotoLab 9":                         {"{A5}", modules.OutcomeStandIn, "rapidraw darktable", "Windows and macOS"},
		"Modo 17.1":                              {"{A6}", modules.OutcomeElsewhere, "", "Foundry has stopped Modo"},
		"Studio One 7":                           {"{A7}", modules.OutcomeElsewhere, "", "Linux version"},
		"Python 3.13.9":                          {"pymanager-PythonCore-3.13-64", modules.OutcomeNotNeeded, "", "package managers"},
		"Windows Driver Package - Example (WinUsb) USBDevice  (01/01/2020 1.0)": {"0123456789ABCDEF0123456789ABCDEF01234567", "", "", "brings its own drivers for many devices"},
		"Windows Driver Package - Example (usbser) Ports  (01/01/2020 1.0)":     {"123456789ABCDEF0123456789ABCDEF012345678", "", "", "brings its own drivers for many devices"},
	} {
		row := one(t, rows, id)
		var offers []string
		if row.Mapping != nil {
			for _, s := range row.Mapping.Suggestions {
				offers = append(offers, s.ID)
			}
		}
		if row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.UnsupportedOnReason("linux") || row.Mapping.SourceID != "uninstall_list:"+want.key ||
			row.Mapping.Outcome != want.outcome || !slices.Equal(offers, strings.Fields(want.offers)) || !strings.Contains(row.Mapping.Note, want.says) {
			t.Errorf("%s offers %v: %+v %+v", id, offers, row, row.Mapping)
		}
	}
	for _, id := range []string{"Example Setup", "Virtuoso", "Example Unknown"} { // another maker, another installer, nobody knows it
		if row := one(t, rows, id); row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity || row.Mapping.Outcome != modules.OutcomeUnknown || len(row.Mapping.Suggestions) != 0 {
			t.Errorf("%s: %+v %+v", id, row, row.Mapping)
		}
	}
}

// The name of an uninstall entry is no proof. For every module that installs its app on Linux or on Windows, only the
// right name with the right publisher installs. With another publisher, with none, or with the key of a store or of a
// web page, the row stays and nothing installs. An answer that the right entry gets becomes a question.
func TestANameAloneNeverInstalls(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	var facts struct {
		Publishers map[string][]string
	}
	data, err := os.ReadFile(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil || json.Unmarshal(data, &facts) != nil {
		t.Fatalf("the facts: %v", err)
	}
	catalog := readableCatalog(t)
	for target, want := range map[string]struct {
		atLeast   int    // modules that an entry can install
		noMaker   string // nobody knows the publisher: always a question
		notByName string // no name of the module finds it, because its package is for one major version, its names differ, two modules know it, or it has no package for Windows
	}{
		"linux": {200, "ardour ghidra gradle handbrake maven poetry vorta weechat",
			"aws-cli ghostty gpg4win moonlight npm pipx pycharm python-3-14 remmina tmux"},
		"windows": {80, "antidupl equalizer-apo ghidra gradle maven staxrip", "fences gimp-3"},
	} {
		t.Run(target, func(t *testing.T) {
			// Each module is one entry, with the first of its names that brings the app.
			type entry struct{ name, maker string }
			names, found := map[string][]string{}, map[string]entry{} // by module
			for id, m := range catalog {
				p := m.PlatformFor(target)
				if !strings.HasPrefix(id, "apps.") || p == nil || p.Install == nil || target == "windows" && m.OwnWindowsPackage() == "" {
					continue
				}
				pack := m.WindowsPackage()
				names[id] = []string{m.DisplayName, modules.InventoryAppID(id), pack[strings.LastIndexAny(pack, ".:")+1:]}
				for _, pattern := range m.Matches.UninstallDisplayName { // such as "^VLC media player"
					name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(pattern, "(?i)"), "^"), "\\")
					names[id] = append(names[id], strings.TrimRight(name, "$ "))
				}
			}
			planned := func(entries map[string]entry, as func(i int, maker string) (key, publisher string)) map[string]handRow {
				var list []manifest.InstallFingerprint
				for i, id := range slices.Sorted(maps.Keys(entries)) {
					key, publisher := as(i, entries[id].maker)
					list = append(list, manifest.InstallFingerprint{Key: entries[id].name + "|" + key, Publisher: publisher})
				}
				rows, byModule := planOfEntriesFor(t, target, root, list...), map[string]handRow{}
				for id, entry := range entries {
					byModule[id] = rows[entry.name]
				}
				return byModule
			}
			asks := func(row handRow) bool {
				return row.Mapping != nil && strings.HasPrefix(row.Mapping.Note, "Is this the app that you had?")
			}
			installs := func(row handRow) bool { // or something else than the app itself is the question, such as its licence
				return row.Status == "to_install" || row.Mapping != nil && !asks(row) &&
					slices.Contains([]string{modules.ReasonNeedsConsent, modules.ReasonNeedsUnfree, "native_preview_required"}, row.Mapping.Reason)
			}
			plain := func(i int) string { return fmt.Sprintf("{%d}", i) }
			questions := map[string]bool{}
			for at := range 6 {
				try := map[string]entry{}
				for id := range names {
					if _, done := found[id]; !done && at < len(names[id]) {
						try[id] = entry{names[id][at], strings.Join(facts.Publishers[id][:min(1, len(facts.Publishers[id]))], "")}
					}
				}
				for id, row := range planned(try, func(i int, maker string) (string, string) {
					if maker == "" {
						return plain(i), ""
					}
					return plain(i), strings.ToUpper(maker) + " Ltd."
				}) {
					if installs(row) {
						found[id] = try[id]
					}
					questions[id] = questions[id] || asks(row)
				}
			}
			var noMaker, notByName []string
			for _, id := range slices.Sorted(maps.Keys(names)) {
				if _, done := found[id]; done {
					continue
				}
				if short := modules.InventoryAppID(id); questions[id] && len(facts.Publishers[id]) == 0 {
					noMaker = append(noMaker, short)
				} else {
					notByName = append(notByName, short)
				}
			}
			if got := strings.Join(noMaker, " "); got != want.noMaker {
				t.Errorf("without a publisher in catalog/app-facts.json: %s", got)
			}
			if got := strings.Join(notByName, " "); got != want.notByName {
				t.Errorf("found by no name: %s", got)
			}
			if len(found) < want.atLeast {
				t.Errorf("the right entry installs the app of only %d modules", len(found))
			}

			for wrong, as := range map[string]func(i int, maker string) (string, string){
				"another publisher":               func(i int, _ string) (string, string) { return plain(i), "Other Ltd" },
				"no publisher":                    func(i int, _ string) (string, string) { return plain(i), "" },
				"a publisher that begins so":      func(i int, maker string) (string, string) { return plain(i), maker + " Fan Club" },
				"a game of Steam":                 func(i int, maker string) (string, string) { return fmt.Sprintf("Steam App %d", i), maker },
				"a game of GOG":                   func(i int, _ string) (string, string) { return fmt.Sprintf("%d_is1", i), "GOG.com" },
				"the key of GOG":                  func(i int, maker string) (string, string) { return fmt.Sprintf("%d_is1", i), maker },
				"a web page of Chrome":            func(i int, _ string) (string, string) { return fmt.Sprintf("%032x", i), `Google\Chrome` },
				"a web page of the right browser": func(i int, maker string) (string, string) { return fmt.Sprintf("%032x", i), maker },
			} {
				for id, row := range planned(found, as) {
					if row.Status != driver.StatusSkipped || installs(row) {
						t.Errorf("%s: %s installs: %+v", wrong, id, row)
					}
					// A row that comes from its store says so.
					if !asks(row) && (row.Mapping == nil || row.Mapping.Reason != modules.ReasonDuplicatePackage && row.Mapping.Outcome != modules.OutcomeElsewhere) {
						t.Errorf("%s: %s is no question: %+v", wrong, id, row)
					}
				}
			}
		})
	}
}

// Each question about an uninstall entry that has the name of a program gets its answer from one judgement: does it
// install the program, is the program here, has the save the program already, does the save leave it out, is a sentence
// about the program for it, and can the person take the program by a choice.
func TestOneJudgementAnswersForAnUninstallEntry(t *testing.T) {
	type program struct{ name, publisher, pack, explained, explainedBy string }
	programs := map[string]program{
		"known":   {"Zotero", "Corporation for Digital Scholarship", "winget:DigitalScholar.Zotero", "Epic Games Launcher", "Epic Games, Inc."},
		"unknown": {"Equalizer APO", "Example", "chocolatey:equalizerapo", "DxO PhotoLab 9", "Example"},
	}
	is := func(name, key, publisher string) manifest.App {
		return manifest.App{ID: "app", DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: publisher}}
	}
	yes := map[bool]string{true: "yes", false: "no"}
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
		plan := func(target string, choices any, save manifest.Manifest, here ...arp.Entry) handRow {
			pc.listed, save.Version, save.CaptureOS = here, 1, modules.PlatformWindows
			flags := PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: target}
			if choices != nil {
				flags.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": target, "apps": choices})
			}
			return one(t, pc.plan(flags), "app")
		}
		for _, c := range []struct {
			of, entry                                         string
			install, here, once, leftOut, explanation, choice string
		}{
			{"known", "the right publisher", "installs", "yes", "yes", "yes", "yes", ""},
			{"known", "another publisher", "asks", "no", "no", "no", "yes", "installs"},
			{"known", "no publisher", "asks", "yes", "yes", "yes", "yes", "installs"},
			{"known", "the key of a store", "asks", "no", "no", "no", "no", "installs"},
			{"known", "the key of a web page", "asks", "no", "no", "no", "no", "installs"},
			{"unknown", "the right publisher", "asks", "yes", "yes", "yes", "yes", "installs"}, // the one that the save holds
			{"unknown", "another publisher", "asks", "no", "yes", "yes", "yes", "installs"},
			{"unknown", "no publisher", "asks", "yes", "yes", "yes", "yes", "installs"},
			{"unknown", "the key of a store", "asks", "no", "no", "no", "no", "installs"},
			{"unknown", "the key of a web page", "asks", "no", "no", "no", "no", "installs"},
		} {
			p := programs[c.of]
			as := func(name, publisher string) manifest.App {
				switch c.entry {
				case "another publisher":
					return is(name, "{A}", "Other Ltd")
				case "no publisher":
					return is(name, "{A}", "")
				case "the key of a store":
					return is(name, "Steam App 1234", publisher)
				case "the key of a web page":
					return is(name, "0123456789abcdef0123456789abcdef", publisher)
				}
				return is(name, "{A}", publisher)
			}
			app := as(p.name, p.publisher)
			source, ref, _ := strings.Cut(p.pack, ":")
			row := plan("windows", nil, manifest.Manifest{Apps: []manifest.App{app}})
			got := c
			switch {
			case row.Status == "to_install" && row.Driver+":"+row.Ref == p.pack:
				got.install, got.choice = "installs", ""
			case row.Status == driver.StatusSkipped && row.Mapping != nil && len(row.Mapping.Suggestions) == 1 && strings.HasPrefix(row.Mapping.Note, "Is this the app that you had?"):
				got.install = "asks"
				taken := plan("windows", map[string]any{row.Mapping.SourceID: map[string]any{"alternative": row.Mapping.Suggestions[0].ID}}, manifest.Manifest{Apps: []manifest.App{app}})
				got.choice = map[bool]string{true: "installs", false: taken.Message}[taken.Status == "to_install" && taken.Driver+":"+taken.Ref == p.pack]
			default:
				t.Errorf("%+v: %+v %+v", app.Fingerprint, row, row.Mapping)
			}
			got.here = yes[plan("", nil, manifest.Manifest{Apps: []manifest.App{is(p.name, "{Saved}", p.publisher)}},
				arp.Entry{Key: app.Fingerprint.Key, DisplayName: p.name, Publisher: app.Fingerprint.Publisher}).Status == "present"]
			beside := manifest.App{ID: "beside", DisplayName: p.name, Driver: source, Refs: map[string]string{"windows": ref}}
			second := plan("windows", nil, manifest.Manifest{Apps: []manifest.App{beside, app}})
			got.once = yes[second.Mapping != nil && second.Mapping.Reason == modules.ReasonDuplicatePackage]
			got.leftOut = yes[strings.HasPrefix(plan("windows", nil, manifest.Manifest{Apps: []manifest.App{app}, CaptureRecord: manifest.CaptureRecord{LeftOut: []manifest.LeftOutApp{{Source: source, Ref: ref, Name: p.name}}}}).Message, "The setup leaves out "+p.name)]
			sentence := plan("linux", nil, manifest.Manifest{Apps: []manifest.App{is(p.explained, "{A}", p.explainedBy)}}).Mapping
			explained := plan("linux", nil, manifest.Manifest{Apps: []manifest.App{as(p.explained, p.explainedBy)}}).Mapping
			got.explanation = yes[sentence.Outcome != modules.OutcomeUnknown && explained.Outcome == sentence.Outcome && explained.Note == sentence.Note && len(explained.Suggestions) == len(sentence.Suggestions)]
			if got != c {
				t.Errorf("a program with a%[1]s publisher in the catalogue, and an entry with %[2]s:\n%+[3]v, want\n%+[4]v", map[string]string{"known": " known", "unknown": "n unknown"}[c.of], c.entry, got, c)
			}
		}
	})
}

// A maker can change its name, and the list of makers can be wrong. So an entry with the name of an app and another
// publisher is one question, and the answer counts for the app and for its settings. Nothing stays behind in silence.
func TestAnotherPublisherIsOneQuestionForTheAppAndItsSettings(t *testing.T) {
	const module, key = "apps.keypirinha", "Keypirinha_is1"
	settings, target := "APPDATA/Keypirinha/User/Keypirinha.ini", `%APPDATA%\Keypirinha\User\Keypirinha.ini`
	catalog := readableCatalog(t)
	if runtime.GOOS != "windows" {
		target = "$APPDATA/Keypirinha/User/Keypirinha.ini"
		catalog[module].Restore = slices.Clone(catalog[module].Restore)
		catalog[module].Restore[0].Target = target
	}
	entry := arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + key, Key: key, DisplayName: "Keypirinha 2.27", DisplayVersion: "2.27", Publisher: "Example"}
	saved := oldComputer(t, catalog, []arp.Entry{entry}, settings)
	saved.Apps = slices.DeleteFunc(saved.Apps, func(a manifest.App) bool { return a.DisplayName == "Player" })
	saved.Restore = []manifest.RestoreEntry{{Type: "copy", Source: "./configs/keypirinha/Keypirinha.ini", Target: target, Backup: true, Optional: true, FromModule: module}}

	for name, c := range map[string]struct {
		key, publisher string
		yes            bool           // the person chooses the offer of the row
		answer         map[string]any // another answer of the person
		only           string         // the value of --only: the row, the module, or both
		here           *arp.Entry
		row            string // "installs", "asks" or "is here"
		settings       bool
		outcome        string
	}{
		"its own publisher":                                 {key: key, publisher: "Example", row: "installs", settings: true, outcome: "complete"},
		"no publisher":                                      {key: key, row: "asks", settings: true, outcome: "partial"},
		"another publisher":                                 {key: key, publisher: "New Name", row: "asks", outcome: "partial"},
		"another publisher, yes":                            {key: key, publisher: "New Name", yes: true, row: "installs", settings: true, outcome: "complete"},
		"another publisher, no":                             {key: key, publisher: "New Name", answer: map[string]any{"skip": true}, row: "stays out", outcome: "complete"},
		"another publisher, only it and no":                 {key: key, publisher: "New Name", answer: map[string]any{"skip": true}, only: "row", row: "stays out", outcome: "complete"},
		"another publisher, no such offer":                  {key: key, publisher: "New Name", answer: map[string]any{"alternative": "nobody-offers-this"}, row: "stays out", outcome: "partial"},
		"another publisher, only it":                        {key: key, publisher: "New Name", only: "row", row: "asks", outcome: "partial"},
		"another publisher, only it and yes":                {key: key, publisher: "New Name", yes: true, only: "row", row: "installs", settings: true, outcome: "complete"},
		"another publisher, only it and no such offer":      {key: key, publisher: "New Name", answer: map[string]any{"alternative": "nobody-offers-this"}, only: "row", row: "stays out", outcome: "partial"},
		"another publisher, no, and the module by its name": {key: key, publisher: "New Name", answer: map[string]any{"skip": true}, only: "both", row: "stays out", settings: true, outcome: "complete"},
		"another publisher, and the module by its name":     {key: key, publisher: "New Name", only: "both", row: "asks", settings: true, outcome: "partial"},
		"another publisher, only the module":                {key: key, publisher: "New Name", only: "module", settings: true, outcome: "complete"},
		"a store":                                           {key: "Steam App 77", publisher: "Example", row: "asks", settings: true, outcome: "partial"},
		"a store, only it":                                  {key: "Steam App 77", publisher: "Example", only: "row", row: "asks", settings: true, outcome: "partial"},
		"a store, only it and yes":                          {key: "Steam App 77", publisher: "Example", yes: true, only: "row", row: "installs", settings: true, outcome: "complete"},
		"another publisher, and its own program is here": {key: key, publisher: "New Name", row: "is here", settings: true, outcome: "complete",
			here: &arp.Entry{Key: "{New}", DisplayName: "Keypirinha 2.30", DisplayVersion: "2.30", Publisher: "New Name"}},
		"another publisher, and the maker changed again": {key: key, publisher: "New Name", row: "is here", settings: true, outcome: "complete",
			here: &arp.Entry{Key: key, DisplayName: "Keypirinha 2.30", DisplayVersion: "2.30", Publisher: "Newest Name"}},
		"another publisher, and only the known program is here": {key: key, publisher: "New Name", row: "asks", outcome: "partial",
			here: &arp.Entry{Key: "{Known}", DisplayName: "Keypirinha 2.30", DisplayVersion: "2.30", Publisher: "Example"}},
		"another publisher, yes, and the known program is here": {key: key, publisher: "New Name", yes: true, row: "is here", settings: true, outcome: "complete",
			here: &arp.Entry{Key: "{Known}", DisplayName: "Keypirinha 2.30", DisplayVersion: "2.30", Publisher: "Example"}},
		"the maker changed on this computer": {key: key, publisher: "Example", row: "is here", settings: true, outcome: "complete",
			here: &arp.Entry{Key: key, DisplayName: "Keypirinha 2.30", DisplayVersion: "2.30", Publisher: "New Name"}},
	} {
		t.Run(name, func(t *testing.T) {
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				save := saved
				save.Apps = slices.Clone(saved.Apps)
				save.Apps[0].Fingerprint = &manifest.InstallFingerprint{Key: c.key, Publisher: c.publisher, Version: "2.27"}
				if c.here != nil {
					pc.listed = []arp.Entry{*c.here}
				}
				path, id, choices := pc.write("saved.jsonc", save), save.Apps[0].ID, ""
				putFiles(t, filepath.Dir(path), "configs/keypirinha/Keypirinha.ini")

				state := func(where string, rows map[string]handRow) {
					t.Helper()
					if c.row == "" {
						if len(rows) != 0 {
							t.Errorf("%s: %+v", where, rows)
						}
						return
					}
					row, got := one(t, rows, id), ""
					switch {
					case row.Status == "present" || row.Status == "pass" && c.row == "is here":
						got = "is here"
					case row.Ref == "keypirinha" && row.Driver == "chocolatey":
						got = "installs"
					case c.answer != nil && row.Mapping != nil && slices.Contains([]string{modules.ReasonExcluded, modules.ReasonUnknownChoice}, row.Mapping.Reason):
						got = "stays out"
						if says := strings.Count(row.Mapping.Note, noteSettingsStay); says > 1 || (says == 1) == c.settings || strings.Contains(row.Message, noteSettingsStay) == c.settings {
							t.Errorf("%s: the row says %d times that the settings stay out: %q, %q", where, says, row.Mapping.Note, row.Message)
						}
					case row.Mapping != nil && strings.HasPrefix(row.Mapping.Note, "Is this the app that you had?") && len(row.Mapping.Suggestions) == 1:
						got = "asks"
						if waits := strings.Contains(row.Mapping.Note, noteSettingsWait); waits == c.settings || strings.Contains(row.Mapping.Suggestions[0].Note, noteSettingsWait) != waits {
							t.Errorf("%s: the note says that the settings wait: %v", where, waits)
						}
					}
					if got != c.row || len(rows) != 1 {
						t.Errorf("%s: %s and %d rows, want %s in one: %+v %+v", where, got, len(rows), c.row, row, row.Mapping)
					}
				}
				first := one(t, pc.plan(PlanFlags{Manifest: path}), id)
				if c.yes {
					choices = pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{first.Mapping.SourceID: map[string]any{"alternative": first.Mapping.Suggestions[0].ID}}})
				}
				if c.answer != nil {
					choices = pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{first.Mapping.SourceID: c.answer}})
				}
				only := map[string]string{"row": id, "module": module, "both": id + "," + module}[c.only]
				raw, failure := RunPlan(PlanFlags{Manifest: path, Choices: choices, Only: only})
				if failure != nil {
					t.Fatalf("%+v", failure)
				}
				planned := raw.(*PlanResult)
				if len(planned.RestoreEntries) != 1 || planned.RestoreEntries[0].Selected != nil && *planned.RestoreEntries[0].Selected != c.settings || planned.RestoreEntries[0].Selected == nil && !c.settings {
					t.Errorf("plan says of the settings: %+v", planned.RestoreEntries)
				}
				state("plan", pc.plan(PlanFlags{Manifest: path, Choices: choices, Only: only}))
				if row := planned.Actions; c.yes && (len(row) != 1 || row[0].Mapping == nil || row[0].Mapping.ModuleID != module) {
					t.Errorf("after the yes, the row is not of the module: %+v", row)
				}

				raw, failure = RunApply(ApplyFlags{Manifest: path, Choices: choices, Only: only, EnableRestore: true})
				if failure != nil {
					t.Fatalf("%+v", failure)
				}
				applied, file := raw.(*ApplyResult), filepath.Join(pc.home, filepath.FromSlash(settings))
				rows := map[string]handRow{}
				for _, a := range applied.Actions {
					rows[a.ID] = handRow{a.Driver, derefRef(a.Ref), a.Status, a.Message, a.Mapping}
				}
				state("apply", rows)
				if _, err := os.Stat(file); (err == nil) != c.settings || applied.Outcome != c.outcome || len(pc.installs()) != map[string]int{"installs": 1}[c.row] {
					t.Errorf("the settings came: %v, the outcome is %q, installs %v", err == nil, applied.Outcome, pc.installs())
				}
				for _, warnings := range [][]CommandWarning{planned.Warnings, applied.Warnings} {
					why := "nobody has said yet that Keypirinha 2.27 is this app"
					if c.answer["skip"] == true {
						why = "the choices leave out Keypirinha 2.27"
					} else if c.answer != nil {
						why = "the choices name an app for Keypirinha 2.27 that Endstate does not offer"
					}
					said := slices.ContainsFunc(warnings, func(w CommandWarning) bool {
						return w.Code == WarningOnlySettingsLeftOut && w.ModuleID == module && strings.Contains(w.Message, why)
					})
					if said != (c.only != "" && !c.settings) {
						t.Errorf("a sentence about the settings that stay: %v, %+v", said, warnings)
					}
				}
				state("verify", pc.verify(VerifyFlags{Manifest: path, Choices: choices, Only: only}))

				if _, failure := RunRevert(RevertFlags{}); failure != nil && c.settings {
					t.Fatalf("%+v", failure)
				}
				if _, err := os.Stat(file); err == nil {
					t.Error("the settings are still there after the undo")
				}
			})
		})
	}
}

// The best entry of a save holds the settings, and of several doubtful ones the answer to one is enough.
func TestTheBestEntryHoldsTheSettings(t *testing.T) {
	by := func(id, key, publisher string) manifest.App {
		return manifest.App{ID: id, DisplayName: "Keypirinha", Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: publisher}}
	}
	known, unnamed, store := by("known", "{K}", "Example"), by("unnamed", "{U}", ""), by("store", "Steam App 7", "Example")
	one, two := by("one", "{1}", "New Name"), by("two", "{2}", "Third Name")
	pack := manifest.App{ID: "pack", DisplayName: "Keypirinha", Driver: "chocolatey", Refs: map[string]string{"windows": "keypirinha"}}
	catalog := readableCatalog(t)
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		for name, c := range map[string]struct {
			apps   []manifest.App
			yes    string // the key of the entry that the person calls the app
			here   []arp.Entry
			owners []string
			come   bool
		}{
			"a doubtful one":                     {apps: []manifest.App{one}, owners: []string{"one"}},
			"two doubtful ones":                  {apps: []manifest.App{one, two}, owners: []string{"one", "two"}},
			"two doubtful ones, and one yes":     {apps: []manifest.App{one, two}, yes: "{2}", owners: []string{"one", "two"}, come: true},
			"two doubtful ones, and one is here": {apps: []manifest.App{one, two}, here: []arp.Entry{{Key: "{1}", DisplayName: "Keypirinha", Publisher: "New Name"}}, owners: []string{"one", "two"}, come: true},
			"beside the known one":               {apps: []manifest.App{one, known}, owners: []string{"known"}, come: true},
			"beside one without a publisher":     {apps: []manifest.App{one, unnamed}, owners: []string{"unnamed"}, come: true},
			"beside the package":                 {apps: []manifest.App{one, pack}, owners: []string{"pack"}, come: true},
			"beside a store":                     {apps: []manifest.App{store, one}, owners: []string{"one"}},
			"a store beside the known one":       {apps: []manifest.App{store, known}, owners: []string{"known"}, come: true},
		} {
			pc.listed = c.here
			save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: c.apps, ConfigModules: []string{"apps.keypirinha"}, Restore: []manifest.RestoreEntry{
				{Type: "copy", Source: "./configs/keypirinha/Keypirinha.ini", Target: `%APPDATA%\Keypirinha\User\Keypirinha.ini`, Optional: true, FromModule: "apps.keypirinha"}}}
			flags := PlanFlags{Manifest: pc.write("saved.jsonc", save)}
			if c.yes != "" {
				flags.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{"uninstall_list:" + c.yes: map[string]any{"alternative": "keypirinha"}}})
			}
			raw, failure := RunPlan(flags)
			if failure != nil {
				t.Fatalf("%s: %+v", name, failure)
			}
			p := raw.(*PlanResult)
			if e := p.RestoreEntries[0]; (e.Selected == nil || *e.Selected) != c.come || len(p.Actions) != len(c.apps) {
				t.Errorf("%s: the settings come: %v, want %v; %d rows", name, !c.come, c.come, len(p.Actions))
			}
			loaded := save
			addModuleRows(&loaded, catalog, nil, "", modules.PlatformWindows)
			if got := modulesOfRows(&loaded, catalog, nil)["apps.keypirinha"]; !slices.Equal(got, c.owners) {
				t.Errorf("%s: the settings are of %v, want %v", name, got, c.owners)
			}
		}
		words := newDescriber(catalog)
		for _, app := range []manifest.App{known, unnamed, pack, store, one} {
			if got, want := len(words.ofModule(app)) > 0, app.ID != "store" && app.ID != "one"; got != want {
				t.Errorf("%s has the description of the module: %v", app.ID, got)
			}
		}
	})
}

// Every app of the catalogue gets a new maker at once. That gives no row more, and with the answers of the person the
// answer is the one for the maker that the catalogue knows, for the apps and for their settings.
func TestANewMakerOfEveryAppCostsNothing(t *testing.T) {
	catalog := readableCatalog(t)
	users, windows := newModuleUsers(catalog, nil), modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	by := func(publisher string) (save manifest.Manifest) {
		save.Version, save.CaptureOS = 1, modules.PlatformWindows
		for _, id := range slices.Sorted(maps.Keys(windows)) {
			m, short := windows[id], modules.InventoryAppID(id)
			app := manifest.App{ID: short, DisplayName: m.DisplayName, Fingerprint: &manifest.InstallFingerprint{Key: "{" + short + "}", Publisher: publisher}}
			if users.onlyModuleOf(app) != id {
				continue
			}
			save.Apps, save.ConfigModules = append(save.Apps, app), append(save.ConfigModules, id)
			for _, r := range m.Restore {
				if r.Type == "copy" {
					save.Restore = append(save.Restore, manifest.RestoreEntry{Type: r.Type, Source: "./configs/" + short + "/" + filepath.Base(r.Source), Target: r.Target, Optional: true, FromModule: id})
				}
			}
		}
		return save
	}
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		for _, target := range []string{modules.PlatformWindows, modules.PlatformLinux} {
			plan := func(publisher string, choices map[string]any) *PlanResult {
				flags := PlanFlags{Manifest: pc.write("saved.jsonc", by(publisher)), Target: target}
				if choices != nil {
					flags.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": target, "apps": choices})
				}
				raw, failure := RunPlan(flags)
				if failure != nil {
					t.Fatalf("%+v", failure)
				}
				return raw.(*PlanResult)
			}
			consents, answers, asked := map[string]any{}, map[string]any{}, map[string]bool{}
			answer := func(p *PlanResult, to map[string]any) {
				for _, a := range p.Actions {
					switch m := a.Mapping; {
					case a.Reason == modules.ReasonNeedsConsent || a.Reason == modules.ReasonNeedsUnfree:
						to[m.SourceID] = map[string]any{"allowLossy": true, "allowUnfree": true}
					case m != nil && strings.HasPrefix(m.Note, "Is this the app that you had?"):
						to[m.SourceID] = map[string]any{"alternative": m.Suggestions[0].ID}
					}
				}
			}
			waiting := plan("New Name", nil)
			answer(plan("Example", nil), consents)
			answer(waiting, answers)
			for _, a := range waiting.Actions {
				if a.PlannedAction == "install" {
					t.Errorf("%s: %s installs without an answer", target, a.ID)
				}
				asked["apps."+a.ID] = a.Mapping != nil && strings.HasPrefix(a.Mapping.Note, "Is this the app that you had?")
			}
			lines := func(p *PlanResult) (lines []string) {
				for _, a := range p.Actions {
					lines = append(lines, fmt.Sprintf("%s %s %s:%s", a.ID, a.PlannedAction, a.Driver, a.Ref))
				}
				for _, m := range p.Modules {
					lines = append(lines, fmt.Sprintf("settings of %s for %v: %s", m.ModuleID, m.AppIDs, m.Files))
				}
				return lines
			}
			known, taken := plan("Example", consents), plan("New Name", answers)
			if len(waiting.Actions) != len(known.Actions) || len(known.Actions) != len(by("Example").Apps) || len(asked) < 200 {
				t.Errorf("%s: %d rows with a new maker, %d with the known one", target, len(waiting.Actions), len(known.Actions))
			}
			if want, got := lines(known), lines(taken); !slices.Equal(want, got) {
				for i := range want {
					if i < len(got) && want[i] != got[i] {
						t.Errorf("%s: with the answers %q, want %q", target, got[i], want[i])
					}
				}
			}
			for _, m := range waiting.Modules {
				if asked[m.ModuleID] && m.Files != planFilesUnknown && m.Files != planFilesStay && m.Files != planFilesByHand {
					t.Errorf("%s: the settings of %s do not wait for the answer: %s", target, m.ModuleID, m.Files)
				}
			}
			t.Logf("%s: %d apps, %d questions, %d answers", target, len(known.Actions), len(answers), len(consents))
		}
	})
}

// A maker that changes its name between a save and a look leaves one app: the key and the name are the same. The app is
// one that only a module knows, so a publisher that the catalogue lacks must not give the module a row of its own.
func TestANewMakerIsTheSameAppInAComparison(t *testing.T) {
	catalog := readableCatalog(t)
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		pc.put("APPDATA/Keypirinha/User/Keypirinha.ini", "ProgramFiles/Keypirinha/keypirinha.exe")
		withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
			"winget":     {packages: []driver.InstalledPackage{{Ref: "Vendor.Player", DisplayName: "Player", Version: "3.0", Source: "winget", InventoryRelationshipKnown: true}}},
			"chocolatey": {},
		}, nil)
		withCaptureCatalogLoader(t, catalog, nil)
		readARPInventoryFn = func() []arp.Entry { return pc.listed }
		now := func(publisher, version string) {
			pc.listed = []arp.Entry{{LocalIdentifier: `ARP\Machine\X64\Keypirinha_is1`, Key: "Keypirinha_is1", DisplayName: "Keypirinha " + version, DisplayVersion: version, Publisher: publisher}}
		}
		update := func(flags CaptureFlags) (path string) {
			t.Helper()
			path, answer, failure := capturing(t, flags)
			if failure != nil {
				t.Fatalf("%+v", failure)
			}
			for _, w := range answer.Warnings {
				if strings.Contains(w.Code, "match") {
					t.Errorf("a warning about the app: %+v", w)
				}
			}
			return path
		}
		rows := func(path string) (rows []string) {
			return slices.DeleteFunc(scan(t, ScanFlags{Manifest: path}).rows(), func(row string) bool { return row == "winget Vendor.Player same" })
		}
		now("Example", "2.27")
		path := update(CaptureFlags{})
		for _, step := range []struct{ publisher, version, change string }{
			{"New Name", "2.27", "same"}, {"New Name", "2.30", "moved/newer"}, {"Example", "2.30", "same"},
		} {
			now(step.publisher, step.version)
			if got, want := rows(path), []string{"uninstall_list Keypirinha_is1 " + step.change}; !slices.Equal(got, want) {
				t.Errorf("%+v: %q, want %q", step, got, want)
			}
			path = update(CaptureFlags{Update: true, Manifest: path})
			saved, failure := loadManifestFor(path, "")
			if failure != nil {
				t.Fatalf("%+v", failure)
			}
			saved.Apps = slices.DeleteFunc(saved.Apps, func(a manifest.App) bool { return a.DisplayName == "Player" })
			if len(saved.Apps) != 1 || saved.Apps[0].Fingerprint == nil || saved.Apps[0].Fingerprint.Publisher != step.publisher || saved.Apps[0].Fingerprint.Version != step.version || !slices.Contains(saved.ConfigModules, "apps.keypirinha") {
				t.Errorf("%+v: the save has %+v and the settings of %v", step, saved.Apps, saved.ConfigModules)
			}
			if got, want := rows(path), []string{"uninstall_list Keypirinha_is1 same"}; !slices.Equal(got, want) {
				t.Errorf("after the update, %+v: %q, want %q", step, got, want)
			}
		}
	})
}

// A program with the name of a known one and another maker is on its own, also when Windows has a package of that one. Where
// the catalogue only explains the known one or offers a replacement, it keeps that: a maker can change its name, and nothing
// comes without a choice. The entry of a web page gets nothing.
func TestAProgramOfAnotherMakerHasItsOwnRow(t *testing.T) {
	other := func(name string) manifest.App {
		return manifest.App{ID: name, DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: "{" + name + "}", Publisher: "Other Ltd"}}
	}
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
		plan := func(save manifest.Manifest) map[string]handRow {
			save.Version, save.CaptureOS = 1, modules.PlatformWindows
			return pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: "linux"})
		}
		explained := []string{"Fences 5", "PowerToys", "Sigma File Manager", "Epic Games Launcher", "Notepad++ (64-bit x64)"}
		var fromMaker, fromWeb []manifest.App
		for i, name := range explained {
			fromMaker, fromWeb = append(fromMaker, other(name)), append(fromWeb, other(name))
			fromWeb[i].Fingerprint.Key = strings.Repeat(strconv.Itoa(i), 32) // of a web page that a browser shows as an app
		}
		rows := plan(manifest.Manifest{Apps: fromMaker})
		if len(rows) != len(explained) {
			t.Fatalf("%+v", rows)
		}
		for name, row := range rows {
			if row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason == modules.ReasonNoPackageIdentity || row.Mapping.Note == "" && len(row.Mapping.Suggestions) == 0 {
				t.Errorf("%s lost what the catalogue says: %+v %+v", name, row, row.Mapping)
			}
		}
		rows = plan(manifest.Manifest{Apps: fromWeb})
		if len(rows) != len(explained) {
			t.Fatalf("%+v", rows)
		}
		for name, row := range rows {
			if row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity || row.Mapping.Outcome != modules.OutcomeUnknown ||
				row.Mapping.Note != "" || row.Mapping.Facts != nil || len(row.Mapping.Suggestions) != 0 {
				t.Errorf("%s: %+v %+v", name, row, row.Mapping)
			}
		}

		emulator := manifest.App{ID: "emulator", DisplayName: "Dolphin", Driver: "winget", Refs: map[string]string{"windows": "DolphinEmulator.Dolphin"}}
		for name, save := range map[string]manifest.Manifest{
			"beside the package of the known one": {Apps: []manifest.App{emulator, other("Dolphin")}},
			"and the known one is left out":       {Apps: []manifest.App{other("Dolphin")}, CaptureRecord: manifest.CaptureRecord{LeftOut: []manifest.LeftOutApp{{Source: "winget", Ref: "DolphinEmulator.Dolphin", Name: "Dolphin"}}}},
		} {
			row := one(t, plan(save), "Dolphin")
			if row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity || row.Mapping.ModuleID != "" || row.Mapping.SourceID != "uninstall_list:{Dolphin}" ||
				!strings.HasPrefix(row.Message, "Is this the app that you had?") {
				t.Errorf("Dolphin %s: %+v %+v", name, row, row.Mapping)
			}
		}
	})
}

// Programs that share a name, and what a damaged catalogue does: it can turn an install into a question, and never a
// question into an install.
func TestAnEntryWithTheNameOfAnotherAppIsAQuestion(t *testing.T) {
	shipped := filepath.Join("..", "..", "..")
	entries := []manifest.InstallFingerprint{
		{Key: "Warp|Steam App 102850", Publisher: "Digital Extremes"},
		{Key: "Discord|0123456789abcdef0123456789abcdef", Publisher: `Google\Chrome`},
		{Key: "Zed 1.2|1234567_is1", Publisher: "GOG.com"},
		{Key: "Dolphin|{A}", Publisher: "KDE e.V."},
		{Key: "FreeFileSync|{C}", Publisher: "Other Ltd"}, // no package names it on Windows
		{Key: "Zotero|{B}", Publisher: "CORPORATION for Digital Scholarship, Inc."},
	}
	rows := planOfEntries(t, shipped, entries...)
	for name, id := range map[string]string{"Warp": "catalog:steam-game", "Discord": "catalog:chrome-web-app", "Zed 1.2": "catalog:gog-game"} {
		if row := rows[name]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Outcome != modules.OutcomeElsewhere || row.Mapping.Note == "" {
			t.Errorf("%s is no %s: %+v %+v", name, id, row, row.Mapping)
		}
	}
	for name, id := range map[string]string{"Dolphin": "dolphin-emulator", "FreeFileSync": "freefilesync"} {
		if row := rows[name]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity || row.Mapping.Outcome != modules.OutcomeSameApp ||
			len(row.Mapping.Suggestions) != 1 || row.Mapping.Suggestions[0].ID != id || !strings.HasPrefix(row.Mapping.Note, "Is this the app that you had?") {
			t.Errorf("%s: %+v %+v", name, row, row.Mapping)
		}
	}
	if row := rows["Zotero"]; row.Status != "to_install" {
		t.Errorf("Zotero of its own publisher: %+v %+v", row, row.Mapping)
	}
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return shipped }
		save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: []manifest.App{{ID: "a", DisplayName: "Dolphin", Fingerprint: &manifest.InstallFingerprint{Key: "{A}", Publisher: "KDE e.V."}}}}
		choices := pc.write("choices.json", map[string]any{"version": 1, "target": "linux", "apps": map[string]any{rows["Dolphin"].Mapping.SourceID: map[string]any{"alternative": "dolphin-emulator"}}})
		if row := one(t, pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: "linux", Choices: choices}), "a"); row.Status != "to_install" {
			t.Errorf("after the choice: %+v %+v", row, row.Mapping)
		}
	})

	zotero := `"publishers":{"apps.zotero":["Corporation for Digital Scholarship"],"apps.warp-terminal":["Digital Extremes"]}`
	for name, facts := range map[string]string{
		"no file":             "",
		"no JSON":             `{"version":1,` + zotero,
		"another version":     `{"version":2,` + zotero + `}`,
		"a damaged publisher": `{"version":1,"publishers":{"apps.zotero":"Corporation for Digital Scholarship"}}`,
		"a damaged pattern":   `{"version":1,` + zotero + `,"apps":[{"from":["catalog:steam-game"],"name":"Steam game","listed":{"key":"("}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if facts != "" {
				writeRepoFile(t, root, "catalog/app-facts.json", facts)
			}
			for id, row := range planOfEntries(t, root, entries...) {
				if id == "Zotero" && name == "a damaged pattern" {
					if row.Status != "to_install" {
						t.Errorf("Zotero, which the file still has: %+v %+v", row, row.Mapping)
					}
				} else if row.Status != driver.StatusSkipped || row.Mapping == nil || !strings.HasPrefix(row.Mapping.Note, "Is this the app that you had?") {
					t.Errorf("%s: %+v %+v", id, row, row.Mapping)
				}
			}
		})
	}
}

// Winget has a second package of Chrome, and its row must not look as if there were no Chrome for Linux.
func TestTheSecondPackageOfChromeLeadsToTheFirstOnLinux(t *testing.T) {
	save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, Apps: []manifest.App{{ID: "browser", DisplayName: "Google Chrome", Refs: map[string]string{"windows": "Google.Chrome.EXE"}}}}
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
		flags := PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: "linux"}
		row := one(t, pc.plan(flags), "browser")
		if row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Outcome != modules.OutcomeSameApp || len(row.Mapping.Suggestions) != 1 || !strings.Contains(row.Mapping.Note, "download from its website") {
			t.Fatalf("%+v %+v", row, row.Mapping)
		}
		flags.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": "linux", "apps": map[string]any{"winget:Google.Chrome.EXE": map[string]any{"alternative": row.Mapping.Suggestions[0].ID}}})
		if row = one(t, pc.plan(flags), "browser"); row.Status != "to_install" || row.Driver != "flatpak" || row.Ref != "com.google.Chrome" {
			t.Errorf("after the choice: %+v %+v", row, row.Mapping)
		}
	})
}

// Settings can stay when somebody removes an app, so a save with only settings installs nothing by itself. The
// person can take the app, and its settings then come in the same run.
func TestSettingsWithoutTheirAppBringAnOfferOnLinux(t *testing.T) {
	files := map[string][2]string{ // a file that Linux has a place for: in the save, and on Windows
		"apps.starship":    {"./configs/starship/starship.toml", `%USERPROFILE%\.config\starship.toml`},
		"apps.claude-code": {"./configs/claude-code/CLAUDE.md", `%USERPROFILE%\.claude\CLAUDE.md`},
		"apps.mpv":         {"./configs/mpv/input.conf", `%APPDATA%\mpv\input.conf`},
	}
	save := manifest.Manifest{Version: 1, CaptureOS: modules.PlatformWindows, ConfigModules: []string{"apps.claude-code", "apps.mpv", "apps.starship", "apps.fastrawviewer", "apps.vlc"},
		Apps: []manifest.App{{ID: "player", DisplayName: "VLC media player", Refs: map[string]string{"windows": "VideoLAN.VLC"}}}}
	for id, file := range files {
		save.Restore = append(save.Restore, manifest.RestoreEntry{Type: "copy", Source: file[0], Target: file[1], Optional: true, FromModule: id})
	}
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
		plan := func(choices map[string]any) *PlanResult {
			flags := PlanFlags{Manifest: pc.write("saved.jsonc", save), Target: "linux"}
			for _, file := range files {
				putFiles(t, filepath.Dir(flags.Manifest), file[0])
			}
			if choices != nil {
				flags.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": "linux", "apps": choices})
			}
			raw, failure := RunPlan(flags)
			if failure != nil {
				t.Fatalf("%+v", failure)
			}
			return raw.(*PlanResult)
		}
		row := func(p *PlanResult, id string) *planner.PlanAction {
			for i := range p.Actions {
				if p.Actions[i].ID == id {
					return &p.Actions[i]
				}
			}
			return &planner.PlanAction{}
		}
		filesOf := func(p *PlanResult, id string) (string, []string) {
			for _, m := range p.Modules {
				if m.ModuleID == id {
					return m.Files, m.AppIDs
				}
			}
			return "", nil
		}

		before := plan(nil)
		if len(before.Actions) != 4 {
			t.Errorf("want VLC and three offers: %+v", before.Actions)
		}
		if text := before.String(); !strings.Contains(text, "Starship (starship): the setup does not show that you had this app, so it comes only when you choose it\n") || strings.Contains(text, "does not say which package") {
			t.Errorf("the offer does not read as a choice:\n%s", text)
		}
		for id, want := range map[string]struct{ source, reason, outcome string }{
			"starship":    {"winget:Starship.Starship", modules.ReasonNoPackageIdentity, modules.OutcomeSameApp},
			"claude-code": {"winget:Anthropic.ClaudeCode", modules.ReasonNeedsUnfree, modules.OutcomeSameApp},
			"mpv":         {"winget:mpv-player.mpv-CI.MSVC", modules.ReasonNeedsConsent, modules.OutcomePartial},
		} {
			got := row(before, id)
			if got.PlannedAction != "skip" || got.Mapping == nil || got.Mapping.SourceID != want.source || got.Reason != want.reason || got.Mapping.Outcome != want.outcome || !strings.HasPrefix(got.Mapping.Note, "The save does not show that this app was installed") {
				t.Errorf("%s: %+v %+v", id, got, got.Mapping)
			}
			if state, apps := filesOf(before, "apps."+id); state != planFilesUnknown || !slices.Equal(apps, []string{id}) {
				t.Errorf("the files of %s: %s %v", id, state, apps)
			}
		}

		taken := plan(map[string]any{
			"winget:Starship.Starship":      map[string]any{"alternative": "starship"},
			"winget:Anthropic.ClaudeCode":   map[string]any{"allowUnfree": true},
			"winget:mpv-player.mpv-CI.MSVC": map[string]any{"allowLossy": true},
		})
		for id := range files {
			short := modules.InventoryAppID(id)
			if got := row(taken, short); got.PlannedAction != "install" || strings.HasPrefix(got.Mapping.Note, "The save does not show") {
				t.Errorf("%s after the choice: %+v %+v", id, got, got.Mapping)
			}
			if state, _ := filesOf(taken, id); state != planFilesRestored {
				t.Errorf("the files of %s after the choice: %s", id, state)
			}
		}

		// The app that the save leaves out gets no offer, and the row says so.
		save.LeftOut = []manifest.LeftOutApp{{Source: "winget", Ref: "Starship.Starship", Name: "Starship"}}
		if got := row(plan(nil), "starship"); got.PlannedAction != "skip" || got.Mapping == nil || len(got.Mapping.Suggestions) != 0 || !strings.Contains(got.Mapping.Note, "leaves out") {
			t.Errorf("an app that the save leaves out: %+v %+v", got, got.Mapping)
		}
		// A save of this system is no save of another one.
		save.CaptureOS, save.LeftOut = modules.PlatformLinux, nil
		if got := row(plan(nil), "starship"); got.ID != "" {
			t.Errorf("a save from Linux: %+v", got)
		}
	})
}
