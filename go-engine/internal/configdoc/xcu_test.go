// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configdoc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
)

const (
	xcuTop   = `<?xml version="1.0" encoding="UTF-8"?>` + "\n"
	xcuRoot  = `<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`
	xcuEnd   = "</oor:items>\n"
	xcuInput = "/org.openoffice.Office.Calc/Input"
	xcuMove  = `<item oor:path="/org.openoffice.Office.Calc/Input"><prop oor:name="MoveSelection" oor:op="fuse"><value>false</value></prop></item>`
)

func xcuFile(items ...string) string {
	return xcuTop + xcuRoot + "\n" + strings.Join(append(items, ""), "\n") + xcuEnd
}

func xcuProp(name, value string) string {
	return `<item oor:path="` + xcuInput + `"><prop oor:name="` + name + `" oor:op="fuse"><value>` + value + `</value></prop></item>`
}

func text(value string) *string { return &value }

// What LibreOffice 24.2 wrote itself: set members, localized values, lists, nil
// and typed values, control characters. The declared shape is read beside them.
func TestXCUReadsAndEditsAFileOfTheRealApp(t *testing.T) {
	data, err := os.ReadFile("testdata/registrymodifications.xcu")
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []string{"<it>", "<unicode ", "&#xD;", "&#9;", `xsi:nil="true"`, `oor:type="xs:string"`, `xml:lang="en-US"`, `oor:op="replace"`} {
		if !bytes.Contains(data, []byte(shape)) {
			t.Errorf("the real file lacks %s", shape)
		}
	}
	doc, err := ParseXCU(data)
	if err != nil {
		t.Fatal(err)
	}
	const group, key = "/org.openoffice.Office.Common/AutoCorrect", "ReplaceSingleQuote"
	if value, found, err := doc.Value(group, key); err != nil || !found || value != "false" {
		t.Fatalf("value %q, %v, %v", value, found, err)
	}
	if _, found, err := doc.Value(xcuInput, "MoveSelection"); err != nil || found {
		t.Fatalf("absent value: %v, %v", found, err)
	}
	// Another shape at the place that is asked for is no answer.
	if _, _, err := doc.Value("/org.openoffice.Office.Common/Misc", "MaxOpenDocuments"); err == nil {
		t.Error("a nil value was read")
	}

	changed := xcuReplace(t, data, group, key, text("true"))
	at := bytes.Index(data, []byte(`"ReplaceSingleQuote" oor:op="fuse"><value>`)) + len(`"ReplaceSingleQuote" oor:op="fuse"><value>`)
	if want := string(data[:at]) + "true" + string(data[at+len("false"):]); string(changed) != want {
		t.Error("more than the value changed")
	}
	added := xcuReplace(t, data, xcuInput, "MoveSelection", text("false"))
	end := bytes.LastIndex(data, []byte("</oor:items>"))
	if rest, ok := bytes.CutPrefix(added, data[:end]); !ok || !bytes.HasPrefix(rest, []byte(xcuMove)) || !bytes.HasSuffix(rest, data[end:]) {
		t.Error("the item was not added before the end")
	}
	if back := xcuReplace(t, added, xcuInput, "MoveSelection", nil); !bytes.Equal(back, data) {
		t.Error("removing the item did not give the file back")
	}
}

func xcuReplace(t *testing.T, data []byte, path, name string, value *string) []byte {
	t.Helper()
	doc, err := ParseXCU(data)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := doc.Replace(path, name, value)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ParseXCU(edited)
	if err != nil {
		t.Fatalf("the edited file: %v\n%s", err, edited)
	}
	got, found, err := after.Value(path, name)
	if err != nil || found != (value != nil) || value != nil && got != *value {
		t.Fatalf("read back %q, %v, %v", got, found, err)
	}
	return edited
}

