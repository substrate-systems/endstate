// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

func TestIncludeOnAnotherShare(t *testing.T) {
	for _, test := range []struct {
		name, base, include string
		want                bool
	}{
		{"local manifest, relative include", `C:\setups`, `base.jsonc`, false},
		{"local manifest, local include", `C:\setups`, `D:\shared\base.jsonc`, false},
		{"local manifest, long local path", `C:\setups`, `\\?\D:\shared\base.jsonc`, false},
		{"unix path", `/srv/setups`, `/srv/shared/base.jsonc`, false},
		{"same share", `\\files.example\setups\team`, `\\files.example\setups\base.jsonc`, false},
		{"same share in another spelling", `\\files.example\setups\team`, `//?/UNC/FILES.example/Setups/base.jsonc`, false},
		{"another share of the server", `\\files.example\setups\team`, `\\files.example\other\base.jsonc`, true},
		{"another server", `\\files.example\setups\team`, `\\other.example\setups\base.jsonc`, true},
		{"server alone", `C:\setups`, `\\files.example`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := onAnotherShare(test.base, test.include); got != test.want {
				t.Errorf("onAnotherShare(%q, %q) = %v, want %v", test.base, test.include, got, test.want)
			}
		})
	}
}
