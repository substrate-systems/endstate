// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configdoc

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

type entryReader func(data []byte, section, key string) (INIEntry, error)

// Both readers keep a key before the first header apart from the same name in a
// section.
func TestKeyBeforeTheFirstSectionIsItsOwnAddress(t *testing.T) {
	for name, read := range map[string]entryReader{"ini": ReadINIEntry, "kconfig": ReadKConfigEntry} {
		for _, tc := range []struct {
			file, section, value string
			found                bool
		}{
			{"size=1\n\n[View]\nsize=2\n", "", "1", true},
			{"size=1\n\n[View]\nsize=2\n", "View", "2", true},
			{"other=1\n[View]\nsize=2\n", "", "", false},
			{"size=1\n[View]\nother=2\n", "View", "", false},
			{"# only this\r\nsize=1", "", "1", true},
			{"", "", "", false},
			{"Size=1\n", "", "", false},
		} {
			entry, err := read([]byte(tc.file), tc.section, "size")
			if err != nil || entry.Value != tc.value || entry.Found != tc.found || entry.Marked {
				t.Errorf("%s: %q [%s] = %+v, %v", name, tc.file, tc.section, entry, err)
			}
		}
		for _, address := range [][2]string{{"", ""}, {" ", "size"}, {"", " size"}, {"", "a=b"}, {"", "#size"}, {"", "size[$i]"}, {"a][b", "size"}} {
			if _, err := read(nil, address[0], address[1]); CodeOf(err) != CodeMalformedINI {
				t.Errorf("%s: address %q was accepted: %v", name, address, err)
			}
		}
	}
	for _, address := range [][2]string{{"", `a\sb`}, {"", "größe"}, {"$x", "size"}, {"<default>", "size"}} {
		if _, err := ReadKConfigEntry(nil, address[0], address[1]); CodeOf(err) != CodeMalformedINI {
			t.Errorf("kconfig: address %q was accepted: %v", address, err)
		}
	}
	// The rules of the other callers still need a section.
	if ValidateINIAddress("", "size") == nil {
		t.Error("ValidateINIAddress accepts an empty section")
	}
}

// The INI reader stays as strict as it was: a line that only KConfig writes
// makes the file unreadable. [$i] alone is not such a line: in plain INI it is a
// section with that name.
func TestINIReaderRefusesKConfigLines(t *testing.T) {
	for _, line := range []string{"[a][b]", "[a][$i]", "k[$e]=v", "k[$d]", "k[de]=v"} {
		if _, err := ReadINIEntry([]byte("size=1\n[View]\n"+line+"\n"), "", "size"); CodeOf(err) != CodeMalformedINI {
			t.Errorf("%q: %v", line, err)
		}
	}
}

const kritaLike = `AutoSaveInterval=420
KisDlgPreferences/CurrentPage=general
size=1

[$Version]
update_info=a.upd:b

[DockWidget][Layers]
size=3

[MainWindow]
State=AAAA/wAAAAD9==
a\x5bb\x5d=c
ToolBar[$i]=x

[RecentFiles]
File1[$e]=$HOME/a.kra
File2=/mnt/b.kra
Gone[$d]
Name[de]=eins
Name=one

[View]
size=2
`

func TestKConfigMarkersStopOnlyWhatTheyMark(t *testing.T) {
	for _, tc := range []struct{ section, value string }{{"", "1"}, {"View", "2"}} {
		entry, err := ReadKConfigEntry([]byte(kritaLike), tc.section, "size")
		if err != nil || !entry.Found || entry.Marked || entry.Value != tc.value {
			t.Errorf("[%s]: %+v, %v", tc.section, entry, err)
		}
	}
	for name, tc := range map[string]struct {
		file, section string
		marked        bool
	}{
		"expansion":                     {"size[$e]=1\n", "", true},
		"locked key":                    {"size[$i]=1\n", "", true},
		"both":                          {"size[$ie]=1\n", "", true},
		"deleted":                       {"size[$d]\n", "", true},
		"deleted and locked":            {"size[$di]\n", "", true},
		"translated only":               {"size[de]=1\n", "", true},
		"translated beside it":          {"size=1\nsize[pt_BR]=2\n", "", true},
		"translated before it":          {"size[sr@latin]=1\nsize=1\n", "", true},
		"locked section":                {"[View][$i]\nsize=1\n", "View", true},
		"locked section, key absent":    {"[View][$i]\nother=1\n", "View", true},
		"locked file":                   {"[$i]\n[View]\nsize=1\n", "View", true},
		"file locked at its end":        {"size=1\n[View]\nx=1\n[$i]\n", "", true},
		"locked file, key absent":       {"[$i]\n", "", true},
		"another section is locked":     {"size=1\n[Other][$i]\nx=1\n", "", false},
		"a group inside it is locked":   {"[View]\nsize=1\n[View][In][$i]\nx=1\n", "View", false},
		"the same name is marked there": {"size=1\n[View]\nsize[$i]=1\n", "", false},
		"a longer name is marked":       {"size=1\nsize2[$i]=1\n", "", false},
	} {
		entry, err := ReadKConfigEntry([]byte(tc.file), tc.section, "size")
		if err != nil || entry.Marked != tc.marked {
			t.Errorf("%s: %+v, %v", name, entry, err)
		}
	}
}

