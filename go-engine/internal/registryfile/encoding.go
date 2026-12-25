// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// decode gives the text of a registry file, and whether it is written as UTF-16LE. A file without
// the mark of UTF-16LE is UTF-8. A zero in it means that it is something else, for example UTF-16LE
// that lost its mark.
func decode(data []byte) (text string, wide bool, _ error) {
	switch {
	case strings.HasPrefix(string(data[:min(2, len(data))]), "\xff\xfe"):
		if len(data)%2 != 0 {
			return "", true, errors.New("registry file has malformed UTF-16LE content")
		}
		return decodeWide(data[2:]), true, nil
	case strings.HasPrefix(string(data[:min(2, len(data))]), "\xfe\xff"):
		return "", true, errors.New("registry file UTF-16BE encoding is unsupported")
	}
	text = strings.TrimPrefix(string(data), "\ufeff")
	if !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 {
		return "", false, errors.New("registry file is neither UTF-8 nor UTF-16LE with a byte order mark")
	}
	return text, false, nil
}

// decodeWide gives UTF-16LE as a string. The registry takes any 16 bits as a character, so half of a
// pair can stand alone. It gets the three bytes that UTF-8 would give it, and encodeWide reads them.
func decodeWide(data []byte) string {
	text := make([]byte, 0, len(data))
	for at := 0; at+1 < len(data); at += 2 {
		unit := rune(binary.LittleEndian.Uint16(data[at:]))
		if !utf16.IsSurrogate(unit) {
			text = utf8.AppendRune(text, unit)
			continue
		}
		if at+3 < len(data) {
			if pair := utf16.DecodeRune(unit, rune(binary.LittleEndian.Uint16(data[at+2:]))); pair != utf8.RuneError {
				text = utf8.AppendRune(text, pair)
				at += 2
				continue
			}
		}
		text = append(text, 0xe0|byte(unit>>12), 0x80|byte(unit>>6)&0x3f, 0x80|byte(unit)&0x3f)
	}
	return string(text)
}

func encodeWide(text string) []byte {
	units := make([]uint16, 0, len(text))
	for at := 0; at < len(text); {
		character, size := utf8.DecodeRuneInString(text[at:])
		if character == utf8.RuneError && size == 1 && at+2 < len(text) {
			units = append(units, uint16(text[at])<<12|uint16(text[at+1]&0x3f)<<6|uint16(text[at+2]&0x3f))
			at += 3
			continue
		}
		units = utf16.AppendRune(units, character)
		at += size
	}
	data := make([]byte, 0, 2*len(units))
	for _, unit := range units {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

// encodeFile gives the file that reg.exe reads and writes: UTF-16LE with a byte order mark.
func encodeFile(text string) []byte {
	return append([]byte{0xff, 0xfe}, encodeWide(text)...)
}
