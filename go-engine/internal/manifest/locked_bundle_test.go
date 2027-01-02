// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

func TestCheckBundleReadsAnOpenContent(t *testing.T) {
	entries := func(more map[string]string) []byte {
		data, err := os.ReadFile(writeBundle(t, more))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	limit := BundleLimits.Entries
	t.Cleanup(func() { BundleLimits.Entries = limit })
	BundleLimits.Entries = 2
	for _, test := range []struct {
		name    string
		content []byte
		want    error // errAny for an error without a kind of its own
	}{
		{"a save", entries(map[string]string{"manifest.jsonc": bundleFixtureManifest, "metadata.json": "{}"}), nil},
		{"a save of a newer Endstate", entries(map[string]string{"manifest.jsonc": `{"version": 99}`}), nil},
		{"no ZIP", []byte("a holiday photo"), ErrBundleDamaged},
		{"nothing", nil, ErrBundleDamaged},
		{"a ZIP without a manifest", entries(map[string]string{"photo.txt": "beach"}), errAny},
		{"two manifests", entries(map[string]string{"manifest.jsonc": bundleFixtureManifest, "./manifest.jsonc": bundleFixtureManifest}), ErrBundleEntries},
		{"over the limit", entries(map[string]string{"manifest.jsonc": bundleFixtureManifest, "a": "", "b": ""}), ErrBundleDamaged},
	} {
		err := CheckBundle(bytes.NewReader(test.content), int64(len(test.content)))
		if !errors.Is(err, test.want) && (test.want != errAny || err == nil) {
			t.Errorf("%s: %v, want %v", test.name, err, test.want)
		}
	}
}

var errAny = errors.New("any error")

// The name says nothing about a lock, so each reader looks at the first line.
func TestAReaderKnowsALockedSaveUnderEachName(t *testing.T) {
	for _, name := range []string{"save.endstate", "save.zip", "save.jsonc", "save"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("age-encryption.org/v1\n-> scrypt invented 18\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !IsLockedSave(path) {
			t.Errorf("%s: not known as locked", name)
		}
		for reader, read := range map[string]func() error{
			"LoadManifestOrBundle": func() error { _, err := LoadManifestOrBundle(path); return err },
			"LoadManifest":         func() error { _, err := LoadManifest(path); return err },
			"OpenBundle":           func() error { _, err := OpenBundle(path); return err },
			"LoadExtractedCapture": func() error { _, err := LoadExtractedCapture(path, "linux"); return err },
		} {
			if err := read(); !errors.Is(err, lockedsave.ErrLocked) {
				t.Errorf("%s of %s: %v, want %v", reader, name, err, lockedsave.ErrLocked)
			}
		}
	}
	folder := t.TempDir()
	if IsLockedSave(folder) || IsLockedSave(filepath.Join(folder, "missing")) || IsLockedSave(writeBundle(t, map[string]string{"manifest.jsonc": "{}"})) {
		t.Error("something else counts as locked")
	}
}