// One line that KConfig does not write makes the whole file unreadable.
func TestKConfigReaderRefusesWhatItDoesNotUnderstand(t *testing.T) {
	for name, text := range map[string]string{
		"a line without a value":         "word",
		"a deletion of nothing":          "[$d]=",
		"no name":                        "=1",
		"space before the name":          " a=1",
		"space after the name":           "a =1",
		"an unknown marker":              "a[$x]=1",
		"an empty marker":                "a[$]=1",
		"an empty language":              "a[]=1",
		"two languages":                  "a[de][fr]=1",
		"an open bracket":                "a[$i=1",
		"text after the marker":          "a[$i]b=1",
		"a locked key without a value":   "a[$i]",
		"an open header":                 "[Other",
		"an empty header":                "[]",
		"an empty inner group":           "[a][]",
		"text after a header":            "[Other] x",
		"text between groups":            "[a]x[b]",
		"the lock before a group":        "[$i][a]",
		"an unknown header marker":       "[a][$e]",
		"the group without a name":       "[<default>]",
		"space inside a header":          "[ Other]",
		"a group twice":                  "[View]",
		"a group twice, once locked":     "[View][$i]",
		"a key twice":                    "x=2",
		"a key twice, once marked":       "x[$e]=2",
		"a key twice, once deleted":      "x[$d]",
		"a translation twice":            "y[de]=1\ny[de]=2",
		"a needless escape in a name":    `si\x7ae=1`,
		"a space escaped inside a name":  `a\sb=1`,
		"an unknown escape in a name":    `a\q=1`,
		"an escape cut off":              `a\x5=1`,
		"a backslash at the end":         `a\=1`,
		"a needless escape in a header":  `[Vie\x77]`,
		"a group separator in a header":  `[a\x1db]`,
		"a carriage return in the line":  "a=1\r2",
		"NUL":                            "a=\x00",
		"text that is not UTF-8":         "a=\xff",
		"a semicolon, which is no note":  "; note",
		"a header with a control letter": "[a\tb]",
		// KConfig trims only the blanks of ASCII.
		"a no-break space before a header": "\u00a0[Other]",
		// $ and nine small letters is the longest marker of KConfig.
		"a group named like a marker":      "[$abcdefghi]",
		"a key ending in backslash, space": `a\\\s=1`,
	} {
		file := "size=1\n[View]\nx=1\n" + text + "\n"
		if entry, err := ReadKConfigEntry([]byte(file), "", "size"); CodeOf(err) != CodeMalformedINI {
			t.Errorf("%s: %+v, %v", name, entry, err)
		}
	}
	if _, err := ReadKConfigEntry([]byte("\xEF\xBB\xBFsize=1\n"), "", "size"); CodeOf(err) != CodeMalformedINI {
		t.Errorf("a byte order mark: %v", err)
	}
	if _, err := ReadKConfigEntry([]byte("size=1\r"), "", "size"); CodeOf(err) != CodeMalformedINI {
		t.Errorf("a carriage return at the end: %v", err)
	}
	for _, file := range []string{"[View]\r\nsize=1\r", "size=1\r", "[View]\r\n\r"} {
		if _, err := ReadINIEntry([]byte(file), "View", "size"); CodeOf(err) != CodeMalformedINI {
			t.Errorf("%q: %v, want a refusal of the carriage return at the end", file, err)
		}
	}
	if entry, err := ReadINIEntry([]byte("[View]\r\nsize=1\r\n"), "View", "size"); err != nil || !entry.Found {
		t.Errorf("a line break at the end: %+v, %v", entry, err)
	}
	for _, line := range []string{
		`a\x5b=1`, `a\x3d=1`, `\sa\s=1`, `a\\b=1`, `[\x24i]`, `[a\x5d]`, "a;b=1", "größe=1",
		`a\\s=1`, // an escaped backslash and then an s, not an escaped space
		"[$abcdefghij]", "a[sr@latin]=1", "a[ca@valencia]=1", "a[de_CH.UTF-8]=1", "a[zh-TW]=1",
		"  # an indented note", "\t# another one",
	} {
		if _, err := ReadKConfigEntry([]byte("size=1\n"+line+"\n"), "", "size"); err != nil {
			t.Errorf("%q, as KConfig writes it: %v", line, err)
		}
	}
}

// The counter that bounds the work counts each name that is looked up: the
// group's once, and each key's and language's once.
func TestKConfigCountsEveryNameItLooksUp(t *testing.T) {
	r := kconfigReader{entry: INIEntry{key: "size", header: -1, line: -1, raw: []byte("[View]\nsize=1\nsize[de]=2\nother=3\n")}}
	if err := r.document(); err != nil {
		t.Fatal(err)
	}
	if want := len("View") + len("size") + len("size"+"de") + len("other"); r.hashed != want {
		t.Errorf("%d bytes of names counted, want %d", r.hashed, want)
	}
}

