// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteTargetsAreComparedAfterExpansion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_TEST_CONFIG", filepath.Join(home, "config"))
	module := RestoreAction{Type: "copy", Target: "~/config/demo/a.json"}
	value := RestoreAction{Type: "registry-set", Key: `HKCU\Software\Demo`, ValueName: "Theme"}
	key := RestoreAction{Type: "registry-import", Target: `HKCU\Software\Demo`}
	glob := RestoreAction{Type: "delete-glob", Target: "~/config/demo", Pattern: "*.tmp"}
	for name, test := range map[string]struct {
		module, entry RestoreAction
		want          bool
	}{
		"full path":            {module, RestoreAction{Target: filepath.Join(home, "config", "demo", "a.json")}, true},
		"variable":             {module, RestoreAction{Type: "copy", Target: "$ENDSTATE_TEST_CONFIG/demo/a.json"}, true},
		"parent folder":        {module, RestoreAction{Type: "copy", Target: "~/config/other/../demo/a.json"}, true},
		"merged, not whole":    {module, RestoreAction{Type: "merge-json", Target: "~/config/demo/a.json"}, true},
		"file inside":          {module, RestoreAction{Type: "copy", Target: "~/config/demo/a.json/b"}, false},
		"folder above":         {module, RestoreAction{Type: "copy", Target: "~/config/demo"}, false},
		"another home folder":  {module, RestoreAction{Type: "copy", Target: filepath.Join(filepath.Dir(home), "other", "config", "demo", "a.json")}, false},
		"relative":             {module, RestoreAction{Type: "copy", Target: "config/demo/a.json"}, false},
		"no target":            {module, RestoreAction{Type: "copy"}, false},
		"deletes there":        {module, RestoreAction{Type: "delete-glob", Target: "~/config/demo/a.json", Pattern: "*"}, false},
		"same pattern":         {glob, RestoreAction{Type: "delete-glob", Target: "~/config/demo/", Pattern: "*.tmp"}, true},
		"another pattern":      {glob, RestoreAction{Type: "delete-glob", Target: "~/config/demo", Pattern: "*"}, false},
		"value, other case":    {value, RestoreAction{Type: "registry-set", Key: `hkcu\software\demo`, ValueName: "theme"}, true},
		"value, hive in full":  {value, RestoreAction{Type: "registry-set", Key: `HKEY_CURRENT_USER\Software\Demo`, ValueName: "Theme"}, true},
		"another value":        {value, RestoreAction{Type: "registry-set", Key: `HKCU\Software\Demo`, ValueName: "Font"}, false},
		"value of a subkey":    {value, RestoreAction{Type: "registry-set", Key: `HKCU\Software`, ValueName: `Demo\Theme`}, false},
		"key, other case":      {key, RestoreAction{Type: "registry-import", Target: `HKCU\SOFTWARE\demo`}, true},
		"key, other spelling":  {key, RestoreAction{Type: "registry-import", Target: `HKEY_CURRENT_USER\Software/Demo\\`}, true},
		"key, refused target":  {key, RestoreAction{Type: "registry-import", Target: `HKCU:\Software\Demo`}, false},
		"key below":            {key, RestoreAction{Type: "registry-import", Target: `HKCU\Software\Demo\More`}, false},
		"whole key, not value": {value, RestoreAction{Type: "registry-import", Target: `HKCU\Software\Demo`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			left, ok := WriteTargetOf(test.module)
			if !ok {
				t.Fatalf("the target of the module has no identity: %+v", test.module)
			}
			right, ok := WriteTargetOf(test.entry)
			if got := ok && left.Same(right); got != test.want {
				t.Errorf("same target = %t, want %t", got, test.want)
			}
		})
	}
}

func TestSourceStaysInside(t *testing.T) {
	base := t.TempDir()
	setup, outside := filepath.Join(base, "setup"), filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(setup, "configs", "demo"), outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for source, want := range map[string]bool{
		"./configs/demo/a.json":                            true,
		"configs/missing/a.json":                           true,
		"./configs/../configs/demo/a.json":                 true,
		"../outside/a.json":                                false,
		"./configs/../../outside/a.json":                   false,
		filepath.ToSlash(filepath.Join(outside, "a.json")): false,
		"": false,
	} {
		if got := SourceStaysInside(RestoreAction{Type: "copy", Source: source}, RestoreOptions{ManifestDir: setup}); got != want {
			t.Errorf("source %q stays inside = %t, want %t", source, got, want)
		}
	}
	for _, kind := range []string{"delete-glob", "registry-set"} {
		if !SourceStaysInside(RestoreAction{Type: kind}, RestoreOptions{ManifestDir: setup}) {
			t.Errorf("%s reads no source, but does not stay inside", kind)
		}
	}
	putSource(t, filepath.Join(outside, "a.json"))
	for link, to := range map[string]string{
		"away": outside, "near": filepath.Join(setup, "configs"),
		"file.json": filepath.Join(outside, "a.json"), "own.json": filepath.Join("configs", "demo", "a.json"),
	} {
		if err := os.Symlink(to, filepath.Join(setup, link)); err != nil {
			t.Skipf("symlinks unavailable on this host: %v", err)
		}
	}
	for source, want := range map[string]bool{"./away/a.json": false, "./away/more/a.json": false, "./near/demo/a.json": true, "./file.json": false, "./own.json": true} {
		if got := SourceStaysInside(RestoreAction{Type: "copy", Source: source}, RestoreOptions{ManifestDir: setup}); got != want {
			t.Errorf("linked source %q stays inside = %t, want %t", source, got, want)
		}
	}
	// The export folder is read first, so it counts too.
	if SourceStaysInside(RestoreAction{Type: "copy", Source: "./away/a.json"}, RestoreOptions{ExportRoot: setup, ManifestDir: outside}) {
		t.Error("a source that leaves the export folder stays inside")
	}
}

func TestSourceIsFolder(t *testing.T) {
	base := t.TempDir()
	setup, outside := filepath.Join(base, "setup"), filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(setup, "own", "themes"), outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(setup, "own", "a.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"./own/themes":            true,
		"./own/../own/themes/":    true,
		"./own/a.json":            false,
		"./own/missing":           false,
		"../outside":              false,
		filepath.ToSlash(outside): false,
		"//server.invalid/share":  false,
		".":                       true, // the whole setup, as for the restore
		"":                        true,
	}
	if os.Symlink("themes", filepath.Join(setup, "own", "inside")) == nil {
		if err := os.Symlink(outside, filepath.Join(setup, "own", "elsewhere")); err != nil {
			t.Fatal(err)
		}
		want["./own/inside"], want["./own/elsewhere"] = true, false
	}
	for source, want := range want {
		if got := SourceIsFolder(RestoreAction{Type: "copy", Source: source}, RestoreOptions{ManifestDir: setup}); got != want {
			t.Errorf("source %q is a folder = %t, want %t", source, got, want)
		}
	}
	if SourceIsFolder(RestoreAction{Type: "delete-glob"}, RestoreOptions{ManifestDir: setup}) {
		t.Error("an entry that reads no source has a folder as its source")
	}
	// A restore reads the export folder first.
	if !SourceIsFolder(RestoreAction{Type: "copy", Source: "./themes"}, RestoreOptions{ExportRoot: filepath.Join(setup, "own"), ManifestDir: setup}) {
		t.Error("the folder in the export is not found")
	}
}
