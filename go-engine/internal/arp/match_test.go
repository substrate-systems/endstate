// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	// "key | name | version | publisher", without a publisher the common one.
	fields := func(text string) (f [4]string) {
		f[3] = "Example Software"
		for i, part := range strings.Split(text, "|") {
			f[i] = strings.TrimSpace(part)
		}
		return f
	}
	for _, tc := range []struct {
		name        string
		known, list []string
		want        []string // the keys for each known entry, with "?" when nobody can say
	}{
		{"the same key", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{9} | Other | 1", "{1} | Tool 1.3 | 1.3"}, []string{"{1}"}},
		{"another letter case", []string{"Tool_is1 | Tool | 1.2 | EXAMPLE software"}, []string{"tool_IS1 | Tool | 1.3"}, []string{"tool_IS1"}},
		{"a new key with the version", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{2} | Tool 1.3 | 1.3", "{3} | Other | 1"}, []string{"{2}"}},
		{"a new key and a name without a version", []string{"{1} | Tool | 1.2"}, []string{"{2} | Tool | 1.3"}, []string{"{2}"}},
		{"the version is one number", []string{"{1} | Tool 7 | 7"}, []string{"{2} | Tool 8 | 8"}, []string{"{2}"}},
		{"a version in brackets", []string{"{1} | Tool (version 1.2.0) x64 | 1.2.0"}, []string{"{2} | Tool (version 1.3) x64 | 1.3"}, []string{"{2}"}},
		{"nothing like it", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{2} | Other 1.2 | 1.2"}, []string{""}},
		{"an empty list", []string{"{1} | Tool 1.2 | 1.2"}, nil, []string{""}},

		{"the old key is still there", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{1} | Tool 1.2 | 1.2", "{2} | Tool 1.3 | 1.3"}, []string{"{1}"}},
		{"two entries fit", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{2} | Tool 1.3 | 1.3", "{3} | Tool 1.4 | 1.4"}, []string{"{2} {3} ?"}},
		{"two known entries fit", []string{"{1} | Tool 1.2 | 1.2", "{2} | Tool 1.3 | 1.3"}, []string{"{3} | Tool 1.4 | 1.4"}, []string{"{3} ?", "{3} ?"}},
		{"the other one is known too", []string{"{1} | Tool 1.2 | 1.2", "{2} | Tool 1.3 | 1.3"}, []string{"{2} | Tool 1.3 | 1.3"}, []string{"", "{2}"}},
		{"two copies with one key", []string{"tool | Tool | 1.2"}, []string{"tool | Tool | 1.2", "tool | Tool | 1.1"}, []string{"tool tool"}},

		{"another publisher and the same key", []string{"{1} | Tool 1.2 | 1.2"}, []string{"{1} | Tool 1.3 | 1.3 | Example Holding"}, []string{"{1}"}},
		{"no publisher any more", []string{"{1} | Tool | 1.2"}, []string{"{1} | Tool | 1.2 | "}, []string{"{1}"}},
		{"another publisher and another program with the key", []string{"{1} | Tool | 1.2"}, []string{"{1} | Tool Helper | 1.2 | Example Holding"}, []string{"{1} ?"}},
		{"another publisher, and another copy with the key", []string{"{1} | Tool | 1.2"}, []string{"{1} | Tool | 1.2 | Example Holding", "{1} | Tool | 1.2"}, []string{"{1}"}},
		{"another publisher, and two known entries have the key", []string{"{1} | Tool | 1.2", "{1} | Tool | 1.2 | Other"}, []string{"{1} | Tool | 1.3 | Example Holding"}, []string{"{1} ?", "{1} ?"}},
		{"another publisher and another key", []string{"{1} | Tool | 1.2"}, []string{"{2} | Tool | 1.3 | Example Holding"}, []string{"{2} ?"}},
		{"the first part of the version", []string{"{1} | Studio 19 | 19.0"}, []string{"{2} | Studio 20 | 20.0"}, []string{"{2}"}},
		{"a number that is not the version", []string{"{1} | Studio 2019 | 16.1"}, []string{"{2} | Studio 2022 | 17.0"}, []string{"{2} ?"}},
		{"the version of something else", []string{"{1} | Tool for Lib 4.8 | 1.0"}, []string{"{2} | Tool for Lib 3.5 | 1.0"}, []string{"{2} ?"}},
		{"a new entry without a version", []string{"{1} | Tool 1.2 | "}, []string{"{2} | Tool 1.3 | "}, []string{"{2} ?"}},
		{"a known entry without a version", []string{"{1} | Tool 1.2 x64 | "}, []string{"{2} | Tool 1.3 x64 | 1.3"}, []string{"{2}"}},
		{"one number, and nobody knows the version", []string{"{1} | Tool 7 | "}, []string{"{2} | Tool 8 | 8.0"}, []string{"{2} ?"}},
		{"another architecture", []string{"{1} | Tool (x86) | 1.2"}, []string{"{2} | Tool (x64) | 1.3"}, []string{"{2} ?"}},
		{"a name of numbers", []string{"{1} | 2048 | 1.0"}, []string{"{2} | 4096 | 1.0"}, []string{""}},
		{"no name in the save", []string{"{1} | | "}, []string{"{2} | Tool | 1.3", "{3} | Tool | 1 | Another"}, []string{"{2} ?"}},
		{"no key in the save", []string{" | Suite | 1.0 | "}, []string{"{2} | Suite | 1.0", "{3} | Suite Helper | 1.0", "{4} | Suitecase | 1.0"}, []string{"{2} {3} ?"}},
		{"only a name, and its entry is known", []string{" | Suite | 1.0 | ", "{2} | Suite | 1.0"}, []string{"{2} | Suite | 1.0"}, []string{"", "{2}"}},
		{"the architecture is only in one of the names", []string{"{1} | Tool 1.2 (x64) | 1.2"}, []string{" | Tool | 1.3 | "}, []string{" ?"}},
		{"a version of letters that nobody knows", []string{"{1} | Tool r3 (x64) | "}, []string{"{2} | Tool (x64) | r4", " | Tool | r3 | ", "{3} | Tool | r4 | Another"}, []string{"{2}  ?"}},
		{"nothing in the save", []string{" | | | "}, []string{"{2} | Tool | 1.3 | "}, []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var known []Known
			for _, text := range tc.known {
				f := fields(text)
				known = append(known, Known{Key: f[0], Name: f[1], Version: f[2], Publisher: f[3]})
			}
			var list []Entry
			for _, text := range tc.list {
				f := fields(text)
				list = append(list, Entry{Key: f[0], DisplayName: f[1], DisplayVersion: f[2], Publisher: f[3]})
			}
			var got []string
			for _, found := range Match(known, list) {
				var words []string
				for _, j := range found.Entries {
					words = append(words, list[j].Key)
				}
				if len(words) > 0 && !found.Sure {
					words = append(words, "?")
				}
				got = append(got, strings.Join(words, " "))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("found %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMayBeNamed(t *testing.T) {
	for _, tc := range []struct {
		name, entry, version string
		want                 bool
	}{
		{"flatcodestudio", "Flat Code Studio", "1.0", true},
		{"flat-code-studio", "Flat Code Studio 1.0 (x64)", "1.0", true},
		{"flat.notes", "Flat Notes", "", true},
		{"tool", "Tool", "1.0", true},
		{"tool", "Tool 1.2", "1.2", true},
		{"tool", "Tool r3", "r3", true},
		{"tool3", "Tool 3", "3", true},
		{"python 3.12", "Python", "3.13", false}, // a number of the package is a part of its name
		{"tool++", "Tool", "1.0", false},
		{"codestudio", "Example Code Studio", "1.0", false},
		{"tool.install", "Tool", "1.0", false},
		{"python", "Python 3.11 Launcher", "3.11", false},
		{"", "", "", false},
		{"!", "?", "", false},
	} {
		if got := MayBeNamed(tc.name, tc.entry, tc.version); got != tc.want {
			t.Errorf("MayBeNamed(%q, %q, %q) = %v", tc.name, tc.entry, tc.version, got)
		}
		found := Match([]Known{{Name: tc.name, Package: true}}, []Entry{{Key: "{1}", DisplayName: tc.entry, DisplayVersion: tc.version, Publisher: "Example"}})[0]
		if tc.want && (len(found.Entries) != 1 || found.Sure) {
			t.Errorf("%q and %q: %+v, want a possible one", tc.name, tc.entry, found)
		}
	}
}

func TestNameWithoutVersion(t *testing.T) {
	for name, want := range map[string]string{
		"Example Tool 3.11.4 (64-bit)": "example tool (64-bit)",
		"Example Tool v3.11":           "example tool",
		"Example Tool (3.11.4)":        "example tool",
		"Example Tool 3.11.4.0":        "example tool",
		"Example Tool 2024":            "example tool 2024",
		"  Example   Tool - 3 ":        "example tool",
		"Example Tool 3.12":            "example tool 3.12",
	} {
		if got := NameWithoutVersion(name, " 3.11.4"); got != want {
			t.Errorf("NameWithoutVersion(%q) = %q, want %q", name, got, want)
		}
	}
	if got := NameWithoutVersion("Example Tool 3", ""); got != "example tool 3" {
		t.Errorf("without a version: %q", got)
	}
}

// A computer has some hundred entries, and a save as many apps.
func BenchmarkMatch(b *testing.B) {
	var known []Known
	var list []Entry
	for i := range 400 {
		name := fmt.Sprintf("Example Tool %c%c 1.2.%d", 'A'+i%26, 'A'+i/26, i)
		known = append(known, Known{Key: fmt.Sprintf("{%d}", i), Publisher: "Example Software", Name: name})
		list = append(list, Entry{Key: fmt.Sprintf("{%d}", i+200), Publisher: "Example Software", DisplayName: name})
	}
	for b.Loop() {
		Match(known, list)
	}
}

func TestProgramName(t *testing.T) {
	for name, want := range map[string]string{
		"Example 6":                    "Example",
		"Example 7.0.0-beta.80+abc":    "Example",
		"Example 1.4-nightly (64-bit)": "Example",
		"Example (x64 en-US)":          "Example",
		"Example (x64 de)":             "Example",
		"Example (x64) version 1.29.2": "Example",
		"Example 17 Player":            "Example Player",
		"Example (Preview) 0.90.1 x64": "Example (Preview)",
		"Example 3D":                   "Example 3D",
		"7-Example 23.01 (x64)":        "7-Example",
	} {
		if got := ProgramName(name); got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
}

func TestTheProgramOfAnEntry(t *testing.T) {
	for _, same := range [][]string{
		{"Example Tuner", "Example Tuner 4.6", "Example Tuner 4.6.6 Beta 5", "Example Tuner version 4.7 (x64)", "Example Tuner 4.6 (User)", "example-tuner 4.6.6 RC1"},
		{"Example Tuner Beta", "Example Tuner Beta 4.6"},
		{"Example Runtime 8", "Example Runtime 8 Update 381", "Example Runtime 8 Update 391"},
		{"Example 2", "Example 2 (64-bit)"},
		{"Example 3"},
		{"Example Office", "Example Office 24.8.4.2 (en-US)"},
		{"Example Office Help Pack", "Example Office 24.8 Help Pack"},
	} {
		for _, name := range same {
			if !SameProgram(same[0], name) {
				t.Errorf("%q is %q and %q is %q", same[0], Program(same[0]), name, Program(name))
			}
		}
	}
	programs := []string{"Example Tuner", "Example Tuner Beta 4.6", "Example Runtime 8 Update 381", "Example 2", "Example 3", "Example Office 24.8", "Example Office 24.8 Help Pack", "Example Tuner++"}
	for i, one := range programs {
		for _, other := range programs[:i] {
			if SameProgram(one, other) {
				t.Errorf("%q and %q are both %q", one, other, Program(one))
			}
		}
	}
	if NewerFirst("4.10", "4.9") >= 0 || NewerFirst("4.9", "4.9.1") <= 0 || NewerFirst("4.09", "4.9") != 0 {
		t.Error("versions are not in the order of their numbers")
	}
}

func TestPublisherKey(t *testing.T) {
	for publisher, want := range map[string]string{
		"JetBrains s.r.o.": "jetbrains", "JETBRAINS S.R.O": "jetbrains", "JetBrains": "jetbrains", "KDE e.V.": "kde", "Capture One A/S": "captureone",
		"Discord Inc.": "discord", "Sublime HQ Pty Ltd": "sublimehq", "Example, LLC ": "example", "Bitwig GmbH": "bitwig", "Arduino SA": "arduino",
		`Google\Chrome`: "googlechrome", "Google LLC": "google", "Coda": "coda", "Example Co-op": "examplecoop", "Inc.": "inc", "Ltd Ltd": "ltd", "": "", " - ": "",
		"The Example community, https://www.example.org": "theexamplecommunityexampleorg", "The Example Community, www.example.org": "theexamplecommunityexampleorg",
		"HTTP://example.org": "exampleorg", "https://www.": "", "Awww. Example": "awwwexample", "Example Person <person@example.org>": "exampleperson",
	} {
		if got := PublisherKey(publisher); got != want {
			t.Errorf("%q: %q, want %q", publisher, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	known, none, writesNone := AnyOf([]string{"example", "exampleold"}), AnyOf(nil), AnyOf([]string{""})
	for _, c := range []struct {
		key, publisher string
		madeBy         func(string) bool
		want, longer   Judgement // for the name of the program, and for one that has more words
	}{
		{"{A}", "Example Ltd.", known, Proven, Proven},
		{"{A}", "Example Old, https://www.", known, Proven, Proven},
		{"{A}", " - ", known, Named, Named},
		{"{A}", "Other Ltd", known, Doubtful, Another},
		{"{A}", "Other Ltd", none, Named, Named},
		{"{A}", "", none, Named, Named},
		{"{A}", "", writesNone, Proven, Proven},
		{"{A}", "Other Ltd", writesNone, Doubtful, Another},
		{"Example_is1", "Example", known, Proven, Proven}, // the key of an ordinary installer
		{"Steam App 12", "Example", known, Another, Another},
		{"1207658924_is1", "", none, Another, Another},
		{"0123456789abcdef0123456789abcdef", "", writesNone, Another, Another},
	} {
		if got, longer := Judge(c.key, c.publisher, true, c.madeBy), Judge(c.key, c.publisher, false, c.madeBy); got != c.want || longer != c.longer {
			t.Errorf("%s of %q: %d and %d, want %d and %d", c.key, c.publisher, got, longer, c.want, c.longer)
		}
	}
}
