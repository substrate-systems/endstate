// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path"
	"slices"
	"strings"
)

// SavedOn gives the form in which goos, which is not Windows, saves the files of a version 1
// module and restores them: the files that the module names a place for there, each with its name
// in a save from Windows. A file has the secrets and the excludes of its Windows place. It is nil
// for a module without such a file.
//
// The targets have the spelling that every released engine knows, so a save never has a short
// form such as ${xdg.config}.
func (m *Module) SavedOn(goos string) *Module {
	if m == nil || m.SourceSchemaVersion == 3 || m.EffectiveSchemaVersion() != 1 || goos == PlatformWindows {
		return nil
	}
	if m.Platform != "" {
		if m.Platform == goos {
			return m
		}
		return nil
	}
	crossings := m.savedCrossings(goos)
	if len(crossings) == 0 {
		return nil
	}
	pairs := folderPairs(crossings)
	form := *m
	form.Platform, form.Verify, form.Restore, form.KeptOnly, form.LeaveOut = goos, nil, nil, nil, nil
	form.Matches.PathExists = nil // places of Windows
	form.Capture = &CaptureDef{ExcludeGlobs: excludesIn(crossings, m.Capture.ExcludeGlobs)}
	for _, crossing := range crossings {
		file, entry := crossing.File, crossing.On(goos)
		file.Source = crossing.Place
		entry.Target = TargetPlace(crossing.Place)
		entry.Exclude = excludesIn([]Crossing{crossing}, entry.Exclude)
		form.Capture.Files = append(form.Capture.Files, file)
		form.Restore = append(form.Restore, entry)
		for _, rule := range m.KeptOnly {
			if savedName(rule.Dest) == crossing.Name {
				form.KeptOnly = append(form.KeptOnly, rule)
			}
		}
	}
	if m.Secrets != nil {
		secrets := SecretsDef{Warning: m.Secrets.Warning, Restorer: m.Secrets.Restorer}
		secrets.Files = placesIn(pairs, m.Secrets.Files)
		secrets.UnnamedFilesIn = placesIn(pairs, m.Secrets.UnnamedFilesIn)
		form.Secrets = &secrets
	}
	return &form
}

// IsSavedOn reports a form that SavedOn gave.
func (m *Module) IsSavedOn() bool {
	return m != nil && m.Platform != "" && m.SourceSchemaVersion != 3
}

// savedCrossings gives the files that a save on goos takes: of two with one place there the
// first, and none that the rules of the module leave out.
func (m *Module) savedCrossings(goos string) (out []Crossing) {
	seen := map[string]bool{}
	for _, crossing := range m.Crossings(goos) {
		place := TargetText(goos, crossing.On(goos))
		if seen[place] || m.holdsLogin(crossing.File.Source) {
			continue
		}
		seen[place] = true
		out = append(out, crossing)
	}
	return out
}

// SavesOn says what a save on goos can hold of the settings that m carries on any system: some of them, and
// all of them. A module that carries none has all. A file of a login is none of them, because no save has it.
func (m *Module) SavesOn(goos string) (some, all bool) {
	if m.EffectiveSchemaVersion() == 3 { // it describes each system by itself
		some, all = false, true
		for system := range m.Platforms {
			if moduleHasCaptureDeclarations(ProjectModuleForPlatform(m, system)) {
				some, all = some || system == goos, all && system == goos
			}
		}
		return some, some || all
	}
	all = true
	if capture := m.Capture; capture != nil {
		all = len(capture.RegistryKeys)+len(capture.RegistryValues) == 0 && !slices.ContainsFunc(capture.Files, func(file CaptureFile) bool {
			return file.Across[goos] == "" && !m.holdsLogin(file.Source)
		})
	}
	all = all && (m.Config == nil || len(m.Config.Sets) == 0)
	some = m.SavedOn(goos) != nil
	for _, def := range m.PortableSettings {
		_, here := def.Targets[goos]
		some, all = some || here, all && here
	}
	return some, all
}

// ReadFrom gives form with the files of another copy of its app: place gives each declared place
// its place in that copy. The targets stay, and so do the secrets, with those of the copy.
func (m *Module) ReadFrom(place func(declared string) string) *Module {
	form := *m
	capture := *m.Capture
	capture.Files = slices.Clone(capture.Files)
	for i := range capture.Files {
		capture.Files[i].Source = place(capture.Files[i].Source)
	}
	form.Capture = &capture
	if m.Secrets != nil {
		secrets := *m.Secrets
		for _, list := range []*[]string{&secrets.Files, &secrets.UnnamedFilesIn} {
			all := slices.Clone(*list)
			for _, declared := range *list {
				if at := place(declared); !slices.Contains(all, at) {
					all = append(all, at)
				}
			}
			*list = all
		}
		form.Secrets = &secrets
	}
	return &form
}

