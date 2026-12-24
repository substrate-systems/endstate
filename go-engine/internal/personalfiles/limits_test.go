// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A damaged or hostile list must not make the engine hold more than its limits.
func TestTheLimitsOfAList(t *testing.T) {
	entry := func(path string, content byte) []byte {
		v := version{stored: path, size: 1, modified: testTime, sha256: sumOf(string(content))}
		line, err := encodeRecord(v.record(path, resultCopied))
		must(t, err)
		return line
	}
	head, err := encodeRecord(record{Type: "list", Format: listFormat, Version: 1, Run: strings.Repeat("e", 32), Chosen: &Count{Files: 1}})
	must(t, err)
	index := func() *copyIndex { return newIndex(t.TempDir()) }

	// One line without an end in sight counts for one entry, and the next one is read.
	x := index()
	list := joined(head, bytes.Repeat([]byte("a"), 10*maxLineBytes), []byte("\n"), entry("Documents/a", 'a'))
	must(t, x.readList(context.Background(), bytes.NewReader(list), 1, nil))
	if x.damaged != 1 || len(x.files) != 1 {
		t.Errorf("a long line: %d damaged, %d files", x.damaged, len(x.files))
	}

	// The contents of one path, over many lists.
	for run := 2; run < maxVersions+50; run++ {
		v := version{stored: "Documents/a", size: int64(run), modified: testTime}
		must(t, x.add("Documents/a", v))
	}
	if versions := x.files["Documents/a"]; len(versions) != maxVersions || versions[0].size != maxVersions+49 {
		t.Errorf("%d versions, the newest of size %d", len(versions), versions[0].size)
	}

	// The names together.
	x = index()
	x.names = maxNamesBytes - headBytes - 5
	if err := x.readList(context.Background(), bytes.NewReader(joined(head, entry("Documents/a", 'a'))), 1, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit of the names: %v", err)
	}
	x = index()
	x.names = maxNamesBytes - headBytes - 5
	failed := record{Type: "check"}
	failed.setPath("Documents/a")
	line, err := encodeRecord(failed)
	must(t, err)
	if err := x.readList(context.Background(), bytes.NewReader(joined(head, line)), 1, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit of what the check leaves open: %v", err)
	}

	// The first lines, the places in them, and the versions.
	x = index()
	x.names = maxNamesBytes - headBytes + 1
	if err := x.readList(context.Background(), bytes.NewReader(head), 1, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit with a first line: %v", err)
	}
	places := record{Type: "list", Format: listFormat, Version: 1, Run: strings.Repeat("e", 32), Added: map[string]string{}}
	for i := range 1000 {
		places.Added[fmt.Sprintf("folder %d", i)] = "/somewhere"
	}
	long, err := encodeRecord(places)
	must(t, err)
	x = index()
	must(t, x.readList(context.Background(), bytes.NewReader(long), 1, nil))
	if x.names != headBytes || x.lists[0].Added != nil {
		t.Errorf("the folders of another computer take %d bytes", x.names)
	}
	ours := func(*listHead) bool { return true }
	x = index()
	x.names = maxNamesBytes - headBytes - 1000*versionBytes
	if err := x.readList(context.Background(), bytes.NewReader(long), 1, ours); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit with the folders of a first line: %v", err)
	}
	places.Added, places.Selected = nil, slices.Repeat([]string{"Documents"}, 1000)
	long, err = encodeRecord(places)
	must(t, err)
	x = index()
	x.names = maxNamesBytes - headBytes - 1000*versionBytes
	if err := x.readList(context.Background(), bytes.NewReader(long), 1, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit with the places of a first line: %v", err)
	}
	x = index()
	must(t, x.add("Documents/a", version{stored: "Documents/a", size: 1}))
	before := x.names
	must(t, x.add("Documents/a", version{stored: "Documents/a", size: 1, run: 2}))
	if x.names != before {
		t.Errorf("the same version again takes %d bytes", x.names-before)
	}
	x.names = maxNamesBytes - versionBytes + 1
	if err := x.add("Documents/a", version{stored: "Documents/a", size: 2, run: 3}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("above the limit with a version: %v", err)
	}

	// Reasons that no engine writes share one count.
	x = index()
	list = head
	for i := range 1000 {
		r := record{Type: "file", Result: fmt.Sprintf("reason-%d", i), Path: "Documents/a"}
		line, err := encodeRecord(r)
		must(t, err)
		list = append(list, line...)
	}
	must(t, x.readList(context.Background(), bytes.NewReader(list), 1, nil))
	if len(x.notCopied) != 1 || x.listed != 1000 {
		t.Errorf("%d reasons, %d listed", len(x.notCopied), x.listed)
	}
}

// The two limits of memory, lowered: a copy at the limit is read, and one above it is refused
// before the engine writes anything.
func TestACopyAboveTheLimitsOfMemory(t *testing.T) {
	paths, names := maxPaths, maxNamesBytes
	t.Cleanup(func() { maxPaths, maxNamesBytes = paths, names })
	w := newWorld(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(w.old.Home, "Documents", name), name)
	}
	w.copy()
	refused := func(what string) {
		t.Helper()
		if _, err := w.tryRestore(); !errors.Is(err, ErrTooLarge) || len(tree(t, w.new.Home)) != 0 {
			t.Errorf("%s: %v, %v", what, err, tree(t, w.new.Home))
		}
	}
	x, err := readCopy(context.Background(), w.folder(), nil)
	must(t, err)
	maxPaths = 2
	refused("three paths, two allowed")
	maxPaths, maxNamesBytes = 3, x.names-1
	refused("one byte of names too many")
	maxNamesBytes = x.names
	if _, err := readCopy(context.Background(), w.folder(), nil); err != nil {
		t.Errorf("at the limit of the names: %v", err)
	}
	maxNamesBytes = names
	if result, err := w.tryRestore(); err != nil || result.Brought.Files != 3 {
		t.Errorf("at the limit: %+v, %v", result, err)
	}
}

func joined(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
