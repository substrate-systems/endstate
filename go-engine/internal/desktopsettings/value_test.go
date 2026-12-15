// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import (
	"context"
	"strings"
	"testing"
)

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
