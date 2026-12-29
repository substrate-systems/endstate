// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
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
			!slices.ContainsFunc(listed, func(pattern string) bool { return installedName(pattern).MatchString(m.DisplayName) }) {
			continue // nothing on Windows names the app, or a display name that no uninstall entry has
		}
		app := placedBy(publishers[id], "windows", "linux", m.DisplayName)
		if publishers[id] != "" && (placed("windows", "linux", m.DisplayName).OwnPackage != "" || placedBy("Other Ltd", "windows", "linux", m.DisplayName).OwnPackage != "") {
			t.Errorf("%s of another maker is placed as the one of the module", m.DisplayName)
		}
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
		"Focusrite Audio Drivers 4.1.0.2":        {"{H}", modules.OutcomeNotNeeded, "", "Scarlett"},
		"Focusrite USB 2.0 Audio Driver 4.1.0.2": {"{I}", modules.OutcomeNotNeeded, "", "Scarlett"},
		"GearUP":                                 {"{J}", modules.OutcomeNoMatch, "", "Windows, phones and routers"},
		"GraphWorks EQ":                          {"{K}", modules.OutcomeElsewhere, "", "Linux version"},
		"HttpToUsbBridge":                        {"{Q}", modules.OutcomeNotNeeded, "", "iPrint&Scan"},
		"Immerse Gamepack":                       {"{V}", modules.OutcomeNoMatch, "", "Embody"},
		"Nefarius VirtualPad Driver Runtime":     {"{R}", modules.OutcomeNotNeeded, "", "game controller"},
		"NVIDIA FrameView SDK 2.0.1.1":           {"{S}", modules.OutcomeNoMatch, "", "FrameView"},
		"PACE License Support Win64":             {"{P}", modules.OutcomeNoMatch, "", "comes with iLok License Manager"},
		"PlayStation(R) PC SDK Runtime":          {"{M}", modules.OutcomeNotNeeded, "", "PlayStation games"},
		"PlayStation™ PC SDK Runtime 2.1":        {"{N}", modules.OutcomeNotNeeded, "", "PlayStation games"},
		"Realtek USB Audio":                      {"{O}", modules.OutcomeNotNeeded, "", "USB sound devices"},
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
	var facts struct{ Publishers map[string][]string }
	data, err := os.ReadFile(filepath.Join(root, "catalog", "app-facts.json"))
	if err != nil || json.Unmarshal(data, &facts) != nil {
		t.Fatalf("the facts: %v", err)
	}
	catalog := readableCatalog(t)
	for target, want := range map[string]struct {
		atLeast   int    // modules that an entry can install
		noMaker   string // nobody knows the publisher, or the installer writes none: always a question
		notByName string // no name of the module finds it, because its package is for one major version, its names differ, two modules know it, or Windows never had it
	}{
		"linux": {200, "ardour ghidra gradle maven poetry vorta weechat",
			"aws-cli ghostty gpg4win moonlight npm pycharm python-3-14 remmina tmux"},
		"windows": {12, "antidupl equalizer-apo ghidra gradle maven staxrip", "fences gimp-3"},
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
				for id, row := range planned(try, func(i int, maker string) (string, string) { return plain(i), strings.ToUpper(maker) + " Ltd." }) {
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
