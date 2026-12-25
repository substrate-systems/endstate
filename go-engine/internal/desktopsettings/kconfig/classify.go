// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"bytes"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// This file ports the parts of KConfig's INI reader (kconfigini.cpp, KF 5.116
// and 6.31) that decide what a boolean entry means to the session that reads
// it. Matching is exact: the same group string, the same key bytes, case kept.

// asciiSpace is the set Qt trims. Go's own trimmers also drop U+0085 and
// U+00A0, which KConfig reads as part of a name or value.
const asciiSpace = " \t\n\v\f\r"

// parseErrorLimit is the count at which KF6 stops reading a file and still
// reports success. KF5 has no limit.
const parseErrorLimit = 100

// entry is one line that names the target key in the target group.
type entry struct {
	// plain is true for an unmarked, unlocalized entry; value is its text.
	plain bool
	value string
}

// facts is what one pass over a file learns about the target. The lock fields
// hold only what the session can see: the KF6 parse limit hides everything
// after it.
type facts struct {
	fileLock     bool    // a lone [$i] line locks every entry the file defines
	groupDefined bool    // a header names the target group
	groupLock    bool    // [<group>][$i]
	keyLock      bool    // <key>[$i] in the group
	localized    bool    // <key>[<locale>] in the group
	backslashKey bool    // a key in the group has a backslash in its raw text
	escapedLock  bool    // such a key carries [$i] or a locale, which may be the key's
	entries      []entry // lines for the key in the group, in order
	hidden       bool    // the parse limit hid a line that may name the key
	limitReached bool    // the parse limit was reached anywhere in the file
}

// groupName is the name KConfig gives the target's group: the segments of a
// nested header joined by 0x1d, which is what parseHeader builds.
func groupName(target desktopsettings.Target) string {
	return strings.Join(target.Groups(), "\x1d")
}

// parse classifies data for one group and key. tier is the KConfig major (5 or 6).
func parse(data []byte, tier int, group, wantKey string) facts {
	var f facts
	// The default group holds entries that precede any header.
	current := "<default>"
	// A reader checks the value of a localized entry only in the locale it uses,
	// which the engine cannot know, and the writer checks every value. So
	// writerErrors counts each KF6 parse error and readerErrors leaves those
	// values out. Entries use the larger count and locks the smaller one, so a
	// wrong guess about the locale is a refusal, never a wrong value.
	writerErrors, readerErrors := 0, 0
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		entryHidden := tier == 6 && writerErrors >= parseErrorLimit
		lockHidden := tier == 6 && readerErrors >= parseErrorLimit
		line := bytes.Trim(raw, asciiSpace)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			name, lock, ok := parseHeader(line)
			if !ok {
				// KF6 warns about an unterminated header without counting it, and
				// the entries that follow stay in the previous group.
				continue
			}
			current = name
			if !lockHidden {
				f.groupDefined = f.groupDefined || name == group
				f.fileLock = f.fileLock || lock && name == ""
				f.groupLock = f.groupLock || lock && name == group
			}
			continue
		}
		rawKey, rawValue, hasEquals := splitEntry(line)
		if len(rawKey) == 0 {
			continue
		}
		// KF6 counts a parse error at four events (kconfigini.cpp v6.31.0): a
		// key block with no "]", a second locale, a line with no "=" that is not
		// a deletion, and an unknown escape letter in a value.
		key, counted := splitKey(rawKey)
		if counted || !hasEquals && !key.deleted {
			writerErrors++
			readerErrors++
			continue
		}
		if _, ok := printableToString(rawValue); !ok && !key.deleted {
			writerErrors++
			if key.locale == "" {
				readerErrors++
			}
		}
		escaped := bytes.IndexByte(rawKey, '\\') >= 0
		if current != group || key.name != wantKey && !escaped {
			continue
		}
		// An escape may spell the target key, and KF5 decodes a key twice. So
		// a key with a backslash is unsupported in the user's copy, and in any
		// other file its lock or locale counts as the target's.
		if !lockHidden && (key.immutable || key.hasLocale) {
			switch {
			case escaped:
				f.escapedLock = true
			case key.immutable:
				f.keyLock = true
			default:
				f.localized = true
			}
		}
		switch {
		case entryHidden:
			f.hidden = true
		case escaped:
			f.backslashKey = true
		default:
			f.entries = append(f.entries, entry{plain: !key.marked, value: string(rawValue)})
		}
	}
	f.limitReached = tier == 6 && writerErrors >= parseErrorLimit
	return f
}

