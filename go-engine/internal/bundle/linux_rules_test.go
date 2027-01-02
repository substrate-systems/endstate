// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// sampleOf gives one path that pattern names, and the folders that a "**" can stand for.
func sampleOf(pattern string) string {
	names := strings.Split(strings.ReplaceAll(pattern, `\`, "/"), "/")
	for i, name := range names {
		switch name {
		case "**":
			names[i] = "deep/er"
		default:
			names[i] = strings.NewReplacer("*", "some", "?", "x").Replace(name)
		}
	}
	return strings.Join(names, "/")
}

// homeForLinux gives the test an invented home without XDG folders of its own.
func homeForLinux(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a home folder of Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	return home
}

func writeSetting(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Everything that the rules of a module withhold or leave out on Windows stays out of a save on
// Linux too, at the same place below each declared folder of the whole catalogue. The samples
// come from the authored texts of Windows, so the test does not ask the form what it withholds.
func TestNoShippedRuleIsLostOnLinux(t *testing.T) {
	homeForLinux(t) // skips the whole test, and not only each app, on Windows
	const login, left, wanted = "LOGIN", "LEFT OUT", "a setting"
	catalog, problems, err := modules.GetCatalogWithDiagnostics("../../..")
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	logins, others, kept := 0, 0, 0
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		m := catalog[id]
		if m.SavedOn(modules.PlatformLinux) == nil {
			continue
		}
		t.Run(id, func(t *testing.T) {
			home := homeForLinux(t)
			form := *m.SavedOn(modules.PlatformLinux)
			capture := *form.Capture
			capture.Files = slices.Clone(capture.Files)
			for i := range capture.Files {
				capture.Files[i].IncludeGlobs = nil // so that only the rules can hold a file back
			}
			form.Capture = &capture
			for _, crossing := range m.Crossings(modules.PlatformLinux) {
				windows := modules.TargetPlace(crossing.File.Source)
				here := filepath.Join(home, strings.TrimPrefix(modules.TargetPlace(crossing.Place), "~/"))
				writeSetting(t, filepath.Join(here, "plain.txt"), wanted)
				if m.Secrets != nil {
					for _, pattern := range filesystemSecretPatterns(m.Secrets.Files) {
						sample := modules.TargetPlace(sampleOf(pattern))
						inside, below := strings.CutPrefix(strings.ToLower(sample), strings.ToLower(windows)+"/")
						if !below {
							continue
						}
						inside = sample[len(sample)-len(inside):]
						if path.Ext(inside) == "" {
							inside += "/inner.txt"
						}
						writeSetting(t, filepath.Join(here, inside), login)
						logins++
					}
				}
				for _, glob := range m.Capture.ExcludeGlobs {
					names := strings.Split(sampleOf(strings.TrimPrefix(strings.ReplaceAll(glob, `\`, "/"), "**/")), "/")
					for at := range names {
						inside := strings.Join(names[at:], "/")
						if matched, err := ConfigPathMatchesExcludeGlob(windows, inside, glob); err != nil || !matched {
							continue
						}
						if info, err := os.Stat(filepath.Join(here, inside)); err == nil && info.IsDir() {
							continue
						}
						if info, err := os.Lstat(filepath.Dir(filepath.Join(here, inside))); err == nil && !info.IsDir() {
							continue
						}
						writeSetting(t, filepath.Join(here, inside), left)
						others++
					}
				}
			}
			staging := t.TempDir()
			if _, _, err := CollectConfigFiles(&form, staging); err != nil {
				t.Fatal(err)
			}
			_ = filepath.WalkDir(staging, func(file string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				if data, _ := os.ReadFile(file); string(data) != wanted {
					t.Errorf("%s: the save has %s, which is %s", id, strings.TrimPrefix(file, staging), data)
				} else {
					kept++
				}
				return nil
			})
		})
	}
	if logins == 0 || others == 0 || kept == 0 {
		t.Errorf("%d logins, %d other files and %d saved files: the test shows nothing", logins, others, kept)
	}
	t.Logf("%d logins, %d left out, %d saved", logins, others, kept)
}

func TestWhatWindowsCanStore(t *testing.T) {
	for name, want := range map[string]bool{
		"night.tmTheme": true, "a folder/ä.ini": true, "console": true, "com10.ini": true, ".hidden": true, strings.Repeat("é", 255): true,
		"a:b": false, "a?": false, `a\b`: false, "end.": false, "end ": false, "x/aux.ini": false, "COM1": false, "nul .txt": false, "a\x01": false, strings.Repeat("a", 256): false,
	} {
		if StorableOnWindows(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}

// A save on Linux opens on Windows too, so it has no name that Windows cannot store and no two
// that differ only in case. It names each file that it leaves out for this.
func TestASaveOnLinuxOpensOnWindows(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("two names that differ only in case are one file there")
	}
	home := homeForLinux(t)
	catalog, _, err := modules.GetCatalogWithDiagnostics("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Night.tmTheme", "night.tmTheme", "a:b.tmTheme", "own/one.tmTheme", "own/aux.tmTheme", "Own/two.tmTheme"} {
		writeSetting(t, filepath.Join(home, ".config", "bat", "themes", name), name)
	}
	staged, left := t.TempDir(), []leftOut(nil)
	collected, _, err := collectConfigFiles(catalog["apps.bat"].SavedOn(modules.PlatformLinux), staged, nil, &left, nil, nil)
	if err != nil || !slices.Equal(collected, []string{"configs/bat/themes"}) {
		t.Fatalf("collected %v, %v", collected, err)
	}
	var files []string
	err = filepath.WalkDir(staged, func(file string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			name, _ := filepath.Rel(filepath.Join(staged, "configs", "bat"), file)
			files = append(files, filepath.ToSlash(name))
		}
		return err
	})
	if want := []string{"themes/Night.tmTheme", "themes/Own/two.tmTheme"}; err != nil || !slices.Equal(files, want) {
		t.Errorf("files %v, want %v (%v)", files, want, err)
	}
	warnings := strings.Join(leftOutWarnings(catalog["apps.bat"], left), "\n")
	for _, want := range []string{"themes/a:b.tmTheme of bat, because Windows cannot", "themes/night.tmTheme of bat, because its name differs only", "themes/own of bat, because its name differs only"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("nothing says %q:\n%s", want, warnings)
		}
	}
}
