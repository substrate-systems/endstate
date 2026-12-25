// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func integer(n int64) Value { return Value{Type: "integer", Present: true, Integer: &n} }

func boundedInteger(min, max int64) Target {
	return Target{File: "kscreenlockerrc", Group: "Daemon", Key: "LockGrace", Type: "integer", Min: &min, Max: &max}
}

// Malformed or target-bearing payloads must never acquire mutation authority.
func TestDecodeRejectsInvalidDesktopState(t *testing.T) {
	for _, data := range []string{
		`{"type":"boolean","present":false,"value":false}` + "\n",
		`{"type":"boolean","present":true}` + "\n",
		`{"type":"boolean","present":true,"value":null}` + "\n",
		`{"type":"boolean","present":true,"value":"false"}` + "\n",
		`{"type":"float","present":false}` + "\n",
		`{"type":"boolean","present":false,"target":"other"}` + "\n",
		`{"type":"boolean","present":false}` + "\n{}",
		`{"type":"boolean","present":true,"present":false}` + "\n",
		`{"type":"boolean"}` + "\n",
		strings.Repeat(" ", MaxPayloadBytes+1),
	} {
		t.Run(data[:min(len(data), 70)], func(t *testing.T) {
			if _, err := Decode([]byte(data)); err == nil {
				t.Fatal("accepted invalid desktop payload")
			}
		})
	}
}

// False and inheritance must survive the portable encoding independently.
func TestDesktopStateDistinguishesFalseAndAbsence(t *testing.T) {
	absent, err := Decode([]byte("{\"type\":\"boolean\",\"present\":false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := Decode([]byte("{\"type\":\"boolean\",\"present\":true,\"value\":false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if absent.Equal(explicit) || absent.Value != nil || explicit.Value == nil || *explicit.Value {
		t.Fatal("false collapsed into absence")
	}
}

// A target belongs to exactly one family, and each family accepts only the
// names its own file format reads back unchanged.
func TestTargetValidateAcceptsOneFamilyWithCanonicalNames(t *testing.T) {
	gnome := Target{Schema: "org.example.settings", Path: "/org/example/", Key: "enabled", Type: "boolean"}
	kde := Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}
	with := func(base Target, edit func(*Target)) Target { edit(&base); return base }
	for _, test := range []struct {
		name   string
		target Target
		valid  bool
	}{
		{"GSettings target", gnome, true},
		{"KConfig target", kde, true},
		{"both families", with(kde, func(t *Target) { t.Schema, t.Path = gnome.Schema, gnome.Path }), false},
		{"neither family", Target{Key: "enabled", Type: "boolean"}, false},
		{"KConfig file with a dot and dash", with(kde, func(t *Target) { t.File = "plasma-org.kde.plasma.desktop-appletsrc" }), true},
		{"KConfig file with a path separator", with(kde, func(t *Target) { t.File = "../kwinrc" }), false},
		{"KConfig file that starts with a dot", with(kde, func(t *Target) { t.File = ".kwinrc" }), false},
		{"KConfig global file", with(kde, func(t *Target) { t.File = "kdeglobals" }), true},
		{"KConfig file over 255 bytes", with(kde, func(t *Target) { t.File = strings.Repeat("a", 256) }), false},
		{"KConfig group with a space inside", with(kde, func(t *Target) { t.Group = "Edge Borders" }), true},
		{"KConfig group with a bracket", with(kde, func(t *Target) { t.Group = "Win[dows" }), false},
		{"KConfig group with a backslash", with(kde, func(t *Target) { t.Group = `Win\dows` }), false},
		{"KConfig group with a leading space", with(kde, func(t *Target) { t.Group = " Windows" }), false},
		{"KConfig group with a trailing space", with(kde, func(t *Target) { t.Group = "Windows " }), false},
		{"KConfig group that starts with a dollar", with(kde, func(t *Target) { t.Group = "$i" }), false},
		{"KConfig group that is not ASCII", with(kde, func(t *Target) { t.Group = "Fen\u00eatres" }), false},
		{"KConfig key with an equals sign", with(kde, func(t *Target) { t.Key = "A=B" }), false},
		{"KConfig key that starts with a comment mark", with(kde, func(t *Target) { t.Key = "#Edge" }), false},
		{"KConfig key with a control character", with(kde, func(t *Target) { t.Key = "Edge\tBorder" }), false},
		{"KConfig target of another type", with(kde, func(t *Target) { t.Type = "string" }), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.target.Validate(); (err == nil) != test.valid {
				t.Fatalf("Validate() = %v, want valid=%v", err, test.valid)
			}
		})
	}
}