// The work of reading grows with the size of the file and not with its square:
// each name is handed to a set of names once, however long its group's name is.
func TestKConfigReadsInLinearWork(t *testing.T) {
	const count = 40_000
	long := strings.Repeat("n", 40_000)
	var keys, groups, languages strings.Builder
	for i := range count {
		fmt.Fprintf(&keys, "k%d=1\n", i)
		fmt.Fprintf(&groups, "[g%d]\nsize=1\n", i)
		fmt.Fprintf(&languages, "size[l%d]=1\n", i)
	}
	for name, content := range map[string]string{
		"keys of a long group": "[" + long + "]\n" + keys.String(),
		"keys without a group": keys.String(),
		"many groups":          groups.String(),
		"languages of one key": languages.String(),
		"a deep group":         "[" + strings.Repeat("n][", count) + "n]\n" + keys.String(),
		"one long value":       "k=" + strings.Repeat(long, 10) + "\n",
		"comments":             strings.Repeat("# n\n", count),
		"a name with escapes":  strings.Repeat(`\\`, count) + "=1\n",
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		r := kconfigReader{entry: INIEntry{key: "size", header: -1, line: -1, raw: []byte(content)}}
		if err := r.document(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		if used := (after.TotalAlloc - before.TotalAlloc) / uint64(len(content)); used > 200 {
			t.Errorf("%s: %d bytes allocated for each byte of the file", name, used)
		}
		if r.hashed > len(content) {
			t.Errorf("%s: %d bytes of names looked up in a file of %d", name, r.hashed, len(content))
		}
	}
}

func TestReplaceBeforeTheFirstSectionTouchesOneLine(t *testing.T) {
	seven := "7"
	for name, tc := range map[string]struct{ before, after string }{
		"replaced":                  {"# a\na=1\nsize=1\n\n[View]\nsize=2\n", "# a\na=1\nsize=7\n\n[View]\nsize=2\n"},
		"replaced, CRLF":            {"size=1\r\n[View]\r\n", "size=7\r\n[View]\r\n"},
		"replaced, no line break":   {"a=1\nsize=1", "a=1\nsize=7"},
		"added":                     {"# a\na=1\n[View]\nsize=2\n", "size=7\n# a\na=1\n[View]\nsize=2\n"},
		"added, CRLF":               {"[View]\r\nsize=2", "size=7\r\n[View]\r\nsize=2"},
		"added, only a header":      {"[View]", "size=7\n[View]"},
		"added to an empty file":    {"", "size=7\n"},
		"added before a blank line": {"\n", "size=7\n\n"},
	} {
		entry, err := ReadINIEntry([]byte(tc.before), "", "size")
		if err != nil || entry.SectionAbsent() {
			t.Fatalf("%s: %+v, %v", name, entry, err)
		}
		if got, err := entry.Replace(&seven, false, false); err != nil || string(got) != tc.after {
			t.Errorf("%s: %q, %v, want %q", name, got, err, tc.after)
		}
	}
}

func FuzzReadINIEntryBeforeTheFirstSection(f *testing.F) {
	for _, seed := range []string{"", "size=1", "size=1\r\n[View]\r\nsize=2", "\n[View]\n", "; a\nb=c\n", kritaLike} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkSingleChange(t, ReadINIEntry, data, "") })
}

func FuzzReadKConfigEntry(f *testing.F) {
	for _, seed := range []string{"", "size=1", "size[$e]=1\n", "[View][$i]\r\nsize=2", "[a][b]\nx[$d]\n", "[$i]\n", `a\x5b=1`, kritaLike} {
		f.Add([]byte(seed), true)
		f.Add([]byte(seed), false)
	}
	f.Fuzz(func(t *testing.T, data []byte, inSection bool) {
		section := ""
		if inSection {
			section = "View"
		}
		checkSingleChange(t, ReadKConfigEntry, data, section)
	})
}

// checkSingleChange: a document that a reader accepts takes one value, reads it
// back, keeps every other line, and gives its bytes back on the way back.
func checkSingleChange(t *testing.T, read entryReader, data []byte, section string) {
	entry, err := read(data, section, "size")
	if err != nil || entry.Marked {
		return
	}
	seven := "7"
	edited, err := entry.Replace(&seven, false, false)
	if err != nil {
		t.Fatal(err)
	}
	after, err := read(edited, section, "size")
	if err != nil || !after.Found || after.Value != seven || after.Marked {
		t.Fatalf("%q became %q: %+v, %v", data, edited, after, err)
	}
	var previous *string
	if entry.Found {
		previous = &entry.Value
		if a, b := strings.Split(string(data), "\n"), strings.Split(string(edited), "\n"); len(a) != len(b) {
			t.Fatalf("%q became %q", data, edited)
		}
	}
	text := string(data)
	restored, err := after.Replace(previous, entry.SectionAbsent(), text != "" && !strings.HasSuffix(text, "\n"))
	if err != nil || string(restored) != text {
		t.Fatalf("%q came back as %q (%v)", data, restored, err)
	}
}
