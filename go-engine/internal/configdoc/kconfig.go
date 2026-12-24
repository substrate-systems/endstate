// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configdoc

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// KConfig, KDE's settings library, writes INI files with lines that ParseINI
// refuses: nested groups as [a][b], a locked group as [a][$i], a locked file as
// [$i], a marked key as key[$e]=value, a deleted one as key[$d] and a
// translation as key[de]=value. The rules here are those of its kconfigini.cpp.

var (
	kconfigHeader   = regexp.MustCompile(`^(?:\[[^\[\]]+\])+$`)
	kconfigKey      = regexp.MustCompile(`^([^\[\]=]+)(?:\[([A-Za-z0-9_@.-]+)\])?(?:\[\$([ied]+)\])?$`)
	kconfigReserved = regexp.MustCompile(`^\$[a-z]{0,9}$`)
	// The escapes that KConfig writes in a name. It writes each only for a
	// character that ValidateKConfigAddress refuses, so an address equals the
	// spelling in the file or is not there.
	kconfigEscape = regexp.MustCompile(`\\(?:[tnr\\]|x(?:0[0-8bcef]|1[0-9a-ce-f]|3d|5b|5d|[89a-f][0-9a-f]))`)
)

// ReadKConfigEntry finds one key in a file of KConfig. An empty section names
// the keys before the first header. A line that KConfig does not write is an
// error. Marked says that the key has a marker or a translation, or that its
// group or file is locked: its value is then not a plain one, and Replace would
// drop the marker.
func ReadKConfigEntry(data []byte, section, key string) (INIEntry, error) {
	r := kconfigReader{entry: INIEntry{section: section, key: key, header: -1, line: -1, raw: data}}
	if err := ValidateKConfigAddress(section, key); err != nil {
		return r.entry, err
	}
	err := r.document()
	return r.entry, err
}

type kconfigReader struct {
	entry  INIEntry
	hashed int // bytes of names looked up; a test bounds it by the size of the file
}

func (r *kconfigReader) document() error {
	entry, data := &r.entry, r.entry.raw
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || bytes.HasPrefix(data, []byte("\xEF\xBB\xBF")) {
		return documentError(CodeMalformedINI, "", fmt.Errorf("document is not plain UTF-8 text"))
	}
	const locked = "[$i]" // no group has this name
	groups := map[string]bool{"": true}
	// A key counts its group by number: the group's name can be as long as the
	// file, and every key of it would be compared with that name again.
	type entryName struct {
		group     int
		key, lang string
	}
	keys, wanted := map[entryName]bool{}, entry.section == ""
	lines := strings.Split(string(data), "\n")
	for number, line := range lines {
		if number < len(lines)-1 {
			line = strings.TrimSuffix(line, "\r")
		}
		if strings.ContainsRune(line, '\r') {
			return malformedINILine(number, "bare carriage return")
		}
		trimmed := strings.Trim(line, " \t\v\f\r") // KConfig trims the blanks of ASCII only
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		if trimmed[0] == '[' {
			group, lock, ok := kconfigGroup(trimmed)
			if !ok {
				return malformedINILine(number, "malformed section header")
			}
			if group == "" {
				group, entry.Marked = locked, true
			}
			r.hashed += len(group)
			if groups[group] {
				return malformedINILine(number, "duplicate section")
			}
			groups[group] = true
			if wanted = group == entry.section; wanted {
				entry.header = number
				entry.Marked = entry.Marked || lock
			}
			continue
		}
		left, value, assigned := strings.Cut(line, "=")
		parts := kconfigKey.FindStringSubmatch(left)
		if parts == nil || !kconfigName(parts[1], true) || !assigned && !strings.Contains(parts[3], "d") {
			return malformedINILine(number, "expected key=value assignment")
		}
		name := entryName{len(groups), parts[1], parts[2]}
		r.hashed += len(name.key) + len(name.lang)
		if keys[name] {
			return malformedINILine(number, "duplicate key")
		}
		keys[name] = true
		if !wanted || parts[1] != entry.key {
			continue
		}
		if parts[2] != "" || parts[3] != "" {
			entry.Marked = true
			continue
		}
		entry.Value, entry.Found, entry.line = value, true, number
	}
	return nil
}

// kconfigGroup splits a header into the group's name and its lock. The name of a
// nested group holds brackets, so no address has it. A lone lock has no name.
func kconfigGroup(header string) (group string, lock, ok bool) {
	if !kconfigHeader.MatchString(header) {
		return "", false, false
	}
	names := strings.Split(header[1:len(header)-1], "][")
	if last := len(names) - 1; names[last] == "$i" {
		names, lock = names[:last], true
	}
	for _, name := range names {
		if !kconfigName(name, false) || name == "<default>" || kconfigReserved.MatchString(name) {
			return "", false, false
		}
	}
	return strings.Join(names, "]["), lock, true
}

// kconfigName reports a name as KConfig spells it. A key can start or end with
// an escaped space, and a group that looks like a marker with an escaped dollar.
func kconfigName(name string, key bool) bool {
	if key {
		name = strings.TrimPrefix(name, `\s`)
		if rest, found := strings.CutSuffix(name, `\s`); found && !strings.HasSuffix(rest, `\`) {
			name = rest
		}
	} else {
		name = strings.TrimPrefix(name, `\x24`)
	}
	if name != strings.TrimSpace(name) || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return false
	}
	return !strings.Contains(kconfigEscape.ReplaceAllString(name, ""), `\`)
}

// ValidateKConfigAddress accepts a key, and a section or none, that KConfig
// writes without an escape.
func ValidateKConfigAddress(section, key string) error {
	plain := func(name string) bool {
		return !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r > '~' || r == '\\' || r == '$' })
	}
	if !plain(section) || !plain(key) || section == "<default>" {
		return documentError(CodeMalformedINI, section+"/"+key, fmt.Errorf("invalid KConfig section or key"))
	}
	return ValidateINISettingAddress(section, key)
}