// parseHeader reads "[a][b]..." into the group name that KConfig builds from the
// decoded segments, adding 0x1d before a segment only when the name so far is
// not empty. A last segment "$i" is a lock, not a name.
func parseHeader(line []byte) (name string, lock, ok bool) {
	var group strings.Builder
	for rest := line; len(rest) > 0 && rest[0] == '['; {
		end := bytes.IndexByte(rest, ']')
		if end < 0 {
			return "", false, false
		}
		segment := rest[1:end]
		rest = rest[end+1:]
		// Only a segment that ends the line can be a lock marker.
		if len(rest) == 0 && string(segment) == "$i" {
			lock = true
			break
		}
		if group.Len() > 0 {
			group.WriteByte(0x1d)
		}
		decoded, _ := printableToString(segment)
		group.WriteString(decoded)
	}
	return group.String(), lock, true
}

// splitEntry splits "key=value" at the first equals sign. A line without one
// returns the whole line as its key and hasEquals false.
func splitEntry(line []byte) (key, value []byte, hasEquals bool) {
	if equals := bytes.IndexByte(line, '='); equals >= 0 {
		return bytes.Trim(line[:equals], asciiSpace), bytes.Trim(line[equals+1:], asciiSpace), true
	}
	return line, nil, false
}

// keyParts is what KConfig reads from the text before "=".
type keyParts struct {
	// name is the text before the first block, untrimmed as KConfig keeps it.
	// For a deletion it is the text before the block that deletes.
	name string
	// locale is the text of the one block that holds no options; hasLocale
	// tells an empty locale from none.
	locale             string
	hasLocale          bool
	immutable, deleted bool
	// marked is true when the key has any block, even one that KConfig ignores.
	marked bool
}

// splitKey ports KConfig's key loop (kconfigini.cpp v6.31.0, the same in
// v5.116.0). It reads blocks from the last "[" backward, so a "]" must follow
// the "[" that opens its block, and text after a "]" is dropped. counted is
// true when KF6 counts the key as a parse error and skips the line.
func splitKey(raw []byte) (parts keyParts, counted bool) {
	for key := raw; ; {
		start := bytes.LastIndexByte(key, '[')
		if start < 0 {
			parts.name = string(key)
			return parts, false
		}
		end := bytes.IndexByte(key[start:], ']')
		if end < 0 {
			return parts, true
		}
		parts.marked = true
		block := key[start+1 : start+end]
		switch {
		case len(block) > 0 && block[0] == '$':
			for _, letter := range block[1:] {
				switch letter {
				case 'i':
					parts.immutable = true
				case 'd':
					// A deletion ends the line: KConfig checks neither "=" nor the value.
					parts.name, parts.deleted = string(key[:start]), true
					return parts, false
				}
			}
		case parts.hasLocale:
			return parts, true
		default:
			parts.locale, parts.hasLocale = string(block), true
		}
		key = key[:start]
	}
}

// printableToString ports KConfig's escape decoder (kconfigini.cpp v6.31.0).
// ok is false at an escape letter outside its table, which KF6 counts in a
// value. Both majors then keep a backslash in the text, so it names no target,
// and the text returns unchanged.
func printableToString(text []byte) (decoded string, ok bool) {
	// KConfig trims a text only when it holds an escape.
	if bytes.IndexByte(text, '\\') < 0 {
		return string(text), true
	}
	text = bytes.Trim(text, asciiSpace)
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		if text[i] != '\\' {
			out = append(out, text[i])
			continue
		}
		if i++; i == len(text) {
			// KConfig drops a trailing backslash.
			break
		}
		switch text[i] {
		case 's':
			out = append(out, ' ')
		case 't':
			out = append(out, '\t')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case '\\':
			out = append(out, '\\')
		case ';', ',':
			// KConfig keeps these two escapes as they are.
			out = append(out, '\\', text[i])
		case 'x':
			// \x takes the next two bytes whenever they exist; with fewer it
			// ends the text.
			if i+2 >= len(text) {
				return string(append(out, 'x')), true
			}
			out = append(out, fromHex(text[i+1], text[i+2]))
			i += 2
		default:
			return string(text), false
		}
	}
	return string(out), true
}

// fromHex is KConfig's charFromHex: the byte that two hex digits spell, or "x"
// when either is not a hex digit.
func fromHex(high, low byte) byte {
	if !isHex(high) || !isHex(low) {
		return 'x'
	}
	return hexValue(high)<<4 | hexValue(low)
}

func isHex(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}

func hexValue(b byte) byte {
	switch {
	case b >= 'a':
		return b - 'a' + 10
	case b >= 'A':
		return b - 'A' + 10
	}
	return b - '0'
}
