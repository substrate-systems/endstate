// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// BundleManifestEntry is the archive-root path every capture bundle stores its
// manifest at. See the capture-bundle-zip contract.
const BundleManifestEntry = "manifest.jsonc"

// ErrBundleEntries is the error of a bundle whose entries give more than one manifest or
// more than one metadata file, or have a name that Windows cannot give to a file.
var ErrBundleEntries = fmt.Errorf("%w", ErrValidation)

// maxBundleFileBytes limits a file of a bundle that a command reads into memory.
const maxBundleFileBytes = 64 << 20

// MaxMetadataBytes limits the metadata of a bundle. It names each file that a save left out or that a shared
// setup could not read: maxManifestRows of them have room for 200 bytes each.
const MaxMetadataBytes = 16 << 20

// rootEntryLimits are the limits for the manifest and the metadata of a bundle. manifest_limits.go
// has the reason for the first one.
var rootEntryLimits = map[string]uint64{BundleManifestEntry: MaxManifestBytes, bundleMetadataEntry: MaxMetadataBytes}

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

	archive, err := OpenBundle(path)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	return archive.LoadManifest()
}

// LoadManifest reads the manifest of the bundle. It refuses one whose settings together write
// more than the limits. A bundle has only its own files, so files for Home Manager from elsewhere stay
// out of what it gives.
func (b *Bundle) LoadManifest() (*Manifest, error) {
	path := b.path()
	data, err := readBundleEntry(b.Reader, path, BundleManifestEntry)
	if err != nil {
		return nil, err
	}
	var meta struct {
		OS string `json:"os"`
	}
	raw, err := readBundleEntry(b.Reader, path, bundleMetadataEntry)
	if err != nil {
		return nil, err
	}
	var loaded *Manifest
	if raw != nil && json.Unmarshal(raw, &meta) != nil {
		err = fmt.Errorf("%w: malformed capture metadata", ErrValidation)
	} else {
		loaded, err = parseManifest(data, path, nil, 0, true, nil, false, &meta.OS)
	}
	if err != nil {
		// Without the metadata the unpacked manifest can be valid, so it has the limits here too.
		if alone, invalid := parseManifest(data, path, nil, 0, true, nil, false, new(string)); invalid == nil {
			alone.LeaveOutHomeSources(SourceLeavesBundle)
			over := b.checkRestores(runtime.GOOS, alone)
			if over == nil {
				over = b.checkReads(alone)
			}
			if over != nil {
				err = over
			}
		}
		return nil, err
	}
	loaded.LeaveOutHomeSources(SourceLeavesBundle)
	err = b.checkRestores(runtime.GOOS, loaded)
	if err == nil {
		err = b.checkReads(loaded)
	}
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", path, err)
	}
	return loaded, nil
}

