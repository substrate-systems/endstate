// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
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

// CheckWhole fails unless export, the copy of key that reg.exe made, has each key and value that Windows
// lists. listed has the names of the values of each key, by the path of that key below key: nothing for
// key itself, and else a backslash and the rest. reg.exe leaves out what it cannot write and says that it
// succeeded. This looks for names only, so it also judges a copy that Endstate cannot read.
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
	copied := writtenNames(first)
	for _, below := range slices.Sorted(maps.Keys(listed)) {
		values, ok := copied[root+lines.Replace(below)]
		if !ok {
			return &LackError{Key: key + below}
		}
		seen := map[string]bool{}
		for _, name := range listed[below] {
			// The list cuts a name off at a zero character, so one of two such values can be missing.
			if seen[name] {
				return fmt.Errorf("Windows lists the value %q of the key %q twice", name, key+below)
			}
			seen[name] = true
			written := "@"
			if name != "" {
				written = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(name) + `"`
			}
			if !values[written] {
				return &LackError{Key: key + below, Value: &name}
			}
		}
	}
	return nil
}

// writtenNames gives the names of the values in each key of an export, as the export writes them. text
// begins with the path of the first key. This reads the text once and goes over the data of each
// value, so a line of a text is never a name.
func writtenNames(text string) map[string]map[string]bool {
	names := map[string]map[string]bool{}
	var values map[string]bool // of the key that at is in
	for at, line := 0, "["+text; ; {
		rest := line[at:]
		switch {
		case strings.HasPrefix(rest, "["):
			if name, _, closed := strings.Cut(rest[1:], "]\r\n"); closed {
				if values = names[name]; values == nil {
					values = map[string]bool{}
					names[name] = values
				}
				at += len("[") + len(name)
			}
		case strings.HasPrefix(rest, "@="):
			values["@"] = true
			at += len("@=") + quotedLength(rest[len("@="):])
		default:
			if length := quotedLength(rest); strings.HasPrefix(rest[length:], "=") && length > 0 {
				values[rest[:length]] = true
				at += length + len("=") + quotedLength(rest[length+len("="):])
			}
		}
		next := strings.Index(line[at:], "\r\n")
		if next < 0 {
			return names
		}
		at += next + len("\r\n")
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