// The identity names the family, so equal keys in different families never
// share a claim, and a GNOME target keeps its existing identity.
func TestTargetIdentityBackendAndBacking(t *testing.T) {
	gnome := Target{Schema: "org.example.settings", Path: "/org/example/", Key: "enabled", Type: "boolean"}
	kde := Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}
	if gnome.Identity() != "gsettings:/org/example/enabled" || gnome.Backend() != "gsettings" || gnome.Backing() != UserDatabaseCoordinate {
		t.Fatalf("GSettings target = %q %q %q", gnome.Identity(), gnome.Backend(), gnome.Backing())
	}
	if kde.Identity() != "kconfig:kwinrc[Windows]ElectricBorderMaximize" || kde.Backend() != "kconfig" || kde.Backing() != "${xdg.config}/kwinrc" {
		t.Fatalf("KConfig target = %q %q %q", kde.Identity(), kde.Backend(), kde.Backing())
	}
}

type observedReader struct {
	observation Observation
	err         error
}

func (r observedReader) Read(context.Context, Target) (Observation, error) {
	return r.observation, r.err
}

// An unreadable or unsupported raw state must not produce an absence payload.
func TestReadRejectsUnavailableAndWrongType(t *testing.T) {
	target := Target{Schema: "org.example.settings", Path: "/org/example/", Key: "enabled", Type: "boolean"}
	for _, reader := range []Reader{nil, observedReader{err: ErrUnavailable}, observedReader{observation: Observation{Scope: "fixture", User: Value{Type: "string"}}}, observedReader{observation: Observation{Scope: "fixture", User: Value{Type: "boolean", Present: true}}}} {
		if _, err := Read(context.Background(), reader, target); err == nil {
			t.Fatal("unavailable or unsupported state became absence")
		}
	}
}

// Boolean payloads and snapshots hash into existing journal digests, so the
// integer variant must not move one byte of their encoding.
func TestBooleanEncodingKeepsItsBytes(t *testing.T) {
	yes, no := true, false
	for _, test := range []struct {
		value Value
		want  string
	}{
		{Value{Type: "boolean"}, `{"type":"boolean","present":false}`},
		{Value{Type: "boolean", Present: true, Value: &no}, `{"type":"boolean","present":true,"value":false}`},
		{Value{Type: "boolean", Present: true, Value: &yes}, `{"type":"boolean","present":true,"value":true}`},
	} {
		got, err := Encode(test.value)
		if err != nil || string(got) != test.want+"\n" {
			t.Fatalf("Encode = %q, %v, want %q", got, err, test.want)
		}
		if raw, _ := json.Marshal(test.value); string(raw) != test.want {
			t.Fatalf("json.Marshal = %q, want %q", raw, test.want)
		}
	}
}