// LoadExtractedCapture applies the same constraints after rebuild unpacks a bundle.
func LoadExtractedCapture(path, sourceOS string) (*Manifest, error) {
	data, err := safepath.ReadOrdinaryFile(path, MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	if IsLockedSave(path) {
		return nil, lockedsave.ErrLocked
	}
	loaded, err := parseManifest(data, path, nil, 0, true, nil, false, &sourceOS)
	if err == nil {
		loaded.LeaveOutHomeSources(SourceLeavesBundle)
	}
	return loaded, err
}

// ReadBundleManifest returns the raw bytes of manifest.jsonc from a capture
// bundle, without unpacking anything else.
func ReadBundleManifest(bundlePath string) ([]byte, error) {
	archive, err := OpenBundle(bundlePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = archive.Close() }()

	return readBundleEntry(archive.Reader, bundlePath, BundleManifestEntry)
}

// BundleHasFolder returns a check whether a path relative to the bundle is a folder in it.
// The check compares the paths that an extraction gives, and extracts nothing. Outside
// Linux it takes a name that only the extracted files can settle for a folder.
func BundleHasFolder(bundlePath string) (func(path string) bool, error) {
	archive, err := OpenBundle(bundlePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = archive.Close() }()

	names := make([]string, 0, len(archive.File))
	for _, file := range archive.File {
		name := file.Name
		if file.FileInfo().IsDir() && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		names = append(names, name)
	}
	return bundleFolders(runtime.GOOS, names), nil
}

// BundleIndex knows the paths of a bundle by the names of its entries. A command that asks for many
// paths looks through the entries once, and keeps no file open.
type BundleIndex struct {
	bundle *Bundle
	paths  map[string]*zip.File // nil for a folder that has no entry
	names  []string             // of paths, sorted, so that all below a folder is in one piece
}

// IndexBundle opens the bundle once and closes it again.
func IndexBundle(bundlePath string) (*BundleIndex, error) {
	archive, err := OpenBundle(bundlePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = archive.Close() }()
	index := &BundleIndex{bundle: archive, paths: make(map[string]*zip.File, archive.Objects)}
	for _, file := range archive.File {
		name, err := BundleEntryPath(file.Name)
		if err != nil {
			return nil, err
		}
		name = foldedPath(name)
		if index.paths[name] == nil {
			index.paths[name] = file
		}
		for name = folderOf(name); name != ""; name = folderOf(name) {
			if _, known := index.paths[name]; known {
				break
			}
			index.paths[name] = nil
		}
	}
	index.names = slices.Sorted(maps.Keys(index.paths))
	return index, nil
}

func (i *BundleIndex) at(path string) (file *zip.File, held bool) {
	file, held = i.paths[foldedPath(bundleEntryPath(runtime.GOOS, filepath.ToSlash(path)))]
	return file, held
}

// Holds reports whether an extraction of the bundle puts a file or a folder at path, which is
// relative to the bundle.
func (i *BundleIndex) Holds(path string) bool {
	_, held := i.at(path)
	return held
}

// Files calls each with the path of every file below folder, relative to it and in the letters of the
// bundle, and its size, until each returns false. The path is "" when folder is a file itself.
func (i *BundleIndex) Files(folder string, each func(inside string, size int64) bool) {
	folder = foldedPath(bundleEntryPath(runtime.GOOS, filepath.ToSlash(folder)))
	visit := func(name, inside string) bool {
		file := i.paths[name]
		if file == nil || file.FileInfo().IsDir() {
			return true
		}
		if given, err := BundleEntryPath(file.Name); err == nil && inside != "" { // IndexBundle refuses an error
			parts := strings.Split(filepath.ToSlash(given), "/")
			inside = strings.Join(parts[len(parts)-1-strings.Count(inside, "/"):], "/")
		}
		return each(inside, file.FileInfo().Size())
	}
	if !visit(folder, "") {
		return
	}
	first, _ := slices.BinarySearch(i.names, folder+"/")
	for _, name := range i.names[first:] {
		inside, below := strings.CutPrefix(name, folder+"/")
		if !below || !visit(name, inside) {
			return
		}
	}
}

// ReadFile gives the content of the file that an extraction of the bundle puts at path. The error
// is fs.ErrNotExist when the bundle has none.
func (i *BundleIndex) ReadFile(path string) ([]byte, error) {
	entry, _ := i.at(path)
	if entry == nil {
		return nil, fs.ErrNotExist
	}
	if err := i.bundle.reopen(); err != nil {
		return nil, err
	}
	defer func() { _ = i.bundle.Close() }()
	var data bytes.Buffer
	left := uint64(maxBundleFileBytes)
	err := CopyBundleEntry(&data, entry, &left)
	return data.Bytes(), err
}

// foldedPath gives a path with "/", and in one case of letters where a file is found in any case.
func foldedPath(path string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS != "linux" {
		path = strings.ToLower(path)
	}
	return path
}

// CheckExtracted refuses an extraction whose manifest or metadata is not the one that the readers
// of the archive get. A file system can give one file more names than BundleEntryPath knows, so it
// also checks maxReads again.
func (b *Bundle) CheckExtracted(dir string) error {
	for _, name := range []string{BundleManifestEntry, bundleMetadataEntry} {
		want, err := readBundleEntry(b.Reader, b.path(), name)
		if err != nil {
			return err
		}
		var got []byte
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			if got, err = safepath.ReadOrdinaryFile(filepath.Join(dir, name), int64(rootEntryLimits[name])); err != nil {
				return err
			}
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("%w: another entry of the bundle was extracted to %s", ErrBundleEntries, name)
		}
	}
	if m, err := LoadManifest(filepath.Join(dir, BundleManifestEntry)); err == nil {
		return checkReadsIn(dir, m)
	}
	return nil // what is wrong with the manifest is for the command that reads it
}

func readBundleEntry(archive *zip.Reader, bundlePath, entryName string) ([]byte, error) {
	var found *zip.File
	for _, file := range archive.File {
		// Only the ROOT entry matches — a nested configs/.../manifest.jsonc must
		// never be mistaken for it.
		name, err := BundleEntryPath(file.Name)
		if err != nil {
			return nil, err
		}
		if name != entryName {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("%w: two entries of the bundle are its %s", ErrBundleEntries, entryName)
		}
		found = file
	}
	if found == nil {
		if entryName == BundleManifestEntry {
			return nil, fmt.Errorf("manifest: bundle %q has no %s at its archive root", bundlePath, entryName)
		}
		return nil, nil
	}
	var data bytes.Buffer
	left := rootEntryLimits[entryName]
	err := CopyBundleEntry(&data, found, &left)
	if err == nil {
		err = checkJSONSize(StripJsoncComments(data.Bytes()), ErrBundleDamaged)
	}
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read %s in bundle %q: %w", entryName, bundlePath, err)
	}
	return data.Bytes(), nil
}
