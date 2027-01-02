// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// The names of the folders that a run makes in the unpack folder start with these. The process that made
// the folder follows.
const (
	UnpackedPrefix      = "endstate-apply-" // a folder of ExtractBundle
	StagingPrefix       = "endstate-capture-bundle-"
	LegacyStagingPrefix = "endstate-legacy-capture-"
	LookPrefix          = "endstate-look-" // a folder of LookFolder
)

// UnpackPlace is the path of the unpack folder, which holds the files of a save while a command works
// with them. It is below the state folder, so it is on a disk and belongs to the person. The folder for
// temporary files can be neither. The folder can be missing.
func UnpackPlace() string {
	place := filepath.Join(state.StateDir(), "unpacked")
	if absolute, err := filepath.Abs(place); err == nil {
		return absolute
	}
	return place
}

// UnpackFolder makes the unpack folder and gives its path without links, because a config set is not
// restored from below a link.
func UnpackFolder() (string, error) {
	place := UnpackPlace()
	if err := os.MkdirAll(place, 0o700); err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(place); err == nil {
		return real, nil
	}
	return place, nil
}

// IsUnpacked says whether folder is one of ExtractBundle, which is gone when the command answers.
func IsUnpacked(folder string) bool {
	place, err := filepath.EvalSymlinks(UnpackPlace())
	return err == nil && filepath.Dir(folder) == place && strings.HasPrefix(filepath.Base(folder), UnpackedPrefix)
}

// LookFolder makes a folder for the look at one file out of an archive that nobody installed.
func LookFolder() (string, error) { return makeUnpacked(LookPrefix) }

// makeUnpacked makes a folder of this process in the unpack folder.
func makeUnpacked(prefix string) (string, error) {
	place, err := UnpackFolder()
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(place, safepath.Mine(prefix))
}
