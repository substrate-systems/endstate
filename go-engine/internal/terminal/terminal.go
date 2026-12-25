// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package terminal prepares text for people. A setup and a catalogue come from other
// computers, so their text must not control the terminal that shows it.
package terminal

import (
	"strings"
	"unicode"
)

// Clean replaces each control character in text, apart from line feeds and tabs, and each
// character that changes the reading direction. JSON for a client is never cleaned.
func Clean(text string) string {
	return strings.Map(func(character rune) rune {
		if character == '\n' || character == '\t' {
			return character
		}
		if unicode.IsControl(character) || unicode.Is(unicode.Bidi_Control, character) {
			return unicode.ReplacementChar
		}
		return character
	}, text)
}
