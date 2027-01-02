// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sumA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sumB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	page = `"manual": {"launch": "https://www.example.com/tool?lang=en"}`
)

// link is a row whose download has the fields of a good one, with the changes that a test names.
func link(id string, rest string, changes ...string) string {
	fields := map[string]string{
		"url": `"https://downloads.example.com/tool.zip"`, "sha256": `"` + sumA + `"`, "kind": `"zip"`,
		"version": `"1.2"`, "program": `"tool/Tool.exe"`, "signer": `""`,
	}
	for _, change := range changes {
		name, value, _ := strings.Cut(change, "=")
		if value == "" {
			delete(fields, name)
			continue
		}
		fields[name] = value
	}
	list := make([]string, 0, len(fields))
	for name, value := range fields {
		list = append(list, fmt.Sprintf("%q: %s", name, value))
	}
	return fmt.Sprintf(`{"id": %q, "displayName": "Tool %s", "download": {%s}, %s}`, id, id, strings.Join(list, ", "), rest)
}

func loadApps(t *testing.T, rows ...string) []App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setup.jsonc")
	if err := os.WriteFile(path, []byte(`{"version": 1, "apps": [`+strings.Join(rows, ",\n")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("a link must never make a setup unreadable: %v", err)
	}
	return m.Apps
}

// A setup comes from another person or a later version. One link that this engine cannot use must
// cost one app, and not the whole setup.
func TestABadLinkSpoilsOnlyItsOwnApp(t *testing.T) {
	const git = `{"id": "git", "refs": {"windows": "Example.Git"}}`
	bad := map[string]string{
		"a kind of a later version": link("x", page, `kind="msi"`),
		"no kind":                   link("x", page, "kind="),
		"an unknown field":          link("x", page, `arguments="/S"`),
		"a field in capitals":       link("x", page, "url=", `URL="https://downloads.example.com/tool.zip"`),
		"no text in a field":        link("x", page, "version=3"),
		"null in a field":           link("x", page, "signer=null"),
		"no signer":                 link("x", page, "signer="),
		"no version":                link("x", page, `version=" "`),
		"no fields at all":          `{"id": "x", "download": "https://downloads.example.com/tool.zip", ` + page + `}`,
		"a list":                    `{"id": "x", "download": [], ` + page + `}`,
		"a short checksum":          link("x", page, `sha256="abc"`),
		"an address with a query":   link("x", page, `url="https://downloads.example.com/tool.zip?key=1"`),
		"an address with a mark":    link("x", page, `url="https://downloads.example.com/tool.zip?"`),
		"an address with a part":    link("x", page, `url="https://downloads.example.com/tool.zip#a"`),
		"an address with a user":    link("x", page, `url="https://me@downloads.example.com/tool.zip"`),
		"an address without TLS":    link("x", page, `url="http://downloads.example.com/tool.zip"`),
		"this computer":             link("x", page, `url="https://localhost/tool.zip"`),
		"this computer as a number": link("x", page, `url="https://127.0.0.1/tool.zip"`),
		"a short number":            link("x", page, `url="https://127.1/tool.zip"`),
		"the home network":          link("x", page, `url="https://[fe80::1]/tool.zip"`),
		"a name of the network":     link("x", page, `url="https://nas.local/tool.zip"`),
		"letters that look alike":   link("x", page, `url="https://dоwnloads.example.com/tool.zip"`),
		"an encoded letter":         link("x", page, `url="https://d%D0%BEwnloads.example.com/tool.zip"`),
		"an encoded turn of a text": link("x", page, `url="https://downloads%E2%80%AE.example.com/tool.zip"`),
		"a sign beside the letters": link("x", page, `url="https://downloads.example.com\"(1).example.org/tool.zip"`),
		"a number with a zone":      link("x", page, `url="https://[2606:4700::1111%25one]/tool.zip"`),
		"a backslash":               link("x", page, `url="https://downloads.example.com\\tool.zip"`),
		"a program above":           link("x", page, `program="../Tool.exe"`),
		"a program inside and out":  link("x", page, `program="tool/../../Tool.exe"`),
		"a program with a drive":    link("x", page, `program="C:/Windows/Tool.exe"`),
		"a program from the root":   link("x", page, `program="/Tool.exe"`),
		"a backslash in a program":  link("x", page, `program="tool\\Tool.exe"`),
		"another kind of program":   link("x", page, `program="tool/Tool.bat"`),
		"a hidden sign":             link("x", page, "version=\"1.2\u202e\""),
		"no page":                   link("x", `"notes": ""`),
		"no by-hand page":           link("x", `"manual": {"verifyPath": "%LOCALAPPDATA%\\Tool.exe"}`),
		"a page without TLS":        link("x", `"manual": {"launch": "http://www.example.com/"}`),
		"a page of this computer":   link("x", `"manual": {"launch": "https://127.0.0.1:8080/"}`),
		"a page with a letter":      link("x", `"manual": {"launch": "https://www.ex%D0%B0mple.com/"}`),
		"a page with a user":        link("x", `"manual": {"launch": "https://www.example.com@evil.example/"}`),
		"a package beside it":       link("x", page+`, "refs": {"windows": "Example.Tool"}`),
		"one of another system":     link("x", page+`, "refs": {"linux": "tool"}`),
		"a package manager":         link("x", page+`, "driver": "nix"`),
		"an unknown manager":        link("x", page+`, "driver": "example"`),
		"a package that is no name": link("x", page+`, "refs": {"windows": "-x"}`),
		"no id":                     link("", page),
	}
	for name, row := range bad {
		t.Run(name, func(t *testing.T) {
			apps := loadApps(t, row, git)
			app := apps[0]
			if app.Download == nil || app.Download.Problem == "" {
				t.Fatalf("no reason for the row: %+v", app.Download)
			}
			if len(app.Refs) != 0 || app.Driver != "" {
				t.Errorf("the row still has a package: %q %v", app.Driver, app.Refs)
			}
			if got := apps[1].Refs["windows"]; got != "Example.Git" {
				t.Errorf("the other app changed: %q", got)
			}
		})
	}
}

