// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// Every command that opens a setup file finds the manifest and the metadata under each name
// that an extraction gives to them, and refuses a file that holds two of one.
func TestEveryCommandFindsTheManifestOfASetupFile(t *testing.T) {
	const setup = `{"version": 1, "name": "demo", "apps": []}`
	const metadata = `{"os": "linux"}`
	one := map[string][][2]string{
		"plain":              {{"manifest.jsonc", setup}, {"metadata.json", metadata}},
		"rooted manifest":    {{"/manifest.jsonc", setup}, {"metadata.json", metadata}},
		"rooted metadata":    {{"manifest.jsonc", setup}, {"/metadata.json", metadata}},
		"backslash metadata": {{"manifest.jsonc", setup}, {`.\metadata.json`, metadata}},
	}
	two := map[string][][2]string{
		"two manifests": {{"manifest.jsonc", setup}, {"/manifest.jsonc", setup}, {"metadata.json", metadata}},
		"two metadata":  {{"manifest.jsonc", setup}, {"metadata.json", metadata}, {`.\metadata.json`, metadata}},
	}
	commands := map[string]func(path string) *envelope.Error{
		"plan": func(path string) *envelope.Error { _, err := RunPlan(PlanFlags{Manifest: path}); return err },
		"preview": func(path string) *envelope.Error {
			_, err := RunApply(ApplyFlags{Manifest: path, DryRun: true})
			return err
		},
		"apply":   func(path string) *envelope.Error { _, err := RunApply(ApplyFlags{Manifest: path}); return err },
		"verify":  func(path string) *envelope.Error { _, err := RunVerify(VerifyFlags{Manifest: path}); return err },
		"restore": func(path string) *envelope.Error { _, err := RunRestore(RestoreFlags{Manifest: path}); return err },
		"rebuild": func(path string) *envelope.Error {
			_, err := RunRebuild(RebuildFlags{From: path, Confirm: true})
			return err
		},
		"export-config": func(path string) *envelope.Error {
			_, err := RunExport(ExportFlags{Manifest: path, Export: filepath.Join(filepath.Dir(path), "export")})
			return err
		},
		"validate-export": func(path string) *envelope.Error {
			_, err := RunValidateExport(ValidateExportFlags{Manifest: path, Export: filepath.Dir(path)})
			return err
		},
	}
	for command, run := range commands {
		check := func(name string, entries [][2]string, want bool) {
			t.Run(command+"/"+name, func(t *testing.T) {
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				placeOnHostOS(t, "linux")
				path := filepath.Join(t.TempDir(), "setup.endstate")
				writeSetupFile(t, path, entries)
				withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, func() {
					err := run(path)
					if want && err != nil {
						t.Errorf("%s refuses it: %+v", command, err)
					}
					if !want && (err == nil || !strings.Contains(err.Message, "two entries")) {
						t.Errorf("%s gives %+v, want an error that names the two entries", command, err)
					}
				})
			})
		}
		for name, entries := range one {
			check(name, entries, true)
		}
		for name, entries := range two {
			check(name, entries, false)
		}
	}
}

func writeSetupFile(t *testing.T, path string, entries [][2]string) {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, entry := range entries {
		member, err := archive.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
