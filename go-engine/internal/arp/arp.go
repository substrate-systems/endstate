// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package arp reads Windows Add/Remove Programs inventory.
package arp

import "runtime"

// Entry is one visible Add/Remove Programs entry.
type Entry struct {
	LocalIdentifier string
	Key             string
	DisplayName     string
	DisplayVersion  string
	Publisher       string
	InstallLocation string
	DisplayIcon     string
}

// List is the uninstall list from one reading.
type List struct {
	Entries []Entry
	// Closed are the keys of the entries that Windows does not open. Nobody knows what they are.
	Closed []string
	// Err is the first failure of a whole part of the list. A part that is not there has no app.
	Err error
}

// LocalIdentifier is the LocalIdentifier of the entry with this key: of the person, of
// the 32-bit list, or of the list of this computer.
func LocalIdentifier(user, wow64 bool, key string) string {
	switch {
	case user:
		return "ARP\\User\\" + nativeArchitecture() + "\\" + key
	case wow64:
		return "ARP\\Machine\\X86\\" + key
	}
	return "ARP\\Machine\\" + nativeArchitecture() + "\\" + key
}

func nativeArchitecture() string {
	return architectureForGOARCH(runtime.GOARCH)
}

func architectureForGOARCH(goarch string) string {
	switch goarch {
	case "386":
		return "X86"
	case "arm64":
		return "ARM64"
	default:
		return "X64"
	}
}
