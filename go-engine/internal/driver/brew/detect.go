// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"errors"
	"maps"
	"os/exec"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// ErrBrewNotAvailable is returned when the brew binary cannot be found.
// Callers should surface this as a backend-unavailable condition in the JSON
// envelope rather than treating it as a per-package failure (mirrors winget's
// ErrWingetNotAvailable).
var ErrBrewNotAvailable = errors.New("brew is not installed or not available on PATH")

// Detect reports whether the package identified by ref is currently installed. For a cask and for a package of a tap
// it asks what DetectBatch asks, and an error means that nobody knows.
//
// A formula without a tap has a call of its own, because Homebrew then knows it by an alias too (ASSUMPTION: exit
// 0 == present, non-zero == absent, see brew.go #1):
//
//		brew list <name>
//
//	  - 0        → installed (true, name, nil)
//	  - non-zero → not installed (false, "", nil)
//	  - binary not found → (false, "", ErrBrewNotAvailable)
//
// A cask also counts as installed when the person put its apps on the Mac by hand. A cask with only an installer
// package does not say what its app is called, so nobody sees such an app here.
//
// The display name is simply the bare package name (brew's identifier is the
// human-facing name); we keep this simple rather than parsing `brew info`.
func (b *BrewDriver) Detect(ref string) (bool, string, error) {
	name, isCask := parseRef(ref)
	if isCask || withTap(name) {
		one, err := b.findOne(name, isCask)
		if err = cmp.Or(err, one.err); err != nil || !one.here && !one.byHand {
			return false, "", err
		}
		return true, name, nil
	}

	// brew list writes the package contents to stdout; we only need the exit
	// code, so we discard output but still must not let a missing binary slip
	// past as "not installed".
	err := b.reads("list", name).Run()
	if err == nil {
		return true, name, nil
	}

	// Distinguish "brew not found" from "package not found".
	if errors.Is(err, exec.ErrNotFound) {
		return false, "", ErrBrewNotAvailable
	}

	// Any non-zero exit code from brew means the package is not listed.
	return false, "", nil
}

// DetectBatch checks multiple refs with one look at the formulae and one at the casks, regardless of ref count, and
// with the questions of find about those that are not there. A kind that no ref has is not asked about.
//
// A ref with a tap means only the package of that tap, and homebrew/cask and homebrew/core are the taps of
// Homebrew itself. A ref without a tap means the package of that name from any tap, because an earlier engine saved
// the token alone. A former name means the package of today. When Homebrew did not finish an answer that the ref
// needs, nobody knows whether its package is there, and the result has ErrListIncomplete or ErrNoAnswer.
func (b *BrewDriver) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	results := make(map[string]driver.DetectResult, len(refs))
	for _, casks := range []bool{false, true} {
		names := map[string]string{} // by ref
		for _, ref := range refs {
			if name, isCask := parseRef(ref); isCask == casks {
				names[ref] = name
			}
		}
		if len(names) == 0 {
			continue
		}
		all, err := b.find(casks, slices.Compact(slices.Sorted(maps.Values(names))), false, true)
		if err != nil {
			return nil, err
		}
		for ref, name := range names {
			result := driver.DetectResult{DisplayName: name, Err: all[name].err}
			if all[name].here {
				result.Installed, result.Version = true, all[name].version
			}
			result.Installed = result.Installed || all[name].byHand
			results[ref] = result
		}
	}
	return results, nil
}
