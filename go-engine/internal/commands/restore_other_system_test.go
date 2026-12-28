// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// saveNamingWindows is a save from Windows: a module with a place on Linux, one without, and an entry
// of the person. It names its system or not.
func saveNamingWindows(t *testing.T, name string, namesSystem bool) string {
	t.Helper()
	system, metadata := "", "{}"
	if namesSystem {
		system, metadata = `"captureOs": "windows",`, `{ "os": "windows" }`
	}
	folder := filepath.Join(t.TempDir(), "saved")
	writeTree(t, folder, map[string]string{
		"manifest.jsonc": `{ "version": 1, ` + system + ` "name": "saved", "apps": [], "restore": [
			{ "type": "copy", "source": "./configs/obsidian/obsidian.json", "target": "%APPDATA%\\obsidian\\obsidian.json", "backup": true, "optional": true, "fromModule": "apps.obsidian" },
			{ "type": "copy", "source": "./configs/libreoffice/autotext", "target": "%APPDATA%\\LibreOffice\\4\\user\\autotext", "backup": true, "optional": true, "fromModule": "apps.libreoffice" },
			{ "type": "copy", "source": "./own.ini", "target": "%APPDATA%\\Own\\own.ini" } ],
			"verify": [ { "type": "file-exists", "path": "%APPDATA%\\Own\\own.ini" } ] }`,
		"metadata.json":                            metadata,
		"configs/obsidian/obsidian.json":           "saved",
		"configs/libreoffice/autotext/mytexts.bau": "saved",
		"own.ini": "saved",
	})
	switch name {
	case "archive":
		return zipFolder(t, folder)
	case "unpacked":
		return filepath.Join(folder, "manifest.jsonc")
	}
	plain := filepath.Join(folder, "setup.jsonc")
	if err := errors.Join(os.Rename(filepath.Join(folder, "manifest.jsonc"), plain), os.Remove(filepath.Join(folder, "metadata.json"))); err != nil {
		t.Fatal(err)
	}
	return plain
}

// A save from Windows restores on Linux what has a place there, and says what has none. Nothing is
// written under a name of Windows.
func TestRestoreAdaptsASaveFromWindows(t *testing.T) {
	for _, shape := range []string{"archive", "unpacked", "plain"} {
		for _, namesSystem := range []bool{false, true} {
			for _, dryRun := range []bool{true, false} {
				t.Run(shape+map[bool]string{true: ", names Windows", false: ", names no system"}[namesSystem]+map[bool]string{true: ", preview"}[dryRun], func(t *testing.T) {
					save := saveNamingWindows(t, shape, namesSystem)
					inventedHome(t)
					home := computerOf(t, "linux")
					placeOnHostOS(t, "linux")
					useWholeCatalogue(t)
					here := t.TempDir()
					t.Chdir(here)

					raw, envErr := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true, DryRun: dryRun})
					if envErr != nil {
						t.Fatalf("restore: %+v", envErr)
					}
					data := raw.(*RestoreData)
					results, warnings, files := []string{}, []string{}, map[string]string{}
					for _, result := range data.Results {
						results = append(results, belowFolder(result.Target, home)+" "+result.Status)
					}
					for _, warning := range data.Warnings {
						warnings = append(warnings, warning.Code+": "+warning.Message)
					}
					wantResults, wantFiles := []string{".var/app/md.obsidian.Obsidian/config/obsidian/obsidian.json restored"}, map[string]string{".var/app/md.obsidian.Obsidian/config/obsidian/obsidian.json": "saved"}
					office := "config_not_carried: restore does not look which apps are on this computer, so it does not write the settings files from Windows of LibreOffice. " +
						map[bool]string{true: "rebuild", false: "apply"}[shape == "archive"] + " finds the app and brings them to Linux."
					wantWarnings := []string{
						"config_not_carried: Entries of the setup that are only for Windows and do not come to Linux: 1.",
						office,
					}
					if namesSystem {
						wantResults, wantWarnings = []string{}, []string{
							"config_not_carried: Endstate cannot bring the settings files of Obsidian to Linux, so they stay in the save.",
							"config_not_carried: The setup's own checks and Home Manager configuration are for the old computer and do not come to this system.",
							"config_not_carried: Entries of the setup that are for the old computer, belong to no app and do not come to Linux: 1.",
							office,
						}
					}
					if namesSystem || dryRun {
						wantFiles = map[string]string{}
					}
					for name, content := range readTree(t, home) {
						if !strings.Contains(name, "endstate") { // its own records
							files[name] = content
						}
					}
					if !slices.Equal(results, wantResults) || !slices.Equal(warnings, wantWarnings) || !maps.Equal(files, wantFiles) {
						t.Errorf("results %q, want %q\nwarnings %q, want %q\nfiles %v, want %v", results, wantResults, warnings, wantWarnings, files, wantFiles)
					}
					if left := readTree(t, here); len(left) != 0 {
						t.Errorf("the current folder has %v", left)
					}
				})
			}
		}
	}
}

