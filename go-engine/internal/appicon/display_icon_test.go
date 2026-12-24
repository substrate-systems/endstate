// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFromDisplayIconReadsTheForms(t *testing.T) {
	dir := t.TempDir()
	first, second := picture{32, 32, bitmap(32, 32, true)}, picture{16, 32, bitmap(16, 32, true)}
	for name, data := range map[string][]byte{
		"app.exe":     programWith(true, []picture{first}, []picture{second}),
		"app, 2.ico":  ico(first),
		"100% on.ico": ico(first),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ENDSTATE_ICON_TEST", dir)
	app := filepath.Join(dir, "app.exe")
	for value, side := range map[string]int{
		app:                                     32,
		app + ",0":                              32,
		app + ",1":                              16,
		app + ", -8":                            16,
		`"` + app + `"`:                         32,
		`"` + app + `",1`:                       16,
		`"` + app + `,1"`:                       16,
		" " + app + " ":                         32,
		"%ENDSTATE_ICON_TEST%/app.exe,1":        16,
		`"%ENDSTATE_ICON_TEST%/app.exe"`:        32,
		filepath.Join(dir, "app, 2.ico"):        32,
		filepath.Join(dir, "app, 2.ico") + ",0": 32,
		filepath.Join(dir, "100% on.ico"):       32,
	} {
		t.Run(value, func(t *testing.T) {
			got, err := FromDisplayIcon(value)
			if err != nil {
				t.Fatal(err)
			}
			wantDrawn(t, got, side, side)
		})
	}
}

func TestFromDisplayIconRefusesWhatIsNoLocalFile(t *testing.T) {
	file := written(t, "app.ico", ico(picture{32, 32, bitmap(32, 32, true)}))
	if _, err := FromDisplayIcon(file); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(file))
	for name, value := range map[string]string{
		"nothing":            "",
		"only quotes":        `""`,
		"only an index":      ",0",
		"a missing file":     file + ".gone",
		"a missing index":    file + ",",
		"an unknown value":   "%ENDSTATE_NOT_SET%" + file,
		"a relative path":    "app.ico",
		"a share":            `\\server.invalid\share\app.ico`,
		"a share by slashes": "/" + file, // outside Windows, this name opens the file
		"a share as device":  `\\?\UNC\server.invalid\share\app.ico`,
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := FromDisplayIcon(value); err == nil {
				t.Errorf("%q gives an icon of %d bytes", value, len(got))
			}
		})
	}
}
