// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configdoc

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// XCU is registrymodifications.xcu, the file in which LibreOffice keeps what a
// person changed. ParseXCU is no reader for XML in general: it knows the
// elements and attributes that LibreOffice's own writer uses
// (configmgr/source/writemodfile.cxx) and refuses a file with anything else.
//
// One shape can be read and written:
//
//	<item oor:path="PATH"><prop oor:name="NAME" oor:op="fuse"><value>TEXT</value></prop></item>
//
// What else that writer uses stands for a value that this package does not
// speak of. An edit leaves it alone, byte for byte.
type XCU struct {
	raw    []byte
	end    int                 // where the end tag of the root starts
	values map[string]xcuValue // the accepted shape, by address
	other  []string            // the addresses that something else speaks of
}

type xcuValue struct {
	text               string
	start, end         int // the text in the file
	itemStart, itemEnd int
	spelledAsMember    bool // the path names a group as Template['Name']
}

const (
	xcuMaxItems = 50_000
	xcuMaxDepth = 32
	xcuHead     = `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + "\n"
	xcuTail = "</oor:items>\n"
)

var (
	xcuDeclaration = regexp.MustCompile(`^<\?xml[ \t\r\n]+version="1\.0"([ \t\r\n]+encoding="(?i:utf-8)")?[ \t\r\n]*\?>`)
	xcuNamespaces  = map[string]string{
		"xmlns:oor": "http://openoffice.org/2001/registry",
		"xmlns:xs":  "http://www.w3.org/2001/XMLSchema",
		"xmlns:xsi": "http://www.w3.org/2001/XMLSchema-instance",
	}
	// What each element can hold. Only value, it and unicode hold no element of
	// the structure, and only value and it hold text.
	xcuElements = map[string]struct {
		attributes, children []string
		needs                string
	}{
		"oor:items": {[]string{"xmlns:oor", "xmlns:xs", "xmlns:xsi"}, []string{"item"}, "xmlns:oor"},
		"item":      {[]string{"oor:path"}, []string{"node", "prop", "value"}, "oor:path"},
		"node":      {[]string{"oor:name", "oor:op"}, []string{"node", "prop"}, "oor:name"},
		"prop":      {[]string{"oor:name", "oor:op", "oor:type"}, []string{"value"}, "oor:name"},
		"value":     {[]string{"xml:lang", "oor:op", "oor:type", "xsi:nil"}, []string{"it", "unicode"}, ""},
		"it":        {nil, []string{"unicode"}, ""},
		"unicode":   {[]string{"oor:scalar"}, nil, "oor:scalar"},
	}
	xcuOperations = []string{"fuse", "replace", "remove", "modify"}
	xcuEntities   = map[string]string{
		"amp": "&", "lt": "<", "gt": ">", "quot": `"`, "apos": "'",
		// The three character references that LibreOffice writes.
		"#9": "\t", "#xA": "\n", "#xD": "\r",
	}
	// A name inside a path has entities of its own (Data::createSegment).
	xcuNameEntities = map[string]string{"amp": "&", "quot": `"`, "apos": "'"}
	xcuWord         = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	xcuPath         = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
)

// NewXCU is a file without items as LibreOffice writes it.
func NewXCU() []byte { return []byte(xcuHead + xcuTail) }

// ValidateXCUAddress accepts the path of a group and the name of a property in
// it, both spelled out in plain names.
func ValidateXCUAddress(path, name string) error {
	if !xcuPath.MatchString(path) || !xcuWord.MatchString(name) {
		return documentError(CodeMalformedXCU, path, fmt.Errorf("a path of plain names and a property name are needed"))
	}
	return nil
}

func xcuAddress(names ...string) string { return strings.Join(names, "\x00") }

// Value gives the text at an address, and whether the file has one. It fails
// when something else than the accepted shape speaks of that place.
func (d *XCU) Value(path, name string) (text string, found bool, err error) {
	value, found, err := d.find(path, name)
	return value.text, found, err
}

func (d *XCU) find(path, name string) (value xcuValue, found bool, err error) {
	if err := ValidateXCUAddress(path, name); err != nil {
		return value, false, err
	}
	address := xcuAddress(append(strings.Split(path[1:], "/"), name)...)
	for _, other := range d.other {
		// The place itself, a node above it, or something below it.
		if other == address || strings.HasPrefix(address, other+"\x00") || strings.HasPrefix(other, address+"\x00") {
			return value, false, documentError(CodeMalformedXCU, path+"/"+name, fmt.Errorf("the value has an unsupported shape"))
		}
	}
	value, found = d.values[address]
	if value.spelledAsMember {
		return xcuValue{}, false, documentError(CodeMalformedXCU, path+"/"+name, fmt.Errorf("the path has an unsupported spelling"))
	}
	return value, found, nil
}

