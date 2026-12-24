//go:build windows

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"errors"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type fixtureKey struct {
	children map[string]*fixtureKey
	strings  map[string]string
	integers map[string]uint64
	// denied are the names below it that Windows refuses to open. listErr refuses the list of names.
	denied  map[string]bool
	listErr error
}

func (key *fixtureKey) ReadSubKeyNames(int) ([]string, error) {
	if key.listErr != nil {
		return nil, key.listErr
	}
	names := make([]string, 0, len(key.children))
	for name := range key.children {
		names = append(names, name)
	}
	return names, nil
}
func (key *fixtureKey) OpenKey(path string) (registryValueKey, error) {
	if key.denied[path] {
		return nil, windows.ERROR_ACCESS_DENIED
	}
	child, ok := key.children[path]
	if !ok || child == nil { // a nil child went after the list of names
		return nil, registry.ErrNotExist
	}
	return child, nil
}
func (key *fixtureKey) GetStringValue(name string) (string, uint32, error) {
	value, ok := key.strings[name]
	if !ok {
		return "", 0, errors.New("missing fixture value")
	}
	return value, 0, nil
}
func (key *fixtureKey) GetIntegerValue(name string) (uint64, uint32, error) {
	value, ok := key.integers[name]
	if !ok {
		return 0, 0, errors.New("missing fixture value")
	}
	return value, 0, nil
}
func (*fixtureKey) Close() error { return nil }

func TestReadHivesIncludesWowAndCurrentUserEntries(t *testing.T) {
	visible := func(name string) *fixtureKey {
		return &fixtureKey{strings: map[string]string{"DisplayName": name, "DisplayVersion": "1.0", "Publisher": "Endstate", "InstallLocation": `C:\Apps`, "DisplayIcon": `"C:\Apps\app.exe",0`}}
	}
	list := readHives([]hive{
		{root: &fixtureKey{children: map[string]*fixtureKey{"uninstall": {children: map[string]*fixtureKey{"Machine": visible("Machine App")}}}}, path: "uninstall"},
		{root: &fixtureKey{children: map[string]*fixtureKey{"wow": {children: map[string]*fixtureKey{"Wow": visible("WOW App")}}}}, path: "wow"},
		{root: &fixtureKey{children: map[string]*fixtureKey{"uninstall": {children: map[string]*fixtureKey{"User": visible("User App"), "Hidden": {strings: map[string]string{"DisplayName": "Hidden"}, integers: map[string]uint64{"SystemComponent": 1}}}}}}, path: "uninstall"},
	})
	entries := list.Entries
	if list.Err != nil || len(list.Closed) > 0 || len(entries) != 3 {
		t.Fatalf("list = %#v, want machine, WOW, and current-user entries", list)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		seen[entry.Key] = true
		if entry.DisplayIcon != `"C:\Apps\app.exe",0` {
			t.Errorf("icon of %s = %q", entry.Key, entry.DisplayIcon)
		}
	}
	for _, name := range []string{"Machine", "Wow", "User"} {
		if !seen[name] {
			t.Errorf("missing %s entry in %#v", name, entries)
		}
	}
}

// A computer lacks a part of the list without any app in it, and an app can go while the list is read. A
// part that Windows does not open can hold apps, so nobody may say that they are gone.
func TestReadHivesSaysWhichPartItCouldNotRead(t *testing.T) {
	app := &fixtureKey{strings: map[string]string{"DisplayName": "Example Notes"}}
	list := func(change func(*fixtureKey)) []hive {
		uninstall := &fixtureKey{children: map[string]*fixtureKey{"Notes": app}}
		root := &fixtureKey{children: map[string]*fixtureKey{"uninstall": uninstall}}
		if change != nil {
			change(uninstall)
		}
		return []hive{{root: root, path: "uninstall"}, {root: root, path: "no such part"}}
	}
	for name, tc := range map[string]struct {
		hives  []hive
		whole  bool
		closed []string
	}{
		"a part that is not there": {list(nil), true, nil},
		"an app that just went":    {list(func(key *fixtureKey) { key.children["Gone"] = nil }), true, nil},
		"an app that is closed":    {list(func(key *fixtureKey) { key.children["Closed"], key.denied = nil, map[string]bool{"Closed": true} }), true, []string{"Closed"}},
		"a closed part":            {append(list(nil), hive{root: &fixtureKey{denied: map[string]bool{"wow": true}}, path: "wow"}), false, nil},
		"a part without its names": {append(list(nil), hive{root: &fixtureKey{children: map[string]*fixtureKey{"wow": {listErr: windows.ERROR_ACCESS_DENIED}}}, path: "wow"}), false, nil},
	} {
		if got := readHives(tc.hives); len(got.Entries) != 1 || (got.Err == nil) != tc.whole || !slices.Equal(got.Closed, tc.closed) {
			t.Errorf("%s: %+v; want the readable entry, whole %v, and %q closed", name, got, tc.whole, tc.closed)
		}
	}
}

func TestArchitectureForGOARCH(t *testing.T) {
	for _, test := range []struct{ goarch, want string }{
		{"386", "X86"}, {"amd64", "X64"}, {"arm64", "ARM64"}, {"mips", "X64"},
	} {
		if got := architectureForGOARCH(test.goarch); got != test.want {
			t.Errorf("architectureForGOARCH(%q) = %q, want %q", test.goarch, got, test.want)
		}
	}
}
