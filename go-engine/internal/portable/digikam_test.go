// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const (
	digikamWindows = "AppData/Local/digikamrc"
	digikamLinux   = ".var/app/org.kde.digikam/config/digikamrc"
)

// TestDigikamPreferences carries preferences of several groups into the file that
// digiKam made at its first start. The logins, the places and the groups that this
// first start owns stay behind.
func TestDigikamPreferences(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	putSettings(t, home, digikamWindows, "[Album Settings]\r\nTheme=local-only\r\n\r\n"+
		"[Database Settings]\r\nDatabase Name=local-only\r\nInternal Database Server Password=local-only\r\n\r\n"+
		"[General Settings]\r\nApplication Font=local-only\r\nShow Splash=false\r\nVersion=9.2.0\r\n\r\n"+
		"[Grouping Behaviour]\r\nRename all=1\r\n\r\n"+
		"[ImageViewer Settings]\r\nJPEGCompression=92\r\nLastSavedImageFormat=local-only\r\n\r\n"+
		"[Metadata Settings]\r\nExifTool Path=local-only\r\nSave Tags=true\r\n\r\n"+
		"[SlideShow Settings]\r\nSlideScreen=1\r\nSlideShowDelay=9\r\n")
	source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KDE.digiKam"}}}
	values, issues := catalog.Capture(home, "windows", source, nil)
	got := map[string]string{}
	for _, v := range values {
		got[v.ID] = string(v.Value)
	}
	want := map[string]string{"general.splash": `false`, "groups.rename": `1`, "save.jpegQuality": `92`, "slideshow.delay": `9`}
	if len(issues) != 0 || !maps.Equal(got, want) {
		t.Fatalf("captured %v, issues %+v", got, issues)
	}
	m := catalog["apps.digikam"]
	if !m.PortableSettingsRequireAppClosed || strings.Join(append(m.ProcessNames("windows"), m.ProcessNames("linux")...), ",") != "digikam.exe,digikam" {
		t.Fatalf("digiKam must be closed: %v", m.PortableSettingsRequireAppClosed)
	}

	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.digikam"}}}
	for _, obs := range catalog.InspectAll(home, "linux", apps, values) {
		if obs.Change != nil || obs.Reason != ReasonMigrationPending {
			t.Fatalf("would write before the first start of digiKam: %+v", obs.Result)
		}
	}
	const own = "[Album Settings]\nAlbum Collections=Travel\n\n[Database Settings]\nDatabase Name=/home/person/Pictures/\n\n[General Settings]\nShow Splash=true\nVersion=9.2.0\n"
	putSettings(t, home, digikamLinux, own)
	changes := applyAll(t, catalog, home, apps, values)
	data, err := os.ReadFile(filepath.Join(home, digikamLinux))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"[Album Settings]\nAlbum Collections=Travel\n\n[Database Settings]\nDatabase Name=/home/person/Pictures/\n", "Show Splash=false\n",
		"[Grouping Behaviour]\nRename all=1\n", "[ImageViewer Settings]\nJPEGCompression=92\n", "[SlideShow Settings]\nSlideShowDelay=9\n",
	} {
		if !strings.Contains(string(data), text) {
			t.Fatalf("no %q in %s", text, data)
		}
	}
	undoAll(t, catalog, home, changes)
	if data, err := os.ReadFile(filepath.Join(home, digikamLinux)); err != nil || string(data) != own {
		t.Fatalf("undo left %s (%v)", data, err)
	}
}

// TestDigikamKeepsItsFirstStart holds the rule for a distribution package, whose
// file apply creates: digiKam asks for the pictures and the database only while
// there is no group "Album Settings", and writes "Metadata Settings" then.
func TestDigikamKeepsItsFirstStart(t *testing.T) {
	for id, def := range shippedCatalog(t)["apps.digikam"].PortableSettings {
		if group := def.Targets["linux"].Section; group == "Album Settings" || group == "Metadata Settings" || group == "" {
			t.Errorf("%s is in the group %q", id, group)
		}
	}
}
