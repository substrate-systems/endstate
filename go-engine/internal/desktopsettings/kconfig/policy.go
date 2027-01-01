// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

var _ desktopsettings.PlanChecker = (*Backend)(nil)

// CheckPlan applies the write policy to a change before the transaction takes
// its snapshot, so a refusal leaves nothing to roll back. Write applies the same
// policy again, because a lower layer can appear after the plan.
func (b *Backend) CheckPlan(ctx context.Context, target desktopsettings.Target, prior, desired desktopsettings.Value) error {
	if err := target.RequireType(prior); err != nil {
		return err
	}
	if err := target.RequireType(desired); err != nil {
		return err
	}
	if prior.Equal(desired) {
		return nil
	}
	s, err := b.open(ctx, target)
	if err != nil {
		return err
	}
	defer s.close()
	return s.checkWritePolicy(prior, desired)
}

// checkWritePolicy refuses a change of kdeglobals or kcminputrc that the writer tool
// cannot make faithfully. Deleting a key that a lower file defines makes the tool leave
// a [$d] marker that the classifier reads as unsupported, so a prior or desired
// absence is safe only when no lower layer defines the key. The tool resolves its
// cascade from its own environment, so the scan covers the union of the
// session's directories and the tool's, and for kdeglobals a session that reads
// another configuration root than the tool writes is refused outright. Every other
// file keeps its own cascade out of the policy: its tool writes the key it is given.
func (s *session) checkWritePolicy(from, to desktopsettings.Value) error {
	kind := globalFile
	switch s.target.File {
	case "kdeglobals":
	case keyboardFile:
		kind = systemCopy
	default:
		return nil
	}
	if kind == globalFile && !sessionbus.SameDirectory(s.configRoot, filepath.Join(s.home, ".config")) {
		return refuse(desktopsettings.ReasonScopeUnproven, "the desktop reads another configuration directory than the writer tool does, so the lower layers of "+s.target.File+" cannot be proven").
			Fix("run the command from a session whose configuration directory is the default one")
	}
	if from.Present && to.Present {
		return nil
	}
	for _, layer := range s.lowerLayers() {
		data, err := readCascadeFile(layer)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return refuse(desktopsettings.ReasonScopeUnproven, "cannot read "+s.label(layer)+" to prove that no lower layer defines "+s.target.Identity()).Because(err)
		}
		found := parse(data, s.tier, groupName(s.target), s.target.Key)
		if len(found.entries) > 0 || found.hidden || found.backslashKey || found.locks(kind) {
			return refuse(desktopsettings.ReasonProfileUnsupported, s.label(layer)+" defines "+s.target.Identity()+", so a return to its default would leave a deletion marker that Endstate cannot read back").
				Fix("remove that definition").Or("leave this setting unmanaged")
		}
	}
	return nil
}

// lowerLayers lists every file below the user's copy that the session or the
// writer tool reads for kdeglobals or kcminputrc, each once. The tool runs without
// KDE_SKIP_KDERC and with the default system directory, so those are always in.
// Nothing reads kcminputrc together with the global files.
func (s *session) lowerLayers() []string {
	var layers []string
	add := func(path string) {
		if path != "" && !slices.Contains(layers, path) {
			layers = append(layers, path)
		}
	}
	dirs := slices.Clone(s.systemDirs)
	if s.host.SystemConfigDir != "" {
		dirs = append(dirs, s.host.SystemConfigDir)
	}
	if s.target.File == keyboardFile {
		for _, dir := range dirs {
			add(filepath.Join(dir, keyboardFile))
		}
		return layers
	}
	add(s.host.SystemKderc)
	for _, dir := range dirs {
		add(filepath.Join(dir, "kdeglobals"))
		add(filepath.Join(dir, "system.kdeglobals"))
	}
	add(filepath.Join(s.configRoot, "system.kdeglobals"))
	return layers
}

// label names a file in a refusal without disclosing the home directory. A file
// under the home directory shows as "~/...", whichever way the two paths spell the
// directory: where /home is a symlink to /var/home, a layer that the session reaches
// by one spelling still sits in the home directory that another names. The paths
// compare as written first and resolved second, and a path that cannot be resolved
// keeps its own name under the resolved directory that holds it.
func (s *session) label(path string) string {
	if rel, ok := homeRelative(s.home, path); ok {
		return rel
	}
	if rel, ok := homeRelative(resolvedOrSelf(s.home), resolvedOrSelf(path)); ok {
		return rel
	}
	return path
}

func homeRelative(home, path string) (string, bool) {
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return "~/" + filepath.ToSlash(rel), true
}

// resolvedOrSelf resolves the symlinks in path. A path that cannot be resolved
// itself, because it does not exist, loops or cannot be opened, keeps its own
// name under the resolved directory that holds it. Keeping the whole spelling
// would show an aliased home directory in a refusal.
func resolvedOrSelf(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolvedOrSelf(parent), filepath.Base(path))
}