func TestXCUKeepsCommentsOrderAndLineEnds(t *testing.T) {
	const comment = "<!-- mine: é <item> & more -->"
	windows := strings.ReplaceAll(xcuFile(comment, xcuProp("A", "1"), comment), "\n", "\r\n")
	for name, tc := range map[string]struct{ before, value, after string }{
		"a line of its own":      {xcuFile(comment, xcuProp("A", "1")), "true", xcuFile(comment, xcuProp("A", "1"), xcuProp("New", "true"))},
		"Windows line ends":      {windows, "true", strings.Replace(windows, "</oor:items>", xcuProp("New", "true")+"\r\n</oor:items>", 1)},
		"one line":               {xcuRoot + xcuProp("A", "1") + "</oor:items>", "7", xcuRoot + xcuProp("A", "1") + xcuProp("New", "7") + "</oor:items>"},
		"no items":               {xcuFile(), "true", xcuFile(xcuProp("New", "true"))},
		"an indented end":        {xcuRoot + "\n  </oor:items>", "7", xcuRoot + "\n  " + xcuProp("New", "7") + "</oor:items>"},
		"a comment after it all": {xcuFile() + comment, "7", xcuFile(xcuProp("New", "7")) + comment},
	} {
		added := xcuReplace(t, []byte(tc.before), xcuInput, "New", text(tc.value))
		if string(added) != tc.after {
			t.Errorf("%s: added\n%s\nwant\n%s", name, added, tc.after)
		}
		if back := xcuReplace(t, added, xcuInput, "New", nil); string(back) != tc.before {
			t.Errorf("%s: removed\n%s\nwant\n%s", name, back, tc.before)
		}
	}
	spaced := xcuRoot + "\n <item oor:path = '" + xcuInput + "' >\n  <prop oor:op=\"fuse\" oor:name='A'>" + comment + "<value >1</value ></prop>\n </item >\n</oor:items>"
	if got, want := string(xcuReplace(t, []byte(spaced), xcuInput, "A", text("2"))), strings.Replace(spaced, ">1<", ">2<", 1); got != want {
		t.Errorf("edited\n%s\nwant\n%s", got, want)
	}
}

// A line end goes with the item that has the line for itself, and stays with what
// else is on the line.
func TestXCURemovesTheLineOnlyWithItsItem(t *testing.T) {
	a, b := xcuProp("A", "1"), xcuProp("B", "2")
	for name, tc := range map[string]struct{ before, after string }{
		"a line of its own":     {xcuFile(b, a, b+"<!-- -->"), xcuFile(b, b+"<!-- -->")},
		"after another item":    {xcuFile(b+a, "<!-- -->"), xcuFile(b, "<!-- -->")},
		"before another item":   {xcuFile(a+b, "<!-- -->"), xcuFile(b, "<!-- -->")},
		"after white space":     {xcuFile("  "+a, b), xcuFile("  ", b)},
		"after the root":        {xcuRoot + a + "\n" + b + "</oor:items>", xcuRoot + "\n" + b + "</oor:items>"},
		"an empty line follows": {xcuFile(a, "", b), xcuFile("", b)},
	} {
		for _, end := range []string{"\n", "\r\n"} {
			// B would stand twice where the case has it twice.
			content, want := strings.ReplaceAll(tc.before, "\n", end), strings.ReplaceAll(tc.after, "\n", end)
			content, want = strings.Replace(content, `"B"`, `"C"`, 1), strings.Replace(want, `"B"`, `"C"`, 1)
			if got := xcuReplace(t, []byte(content), xcuInput, "A", nil); string(got) != want {
				t.Errorf("%s, %q: left\n%q\nwant\n%q", name, end, got, want)
			}
		}
	}
}

