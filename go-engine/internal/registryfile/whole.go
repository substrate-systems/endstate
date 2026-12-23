// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CheckWhole fails unless export, the copy of key that reg.exe made, has each key and value that Windows
// lists. listed has the names of the values of each key, by the path of that key below key: nothing for
// key itself, and else a backslash and the rest. reg.exe leaves out what it cannot write and says that it
// succeeded. This looks for the names in the text and does not read the file, so it also judges a copy
// that Endstate cannot read.
func CheckWhole(export []byte, key string, listed map[string][]string) error {
	text, _, err := decode(export)
	if err != nil {
		return err
	}
	lines := strings.NewReplacer("\n", "\r\n") // reg.exe writes each line feed as a return and a line feed
	_, first, _ := strings.Cut(text, "\r\n[")
	root, _, found := strings.Cut(first, "]\r\n")
	if !found || !SameKey(root, lines.Replace(key)) {
		return fmt.Errorf("the copy does not begin with the key %s", key)
	}
	begins := map[string]int{} // where the values of each key begin
	for at := 0; ; {
		next := strings.Index(text[at:], "\r\n[")
		if next < 0 {
			break
		}
		at += next + len("\r\n[")
		if name, _, closed := strings.Cut(text[at:], "]\r\n"); closed {
			if _, known := begins[name]; !known {
				begins[name] = at + len(name) + len("]")
			}
		}
	}
	var sections []int
	for below := range listed {
		begin, ok := begins[root+lines.Replace(below)]
		if !ok {
			return fmt.Errorf("the copy of the key %s lacks the key %q below it", key, below)
		}
		sections = append(sections, begin)
	}
	slices.Sort(sections)
	for _, below := range slices.Sorted(maps.Keys(listed)) {
		begin := begins[root+lines.Replace(below)]
		section := text[begin:]
		if next, _ := slices.BinarySearch(sections, begin+1); next < len(sections) {
			section = text[begin:sections[next]]
		}
		at := 0 // reg.exe writes the values in the order of the list, so this goes on from the last one
		for _, name := range listed[below] {
			written := "\r\n@="
			if name != "" {
				written = "\r\n\"" + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(name) + "\"="
			}
			if next := strings.Index(section[at:], written); next >= 0 {
				at += next
			} else if !strings.Contains(section, written) {
				return fmt.Errorf("the copy of the key %s lacks the value %q of %q", key, name, below)
			}
		}
	}
	return nil
}
