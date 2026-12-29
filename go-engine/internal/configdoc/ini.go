// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configdoc

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type INI struct {
	sections map[string]map[string]string
}

// ParseINI reads an INI document. A byte order mark before it does not count.
func ParseINI(data []byte) (*INI, error) {
	_, data = CutMark(data)
	return parseINI(data, nil)
}

// INIEntry describes one named setting in an otherwise opaque document.
// Line positions let a preference change preserve unrelated bytes and comments.
type INIEntry struct {
	Value        string
	Found        bool
	Marked       bool // see ReadKConfigEntry
	section, key string
	header, line int
	raw          []byte
}

// ReadINIEntry finds one key. An empty section names the keys before the first
// header.
func ReadINIEntry(data []byte, section, key string) (INIEntry, error) {
	entry := INIEntry{section: section, key: key, header: -1, line: -1, raw: data}
	if err := ValidateINISettingAddress(section, key); err != nil {
		return entry, err
	}
	_, err := parseINI(data, &entry)
	return entry, err
}

// SectionAbsent reports that the document has no header for the entry's section,
// so that setting the key adds one.
func (e INIEntry) SectionAbsent() bool { return e.section != "" && e.header < 0 }

// Replace sets the key, or removes it when value is nil. A caller that added the
// section's header sets dropSection: a removal then takes the header too once the
// section holds only blank lines. openEnd says that the document had no final
// line break before the header was added.
func (e INIEntry) Replace(value *string, dropSection, openEnd bool) ([]byte, error) {
	if value != nil {
		if err := ValidateINIValue(*value); err != nil {
			return nil, err
		}
	}
	lines := strings.Split(string(e.raw), "\n")
	end := ""
	if strings.Contains(string(e.raw), "\r\n") {
		end = "\r"
	}
	switch {
	case value == nil:
		if e.Found {
			lines = cutLines(lines, e.line, e.line+1)
		}
		if dropSection && e.header >= 0 {
			lines = dropEmptySection(lines, e.header, openEnd)
		}
	case e.Found:
		suffix := ""
		if strings.HasSuffix(lines[e.line], "\r") {
			suffix = "\r"
		}
		lines[e.line] = e.key + "=" + *value + suffix
	case !e.SectionAbsent():
		// Without a section this is the first line, which is before every header.
		idx := e.header + 1
		line := e.key + "=" + *value
		if idx == len(lines) {
			// The header is the last line and has no line break yet.
			lines[e.header] += end
		} else {
			line += end
		}
		lines = append(lines, "")
		copy(lines[idx+1:], lines[idx:])
		lines[idx] = line
	default:
		prefix := string(e.raw)
		if prefix != "" && !strings.HasSuffix(prefix, "\n") {
			prefix += end + "\n"
		}
		return []byte(prefix + "[" + e.section + "]" + end + "\n" + e.key + "=" + *value + end + "\n"), nil
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// cutLines removes lines[from:to]. When that reaches the end of a document with
// no final line break, the line before it keeps no carriage return.
func cutLines(lines []string, from, to int) []string {
	last := to == len(lines)
	lines = append(lines[:from], lines[to:]...)
	if last && len(lines) > 0 {
		lines[len(lines)-1] = strings.TrimSuffix(lines[len(lines)-1], "\r")
	}
	return lines
}

// dropEmptySection removes the header at lines[header] and the blank lines below
// it, unless the section still holds something.
func dropEmptySection(lines []string, header int, openEnd bool) []string {
	to := header + 1
	for ; to < len(lines); to++ {
		line := strings.TrimSpace(lines[to])
		if strings.HasPrefix(line, "[") {
			return cutLines(lines, header, to)
		}
		if line != "" {
			return lines
		}
	}
	// The section ends the document. An empty last element is its final line
	// break, which stays unless the document had none before.
	if to > header+1 && lines[to-1] == "" {
		to--
	}
	lines = cutLines(lines, header, to)
	if openEnd && len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = cutLines(lines, len(lines)-1, len(lines))
	}
	return lines
}

func parseINI(data []byte, interest *INIEntry) (*INI, error) {
	if !utf8.Valid(data) || strings.ContainsRune(string(data), '\x00') {
		return nil, documentError(CodeMalformedINI, "", fmt.Errorf("document is not valid UTF-8 text"))
	}
	document := &INI{sections: map[string]map[string]string{"": {}}}
	seenSections := map[string]bool{"": true}
	currentSection := ""
	lines := strings.Split(string(data), "\n")
	for lineNumber, line := range lines {
		if lineNumber < len(lines)-1 {
			line = strings.TrimSuffix(line, "\r")
		}
		if strings.ContainsRune(line, '\r') {
			return nil, malformedINILine(lineNumber, "bare carriage return")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(trimmed, "]") || strings.Count(trimmed, "[") != 1 || strings.Count(trimmed, "]") != 1 {
				return nil, malformedINILine(lineNumber, "malformed section header")
			}
			section := trimmed[1 : len(trimmed)-1]
			if section == "" || section != strings.TrimSpace(section) || strings.ContainsAny(section, "[]\r\n") {
				return nil, malformedINILine(lineNumber, "invalid section name")
			}
			if seenSections[section] {
				return nil, malformedINILine(lineNumber, "duplicate section")
			}
			seenSections[section] = true
			document.sections[section] = make(map[string]string)
			currentSection = section
			if interest != nil && interest.section == section {
				interest.header = lineNumber
			}
			continue
		}
		equals := strings.Index(line, "=")
		if equals <= 0 {
			return nil, malformedINILine(lineNumber, "expected key=value assignment")
		}
		key := line[:equals]
		if key == "" || key != strings.TrimSpace(key) || strings.ContainsAny(key, "[]\r\n") {
			return nil, malformedINILine(lineNumber, "invalid key")
		}
		if _, exists := document.sections[currentSection][key]; exists {
			return nil, malformedINILine(lineNumber, "duplicate key")
		}
		// Single-value capture never retains other settings in the parsed map.
		if interest != nil {
			if interest.section == currentSection && interest.key == key {
				interest.Value = line[equals+1:]
				interest.Found = true
				interest.line = lineNumber
			}
			document.sections[currentSection][key] = ""
		} else {
			document.sections[currentSection][key] = line[equals+1:]
		}
	}
	return document, nil
}

func EncodeINI(document *INI) []byte {
	if document == nil {
		return nil
	}
	groups := make([]string, 0, len(document.sections))
	if global := encodeINIKeys(document.sections[""]); global != "" {
		groups = append(groups, global)
	}
	sections := make([]string, 0, len(document.sections))
	for section := range document.sections {
		if section != "" {
			sections = append(sections, section)
		}
	}
	sort.Strings(sections)
	for _, section := range sections {
		body := encodeINIKeys(document.sections[section])
		group := "[" + section + "]"
		if body != "" {
			group += "\n" + body
		}
		groups = append(groups, group)
	}
	if len(groups) == 0 {
		return nil
	}
	return []byte(strings.Join(groups, "\n\n") + "\n")
}

func INISet(document *INI, section, key, value string) (*INI, error) {
	if err := validateINIAddress(section, key); err != nil {
		return nil, err
	}
	if err := ValidateINIValue(value); err != nil {
		return nil, err
	}
	copy := cloneINI(document)
	if _, exists := copy.sections[section]; !exists {
		copy.sections[section] = make(map[string]string)
	}
	copy.sections[section][key] = value
	return copy, nil
}

func ValidateINIValue(value string) error {
	if !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n\x00") {
		return documentError(CodeInvalidINIValue, "", fmt.Errorf("INI value must be one valid UTF-8 line"))
	}
	return nil
}

