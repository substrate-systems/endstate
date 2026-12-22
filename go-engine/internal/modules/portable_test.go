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
	ini := func(values ...string) PortableSettingDef {
		def := choice(values...)
		def.Targets = target("ini", "view")
		return def
	}
	listed := PortableSettingDef{Type: "boolean", Values: []string{"on"}, Targets: target("jsonc", "")}

	for name, tc := range map[string]struct {
		def PortableSettingDef
		ok  bool
	}{
		"closed list":        {choice("off", "on"), true},
		"ini target":         {ini("on", "com.example.Theme-2_x"), true},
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
		"ini space":          {ini("a b"), false},
		"ini comma":          {ini("a,b"), false},
		"ini semicolon":      {ini("a;b"), false},
		"ini equals sign":    {ini("a=b"), false},
		"ini at sign":        {ini("@a"), false},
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

// Apply and undo find a running app by its process name, so a module that asks
// for the app to be closed names that process for every OS it writes on.
func TestRunningAppRuleNeedsAProcessNameOnEveryTargetOS(t *testing.T) {
	for name, tc := range map[string]struct {
		windows, linux []string
		ok             bool
	}{
		"both named":    {[]string{"app64.exe"}, []string{"app"}, true},
		"no linux name": {[]string{"app64.exe"}, nil, false},
		"a path":        {[]string{"app64.exe"}, []string{"/usr/bin/app"}, false},
		"empty name":    {[]string{""}, []string{"app"}, false},
		"a padded name": {[]string{"app64.exe"}, []string{"app "}, false},
		"a broken glob": {[]string{"app64.exe"}, []string{"app["}, false},
	} {
		target := SettingTarget{File: "app.ini", Format: "ini", Section: "view", Key: "tray"}
		m := &Module{
			Matches:   MatchCriteria{Exe: tc.windows},
			Platforms: map[string]PlatformVariant{"linux": {Matches: MatchCriteria{Exe: tc.linux}}},
			PortableSettings: map[string]PortableSettingDef{"tray": {
				Type: "boolean", Targets: map[string]SettingTarget{"windows": target, "linux": target},
			}},
			PortableSettingsRequireAppClosed: true,
		}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The older-file rule names a settings file of the module and another file.
func TestOlderSettingsFileRuleNamesATargetAndAnotherFile(t *testing.T) {
	for name, tc := range map[string]struct {
		file  string
		older OlderSettingsFile
		ok    bool
	}{
		"a target's file":       {"app/user.ini", OlderSettingsFile{File: "app/global.ini"}, true},
		"moved below a version": {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Key: "Version", Below: 31}, true},
		"a version but no key":  {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Below: 31}, false},
		"a key but no version":  {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Key: "Version"}, false},
		"not a target":          {"app/other.ini", OlderSettingsFile{File: "app/global.ini"}, false},
		"the file itself":       {"app/user.ini", OlderSettingsFile{File: "app/user.ini"}, false},
		"no older file":         {"app/user.ini", OlderSettingsFile{}, false},
		"outside of home":       {"app/user.ini", OlderSettingsFile{File: "../global.ini"}, false},
		"an absolute older":     {"app/user.ini", OlderSettingsFile{File: "/etc/global.ini"}, false},
	} {
		m := &Module{
			PortableSettings: map[string]PortableSettingDef{"tray": {
				Type: "boolean", Targets: map[string]SettingTarget{"linux": {File: "app/user.ini", Format: "ini", Section: "view", Key: "tray"}},
			}},
			PortableSettingsOlderFiles: map[string]OlderSettingsFile{tc.file: tc.older},
		}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The first version that reads the settings files is a plain version, and only
// a module with preferences can have one.
func TestFirstVersionWithTheSettingsFilesIsAVersion(t *testing.T) {
	settings := map[string]PortableSettingDef{"tray": {
		Type: "boolean", Targets: map[string]SettingTarget{"linux": {File: "app/user.ini", Format: "ini", Section: "view", Key: "tray"}},
	}}
	for name, tc := range map[string]struct {
		since    string
		settings map[string]PortableSettingDef
		ok       bool
	}{
		"a number":            {"31", settings, true},
		"numbers and dots":    {"31.0.1", settings, true},
		"no version":          {"", settings, true},
		"a word":              {"latest", settings, false},
		"a comparison":        {">=31", settings, false},
		"without preferences": {"31", nil, false},
	} {
		m := &Module{PortableSettings: tc.settings, PortableSettingsSince: tc.since}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