// folderPair is one folder or file of an app on Windows and in its copy on another system.
type folderPair struct{ windows, here string }

// folderPairs gives the places of crossings, and the folders above them as long as both systems
// give them the same name. What lies beside a declared file is then known on both.
func folderPairs(crossings []Crossing) (pairs []folderPair) {
	for _, crossing := range crossings {
		for _, source := range []string{crossing.File.Source, crossing.Restore.Target} {
			pair := folderPair{TargetPlace(source), crossing.Place}
			for {
				if !slices.Contains(pairs, pair) {
					pairs = append(pairs, pair)
				}
				if !strings.EqualFold(path.Base(pair.windows), path.Base(pair.here)) || !strings.Contains(pair.windows, "/") || !strings.Contains(pair.here, "/") {
					break
				}
				pair = folderPair{path.Dir(pair.windows), path.Dir(pair.here)}
			}
		}
	}
	return pairs
}

// placesIn gives the patterns of authored, which name files of Windows, for the folders that
// pairs names, in each spelling of a folder. One that names no folder of Windows stays too.
func placesIn(pairs []folderPair, authored []string) (out []string) {
	add := func(pattern string) {
		if !slices.Contains(out, pattern) {
			out = append(out, pattern)
		}
	}
	for _, text := range authored {
		if kind, _ := ClassifySecretCoordinate(text); kind != SecretCoordinateFilesystem {
			continue
		}
		pattern := TargetPlace(text)
		if !strings.Contains(pattern, "%") && !strings.HasPrefix(pattern, "~/AppData/") && !strings.HasPrefix(pattern, "${") {
			add(pattern)
		}
		names := strings.Split(pattern, "/")
		for _, pair := range pairs {
			for _, rest := range restsBelow(names, strings.Split(pair.windows, "/")) {
				if len(rest) == 0 {
					continue // the whole folder, which savedCrossings has left out
				}
				below := "/" + strings.Join(rest, "/")
				add(pair.here + below)
				add(TargetPlace(pair.here) + below)
			}
		}
	}
	return out
}

// restsBelow gives what of the names of a pattern is left for the files below folder. "**" stands
// for any number of folders, so more than one rest is possible.
func restsBelow(pattern, folder []string) (rests [][]string) {
	if len(pattern) == 0 {
		return [][]string{nil} // it names folder, or a folder above it
	}
	if len(folder) == 0 {
		return [][]string{pattern}
	}
	if pattern[0] == "**" {
		rests = restsBelow(pattern[1:], folder)
		return append(rests, restsBelow(pattern, folder[1:])...)
	}
	if matched, _ := path.Match(strings.ToLower(pattern[0]), strings.ToLower(folder[0])); matched || strings.EqualFold(pattern[0], folder[0]) {
		return restsBelow(pattern[1:], folder[1:])
	}
	return nil
}

// excludesIn gives globs with those that begin with the folder names of Windows written for the
// folders that crossings have here too. An exclude can begin with the last names of its folder.
func excludesIn(crossings []Crossing, globs []string) []string {
	out := slices.Clone(globs)
	for _, glob := range globs {
		names := strings.Split(strings.TrimPrefix(strings.ReplaceAll(glob, `\`, "/"), "**/"), "/")
		for _, crossing := range crossings {
			here := namesOfApp(crossing.Place)
			for _, source := range []string{crossing.File.Source, crossing.Restore.Target} {
				above := strings.Split(TargetPlace(source), "/")
				for count := 1; count < len(names) && count <= len(above) && !strings.ContainsAny(names[count-1], "*?["); count++ {
					if !slices.EqualFunc(names[:count], above[len(above)-count:], strings.EqualFold) {
						continue
					}
					if again := "**/" + here + "/" + strings.Join(names[count:], "/"); !slices.Contains(out, again) {
						out = append(out, again)
					}
				}
			}
		}
	}
	return out
}

// namesOfApp gives the part of place that is the same in every copy of the app.
func namesOfApp(place string) string {
	root, rest, _ := strings.Cut(place, "/")
	if inside, sandbox := strings.CutPrefix(rest, ".var/app/"); root == "~" && sandbox {
		_, rest, _ = strings.Cut(inside, "/")
		rest = strings.TrimPrefix(strings.TrimPrefix(rest, "config/"), "data/")
	}
	return rest
}
