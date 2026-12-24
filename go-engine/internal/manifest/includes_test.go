// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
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
