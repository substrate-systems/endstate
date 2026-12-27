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
	kdenliveWindows = "AppData/Local/kdenliverc"
	kdenliveLinux   = ".var/app/org.kde.kdenlive/config/kdenliverc"
)

// TestKdenlivePreferences carries preferences of several groups into the file that
// Kdenlive made at its first start. The login of a media service, the folders, the
// programs and the options of the graphics card stay behind.
func TestKdenlivePreferences(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	putSettings(t, home, kdenliveWindows, "[OAuth2Authentication-local-only]\r\naccess_token=local-only\r\nrefresh_token=local-only\r\n\r\n"+
		"[env]\r\ncurrenttmpfolder=local-only\r\nffmpegpath=local-only\r\nmaxcachesize=4096\r\n\r\n"+
		"[misc]\r\nautosave_time=120\r\nopengl_backend=16\r\nopenlastproject=true\r\n\r\n"+
		"[project]\r\nvaapiEnabled=true\r\nvideotracks=4\r\n\r\n"+
		"[timeline]\r\ncenteredplayhead=true\r\ntrackheight=71\r\n\r\n"+
		"[unmanaged]\r\nframetimecode=true\r\n\r\n"+
		"[version]\r\nversion=26.12.0\r\n")
	source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KDE.Kdenlive"}}}
	values, issues := catalog.Capture(home, "windows", source, nil)
	got := map[string]string{}
	for _, v := range values {
		got[v.ID] = string(v.Value)
	}
	want := map[string]string{
		"files.cacheLimit": `4096`, "files.autosaveSeconds": `120`, "files.openLastProject": `true`,
		"project.videoTracks": `4`, "timeline.centerPlayhead": `true`, "timeline.framesInsteadOfTime": `true`,
	}
	if len(issues) != 0 || !maps.Equal(got, want) {
		t.Fatalf("captured %v, issues %+v", got, issues)
	}
	m := catalog["apps.kdenlive"]
	if !m.PortableSettingsRequireAppClosed || strings.Join(append(m.ProcessNames("windows"), m.ProcessNames("linux")...), ",") != "kdenlive.exe,kdenlive" {
		t.Fatalf("Kdenlive must be closed: %v", m.PortableSettingsRequireAppClosed)
	}

	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.kdenlive"}}}
	for _, obs := range catalog.InspectAll(home, "linux", apps, values) {
		if obs.Change != nil || obs.Reason != ReasonMigrationPending {
			t.Fatalf("would write before the first start of Kdenlive: %+v", obs.Result)
		}
	}
	const own = "[env]\nffmpegpath=/app/bin/ffmpeg\n\n[timeline]\ntrackheight=62\n\n[version]\nversion=26.12.0\n"
	putSettings(t, home, kdenliveLinux, own)
	changes := applyAll(t, catalog, home, apps, values)
	data, err := os.ReadFile(filepath.Join(home, kdenliveLinux))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"ffmpegpath=/app/bin/ffmpeg\n", "maxcachesize=4096\n", "trackheight=62\n", "centeredplayhead=true\n", "[version]\nversion=26.12.0\n",
		"[misc]\n", "autosave_time=120\n", "openlastproject=true\n", "[project]\nvideotracks=4\n", "[unmanaged]\nframetimecode=true\n",
	} {
		if !strings.Contains(string(data), text) {
			t.Fatalf("no %q in %s", text, data)
		}
	}
	undoAll(t, catalog, home, changes)
	if data, err := os.ReadFile(filepath.Join(home, kdenliveLinux)); err != nil || string(data) != own {
		t.Fatalf("undo left %s (%v)", data, err)
	}
}
