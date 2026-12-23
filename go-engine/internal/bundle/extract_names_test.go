// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
// archive gets, whatever the names of the entries look like.
func TestExtractBundleHoldsWhatAReaderGets(t *testing.T) {
	const one, two = `{"version":1,"name":"one","apps":[]}`, `{"version":1,"name":"two","apps":[]}`
	const linux, windows = `{"os":"linux"}`, `{"os":"windows"}`
	for _, tt := range []struct {
		entries  [][2]string
		metadata string
	}{
		{entries: [][2]string{{"manifest.jsonc", one}}},
		{entries: [][2]string{{"/manifest.jsonc", one}}},
		{entries: [][2]string{{`.\manifest.jsonc`, one}, {`.\metadata.json`, linux}}, metadata: linux},
		{entries: [][2]string{{"manifest.jsonc", one}, {"/metadata.json", linux}}, metadata: linux},
		{entries: [][2]string{{"configs/../manifest.jsonc", one}}},
		{entries: [][2]string{{"manifest.jsonc", one}, {"configs/manifest.jsonc", two}, {"configs/metadata.json", windows}}},
		{entries: [][2]string{{"manifest.jsonc", one}, {"metadata.json/x", windows}}},
		{entries: [][2]string{{"manifest.jsonc", one}, {"configs/a", "a"}, {"configs/A", "A"}}},
	} {
		path := writeArchive(t, tt.entries...)
		if mf, err := manifest.LoadManifestOrBundle(path); err != nil || mf.Name != "one" {
			t.Errorf("%v: the reader gets %+v, %v", tt.entries, mf, err)
		}
		extracted, err := ExtractBundle(path)
		if err != nil {
			t.Errorf("%v: %v", tt.entries, err)
			continue
		}
		if data, err := os.ReadFile(extracted); err != nil || string(data) != one {
			t.Errorf("%v: manifest = %q, %v", tt.entries, data, err)
		}
		if data, _ := os.ReadFile(filepath.Join(filepath.Dir(extracted), "metadata.json")); string(data) != tt.metadata {
			t.Errorf("%v: metadata = %q, want %q", tt.entries, data, tt.metadata)
		}
		_ = os.RemoveAll(filepath.Dir(extracted))
	}

	refused := [][][2]string{
		{{"manifest.jsonc", one}, {"/manifest.jsonc", two}},
		{{"/manifest.jsonc", two}, {"manifest.jsonc", one}},
		{{"manifest.jsonc", one}, {"manifest.jsonc", one}},
		{{"manifest.jsonc", one}, {"metadata.json", linux}, {"//metadata.json", windows}},
		{{"manifest.jsonc", one}, {`.\metadata.json`, linux}, {"/metadata.json", windows}},
	}
	if runtime.GOOS == "windows" {
		refused = append(refused, [][2]string{{"manifest.jsonc", one}, {"configs/.. /a", "a"}}, [][2]string{{"... /a", "a"}, {"manifest.jsonc", one}})
	}
	for _, entries := range refused {
		path := writeArchive(t, entries...)
		if _, err := manifest.LoadManifestOrBundle(path); !errors.Is(err, manifest.ErrBundleEntries) {
			t.Errorf("%v: the reader gives %v, want ErrBundleEntries", entries, err)
		}
		extracted, err := ExtractBundle(path)
		if err == nil {
			_ = os.RemoveAll(filepath.Dir(extracted))
		}
		if !errors.Is(err, manifest.ErrBundleEntries) {
			t.Errorf("%v: the extraction gives %v, want ErrBundleEntries", entries, err)
		}
	}
}

// Two names that differ in case are two files on Linux and one file elsewhere.
func TestExtractBundleWithTwoNamesThatDifferInCase(t *testing.T) {
	const one, two = `{"version":1,"name":"one","apps":[]}`, `{"version":1,"name":"two","apps":[]}`
	path := writeArchive(t, [2]string{"manifest.jsonc", one}, [2]string{"MANIFEST.JSONC", two})
	mf, readErr := manifest.LoadManifestOrBundle(path)
	extracted, err := ExtractBundle(path)
	if err == nil {
		defer func() { _ = os.RemoveAll(filepath.Dir(extracted)) }()
	}
	if runtime.GOOS != "linux" {
		if !errors.Is(readErr, manifest.ErrBundleEntries) || !errors.Is(err, manifest.ErrBundleEntries) {
			t.Errorf("reader: %v, extraction: %v; want ErrBundleEntries", readErr, err)
		}
		return
	}
	if readErr != nil || mf.Name != "one" || err != nil {
		t.Fatalf("reader: %+v, %v; extraction: %v", mf, readErr, err)
	}
	if data, err := os.ReadFile(extracted); err != nil || string(data) != one {
		t.Errorf("manifest = %q, %v", data, err)
	}
}

// BundleHasFolder sees the folders that an extraction makes.
func TestBundleHasFolderAgreesWithTheExtraction(t *testing.T) {
	for _, name := range []string{"own/themes/a", "/own/themes/a", "own//themes/a", "./own/themes/a", "own/themes./a", "own/themes /a", "own/Themes/a", `own\themes\a`, "own/themes"} {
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
