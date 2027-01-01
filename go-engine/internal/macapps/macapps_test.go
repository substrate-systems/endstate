// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package macapps

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func xmlPlist(entries string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
		`<plist version="1.0"><dict>` + entries + `</dict></plist>`
}

func putFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func putApp(t *testing.T, root, name, plist string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	putFile(t, filepath.Join(path, "Contents", "Info.plist"), plist)
	return path
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

func wantApps(t *testing.T, folder string, want ...App) {
	t.Helper()
	wantScan(t, folder, nil, want...)
}

// wantScan also names what Scan could not read, below folder.
func wantScan(t *testing.T, folder string, unread []string, want ...App) {
	t.Helper()
	got, closed, err := Scan(folder)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Scan = %#v, %v, want %#v", got, err, want)
	}
	for i := range closed {
		closed[i] = filepath.ToSlash(strings.TrimPrefix(closed[i], folder+string(filepath.Separator)))
	}
	slices.Sort(closed)
	if !slices.Equal(closed, unread) {
		t.Fatalf("Scan could not read %q, want %q", closed, unread)
	}
}

func TestScan(t *testing.T) {
	root := t.TempDir()
	shown := putApp(t, root, "A.app", xmlPlist(
		`<key>Other</key><array><dict><key>CFBundleDisplayName</key><string>Wrong</string></dict><true/></array>
		<key>CFBundleName</key><string>Package</string>
		<!-- a note --><key>CFBundleDisplayName</key><string>Frame &amp; Tile</string>
		<key>CFBundleDisplayName</key><string>Second</string>
		<key>CFBundleIdentifier</key><string>org.example.frame</string>
		<key>CFBundleShortVersionString</key><string>1.2</string>
		<key>CFBundleVersion</key><string>7</string>
		<key>CFBundleIconFile</key><string>Frame.icns</string>`))
	putFile(t, filepath.Join(shown, "Contents", "_MASReceipt", "receipt"), "")
	putApp(t, shown, "Contents/Inner.app", xmlPlist(""))
	bundleName := putApp(t, root, "Maker/B.app", xmlPlist(
		`<key>CFBundleDisplayName</key><string/><key>CFBundleName</key><string>Grid</string><key>CFBundleVersion</key><string>9</string>`))
	fileName := putApp(t, root, "C.APP", xmlPlist(""))
	putApp(t, root, "Maker/Deep/TooDeep.app", xmlPlist(""))
	putFile(t, filepath.Join(root, "Flat.app"), "")
	for name, plist := range map[string]string{
		"Empty.app": "", "Cut.app": strings.TrimSuffix(xmlPlist(""), "</dict></plist>"),
		"NoValue.app": xmlPlist(`<key>Bad</key>`), "NoKey.app": xmlPlist(`<string>Bad</string>`),
		"WrongRoot.app": `<plist><array/></plist>`, "Entity.app": xmlPlist(`<key>&external;</key><true/>`),
	} {
		putApp(t, root, name, plist)
	}
	wantScan(t, root, []string{"Cut.app", "Empty.app", "Entity.app", "NoKey.app", "NoValue.app", "WrongRoot.app"},
		App{Name: "Frame & Tile", BundleID: "org.example.frame", Version: "1.2", Path: shown, Place: "A", IconFile: "Frame.icns", AppStore: true},
		App{Name: "C", Path: fileName, Place: "C"},
		App{Name: "Grid", Version: "9", Path: bundleName, Place: "Maker/B"})
	wantApps(t, filepath.Join(root, "Missing"))
}

func TestScanCleansTheTexts(t *testing.T) {
	root := t.TempDir()
	marked := putApp(t, root, "A.app", xmlPlist("<key>CFBundleDisplayName</key><string>\u200eNotes\u202e&#10;Two</string>"+
		"<key>CFBundleIdentifier</key><string>org.example.notes; ls</string>"+
		"<key>CFBundleShortVersionString</key><string>\u200e</string><key>CFBundleVersion</key><string> 3 </string>"))
	long := putApp(t, root, "B.app", xmlPlist("<key>CFBundleName</key><string>"+strings.Repeat("x", maxText+1)+"</string>"))
	wantApps(t, root, App{Name: "Notes Two", Version: "3", Path: marked, Place: "A"}, App{Name: "B", Path: long, Place: "B"})
}

func TestScanLimitsTheList(t *testing.T) {
	root := t.TempDir()
	plist := xmlPlist("")
	at := putApp(t, root, "At.app", plist+strings.Repeat(" ", maxPlistBytes-len(plist)))
	putApp(t, root, "Over.app", plist+strings.Repeat(" ", maxPlistBytes+1-len(plist)))
	wantScan(t, root, []string{"Over.app"}, App{Name: "At", Path: at, Place: "At"})
}

func TestScanLimitsTheEntries(t *testing.T) {
	root := t.TempDir()
	first := putApp(t, root, "A.app", xmlPlist(""))
	for i := range maxEntries - 2 {
		putFile(t, filepath.Join(root, "Maker", fmt.Sprintf("note-%d", i)), "")
	}
	wantApps(t, root, App{Name: "A", Path: first, Place: "A"})
	putFile(t, filepath.Join(root, "Maker", "one-more"), "")
	if apps, _, err := Scan(root); !errors.Is(err, errEntries) || len(apps) != 1 {
		t.Fatalf("Scan = %v, %v, want the app that was found and the reason to stop", apps, err)
	}
}

