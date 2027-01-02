// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"bytes"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// These bound the look for a login in the files of a save. Both are in bytes, so a slow computer finds the
// same as a fast one.
const (
	maxSearchedFile = 1 << 20
	maxSearchedSave = 64 << 20
)

// SavedLogin says that settings files are in the save and have an address with a login, or had one before the save
// for others cut it.
type SavedLogin struct {
	// ModuleID is empty for files that belong to no app.
	ModuleID string
	// Home says that these files are for Home Manager.
	Home bool
	// Place is where the module has the first of these files, in the words of the module alone: the name of a
	// file or a folder on the computer can tell of the login. It is empty when the module does not name it.
	Place string
	// Files is how many files have such an address.
	Files int
}

// loginSearch gets the files with a login while the archive is written, which has to read them anyway.
type loginSearch struct {
	left   int64
	owners map[string]SavedLogin // whose a file or a folder of the save is, without a number of files
	found  []string              // names in the save
}

// newLoginSearch gives a search that knows whose the files of setup are. keep has the modules of which an
// update keeps files. It can be nil.
func newLoginSearch(setup *manifest.Manifest, stages []stagedLegacyRestores, plans []ConfigSetCapturePlan, keep *KeptSettings) *loginSearch {
	owners := map[string]SavedLogin{}
	of := map[string]*modules.Module{}
	if keep != nil {
		for id, mod := range keep.Catalog {
			of[id] = mod
			owners["configs/"+legacyModuleDirName(id)] = SavedLogin{ModuleID: id}
		}
	}
	for _, plan := range plans {
		of[plan.Module.ID] = plan.Module
	}
	for _, stage := range stages {
		of[stage.mod.ID] = stage.mod
		owners["configs/"+stage.layoutID] = SavedLogin{ModuleID: stage.mod.ID}
	}
	for _, capture := range setup.ConfigCaptures {
		owners[capture.PayloadRoot] = SavedLogin{ModuleID: capture.ModuleID}
		for _, name := range setNames(of[capture.ModuleID], capture.ConfigSetID) {
			owners[path.Join(capture.PayloadRoot, name)] = SavedLogin{ModuleID: capture.ModuleID, Place: name}
		}
	}
	for _, entry := range setup.Restore {
		if entry.Source != "" {
			owners[PortableSource(entry.Source)] = SavedLogin{ModuleID: entry.FromModule, Place: placeIn(of[entry.FromModule], entry.Target)}
		}
	}
	if home := setup.HomeManager; home != nil {
		if home.Config != "" {
			owners[PortableSource(home.Config)] = SavedLogin{Home: true}
		}
		if home.Settings != nil {
			for _, source := range home.Settings.Files {
				owners[PortableSource(source)] = SavedLogin{Home: true}
			}
		}
	}
	return &loginSearch{left: maxSearchedSave, owners: owners}
}

// setNames gives the names that mod has for the files and the folders of a config set.
func setNames(mod *modules.Module, set string) (names []string) {
	if mod == nil || mod.Config == nil {
		return nil
	}
	for _, one := range mod.Config.Sets {
		for _, generation := range one.Generations {
			if one.ID == set && generation.Capture != nil {
				for _, file := range generation.Capture.Files {
					if name := PortableSource(file.Dest); name != "." {
						names = append(names, name)
					}
				}
			}
		}
	}
	return names
}

// placeIn gives the longest place of mod that target is or lies in. Of the files that a module has for
// this system (modules.Module.SavedOn) it is the one that this save read, because another copy of the app
// has another place.
func placeIn(mod *modules.Module, target string) (place string) {
	if mod == nil {
		return ""
	}
	longest := 0
	for i, one := range mod.Restore {
		own := strings.TrimRight(one.Target, `/\`)
		if rest, inside := strings.CutPrefix(target, own); inside && len(own) > longest && (rest == "" || strings.ContainsAny(rest[:1], `/\`)) {
			place, longest = own, len(own)
			if mod.IsSavedOn() && i < len(mod.Capture.Files) {
				place = placeRead(mod.Capture.Files[i].Source)
			}
		}
	}
	return place
}

// placeRead gives source, a place that a module declares, as a person finds it on this computer: with ~ for
// the home folder, and with the variable when the person has moved that folder. It has no name from the computer.
func placeRead(source string) string {
	usual := modules.TargetPlace(source)
	for form, variable := range map[string]string{"${xdg.config}/": "$XDG_CONFIG_HOME/", "${xdg.data}/": "$XDG_DATA_HOME/"} {
		if rest, found := strings.CutPrefix(source, form); found && sourceHere(source) != sourceHere(usual) {
			return variable + rest
		}
	}
	return usual
}

// of says whose the file name of the save is.
func (s *loginSearch) of(name string) (owner SavedLogin, known bool) {
	for ; name != "."; name = path.Dir(name) {
		if owner, known = s.owners[name]; known {
			return owner, true
		}
	}
	return SavedLogin{}, false
}

// takes says whether the file name of the save is searched, and counts it.
func (s *loginSearch) takes(name string, info os.FileInfo) bool {
	if s == nil || !info.Mode().IsRegular() || info.Size() > maxSearchedFile {
		return false
	}
	if _, known := s.of(name); !known && !strings.HasPrefix(name, "configs/") {
		return false // the manifest, the looks and what else Endstate itself writes
	}
	s.left -= info.Size()
	return s.left >= 0
}

func (s *loginSearch) add(entries []zipEntry) {
	for _, entry := range entries {
		if entry.login {
			s.found = append(s.found, entry.name)
		}
	}
}

// holdsLogin says whether the content of a file has an address with a login. A binary file has no text to look at.
func holdsLogin(content []byte) bool {
	if bytes.HasPrefix(content, bomUTF16LE) || bytes.HasPrefix(content, bomUTF16BE) {
		text, _, _ := decodeText(content) // as registry exports have it
		return addresses.SettingsHoldLogin(text) || registryHoldsLogin(text)
	}
	return bytes.IndexByte(content, 0) < 0 && (addresses.SettingsHoldLogin(string(content)) || registryHoldsLogin(string(content)))
}

// MaxLoginSearch is the size of the largest file that is searched for an address with a login.
const MaxLoginSearch = maxSearchedFile

// HoldsLogin says whether the content of a file of a save has an address with a login, by the rule of a capture.
func HoldsLogin(content []byte) bool { return holdsLogin(content) }

// registryList is a text with variables or a list of texts, which a registry export writes as bytes.
var registryList = regexp.MustCompile(`=hex\([27]\):((?:[0-9A-Fa-f, ]|\\\r?\n)*)`)

// registryHoldsLogin says whether a registry export has an address with a login in such a value.
func registryHoldsLogin(text string) bool {
	if !strings.HasPrefix(text, "Windows Registry Editor") {
		return false
	}
	for _, value := range registryList.FindAllStringSubmatch(text, -1) {
		list, _ := decodeUTF16(writtenBytes(value[1]), true)
		if addresses.SettingsHoldLogin(strings.ReplaceAll(list, "\x00", "\n")) {
			return true
		}
	}
	return false
}

// owned says for each owner how many of the files with these names in the save it has.
func (s *loginSearch) owned(names []string) (all []SavedLogin) {
	for _, name := range names {
		owner, _ := s.of(name)
		at := slices.IndexFunc(all, func(one SavedLogin) bool { return one.ModuleID == owner.ModuleID && one.Home == owner.Home })
		if at < 0 {
			all, at = append(all, owner), len(all)
		}
		all[at].Files++
	}
	return all
}
