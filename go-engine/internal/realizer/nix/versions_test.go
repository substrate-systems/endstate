// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// TestStorePathVersion covers the realistic store-path shapes emitted by
// `nix profile list --json`. The parser is pure (no I/O) and best-effort:
// an unparseable path must return "" and never panic or error.

// Simple case: single store path, version immediately after hash+name.
func TestStorePathVersion_Simple(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/2rwsbbpn5p76jf35rv7cb9qlhpxnp83p-ripgrep-14.1.0",
	})
	if got != "14.1.0" {
		t.Errorf("simple: got %q, want 14.1.0", got)
	}
}

// Output suffix -bin: version is before the known suffix.
func TestStorePathVersion_BinSuffix(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-ripgrep-14.1.0-bin",
	})
	if got != "14.1.0" {
		t.Errorf("bin suffix: got %q, want 14.1.0", got)
	}
}

// Output suffix -man: version is before the known suffix.
func TestStorePathVersion_ManSuffix(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-ripgrep-14.1.0-man",
	})
	if got != "14.1.0" {
		t.Errorf("man suffix: got %q, want 14.1.0", got)
	}
}

// Output suffix -dev.
func TestStorePathVersion_DevSuffix(t *testing.T) {
	got := StorePathVersion("openssl", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-openssl-3.3.1-dev",
	})
	if got != "3.3.1" {
		t.Errorf("dev suffix: got %q, want 3.3.1", got)
	}
}

// Output suffix -doc.
func TestStorePathVersion_DocSuffix(t *testing.T) {
	got := StorePathVersion("openssl", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-openssl-3.3.1-doc",
	})
	if got != "3.3.1" {
		t.Errorf("doc suffix: got %q, want 3.3.1", got)
	}
}

// Multi-segment version with a non-output trailing segment (like git's windows cross-version).
func TestStorePathVersion_MultiSegment(t *testing.T) {
	// git has versions like "2.43.0" — just confirm parsing works on a longer version.
	got := StorePathVersion("git", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-git-2.43.0",
	})
	if got != "2.43.0" {
		t.Errorf("multi-segment: got %q, want 2.43.0", got)
	}
}

// Date-based version: tokens are numeric, all treated as version parts.
func TestStorePathVersion_DateVersion(t *testing.T) {
	got := StorePathVersion("some-package", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-some-package-2025-04-01",
	})
	if got != "2025-04-01" {
		t.Errorf("date version: got %q, want 2025-04-01", got)
	}
}

// Multi-path: prefers the exact-name path (no output suffix) over a -bin path.
func TestStorePathVersion_MultiPath_PrefersExactName(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-ripgrep-14.1.0-bin",
		"/nix/store/2rwsbbpn5p76jf35rv7cb9qlhpxnp83p-ripgrep-14.1.0",
	})
	if got != "14.1.0" {
		t.Errorf("multi-path prefer base: got %q, want 14.1.0", got)
	}
}

// Multi-path: when only a suffixed path exists, still extracts the version.
func TestStorePathVersion_MultiPath_OnlySuffixed(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-ripgrep-14.1.0-bin",
		"/nix/store/def1234567890abcdef1234567890abc-ripgrep-14.1.0-man",
	})
	if got != "14.1.0" {
		t.Errorf("multi-path only suffixed: got %q, want 14.1.0", got)
	}
}

// Name mismatch: no path contains the element name — fallback to first parseable.
func TestStorePathVersion_NameMismatch_Fallback(t *testing.T) {
	// Element name "foo" but store path has "bar-1.2.3"; should fall back.
	got := StorePathVersion("foo", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-bar-1.2.3",
	})
	// Fallback: strip hash, then find first version-like token after the first dash.
	// Since name "foo" is not a prefix, the fallback path is taken.
	// The parser should return "" since it can't strip the "foo-" prefix from "bar-1.2.3".
	if got != "" {
		t.Errorf("name mismatch: got %q, want empty (no match)", got)
	}
}

// Unparseable: hash is not 32 hex chars.
func TestStorePathVersion_InvalidHash_ReturnsEmpty(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{
		"/nix/store/tooshort-ripgrep-14.1.0",
	})
	if got != "" {
		t.Errorf("invalid hash: got %q, want empty", got)
	}
}

// Empty store paths → empty version, no panic.
func TestStorePathVersion_EmptyPaths_ReturnsEmpty(t *testing.T) {
	got := StorePathVersion("ripgrep", []string{})
	if got != "" {
		t.Errorf("empty paths: got %q, want empty", got)
	}
}

// Nil store paths → empty version, no panic.
func TestStorePathVersion_NilPaths_ReturnsEmpty(t *testing.T) {
	got := StorePathVersion("ripgrep", nil)
	if got != "" {
		t.Errorf("nil paths: got %q, want empty", got)
	}
}

// Empty name → fallback parsing (name prefix can't match); should not panic.
func TestStorePathVersion_EmptyName_ReturnsEmpty(t *testing.T) {
	got := StorePathVersion("", []string{
		"/nix/store/2rwsbbpn5p76jf35rv7cb9qlhpxnp83p-ripgrep-14.1.0",
	})
	// Empty name means we can't strip a name prefix; returns "".
	if got != "" {
		t.Errorf("empty name: got %q, want empty", got)
	}
}

