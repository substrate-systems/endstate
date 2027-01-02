// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import (
	"net/netip"
	"testing"
)

// Without this test an address of the home network in one of its other spellings, such as IPv4 inside
// IPv6, could pass as a public one.
func TestIsPublic(t *testing.T) {
	for address, want := range map[string]bool{
		"1.0.0.1":                    true,
		"172.15.255.255":             true,
		"172.32.0.1":                 true,
		"2606:4700::1":               true,
		"::ffff:1.0.0.1":             true,
		"64:ff9b::1.0.0.1":           true,
		"0.0.0.0":                    false,
		"10.1.2.3":                   false,
		"100.64.0.1":                 false,
		"127.0.0.1":                  false,
		"169.254.169.254":            false,
		"172.16.0.1":                 false,
		"192.0.2.1":                  false,
		"192.168.1.1":                false,
		"198.18.0.1":                 false,
		"224.0.0.1":                  false,
		"255.255.255.255":            false,
		"::":                         false,
		"::1":                        false,
		"::127.0.0.1":                false,
		"::ffff:192.168.1.1":         false,
		"64:ff9b::10.0.0.1":          false,
		"64:ff9b:1::1":               false,
		"2001:db8::1":                false,
		"2002:c0a8:101::1":           false,
		"fc00::1":                    false,
		"fe80::1":                    false,
		"fe80::1%eth0":               false,
		"2606:4700::1%eth0":          false,
		"ff02::1":                    false,
		"3fff::1":                    false,
		"2001:0:4136:e378:8000::1":   false,
		"::ffff:0:192.168.1.1":       false,
		"2606:4700:0:0:0:0:c0a8:101": true, // a public network, whatever its last bytes look like
	} {
		if got := IsPublic(netip.MustParseAddr(address)); got != want {
			t.Errorf("IsPublic(%s) = %t, want %t", address, got, want)
		}
	}
	if IsPublic(netip.Addr{}) {
		t.Error("no address is a public one")
	}
}