// An integer payload keeps type, present and value in order, and only the
// canonical decimal spelling of a signed 32-bit number decodes.
func TestIntegerPayloadIsCanonicalDecimal(t *testing.T) {
	for _, data := range []string{
		`{"type":"integer","present":false}`,
		`{"type":"integer","present":true,"value":0}`,
		`{"type":"integer","present":true,"value":300}`,
		`{"type":"integer","present":true,"value":-5}`,
		`{"type":"integer","present":true,"value":2147483647}`,
		`{"type":"integer","present":true,"value":-2147483648}`,
	} {
		value, err := Decode([]byte(data + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		if again, err := Encode(value); err != nil || string(again) != data+"\n" {
			t.Fatalf("%s re-encoded as %q, %v", data, again, err)
		}
	}
	for _, data := range []string{
		`{"type":"integer","present":true,"value":0300}`,
		`{"type":"integer","present":true,"value":+5}`,
		`{"type":"integer","present":true,"value":5.0}`,
		`{"type":"integer","present":true,"value":1.5}`,
		`{"type":"integer","present":true,"value":3e2}`,
		`{"type":"integer","present":true,"value":-0}`,
		`{"type":"integer","present":true,"value":"300"}`,
		`{"type":"integer","present":true,"value":true}`,
		`{"type":"integer","present":true,"value":null}`,
		`{"type":"integer","present":true}`,
		`{"type":"integer","present":false,"value":0}`,
		`{"type":"integer","present":true,"value":2147483648}`,
		`{"type":"integer","present":true,"value":-2147483649}`,
		`{"type":"integer","present":true,"value":99999999999999999999}`,
		`{"type":"boolean","present":true,"value":1}`,
		`{"type":"integer","present":true,"value":1,"extra":2}`,
		`{"value":300,"type":"integer","present":true}`,
	} {
		t.Run(data, func(t *testing.T) {
			if _, err := Decode([]byte(data + "\n")); err == nil {
				t.Fatal("accepted a payload outside the integer grammar")
			}
		})
	}
}

// Zero is a legal bound and a legal value. A pointer that omitempty drops when
// nil must still encode when it points at zero, or the target would lose its
// lower bound on the way into a journal.
func TestTargetBoundsSurviveEncodingWhenZero(t *testing.T) {
	target := boundedInteger(0, 3600)
	raw, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"file":"kscreenlockerrc","group":"Daemon","key":"LockGrace","type":"integer","min":0,"max":3600}`
	if string(raw) != want {
		t.Fatalf("encoded %s, want %s", raw, want)
	}
	var back Target
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Min == nil || *back.Min != 0 || back.Max == nil || *back.Max != 3600 || !back.Equal(target) {
		t.Fatalf("decoded %+v", back)
	}
	// A boolean target adds no field, so its journal digests do not move.
	boolean, _ := json.Marshal(Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"})
	if string(boolean) != `{"file":"kwinrc","group":"Windows","key":"ElectricBorderMaximize","type":"boolean"}` {
		t.Fatalf("boolean target encoded as %s", boolean)
	}
}

// A target admits only its own type, and an integer only inside its declared
// range. Absence is always admitted, because it holds no value to bound.
func TestTargetAdmitsOnlyItsTypeAndRange(t *testing.T) {
	yes := true
	target := boundedInteger(0, 3600)
	for _, test := range []struct {
		name   string
		target Target
		value  Value
		admit  bool
	}{
		{"lower bound", target, integer(0), true},
		{"upper bound", target, integer(3600), true},
		{"inside", target, integer(300), true},
		{"below", target, integer(-1), false},
		{"above", target, integer(3601), false},
		{"integer absence", target, Value{Type: "integer"}, true},
		{"boolean for an integer target", target, Value{Type: "boolean", Present: true, Value: &yes}, false},
		{"integer for a boolean target", Target{File: "kwinrc", Group: "Windows", Key: "K", Type: "boolean"}, integer(1), false},
		{"boolean absence for an integer target", target, Value{Type: "boolean"}, false},
		{"boolean", Target{File: "kwinrc", Group: "Windows", Key: "K", Type: "boolean"}, Value{Type: "boolean", Present: true, Value: &yes}, true},
		{"invalid value", target, Value{Type: "integer", Present: true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.target.Admits(test.value)
			if (err == nil) != test.admit {
				t.Fatalf("Admits = %v, want admit=%v", err, test.admit)
			}
			// A refusal names the key so the operator can find it.
			if err != nil && !strings.Contains(err.Error(), test.target.Identity()) {
				t.Fatalf("refusal does not name the key: %v", err)
			}
		})
	}
}

// A KConfig integer target declares its bounds. GSettings stays boolean-only.
func TestIntegerTargetValidation(t *testing.T) {
	ptr := func(n int64) *int64 { return &n }
	kde := func(edit func(*Target)) Target {
		target := boundedInteger(0, 3600)
		edit(&target)
		return target
	}
	for _, test := range []struct {
		name   string
		target Target
		valid  bool
	}{
		{"bounded integer", boundedInteger(0, 3600), true},
		{"negative bounds", boundedInteger(-10, -1), true},
		{"single value range", boundedInteger(5, 5), true},
		{"32-bit extremes", boundedInteger(-2147483648, 2147483647), true},
		{"no min", kde(func(t *Target) { t.Min = nil }), false},
		{"no max", kde(func(t *Target) { t.Max = nil }), false},
		{"no bounds", kde(func(t *Target) { t.Min, t.Max = nil, nil }), false},
		{"min above max", boundedInteger(10, 9), false},
		{"min below 32 bits", kde(func(t *Target) { t.Min = ptr(-2147483649) }), false},
		{"max above 32 bits", kde(func(t *Target) { t.Max = ptr(2147483648) }), false},
		{"boolean with a bound", kde(func(t *Target) { t.Type = "boolean" }), false},
		{"GSettings integer", Target{Schema: "org.example", Path: "/org/example/", Key: "k", Type: "integer", Min: ptr(0), Max: ptr(9)}, false},
		{"GSettings boolean with a bound", Target{Schema: "org.example", Path: "/org/example/", Key: "k", Type: "boolean", Min: ptr(0)}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.target.Validate(); (err == nil) != test.valid {
				t.Fatalf("Validate() = %v, want valid=%v", err, test.valid)
			}
		})
	}
}

// A backend that answers with another type than the target's must not feed a
// snapshot: the prior state would then restore a value of the wrong type.
func TestReadRejectsAValueOfAnotherTypeThanTheTarget(t *testing.T) {
	target := boundedInteger(0, 3600)
	reader := observedReader{observation: Observation{Scope: "fixture", User: Value{Type: "boolean"}}}
	if _, err := Read(context.Background(), reader, target); err == nil {
		t.Fatal("a boolean observation answered an integer target")
	}
	// A stored value outside the declared range still reads: bounds govern desired values only.
	reader = observedReader{observation: Observation{Scope: "fixture", User: integer(99999)}}
	if observed, err := Read(context.Background(), reader, target); err != nil || !observed.User.Equal(integer(99999)) {
		t.Fatalf("a stored value outside the bounds must still read: %+v %v", observed, err)
	}
}

func text(s string) Value { return Value{Type: "string", Present: true, Text: &s} }

func boundedString(format string) Target {
	return Target{File: "kdeglobals", Group: "General", Key: "TerminalService", Type: "string", Format: format}
}

func nested(subgroups ...string) Target {
	min, max := int64(0), int64(3600)
	return Target{File: "powerdevilrc", Group: "AC", Subgroups: subgroups, Key: "TurnOffDisplayIdleTimeoutSec", Type: "integer", Min: &min, Max: &max}
}

// A nested target names one group per segment and keeps its single-group
// identity when it has none. The identity is what journals and collision
// claims compare, so two spellings of one value must not exist.
func TestNestedTargetIdentityAndEncoding(t *testing.T) {
	if got, want := nested("Display").Identity(), "kconfig:powerdevilrc[AC][Display]TurnOffDisplayIdleTimeoutSec"; got != want {
		t.Fatalf("identity %q, want %q", got, want)
	}
	if got, want := nested("A", "B", "C").Identity(), "kconfig:powerdevilrc[AC][A][B][C]TurnOffDisplayIdleTimeoutSec"; got != want {
		t.Fatalf("identity %q, want %q", got, want)
	}
	if got, want := nested().Identity(), "kconfig:powerdevilrc[AC]TurnOffDisplayIdleTimeoutSec"; got != want {
		t.Fatalf("a target without subgroups changed identity: %q, want %q", got, want)
	}
	raw, err := json.Marshal(nested("Display"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"file":"powerdevilrc","group":"AC","subgroups":["Display"],"key":"TurnOffDisplayIdleTimeoutSec","type":"integer","min":0,"max":3600}`
	if string(raw) != want {
		t.Fatalf("encoded %s, want %s", raw, want)
	}
	if raw, _ := json.Marshal(nested()); strings.Contains(string(raw), "subgroups") {
		t.Fatalf("a target without subgroups encoded them: %s", raw)
	}
}

// A subgroup segment obeys the character rules of a group, and the depth is bounded.
func TestNestedTargetValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		target Target
		valid  bool
	}{
		{"one subgroup", nested("Display"), true},
		{"eight subgroups", nested("1", "2", "3", "4", "5", "6", "7", "8"), true},
		{"nine subgroups", nested("1", "2", "3", "4", "5", "6", "7", "8", "9"), false},
		{"empty segment", nested(""), false},
		{"segment with a bracket", nested("Dis]play"), false},
		{"segment with a backslash", nested(`Dis\play`), false},
		{"segment that starts with a dollar", nested("$i"), false},
		{"segment that starts with a comment mark", nested("#Display"), false},
		{"segment with an edge space", nested("Display "), false},
		{"segment that is not ASCII", nested("Anzeige\u00e4"), false},
		{"segment with a separator control character", nested("A\x1dB"), false},
		{"segment over 255 bytes", nested(strings.Repeat("a", 256)), false},
		{"GSettings target with a subgroup", Target{Schema: "org.example", Path: "/org/example/", Subgroups: []string{"A"}, Key: "k", Type: "boolean"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.target.Validate(); (err == nil) != test.valid {
				t.Fatalf("Validate() = %v, want valid=%v", err, test.valid)
			}
		})
	}
}

