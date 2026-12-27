// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The count of the bytes that come out has the last word, not the sizes in the archive.
func TestCopyBundleEntryCountsWhatComesOut(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	entry, err := archive.Create("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(bytes.Repeat([]byte("a"), 100)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data.Bytes()), int64(data.Len()))
	if err != nil {
		t.Fatal(err)
	}

	left := uint64(150)
	var out bytes.Buffer
	if err := CopyBundleEntry(&out, reader.File[0], &left); err != nil || out.Len() != 100 || left != 50 {
		t.Errorf("first copy: %v, %d bytes, %d left", err, out.Len(), left)
	}
	out.Reset()
	if err := CopyBundleEntry(&out, reader.File[0], &left); !errors.Is(err, ErrBundleDamaged) || out.Len() > 51 {
		t.Errorf("second copy: %v, %d bytes", err, out.Len())
	}
}

// A manifest is read into memory, so it has a limit of its own.
func TestABundleWithAnEnormousManifestIsRefused(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	if _, err := archive.CreateRaw(&zip.FileHeader{Name: BundleManifestEntry, UncompressedSize64: MaxManifestBytes + 1}); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "setup.endstate")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifestOrBundle(path); !errors.Is(err, ErrBundleDamaged) {
		t.Errorf("error = %v, want ErrBundleDamaged", err)
	}
}

// No extraction can use these names, and each reader says so before it does any work on them.
func TestABundleWithAnUnusableNameIsRefused(t *testing.T) {
	names := map[string]string{
		"too long":                strings.Repeat("a/", maxEntryName/2) + "a",
		"the longest in a zip":    strings.Repeat("a/", 32_767) + "a",
		"too deep":                strings.Repeat("a/", maxEntryDepth) + "a",
		"a file name too long":    "configs/" + strings.Repeat("a", maxFileName+1),
		"too long in UTF-16":      "configs/" + strings.Repeat("\U0001F600", 128),
		"with a character for no": "configs/a\x00b",
		"outside":                 "configs/../../a",
		"without a name":          "configs/..",
	}
	for name, path := range names {
		bundle := writeEntries(t, entry{"manifest.jsonc", `{"version":1,"apps":[]}`}, entry{path, ""})
		if _, err := OpenBundle(bundle); !errors.Is(err, ErrBundleDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, path := range map[string]string{
		"deep":                   strings.Repeat("a/", maxEntryDepth-1) + "a",
		"long":                   strings.Repeat(strings.Repeat("a", 255)+"/", 11) + "a",
		"long name":              "configs/" + strings.Repeat("a", maxFileName),
		"255 letters, 765 bytes": "configs/" + strings.Repeat("\u4e2d", maxFileName), // on every system, whatever it can store
	} {
		archive, err := OpenBundle(writeEntries(t, entry{path, ""}))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		_ = archive.Close()
	}
}

// A short list of entries can name far more folders, and an extraction makes each of them.
func TestTheFoldersThatAnEntryNeedsAreCounted(t *testing.T) {
	before := BundleLimits
	t.Cleanup(func() { BundleLimits = before })
	path := writeEntries(t, entry{"manifest.jsonc", ""}, entry{"a/b/c/one", ""}, entry{"a/b/c/two", ""}, entry{"a/b/d/", ""}, entry{"a/b/", ""})
	const files, folders = 3, 4
	BundleLimits.Entries = files + folders
	archive, err := OpenBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	if archive.Objects != files+folders {
		t.Errorf("objects = %d", archive.Objects)
	}
	_ = archive.Close()
	BundleLimits.Entries--
	if _, err := OpenBundle(path); !errors.Is(err, ErrBundleDamaged) {
		t.Errorf("over the limit: %v", err)
	}
}

// Each entry would be read once, so entries that share content are more work than the file.
func TestEntriesThatShareContentAreRefused(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for i := range 3 {
		if _, err := archive.CreateRaw(&zip.FileHeader{Name: fmt.Sprint(i), CompressedSize64: 400}); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.SetComment(strings.Repeat("a", 500)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "setup.endstate")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBundle(path); !errors.Is(err, ErrBundleDamaged) || !strings.Contains(err.Error(), "more content than the file") {
		t.Errorf("error = %v, want ErrBundleDamaged", err)
	}
}

// The list of the entries is read into memory before anything can be counted.
func TestTheListOfEntriesHasALimit(t *testing.T) {
	reader := &directoryReader{file: openTestFile(t, "0123456789"), left: 8}
	if _, err := reader.ReadAt(make([]byte, 8), 0); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if _, err := reader.ReadAt(make([]byte, 1), 0); !errors.Is(err, ErrBundleDamaged) {
		t.Errorf("over the limit: %v", err)
	}
	reader.opened = true
	if _, err := reader.ReadAt(make([]byte, 10), 0); err != nil {
		t.Errorf("content: %v", err)
	}
}

func openTestFile(t *testing.T, content string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func TestABundleIndexFindsPathsAndReadsFiles(t *testing.T) {
	index, err := IndexBundle(writeEntries(t, entry{"manifest.jsonc", "{}"}, entry{"configs/a/one", "1"}, entry{"configs/b/", ""}))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"configs": true, "./configs/a": true, "configs/a/one": true, "configs/b": true, "configs/c": false, "one": false} {
		if index.Holds(path) != want {
			t.Errorf("Holds(%q) = %v", path, !want)
		}
	}
	for range 2 {
		if data, err := index.ReadFile("./configs/a/one"); err != nil || string(data) != "1" {
			t.Errorf("content = %q, %v", data, err)
		}
	}
	for _, path := range []string{"configs", "configs/c"} {
		if _, err := index.ReadFile(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// "configs/a-b" and "configs/a.b" sort between "configs/a" and what lies below it.
func TestABundleIndexGivesTheFilesBelowAFolder(t *testing.T) {
	index, err := IndexBundle(writeEntries(t, entry{"manifest.jsonc", "{}"}, entry{"configs/a/one", "1"}, entry{"configs/a/In/Two.Txt", "22"},
		entry{"configs/a-b", "no"}, entry{"configs/a.b/three", "no"}, entry{"configs/a0/four", "no"}, entry{"configs/b/", ""}))
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]map[string]int64{"configs/a": {"one": 1, "In/Two.Txt": 2}, "./configs/a": {"one": 1, "In/Two.Txt": 2},
		"configs/a/one": {"": 1}, "configs/b": {}, "configs/c": {}, "configs/a0": {"four": 2}} {
		got := map[string]int64{}
		index.Files(folder, func(inside string, size int64) bool { got[inside] = size; return true })
		if !maps.Equal(got, want) {
			t.Errorf("files below %q = %v, want %v", folder, got, want)
		}
	}
	calls := 0
	index.Files("configs/a", func(string, int64) bool { calls++; return false })
	if calls != 1 {
		t.Errorf("%d calls after the first one said stop", calls)
	}
}

// A file that cannot be opened is not damaged.
func TestAMissingBundleIsNotDamaged(t *testing.T) {
	_, err := OpenBundle(filepath.Join(t.TempDir(), "setup.endstate"))
	if !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrBundleDamaged) {
		t.Errorf("error = %v", err)
	}
}
