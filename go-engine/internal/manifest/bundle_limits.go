// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// ErrBundleDamaged is the error of a bundle that cannot be unpacked, or that is larger than
// anything a capture writes.
//
//lint:ignore ST1005 a person reads this sentence
var ErrBundleDamaged = errors.New("Endstate cannot read this save")

// BundleLimits limits what is unpacked from a bundle, and what its settings write together.
// A capture has no other limit for the settings that it takes, so it refuses to write a bundle over
// these. They are far above what the settings of one computer need. It is a variable for tests.
var BundleLimits = struct {
	Entries int    // of the archive, and of the files and folders that it makes
	Bytes   uint64 // of all entries, unpacked
}{Entries: 500_000, Bytes: 32 << 30}

// The limits of a path in a bundle. Linux takes 4,096 bytes for a whole path, and the folder that a
// bundle is unpacked in needs a part of them.
const (
	maxEntryName  = 3072
	maxEntryDepth = 256
	maxFileName   = 255 // UTF-16 units on every system, so that each one can read every save
)

// maxDirectoryBytes limits the list of the entries, which is read into memory before anything can
// be counted. It has room for BundleLimits.Entries with long names.
const maxDirectoryBytes = 128 << 20

// BundleLookFolder is the folder of a bundle with what its apps look like.
const BundleLookFolder = "app-looks"

// IsBundleLook reports whether an entry of a bundle belongs to the looks. No extraction writes such an
// entry, so what limits an extraction asks here too.
func IsBundleLook(name string) bool {
	return strings.HasPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/"))+"/", "/"+BundleLookFolder+"/")
}

// Bundle is the opened archive of a bundle, whose entries are within the limits.
type Bundle struct {
	*zip.Reader
	// Objects is the number of files and folders that an extraction makes, without the looks.
	Objects int
	file    *os.File // nil in CheckBundle
	reader  *directoryReader
}

func (b *Bundle) Close() error { return b.file.Close() }

func (b *Bundle) path() string {
	if b.file == nil {
		return "the content"
	}
	return b.file.Name()
}

// reopen lets the entries be read again after Close.
func (b *Bundle) reopen() error {
	file, err := os.Open(b.path())
	if err == nil {
		b.file, b.reader.file = file, file
	}
	return err
}

// OpenBundle opens the archive of a bundle for reading. It refuses one over the limits, one with a
// name that no extraction can use, and one in which two entries have one name or a file is where
// another entry needs a folder. The error of a save that is locked with a password is
// lockedsave.ErrLocked.
func OpenBundle(path string) (*Bundle, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", path, err)
	}
	bundle, err := readBundleFile(file)
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("manifest: cannot read bundle %q: %w", path, asDamaged(err))
	}
	return bundle, nil
}

func readBundle(content io.ReaderAt, size int64) (*Bundle, error) {
	archive, reader, err := openArchive(content, size, maxDirectoryBytes)
	if err != nil {
		return nil, err
	}
	objects, err := checkBundleEntries(archive.File, uint64(size))
	if err != nil {
		return nil, err
	}
	return &Bundle{Reader: archive, Objects: objects, reader: reader}, nil
}

// OpenArchive reads the list of the entries of a zip, and gives the size of the file. It refuses a list
// of more than most bytes, and checks nothing else.
func OpenArchive(file *os.File, most int64) (*zip.Reader, uint64, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	archive, _, err := openArchive(file, info.Size(), most)
	return archive, uint64(info.Size()), err
}

func openArchive(content io.ReaderAt, size, most int64) (*zip.Reader, *directoryReader, error) {
	limited := &directoryReader{file: content, left: most, most: most}
	archive, err := zip.NewReader(limited, size)
	if err != nil {
		return nil, nil, err
	}
	limited.opened = true
	return archive, limited, nil
}

// directoryReader refuses to read more than most bytes until the archive is opened.
type directoryReader struct {
	file       io.ReaderAt
	left, most int64
	opened     bool
}

func (r *directoryReader) ReadAt(data []byte, offset int64) (int, error) {
	if !r.opened {
		if r.left -= int64(len(data)); r.left < 0 {
			return 0, fmt.Errorf("%w: the list of its entries has more than %d bytes", ErrBundleDamaged, r.most)
		}
	}
	return r.file.ReadAt(data, offset)
}