// The work of reading grows with the size of the file and not with its square:
// the bytes that are allocated, and the languages that are compared.
func TestXCUReadsInLinearWork(t *testing.T) {
	const count = 40_000
	var languages, properties, nodes strings.Builder
	for i := range count {
		fmt.Fprintf(&languages, `<value xml:lang="l%d">x</value>`, i)
	}
	for i := range count / 10 {
		fmt.Fprintf(&properties, `<prop oor:name="p%d"/>`, i)
		fmt.Fprintf(&nodes, `<node oor:name="p%d"/>`, i)
	}
	long := strings.Repeat("n", 40_000)
	for name, content := range map[string]string{
		"comments in a value":       xcuFile(xcuProp("A", strings.Repeat("abc<!---->", count))),
		"comments between items":    xcuFile(strings.Repeat("<!-- -->", count)),
		"languages":                 xcuFile(`<item oor:path="/a.B"><prop oor:name="A">` + languages.String() + `</prop></item>`),
		"properties of a long path": xcuFile(`<item oor:path="/` + long + `">` + properties.String() + `</item>`),
		"nodes of a long node":      xcuFile(`<item oor:path="/a.B"><node oor:name="` + long + `">` + nodes.String() + `</node></item>`),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		s := xcuScanner{data: []byte(content), doc: &XCU{}}
		if err := s.document(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		if used := (after.TotalAlloc - before.TotalAlloc) / uint64(len(content)); used > 200 {
			t.Errorf("%s: %d bytes allocated for each byte of the file", name, used)
		}
		if s.compared > count {
			t.Errorf("%s: %d comparisons for %d values", name, s.compared, count)
		}
	}
}

func TestNewXCUIsWhatTheAppWrites(t *testing.T) {
	data, err := os.ReadFile("testdata/registrymodifications.xcu")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	head, tail, _ := bytes.Cut(NewXCU(), []byte("</oor:items>"))
	if !bytes.HasPrefix(data, head) || !bytes.HasSuffix(data, append([]byte("</oor:items>"), tail...)) {
		t.Fatalf("an empty file is %q", NewXCU())
	}
}

// Nothing of these files is read, whichever value is asked for.
func TestXCURefusesWhatItDoesNotUnderstand(t *testing.T) {
	item := func(body string) string { return xcuFile(`<item oor:path="/a.B/C">` + body + `</item>`) }
	deep := strings.Repeat(`<node oor:name="n">`, xcuMaxDepth) + strings.Repeat("</node>", xcuMaxDepth)
	for name, data := range map[string]string{
		"nothing":                    "",
		"text":                       "hello",
		"no root":                    xcuTop,
		"cut short":                  xcuTop + xcuRoot + "\n" + xcuMove,
		"cut inside an item":         xcuFile(xcuMove)[:len(xcuTop+xcuRoot)+60],
		"two roots":                  xcuFile() + xcuRoot + xcuEnd,
		"text after the root":        xcuFile() + "x",
		"text before the root":       "x" + xcuFile(),
		"text between items":         xcuFile("x"),
		"byte order mark":            "\xEF\xBB\xBF" + xcuFile(),
		"not UTF-8":                  xcuFile(xcuProp("A", "\xff")),
		"UTF-16":                     "\xFF\xFE<\x00o\x00",
		"another encoding":           strings.Replace(xcuFile(), "UTF-8", "ISO-8859-1", 1),
		"another XML version":        strings.Replace(xcuFile(), "1.0", "1.1", 1),
		"control character":          xcuFile(xcuProp("A", "\x01")),
		"DOCTYPE":                    xcuTop + "<!DOCTYPE x>" + xcuRoot + xcuEnd,
		"DOCTYPE with an entity":     xcuTop + `<!DOCTYPE x [<!ENTITY e SYSTEM "file:///etc/passwd">]>` + xcuRoot + xcuEnd,
		"processing instruction":     xcuFile("<?php x ?>"),
		"CDATA":                      xcuFile(xcuProp("A", "<![CDATA[1]]>")),
		"unknown entity":             xcuFile(xcuProp("A", "&nbsp;")),
		"open entity":                xcuFile(xcuProp("A", "&amp")),
		"other character reference":  xcuFile(xcuProp("A", "&#49;")),
		"other spelling of a break":  xcuFile(xcuProp("A", "&#10;")),
		"end of CDATA in text":       xcuFile(xcuProp("A", "]]>")),
		"two hyphens in a comment":   xcuFile("<!-- a -- b -->"),
		"open comment":               xcuFile("<!-- a"),
		"component data":             strings.ReplaceAll(xcuFile(), "oor:items", "oor:component-data"),
		"root without prefix":        `<items xmlns="http://openoffice.org/2001/registry"></items>`,
		"empty root tag":             strings.TrimSuffix(xcuRoot, ">") + "/>",
		"no namespace":               "<oor:items></oor:items>",
		"another meaning of oor":     strings.Replace(xcuFile(), "2001/registry", "2002/registry", 1),
		"another meaning of xsi":     strings.Replace(xcuFile(), "XMLSchema-instance", "XMLSchema", 1),
		"default namespace":          strings.Replace(xcuFile(), "<oor:items ", `<oor:items xmlns="urn:x" `, 1),
		"another prefix":             strings.Replace(xcuFile(), "<oor:items ", `<oor:items xmlns:o="http://openoffice.org/2001/registry" `, 1),
		"namespace bound again":      xcuFile(strings.Replace(xcuMove, "<item ", `<item xmlns:oor="urn:x" `, 1)),
		"attribute without prefix":   xcuFile(strings.Replace(xcuMove, "oor:path", "path", 1)),
		"xsi without a namespace":    `<oor:items xmlns:oor="http://openoffice.org/2001/registry"><item oor:path="/a.B/C"><prop oor:name="A" oor:op="fuse"><value xsi:nil="true"/></prop></item></oor:items>`,
		"attribute twice":            xcuFile(`<item oor:path="/a.B/C" oor:path="/a.B/D"></item>`),
		"attribute without quotes":   xcuFile(`<item oor:path=/a.B/C></item>`),
		"attributes without a space": xcuFile(`<item oor:path="/a.B/C"><prop oor:name="A"oor:op="fuse"><value>1</value></prop></item>`),
		"less-than in an attribute":  xcuFile(`<item oor:path="/a.B/<"></item>`),
		"no path":                    xcuFile(`<item></item>`),
		"unknown element":            item("<other/>"),
		"unknown attribute":          item(`<prop oor:name="A" oor:op="fuse" oor:x="1"><value>1</value></prop>`),
		"unknown operation":          item(`<prop oor:name="A" oor:op="melt"><value>1</value></prop>`),
		"no name":                    item(`<prop oor:op="fuse"><value>1</value></prop>`),
		"finalized property":         item(`<prop oor:name="A" oor:op="fuse" oor:finalized="true"><value>1</value></prop>`),
		"finalized node":             item(`<node oor:name="A" oor:finalized="true"></node>`),
		"mandatory node":             item(`<node oor:name="A" oor:mandatory="true"></node>`),
		"external value":             item(`<prop oor:name="A" oor:op="fuse"><value oor:external="x y"/></prop>`),
		"value in a node":            item(`<node oor:name="A"><value>1</value></node>`),
		"item in an item":            item(xcuMove),
		"element in unicode":         item(`<prop oor:name="A" oor:op="fuse"><value><unicode oor:scalar="1"><it/></unicode></value></prop>`),
		"two values":                 item(`<prop oor:name="A" oor:op="fuse"><value>1</value><value>2</value></prop>`),
		"wrong end tag":              item(`<node oor:name="A"></prop>`),
		"text beside a value":        item(`<prop oor:name="A" oor:op="fuse">x<value>1</value></prop>`),
		"too deep":                   item(deep),
		"too many items":             xcuTop + xcuRoot + strings.Repeat(`<item oor:path="/a.B/C"/>`, xcuMaxItems+1) + xcuEnd,
		"a property twice":           xcuFile(xcuMove, xcuProp("A", "1"), xcuProp("A", "1")),
		"a property twice, typed":    xcuFile(xcuProp("A", "1"), strings.Replace(xcuProp("A", "1"), `oor:op`, `oor:type="xs:int" oor:op`, 1)),
		"twice in two spellings":     xcuFile(`<item oor:path="/a.B/T['C']"><prop oor:name="A" oor:op="fuse"><value>1</value></prop></item>`, `<item oor:path="/a.B/C"><prop oor:name="A" oor:op="fuse"><value>1</value></prop></item>`),
		"path without a slash":       xcuFile(`<item oor:path="a.B/C"></item>`),
		"path with a final slash":    xcuFile(`<item oor:path="/a.B/C/"></item>`),
		"path with an empty name":    xcuFile(`<item oor:path="/a.B//C"></item>`),
		"path with an open bracket":  xcuFile(`<item oor:path="/a.B/C['x"></item>`),
		"path with another entity":   xcuFile(`<item oor:path="/a.B/C['&amp;lt;']"></item>`),
		"a quote in a member":        xcuFile(`<item oor:path="/a.B/C['x'y']"></item>`),
		"a double quote in a member": xcuFile(`<item oor:path='/a.B/C["x"y"]'></item>`),
		"U+FFFE":                     xcuFile(xcuProp("A", "\uFFFE")),
		"U+FFFF":                     xcuFile("<!-- \uFFFF -->"),
		"nil with a number":          item(`<prop oor:name="A" oor:op="fuse"><value xsi:nil="1"/></prop>`),
		"nil with another word":      item(`<prop oor:name="A" oor:op="fuse"><value xsi:nil="yes"/></prop>`),
		"twice in a node":            item(`<node oor:name="n"><prop oor:name="A"/><prop oor:name="A"/></node>`),
		"twice in a deeper node":     item(`<node oor:name="n"><node oor:name="m"><prop oor:name="A"/><prop oor:name="A"/></node></node>`),
		"twice in two nodes":         item(`<node oor:name="n"><prop oor:name="A"/></node><node oor:name="n"><prop oor:name="A"/></node>`),
		"in a node and in an item":   xcuFile(`<item oor:path="/a.B/C"><node oor:name="n"><prop oor:name="A"/></node></item>`, `<item oor:path="/a.B/C/n"><prop oor:name="A" oor:op="fuse"><value>1</value></prop></item>`),
	} {
		if doc, err := ParseXCU([]byte(data)); err == nil {
			t.Errorf("%s was read: %+v", name, doc)
		} else if CodeOf(err) != CodeMalformedXCU {
			t.Errorf("%s: %v has no code", name, err)
		}
	}
}

// The rest of the file is understood, and the place that is asked for holds
// something else than the one accepted shape.
func TestXCURefusesAnotherShapeAtTheNamedPlace(t *testing.T) {
	path := func(at, body string) string { return `<item oor:path="` + at + `">` + body + `</item>` }
	const value = `<value>true</value>`
	prop := func(attributes, body string) string {
		return `<prop oor:name="MoveSelection"` + attributes + `>` + body + `</prop>`
	}
	for name, other := range map[string]string{
		"a type":              path(xcuInput, prop(` oor:op="fuse" oor:type="xs:boolean"`, value)),
		"no operation":        path(xcuInput, prop("", value)),
		"replaced":            path(xcuInput, prop(` oor:op="replace"`, value)),
		"removed":             path(xcuInput, `<prop oor:name="MoveSelection" oor:op="remove"/>`),
		"nil":                 path(xcuInput, prop(` oor:op="fuse"`, `<value xsi:nil="true"/>`)),
		"an empty tag":        path(xcuInput, prop(` oor:op="fuse"`, `<value/>`)),
		"no value":            path(xcuInput, prop(` oor:op="fuse"`, ``)),
		"a language":          path(xcuInput, prop(` oor:op="fuse"`, `<value xml:lang="en">true</value>`)),
		"a list":              path(xcuInput, prop(` oor:op="fuse"`, `<value><it>true</it></value>`)),
		"a comment in it":     path(xcuInput, prop(` oor:op="fuse"`, `<value>tr<!-- -->ue</value>`)),
		"beside another":      path(xcuInput, `<prop oor:name="A" oor:op="fuse"><value>1</value></prop>`+prop(` oor:op="fuse"`, value)),
		"a nested node":       path("/org.openoffice.Office.Calc", `<node oor:name="Input">`+prop(` oor:op="fuse"`, value)+`</node>`),
		"a node above it":     path("/org.openoffice.Office.Calc", `<node oor:name="Input" oor:op="replace"></node>`),
		"as a language value": path(xcuInput+"/MoveSelection", `<value xml:lang="en">true</value>`),
		"below it":            path(xcuInput+"/MoveSelection/x", ``),
		"an empty item":       path(xcuInput, ``),
		"another spelling":    path("/org.openoffice.Office.Calc/T['Input']", prop(` oor:op="fuse"`, value)),
	} {
		doc, err := ParseXCU([]byte(xcuFile(other, xcuProp("Other", "7"))))
		if err != nil {
			t.Errorf("%s: the file was refused: %v", name, err)
			continue
		}
		if got, found, err := doc.Value(xcuInput, "MoveSelection"); err == nil {
			t.Errorf("%s was read as %q, %v", name, got, found)
		}
		if _, err := doc.Replace(xcuInput, "MoveSelection", text("true")); err == nil {
			t.Errorf("%s was written", name)
		}
	}
	doc, err := ParseXCU([]byte(xcuFile(xcuProp("A", "a &amp; &lt;b&gt; &quot;&apos;"))))
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := doc.Value(xcuInput, "A"); err != nil || got != `a & <b> "'` {
		t.Errorf("entities give %q, %v", got, err)
	}
	for _, bad := range []string{"", "a b", "a<b", "a&b", "\n", "é"} {
		if _, err := doc.Replace(xcuInput, "A", &bad); err == nil {
			t.Errorf("wrote %q", bad)
		}
	}
	for _, address := range [][2]string{{"", "A"}, {"/a.B", ""}, {"a.B/C", "A"}, {"/a.B/", "A"}, {"/a.B/C['x']", "A"}, {"/a.B", "A/B"}, {"/a B", "A"}} {
		if ValidateXCUAddress(address[0], address[1]) == nil {
			t.Errorf("address %q was accepted", address)
		}
	}
}

// Whatever ParseXCU accepts is well-formed for another parser, and an edit
// changes one value: the way back gives the same bytes.
func FuzzXCU(f *testing.F) {
	real, err := os.ReadFile("testdata/registrymodifications.xcu")
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{
		string(real), xcuFile(), xcuFile(xcuMove), xcuRoot + xcuMove + "</oor:items>", string(NewXCU()),
		xcuFile("<!-- c -->", xcuProp("MoveSelection", "true"), `<item oor:path="/a.B/T['x/&amp;amp;']"><node oor:name="n" oor:op="replace"/></item>`),
	} {
		f.Add([]byte(seed), "true")
	}
	f.Fuzz(func(t *testing.T, data []byte, value string) {
		doc, err := ParseXCU(data)
		if err != nil {
			return
		}
		decoder := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := decoder.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("not well-formed: %v", err)
			}
		}
		before, found, err := doc.Value(xcuInput, "MoveSelection")
		if err != nil {
			return
		}
		edited, err := doc.Replace(xcuInput, "MoveSelection", &value)
		if err != nil {
			return
		}
		after, err := ParseXCU(edited)
		if err != nil {
			t.Fatalf("the edited file: %v", err)
		}
		if got, ok, err := after.Value(xcuInput, "MoveSelection"); err != nil || !ok || got != value {
			t.Fatalf("read back %q, %v, %v, want %q", got, ok, err, value)
		}
		var earlier *string
		if found {
			earlier = &before
		}
		back, err := after.Replace(xcuInput, "MoveSelection", earlier)
		if err != nil {
			return // the earlier text is not one that the engine writes
		}
		if !bytes.Equal(back, data) {
			t.Fatalf("the way back gives\n%q\nwant\n%q", back, data)
		}
	})
}