// Replace sets the text at an address, or removes its item when text is nil.
// Every other byte stays.
func (d *XCU) Replace(path, name string, text *string) ([]byte, error) {
	at, found, err := d.find(path, name)
	if err != nil {
		return nil, err
	}
	if text != nil && !xcuWord.MatchString(*text) {
		return nil, documentError(CodeInvalidXCUValue, path+"/"+name, fmt.Errorf("the value must be one plain word"))
	}
	splice := func(from, to int, insert string) []byte {
		return slices.Concat(d.raw[:from], []byte(insert), d.raw[to:])
	}
	switch {
	case text != nil && found:
		return splice(at.start, at.end, *text), nil
	case text != nil:
		item := `<item oor:path="` + path + `"><prop oor:name="` + name + `" oor:op="fuse"><value>` + *text + `</value></prop></item>`
		return splice(d.end, d.end, item+lineEnd(d.raw[:d.end])), nil
	case found:
		// The line goes when the item starts it.
		if lineEnd(d.raw[:at.itemStart]) != "" {
			for _, end := range []string{"\r\n", "\n"} {
				if bytes.HasPrefix(d.raw[at.itemEnd:], []byte(end)) {
					return splice(at.itemStart, at.itemEnd+len(end), ""), nil
				}
			}
		}
		return splice(at.itemStart, at.itemEnd, ""), nil
	}
	return bytes.Clone(d.raw), nil
}

// lineEnd gives the line end that data ends with, if any.
func lineEnd(data []byte) string {
	for _, end := range []string{"\r\n", "\n"} {
		if bytes.HasSuffix(data, []byte(end)) {
			return end
		}
	}
	return ""
}

// ParseXCU reads the whole file, or fails.
func ParseXCU(data []byte) (*XCU, error) {
	s := &xcuScanner{data: data, doc: &XCU{raw: data, values: map[string]xcuValue{}}, seen: map[string]bool{}}
	if err := s.document(); err != nil {
		return nil, documentError(CodeMalformedXCU, "", fmt.Errorf("byte %d: %w", s.at, err))
	}
	return s.doc, nil
}

type xcuScanner struct {
	data  []byte
	at    int
	items int
	xsi   bool // the root declares the prefix xsi
	doc   *XCU
	seen  map[string]bool // the properties that items name
}

type xcuTag struct {
	name       string
	attributes map[string]string
	start      int
	empty      bool // <name/>
	closing    bool // </name>
}

// xcuElement is an element that was read to its end.
type xcuElement struct {
	xcuTag
	text       string
	start, end int // its content in the file
	children   []*xcuElement
}

func (s *xcuScanner) document() error {
	if !utf8.Valid(s.data) {
		return fmt.Errorf("the file is not UTF-8")
	}
	if i := bytes.IndexFunc(s.data, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == '\uFFFE' || r == '\uFFFF'
	}); i >= 0 {
		s.at = i
		return fmt.Errorf("a control character")
	}
	s.at = len(xcuDeclaration.Find(s.data))
	if err := s.space(); err != nil {
		return err
	}
	root, err := s.tag()
	if err != nil {
		return err
	}
	if root.name != "oor:items" || root.empty || root.closing {
		return fmt.Errorf("the root is not oor:items")
	}
	for name, value := range root.attributes {
		if xcuNamespaces[name] != value {
			return fmt.Errorf("%s has another meaning", name)
		}
	}
	_, s.xsi = root.attributes["xmlns:xsi"]
	for {
		if err := s.space(); err != nil {
			return err
		}
		tag, err := s.tag()
		if err != nil {
			return err
		}
		if tag.closing {
			if tag.name != root.name {
				return fmt.Errorf("a wrong end tag")
			}
			s.doc.end = tag.start
			break
		}
		if tag.name != "item" {
			return fmt.Errorf("an element that is not an item")
		}
		if s.items++; s.items > xcuMaxItems {
			return fmt.Errorf("more than %d items", xcuMaxItems)
		}
		item, err := s.element(tag, 2)
		if err != nil {
			return err
		}
		if err := s.record(item); err != nil {
			return err
		}
	}
	if err := s.space(); err != nil {
		return err
	}
	if s.at != len(s.data) {
		return fmt.Errorf("something after the root")
	}
	return nil
}