// jq: single version with no suffix.
func TestStorePathVersion_Jq(t *testing.T) {
	got := StorePathVersion("jq", []string{
		"/nix/store/def1234567890abcdef1234567890abc-jq-1.8.1",
	})
	if got != "1.8.1" {
		t.Errorf("jq: got %q, want 1.8.1", got)
	}
}

// A version with a -lib suffix (common for libraries).
func TestStorePathVersion_LibSuffix(t *testing.T) {
	got := StorePathVersion("openssl", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-openssl-3.3.1-lib",
	})
	if got != "3.3.1" {
		t.Errorf("lib suffix: got %q, want 3.3.1", got)
	}
}

// Package with a hyphenated name: "fd-find" should still work.
func TestStorePathVersion_HyphenatedName(t *testing.T) {
	got := StorePathVersion("fd-find", []string{
		"/nix/store/abc1234567890abcdef1234567890abc-fd-find-10.2.0",
	})
	if got != "10.2.0" {
		t.Errorf("hyphenated name: got %q, want 10.2.0", got)
	}
}

const testStoreHash = "/nix/store/abc1234567890abcdef1234567890abc-"

// The Endstate profile names its elements p0, p1 and so on, so the package name
// comes from the store path or from the attribute that was requested.
func TestElementPackage(t *testing.T) {
	owned := func(ref string, paths ...string) realizer.Element {
		element := realizer.Element{ID: "app", Name: "p0", AttrPath: "packages.x86_64-linux.p0", Resolution: &realizer.InputResolution{ExpandedRef: ref}}
		for _, path := range paths {
			element.StorePaths = append(element.StorePaths, testStoreHash+path)
		}
		return element
	}
	unbound := func(paths ...string) realizer.Element {
		element := owned("", paths...)
		element.ID, element.Resolution = "", nil
		return element
	}
	for name, test := range map[string]struct {
		element               realizer.Element
		wantName, wantVersion string
	}{
		"attribute names the package":    {owned("nixpkgs#ripgrep", "ripgrep-14.1.1"), "ripgrep", "14.1.1"},
		"selected output":                {owned("nixpkgs#ripgrep^out", "ripgrep-14.1.1"), "ripgrep", "14.1.1"},
		"full attribute path":            {owned("nixpkgs#legacyPackages.x86_64-linux.jq", "jq-1.8.1-bin", "jq-1.8.1-man"), "jq", "1.8.1"},
		"attribute differs from name":    {owned("nixpkgs#nodejs_22", "nodejs-22.4.1"), "nodejs", "22.4.1"},
		"name with a dash":               {owned("nixpkgs#chrome", "google-chrome-142.0.1"), "google-chrome", "142.0.1"},
		"name with a digit":              {owned("nixpkgs#sevenzip", "7zz-24.08"), "7zz", "24.08"},
		"date version":                   {owned("nixpkgs#tool", "some-package-2025-04-01"), "some-package", "2025-04-01"},
		"version and date":               {owned("nixpkgs#tool", "tool-0.3-unstable-2025-04-01"), "tool", "0.3-unstable-2025-04-01"},
		"named package, release label":   {owned("nixpkgs#tool", "tool-1.0-rc1"), "tool", "1.0-rc1"},
		"named package, second number":   {owned("nixpkgs#tool", "tool-1.0-2"), "tool", "1.0-2"},
		"no recorded resolution":         {unbound("ripgrep-14.1.1"), "ripgrep", "14.1.1"},
		"unknown name, two numbers":      {unbound("font-7x13-1.0"), "", ""},
		"unknown name, release label":    {unbound("tool-1.0-rc1"), "", ""},
		"unknown word after the version": {owned("nixpkgs#python3", "python3-3.12.1-env"), "", ""},
		"name continues after attribute": {owned("nixpkgs#go", "go-tools-2025.1"), "go-tools", "2025.1"},
		"date of an unstable name":       {unbound("tool-unstable-2025-04-01"), "", ""},
		"no version":                     {owned("nixpkgs#hello", "hello"), "", ""},
		"outputs disagree":               {owned("nixpkgs#tool", "tool-1.0", "other-2.0"), "", ""},
		"no store path":                  {owned("nixpkgs#ripgrep"), "", ""},
		"not a store path":               {realizer.Element{Name: "p0", StorePaths: []string{"/nix/store/short-ripgrep-14.1.1"}}, "", ""},
		"legacy element name":            {realizer.Element{Name: "ripgrep", StorePaths: []string{testStoreHash + "ripgrep-14.1.1"}}, "ripgrep", "14.1.1"},
	} {
		t.Run(name, func(t *testing.T) {
			gotName, gotVersion := ElementPackage(test.element)
			if gotName != test.wantName || gotVersion != test.wantVersion {
				t.Fatalf("ElementPackage = %q, %q; want %q, %q", gotName, gotVersion, test.wantName, test.wantVersion)
			}
		})
	}
}
