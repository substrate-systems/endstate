// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package packagesource owns the stable source identity used by package
// manifests, drivers, capture, and provisioning history.
package packagesource

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

const (
	Winget  = "winget"
	MSStore = "msstore"
)

var storeIDPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^9[A-Z0-9]{10,}$`),
	regexp.MustCompile(`^XP[A-Z0-9]{10,}$`),
}

func IsStoreID(ref string) bool {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	for _, pattern := range storeIDPatterns {
		if pattern.MatchString(ref) {
			return true
		}
	}
	return false
}

// ResolveWinget returns an explicit valid source unchanged and otherwise
// applies the compatibility Store-ID classifier before defaulting to winget.
func ResolveWinget(ref, explicit string) string {
	if source := strings.ToLower(strings.TrimSpace(explicit)); source != "" {
		return source
	}
	if IsStoreID(ref) {
		return MSStore
	}
	return Winget
}

// plainName is a package name without a path, a URL or a tap.
var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@+_.-]*$`)

// Other names the place that a package comes from when the reference does not prove
// that it is the standard collection of its driver, and is empty when it does. A form
// that it does not know is named in full. The Microsoft Store is a source of its own
// (ResolveWinget), and the engine always passes Flathub to Flatpak.
func Other(driver, ref string) string {
	ref = strings.TrimSpace(ref)
	switch driver {
	case "nix":
		source, _, installable := strings.Cut(ref, "#")
		if !installable && !strings.Contains(ref, ":") && !strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, ".") {
			return "" // the backend looks the name up in its own pin
		}
		if source == "nixpkgs" && installable || releaseinputs.IsReleaseNixpkgs(source) {
			return ""
		}
		if source == "" { // the flake of the working directory
			return ref
		}
		return source
	case "chocolatey":
		if plainName.MatchString(ref) && !hasSuffix(ref, ".config", ".nupkg") {
			return ""
		}
		return ref
	case "brew":
		name := ref
		if kind, rest, found := strings.Cut(ref, ":"); found && strings.EqualFold(kind, "cask") {
			name = strings.TrimSpace(rest)
		}
		parts := strings.Split(name, "/")
		for _, part := range parts {
			if !plainName.MatchString(part) || hasSuffix(part, ".rb", ".json", ".gz") {
				return ref // a file or an address
			}
		}
		switch {
		case len(parts) == 1:
			return ""
		case len(parts) != 3:
			return ref
		}
		if tap := strings.ToLower(parts[0] + "/" + parts[1]); tap == "homebrew/core" || tap == "homebrew/cask" {
			return ""
		}
		return parts[0] + "/" + parts[1]
	}
	return ""
}

// hasSuffix reports a file name that the package manager would read as a file.
func hasSuffix(name string, suffixes ...string) bool {
	name = strings.ToLower(name)
	return slices.ContainsFunc(suffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}
