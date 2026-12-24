// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// LackError names what Windows lists in a key and its copy does not have.
type LackError struct {
	Key   string // the whole path of the key
	Value *string
}

func (e *LackError) Error() string {
	if e.Value != nil {
		return fmt.Sprintf("the copy lacks the value %q of the key %q", *e.Value, e.Key)
	}
	return fmt.Sprintf("the copy lacks the key %q", e.Key)
}

// Value is a value of a key as Windows holds it.
type Value struct {
	Name string
	Kind uint32 // the REG_* type
	Data []byte
}

// WholeCopy gives export, the copy of key that reg.exe made, with each byte that Windows holds. It fails
// unless export has each key and value in listed: the values of each key, by the path of that key below
// key, which is nothing for key itself, and else a backslash and the rest. reg.exe leaves out what it
// cannot write and says that it succeeded. It also ends a text at its first zero, so the data of such a
// value comes from listed. A copy that Endstate cannot read passes too, when it has each name.
func WholeCopy(export []byte, key string, listed map[string][]Value) ([]byte, error) {
	text, _, err := decode(export)
	if err != nil {
		return nil, err
	}
	lines := strings.NewReplacer("\n", "\r\n") // reg.exe writes each line feed as a return and a line feed
	before, first, _ := strings.Cut(text, "\r\n[")
	root, _, found := strings.Cut(first, "]\r\n")
	if !found || !SameKey(root, lines.Replace(key)) {
		return nil, fmt.Errorf("the copy does not begin with the key %s", key)
	}
	before, text = before+"\r\n", text[len(before)+len("\r\n"):]
	copied := writtenData(text)
	exact := map[span]string{} // what stands in the place of data that is not what Windows holds
	for _, below := range slices.Sorted(maps.Keys(listed)) {
		values, ok := copied[root+lines.Replace(below)]
		if !ok {
			return nil, &LackError{Key: key + below}
		}
		var names []string
		for _, value := range listed[below] {
			names = append(names, value.Name)
		}
		if name, twice := Twice(names); twice {
			return nil, fmt.Errorf("the value %q of the key %q is listed twice", name, key+below)
		}
		for _, value := range listed[below] {
			written := "@"
			if value.Name != "" {
				written = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(value.Name) + `"`
			}
			data, ok := values[written]
			if !ok {
				return nil, &LackError{Key: key + below, Value: &value.Name}
			}
			if !value.isWritten(text[data.from:data.to]) {
				exact[data] = strings.TrimSuffix(strings.TrimPrefix(writtenValue(entry{kind: value.Kind, data: value.ended()}), "@="), "\r\n")
			}
		}
	}
	if len(exact) == 0 {
		return export, nil
	}
	var whole strings.Builder
	whole.WriteString(before)
	at := 0
	for _, data := range slices.SortedFunc(maps.Keys(exact), func(a, b span) int { return a.from - b.from }) {
		whole.WriteString(text[at:data.from] + exact[data])
		at = data.to
	}
	whole.WriteString(text[at:])
	return encodeFile(whole.String()), nil
}

// isWritten reports whether text, the data of a value in an export, is what Windows holds.
func (value Value) isWritten(text string) bool {
	kind, data, ok := readWritten(text)
	return ok && kind == value.Kind && bytes.Equal(data, value.ended())
}

// ended gives the data of value, with a zero after a text or a list that has none at its end. Windows
// adds that zero when a program writes such a text and memory has a zero after it, so an import can add it
// too, and it is no other content.
func (value Value) ended() []byte {
	switch value.Kind {
	case textType, expandTextType, textListType:
		if last := len(value.Data) - 2; last >= 0 && last%2 == 0 && (value.Data[last] != 0 || value.Data[last+1] != 0) {
			return append(slices.Clone(value.Data), 0, 0)
		}
	}
	return value.Data
}

// CutTexts names each text of which copied has only the part before the first zero, and present, the key
// now, has more. Both are exports of key. reg.exe ended a text there, and Endstate up to 2.37.0 did not
// see it.
func CutTexts(copied, present []byte) []string {
	before, _, err := decode(copied)
	if err != nil {
		return nil
	}
	now, _, err := decode(present)
	if err != nil {
		return nil
	}
	var cut []string
	longer := writtenData(now)
	for key, values := range writtenData(before) {
		for name, data := range values {
			kind, short, ok := readWritten(before[data.from:data.to])
			if !ok || kind != textType && kind != expandTextType {
				continue
			}
			place, there := longer[key][name]
			if !there {
				continue
			}
			nowKind, long, ok := readWritten(now[place.from:place.to])
			// reg.exe always writes a zero where it ends a text. A copy without one has the whole value.
			if ok && nowKind == kind && bytes.HasSuffix(short, []byte{0, 0}) && bytes.HasPrefix(long, short) && len(bytes.Trim(long[len(short):], "\x00")) > 0 {
				cut = append(cut, key+`\`+strings.Trim(name, `"`))
			}
		}
	}
	slices.Sort(cut)
	return cut
}

// readWritten reads text, the data of a value in an export.
func readWritten(text string) (kind uint32, data []byte, ok bool) {
	p, read := parser{text: text, document: document{header: registryHeader + "\r\n"}}, entry{}
	err := p.readData(&read)
	return read.kind, read.data, err == nil && p.at == len(text)
}

type span struct{ from, to int }

// writtenData gives the place of the data of each value in text, by its key and its name as the export
// writes them. text begins with the line of the first key. This reads the text once and goes over the
// data of each value, so a line of a text is never a name.
func writtenData(text string) map[string]map[string]span {
	places := map[string]map[string]span{}
	var values map[string]span // of the key that at is in
	for at := 0; ; {
		rest := text[at:]
		name := quotedLength(rest)
		if strings.HasPrefix(rest, "@") {
			name = len("@")
		}
		switch {
		case strings.HasPrefix(rest, "["):
			if key, _, closed := strings.Cut(rest[1:], "]\r\n"); closed {
				if values = places[key]; values == nil {
					values = map[string]span{}
					places[key] = values
				}
				at += len("[") + len(key)
			}
		case name > 0 && strings.HasPrefix(rest[name:], "="):
			if values == nil {
				return places // a value before the first key
			}
			from := at + name + len("=")
			to := from + dataLength(text[from:])
			values[rest[:name]] = span{from, to}
			at = to
		}
		next := strings.Index(text[at:], "\r\n")
		if next < 0 {
			return places
		}
		at += next + len("\r\n")
	}
}

// dataLength gives the length of the data that text begins with: a text in quotes, or a line with the
// ones after it for which it has a backslash at its end.
func dataLength(text string) int {
	if length := quotedLength(text); length > 0 {
		return length
	}
	for at := 0; ; {
		next := strings.Index(text[at:], "\r\n")
		if next < 0 {
			return len(text)
		}
		at += next
		if !strings.HasSuffix(text[:at], `\`) {
			return at
		}
		at += len("\r\n")
	}
}

// quotedLength gives the length of the quoted text that text begins with, or 0.
func quotedLength(text string) int {
	if !strings.HasPrefix(text, `"`) {
		return 0
	}
	for at := 1; at < len(text); at++ {
		switch text[at] {
		case '\\':
			at++
		case '"':
			return at + 1
		}
	}
	return 0
}
