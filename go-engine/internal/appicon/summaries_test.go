// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestTheListsOfFlatpakSayWhatAnAppIs(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "appstream", "example", "x86_64", "active")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	list := `<?xml version="1.0" encoding="UTF-8"?>
<components version="0.8" origin="flatpak">
  <component type="desktop-application">
    <id>org.example.Paint</id>
    <name>Paint</name>
    <summary xml:lang="de">Malt Bilder</summary>
    <summary>Draw &amp; paint</summary>
    <provides>
      <id>org.example.OldPaint</id>
    </provides>
  </component><component type="desktop">
    <id>org.example.Notes.desktop</id>
    <summary>Take notes</summary>
  </component>
  <component type="runtime">
    <id>org.example.Silent</id>
  </component>
</components>
`
	if err := os.WriteFile(filepath.Join(folder, "appstream.xml"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"org.example.Paint":         "Draw & paint",
		"org.example.Notes":         "Take notes",
		"org.example.Notes.desktop": "Take notes",
	}
	if got := flatpakSummaries([]string{filepath.Join(root, "absent"), root}); !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
