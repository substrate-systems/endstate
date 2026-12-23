// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package registryvalue

import (
	"encoding/binary"
	"testing"
)

func TestOnlyATextThatGivesBackEachByteHoldsThem(t *testing.T) {
	wide := func(units ...uint16) []byte {
		var data []byte
		for _, unit := range units {
			data = binary.LittleEndian.AppendUint16(data, unit)
		}
		return data
	}
	for name, test := range map[string]struct {
		text string
		data []byte
		want bool
	}{
		"a text":                    {"a", wide('a', 0), true},
		"a text without an end":     {"a", wide('a'), true},
		"no text":                   {"", wide(0), true},
		"no bytes":                  {"", nil, true},
		"a pair":                    {"\U0001f600", wide(0xd83d, 0xde00, 0), true},
		"a text that goes on":       {"a", wide('a', 0, 'b', 0), false},
		"a text with two ends":      {"a", wide('a', 0, 0), false},
		"half a pair":               {"\ufffd", wide(0xd83d, 0), false},
		"half a character":          {"a", append(wide('a', 0), 1), false},
		"half a character, no text": {"", []byte{1}, false},
	} {
		if got := Holds(test.text, test.data); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
