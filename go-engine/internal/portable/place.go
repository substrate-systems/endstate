// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Values of manifest.InstalledCopy.Package for an installed copy whose settings
// Endstate cannot place.
const (
	CopyOther   = "other"   // from a source that Endstate does not manage
	CopyUnknown = "unknown" // the Flatpak apps are not known, so neither is the copy in use
)

// xdgConfig starts a path in the person's configuration directory.
const xdgConfig = "${xdg.config}/"

// placement is where one copy of an app keeps one target.
type placement struct {
	target modules.SettingTarget
	older  modules.OlderSettingsFile
	since  string // the first version of the app that reads the file
	module *modules.Module
	nix    bool // the file of the app's Nix package
}

// placements lists where the copies of an app keep target: as the module
// declares it, and for a file inside a Flatpak's configuration directory also in
// the person's. Flatpak gives an app its own directory as XDG_CONFIG_HOME, so
// the path below it is the same for every copy.
func placements(m *modules.Module, platform string, target modules.SettingTarget) []placement {
	declared := placement{target: target, older: m.PortableSettingsOlderFiles[target.File], since: m.PortableSettingsSince, module: m}
	if target.Format == "xdg-default" {
		declared.target.File = xdgConfig + "mimeapps.list"
	}
	if platform != modules.PlatformLinux {
		return []placement{declared}
	}
	file, inFlatpak, ok := personalFile(target.File)
	if !ok {
		return []placement{declared}
	}
	personal := declared
	personal.target.File = file
	if older, _, ok := personalFile(personal.older.File); ok {
		personal.older.File = older
	}
	if inFlatpak {
		return []placement{declared, personal}
	}
	return []placement{personal}
}

// personalFile gives a declared Linux file its path in the person's
// configuration directory, and says whether the module declared it inside a
// Flatpak's.
func personalFile(file string) (path string, inFlatpak, ok bool) {
	if rest, found := strings.CutPrefix(file, ".config/"); found {
		return xdgConfig + rest, false, true
	}
	if app, found := strings.CutPrefix(file, ".var/app/"); found {
		if _, rest, found := strings.Cut(app, "/config/"); found {
			return xdgConfig + rest, true, true
		}
	}
	return "", false, false
}

// PersonalPath gives the file that a copy of an app reads outside of a Flatpak in
// place of file, a path below HOME inside a Flatpak's configuration directory.
func PersonalPath(home, file string) (string, bool) {
	file, inFlatpak, _ := personalFile(file)
	if !inFlatpak {
		return "", false
	}
	base, name, err := locate(home, file)
	return filepath.Join(base, filepath.FromSlash(name)), err == nil
}

// InFlatpak reports whether m names files on platform that only a Flatpak reads,
// so that its preferences depend on which copy of the app is installed.
func InFlatpak(m *modules.Module, platform string) bool {
	if m == nil || platform != modules.PlatformLinux {
		return false
	}
	for _, def := range m.PortableSettings {
		if inFlatpak(def.Targets[platform]) {
			return true
		}
	}
	return false
}

// inFlatpak reports a target that a Flatpak keeps in its own directory.
func inFlatpak(target modules.SettingTarget) bool {
	return strings.HasPrefix(target.File, ".var/app/")
}

// Packaged reports whether app is a package that the module names. Of such an app the
// preferences can be read.
func Packaged(m *modules.Module, app manifest.App, platform string) bool {
	ref := modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
	return ref != "" && slices.Contains(m.SourceIdentities(), ref)
}

// ListedAs reports an app without a package whose name in the system's list of
// installed software is one that the module expects. A name is no proof: another
// program's can start with the same words.
func ListedAs(m *modules.Module, app manifest.App, platform string) bool {
	return app.Refs[platform] == "" && slices.ContainsFunc(m.Matches.UninstallDisplayName, func(pattern string) bool {
		found, err := regexp.MatchString(pattern, app.DisplayName)
		return err == nil && found
	})
}