// A person can stop a run that waits, so nothing is unpacked before the wait ends.
func TestASaveIsUnpackedAfterTheWait(t *testing.T) {
	for name, run := range map[string]func(save string) *envelope.Error{
		"restore": func(save string) *envelope.Error {
			_, err := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true, Events: "jsonl"})
			return err
		},
		"rebuild": func(save string) *envelope.Error {
			_, err := RunRebuild(RebuildFlags{From: save, Confirm: true, Events: "jsonl"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			save := savedLibreOffice(t, "save.endstate")
			freshProfileOfLibreOffice(t)
			lock := ownPackageManagerLock(t)
			another := holdPackageManagers(t, lock)
			lines := captureEvents(t)
			extract, unpacked := extractRebuildBundleFn, make(chan struct{}, 9)
			t.Cleanup(func() { extractRebuildBundleFn = extract })
			extractRebuildBundleFn = func(path string) (string, error) {
				unpacked <- struct{}{}
				return extract(path)
			}
			withMockDriver(&mockDriver{}, func() {
				ended := make(chan *envelope.Error, 1)
				go func() { ended <- run(save) }()
				if first, second := lines.next(t), lines.next(t); !strings.HasPrefix(first, "phase ") || second != "waiting package-managers" {
					t.Errorf("events = %q, %q", first, second)
				}
				select {
				case <-unpacked:
					t.Error("the save is unpacked while the run waits")
				case <-time.After(aMoment):
				}
				another()
				if err := <-ended; err != nil {
					t.Fatalf("after the other run: %+v", err)
				}
				if len(unpacked) == 0 {
					t.Error("the save was not unpacked, so this proves nothing")
				}
			})
		})
	}
}

// Without --enable-restore there is nothing to wait for and nothing to unpack.
func TestRestoreThatIsOffDoesNotWaitOrUnpack(t *testing.T) {
	generations, err := filepath.Abs(filepath.Join("..", "..", "testdata", "config-generations", "bundles", "generation-v2"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		save    func() string
		refuses bool
	}{
		"modules": {save: func() string { return savedLibreOffice(t, "save.endstate") }},
		"sets":    {save: func() string { return zipFolder(t, generations) }, refuses: true},
	} {
		t.Run(name, func(t *testing.T) {
			save := c.save()
			freshProfileOfLibreOffice(t)
			holdPackageManagers(t, ownPackageManagerLock(t))
			extract := extractRebuildBundleFn
			t.Cleanup(func() { extractRebuildBundleFn = extract })
			extractRebuildBundleFn = func(string) (string, error) {
				t.Error("the save is unpacked")
				return "", errors.New("not here")
			}
			type answered struct {
				data interface{}
				err  *envelope.Error
			}
			ended := make(chan answered, 1)
			go func() {
				data, err := RunRestore(RestoreFlags{Manifest: save})
				ended <- answered{data, err}
			}()
			select {
			case got := <-ended:
				if c.refuses {
					if got.err == nil || got.err.Code != envelope.ErrRestoreFailed || got.err.Message != "Restore entries found but --enable-restore not specified." {
						t.Errorf("error = %+v", got.err)
					}
					return
				}
				if got.err != nil {
					t.Fatalf("error = %+v", got.err)
				}
				want := []string{"apps.libreoffice legacy_unverified skipped restore_not_enabled"}
				if rows := savedResolutions(got.data.(*RestoreData).ConfigResultFields); !slices.Equal(rows, want) {
					t.Errorf("rows = %q, want %q", rows, want)
				}
			case <-time.After(longEnough):
				t.Fatal("it waits")
			}
		})
	}
}
