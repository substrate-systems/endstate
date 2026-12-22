// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// cascadeFile is one file besides the user's own copy that the session reads
// for the target file: the machine-wide kderc, then in each system directory
// the global files and a copy of the target file, then the user's kdeglobals
// and system.kdeglobals.
type cascadeFile struct {
	path string
	kind fileKind
}

func (s *session) cascade() []cascadeFile {
	var files []cascadeFile
	if s.host.SystemKderc != "" && !s.skipKderc {
		files = append(files, cascadeFile{s.host.SystemKderc, globalFile})
	}
	for _, dir := range s.systemDirs {
		files = append(files,
			cascadeFile{filepath.Join(dir, "kdeglobals"), globalFile},
			cascadeFile{filepath.Join(dir, "system.kdeglobals"), globalFile},
			cascadeFile{filepath.Join(dir, s.target.File), systemCopy})
	}
	// The user's kdeglobals is the target file itself when kdeglobals is the
	// target: read() classifies it as the user's copy, where a lock or a locale
	// variant is unsupported state, not a cascade lock.
	if s.target.File != "kdeglobals" {
		files = append(files, cascadeFile{filepath.Join(s.configRoot, "kdeglobals"), globalFile})
	}
	return append(files, cascadeFile{filepath.Join(s.configRoot, "system.kdeglobals"), globalFile})
}

// proveCascade requires that no file KConfig reads for the target locks or
// localizes it. A lock is a kiosk restriction: KConfig then ignores the user's
// value, so a write would report success for a value no program reads.
func (s *session) proveCascade() error {
	for _, file := range s.cascade() {
		data, err := readCascadeFile(file.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return refuse(desktopsettings.ReasonScopeUnproven, "cannot read "+filepath.Base(file.path)+" in the KDE configuration cascade").Because(err)
		}
		if parse(data, s.tier, groupName(s.target), s.target.Key).locks(file.kind) {
			return s.lockedBy(filepath.Base(file.path))
		}
	}
	return nil
}

func (s *session) lockedBy(file string) error {
	return refuse(desktopsettings.ReasonProfileUnsupported, "KDE ignores the user value of "+s.target.Identity()+" because "+file+" locks or localizes it").
		Fix("remove the lock").Or("leave this setting unmanaged")
}
