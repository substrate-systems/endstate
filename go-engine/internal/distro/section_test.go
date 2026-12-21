// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package distro

import "testing"

// A section decides whether a package is a dependency, so the archive area that
// Ubuntu prefixes to it must never change the answer.
func TestIsDependencySectionIgnoresTheArchiveArea(t *testing.T) {
	for section, want := range map[string]bool{
		"libs": true, "universe/libs": true, "contrib/fonts": true, "libdevel": true,
		"utils": false, "universe/python": false, "devel": false, "": false,
	} {
		if got := IsDependencySection(APT, section); got != want {
			t.Errorf("IsDependencySection(apt, %q) = %v, want %v", section, got, want)
		}
	}
	if IsDependencySection(DNF, "libs") {
		t.Error("only apt records a section, so no other manager treats one as a dependency")
	}
}
