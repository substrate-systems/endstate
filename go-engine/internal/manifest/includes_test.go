// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

func writeInclude(t *testing.T, path string, includes ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"version": 1, "apps": []any{}, "includes": includes})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The loader names each file that an include brings from outside the folder of the
// manifest, also one that another include names, and it still loads all of them.
func TestLoaderNamesIncludesOutsideTheFolder(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup := filepath.Join(base, "setup")
	beside, far, inside := filepath.Join(base, "beside.jsonc"), filepath.Join(base, "far", "far.jsonc"), filepath.Join(setup, "parts", "inside.jsonc")
	writeInclude(t, beside, "far/far.jsonc")
	writeInclude(t, far)
	writeInclude(t, inside)
	writeInclude(t, filepath.Join(setup, "parts", "up.jsonc"), "../parts/inside.jsonc", "../../far/far.jsonc")

	cases := []struct {
		name     string
		includes []string
		want     []string
	}{
		{"none", nil, nil},
		{"below the folder", []string{"parts/inside.jsonc"}, nil},
		{"absolute, below the folder", []string{inside}, nil},
		{"up and back", []string{"../setup/parts/inside.jsonc"}, nil},
		{"parent, and what it includes", []string{"../beside.jsonc"}, []string{beside, far}},
		{"absolute", []string{far}, []string{far}},
		{"through an include below the folder", []string{"parts/up.jsonc"}, []string{far}},
		{"the same file twice", []string{"../beside.jsonc", "../far/far.jsonc"}, []string{beside, far}},
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(far, filepath.Join(setup, "linked.jsonc")); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, struct {
			name     string
			includes []string
			want     []string
		}{"through a link below the folder", []string{"linked.jsonc"}, []string{far}})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(setup, "setup.jsonc")
			writeInclude(t, path, c.includes...)
			mf, err := LoadManifest(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := mf.OutsideIncludes; !slices.Equal(got, c.want) {
				t.Errorf("outside = %q, want %q", got, c.want)
			}
		})
	}
}

// A file with includes says of which apps it lacks settings when one of the files says it. Without the word of
// each file the list is not whole.
func TestTheListOfMissingSettingsComesFromEachFile(t *testing.T) {
	const list = `"missingSettings":{"all":["apps.b","apps.c"],"some":["apps.a"]}`
	for name, test := range map[string]struct {
		parent, child string
		want          *MissingSettings
	}{
		"none":            {},
		"both":            {parent: `"missingSettings":{"all":["apps.a","apps.b"]}`, child: list, want: &MissingSettings{All: []string{"apps.b", "apps.c"}, Some: []string{"apps.a"}}},
		"only the parent": {parent: list, want: &MissingSettings{All: []string{"apps.b", "apps.c"}, Some: []string{"apps.a"}, Partly: true}},
		"only the child":  {child: list, want: &MissingSettings{All: []string{"apps.b", "apps.c"}, Some: []string{"apps.a"}, Partly: true}},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			for file, text := range map[string][2]string{"parent.jsonc": {`"includes":["./child.jsonc"]`, test.parent}, "child.jsonc": {`"name":"child"`, test.child}} {
				members := `{"version":1,"apps":[],` + text[0]
				if text[1] != "" {
					members += "," + text[1]
				}
				if err := os.WriteFile(filepath.Join(folder, file), []byte(members+"}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			save, err := LoadManifest(filepath.Join(folder, "parent.jsonc"))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(save.MissingSettings, test.want) {
				t.Errorf("the list is %+v, want %+v", save.MissingSettings, test.want)
			}
		})
	}
}
