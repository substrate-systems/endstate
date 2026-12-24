// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// WriteTarget says what a restore action changes, in a form that two actions can be
// compared by.
type WriteTarget struct {
	kind      string // "file", or the type when it changes something else
	path      string
	pattern   string
	key       string
	valueName string
}

// WriteTargetOf expands the target as RunRestore does. It reports false for a target that
// is not absolute after the expansion, whose place on this computer cannot be read, or that
// a registry-import refuses: such a target equals no other one.
func WriteTargetOf(action RestoreAction) (WriteTarget, bool) {
	switch action.Type {
	case "registry-set":
		return WriteTarget{kind: action.Type, key: action.Key, valueName: action.ValueName}, action.Key != ""
	case "registry-import":
		place, err := registryfile.ImportPlace(action.Target)
		return WriteTarget{kind: action.Type, key: place.Key()}, err == nil
	}
	target := WriteTarget{kind: "file"}
	if action.Type == "delete-glob" {
		target.kind, target.pattern = action.Type, action.Pattern
	}
	expanded := expandPath(action.Target)
	if !filepath.IsAbs(expanded) {
		return WriteTarget{}, false
	}
	target.path = filepath.Clean(expanded)
	share, err := safepath.LeadsToShare("", target.path)
	if err != nil {
		return WriteTarget{}, false
	}
	if share != "" {
		target.path = strings.ToLower(target.path) // compared by its text, without contacting the server
		return target, true
	}
	identity, err := FilesystemTargetIdentity(target.path)
	target.path = identity
	return target, err == nil
}

// Same reports whether both change the same thing in the same way. How a file is
// written, whole or merged, makes no difference.
func (t WriteTarget) Same(other WriteTarget) bool {
	return t.kind == other.kind && t.path == other.path && t.pattern == other.pattern &&
		registryfile.SameKey(t.key, other.key) && registryfile.SameValueName(t.valueName, other.valueName)
}

// SourceStaysInside reports whether the source of action is a relative path that stays
// inside each folder that a restore can read it from, after its links are followed. An
// action that reads no source stays inside.
func SourceStaysInside(action RestoreAction, opts RestoreOptions) bool {
	if action.Type == "delete-glob" || action.Type == "registry-set" {
		return true
	}
	source := expandPath(action.Source)
	if !filepath.IsLocal(source) {
		return false
	}
	for _, dir := range sourceDirs(opts) {
		if place, err := leadsOut(dir, source); err != nil || place != "" {
			return false
		}
	}
	return true
}

// SourceLeadsTo gives the place outside the setup that the source of action leads to through
// a link inside it: the source itself, or a folder before it. Otherwise it gives "", also when
// the source as it is written is outside.
func SourceLeadsTo(action RestoreAction, opts RestoreOptions) string {
	source, ok := LocalSource(action)
	if !ok {
		return ""
	}
	for _, dir := range sourceDirs(opts) {
		if place, err := leadsOut(dir, source); err == nil && place != "" {
			return place
		}
	}
	return ""
}

// SourceInExport gives the path of source in the folder dir of an export, read as a restore
// reads it, and says whether it stays there: as it is written, and through the links on the
// way. It opens nothing on a network share.
func SourceInExport(source, dir string) (path string, inside bool) {
	path = expandPath(source)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	path = filepath.Clean(path)
	if !isBelow(filepath.Clean(dir), path) {
		return path, false
	}
	place, err := leadsOut(dir, path)
	return path, err != nil || place == "" // the lookup of the source says what is wrong
}

// leadsOut gives the place that source below dir leads to, when its links take it out of dir.
// It contacts no server that dir is not on.
func leadsOut(dir, source string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil // a folder that is not there holds no source
		}
		return "", err
	}
	place, own, err := safepath.FollowLinks(dir, source)
	if err != nil {
		return "", err
	}
	if share := safepath.NetworkShare(place); share != "" && share != own {
		return place, nil
	}
	if isBelow(root, place) {
		return "", nil
	}
	// A link can spell the folder in another way, such as with a short name on Windows. No
	// part of place is a link, so this follows none.
	for parent := place; parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		if spelled, err := filepath.EvalSymlinks(parent); err == nil {
			if isBelow(root, spelled) {
				return "", nil
			}
			break
		}
	}
	return place, nil
}

func isBelow(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(relative)
}

// SourceIsFolder reports whether the source of action is a folder inside the setup, so
// that a restore writes everything in it below the target. It is false for a source that it
// does not look at: one outside the setup, also through a link, or one on a network share.
func SourceIsFolder(action RestoreAction, opts RestoreOptions) bool {
	source, ok := LocalSource(action)
	if !ok {
		return false
	}
	for _, dir := range sourceDirs(opts) {
		if safepath.NetworkShare(dir) != "" {
			continue
		}
		if place, err := safepath.LeadsToShare(dir, source); err != nil || place != "" {
			return false
		}
		if info, err := statInside(dir, source); err == nil {
			return info.IsDir()
		}
	}
	return false
}

// maxLocalSourceBytes is the size up to which ReadLocalSource reads a file, the same as for a
// file in an archive.
const maxLocalSourceBytes = 64 << 20 // 64 MiB

// ReadLocalSource gives the content of the source of action when it is a file inside the setup.
// The error is fs.ErrNotExist when the setup does not have it. A source that this process does
// not look at, as for SourceIsFolder, is another error.
func ReadLocalSource(action RestoreAction, opts RestoreOptions) ([]byte, error) {
	source, ok := LocalSource(action)
	if !ok {
		return nil, fmt.Errorf("the source %s is not in the setup", action.Source)
	}
	for _, dir := range sourceDirs(opts) {
		if share, err := safepath.LeadsToShare(dir, source); err != nil || share != "" || safepath.NetworkShare(dir) != "" {
			return nil, fmt.Errorf("the source %s is on a network share", action.Source)
		}
		if _, err := statInside(dir, source); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		data, _, err := safepath.ReadRegularFileBounded(filepath.Join(dir, source), maxLocalSourceBytes)
		return data, err
	}
	return nil, fs.ErrNotExist
}

// LocalSource gives the path that action reads, relative to the setup. It reports false for
// an action that reads no source or one outside the setup. Without a source an action reads
// the setup itself.
func LocalSource(action RestoreAction) (string, bool) {
	if action.Type == "delete-glob" || action.Type == "registry-set" {
		return "", false
	}
	source := safepath.TrimWindowsNames(filepath.Clean(expandPath(action.Source)))
	return source, filepath.IsLocal(source)
}

// statInside follows no link that leaves dir.
func statInside(dir, path string) (os.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Stat(path)
}
