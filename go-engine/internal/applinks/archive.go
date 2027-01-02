// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	maxEntries  = 50_000 // of the archive, and of the files and folders that it makes
	maxUnpacked = 8 << 30
	maxPath     = 259 // characters, with the folder of the app
	// maxEntryList has room for maxEntries with long names. The list is read into memory before anything
	// can be counted.
	maxEntryList = 32 << 20
)

// archive is the zip of an app that breaks no rule which the list of its entries can show.
type archive struct {
	files   []*zip.File
	names   []string // of files, as paths below the folder of the app with slashes
	folders []string // each one after the folder that it is in
	size    uint64   // as the list says it
}

func refused(format string, parts ...any) *Failure {
	return failure(ReasonArchive, "The archive is refused as a whole: "+format+".", parts...)
}

// readArchive is readEntries for an app, which starts with this program.
func readArchive(file *os.File, program string, above, most int) (*archive, error) {
	a, err := readEntries(file, above, most)
	if err == nil && !slices.Contains(a.names, program) {
		return nil, refused("the program %.200q is not in it", program)
	}
	return a, err
}

// readEntries looks at every entry before anything is written. above is the length of the folder that
// the files go into, and most the limit for the entries, and for the files and folders together.
func readEntries(file *os.File, above, most int) (*archive, error) {
	list, left, err := manifest.OpenArchive(file, maxEntryList)
	if err != nil {
		return nil, refused("%v", err)
	}
	if len(list.File) > most {
		return nil, refused("it has more than %d entries", most)
	}
	a := &archive{}
	seen := map[string]string{} // a name as Windows compares it -> as the archive has it, a folder with a slash
	add := func(name, spelled string) (first bool, err error) {
		key := strings.ToLower(strings.ToUpper(name))
		switch before, ok := seen[key]; {
		case !ok:
			seen[key] = spelled
		case before != spelled || !strings.HasSuffix(spelled, "/"):
			return false, refused("Windows takes %.200q and %.200q as one name", before, spelled)
		default:
			return false, nil
		}
		if len(seen) > most {
			return false, refused("it has more than %d files and folders", most)
		}
		return true, nil
	}
	for _, entry := range list.File {
		name, err := entryPath(entry.Name)
		if err != nil {
			return nil, refused("the name %.200q %v", entry.Name, err)
		}
		// Entries that share content would be read once each, so a small file could be endless work.
		if entry.CompressedSize64 > left {
			return nil, refused("its entries say that they have more content than the file")
		}
		left -= entry.CompressedSize64
		folder := entry.Mode().IsDir() || strings.HasSuffix(entry.Name, `\`)
		switch {
		case entry.Mode().Type() != 0 && !entry.Mode().IsDir():
			return nil, refused("%.200q is a link or a device", name)
		case entry.Flags&1 != 0:
			return nil, refused("%.200q is encrypted", name)
		case !folder && entry.Method != zip.Store && entry.Method != zip.Deflate:
			return nil, refused("%.200q is packed in a way that Endstate does not know", name)
		case name == "" && folder:
			continue // the folder of the app itself
		case name == "":
			return nil, refused("a file has no name")
		case above+1+len(utf16.Encode([]rune(name))) > maxPath:
			return nil, refused("the path of %.200q has more than %d characters on this computer", name, maxPath)
		}
		for at := 0; ; at++ { // the folders that only the path names
			next := strings.IndexByte(name[at:], '/')
			if next < 0 {
				break
			}
			at += next
			if first, err := add(name[:at], name[:at+1]); err != nil {
				return nil, err
			} else if first {
				a.folders = append(a.folders, name[:at])
			}
		}
		if folder {
			if first, err := add(name, name+"/"); err != nil {
				return nil, err
			} else if first {
				a.folders = append(a.folders, name)
			}
			continue
		}
		if _, err := add(name, name); err != nil {
			return nil, err
		}
		a.files, a.names = append(a.files, entry), append(a.names, name)
		if a.size += entry.UncompressedSize64; a.size < entry.UncompressedSize64 {
			return nil, refused("nobody can count its size")
		}
	}
	return a, nil
}

// entryPath gives the path that an entry has below the folder of the app, with slashes, and nothing for
// that folder itself. A save cleans a name that Windows would change. Here such a name refuses the archive,
// because the record needs the name that the disk has.
func entryPath(name string) (string, error) {
	slashed := strings.TrimPrefix(strings.TrimSuffix(strings.ReplaceAll(name, `\`, "/"), "/"), "./")
	switch {
	case !utf8.ValidString(name):
		return "", errors.New("is in a spelling that nobody can read")
	case slashed == "" || slashed == ".":
		return "", nil
	case !fs.ValidPath(slashed): // the same on each system, and Windows alone refuses more
		return "", errors.New("leads out of the folder or is no plain path")
	case !filepath.IsLocal(slashed) || !bundle.IsWindowsName(slashed) || safepath.TrimNames(slashed, "/") != slashed || slices.ContainsFunc(strings.Split(slashed, "/"), isNoName):
		return "", errors.New("is none that Windows can give")
	}
	return slashed, nil
}

// isNoName reports a name that Windows gives to no file: a device, and one of only dots and spaces, which
// stands for the folder itself or for the one above it.
func isNoName(name string) bool { return strings.Trim(name, ". ") == "" || isDevice(name) }

// isDevice reports a name that Windows takes as a device, also with more text after a dot.
func isDevice(name string) bool {
	first, _, _ := strings.Cut(strings.ToUpper(name), ".")
	first = strings.TrimSpace(first)
	port := strings.TrimRight(first, "0123456789\u00b9\u00b2\u00b3")
	return slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$"}, first) ||
		(port == "COM" || port == "LPT") && utf8.RuneCountInString(first) == 4
}

// windowsProgram looks at the head of a file: is it a program for Windows, and does it have a table of
// certificates? Windows says "no signature" also of a program whose table it cannot read.
func windowsProgram(file io.ReaderAt) (program, certificates bool) {
	read := func(at int64, size int) []byte {
		data := make([]byte, size)
		if n, _ := file.ReadAt(data, at); n < size {
			return nil
		}
		return data
	}
	start := read(0, 64)
	if start == nil || string(start[:2]) != "MZ" {
		return false, false
	}
	at := int64(binary.LittleEndian.Uint32(start[60:]))
	head := read(at, 26)
	if head == nil || string(head[:4]) != "PE\x00\x00" {
		return false, false
	}
	count := at + 24 // the optional part of the head
	switch binary.LittleEndian.Uint16(head[24:]) {
	case 0x10b: // 32 bit
		count += 92
	case 0x20b: // 64 bit
		count += 108
	default:
		return false, false
	}
	tables := read(count, 4)
	if tables == nil {
		return false, false
	}
	const number = 4 // of the table of certificates
	if binary.LittleEndian.Uint32(tables) <= number {
		return true, false
	}
	table := read(count+4+8*number, 8) // its place and its size
	return true, table == nil || binary.LittleEndian.Uint64(table) != 0
}
