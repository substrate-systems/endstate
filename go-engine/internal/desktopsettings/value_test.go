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
		`{"type":"string","present":false}` + "\n",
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
		{"KConfig global file", with(kde, func(t *Target) { t.File = "kdeglobals" }), false},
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
	// A string is a later type and must not decode yet.
	if _, err := Decode([]byte(`{"type":"string","present":true,"value":"x"}` + "\n")); err == nil {
		t.Fatal("accepted a string payload")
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

// Targets that hold bound pointers compare by value, and a clone never shares
// a pointer with the original.
func TestTargetEqualAndCloneCompareBounds(t *testing.T) {
	a, b := boundedInteger(0, 3600), boundedInteger(0, 3600)
	if !a.Equal(b) || a.Equal(boundedInteger(0, 3601)) || a.Equal(boundedInteger(1, 3600)) {
		t.Fatal("Equal ignored a bound")
	}
	bare := a
	bare.Min = nil
	if a.Equal(bare) || bare.Equal(a) {
		t.Fatal("Equal treated a missing bound as zero")
	}
	clone := a.Clone()
	*clone.Max = 1
	if *a.Max != 3600 {
		t.Fatal("Clone shared a bound with its source")
	}
}

// An integer snapshot clones its number, so a copy never edits the original.
func TestIntegerValueCloneAndEqual(t *testing.T) {
	a := integer(7)
	b := a.Clone()
	*b.Integer = 8
	if *a.Integer != 7 || a.Equal(b) || !a.Equal(integer(7)) || a.Equal(Value{Type: "integer"}) {
		t.Fatal("integer clone or comparison is wrong")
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