// place is the one rule for which file a preference of app is read from and
// written to. It has no answer for a copy of the app that the module does not
// name, because that can be another program with other files.
func place(m *modules.Module, app manifest.App, platform string, target modules.SettingTarget) (placement, bool) {
	if !Packaged(m, app, platform) {
		return placement{}, false
	}
	options := placements(m, platform, target)
	copied := app.Copy.Package
	named := copied == "" || slices.Contains(m.SourceIdentities(), copied)
	if platform != modules.PlatformLinux || !inFlatpak(target) {
		// Every copy reads this file, so the copy in use does not have to be known.
		return options[0], named || copied == CopyOther || copied == CopyUnknown
	}
	switch {
	case isFlatpak(app):
		return options[0], true
	case named && len(options) > 1:
		options[1].nix = copied == ""
		return options[1], true
	}
	return placement{}, false
}

// isFlatpak reports that the installed copy of app is its Flatpak.
func isFlatpak(app manifest.App) bool {
	driver, _ := manifest.NormalizeAppDriver(app.Driver)
	return app.Copy.Package == "" && driver == "flatpak"
}

// locate splits a target's file into a directory that exists and a path below
// it. The engine's one XDG resolver finds the configuration directory, so an
// absolute XDG_CONFIG_HOME outside HOME works and a relative one is ignored, as
// the XDG Base Directory specification requires.
func locate(home, file string) (base, name string, err error) {
	rest, personal := strings.CutPrefix(file, xdgConfig)
	if !personal {
		return home, file, nil
	}
	root, err := config.ResolveEnginePath(strings.TrimSuffix(xdgConfig, "/"), xdgEnvironment(home))
	if err != nil {
		return "", "", err
	}
	// Stay relative to HOME when the directory lies inside it, so a missing
	// ~/.config is created on write; an outside one is used as it is.
	if rel, err := filepath.Rel(home, root); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return home, filepath.ToSlash(filepath.Join(rel, filepath.FromSlash(rest))), nil
	}
	return root, rest, nil
}

// bindingFor identifies the file and key that a change was made to. A record
// keeps it, so that an undo writes only where the apply did.
func bindingFor(home string, target modules.SettingTarget) string {
	if strings.HasPrefix(target.File, xdgConfig) {
		base, name, _ := locate(home, target.File)
		target.File = filepath.Join(base, filepath.FromSlash(name))
	}
	return binding(target)
}

// waits reports that the app has yet to move its older settings file into p's
// file. A new file there would hide the person's settings from the app, or keep
// it from starting.
func (p placement) waits(home string) (bool, error) {
	if p.older.File == "" || present(home, p.target.File) || !present(home, p.older.File) {
		return false, nil
	}
	if p.older.Key == "" {
		return true, nil
	}
	data, _, err := readFile(home, p.older.File)
	if err != nil {
		return false, err
	}
	entry, err := configdoc.ReadINIEntry(bytes.TrimPrefix(data, byteOrderMark), p.older.Section, p.older.Key)
	if err != nil {
		return false, fmt.Errorf("cannot parse the older settings file: %w", err)
	}
	// Without a number the app sees version 0 and leaves the file alone.
	version, _ := strconv.ParseInt(strings.TrimSpace(entry.Value), 10, 64)
	return 0 < version && version < p.older.Below, nil
}

// needsStart reports that p's app has to make p's file itself. A run with the
// real app has shown that LibreOffice and Krita take a file that Endstate made only
// for a distribution's package. A Nix package has the same file and no such run.
func (p placement) needsStart() bool {
	return p.target.AppMakesFile() && (p.nix || !strings.HasPrefix(p.target.File, xdgConfig))
}

// readBy reports whether version of the app reads p's file. An unknown version
// counts as a new one: Endstate then installs the app in the same run, or its
// package manager names no version.
func (p placement) readBy(version string) bool {
	version = modules.AppVersion(version)
	if p.since == "" || version == "" {
		return true
	}
	order, err := modules.CompareNumericVersions(version, p.since)
	return err != nil || order >= 0
}

// versionOf is the version of the installed copy that place chose for app.
func versionOf(app manifest.App) string { return cmp.Or(app.Copy.Version, app.InstalledVersion) }