func TestAGoodLinkHasNoProblem(t *testing.T) {
	for name, row := range map[string]string{
		"as written":     link("x", page),
		"with a port":    link("x", page, `url="https://downloads.example.com:8443/tool.zip"`),
		"other letters":  link("x", page, `url="https://xn--wgv71a119e.example.com/tool.zip"`),
		"a number":       link("x", page, `url="https://1.0.0.1/tool.zip"`),
		"capitals":       link("x", page, `program="TOOL.EXE"`),
		"empty packages": link("x", page+`, "refs": {"windows": ""}`),
	} {
		if app := loadApps(t, row)[0]; app.Download.Problem != "" || app.Download.Clash != "" || app.Download.SameAs != "" {
			t.Errorf("%s: %+v", name, app.Download)
		}
	}
}

// A capital I looks like a small l, and a server has only one name.
func TestTheNameOfAServerHasSmallLetters(t *testing.T) {
	app := loadApps(t, link("x", `"manual": {"launch": "https://ExampIe.com?Lang=EN/US"}`, `url="HTTPS://DownIoads.Example.com:8443/Tool.zip"`))[0]
	if d := app.Download; d.Problem != "" || d.URL != "https://downioads.example.com:8443/Tool.zip" || app.Page() != "https://exampie.com?Lang=EN/US" {
		t.Errorf("the address is %q, the page %q, %s", d.URL, app.Page(), d.Problem)
	}
}

func TestTheRowOfALinkSaysThatItNamesAPackageToo(t *testing.T) {
	app := loadApps(t, link("x", page+`, "refs": {"windows": "Example.Tool"}`))[0]
	if !strings.Contains(app.Download.Problem, "package") {
		t.Errorf("the reason does not name the package: %q", app.Download.Problem)
	}
}