// ValidateINIAddress accepts only exact, non-empty section and key names that
// can be addressed without normalization.
func ValidateINIAddress(section, key string) error {
	return validateINIAddress(section, key)
}

// ValidateINISettingAddress accepts what ValidateINIAddress does and also an
// empty section, for a key before the first header.
func ValidateINISettingAddress(section, key string) error {
	if section == "" {
		section = "-"
	}
	return validateINIAddress(section, key)
}

// INIKeyExists reports whether an exact-case section/key pair exists.
func INIKeyExists(document *INI, section, key string) (bool, error) {
	if err := validateINIAddress(section, key); err != nil {
		return false, err
	}
	if document == nil {
		return false, nil
	}
	values, exists := document.sections[section]
	if !exists {
		return false, nil
	}
	_, exists = values[key]
	return exists, nil
}

func INIDelete(document *INI, section, key string) (*INI, error) {
	if err := validateINIAddress(section, key); err != nil {
		return nil, err
	}
	values, exists := document.sections[section]
	if !exists {
		return nil, documentError(CodeINISourceMissing, section+"/"+key, fmt.Errorf("source section does not exist"))
	}
	if _, exists := values[key]; !exists {
		return nil, documentError(CodeINISourceMissing, section+"/"+key, fmt.Errorf("source key does not exist"))
	}
	copy := cloneINI(document)
	delete(copy.sections[section], key)
	return copy, nil
}

