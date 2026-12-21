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

// Sections reports the section the host files each of names under. Only apt
// records one; any other manager returns no sections and no error, which a
// caller reads as "unknown", never as an empty section.
func (h *Host) Sections(m Manager, names []string) (map[string]string, error) {
	if m != APT || len(names) == 0 {
		return nil, nil
	}
	stdout, err := h.run(true, "dpkg-query", append([]string{"-W", "-f", "${binary:Package}\t${Section}\n", "--"}, names...)...)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range lines(stdout) {
		name, section, found := strings.Cut(line, "\t")
		if section = NormalizeSection(section); found && section != "" {
			out[strings.TrimSpace(name)] = section
		}
	}
	return out, nil
}