func checkBundleEntries(entries []*zip.File, fileSize uint64) (objects int, err error) {
	tooMany := fmt.Errorf("%w: it has more than %d files and folders", ErrBundleDamaged, BundleLimits.Entries)
	if len(entries) > BundleLimits.Entries {
		return 0, tooMany
	}
	left := BundleLimits.Bytes
	files := make(map[string]bool, len(entries))
	folders := map[string]bool{}
	for _, entry := range entries {
		slashed, err := checkedEntryPath(runtime.GOOS, entry)
		if err != nil {
			return 0, err
		}
		// Entries that share content would be read once each, so a small file could be endless work.
		if entry.CompressedSize64 > fileSize {
			return 0, fmt.Errorf("%w: its entries say that they have more content than the file", ErrBundleDamaged)
		}
		fileSize -= entry.CompressedSize64
		if entry.UncompressedSize64 > left {
			return 0, fmt.Errorf("%w: it needs more than %d bytes", ErrBundleDamaged, BundleLimits.Bytes)
		}
		left -= entry.UncompressedSize64
		if IsBundleLook(entry.Name) {
			continue // a look that is there twice costs only itself
		}
		limit, isRoot := rootEntryLimits[slashed]
		if isRoot && entry.UncompressedSize64 > limit {
			return 0, fmt.Errorf("%w: its %s has more than %d bytes", ErrBundleDamaged, slashed, limit)
		}
		folder := slashed
		if !entry.FileInfo().IsDir() {
			// readBundleEntry has an error of its own for a second manifest.
			if files[slashed] && !isRoot {
				return 0, fmt.Errorf("%w: two entries have the name %q", ErrBundleDamaged, entry.Name)
			}
			files[slashed] = true
			folder = folderOf(slashed)
		}
		for ; folder != "" && !folders[folder]; folder = folderOf(folder) {
			folders[folder] = true
		}
		if len(files)+len(folders) > BundleLimits.Entries {
			return 0, tooMany
		}
	}
	for name := range files {
		if folders[name] {
			return 0, fmt.Errorf("%w: %q is a file and a folder", ErrBundleDamaged, name)
		}
	}
	return len(files) + len(folders), nil
}

// folderOf gives the folder of a clean path with "/", and "" at its first name.
func folderOf(slashed string) string {
	return slashed[:max(strings.LastIndexByte(slashed, '/'), 0)]
}

// checkedEntryPath gives the path of an entry with "/", and "" for the folder of the bundle itself.
// It refuses a name that an extraction cannot use before it does any work on it.
func checkedEntryPath(goos string, entry *zip.File) (string, error) {
	if len(entry.Name) > maxEntryName || strings.ContainsRune(entry.Name, 0) {
		return "", fmt.Errorf("%w: the name of an entry has more than %d bytes or a character that no file name has", ErrBundleDamaged, maxEntryName)
	}
	path, err := bundleEntryPathOn(goos, entry.Name)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrBundleDamaged, err)
	}
	slashed := filepath.ToSlash(path)
	names := strings.Split(slashed, "/")
	if len(names) > maxEntryDepth {
		return "", fmt.Errorf("%w: an entry is more than %d folders deep", ErrBundleDamaged, maxEntryDepth)
	}
	for _, name := range names {
		if len(name) > maxFileName && len(utf16.Encode([]rune(name))) > maxFileName {
			return "", fmt.Errorf("%w: a file name has more than %d characters", ErrBundleDamaged, maxFileName)
		}
	}
	switch {
	case names[0] == "..":
		return "", fmt.Errorf("%w: the entry %q is outside the save", ErrBundleDamaged, entry.Name)
	case slashed == "." && !entry.FileInfo().IsDir():
		return "", fmt.Errorf("%w: a file has no name", ErrBundleDamaged)
	case slashed == ".":
		return "", nil
	}
	return slashed, nil
}

// CopyBundleEntry writes the content of an entry to out and takes its size from left. It counts
// what comes out, whatever the archive says about it.
func CopyBundleEntry(out io.Writer, entry *zip.File, left *uint64) error {
	content, err := entry.Open()
	if err != nil {
		return asDamaged(err)
	}
	defer func() { _ = content.Close() }()
	written, err := safepath.Copy(out, io.LimitReader(content, int64(*left)+1))
	if uint64(written) > *left {
		return fmt.Errorf("%w: %q is larger than the limit allows", ErrBundleDamaged, entry.Name)
	}
	*left -= uint64(written)
	return asDamaged(err)
}

// asDamaged adds ErrBundleDamaged to an error about the content of an archive, and leaves the
// other ones, such as a file that may not be read, as they are.
func asDamaged(err error) error {
	var corrupt flate.CorruptInputError
	for _, about := range []error{zip.ErrFormat, zip.ErrAlgorithm, zip.ErrChecksum, io.ErrUnexpectedEOF} {
		if errors.Is(err, about) {
			return fmt.Errorf("%w: %w", ErrBundleDamaged, err)
		}
	}
	if errors.As(err, &corrupt) {
		return fmt.Errorf("%w: %w", ErrBundleDamaged, err)
	}
	return err
}
