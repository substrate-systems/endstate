//go:build !windows

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"path/filepath"
	"testing"
)

func TestDesktopIconIsTheOneOfThePackage(t *testing.T) {
	person, system, outside := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "x.png")
	entry := func(root, name, icon string) {
		file(t, filepath.Join(root, "applications", name+".desktop"), []byte("[Desktop Entry]\nName=App\nIcon="+icon+"\n[Desktop Action New]\nIcon=other\n"))
	}
	picture := func(root, name string, side int) {
		file(t, filepath.Join(root, "icons/hicolor/64x64/apps", name+".png"), pngBytes(t, drawn(side, side)))
	}
	file(t, outside, pngBytes(t, drawn(32, 32)))
	picture(system, "notes-icon", 64)
	picture(system, "other", 16)
	entry(system, "notes", "notes-icon")
	entry(person, "org.example.Paint", "paint")
	picture(person, "paint", 48)
	entry(system, "org.example.two", "other")
	entry(system, "org.other.two", "other")
	entry(system, "up", "../../../../x")
	entry(system, "whole-path", outside)
	entry(system, "linked", "linked")
	link(t, outside, filepath.Join(system, "icons/hicolor/64x64/apps/linked.png"))
	file(t, filepath.Join(system, "applications/late.desktop"), []byte("[Desktop Entry]\nName=App\n[Desktop Action New]\nIcon=other\n"))
	picture(system, "broken", 64)
	file(t, filepath.Join(system, "icons/hicolor/64x64/apps/broken.png"), []byte("\x89PNG no"))
	entry(system, "broken", "broken")
	for name, side := range map[string]int{
		"notes": 64, "Paint": 48, "whole-path": 32,
		"two": 0, "up": 0, "linked": 0, "late": 0, "broken": 0, "gone": 0, "": 0, "../notes": 0,
	} {
		t.Run(name, func(t *testing.T) {
			icon, err := desktopIcon([]string{person, system}, name)
			if side == 0 {
				if err == nil {
					t.Errorf("gave an icon of %d bytes", len(icon))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantDrawn(t, icon, side, side)
		})
	}
}

func TestCatalogueIconOfAnAppThatIsNotInstalled(t *testing.T) {
	flatpak, catalogue := t.TempDir(), t.TempDir()
	system := filepath.Join(flatpak, "appstream/example/x86_64")
	file(t, filepath.Join(system, "0a1b/icons/64x64", paint+".png"), pngBytes(t, drawn(64, 64)))
	link(t, "0a1b", filepath.Join(system, "active"))
	file(t, filepath.Join(catalogue, "example/128x128/notes.png"), pngBytes(t, drawn(128, 128)))
	file(t, filepath.Join(catalogue, "example/128x128", paint+".png"), pngBytes(t, drawn(128, 128)))
	for name, side := range map[string]int{paint: 64, "notes": 128} {
		icon, err := catalogueIcon([]string{t.TempDir(), flatpak}, catalogue, name)
		if err != nil {
			t.Fatal(name, err)
		}
		wantDrawn(t, icon, side, side)
	}
	for _, name := range []string{"gone", "", "../notes"} {
		if _, err := catalogueIcon([]string{flatpak}, catalogue, name); err == nil {
			t.Errorf("%q has an icon", name)
		}
	}
}

func TestNixIconOfTheOnlyDesktopEntry(t *testing.T) {
	store := t.TempDir()
	app := filepath.Join(store, "0a1b-paint")
	for name, side := range map[string]int{"paint": 64, "document": 32} {
		file(t, filepath.Join(app, "share/icons/hicolor/64x64/apps", name+".png"), pngBytes(t, drawn(side, side)))
	}
	if _, err := nixIcon(store, app); err == nil {
		t.Error("two icons and no entry give an icon")
	}
	file(t, filepath.Join(app, "share/applications/paint.desktop"), []byte("[Desktop Entry]\nIcon=paint\n"))
	icon, err := nixIcon(store, app)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, icon, 64, 64)
}

func TestDesktopIconFromPixmaps(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	file(t, filepath.Join(user, "applications/inkpad.desktop"), []byte("[Desktop Entry]\nIcon=inkpad-mark\n"))
	file(t, filepath.Join(system, "pixmaps/inkpad-mark.png"), pngBytes(t, drawn(40, 40)))
	got, err := desktopIcon([]string{user, system}, "inkpad")
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 40, 40)
}
