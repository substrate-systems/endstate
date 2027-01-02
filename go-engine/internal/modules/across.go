// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path"
	"slices"
	"strings"
)

// DiagnosticInvalidAcross marks a settings file that names its place on another system
// where the engine cannot take it there.
const DiagnosticInvalidAcross = "invalid_across"

// Crossing is a settings file or folder that has a place on Windows and on another system.
// A save of one of them brings it to the other.
type Crossing struct {
	// Name is the name of the file in the folder that a save keeps for the module.
	Name string
	// Restore is the module's own entry for the file, with its place on Windows.
	Restore RestoreDef
	// File is the capture entry that names the place.
	File CaptureFile
	// Place is the place in the copy of the app that the module installs there.
	Place string
}

// Crossings gives the files that the module brings to goos, in the order of its capture.
func (m *Module) Crossings(goos string) []Crossing {
	if m == nil || m.Capture == nil {
		return nil
	}
	var out []Crossing
	for _, file := range m.Capture.Files {
		place := file.Across[goos]
		if place == "" {
			continue
		}
		if restores := restoresOf(m.Restore, savedName(file.Dest)); len(restores) == 1 {
			out = append(out, Crossing{Name: savedName(file.Dest), Restore: restores[0], File: file, Place: place})
		}
	}
	return out
}

// On gives the entry that writes the file on goos, one of the two systems that it crosses.
func (c Crossing) On(goos string) RestoreDef {
	entry := c.Restore
	if goos != PlatformWindows {
		entry.Target = c.File.Across[goos]
	}
	return entry
}

// CrossingsBetween gives the files whose place on the system to the catalogue decides for a save
// from the system from: those that have a place on both. From one system to the same one these are
// its own places. Between two computers with Windows a file has one place, so there are none.
func (m *Module) CrossingsBetween(from, to string) []Crossing {
	switch {
	case from == PlatformWindows && to == PlatformWindows:
		return nil
	case to == PlatformWindows:
		return m.Crossings(from)
	}
	return slices.DeleteFunc(m.Crossings(to), func(c Crossing) bool { return from != PlatformWindows && c.File.Across[from] == "" })
}

// SeveralOnWindows reports that the file of c, one place on the system from, has more than one place on
// Windows. The app can use any of them there, so nobody knows where the file belongs.
func (m *Module) SeveralOnWindows(c Crossing, from string) bool {
	place, there := TargetText(from, c.On(from)), TargetText(PlatformWindows, c.On(PlatformWindows))
	return slices.ContainsFunc(m.Crossings(from), func(other Crossing) bool {
		return TargetText(from, other.On(from)) == place && TargetText(PlatformWindows, other.On(PlatformWindows)) != there
	})
}

// InCrossing reports whether the preference id lies in the file or folder of c, and gives its
// file by the path in the folder, "" for the file itself. That file then brings it. The path is
// the same on both systems (see preferenceElsewhere).
func (m *Module) InCrossing(c Crossing, id string) (string, bool) {
	file := m.PortableSettings[id].Targets[PlatformWindows].File
	inside, lies := placeBelow(TargetPlace(c.File.Source), "~/"+file)
	return inside, file != "" && lies
}

