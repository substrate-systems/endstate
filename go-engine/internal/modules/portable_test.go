// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChoiceSettingNeedsAClosedListOfPlainWords(t *testing.T) {
	target := func(format, section string) map[string]SettingTarget {
		return map[string]SettingTarget{"linux": {File: "settings.json", Format: format, Section: section, Key: "wrap"}}
	}
	choice := func(values ...string) PortableSettingDef {
		return PortableSettingDef{Type: "choice", Values: values, Targets: target("jsonc", "")}
	}
	longest := strings.Repeat("a", 30)
	bound := int64(1)
	bounded := choice("on")
	bounded.Minimum = &bound
	ini := choice("on")
	ini.Targets = target("ini", "view")
	listed := PortableSettingDef{Type: "boolean", Values: []string{"on"}, Targets: target("jsonc", "")}

	for name, tc := range map[string]struct {
		def PortableSettingDef
		ok  bool
	}{
		"closed list":        {choice("off", "on"), true},
		"longest entry":      {choice(longest), true},
		"no list":            {choice(), false},
		"empty list":         {PortableSettingDef{Type: "choice", Values: []string{}, Targets: target("jsonc", "")}, false},
		"empty entry":        {choice(""), false},
		"duplicate":          {choice("on", "on"), false},
		"too long":           {choice(longest + "a"), false},
		"double quote":       {choice(`a"b`), false},
		"single quote":       {choice("a'b"), false},
		"backslash":          {choice(`a\b`), false},
		"slash":              {choice("a/b"), false},
		"control character":  {choice("a\nb"), false},
		"not ASCII":          {choice("é"), false},
		"escaped by encoder": {choice("a<b"), false},
		"numeric bounds":     {bounded, false},
		"ini target":         {ini, false},
		"list on a boolean":  {listed, false},
	} {
		m := &Module{PortableSettings: map[string]PortableSettingDef{"wrap": tc.def}}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}

	def := choice("off", "wordWrapColumn", longest)
	for raw, want := range map[string]bool{
		`"off"`: true, `"wordWrapColumn"`: true, `"` + longest + `"`: true,
		`"on"`: false, `"OFF"`: false, `""`: false, `off`: false, `"o\u0066f"`: false,
		`true`: false, `null`: false, `["off"]`: false, `{"off":1}`: false,
	} {
		if got := def.Accepts(json.RawMessage(raw)); got != want {
			t.Errorf("Accepts(%s) = %v, want %v", raw, got, want)
		}
	}
}
