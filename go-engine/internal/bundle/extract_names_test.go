// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func writeArchive(t *testing.T, entries ...[2]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setup.endstate")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, entry := range entries {
		w, err := archive.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// The manifest and the metadata that an extraction holds are those that a reader of the
// archive gets, or the bundle is refused.
func TestExtractBundleHoldsWhatAReaderGets(t *testing.T) {
	const one, two = `{"version":1,"name":"one","apps":[]}`, `{"version":1,"name":"two","apps":[]}`
	for name, entries := range map[string][][2]string{
		"manifest":                      {{"manifest.jsonc", one}, {"/manifest.jsonc", two}},
		"metadata":                      {{"manifest.jsonc", one}, {"metadata.json", `{"os":"linux"}`}, {"//metadata.json", `{"os":"windows"}`}},
		"only one name of the metadata": {{"manifest.jsonc", one}, {"/metadata.json", `{"os":"windows"}`}},
	} {
		if extracted, err := ExtractBundle(writeArchive(t, entries...)); err == nil {
			_ = os.RemoveAll(filepath.Dir(extracted))
			t.Errorf("%s: want an error", name)
		}
	}
	// Two names that differ in case are two files on Linux and one elsewhere.
	path := writeArchive(t, [2]string{"manifest.jsonc", one}, [2]string{"MANIFEST.JSONC", two}, [2]string{"configs/a", "a"}, [2]string{"configs/A", "A"})
	if extracted, err := ExtractBundle(path); err == nil {
		defer func() { _ = os.RemoveAll(filepath.Dir(extracted)) }()
		if data, err := os.ReadFile(extracted); err != nil || string(data) != one {
			t.Errorf("manifest = %q, %v", data, err)
		}
	}
	// Payload files with such names do not stop a bundle.
	extracted, err := ExtractBundle(writeArchive(t, [2]string{"manifest.jsonc", one}, [2]string{"configs/a", "a"}, [2]string{"configs/A", "A"}))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Dir(extracted))
}

// BundleHasFolder sees the folders that an extraction makes.
func TestBundleHasFolderAgreesWithTheExtraction(t *testing.T) {
	for _, name := range []string{"own/themes/a", "/own/themes/a", "own//themes/a", "./own/themes/a", "own/themes./a", "own/themes /a", "own/Themes/a", "own/themes"} {
		path := writeArchive(t, [2]string{"manifest.jsonc", `{"version":1,"name":"one","apps":[]}`}, [2]string{name, "a"})
		extracted, err := ExtractBundle(path)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		info, statErr := os.Stat(filepath.Join(filepath.Dir(extracted), "own", "themes"))
		want := statErr == nil && info.IsDir()
		_ = os.RemoveAll(filepath.Dir(extracted))
		isFolder, err := manifest.BundleHasFolder(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := isFolder(filepath.Join("own", "themes")); got != want {
			t.Errorf("%q: folder = %t, the extraction makes one: %t", name, got, want)
		}
	}
}
