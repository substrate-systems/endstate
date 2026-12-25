// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"testing"
)

// A setup from someone else can name a module of an earlier release. What it can write that
// way is the place of one app.
func TestAFormerTargetIsThePlaceOfOneApp(t *testing.T) {
	for _, refused := range []FormerTarget{
		{Target: "~"}, {Target: "~/"}, {Target: `%USERPROFILE%\`}, {Target: `%USERPROFILE%\.`}, {Target: "%APPDATA%"}, {Target: `%LOCALAPPDATA%\`},
		{Target: `%USERPROFILE%\AppData`}, {Target: `%USERPROFILE%\appdata\roaming`}, {Target: `%LOCALAPPDATA%\Packages`}, {Target: `%APPDATA%\Microsoft`},
		{Target: `%APPDATA%\Microsoft\Windows\Start Menu`}, {Target: "~/.config"}, {Target: "${xdg.config}"}, {Target: "~/.local/share"}, {Target: "~/.ssh"},
		{Target: "~/Documents"}, {Target: "~/Library"}, {Target: "~/../other"}, {Target: `%APPDATA%\..\Local`}, {Target: `%APPDATA%\A\..\..`}, {Target: `%APPDATA%\*`},
		{Target: "/"}, {Target: `C:\`}, {Target: "/etc"}, {Target: "%WINDIR%/System32"}, {Target: "%PROGRAMDATA%"}, {Target: "$HOME"}, {Target: ""},
		{Type: "delete-glob", Target: "~", Pattern: "*"},
		{Type: "registry-import", Target: "HKCU"}, {Type: "registry-import", Target: `HKCU\Software`}, {Type: "registry-import", Target: `HKCU\Software\Microsoft`},
		{Type: "registry-import", Target: `HKLM\Software\Example`}, {Type: "registry-set", Key: `HKCU\Software\Example`},
	} {
		if refused.On = []string{"windows"}; refused.Check() == nil {
			t.Errorf("%+v is accepted", refused)
		}
	}
	for _, accepted := range []FormerTarget{
		{Target: `%APPDATA%\Example`}, {Target: "~/.examplerc"}, {Target: "~/.ssh/config"}, {Target: `%PROGRAMDATA%\Example`},
		{Type: "registry-import", Target: `HKCU\Software\Example`}, {Type: "registry-set", Key: `HKCU\Control Panel\Desktop`, ValueName: "Example"},
	} {
		if accepted.On = []string{"windows"}; accepted.Check() != nil {
			t.Errorf("%+v is refused: %v", accepted, accepted.Check())
		}
	}
	if (FormerTarget{Target: "~/.examplerc"}).Check() == nil {
		t.Error("a former target of no system is accepted")
	}
}

// The catalogue holds back a former target that it refuses, says so, and keeps the module.
func TestTheCatalogueLeavesOutARefusedFormerTarget(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("modules/apps/demo/module.jsonc", `{"id": "apps.demo", "displayName": "Demo", "sensitivity": "low", "matches": {"winget": ["Demo.Demo"]}}`)
	write("catalog/former-targets.json", `{
  "exceptions": [{"module": "apps.gone", "target": "~/.gone", "reason": "why"}],
  "modules": {
    "apps.demo": [{"on": ["windows"], "type": "copy", "target": "%APPDATA%"}, {"on": ["windows"], "type": "copy", "target": "%APPDATA%\\Demo"}],
    "apps.gone": [{"on": ["linux"], "type": "copy", "target": "~/.gone", "now": "apps.demo"}]
  }
}`)
	catalog, diagnostics, err := GetCatalogWithDiagnostics(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticInvalidFormerTarget || diagnostics[0].ModuleID != "apps.demo" {
		t.Errorf("diagnostics = %+v, want one for %%APPDATA%%", diagnostics)
	}
	former := catalog["apps.demo"].Former
	if len(former) != 2 || former[0].Target != `%APPDATA%\Demo` || former[1].Module != "apps.gone" || former[1].Reason != "why" {
		t.Errorf("former targets = %+v", former)
	}
	write("catalog/former-targets.json", `{`)
	if catalog, diagnostics, err = GetCatalogWithDiagnostics(root); err != nil || catalog["apps.demo"] == nil || len(diagnostics) != 1 {
		t.Errorf("a file that cannot be read: %v, %+v", err, diagnostics)
	}
}

// A run can get the catalogue of one system. It knows the same former targets.
func TestTheCatalogueOfOneSystemKeepsTheFormerTargets(t *testing.T) {
	catalog, err := GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range PlatformOSes() {
		for id, module := range FilterCatalogForPlatform(catalog, goos) {
			if len(module.Former) != len(catalog[id].Former) {
				t.Errorf("%s has %d former targets on %s, want %d", id, len(module.Former), goos, len(catalog[id].Former))
			}
		}
	}
}