// Two rows that lead to one program must be one decision, and two rows that contradict each other
// must be none, also when an include or --only hides the other one.
func TestRowsOfASetupAreComparedWithEachOther(t *testing.T) {
	other := link("b", page, `url="https://downloads.example.com/other.zip"`, `sha256="`+sumB+`"`)
	cases := map[string]struct {
		rows   []string
		clash  []bool
		sameAs []string
	}{
		"two apps": {[]string{link("a", page), other}, []bool{false, false}, []string{"", ""}},
		"two programs of one archive": {
			[]string{link("a", page), link("b", page, `program="tool/Other.exe"`)}, []bool{true, true}, []string{"", ""}},
		"one app under two names": {[]string{link("a", page), link("b", page)}, []bool{false, false}, []string{"", "a"}},
		"one app at two places by hand": {
			[]string{
				link("a", `"manual": {"launch": "https://www.example.com/", "verifyPath": "%LOCALAPPDATA%\\a\\Tool.exe"}`),
				link("b", `"manual": {"launch": "https://www.example.com/", "verifyPath": "%LOCALAPPDATA%\\b\\Tool.exe"}`),
			}, []bool{false, false}, []string{"", "a"}},
		"one app with two pages": {
			[]string{link("a", page), link("b", `"manual": {"launch": "https://other.example.com/"}`)}, []bool{true, true}, []string{"", ""}},
		"one address, two files": {
			[]string{link("a", page), link("b", page, `sha256="`+sumB+`"`)}, []bool{true, true}, []string{"", ""}},
		"one address in two spellings": {
			[]string{link("a", page), link("b", page, `url="https://Downloads.Example.com:443/t%6Fol.zip"`, `sha256="`+sumB+`"`)},
			[]bool{true, true}, []string{"", ""}},
		"one file at two addresses": {
			[]string{link("a", page), link("b", page, `url="https://mirror.example.com/tool.zip"`, `sha256="`+strings.ToUpper(sumA)+`"`)},
			[]bool{true, true}, []string{"", ""}},
		"one id for two apps": {
			[]string{link("a", page), link("A", page, `url="https://downloads.example.com/other.zip"`, `sha256="`+sumB+`"`)},
			[]bool{true, true}, []string{"", ""}},
		"a package row with the id": {
			[]string{link("a", page), `{"id": "a", "refs": {"windows": "Example.Tool"}}`}, []bool{true, false}, []string{"", ""}},
		"a copy and a contradiction": {
			[]string{link("a", page), link("b", page), link("c", page, `program="tool/Other.exe"`)}, []bool{true, true, true}, []string{"", "", ""}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			for i, app := range loadApps(t, test.rows...) {
				if app.Download == nil {
					if app.Refs["windows"] == "" {
						t.Error("the row of a package lost it")
					}
					continue
				}
				if got := app.Download.Clash != ""; got != test.clash[i] {
					t.Errorf("row %d: contradiction = %t (%s), want %t", i, got, app.Download.Clash, test.clash[i])
				}
				if app.Download.SameAs != test.sameAs[i] {
					t.Errorf("row %d: same as %q, want %q", i, app.Download.SameAs, test.sameAs[i])
				}
			}
		})
	}
	for _, app := range loadApps(t, link("first-one", page), link("second-one", page, `program="tool/Other.exe"`)) {
		if !strings.Contains(app.Download.Clash, `"first-one"`) || !strings.Contains(app.Download.Clash, `"second-one"`) {
			t.Errorf("the message names not both: %q", app.Download.Clash)
		}
	}
}

func TestALinkOfAnIncludeIsComparedToo(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"setup.jsonc": `{"version": 1, "includes": ["more.jsonc"], "apps": [` + link("a", page) + `]}`,
		"more.jsonc":  `{"version": 1, "apps": [` + link("b", page, `program="tool/Other.exe"`) + `]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := LoadManifest(filepath.Join(dir, "setup.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range m.Apps {
		if app.Download.Clash == "" {
			t.Errorf("%s: no contradiction with the other file", app.ID)
		}
	}
}

// A setup can have thousands of rows with one address. Naming all of them in each row would fill the memory.
func TestManyContradictingRowsStaySmall(t *testing.T) {
	rows := make([]string, 0, 3000)
	for i := range cap(rows) {
		rows = append(rows, link(fmt.Sprintf("app-%d", i), page, fmt.Sprintf(`program="Tool%d.exe"`, i)))
	}
	apps := loadApps(t, rows...)
	if text := apps[2999].Download.Clash; len(text) > 2000 || !strings.Contains(text, "2980 more") {
		t.Errorf("%d bytes for one row: %.200s", len(text), text)
	}
}

// A save is read and written again. A part of a link that only a later engine knows must stay, or this
// engine would take the link for a good one the next time.
func TestALinkIsTheSameAfterItIsWrittenAgain(t *testing.T) {
	for name, row := range map[string]string{
		"a good link":         link("x", page),
		"a field not known":   link("x", page, `runsAs="administrator"`),
		"no publisher":        link("x", page, "signer="),
		"a publisher of null": link("x", page, "signer=null"),
		"another kind":        link("x", page, `kind="msi"`),
	} {
		first := loadApps(t, row)[0]
		data, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		second := loadApps(t, string(data))[0]
		again, err := json.Marshal(second)
		if err != nil {
			t.Fatal(err)
		}
		if string(again) != string(data) || second.Download.Problem != first.Download.Problem {
			t.Errorf("%s: %s with %q, and then %s with %q", name, data, first.Download.Problem, again, second.Download.Problem)
		}
	}
}
