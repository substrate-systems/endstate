// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"strings"
)

// SameKey reports whether two registry keys name the same key: their
// CanonicalKey spellings compare as the registry compares names.
func SameKey(a, b string) bool {
	return sameName(CanonicalKey(a), CanonicalKey(b))
}

// SameValueName reports whether two value names name the same value of one
// key, compared as the registry compares names.
func SameValueName(a, b string) bool {
	return sameName(a, b)
}

// EachWritten calls each for every key and value that a registry file writes, in the order of the file. A
// value has the key that it is in. For a text that is no registry file it
// calls nothing and gives the error.
func EachWritten(file []byte, each func(key, name string, value bool)) error {
	read, err := parseFile(file)
	if err != nil {
		return err
	}
	for _, entry := range read.entries {
		if !entry.remove {
			each(entry.key, entry.name, entry.value)
		}
	}
	return nil
}

// Twice gives a name that Windows takes for another one in names. Windows cuts a listed name off at a zero
// character, so two entries can come out as one name, and what it then gives for each is that of one.
func Twice(names []string) (string, bool) {
	alike := map[string][]string{}
	for _, name := range names {
		lower := strings.ToLower(name)
		for _, other := range alike[lower] {
			if sameName(name, other) {
				return name, true
			}
		}
		alike[lower] = append(alike[lower], name)
	}
	return "", false
}
