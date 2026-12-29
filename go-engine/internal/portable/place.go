// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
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

// xdgConfig and xdgData start a path in the person's configuration directory and data
// directory.
const (
	xdgConfig = "${xdg.config}/"
	xdgData   = "${xdg.data}/"
)

// placement is where one copy of an app keeps one target.
type placement struct {
	target modules.SettingTarget
	older  modules.OlderSettingsFile
	own    string // what the app makes of older: target's file or a folder that holds it
	since  string // the first version of the app that reads the file
	module *modules.Module
	nix    bool // the file of the app's Nix package
	// personal is a file outside of a Flatpak on Linux.
	personal bool
}

// placements lists where the copies of an app keep target: as the module
// declares it, and for a file inside a Flatpak's own folder also in the person's.
func placements(m *modules.Module, platform string, target modules.SettingTarget) []placement {
	declared := placement{target: target, since: m.PortableSettingsSince, module: m}
	declared.own, declared.older = m.OlderSettings(target.File)
	if target.Format == "xdg-default" {
		declared.target.File = xdgConfig + "mimeapps.list"
	}
	if platform != modules.PlatformLinux {
		return []placement{declared}
	}
	if file, fixed := target.FixedBelowHome(); fixed {
		declared.target.File, declared.personal = file, true
		declared.own = strings.TrimPrefix(declared.own, "~/")
		return []placement{declared}
	}
	file, inFlatpak, ok := personalFile(target.File)
	if !ok {
		return []placement{declared}
	}
	personal := declared
	personal.target.File, personal.personal = file, true
	for _, place := range []*string{&personal.own, &personal.older.File, &personal.older.Former} {
		if outside, _, ok := personalFile(*place); ok {
			*place = outside
		}
	}
	if inFlatpak {
		return []placement{declared, personal}
	}
	return []placement{personal}
}

// personalFile gives a declared Linux file its path outside of a Flatpak, and says
// whether the module declared it inside a Flatpak's folder. Flatpak gives an app its own
// config and data as XDG_CONFIG_HOME and XDG_DATA_HOME, and a persisted dot folder in
// place of the one in HOME. So the path below them is the same for every copy.
func personalFile(file string) (path string, inFlatpak, ok bool) {
	if rest, found := strings.CutPrefix(file, ".config/"); found {
		return xdgConfig + rest, false, true
	}
	if _, inside, found := strings.Cut(strings.TrimPrefix(file, ".var/app/"), "/"); found && strings.HasPrefix(file, ".var/app/") {
		if rest, found := strings.CutPrefix(inside, "config/"); found {
			return xdgConfig + rest, true, true
		}
		if rest, found := strings.CutPrefix(inside, "data/"); found {
			return xdgData + rest, true, true
		}
		if strings.HasPrefix(inside, ".") {
			return inside, true, true
		}
	}
	return "", false, false
}

// PersonalPath gives the file that a copy of an app reads outside of a Flatpak in
// place of file or folder, a path below HOME inside a Flatpak's own folder.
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

// Packaged reports whether app is a package that the module names.
func Packaged(m *modules.Module, app manifest.App, platform string) bool {
	ref := modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
	return ref != "" && slices.Contains(m.SourceIdentities(), ref)
}

// ListedAs reports an app without a package whose name in the system's list of
// installed software is one that the module expects. A name is no proof: another
// program's can start with the same words. app.AnotherMaker says that it is one.
func ListedAs(m *modules.Module, app manifest.App, platform string) bool {
	return app.Refs[platform] == "" && !app.AnotherMaker && m.ListedAs(app.DisplayName)
}

// place is the one rule for which file a preference of app is read from and
// written to. It has no answer for a copy of the app that the module does not
// name, because that can be another program with other files. On Windows an installed app
// or another package also counts when it fits as an owner: it came from its maker's site, from
// another source or as a channel, and it keeps its settings where the package does.
func place(m *modules.Module, app manifest.App, platform string, target modules.SettingTarget) (placement, bool) {
	if platform == modules.PlatformWindows && (app.Installed || app.Refs[platform] != "") && m.Fits(app) {
		return placements(m, platform, target)[0], true
	}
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
// it. The engine's one XDG resolver finds the directory, so an absolute
// XDG_CONFIG_HOME outside HOME works and a relative one is ignored, as
// the XDG Base Directory specification requires.
func locate(home, file string) (base, name string, err error) {
	root, rest, personal := strings.Cut(file, "/")
	if !personal || !strings.HasPrefix(root, "${") {
		return home, file, nil
	}
	root, err = config.ResolveEnginePath(root, xdgEnvironment(home))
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

// inXDG reports a file in the person's configuration or data directory, which the
// environment can move.
func inXDG(file string) bool {
	return strings.HasPrefix(file, xdgConfig) || strings.HasPrefix(file, xdgData)
}

// bindingFor identifies the file and key that a change was made to. A record
// keeps it, so that an undo writes only where the apply did.
func bindingFor(home string, target modules.SettingTarget) string {
	if inXDG(target.File) {
		base, name, _ := locate(home, target.File)
		target.File = filepath.Join(base, filepath.FromSlash(name))
	}
	return binding(target)
}

// waits reports that the app has yet to move its older settings file into p's
// file. A new file there would hide the person's settings from the app, or keep
// it from starting.
func (p placement) waits(home string) (bool, error) {
	if p.older.File == "" || present(home, p.own) {
		return false, nil
	}
	if !present(home, p.older.File) {
		return p.older.Former != "" && present(home, p.older.Former), nil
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

// OlderFileWaits reports that a copy of m's app on Linux, its Flatpak or another one, still
// has to take over an older settings file. An older file that cannot be read counts too.
func OlderFileWaits(home string, m *modules.Module, flatpak bool) bool {
	for _, def := range m.PortableSettings {
		target, ok := def.Targets[modules.PlatformLinux]
		if !ok {
			continue
		}
		copies := placements(m, modules.PlatformLinux, target)
		at := copies[len(copies)-1]
		if flatpak {
			at = copies[0]
		}
		if waits, err := at.waits(home); waits || err != nil {
			return true
		}
	}
	return false
}

// needsStart reports that p's app has to make p's file itself. A run with the
// real app has shown that LibreOffice and Krita take a file that Endstate made only
// for a distribution's package. A Nix package has the same file and no such run.
func (p placement) needsStart() bool {
	return p.target.AppMakesFile() && (p.nix || !p.personal)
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
