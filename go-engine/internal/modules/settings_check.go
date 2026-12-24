// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path"
	"strings"
)

// ChecksSettings reports whether a verify entry of the module looks for a settings file and
// not for the app: a place in the folders of a person that is no program, or a place that
// the module restores, captures or withholds.
func (m *Module) ChecksSettings(verify VerifyDef) bool {
	if verify.Type != "file-exists" {
		return false
	}
	place := strings.ToLower(targetPlace(verify.Path))
	if strings.HasSuffix(place, ".exe") {
		return false
	}
	if _, below := placeBelow("~", place); below {
		_, program := placeBelow("~/appdata/local/programs", place)
		return !program
	}
	var settings []string
	for _, restore := range m.Restore {
		settings = append(settings, restore.Target)
	}
	if m.Capture != nil {
		for _, file := range m.Capture.Files {
			settings = append(settings, file.Source)
		}
	}
	if m.Secrets != nil {
		settings = append(settings, m.Secrets.Files...)
	}
	for _, setting := range settings {
		if _, below := placeBelow(targetPlace(setting), place); below {
			return true
		}
	}
	return false
}

// Brings reports whether a restore of the module puts something at the path of a verify
// entry. saved tells whether the save holds a path, as the source of a restore entry names it.
func (m *Module) Brings(verify VerifyDef, saved func(source string) bool) bool {
	place := targetPlace(verify.Path)
	for _, restore := range m.Restore {
		if restore.Target == "" || restore.Type == "registry-import" || restore.Type == "delete-glob" {
			continue
		}
		target := targetPlace(restore.Target)
		if _, below := placeBelow(place, target); below && saved(restore.Source) {
			return true
		}
		if rest, below := placeBelow(target, place); below && saved(path.Join(strings.ReplaceAll(restore.Source, `\`, "/"), rest)) {
			return true
		}
	}
	return false
}

// placeBelow gives the part of place below root, "" for root itself. It ignores case, as
// the systems do for which a module names such a path.
func placeBelow(root, place string) (string, bool) {
	if strings.EqualFold(root, place) {
		return "", true
	}
	if len(place) > len(root) && strings.EqualFold(place[:len(root)], root) && place[len(root)] == '/' {
		return place[len(root)+1:], true
	}
	return "", false
}
