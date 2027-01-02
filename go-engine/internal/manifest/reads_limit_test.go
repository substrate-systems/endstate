// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
)

// readsOf checks a manifest whose files have the content that files says, and counts the reads of each.
func readsOf(m *Manifest, files map[string]string) (map[string]int, error) {
	reads := map[string]int{}
	return reads, checkReads(m, func(source string) (savedFile, bool) {
		content, there := files[source]
		return savedFile{size: int64(len(content)), read: func() ([]byte, error) {
			reads[source]++
			return []byte(content), nil
		}}, there
	})
}

func captures(rows int, file string) []ConfigCapture {
	list := make([]ConfigCapture, rows)
	for i := range list {
		list[i].CaptureModule.SnapshotPath = file
	}
	return list
}

func merges(rows int, kind, source, target string) []RestoreEntry {
	list := make([]RestoreEntry, rows)
	for i := range list {
		list[i] = RestoreEntry{Type: kind, Source: source, Target: target}
	}
	return list
}

// A file counts each time that a row names it, with what earlier rows wrote to the same target, and it is
// read once at most for its values and once for its lines.
func TestTheFilesThatRowsReadHaveOneLimitTogether(t *testing.T) {
	before := maxReads
	t.Cleanup(func() { maxReads = before })
	maxReads = fileReads{bytes: 100, values: 1000}
	files := map[string]string{"a": strings.Repeat(" ", 18) + "{}", "b": strings.Repeat("x", 101), "lines": strings.Repeat("\n", 10), "json": "[1,2,3,4,5]"}
	apart := merges(5, "append", "a", "")
	for i := range apart {
		apart[i].Target = fmt.Sprint("~/", i)
	}
	for name, test := range map[string]struct {
		save    Manifest
		values  int
		refused bool
		reads   int
	}{
		"module files at the limit":     {save: Manifest{ConfigCaptures: captures(5, "a")}, reads: 1},
		"module files over the limit":   {save: Manifest{ConfigCaptures: captures(6, "a")}, refused: true, reads: 1},
		"merges into files":             {save: Manifest{Restore: apart}, reads: 1},
		"module files and merges":       {save: Manifest{ConfigCaptures: captures(1, "a"), Restore: apart}, refused: true, reads: 2}, // its values, and its lines
		"merges into one file":          {save: Manifest{Restore: merges(3, "merge-ini", "a", "~/one")}, refused: true, reads: 1},    // 20, 40, 60
		"two merges into one file":      {save: Manifest{Restore: merges(2, "merge-ini", "a", "~/one")}, reads: 1},
		"a file over the limit":         {save: Manifest{Restore: merges(1, "registry-import", "b", `HKCU\Software\Demo`)}, refused: true},
		"a copy":                        {save: Manifest{Restore: merges(9, "copy", "b", "~/one")}},
		"no such file":                  {save: Manifest{Restore: merges(9, "append", "none", "~/one")}},
		"lines at the limit":            {save: Manifest{Restore: merges(1, "append", "lines", "~/one")}, values: 10, reads: 1},
		"lines over the limit":          {save: Manifest{Restore: merges(1, "append", "lines", "~/one")}, values: 9, refused: true, reads: 1},
		"values of JSON over the limit": {save: Manifest{Restore: merges(1, "merge-json", "json", "~/one")}, values: 3, refused: true, reads: 1},
	} {
		maxReads.values = cmp.Or(test.values, 1000)
		reads, err := readsOf(&test.save, files)
		if errors.Is(err, ErrBundleDamaged) != test.refused || err != nil && !test.refused {
			t.Errorf("%s: %v", name, err)
		}
		all := 0
		for _, times := range reads {
			all += times
		}
		if all != test.reads {
			t.Errorf("%s: the files are read %d times, want %d", name, all, test.reads)
		}
	}
}

