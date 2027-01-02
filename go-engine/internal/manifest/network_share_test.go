// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadManifestRefusesIncludeFromNetworkShare(t *testing.T) {
	for _, include := range []string{
		`\\files.example\setups\base.jsonc`,
		`//files.example/setups/base.jsonc`,
		`\/files.example/setups/base.jsonc`,
		`\\?\UNC\files.example\setups\base.jsonc`,
		`\\.\UNC\files.example\setups\base.jsonc`,
		`\??\UNC\files.example\setups\base.jsonc`,
		`//?/unc/files.example/setups/base.jsonc`,
		`\\?\GLOBALROOT\Device\Mup\files.example\setups\base.jsonc`,
	} {
		t.Run(include, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "manifest.jsonc")
			raw, err := json.Marshal(map[string]any{"version": 1, "apps": []any{}, "includes": []string{include}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = LoadManifest(path)
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("LoadManifest error = %v, want ErrValidation", err)
			}
			if !strings.Contains(err.Error(), "network share") {
				t.Errorf("error does not name the reason: %v", err)
			}
		})
	}
}

// An include can be a link, or lie behind one. The text of the link says that it leads to a
// share, and the file is refused before it is opened: here each of them would load.
func TestLoadManifestRefusesIncludeBehindALinkToAShare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the share of this test is a folder that only other systems find under such a path")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup, away := filepath.Join(base, "setup"), filepath.Join(base, "away")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := func(id string) string {
		return `{ "version": 1, "apps": [{ "id": "` + id + `", "refs": { "windows": "Example.App" } }] }`
	}
	write(filepath.Join(away, "deep", "base.jsonc"), app("away"))
	write(filepath.Join(setup, "own", "base.jsonc"), app("own"))
	for at, to := range map[string]string{
		"share": "/" + away, "share.jsonc": "/" + away + "/deep/base.jsonc", "near": "share",
		"local": away, "local.jsonc": "own/base.jsonc", "../person": "/" + setup,
	} {
		if err := os.Symlink(to, filepath.Join(setup, at)); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(setup, "nested.jsonc"), `{ "version": 1, "apps": [], "includes": ["./share.jsonc"] }`)
	for include, want := range map[string]string{ // the app that comes, or "" for a refusal
		"./share.jsonc": "", "share/deep/base.jsonc": "", "./near/deep/base.jsonc": "", "./nested.jsonc": "",
		filepath.Join(setup, "share.jsonc"):              "",
		filepath.Join(base, "person", "own/base.jsonc"):  "",
		"../person/own/base.jsonc":                       "",
		"./share/missing.jsonc":                          "",
		"./own/base.jsonc":                               "own",
		"./local.jsonc":                                  "own",
		"./local/deep/base.jsonc":                        "away",
		"./share/../own/base.jsonc":                      "own", // the loader cleans the path first
		setup + "/share/../own/base.jsonc":               "own",
		filepath.Join(away, "deep", "base.jsonc"):        "away",
		filepath.Join(setup, "own", "..", "local.jsonc"): "own",
		"../setup/local/../../setup/own/base.jsonc":      "own",
	} {
		path := filepath.Join(setup, "manifest.jsonc")
		raw, err := json.Marshal(map[string]any{"version": 1, "apps": []any{}, "includes": []string{include}})
		if err != nil {
			t.Fatal(err)
		}
		write(path, string(raw))
		loaded, err := LoadManifest(path)
		if want == "" {
			if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "network share") {
				t.Errorf("include %q: error = %v, want one that names the share", include, err)
			}
			continue
		}
		if err != nil || len(loaded.Apps) != 1 || loaded.Apps[0].ID != want {
			t.Errorf("include %q: %+v, %v, want the app %q", include, loaded, err, want)
		}
	}
}

// A link that cannot be followed can lead anywhere, so the include is refused and nothing
// of it is read. The includes after it do not come either.
func TestLoadManifestRefusesIncludeBehindALinkThatLeadsNowhere(t *testing.T) {
	setup := t.TempDir()
	if err := os.Symlink("round.jsonc", filepath.Join(setup, "round.jsonc")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"manifest.jsonc": `{ "version": 1, "apps": [], "includes": ["./round.jsonc", "./own.jsonc"] }`,
		"own.jsonc":      `{ "version": 1, "apps": [{ "id": "own", "refs": { "windows": "Example.App" } }] }`,
	} {
		if err := os.WriteFile(filepath.Join(setup, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := LoadManifest(filepath.Join(setup, "manifest.jsonc"))
	if err == nil || !strings.Contains(err.Error(), "cannot follow the links of include \"./round.jsonc\"") {
		t.Errorf("LoadManifest = %+v, %v; want an error that names the include", loaded, err)
	}
}

// A setup on a share brings the includes that lie on the same share, and no others. A link
// there counts too, where the system follows it: Windows does not follow a link from one
// network path to another unless its settings allow it.
func TestIncludesOfASetupOnAShare(t *testing.T) {
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup := "/" + folder // reads as a share, and is the folder on this computer
	if runtime.GOOS == "windows" {
		setup = `\\localhost\` + folder[:1] + `$` + folder[2:]
		if _, err := os.Stat(setup); err != nil {
			t.Skipf("this computer does not share its drives: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "own.jsonc"), []byte(`{ "version": 1, "apps": [{ "id": "own", "refs": { "windows": "Example.App" } }] }`), 0o600); err != nil {
		t.Fatal(err)
	}
	includes := map[string]bool{"./own.jsonc": true, setup + "/own.jsonc": true, "//files.example/setups/own.jsonc": false}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(setup+"/own.jsonc", filepath.Join(folder, "linked.jsonc")); err != nil {
			t.Fatal(err)
		}
		includes["./linked.jsonc"] = true
	}
	for include, comes := range includes {
		m := &Manifest{Includes: []string{include}}
		err := resolveIncludes(m, setup, map[string]bool{}, 1)
		if comes != (err == nil && len(m.Apps) == 1) || !comes && !errors.Is(err, ErrValidation) {
			t.Errorf("include %q of the setup %s: %+v, %v; want it to come: %v", include, setup, m.Apps, err, comes)
		}
	}
}
