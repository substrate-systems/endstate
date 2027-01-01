// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"regexp"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

var (
	nixToolFn = appicon.IsNixTool

	// What stands behind the kind in a name: a version, an architecture, a year, or a note in brackets.
	behindKind = regexp.MustCompile(`(?i)(\s+(-|v?\d[\w.+-]*|x64|x86|arm64|amd64|\d+-bit|\([^)]*\)))+$`)
	// "Driver" alone says too little, because games have such names too.
	// nosemgrep: ep-word-search-go -- the last words of a product name, for which Windows has no field; a miss stays an app
	toolName = regexp.MustCompile(`(?i)(\S\s+(redistributable|runtime( libraries| components)?|sdk|software development kit)|\b(audio|bluetooth|chipset|display|ethernet|graphics|network|printer|touchpad|usb|video|wi-?fi|wireless|wlan) drivers?)$`)
	// Chocolatey gives these endings to packages that serve other packages, and KB to updates of Windows.
	servesPackages = regexp.MustCompile(`(?i)(\.(extension|template|hook)|^kb\d+)$`)
)

// kindOf says whether a package is a tool and no app that a person opens. It follows the rules of the package
// managers and what the package calls itself. Without a certain answer, it is an app.
func kindOf(source, ref, name string, storePaths []string) string {
	tool := toolName.MatchString(behindKind.ReplaceAllString(strings.TrimSpace(name), ""))
	switch source {
	case "winget":
		tool = tool || snapshot.IsRuntimePackage(ref)
	case "chocolatey":
		tool = tool || servesPackages.MatchString(ref)
	case "brew": // Homebrew has apps as casks, whatever their names say, and formulae are for the terminal
		tool = !isCaskRef(ref) && (tool || ref != "")
	case nixDriver:
		tool = tool || nixToolFn(storePaths)
	}
	if tool {
		return modules.KindTool
	}
	return ""
}

func kindOfApp(app capturedApp) string {
	return kindOf(app.SeenSource, leftOutEntry(app).Ref, app.Name, app.storePaths)
}

// kindOfSaved is the kind of an app of a save: of its package for this system, else of its only package.
func kindOfSaved(app manifest.App) string {
	goos := hostOSFn()
	if app.Refs[goos] == "" && len(app.Refs) == 1 {
		for only := range app.Refs {
			goos = only
		}
	}
	source := strings.ToLower(app.Driver)
	if source == "" {
		source = map[string]string{"windows": "winget", "linux": nixDriver, "darwin": nixDriver}[goos]
		if goos == "darwin" && isCaskRef(app.Refs[goos]) { // a setup gives it to Homebrew too
			source = "brew"
		}
	}
	return kindOf(source, app.Refs[goos], app.DisplayName, nil)
}
