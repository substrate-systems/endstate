// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeTierModules writes each module body to modules/apps/<dir>/module.jsonc
// under a fresh repo root and returns that root.
func writeTierModules(t *testing.T, bodies map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for dir, body := range bodies {
		modDir := filepath.Join(root, "modules", "apps", dir)
		if err := os.MkdirAll(modDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(modDir, "module.jsonc"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestValidatePlatforms_RejectsMalformedMappings(t *testing.T) {
	cases := map[string]string{
		"missing class":      `{"linux": {"install": {"ref": "ripgrep"}}}`,
		"lossy no note":      `{"linux": {"class": "lossy", "install": {"ref": "ripgrep"}}}`,
		"unknown driver":     `{"linux": {"class": "exact", "install": {"ref": "ripgrep", "driver": "snap"}}}`,
		"unknown manager":    `{"linux": {"class": "exact", "equivalents": {"yum": ["ripgrep"]}}}`,
		"nix flake ref":      `{"linux": {"class": "exact", "install": {"ref": "nixpkgs#ripgrep"}}}`,
		"ref with a dash":    `{"linux": {"class": "exact", "install": {"ref": "-ripgrep"}}}`,
		"every package":      `{"windows": {"class": "exact", "install": {"ref": "ALL", "driver": "chocolatey"}}}`,
		"unknown target OS":  `{"freebsd": {"class": "exact", "install": {"ref": "ripgrep"}}}`,
		"flatpak off linux":  `{"darwin": {"class": "exact", "install": {"ref": "org.example.App", "driver": "flatpak"}}}`,
		"winget off windows": `{"linux": {"class": "exact", "install": {"ref": "X.X", "driver": "winget"}}}`,
		"brew off darwin":    `{"windows": {"class": "exact", "install": {"ref": "x", "driver": "brew"}}}`,
		"a path as a cask":   `{"darwin": {"class": "exact", "install": {"ref": "cask:/tmp/x"}}}`,
		"registry restore on linux": `{"linux": {"class": "exact", "restore": [
			{"type": "registry-import", "source": "./payload/apps/x/x.reg", "target": "HKCU\\Software\\X"}]}}`,
		"equivalents off linux": `{"darwin": {"class": "exact", "equivalents": {"dnf": ["ripgrep"]}}}`,
		"second windows restore list": `{"windows": {"class": "exact", "install": {"ref": "X.X"},
			"restore": [{"type": "copy", "source": "./payload/apps/x/a", "target": "%APPDATA%\\x\\a"}]}}`,
		"windows path on linux": `{"linux": {"class": "exact", "restore": [
			{"type": "copy", "source": "./payload/apps/x/a", "target": "%APPDATA%\\x\\a"}]}}`,
		"flatpak target outside its sandbox": `{"linux": {"class": "exact",
			"install": {"ref": "org.example.App", "driver": "flatpak"},
			"restore": [{"type": "copy", "source": "./payload/apps/x/a", "target": "~/.config/x/a"}]}}`,
		"flatpak target escapes with ..": `{"linux": {"class": "exact",
			"install": {"ref": "org.example.App", "driver": "flatpak"},
			"restore": [{"type": "copy", "source": "./payload/apps/x/a", "target": "~/.var/app/org.example.App/../x/a"}]}}`,
		"verify of an optional payload": `{"linux": {"class": "exact", "install": {"ref": "x"},
			"restore": [{"type": "copy", "source": "./payload/apps/x/a", "target": "~/.xrc", "optional": true}],
			"verify": [{"type": "file-exists", "path": "~/.xrc"}]}}`,
		"other copies off linux":        `{"darwin": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {"nix": "x"}}}`,
		"other copies without a name":   `{"linux": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {}}}`,
		"a snap that is a path":         `{"linux": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {"snap": "../x"}}}`,
		"a Nix program that is a path":  `{"linux": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {"nix": "/usr/bin/x"}}}`,
		"a copy's folder outside HOME":  `{"linux": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {"folder": "../x"}}}`,
		"a copy's folder from the root": `{"linux": {"class": "exact", "install": {"ref": "x"}, "otherCopies": {"folder": "/opt/x"}}}`,
	}
	for name, platforms := range cases {
		t.Run(name, func(t *testing.T) {
			body := `{"id": "apps.x", "displayName": "X", "matches": {"winget": ["X.X"]}, "platforms": ` + platforms + `}`
			root := writeTierModules(t, map[string]string{"x": body})
			catalog, diagnostics, err := GetCatalogWithDiagnostics(root)
			if err != nil {
				t.Fatal(err)
			}
			if catalog["apps.x"] != nil {
				t.Fatalf("module loaded; want it rejected")
			}
			if len(diagnostics) != 1 || diagnostics[0].ModuleID != "apps.x" || diagnostics[0].Code != DiagnosticInvalidPlatform {
				t.Fatalf("diagnostics = %+v, want one %s naming apps.x", diagnostics, DiagnosticInvalidPlatform)
			}
		})
	}
}

// A restore filter has reserved words, which start with "_". No module can have such a name.
func TestAModuleNameDoesNotStartWithAnUnderscore(t *testing.T) {
	for _, id := range []string{"_manifest", "apps._manifest", "apps._x"} {
		catalog, diagnostics, err := GetCatalogWithDiagnostics(writeTierModules(t, map[string]string{
			"x": `{"id": "` + id + `", "displayName": "X", "matches": {"winget": ["X.X"]}}`,
		}))
		if err != nil || len(catalog) != 0 || len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticInvalidID {
			t.Errorf("%s: catalog %v, diagnostics %+v, %v; want one %s", id, catalog, diagnostics, err, DiagnosticInvalidID)
		}
	}
}

func TestValidatePlatforms_FlatpakTargetInsideSandboxIsValid(t *testing.T) {
	body := `{"id": "apps.x", "displayName": "X", "matches": {"winget": ["X.X"]}, "platforms": {"linux": {
		"class": "exact", "install": {"ref": "org.example.App", "driver": "flatpak"},
		"restore": [{"type": "copy", "source": "./payload/apps/x/a", "target": "~/.var/app/org.example.App/config/a", "optional": true}]}}}`
	catalog, diagnostics, err := GetCatalogWithDiagnostics(writeTierModules(t, map[string]string{"x": body}))
	if err != nil || len(diagnostics) != 0 || catalog["apps.x"] == nil {
		t.Fatalf("err=%v diagnostics=%+v; want the module to load", err, diagnostics)
	}
}

func TestValidatePlatforms_AcceptsTheNamesOfOtherCopies(t *testing.T) {
	root := writeTierModules(t, map[string]string{"x": `{"id": "apps.x", "displayName": "X", "matches": {"winget": ["X.X"]}, "platforms": {"linux": {
		"class": "exact", "install": {"ref": "x"}, "otherCopies": {"snap": "x", "nix": "x-editor", "folder": ".local/x.app"}}}}`})
	catalog, diagnostics, err := GetCatalogWithDiagnostics(root)
	if err != nil || len(diagnostics) != 0 || *catalog["apps.x"].PlatformFor(PlatformLinux).OtherCopies != (OtherCopies{Snap: "x", Nix: "x-editor", Folder: ".local/x.app"}) {
		t.Fatalf("error %v, diagnostics %+v", err, diagnostics)
	}
}

func TestPlatformClaimConflicts(t *testing.T) {
	module := func(id, winget, platforms string) string {
		return `{"id": "` + id + `", "displayName": "` + id + `", "matches": {"winget": ["` + winget + `"]}, "platforms": {"linux": ` + platforms + `}}`
	}
	t.Run("different install refs for one identity fail and name both modules", func(t *testing.T) {
		root := writeTierModules(t, map[string]string{
			"a": module("apps.a", "Same.App", `{"class": "exact", "install": {"ref": "one"}}`),
			"b": module("apps.b", "Same.App", `{"class": "exact", "install": {"ref": "two"}}`),
		})
		_, diagnostics, err := GetCatalogWithDiagnostics(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticConflictingInstallClaim || diagnostics[0].Severity != "error" {
			t.Fatalf("diagnostics = %+v, want one conflicting_install_claim error", diagnostics)
		}
		if msg := diagnostics[0].Message; !strings.Contains(msg, "apps.a") || !strings.Contains(msg, "apps.b") {
			t.Fatalf("message %q does not name both modules", msg)
		}
	})
	t.Run("a config-only module shares the identity", func(t *testing.T) {
		root := writeTierModules(t, map[string]string{
			"git":      module("apps.git", "Git.Git", `{"class": "exact", "install": {"ref": "git"}}`),
			"git-bash": module("apps.git-bash", "Git.Git", `{"class": "exact", "restore": [{"type": "copy", "source": "./payload/apps/git-bash/.bashrc", "target": "~/.bashrc", "optional": true}]}`),
		})
		_, diagnostics, err := GetCatalogWithDiagnostics(root)
		if err != nil || len(diagnostics) != 0 {
			t.Fatalf("err=%v diagnostics=%+v; want none", err, diagnostics)
		}
	})
}

// The entries of a module for one system include those of its config sets.
func TestHostRestores(t *testing.T) {
	entry := func(target string) RestoreDef { return RestoreDef{Type: "copy", Source: "./a", Target: target} }
	sets := func(targets ...string) *ConfigDef {
		set := ConfigSetDef{ID: "settings"}
		for _, target := range targets {
			set.Generations = append(set.Generations, GenerationDef{ID: "g-" + target, Restore: []RestoreDef{entry(target)}})
		}
		return &ConfigDef{Sets: []ConfigSetDef{set}}
	}
	for name, test := range map[string]struct {
		module *Module
		goos   string
		want   []string
	}{
		"entries of the module":  {&Module{ID: "apps.x", Restore: []RestoreDef{entry("~/.xrc")}}, "linux", []string{"~/.xrc"}},
		"each generation":        {&Module{ID: "apps.x", ModuleSchemaVersion: 2, Config: sets("a", "b")}, "windows", []string{"a", "b"}},
		"sets of another system": {&Module{ID: "apps.x", ModuleSchemaVersion: 2, Config: sets("a")}, "linux", nil},
		"no module":              {nil, "linux", nil},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, restore := range test.module.HostRestores(test.goos) {
				got = append(got, restore.Target)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("targets = %v, want %v", got, test.want)
			}
		})
	}
}

func TestPlatformEntries_LinuxNeverEmitsWindowsPaths(t *testing.T) {
	windows := RestoreDef{Type: "copy", Source: "./payload/apps/x/a", Target: `%APPDATA%\x\a`}
	portable := RestoreDef{Type: "copy", Source: "./payload/apps/x/b", Target: "~/.xrc"}
	linux := RestoreDef{Type: "copy", Source: "./payload/apps/x/a", Target: "~/.config/x/a"}

	withoutPlatform := &Module{Restore: []RestoreDef{windows, portable}}
	if got, _ := withoutPlatform.PlatformEntries("linux"); len(got) != 1 || got[0].Target != portable.Target {
		t.Fatalf("linux entries without platforms = %+v, want only the portable entry", got)
	}
	withPlatform := &Module{Restore: []RestoreDef{windows, portable}, Platforms: map[string]PlatformVariant{
		"linux": {Class: ClassExact, Restore: []RestoreDef{linux}},
	}}
	if got, _ := withPlatform.PlatformEntries("linux"); len(got) != 1 || got[0].Target != linux.Target {
		t.Fatalf("linux entries with platforms = %+v, want the platforms.linux entry", got)
	}
	if got, _ := withPlatform.PlatformEntries("windows"); len(got) != 2 {
		t.Fatalf("windows entries = %+v, want the module's own entries", got)
	}
}

// Only a name that a variable can have between two "%" is a path of Windows. The bytes of a
// percent-encoded file name are none.
func TestWindowsVariables(t *testing.T) {
	for value, want := range map[string][]string{
		`%APPDATA%\App\a.ini`:               {"APPDATA"},
		`%ProgramFiles(x86)%\%_own1%`:       {"ProgramFiles(x86)", "_own1"},
		"~/%C3%A9/%APPDATA%/a":              {"APPDATA"},
		`%ADDRESS%\a`:                       {"ADDRESS"},
		`%MY-APP%/a.ini`:                    {"MY-APP"},
		`~/%ONE TWO%/%1ST%`:                 {"ONE TWO", "1ST"},
		`C:\%DB%\a`:                         {"DB"},
		`%äöü%\a`:                           {"äöü"},
		"%A%%B%":                            {"A", "B"},
		"~/a%/b%/c":                         nil,
		"~/one%MY-APP%":                     nil,
		"~/caf%C3%A9 one%20two":             nil,
		"~/caf%C3%A9one%20two%C3%A9b%C3%A9": nil,
		"~/file%3A%2F%2Fa":                  nil,
		"~/100% and 50% more":               nil,
		"~/%%":                              nil,
		"~/100%":                            nil,
	} {
		if got := WindowsVariables(value); !slices.Equal(got, want) || HasWindowsVariable(value) != (len(want) > 0) {
			t.Errorf("%s: %q, want %q", value, got, want)
		}
	}
}
