// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import "testing"

func TestBundleEntryPath(t *testing.T) {
	for _, tt := range []struct{ goos, name, want string }{
		{"linux", "manifest.jsonc", "manifest.jsonc"},
		{"linux", "/manifest.jsonc", "manifest.jsonc"},
		{"linux", "//metadata.json", "metadata.json"},
		{"linux", `.\metadata.json`, "metadata.json"},
		{"linux", "configs/../manifest.jsonc", "manifest.jsonc"},
		{"linux", "configs/manifest.jsonc", "configs/manifest.jsonc"},
		{"linux", "metadata.json/x", "metadata.json/x"},
		{"linux", "../manifest.jsonc", "../manifest.jsonc"},
		{"linux", "Manifest.jsonc", "Manifest.jsonc"},
		{"linux", `configs/demo/disk\x2dhome.mount`, `configs/demo/disk\x2dhome.mount`},
		{"darwin", "Manifest.jsonc", "manifest.jsonc"},
		{"darwin", `configs/a\b`, `configs/a\b`},
		{"darwin", "configs/a. /b", "configs/a. /b"},
		{"windows", "METADATA.JSON.", "metadata.json"},
		{"windows", `configs\demo\a`, "configs/demo/a"},
		{"windows", "configs/a. /b ", "configs/a/b"},
		{"windows", "configs/.../b", "configs/.../b"},
		{"windows", "../a", "../a"},
	} {
		if got := bundleEntryPath(tt.goos, tt.name); got != tt.want {
			t.Errorf("%s: bundleEntryPath(%q) = %q, want %q", tt.goos, tt.name, got, tt.want)
		}
	}
}

func TestHasNamelessPart(t *testing.T) {
	for name, want := range map[string]bool{
		".. /manifest.jsonc": true, "configs/.../b": true, "configs/ /b": true, "configs/. .": true, "configs/ ..": true,
		".": false, "../a": false, "configs/.b/..c": false, "manifest.jsonc": false,
	} {
		if got := hasNamelessPart(bundleEntryPath("windows", name)); got != want {
			t.Errorf("%q: %t, want %t", name, got, want)
		}
	}
}

// Outside Linux a name can stand for a file with another name. Such a path counts as a
// folder, unless the bundle holds exactly that file.
func TestBundleFolders(t *testing.T) {
	entries := []string{"manifest.jsonc", "own/themes long/a", "own/thème/a", "own/empty/", "own/plan.txt", "own/notes~1", "own/été.txt", "Own/Mixed/a"}
	everywhere := map[string]bool{
		".": true, "own": true, "own/themes long": true, "own/thème": true, "own/empty": true,
		"own/plan.txt": false, "own/notes~1": false, "own/été.txt": false, "own/missing": false, "own/them": false,
	}
	outsideLinux := map[string]bool{
		"own/THEMES~1": true, "own/the\u0300me": true, "own/missing é": true, "own/...": true,
		"own/empty::$INDEX_ALLOCATION": true, "own/mixed": true, "own/PLAN.txt": false, "own/NOTES~1": false,
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		isFolder := bundleFolders(goos, entries)
		for path, want := range everywhere {
			if got := isFolder(path); got != want {
				t.Errorf("%s: folder %q = %t, want %t", goos, path, got, want)
			}
		}
		for path, want := range outsideLinux {
			if goos == "linux" {
				want = false
			}
			if got := isFolder(path); got != want {
				t.Errorf("%s: folder %q = %t, want %t", goos, path, got, want)
			}
		}
	}
}