// A string is a stored value, so its grammar is the one KConfig reads back as
// the same text: printable ASCII, no backslash, no edge space, at most 255 bytes.
func TestStringPayloadIsBoundedPrintableText(t *testing.T) {
	for _, data := range []string{
		`{"type":"string","present":false}`,
		`{"type":"string","present":true,"value":"konsole"}`,
		`{"type":"string","present":true,"value":"org.kde.konsole.desktop"}`,
		`{"type":"string","present":true,"value":"a b"}`,
		`{"type":"string","present":true,"value":"a\"b"}`,
		`{"type":"string","present":true,"value":"` + strings.Repeat("a", 255) + `"}`,
	} {
		value, err := Decode([]byte(data + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		if again, err := Encode(value); err != nil || string(again) != data+"\n" {
			t.Fatalf("%s re-encoded as %q, %v", data, again, err)
		}
	}
	for _, data := range []string{
		`{"type":"string","present":true,"value":""}`,
		`{"type":"string","present":true,"value":" konsole"}`,
		`{"type":"string","present":true,"value":"konsole "}`,
		`{"type":"string","present":true,"value":"a\\b"}`,
		`{"type":"string","present":true,"value":"a\tb"}`,
		`{"type":"string","present":true,"value":"a\nb"}`,
		`{"type":"string","present":true,"value":"caf\u00e9"}`,
		`{"type":"string","present":true,"value":"` + strings.Repeat("a", 256) + `"}`,
		`{"type":"string","present":true,"value":1}`,
		`{"type":"string","present":true,"value":true}`,
		`{"type":"string","present":true,"value":null}`,
		`{"type":"string","present":true}`,
		`{"type":"string","present":false,"value":"konsole"}`,
		`{"type":"string","present":true,"value":"\u006bonsole"}`,
		`{"type":"integer","present":true,"value":"5"}`,
		`{"type":"boolean","present":true,"value":"true"}`,
	} {
		t.Run(data[:min(len(data), 70)], func(t *testing.T) {
			if _, err := Decode([]byte(data + "\n")); err == nil {
				t.Fatal("accepted a payload outside the string grammar")
			}
		})
	}
}

// A string target accepts only values of its closed format. The format is a
// positive grammar, so an argument list, a path or a shell expansion is refused
// where a terminal key could be turned into a command line.
func TestStringTargetAdmitsOnlyItsFormat(t *testing.T) {
	for _, test := range []struct {
		format, value string
		admit         bool
	}{
		{"desktop-file-id", "org.kde.konsole.desktop", true},
		{"desktop-file-id", "foo_bar-1.desktop", true},
		{"desktop-file-id", "konsole", false},
		{"desktop-file-id", ".desktop", false},
		{"desktop-file-id", "my app.desktop", false},
		{"desktop-file-id", "/usr/share/applications/konsole.desktop", false},
		{"desktop-file-id", "konsole.desktop;rm", false},
		{"plugin-id", "org.kde.plasma.digitalclock", true},
		{"plugin-id", "kwin_effect-1", true},
		{"plugin-id", "org..kde", false},
		{"plugin-id", ".org.kde", false},
		{"plugin-id", "org.kde.", false},
		{"plugin-id", "org kde", false},
		{"plugin-id", "org/kde", false},
		{"program-name", "konsole", true},
		{"program-name", "xterm-256color", true},
		{"program-name", "g++", true},
		{"program-name", "9wm", true},
		{"program-name", "konsole -e fish", false},
		{"program-name", "/usr/bin/konsole", false},
		{"program-name", "./konsole", false},
		{"program-name", "-konsole", false},
		{"program-name", ".konsole", false},
		{"program-name", "~/bin/konsole", false},
		{"program-name", "$TERMINAL", false},
		{"program-name", `"konsole"`, false},
		{"program-name", "'konsole'", false},
		{"program-name", "kon`sole`", false},
	} {
		t.Run(test.format+" "+test.value, func(t *testing.T) {
			target := boundedString(test.format)
			if err := target.Validate(); err != nil {
				t.Fatal(err)
			}
			err := target.Admits(text(test.value))
			if (err == nil) != test.admit {
				t.Fatalf("Admits(%q) = %v, want admit=%v", test.value, err, test.admit)
			}
			if err != nil && (!strings.Contains(err.Error(), target.Identity()) || !strings.Contains(err.Error(), test.format)) {
				t.Fatalf("refusal does not name the key and format: %v", err)
			}
			// A prior snapshot meets the type only, so any stored text of the grammar reverts.
			if err := target.RequireType(text(test.value)); err != nil {
				t.Fatalf("a stored value of the string grammar was refused as a prior: %v", err)
			}
		})
	}
	target := boundedString("program-name")
	for _, value := range []Value{{Type: "string"}} {
		if err := target.Admits(value); err != nil {
			t.Fatalf("absence refused: %v", err)
		}
	}
	if err := target.Admits(integer(5)); err == nil {
		t.Fatal("an integer answered a string target")
	}
}

// A string target declares one format from the closed set and no bounds, and no
// other type declares a format. GSettings stays boolean-only.
func TestStringTargetValidation(t *testing.T) {
	ptr := func(n int64) *int64 { return &n }
	with := func(base Target, edit func(*Target)) Target { edit(&base); return base }
	for _, test := range []struct {
		name   string
		target Target
		valid  bool
	}{
		{"desktop-file-id", boundedString("desktop-file-id"), true},
		{"plugin-id", boundedString("plugin-id"), true},
		{"program-name", boundedString("program-name"), true},
		{"no format", boundedString(""), false},
		{"unknown format", boundedString("path"), false},
		{"format in other case", boundedString("Program-Name"), false},
		{"string with a bound", with(boundedString("program-name"), func(t *Target) { t.Min = ptr(0) }), false},
		{"boolean with a format", Target{File: "kwinrc", Group: "Windows", Key: "K", Type: "boolean", Format: "program-name"}, false},
		{"integer with a format", with(boundedInteger(0, 9), func(t *Target) { t.Format = "program-name" }), false},
		{"GSettings string", Target{Schema: "org.example", Path: "/org/example/", Key: "k", Type: "string", Format: "program-name"}, false},
		{"kdeglobals file", boundedString("program-name"), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.target.Validate(); (err == nil) != test.valid {
				t.Fatalf("Validate() = %v, want valid=%v", err, test.valid)
			}
		})
	}
}