// savedName gives the name that a file or folder gets in a save. A capture keeps only the
// last name, of the capture entry and of the restore entry.
func savedName(declared string) string {
	return path.Base(strings.ReplaceAll(declared, `\`, "/"))
}

// restoresOf gives the entries that restore the saved file name.
func restoresOf(restores []RestoreDef, name string) (found []RestoreDef) {
	for _, restore := range restores {
		if !windowsOnlyRestoreTypes[restore.Type] && restore.Source != "" && savedName(restore.Source) == name {
			found = append(found, restore)
		}
	}
	return found
}

// validateAcross refuses a place on another system that the engine cannot trust.
func validateAcross(mod *Module, filePath string) error {
	refuse := func(format string, args ...any) error {
		return validationError(mod, filePath, DiagnosticInvalidAcross, format, args...)
	}
	for _, capture := range mod.captures() {
		if slices.ContainsFunc(capture.RegistryKeys, func(k CaptureRegistryKey) bool { return k.Across != nil }) ||
			slices.ContainsFunc(capture.RegistryValues, func(v CaptureRegistryValue) bool { return v.Across != nil }) {
			return refuse("across: a registry setting has no place on another system")
		}
		own := capture == mod.Capture && mod.EffectiveSchemaVersion() == 1
		if !own && slices.ContainsFunc(capture.Files, func(f CaptureFile) bool { return f.Across != nil }) {
			return refuse("across belongs in capture.files of a version 1 module")
		}
	}
	if mod.Capture == nil {
		return nil
	}
	for _, file := range mod.Capture.Files {
		if file.Across == nil {
			continue
		}
		place, name := file.Across[PlatformLinux], savedName(file.Dest)
		if platform := mod.Platforms[PlatformLinux]; platform.Install == nil {
			return refuse("%s: across needs the install of the app for linux (platforms.linux.install), because it is the app that reads the place", file.Dest)
		}
		if len(file.Across) != 1 || !mod.namesPlace(place) {
			return refuse("%s: across needs a place for linux that the app of this module reads: below ~, ${xdg.config} or ${xdg.data}, and for a Flatpak below config, data or a dot folder of ~/.var/app/<app>", file.Dest)
		}
		if len(restoresOf(mod.Restore, name)) != 1 {
			return refuse("%s: across needs exactly one restore entry for the file", file.Dest)
		}
		if len(restoresOf(mod.Platforms[PlatformLinux].Restore, name)) > 0 {
			return refuse("%s: platforms.linux.restore names a place for this file too", file.Dest)
		}
		if mod.holdsLogin(file.Source) {
			return refuse("%s: secrets.files names this file", file.Dest)
		}
		if id := mod.preferenceElsewhere(file.Source, place); id != "" {
			return refuse("%s: the preference %s does not have the same two places", file.Dest, id)
		}
		if mod.PortableSettingsRequireAppClosed && !(processNames(mod.ProcessNames(PlatformWindows)) && processNames(mod.ProcessNames(PlatformLinux))) {
			return refuse("%s: portableSettingsRequireAppClosed needs the process name of each system in matches.exe", file.Dest)
		}
	}
	return nil
}

// captures gives every capture that the module declares, its own first.
func (m *Module) captures() (all []*CaptureDef) {
	add := func(capture *CaptureDef) {
		if capture != nil {
			all = append(all, capture)
		}
	}
	addSets := func(config *ConfigDef) {
		if config == nil {
			return
		}
		for _, set := range config.Sets {
			for _, generation := range set.Generations {
				add(generation.Capture)
			}
		}
	}
	add(m.Capture)
	addSets(m.Config)
	for _, platform := range m.Platforms {
		add(platform.Capture)
		addSets(platform.Config)
	}
	return all
}

// namesPlace reports a place on Linux that the copy of the app that the module installs can
// read. A Flatpak has its own XDG folders, so it takes no ${xdg...}, and only below config,
// data and a dot folder is it known what another copy reads.
func (m *Module) namesPlace(place string) bool {
	root, rest, _ := strings.Cut(place, "/")
	if rest == "" || rest == ".." || path.Clean(rest) != rest || strings.HasPrefix(rest, "../") || strings.HasPrefix(rest, "/") || strings.ContainsAny(place, "\\%*?[\x00") || strings.Contains(rest, "$") {
		return false
	}
	install := m.Platforms[PlatformLinux].Install
	flatpak := install != nil && install.Driver == "flatpak"
	if root == "${xdg.config}" || root == "${xdg.data}" {
		return !flatpak
	}
	if root != "~" || rest == "." {
		return false
	}
	inside, sandbox := strings.CutPrefix(rest, ".var/")
	if !sandbox {
		return rest != ".var"
	}
	if !flatpak {
		return false
	}
	inside, own := strings.CutPrefix(inside, "app/"+install.Ref+"/")
	folder, below, _ := strings.Cut(inside, "/")
	return own && (strings.HasPrefix(folder, ".") || (folder == "config" || folder == "data") && below != "")
}

// holdsLogin reports whether secrets.files names the place, or a folder that holds it.
func (m *Module) holdsLogin(place string) bool {
	if m.Secrets == nil {
		return false
	}
	place = strings.ToLower(TargetPlace(place))
	return slices.ContainsFunc(m.Secrets.Files, func(secret string) bool {
		secret = strings.ToLower(TargetPlace(secret))
		for at := place; at != "." && at != "/"; at = path.Dir(at) {
			if matched, _ := path.Match(secret, at); matched || at == secret {
				return true
			}
		}
		return false
	})
}

// preferenceElsewhere gives a preference that is in the file on one of the two systems and
// not at the same place of it on the other. The file and the preference would then go to
// two files.
func (m *Module) preferenceElsewhere(source, place string) string {
	on := func(root, file string) (string, bool) {
		if file == "" {
			return "", false
		}
		if !strings.HasPrefix(file, "${") && !strings.HasPrefix(file, "~/") {
			file = "~/" + file
		}
		return placeBelow(root, file)
	}
	for id, def := range m.PortableSettings {
		here, inSource := on(TargetPlace(source), def.Targets[PlatformWindows].File)
		// This target follows XDG_CONFIG_HOME, and one with "~/.config/" is another place.
		linux := def.Targets[PlatformLinux].File
		if rest, follows := strings.CutPrefix(linux, ".config/"); follows {
			linux = "${xdg.config}/" + rest
		}
		there, inPlace := on(place, linux)
		if inSource != inPlace || here != there {
			return id
		}
	}
	return ""
}
