// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func TestDescriptionsTakeOurOwnWordsFirst(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "catalog")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("app-facts.json", `{"version":1,"apps":[{"from":["winget:Example.Paint"],"name":"Example Paint","what":"Image editor"},{"broken":1}]}`)
	write("app-descriptions.json", `{"winget":{"Example.Paint":"Paints","Example.Notes":"Takes notes"},"brew":{"example-lines":"Counts lines","cask:example-lines":"Shows lines"},"caskNames":{"example-lines":"Example Lines"}}`)
	check := func(d Descriptions, name, text, by string) {
		t.Helper()
		if gotText, gotBy := d.Of("", name); gotText != text || gotBy != by {
			t.Errorf("%s: %q by %q", name, gotText, gotBy)
		}
	}
	d := LoadDescriptions(root)
	check(d, "winget:example.paint", "Image editor", ByEndstate)
	check(d, "winget:EXAMPLE.Notes", "Takes notes", ByPackage)
	check(d, "winget:Example.Other", "", "")
	check(d, PackageIdentity(PlatformDarwin, "brew", "example-lines"), "Counts lines", ByPackage)
	check(d, PackageIdentity(PlatformDarwin, "brew", "cask:example-lines"), "Shows lines", ByPackage)
	if names := LoadCaskNames(root); len(names) != 1 || names["example-lines"] != "Example Lines" {
		t.Errorf("names of casks: %q", names)
	}

	write("app-descriptions.json", `{"winget":{`) // it costs only what it says
	d = LoadDescriptions(root)
	check(d, "winget:Example.Paint", "Image editor", ByEndstate)
	check(d, "winget:Example.Notes", "", "")
	if names := LoadCaskNames(root); names != nil {
		t.Errorf("names of a damaged file: %q", names)
	}
}

func TestTheShippedDescriptionsArePlainLines(t *testing.T) {
	d := LoadDescriptions(filepath.Join("..", "..", ".."))
	if len(d.own) == 0 || len(d.packages) < 300 {
		t.Fatalf("%d own descriptions and %d of packages", len(d.own), len(d.packages))
	}
	for id, text := range d.packages {
		if text == "" || len([]rune(text)) > 120 || strings.TrimSpace(text) != text || strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
			t.Errorf("%s: %q", id, text)
		}
	}
}

// The app that ships the list and the release workflow count its descriptions, and the names are none of them.
func TestTheReleaseScriptKeepsTheNamesBesideTheDescriptions(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", "app-descriptions.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"\n  \"caskNames\": {\n", "block(caskNames, '      ')"} {
		if !strings.Contains(strings.ReplaceAll(string(script), "\r\n", "\n"), text) {
			t.Errorf("scripts/app-descriptions.mjs does not have %q", text)
		}
	}
}
