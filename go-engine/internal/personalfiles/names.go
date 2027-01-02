// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxNameBytes = 255  // of one name, on ext4 and as UTF-16 units on NTFS, exFAT and APFS
	maxPathBytes = 8192 // of one path in a list
	maxPathDepth = 512
)

// incomingFolder holds files on the new computer until they are checked.
const incomingFolder = ".endstate-incoming"

var errUnsafeEntry = errors.New("the path of the entry is not safe")

var decompositionTable = sync.OnceValue(func() map[rune][]rune {
	table := make(map[rune][]rune, 2100)
	for part := range strings.SplitSeq(strings.TrimSuffix(decompositions, " "), " ") {
		runes := []rune(part)
		table[runes[0]] = runes[1:]
	}
	return table
})

// sameNameKey gives the same text for two names that some system takes for the same: they
// differ only in case or in the way that Unicode writes an accent. It also puts a few names
// together that no system does, which only gives one of them another name on the disk.
func sameNameKey(name string) string {
	ascii := true
	for i := 0; i < len(name); i++ {
		if name[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(name)
	}
	table := decompositionTable()
	runes := make([]rune, 0, len(name))
	for _, r := range name {
		if parts, ok := table[r]; ok {
			runes = append(runes, parts...)
		} else if r >= 0xAC00 && r <= 0xD7A3 { // a Korean syllable
			index := r - 0xAC00
			runes = append(runes, 0x1100+index/588, 0x1161+index%588/28)
			if last := index % 28; last != 0 {
				runes = append(runes, 0x11A7+last)
			}
		} else {
			runes = append(runes, r)
		}
	}
	for i := range runes {
		runes[i] = unicode.ToLower(unicode.ToUpper(runes[i]))
	}
	for start := 0; start < len(runes); start++ {
		end := start
		for end < len(runes) && unicode.Is(unicode.Mn, runes[end]) {
			end++
		}
		if end > start {
			slices.Sort(runes[start:end])
			start = end
		}
	}
	return string(runes)
}

// deviceName says that Windows takes name for a device, also with an extension.
func deviceName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if rest, ok := strings.CutPrefix(base, prefix); ok {
			switch rest {
			case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
				return true
			}
		}
	}
	return false
}

// safeName gives name in a form that every system can hold. It gives the same name back when
// that already is one.
func safeName(name string) string { return safeNameWithin(name, true) }

// safeNameWithin is safeName; with bytesCount also a name with more than 255 bytes, which
// Linux cannot hold, is too long.
func safeNameWithin(name string, bytesCount bool) string {
	var b strings.Builder
	for i, r := range name {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(name[i:]); size == 1 {
				b.WriteByte('_')
				continue
			}
		}
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			r = '_'
		}
		b.WriteRune(r)
	}
	safe := b.String()
	if trimmed := strings.TrimRight(safe, ". "); trimmed != safe {
		safe = trimmed + strings.Repeat("_", len(safe)-len(trimmed))
	}
	if safe == "" || deviceName(safe) || ownName(safe) {
		safe = "_" + safe
	}
	if bytesCount && len(safe) > maxNameBytes || len(utf16.Encode([]rune(safe))) > maxNameBytes {
		safe = distinctName(name, 0)
	}
	return safe
}

// distinctName gives a safe name for the original name that differs from the plain safe name.
// The same original always gets the same one.
func distinctName(name string, attempt int) string {
	hash := sha256.New()
	hash.Write([]byte(name))
	hash.Write([]byte{byte(attempt)})
	extension := path.Ext(name)
	if len(extension) > 20 || extension == name {
		extension = ""
	}
	base := strings.TrimSuffix(name, extension)
	if short := []rune(base); len(short) > 40 {
		base = string(short[:40])
	}
	return safeName(base + " (" + hex.EncodeToString(hash.Sum(nil))[:8] + ")" + extension)
}

// ownName says that the engine itself uses a name like this for unfinished files.
func ownName(name string) bool {
	key := sameNameKey(name)
	return key == incomingFolder || strings.HasPrefix(key, temporaryPrefix)
}

// systemFile names the files that a system writes into folders of a person for itself. They
// hold nothing of the person, and one from elsewhere can change how a folder looks and where
// its picture comes from.
func systemFile(name string) bool {
	switch strings.ToLower(name) {
	case "desktop.ini", "thumbs.db", ".ds_store", ".localized":
		return true
	}
	return false
}

// splitPath takes a path from a list apart. It refuses every path that is not a plain way
// down from the folder of a place.
func splitPath(value string) ([]string, error) {
	if len(value) > maxPathBytes || strings.ContainsRune(value, 0) {
		return nil, errUnsafeEntry
	}
	names := strings.Split(value, "/")
	if len(names) < 2 || len(names) > maxPathDepth {
		return nil, errUnsafeEntry
	}
	for _, name := range names {
		if name == "" || name == "." || name == ".." || ownName(name) {
			return nil, errUnsafeEntry
		}
	}
	return names, nil
}

// checkStored refuses a name on the disk that the engine would not have given.
func checkStored(value string) error {
	names, err := splitPath(value)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !utf8.ValidString(name) || safeName(name) != name {
			return errUnsafeEntry
		}
	}
	return nil
}

// nameOn gives name as system can hold it.
func nameOn(system, name string) string {
	switch {
	case system == "windows":
		return safeNameWithin(name, false)
	case system == "darwin" && !utf8.ValidString(name):
		return safeName(name)
	case len(name) > maxNameBytes:
		return distinctName(name, 0)
	}
	return name
}

// withSuffix puts suffix before the extension: Letter (old computer).docx.
func withSuffix(name, suffix string) string {
	extension := path.Ext(name)
	if extension == name || len(extension) > 20 {
		extension = ""
	}
	base := strings.TrimSuffix(name, extension)
	for len(base)+len(suffix)+len(extension) > maxNameBytes {
		_, size := utf8.DecodeLastRuneInString(base)
		if size == 0 {
			break
		}
		base = base[:len(base)-size]
	}
	return base + suffix + extension
}
