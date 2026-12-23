// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package registryfile reads registry files and writes the files that Endstate
// imports, without executing operating-system registry commands.
package registryfile

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// RewriteSubtree validates that every section in data is the expected HKCU
// root or one of its descendants, rewrites that root to replacementRoot, and
// returns deterministic UTF-16LE-with-BOM bytes suitable for reg import.
// Values and section order are preserved; only section roots and line ends
// outside a quoted text are changed.
func RewriteSubtree(data []byte, expectedRoot, replacementRoot string) ([]byte, error) {
	expected, err := validationmode.NormalizeHKCU(expectedRoot)
	if err != nil {
		return nil, fmt.Errorf("registry file expected root: %w", err)
	}
	replacement, err := validationmode.NormalizeHKCU(replacementRoot)
	if err != nil {
		return nil, fmt.Errorf("registry file replacement root: %w", err)
	}
	replacement = currentUser + replacement[len("HKCU"):]
	text, err := exportText(data)
	if err != nil {
		return nil, err
	}
	if strings.ContainsRune(strings.ReplaceAll(text, "\r\n", "\n"), '\r') {
		return nil, fmt.Errorf("registry file contains ambiguous carriage returns")
	}
	read, err := parseExport(text)
	if err != nil {
		return nil, err
	}
	if len(read.entries) == 0 {
		return nil, fmt.Errorf("registry file contains no registry key sections")
	}
	for _, item := range read.entries {
		if item.remove {
			return nil, fmt.Errorf("registry file removes a key or a value")
		}
	}
	expectedFold := strings.ToLower(expected)
	rewritten, err := read.withKeys(func(key string) (string, error) {
		normalized, err := validationmode.NormalizeHKCU(key)
		if err != nil {
			return "", fmt.Errorf("registry file key: %w", err)
		}
		if fold := strings.ToLower(normalized); fold != expectedFold && !strings.HasPrefix(fold, expectedFold+`\`) {
			return "", fmt.Errorf("registry file key %q is outside the expected root", key)
		}
		return replacement + normalized[len(expected):], nil
	})
	if err != nil {
		return nil, err
	}
	return encodeFile(rewritten), nil
}

// exportText gives the text of an export for a rewrite or a filter, which keep it as text.
func exportText(data []byte) (string, error) {
	text, _, err := decode(data)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(text) {
		return "", fmt.Errorf("registry file has malformed UTF-16LE content")
	}
	return text, validateText(text)
}

func validateText(value string) error {
	for _, character := range value {
		if character == '\r' || character == '\n' || character == '\t' {
			continue
		}
		if character == 0 || unicode.IsControl(character) {
			return fmt.Errorf("registry file contains ambiguous control content")
		}
	}
	return nil
}