// record keeps what one item speaks of.
func (s *xcuScanner) record(item *xcuElement) error {
	path, spelled, err := xcuNames(item.attributes["oor:path"])
	if err != nil {
		return err
	}
	if len(item.children) == 0 {
		s.doc.other = append(s.doc.other, xcuAddress(path...))
	}
	for _, child := range item.children {
		if child.name == "prop" {
			address := xcuAddress(append(slices.Clone(path), child.attributes["oor:name"])...)
			if s.seen[address] {
				return fmt.Errorf("a property stands twice")
			}
			s.seen[address] = true
			if len(item.children) == 1 && plainProperty(child) {
				value := child.children[0]
				s.doc.values[address] = xcuValue{
					text: value.text, start: value.start, end: value.end,
					itemStart: item.xcuTag.start, itemEnd: s.at, spelledAsMember: spelled,
				}
				continue
			}
		}
		s.keepOther(path, child)
	}
	return nil
}

// plainProperty reports the one shape of a property that is read and written.
func plainProperty(prop *xcuElement) bool {
	if len(prop.attributes) != 2 || prop.attributes["oor:op"] != "fuse" || len(prop.children) != 1 {
		return false
	}
	value := prop.children[0]
	return !value.empty && len(value.attributes) == 0 && len(value.children) == 0
}

// keepOther notes every place that an element in another shape speaks of.
func (s *xcuScanner) keepOther(path []string, element *xcuElement) {
	if element.name != "value" { // a value speaks of the path that holds it
		path = append(slices.Clone(path), element.attributes["oor:name"])
	}
	s.doc.other = append(s.doc.other, xcuAddress(path...))
	if element.name == "node" {
		for _, child := range element.children {
			s.keepOther(path, child)
		}
	}
}