func TestScanFollowsNoLinkOutOfAnApp(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	other := putApp(t, outside, "Other.app", xmlPlist(""))
	putFile(t, filepath.Join(other, "Contents", "_MASReceipt", "receipt"), "")
	neighbour := putApp(t, root, "Neighbour.app", xmlPlist(""))
	link(t, outside, filepath.Join(root, "Maker"))
	link(t, filepath.Join(other, "Contents"), filepath.Join(root, "Contents.app", "Contents"))
	link(t, filepath.Join(neighbour, "Contents"), filepath.Join(root, "Beside.app", "Contents"))
	link(t, "../../Neighbour.app/Contents/Info.plist", filepath.Join(root, "List.app", "Contents", "Info.plist"))
	link(t, filepath.Join(other, "Contents", "_MASReceipt"), filepath.Join(neighbour, "Contents", "_MASReceipt"))
	wantScan(t, root, []string{"Beside.app", "Contents.app", "List.app"}, App{Name: "Neighbour", Path: neighbour, Place: "Neighbour"})
}

// macOS starts an app through a link, so it is an app of the person as every other one.
func TestScanTakesALinkedApp(t *testing.T) {
	root, disk := t.TempDir(), t.TempDir()
	other := putApp(t, disk, "Other 2.app", xmlPlist("<key>CFBundleName</key><string>Other</string>"))
	link(t, other, filepath.Join(root, "Other.app"))
	link(t, filepath.Join(disk, "Gone.app"), filepath.Join(root, "Gone.app"))
	putFile(t, filepath.Join(disk, "file"), "")
	link(t, filepath.Join(disk, "file"), filepath.Join(root, "File.app"))

	system, data := systemVolume, dataVolume
	t.Cleanup(func() { systemVolume, dataVolume = system, data })
	volume, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	systemVolume, dataVolume = volume+string(filepath.Separator), filepath.Join(volume, "Data")+string(filepath.Separator)
	link(t, putApp(t, volume, "Applications/Clock.app", xmlPlist("")), filepath.Join(root, "Clock.app"))
	link(t, putApp(t, disk, "nix/store/abc-shell/Applications/Shell.app", xmlPlist("")), filepath.Join(root, "Shell.app"))
	link(t, putApp(t, disk, "Cellar/editor/1.0/Editor.app", xmlPlist("")), filepath.Join(root, "Editor.app"))
	link(t, putApp(t, volume, "Data/Mine.app", xmlPlist("")), filepath.Join(root, "Mine.app"))
	wantScan(t, root, []string{"Gone.app"},
		App{Name: "Mine", Path: filepath.Join(root, "Mine.app"), Place: "Mine", Linked: true},
		App{Name: "Other", Path: filepath.Join(root, "Other.app"), Place: "Other", Linked: true})
}

func TestScanReadsAnAppOfAPhone(t *testing.T) {
	root := t.TempDir()
	putFile(t, filepath.Join(root, "Tram.app", "Wrapper", "Inner.app", "Info.plist"), xmlPlist(
		"<key>CFBundleDisplayName</key><string>Tram Times</string><key>CFBundleIdentifier</key><string>org.example.tram</string><key>CFBundleShortVersionString</key><string>4</string>"))
	putFile(t, filepath.Join(root, "Cut.app", "Wrapper", "notes.txt"), "")
	wantScan(t, root, []string{"Cut.app"}, App{Name: "Tram Times", BundleID: "org.example.tram", Version: "4", Path: filepath.Join(root, "Tram.app"), Place: "Tram"})
}

func TestScanLeavesOutWhatNobodyChose(t *testing.T) {
	root := t.TempDir()
	id := func(id string) string { return xmlPlist("<key>CFBundleIdentifier</key><string>" + id + "</string>") }
	for name, plist := range map[string]string{
		"Safari.app": id("com.apple.Safari"), "Uninstall Example.app": id("org.example.a"), "Uninstaller.app": id("org.example.b"),
		"Maker/Example Uninstaller.app": id("org.example.c"), "Browser Apps/Mail.app": id("com.apple.Safari.WebApp.1A2B"),
		"Browser Apps/Chat.app": xmlPlist("<key>CFBundleIdentifier</key><string>org.example.browser.app.abc</string><key>CrAppModeShortcutID</key><string>abc</string>"),
	} {
		putApp(t, root, name, plist)
	}
	var want []App
	for _, app := range []App{
		{BundleID: "com.apple.dt.Xcode", Name: "Build"}, {BundleID: "org.example.clean", Name: "Clean and Uninstaller"},
		{BundleID: "com.apple.SafariTechnologyPreview", Name: "Preview"}, {BundleID: "org.example.un", Name: "Uninstalled Games"},
	} {
		app.Path, app.Place = putApp(t, root, app.Name+".app", id(app.BundleID)), app.Name
		want = append(want, app)
	}
	wantApps(t, root, want...)
}

func TestScanGoesOnAfterAFolderThatItCannotRead(t *testing.T) {
	root := t.TempDir()
	closed := filepath.Join(root, "Closed")
	app := putApp(t, root, "Open/A.app", xmlPlist(""))
	if err := os.Mkdir(closed, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(closed); err == nil {
		t.Skip("this user can read every folder")
	}
	wantScan(t, root, []string{"Closed"}, App{Name: "A", Path: app, Place: "Open/A"})
	if _, _, err := Scan(closed); !errors.Is(err, os.ErrPermission) {
		t.Errorf("a folder of apps that nobody can read gives %v", err)
	}
}