// A file of registry keys can be larger than the other files, and its lines count all the same. What a run
// refuses to take apart counts with the limit that it is over.
func TestTheLinesOfEachKindOfFileCount(t *testing.T) {
	before := maxReads
	t.Cleanup(func() { maxReads = before })
	lines, large := configdoc.SavedJSON.Values, int(configdoc.SavedJSON.Bytes)
	files := map[string]string{
		"keys": strings.Repeat("\n", large+1),
		"many": strings.Repeat("\n", lines+1),
	}
	for name, test := range map[string]struct {
		save Manifest
		want int
	}{
		"registry keys":                       {Manifest{Restore: merges(1, "registry-import", "keys", "")}, large + 1},
		"registry keys with more than a text": {Manifest{Restore: merges(1, "registry-import", "many", "")}, lines + 1},
		"a text with too many lines":          {Manifest{Restore: merges(1, "append", "many", "~/one")}, lines},
		"a text that is too large":            {Manifest{Restore: merges(1, "merge-ini", "keys", "~/one")}, 0},
		"a text after registry keys":          {Manifest{Restore: append(merges(1, "registry-import", "many", ""), merges(1, "append", "many", "~/one")...)}, 2*lines + 1},
	} {
		for values, refused := range map[int]bool{test.want: false, test.want - 1: true} {
			if values < 0 {
				continue
			}
			maxReads = fileReads{bytes: 1 << 40, values: values}
			if _, err := readsOf(&test.save, files); errors.Is(err, ErrBundleDamaged) != refused {
				t.Errorf("%s with a limit of %d: %v", name, values, err)
			}
		}
	}
}

// A save names a module file for each config set that it has. A thousand sets of the largest module are more than any
// computer has.
func TestTheLimitOfTheReadsHasRoomForAnHonestSave(t *testing.T) {
	const honestRows = 1000
	files, err := filepath.Glob("../../../modules/apps/*/module.jsonc")
	if err != nil || len(files) == 0 {
		t.Fatal(len(files), err)
	}
	size := func(file string) int64 {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	largest := slices.MaxFunc(files, func(a, b string) int { return cmp.Compare(size(a), size(b)) })
	content, err := os.ReadFile(largest)
	if err != nil {
		t.Fatal(err)
	}
	save := &Manifest{ConfigCaptures: captures(honestRows, "module")}
	for i := range 100 { // and this many settings files that are merged
		save.Restore = append(save.Restore, merges(1, "merge-json", "settings", fmt.Sprint("~/", i))...)
	}
	if _, err := readsOf(save, map[string]string{"module": string(content), "settings": `{"a":"` + strings.Repeat("b", 200_000) + `"}`}); err != nil {
		t.Error(err)
	}
	var together int64
	for _, file := range files {
		together += size(file)
	}
	if values := configdoc.MeasureJSON(content).Values; together*10 > maxReads.bytes || int64(len(content))*honestRows*2 > maxReads.bytes || values*honestRows*2 > maxReads.values {
		t.Errorf("the catalogue has %d bytes, and the largest file %d values", together, values)
	}
}

// An archive and its extraction get the same answer.
func TestAnArchiveAndItsFilesHaveTheSameLimitOfReads(t *testing.T) {
	before := maxReads
	t.Cleanup(func() { maxReads = before })
	row := `{"type":"append","source":"./a","target":"~/one"}`
	archive := writeEntries(t, entry{"manifest.jsonc", `{"version":1,"apps":[],"restore":[` + row + `,` + row + `]}`}, entry{"a", strings.Repeat("a", 20)})
	for bytes, refused := range map[int64]bool{60: false, 59: true} { // 20, and 20 with the 20 before
		maxReads.bytes = bytes
		if _, err := LoadManifestOrBundle(archive); errors.Is(err, ErrBundleDamaged) != refused {
			t.Errorf("the archive with %d: %v", bytes, err)
		}
		folder := t.TempDir()
		save := &Manifest{Restore: merges(2, "append", "./a", "~/one")}
		if err := os.WriteFile(filepath.Join(folder, "a"), []byte(strings.Repeat("a", 20)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkReadsIn(folder, save); errors.Is(err, ErrBundleDamaged) != refused {
			t.Errorf("its files with %d: %v", bytes, err)
		}
	}
}

// A save can name a file on another computer, which is none of its own. So its size counts nothing,
// and nothing looks at it. Here the share is a folder of this computer, which a look would find.
func TestTheLimitOfReadsDoesNotLookAtAShare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the share of this test is a folder that only other systems find under such a path")
	}
	before := maxReads
	t.Cleanup(func() { maxReads = before })
	maxReads.bytes = 1
	away, folder := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(away, "a"), []byte(strings.Repeat("a", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"share": "/" + away, "near": away} {
		if err := os.Symlink(text, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, looks := range map[string]bool{"share": false, "near": true} {
		err := checkReadsIn(folder, &Manifest{Restore: merges(2, "append", "./"+name+"/a", "~/one")})
		if errors.Is(err, ErrBundleDamaged) != looks {
			t.Errorf("%s: %v", name, err)
		}
	}
}
