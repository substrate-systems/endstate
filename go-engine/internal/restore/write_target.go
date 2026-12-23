// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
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
	if safepath.NetworkShare(target.path) != "" {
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
// inside each folder that a restore can read it from, after the links in its parent
// folders are followed. An action that reads no source stays inside.
func SourceStaysInside(action RestoreAction, opts RestoreOptions) bool {
	if action.Type == "delete-glob" || action.Type == "registry-set" {
		return true
	}
	source := expandPath(action.Source)
	if !filepath.IsLocal(source) {
		return false
	}
	for _, root := range []string{opts.ExportRoot, opts.ManifestDir} {
		if root != "" && !parentStaysInside(root, filepath.Join(root, source)) {
			return false
		}
	}
	return true
}

// SourceIsFolder reports whether the source of action is a folder inside the setup, so
// that a restore writes everything in it below the target. It is false for a source that it
// does not look at: one outside the setup, also through a link, or one on a network share.
func SourceIsFolder(action RestoreAction, opts RestoreOptions) bool {
	source, ok := LocalSource(action)
	if !ok {
		return false
	}
	for _, dir := range []string{opts.ExportRoot, opts.ManifestDir} { // the order of resolveSource
		if dir == "" || safepath.NetworkShare(dir) != "" {
			continue
		}
		if info, err := statInside(dir, source); err == nil {
			return info.IsDir()
		}
	}
	return false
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

func parentStaysInside(root, path string) bool {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return os.IsNotExist(err) // a folder that is not there holds no source
	}
	for {
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
		resolved, err := filepath.EvalSymlinks(path)
		if os.IsNotExist(err) {
			continue // an optional source can miss together with its folder
		}
		if err != nil {
			return false
		}
		relative, err := filepath.Rel(realRoot, resolved)
		return err == nil && filepath.IsLocal(relative)
	}
}