func INIMove(document *INI, fromSection, fromKey, toSection, toKey string) (*INI, error) {
	if err := validateINIAddress(fromSection, fromKey); err != nil {
		return nil, err
	}
	if err := validateINIAddress(toSection, toKey); err != nil {
		return nil, err
	}
	sourceSection, exists := document.sections[fromSection]
	if !exists {
		return nil, documentError(CodeINISourceMissing, fromSection+"/"+fromKey, fmt.Errorf("source section does not exist"))
	}
	value, exists := sourceSection[fromKey]
	if !exists {
		return nil, documentError(CodeINISourceMissing, fromSection+"/"+fromKey, fmt.Errorf("source key does not exist"))
	}
	if destinationSection, exists := document.sections[toSection]; exists {
		if _, exists := destinationSection[toKey]; exists {
			return nil, documentError(CodeINIDestinationExists, toSection+"/"+toKey, fmt.Errorf("destination key already exists"))
		}
	}
	copy := cloneINI(document)
	delete(copy.sections[fromSection], fromKey)
	if _, exists := copy.sections[toSection]; !exists {
		copy.sections[toSection] = make(map[string]string)
	}
	copy.sections[toSection][toKey] = value
	return copy, nil
}

func encodeINIKeys(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+values[key])
	}
	return strings.Join(lines, "\n")
}

func cloneINI(document *INI) *INI {
	copy := &INI{sections: make(map[string]map[string]string, len(document.sections))}
	for section, values := range document.sections {
		valueCopy := make(map[string]string, len(values))
		for key, value := range values {
			valueCopy[key] = value
		}
		copy.sections[section] = valueCopy
	}
	return copy
}

func validateINIAddress(section, key string) error {
	if strings.TrimSpace(section) == "" || strings.TrimSpace(key) == "" ||
		section != strings.TrimSpace(section) || key != strings.TrimSpace(key) ||
		!utf8.ValidString(section) || !utf8.ValidString(key) ||
		strings.ContainsAny(section, "[]\r\n\x00") || strings.ContainsAny(key, "[]=\r\n\x00") ||
		strings.HasPrefix(key, ";") || strings.HasPrefix(key, "#") {
		return documentError(CodeMalformedINI, section+"/"+key, fmt.Errorf("invalid INI section or key"))
	}
	return nil
}

func malformedINILine(index int, reason string) error {
	return documentError(CodeMalformedINI, fmt.Sprintf("line %d", index+1), fmt.Errorf("%s", reason))
}
