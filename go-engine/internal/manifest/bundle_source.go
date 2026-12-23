// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// BundleManifestEntry is the archive-root path every capture bundle stores its
// manifest at. See the capture-bundle-zip contract.
const BundleManifestEntry = "manifest.jsonc"

// maxBundleManifestBytes caps what will be read out of an archive entry. A
// capture manifest is a list of apps and config lanes — tens of KB in practice.
// The cap keeps a hostile or corrupt archive from being decompressed into
// memory without bound (a zip entry can claim any uncompressed size).
const maxBundleManifestBytes = 64 << 20 // 64 MiB

// BundleExt is the first-class extension for Endstate capture bundles and the
// one capture writes by default. The file is still an ordinary zip container —
// renaming it to .zip and opening it in any archiver is a supported, deliberate
// property, not an accident.
const BundleExt = ".endstate"

// LegacyBundleExt is the extension capture wrote before .endstate existed.
// Every bundle ever written with it must keep loading, permanently: this is a
// naming change, not a format change.
const LegacyBundleExt = ".zip"

// BundleExtensions lists every extension that names a capture bundle, most
// preferred first. This is the single source of truth for "what does a bundle
// look like from the outside" — extend this rather than adding another
// comparison somewhere else.
var BundleExtensions = []string{BundleExt, LegacyBundleExt}

// IsBundlePath reports whether path names a capture bundle rather than a
// manifest file. Extension-based on purpose: the caller is choosing how to read
// a path the user supplied, before anything has been opened. Matching is
// case-insensitive.
func IsBundlePath(path string) bool {
	ext := filepath.Ext(path)
	for _, candidate := range BundleExtensions {
		if strings.EqualFold(ext, candidate) {
			return true
		}
	}
	return false
}

// LoadManifestOrBundle loads a manifest from either a manifest file or a
// capture bundle (.endstate, or the legacy .zip).
//
// A bundle carries manifest.jsonc at its archive root, which makes it a
// complete source for anything that only reads the manifest — verify, and the
// scheduled drift check that runs verify. Before this, a bundle could never be
// a schedule baseline: the loader parses raw JSONC only, so the GUI had to
// side-write a `<bundle>.zip.manifest.jsonc` next to every saved bundle purely
// to give the scheduler something it could read. That sidecar is a second file
// to keep paired with the first, and renaming or moving the bundle silently
// orphans it.
//
// Payloads are deliberately NOT extracted. Commands that need bundle contents
// (restore) must keep unpacking the bundle themselves; this is for readers of
// the manifest alone.
func LoadManifestOrBundle(path string) (*Manifest, error) {
	if !IsBundlePath(path) {
		return LoadManifest(path)
	}

	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", path, err)
	}
	defer archive.Close()
	data, err := readBundleEntry(&archive.Reader, path, BundleManifestEntry)
	if err != nil {
		return nil, err
	}
	var meta struct {
		OS string `json:"os"`
	}
	raw, err := readBundleEntry(&archive.Reader, path, "metadata.json")
	if err != nil {
		return nil, err
	}
	if raw != nil && json.Unmarshal(raw, &meta) != nil {
		return nil, fmt.Errorf("%w: malformed capture metadata", ErrValidation)
	}
	return parseManifest(data, path, nil, 0, true, nil, false, &meta.OS)
}

// LoadExtractedCapture applies the same constraints after rebuild unpacks a bundle.
func LoadExtractedCapture(path, sourceOS string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseManifest(data, path, nil, 0, true, nil, false, &sourceOS)
}

// ReadBundleManifest returns the raw bytes of manifest.jsonc from a capture
// bundle, without unpacking anything else.
func ReadBundleManifest(bundlePath string) ([]byte, error) {
	archive, err := zip.OpenReader(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", bundlePath, err)
	}
	defer func() { _ = archive.Close() }()

	return readBundleEntry(&archive.Reader, bundlePath, BundleManifestEntry)
}

// BundleHasFolder returns a check whether a path relative to the bundle is a folder in it.
// The check compares the paths that an extraction gives, and extracts nothing.
func BundleHasFolder(bundlePath string) (func(path string) bool, error) {
	archive, err := zip.OpenReader(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", bundlePath, err)
	}
	defer func() { _ = archive.Close() }()

	key := func(path string) string { // the path below the folder of the extraction
		if runtime.GOOS != "linux" {
			path = strings.ToLower(path) // the extracted files are found in any case
		}
		return safepath.TrimWindowsNames(filepath.Join(".", path))
	}
	names := make([]string, 0, len(archive.File))
	for _, file := range archive.File {
		name := key(file.Name)
		if file.FileInfo().IsDir() {
			name += string(filepath.Separator)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return func(path string) bool {
		name := key(path)
		below := name + string(filepath.Separator)
		at, _ := slices.BinarySearch(names, below)
		if name == "." || at < len(names) && strings.HasPrefix(names[at], below) {
			return true
		}
		// macOS finds a name also when its accents are written in another way. So a name
		// that is no file here can be a folder there.
		if runtime.GOOS == "darwin" && strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
			_, isFile := slices.BinarySearch(names, name)
			return !isFile
		}
		return false
	}, nil
}

// CheckExtractedBundle refuses an extraction whose manifest or metadata is not the one that
// the readers of the archive get. Two entries can have different names for one file.
func CheckExtractedBundle(bundlePath, dir string) error {
	archive, err := zip.OpenReader(bundlePath)
	if err != nil {
		return fmt.Errorf("manifest: cannot read bundle %q: %w", bundlePath, err)
	}
	defer func() { _ = archive.Close() }()
	for _, name := range []string{BundleManifestEntry, "metadata.json"} {
		want, err := readBundleEntry(&archive.Reader, bundlePath, name)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if (want == nil) != (err != nil) || !bytes.Equal(got, want) {
			return fmt.Errorf("%w: the bundle has more than one %s", ErrValidation, name)
		}
	}
	return nil
}

func readBundleEntry(archive *zip.Reader, bundlePath, entryName string) ([]byte, error) {
	var found *zip.File
	for _, file := range archive.File {
		// Compare on the normalized archive path so a bundle written with
		// backslashes still resolves, and so only the ROOT entry matches — a
		// nested configs/.../manifest.jsonc must never be mistaken for it.
		name := path.Clean(strings.ReplaceAll(file.Name, `\`, "/"))
		if name != entryName {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("%w: duplicate %s", ErrValidation, entryName)
		}
		found = file
	}
	if found == nil {
		if entryName == BundleManifestEntry {
			return nil, fmt.Errorf("manifest: bundle %q has no %s at its archive root", bundlePath, entryName)
		}
		return nil, nil
	}
	entry, err := found.Open()
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read %s in bundle %q: %w", entryName, bundlePath, err)
	}
	defer func() { _ = entry.Close() }()

	data, err := io.ReadAll(io.LimitReader(entry, maxBundleManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read %s in bundle %q: %w", entryName, bundlePath, err)
	}
	if len(data) > maxBundleManifestBytes {
		return nil, fmt.Errorf("manifest: %s in bundle %q exceeds %d bytes", entryName, bundlePath, maxBundleManifestBytes)
	}
	return data, nil
}
