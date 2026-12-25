// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const currentUser = "HKEY_CURRENT_USER"

// ImportFile reads a registry file and gives the file to import in its place, with target moved to
// destination. It holds the keys and values that were read, each written anew, and no comments. Each
// key must lie at or below target, and have no name that reg.exe could not export again.
func ImportFile(data []byte, target, destination string) ([]byte, error) {
	file, _, err := ImportFileWithout(data, target, destination, nil)
	return file, err
}

// ImportFileWithout is ImportFile for a file whose keys at and below those in leaveOut stay behind. It
// gives the keys of leaveOut that the file has. A file that removes a key above one of them is refused,
// because the import would remove that key as well.
func ImportFileWithout(data []byte, target, destination string, leaveOut []string) ([]byte, []string, error) {
	read, err := parseFile(data)
	if err != nil {
		return nil, nil, err
	}
	if len(read.entries) == 0 {
		return nil, nil, errors.New("registry file has no key")
	}
	for _, item := range read.entries {
		if strings.ContainsAny(item.key, "[]") {
			return nil, nil, fmt.Errorf("registry file has a bracket in the name of the key %q", item.key)
		}
		if slices.ContainsFunc(strings.Split(item.key, `\`), func(name string) bool { return length(name) > maxExportedName }) {
			return nil, nil, fmt.Errorf("registry file has a key with a name of more than %d characters: %q", maxExportedName, item.key)
		}
	}
	var found []string
	for _, key := range leaveOut {
		for _, item := range read.entries {
			if item.remove && !item.value && above(item.key, key) {
				return nil, nil, fmt.Errorf("registry file removes the key %q, and with it %s, which this run leaves alone", item.key, key)
			}
		}
		kept := slices.DeleteFunc(slices.Clone(read.entries), func(item entry) bool {
			_, err := belowKey(item.key, key)
			return err == nil
		})
		if len(kept) < len(read.entries) {
			read.entries, found = kept, append(found, key)
		}
	}
	file, err := written(read.entries, target, destination)
	return file, found, err
}

// above reports whether key contains the key below, which is written as in a module.
func above(key, below string) bool {
	place, err := ImportPlace(below)
	if err != nil {
		return false
	}
	names := strings.Split(place.Key(), `\`)
	for length := len(names) - 1; length > 1; length-- {
		if rest, err := belowKey(key, strings.Join(names[:length], `\`)); err == nil {
			return rest == ""
		}
	}
	return false
}

// PutBackFile gives the file that puts export, the copy of target that reg.exe made, at destination.
func PutBackFile(export []byte, target, destination string) ([]byte, error) {
	read, err := parseCopy(export, target)
	if err != nil {
		return nil, err
	}
	return written(read.entries, target, destination)
}

// MoveExport gives export, the copy of the key from, as reg.exe would have made it of the key to.
// Unlike PutBackFile it keeps text as text, so the result compares with other exports.
func MoveExport(export []byte, from, to string) ([]byte, error) {
	read, err := parseCopy(export, from)
	if err != nil {
		return nil, err
	}
	text, err := read.withKeys(func(key string) (string, error) { return moved(key, from, to) })
	if err != nil {
		return nil, err
	}
	return encodeFile(text), nil
}

// Content gives the keys and values of export, the copy of key that reg.exe made. Two exports have the
// same content only when each byte of each value is the same. The order of the keys and values, the case
// of A to Z in the name of a key, the line ends of the file and its comments make no difference.
func Content(export []byte, key string) (string, error) {
	read, err := parseCopy(export, key)
	if err != nil {
		return "", err
	}
	lines := make([]string, len(read.entries))
	for index, item := range read.entries {
		place, err := moved(item.key, key, key)
		if err != nil {
			return "", err
		}
		lines[index] = fmt.Sprintf("%q ", asciiLower(place))
		if item.value {
			lines[index] += writtenValue(item)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n"), nil
}

// asciiLower lowers A to Z only. strings.ToLower makes one name of names that Windows keeps apart, such
// as İ and i.
func asciiLower(name string) string {
	lower := []byte(name) // by bytes, because a name can have half of a surrogate pair
	for index, letter := range lower {
		if 'A' <= letter && letter <= 'Z' {
			lower[index] += 'a' - 'A'
		}
	}
	return string(lower)
}

// parseCopy reads an export of key, which begins with key and removes nothing.
func parseCopy(export []byte, key string) (document, error) {
	read, err := parseFile(export)
	if err != nil {
		return document{}, err
	}
	if len(read.entries) == 0 {
		return document{}, errors.New("registry file has no key")
	}
	if below, err := belowKey(read.entries[0].key, key); err != nil || below != "" {
		return document{}, fmt.Errorf("registry file does not begin with the key %s", key)
	}
	for _, item := range read.entries {
		if item.remove {
			return document{}, errors.New("registry file removes a key or a value")
		}
	}
	return read, nil
}

// withKeys gives the text of the file with each key replaced by what name gives for it, and with
// the line ends of reg.exe. Everything else stays as it was read.
func (read document) withKeys(name func(key string) (string, error)) (string, error) {
	var text strings.Builder
	text.WriteString(lineEnds(read.header))
	for _, item := range read.entries {
		text.WriteString(lineEnds(item.lead))
		switch {
		case !item.value:
			key, err := name(item.key)
			if err != nil {
				return "", err
			}
			text.WriteString("[" + key + "]\r\n")
		case item.quoted: // a line break in the text belongs to the value
			value := strings.TrimRight(item.raw, "\r\n")
			if !read.windowsLineEnds() {
				value = strings.ReplaceAll(value, "\n", "\r\n") // as readQuoted reads it with the new line ends
			}
			text.WriteString(value + "\r\n")
		default:
			text.WriteString(lineEnds(item.raw))
		}
	}
	text.WriteString(lineEnds(read.trailer))
	return strings.TrimRight(text.String(), "\r\n") + "\r\n", nil
}

func lineEnds(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
}

// written gives the file to import for entries. Text is written as bytes, so no part of a value can
// look like a key, whatever program reads the file.
func written(entries []entry, target, destination string) ([]byte, error) {
	var text strings.Builder
	text.WriteString(registryHeader + "\r\n")
	for _, item := range entries {
		if err := checkName(item.key); err != nil {
			return nil, err
		}
		if item.value {
			if err := checkName(item.name); err != nil {
				return nil, err
			}
			text.WriteString(writtenValue(item))
			continue
		}
		key, err := moved(item.key, target, destination)
		if err != nil {
			return nil, err
		}
		if item.remove {
			key = "-" + key
		}
		text.WriteString("\r\n[" + key + "]\r\n")
	}
	return encodeFile(text.String()), nil
}

func writtenValue(value entry) string {
	name := "@"
	if value.name != "" {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value.name) + `"`
	}
	switch {
	case value.remove:
		return name + "=-\r\n"
	case value.kind == numberType && len(value.data) == 4:
		return fmt.Sprintf("%s=dword:%08x\r\n", name, binary.LittleEndian.Uint32(value.data))
	case value.kind == binaryType:
		return writtenBytes(name+"=hex:", value.data)
	default:
		return writtenBytes(fmt.Sprintf("%s=hex(%x):", name, value.kind), value.data)
	}
}

// writtenBytes breaks the line where reg.exe does, before it is 80 characters long.
func writtenBytes(start string, data []byte) string {
	const lineLength = 77
	var text strings.Builder
	text.WriteString(start)
	length := len(start)
	for index, value := range data {
		if index > 0 {
			text.WriteByte(',')
			length++
		}
		if length >= lineLength {
			text.WriteString("\\\r\n  ")
			length = 2
		}
		fmt.Fprintf(&text, "%02x", value)
		length += 2
	}
	text.WriteString("\r\n")
	return text.String()
}

// checkName refuses the name of a key or a value with a character that a program can take for the end
// of a line. A name has no form in bytes, so what such a file means depends on its reader.
func checkName(name string) error {
	if strings.ContainsAny(name, "\x00\n\v\f\r\x1a\x1c\x1d\x1e\u0085\u2028\u2029") {
		return fmt.Errorf("the name %q has a line break or a similar character", name)
	}
	return nil
}

// moved gives the place of key when the key from, at or below which it lies, moves to the key to.
func moved(key, from, to string) (string, error) {
	below, err := belowKey(key, from)
	if err != nil {
		return "", err
	}
	place, err := ImportPlace(to)
	return currentUser + strings.TrimPrefix(place.Key(), "HKCU") + below, err
}

// belowKey gives the part of key below root: nothing for root itself, and else a backslash and the
// rest. The names in key count as they are written, as reg.exe takes them: a slash is a character of
// a name.
func belowKey(key, root string) (string, error) {
	place, err := ImportPlace(root)
	if err != nil {
		return "", err
	}
	rootNames := strings.Split(place.Key(), `\`)[1:]
	hive, path, _ := strings.Cut(strings.TrimSuffix(key, `\`), `\`)
	if !strings.EqualFold(hive, "HKCU") && !strings.EqualFold(hive, currentUser) {
		return "", fmt.Errorf("registry-import only supports HKCU keys: %s", key)
	}
	outside := fmt.Errorf("registry key %q is outside declared target %q", key, place.Key())
	if strings.Contains(root, "/") {
		outside = fmt.Errorf("%w: a slash in a target separates two names", outside)
	}
	names := strings.Split(path, `\`)
	for index, name := range names {
		if name == "" {
			return "", fmt.Errorf("registry key %q has an empty name in its path", key)
		}
		if index < len(rootNames) && !(utf8.ValidString(name) && sameName(name, rootNames[index])) {
			return "", outside
		}
	}
	if len(names) < len(rootNames) {
		return "", outside
	}
	return strings.TrimPrefix(`\`+strings.Join(names, `\`), `\`+strings.Join(names[:len(rootNames)], `\`)), nil
}
