// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// maxReads limits the files of a save that are read and taken apart, each time that a row names one: the
// module files of configCaptures, and the sources of the restore entries that change a part of a file.
// Together they are at most 64 of the largest such files. All module files of the catalogue have less
// than a tenth of the limit, and a thousand rows that each name the largest have less than half of it.
var maxReads = fileReads{bytes: 64 * configdoc.SavedJSON.Bytes, values: 64 * configdoc.SavedJSON.Values}

// fileReads is what it costs to read files as a whole.
type fileReads struct {
	bytes  int64
	values int // of JSON, and lines of anything else
}

func (r fileReads) plus(o fileReads) fileReads {
	return fileReads{r.bytes + o.bytes, r.values + o.values}
}

func (r fileReads) over(o fileReads) bool { return r.bytes > o.bytes || r.values > o.values }

// savedFile is a file of a save, whose content is read only when its size allows it.
type savedFile struct {
	size int64
	read func() ([]byte, error)
}

// checkReads refuses a save over maxReads. find gives the file that a source names, or false for none. An
// entry that changes a file also reads what the entries before it wrote there, so that counts too.
func checkReads(m *Manifest, find func(source string) (savedFile, bool)) error {
	var all fileReads
	refused := fmt.Errorf("%w: the module files and the settings files that it changes in part are too large together, each time that it names one", ErrBundleDamaged)
	known := map[string]fileReads{}
	add := func(source, kind string, before fileReads) (fileReads, error) {
		json, keys := kind == "merge-json", kind == "registry-import"
		key := fmt.Sprint(json, keys, source)
		use, seen := known[key]
		file, found := savedFile{}, false
		if !seen {
			if file, found = find(source); found {
				use.bytes = min(file.size, maxReadBytes)
			}
		}
		all = all.plus(before)
		if all.plus(use).over(maxReads) { // before its content is read
			return use, refused
		}
		largest := configdoc.SavedJSON.Bytes
		if keys {
			largest = maxReadBytes
		}
		if found && file.size <= largest { // the run does not read a larger one
			content, err := file.read()
			if err != nil {
				return use, err
			}
			if use.values = bytes.Count(content, []byte("\n")); json {
				use.values = configdoc.MeasureJSON(content).Values
			}
			if !keys {
				use.values = min(use.values, configdoc.SavedJSON.Values) // one with more fails
			}
		}
		known[key] = use
		if all = all.plus(use); all.over(maxReads) {
			return use, refused
		}
		return use, nil
	}
	for _, capture := range m.ConfigCaptures {
		if _, err := add(capture.CaptureModule.SnapshotPath, "merge-json", fileReads{}); err != nil {
			return err
		}
	}
	written := map[string]fileReads{} // by target
	for _, entry := range m.Restore {
		if !changesPart(entry.Type) {
			continue
		}
		target, _ := config.ExpandPathWithin(entry.Target, maxPathBytes)
		target = strings.ToLower(filepath.Clean(filepath.FromSlash(target)))
		use, err := add(entry.Source, entry.Type, written[target])
		if err != nil {
			return err
		}
		written[target] = written[target].plus(use)
	}
	return nil
}

// maxReadBytes is the largest file that such an entry reads, one with registry keys.
const maxReadBytes = 32 << 20

// changesPart says that a restore entry of this type reads its source as a whole and changes a part of a
// file or of the registry with it.
func changesPart(kind string) bool {
	return kind == "merge-json" || kind == "merge-ini" || kind == "append" || kind == "registry-import"
}

// checkReads counts with the names in the archive. CheckExtracted counts with the files on the disk, where
// one file can have more names.
func (b *Bundle) checkReads(m *Manifest) error {
	place := func(name string) string {
		return foldedPath(bundleEntryPath(runtime.GOOS, filepath.ToSlash(name)))
	}
	files := map[string]*zip.File{} // only those that a row names, because a save can have many others
	for _, capture := range m.ConfigCaptures {
		files[place(capture.CaptureModule.SnapshotPath)] = nil
	}
	for _, entry := range m.Restore {
		if changesPart(entry.Type) {
			files[place(entry.Source)] = nil
		}
	}
	if len(files) == 0 {
		return nil
	}
	for _, file := range b.File {
		name := place(file.Name)
		if _, named := files[name]; named {
			files[name] = file
		}
	}
	return checkReads(m, func(source string) (savedFile, bool) {
		file := files[place(source)]
		if file == nil || file.FileInfo().IsDir() {
			return savedFile{}, false
		}
		return savedFile{size: int64(min(file.UncompressedSize64, 1<<40)), read: func() ([]byte, error) {
			var content bytes.Buffer
			left := file.UncompressedSize64
			err := CopyBundleEntry(&content, file, &left)
			return content.Bytes(), err
		}}, true
	})
}

// checkReadsIn counts with the files that the save has in the folder dir.
func checkReadsIn(dir string, m *Manifest) error {
	dir, err := filepath.Abs(dir) // the paths below have the folder already
	if err != nil {
		return err
	}
	return checkReads(m, func(source string) (savedFile, bool) {
		file := filepath.Join(dir, filepath.FromSlash(source))
		// A name that leads to another computer is no file of the save.
		if share, err := safepath.LeadsToShare(dir, file); err != nil || share != "" {
			return savedFile{}, false
		}
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			return savedFile{}, false
		}
		return savedFile{size: info.Size(), read: func() ([]byte, error) { return safepath.ReadOrdinaryFile(file, info.Size()) }}, true
	})
}
