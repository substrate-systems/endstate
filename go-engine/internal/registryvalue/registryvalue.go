// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package registryvalue reads one named registry value through the Windows
// registry API, in the form that capture records and registry-set restore
// compares and writes. Capture and restore both read through it, so a
// captured value and a restored value always have the same representation.
package registryvalue

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
)

// Value is one named registry value. Type is the REG_* name. Data holds a
// REG_DWORD as a decimal string and a REG_SZ or REG_EXPAND_SZ verbatim,
// unexpanded and with every space and tab kept. Data is empty for any other
// type, because registry-set cannot write it.
type Value struct {
	Type string
	Data string
}

// Holds reports whether text gives back data, the stored bytes of a REG_SZ or REG_EXPAND_SZ. It does not
// when data has more than zeros after its first zero, or half a surrogate pair. Zeros at the end, or none,
// are the same text: Windows adds one when it can.
func Holds(text string, data []byte) bool {
	var stored []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		stored = binary.LittleEndian.AppendUint16(stored, unit)
	}
	rest, found := bytes.CutPrefix(data, stored)
	return found && len(bytes.Trim(rest, "\x00")) == 0
}
