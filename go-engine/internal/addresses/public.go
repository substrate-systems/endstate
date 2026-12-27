// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import (
	"net/netip"
	"slices"
)

// notPublic are the blocks of the IANA special-purpose registries that are not of the public
// internet, inside the ranges that IsPublic lets through at all.
var notPublic = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
)

var (
	globalUnicast = netip.MustParsePrefix("2000::/3")
	// translated holds an IPv4 address in its last four bytes. A network without IPv4 gives a
	// public server such an address.
	translated = netip.MustParsePrefix("64:ff9b::/96")
)

func prefixes(texts ...string) []netip.Prefix {
	all := make([]netip.Prefix, len(texts))
	for i, text := range texts {
		all[i] = netip.MustParsePrefix(text)
	}
	return all
}

// IsPublic says whether address is one of the public internet. An address of this computer, of the
// home network or of a kind that the engine does not know is none.
func IsPublic(address netip.Addr) bool {
	if address.Zone() != "" {
		return false
	}
	address = address.Unmap()
	if translated.Contains(address) {
		bytes := address.As16()
		address = netip.AddrFrom4([4]byte(bytes[12:]))
	}
	if !address.Is4() && !globalUnicast.Contains(address) {
		return false
	}
	return address.IsValid() && !slices.ContainsFunc(notPublic, func(block netip.Prefix) bool { return block.Contains(address) })
}