// xcuNames splits a path into its names. A segment is Name, or the member
// Template['Name'] of a set, where the name has its own entities. spelled reports
// a segment of the second kind.
func xcuNames(path string) (names []string, spelled bool, err error) {
	for rest := path; rest != ""; {
		if rest[0] != '/' {
			return nil, false, fmt.Errorf("a path that is not understood")
		}
		rest = rest[1:]
		i := strings.IndexAny(rest, "/[")
		if i < 0 {
			i = len(rest)
		}
		name := rest[:i]
		rest = rest[i:]
		if strings.HasPrefix(rest, "[") {
			spelled = true
			if len(rest) < 2 || rest[1] != '\'' && rest[1] != '"' {
				return nil, false, fmt.Errorf("a path that is not understood")
			}
			inner, after, found := strings.Cut(rest[2:], rest[1:2]+"]")
			if !found {
				return nil, false, fmt.Errorf("a path that is not understood")
			}
			if name, err = xcuDecodeWith(inner, xcuNameEntities); err != nil || strings.Contains(inner, rest[1:2]) {
				return nil, false, fmt.Errorf("a path that is not understood")
			}
			rest = after
		} else if name == "" {
			return nil, false, fmt.Errorf("a path with an empty name")
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, false, fmt.Errorf("an empty path")
	}
	return names, spelled, nil
}

// element reads what follows a start tag up to its end tag.
func (s *xcuScanner) element(tag xcuTag, depth int) (*xcuElement, error) {
	if depth > xcuMaxDepth {
		return nil, fmt.Errorf("elements nested deeper than %d", xcuMaxDepth)
	}
	element := &xcuElement{xcuTag: tag, start: s.at, end: s.at}
	if tag.empty {
		return element, nil
	}
	holdsText := tag.name == "value" || tag.name == "it"
	for {
		if holdsText {
			text, err := s.text()
			if err != nil {
				return nil, err
			}
			element.text += text
			if bytes.HasPrefix(s.data[s.at:], []byte("<!--")) {
				// A text with a comment in it is not plain.
				if err := s.comment(); err != nil {
					return nil, err
				}
				element.children = append(element.children, &xcuElement{})
				continue
			}
		} else if err := s.space(); err != nil {
			return nil, err
		}
		next, err := s.tag()
		if err != nil {
			return nil, err
		}
		if next.closing {
			if next.name != tag.name {
				return nil, fmt.Errorf("a wrong end tag")
			}
			element.end = next.start
			return element, nil
		}
		if !slices.Contains(xcuElements[tag.name].children, next.name) {
			return nil, fmt.Errorf("an unknown element")
		}
		if tag.name == "prop" && next.name == "value" && slices.ContainsFunc(element.children, func(other *xcuElement) bool {
			return other.attributes["xml:lang"] == next.attributes["xml:lang"]
		}) {
			return nil, fmt.Errorf("a value stands twice")
		}
		child, err := s.element(next, depth+1)
		if err != nil {
			return nil, err
		}
		element.children = append(element.children, child)
	}
}

// space passes over white space and comments.
func (s *xcuScanner) space() error {
	for {
		s.blank()
		if !bytes.HasPrefix(s.data[s.at:], []byte("<!--")) {
			return nil
		}
		if err := s.comment(); err != nil {
			return err
		}
	}
}

// blank passes over white space and reports whether there was any.
func (s *xcuScanner) blank() bool {
	from := s.at
	for s.at < len(s.data) && strings.IndexByte(" \t\r\n", s.data[s.at]) >= 0 {
		s.at++
	}
	return s.at > from
}

func (s *xcuScanner) comment() error {
	body := s.data[s.at+len("<!--"):]
	i := bytes.Index(body, []byte("--"))
	if i < 0 || !bytes.HasPrefix(body[i:], []byte("-->")) {
		return fmt.Errorf("a comment that is not understood")
	}
	s.at += len("<!--") + i + len("-->")
	return nil
}

// text reads up to the next tag.
func (s *xcuScanner) text() (string, error) {
	i := bytes.IndexByte(s.data[s.at:], '<')
	if i < 0 {
		return "", fmt.Errorf("the file ends too early")
	}
	raw := string(s.data[s.at : s.at+i])
	if strings.Contains(raw, "]]>") {
		return "", fmt.Errorf("the end of a CDATA section")
	}
	text, err := xcuDecode(raw)
	if err == nil {
		s.at += i
	}
	return text, err
}

// xcuDecode replaces the five entities of XML and the three character references
// that LibreOffice writes. There is no other.
func xcuDecode(raw string) (string, error) { return xcuDecodeWith(raw, xcuEntities) }

func xcuDecodeWith(raw string, entities map[string]string) (string, error) {
	var out strings.Builder
	for {
		before, rest, found := strings.Cut(raw, "&")
		out.WriteString(before)
		if !found {
			return out.String(), nil
		}
		name, after, _ := strings.Cut(rest, ";")
		text, known := entities[name]
		if !known || len(after) == len(rest)-len(name) {
			return "", fmt.Errorf("an unknown entity")
		}
		out.WriteString(text)
		raw = after
	}
}

// tag reads one start or end tag. Everything else that starts with < is refused:
// DOCTYPE, CDATA and processing instructions.
func (s *xcuScanner) tag() (xcuTag, error) {
	tag := xcuTag{start: s.at, attributes: map[string]string{}}
	if !s.next("<") {
		return tag, fmt.Errorf("a tag is missing")
	}
	tag.closing = s.next("/")
	tag.name = s.name()
	known, found := xcuElements[tag.name]
	if !found {
		return tag, fmt.Errorf("an unknown element or declaration")
	}
	for {
		spaced := s.blank()
		if !tag.closing && s.next("/>") {
			tag.empty = true
			break
		}
		if s.next(">") {
			break
		}
		name := s.name()
		if _, twice := tag.attributes[name]; twice || !spaced || tag.closing || !slices.Contains(known.attributes, name) {
			return tag, fmt.Errorf("an attribute that is not understood")
		}
		value, err := s.attribute()
		if err != nil {
			return tag, err
		}
		if name == "oor:op" && !slices.Contains(xcuOperations, value) || name == "xsi:nil" && (!s.xsi || value != "true" && value != "false") {
			return tag, fmt.Errorf("an attribute value that is not understood")
		}
		tag.attributes[name] = value
	}
	if _, found := tag.attributes[known.needs]; known.needs != "" && !found && !tag.closing {
		return tag, fmt.Errorf("the attribute %s is missing", known.needs)
	}
	return tag, nil
}

// attribute reads ="value" with either kind of quote.
func (s *xcuScanner) attribute() (string, error) {
	s.blank()
	if !s.next("=") {
		return "", fmt.Errorf("an attribute without a value")
	}
	s.blank()
	if s.at == len(s.data) || s.data[s.at] != '"' && s.data[s.at] != '\'' {
		return "", fmt.Errorf("an attribute without quotes")
	}
	i := bytes.IndexByte(s.data[s.at+1:], s.data[s.at])
	if i < 0 {
		return "", fmt.Errorf("the file ends too early")
	}
	raw := string(s.data[s.at+1 : s.at+1+i])
	if strings.Contains(raw, "<") {
		return "", fmt.Errorf("an attribute value that is not understood")
	}
	value, err := xcuDecode(raw)
	if err == nil {
		s.at += i + 2
	}
	return value, err
}

func (s *xcuScanner) next(token string) bool {
	found := bytes.HasPrefix(s.data[s.at:], []byte(token))
	if found {
		s.at += len(token)
	}
	return found
}

func (s *xcuScanner) name() string {
	from := s.at
	for s.at < len(s.data) && strings.IndexByte(" \t\r\n=/><\"'", s.data[s.at]) < 0 {
		s.at++
	}
	return string(s.data[from:s.at])
}
