// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package releaseinputs

import "testing"

// releasedPins are the Nixpkgs pins that releases had, oldest first. Saves name them,
// so none may leave nixpkgs-pins.json. A changed pin is added at the end of both lists.
var releasedPins = []nixpkgsPin{
	{"5880666fd9eb563038431edb35c2d0aa595884e6", "sha256-OURZPknrTjQrlNyxPdqzyqmU/81Wes1CUP/Ft1Rv/YI="}, // v2.35.0
	{"21757821b3c182b13d9a7eea3d907e0e8b2a83c3", "sha256-WIp15Eqn1rQvQKC1Fop7/wwWGnBK5Gx0ZQzfybqGIkg="}, // v2.37.0
}

func TestEveryReleasePinStaysKnown(t *testing.T) {
	inputs, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	last := releasedPins[len(releasedPins)-1]
	if current := (nixpkgsPin{inputs.Nixpkgs.Revision, inputs.Nixpkgs.NarHash}); current != last {
		t.Fatalf("nix-inputs.json pins %+v: add it at the end of nixpkgs-pins.json and releasedPins, and keep the earlier pins", current)
	}
	if len(nixpkgsPins) != len(releasedPins) {
		t.Fatalf("nixpkgs-pins.json has %d pins, want %d", len(nixpkgsPins), len(releasedPins))
	}
	for i, pin := range releasedPins {
		if nixpkgsPins[i] != pin {
			t.Errorf("pin %d = %+v, want %+v", i, nixpkgsPins[i], pin)
		}
		source := "github:NixOS/nixpkgs/" + pin.Revision
		for _, known := range []string{source, source + "?narHash=" + pin.NarHash} {
			if !IsReleaseNixpkgs(known) {
				t.Errorf("IsReleaseNixpkgs(%q) = false", known)
			}
		}
		// The content of one pin under the revision of another is no release.
		other := releasedPins[(i+1)%len(releasedPins)]
		if mixed := source + "?narHash=" + other.NarHash; IsReleaseNixpkgs(mixed) {
			t.Errorf("IsReleaseNixpkgs(%q) = true", mixed)
		}
	}
	for _, unknown := range []string{"", "nixpkgs", "github:NixOS/nixpkgs", "github:NixOS/nixpkgs/", "github:example/nixpkgs/" + last.Revision} {
		if IsReleaseNixpkgs(unknown) {
			t.Errorf("IsReleaseNixpkgs(%q) = true", unknown)
		}
	}
}
