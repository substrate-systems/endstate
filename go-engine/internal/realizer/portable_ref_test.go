// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package realizer

import "testing"

// A capture keeps no address with a login. The package stays the one that the setup asks
// for, so an apply does not install it a second time.
func TestPortableRefKeepsNoLoginAndTheIdentityStays(t *testing.T) {
	const wrapper = "path:/nix/store/11111111111111111111111111111111-metadata"
	resolved := func(source string) Element {
		return Element{
			ID: "tool", RequestedRef: "other", AttrPath: "packages.p0", URL: wrapper, StorePaths: []string{"/nix/store/0-tool"},
			Resolution: &InputResolution{
				WrapperURL: wrapper, AttrPath: "packages.p0", ExpandedRef: source + "#default",
				Outputs: []string{"out"}, OutputPaths: map[string]string{"out": "/nix/store/0-tool"},
				Source: InputSource{URL: source, Strength: "immutable"},
			},
		}
	}
	plain := "git+ssh://git@example.com/owner/tool?rev=0123456789abcdef0123456789abcdef01234567"
	if got := PortableRef(resolved(plain).Resolution); got != plain+"#default" {
		t.Errorf("portable ref = %q", got)
	}
	for _, source := range []string{
		"git+https://user:word@example.com/owner/tool?rev=0123456789abcdef0123456789abcdef01234567",
		"https://example.com/tool.tar.gz?access_token=word",
	} {
		element := resolved(source)
		if got := PortableRef(element.Resolution); got != "" {
			t.Errorf("portable ref of an address with a login = %q", got)
		}
		if !Matches(element, Installable{ID: "tool", Ref: source + "#default"}) {
			t.Error("the installed package no longer matches its own request")
		}
	}
}
