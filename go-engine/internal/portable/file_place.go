// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// FilePlace gives the place that app, a copy of the app of m, reads a whole file from that m
// declares at declared on platform. It follows the rule for a preference (place), so a file and
// a preference come from the same copy. It has no answer for a copy whose files Endstate does
// not know.
func FilePlace(m *modules.Module, app manifest.App, platform, declared string) (string, bool) {
	// A preference names a file without "~/", unless the file stays below the home folder.
	file := declared
	if rest, found := strings.CutPrefix(declared, xdgConfig); found {
		file = ".config/" + rest
	} else if rest, found := strings.CutPrefix(declared, "~/"); found && !strings.HasPrefix(rest, ".config/") {
		file = rest
	}
	found, ok := place(m, app, platform, modules.SettingTarget{File: file})
	if !ok {
		return "", false
	}
	if file = found.target.File; !strings.HasPrefix(file, "${") {
		file = "~/" + strings.TrimPrefix(file, "~/")
	}
	return file, true
}

// IsFlatpak reports that the installed copy of app is its Flatpak.
func IsFlatpak(app manifest.App) bool { return isFlatpak(app) }
