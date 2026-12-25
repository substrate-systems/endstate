// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package distro

import "strings"

// dependencySections lists, per manager, the package sections that hold code
// other programs link against or load: libraries, their development files,
// fonts and debug symbols. Debian Policy 2.4 fixes the section names, so this
// is a closed set and not a guess at a package's meaning. A section outside it
// (a language section, a catch-all such as "misc") holds real tools too, so it
// never counts. Only apt records a section today.
var dependencySections = map[Manager]map[string]bool{
	APT: {"libs": true, "oldlibs": true, "libdevel": true, "fonts": true, "debug": true},
}

// NormalizeSection returns a package section without the archive area that
// Debian and Ubuntu prefix to it outside "main" ("universe/libs" is "libs").
func NormalizeSection(section string) string {
	section = strings.TrimSpace(section)
	if i := strings.LastIndex(section, "/"); i >= 0 {
		section = section[i+1:]
	}
	return section
}

// IsDependencySection reports whether a package filed under section exists to
// be depended on by other packages, as the manager's section list defines it.
func IsDependencySection(m Manager, section string) bool {
	return dependencySections[m][NormalizeSection(section)]
}
