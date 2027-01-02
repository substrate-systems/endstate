// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// PlainPath gives a clean path without the device form in which Windows also takes a drive or a
// share: \\?\C:\x, \\.\C:\x and \??\C:\x are all C:\x. Each other path only becomes clean.
func PlainPath(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS != "windows" {
		return path
	}
	return plainWindowsPath(path)
}

func plainWindowsPath(path string) string {
	if len(path) < 4 || path[:4] != `\\?\` && path[:4] != `\\.\` && path[:4] != `\??\` {
		return path
	}
	rest := path[4:]
	if len(rest) >= 4 && strings.EqualFold(rest[:4], `unc\`) {
		return `\\` + rest[4:]
	}
	if len(rest) >= 2 && rest[1] == ':' && (len(rest) == 2 || rest[2] == '\\') {
		if len(rest) == 2 {
			rest += `\`
		}
		return rest
	}
	return path
}

// IdentityNames gives names of the place that path leads to which do not depend on how path is
// written, so that two paths are at one place, or one is in the other, when a name of the one is a
// name of the other or the start of it up to a "/". Nothing has to be at path: the names come from
// its nearest folder that is there, and the rest of the path stays text.
//
// Each folder on the real way to the place gives one name, its identity with the rest behind it. The
// real path is the last one, for a drive whose files have no identity. It gives no name when nothing
// of the path is there, not even the drive, and an error when something is there that it cannot tell.
// To look asks the server of a network share.
func IdentityNames(path string) ([]string, error) {
	if volume := filepath.VolumeName(path); volume != "" && volume == path {
		path += string(filepath.Separator) // "C:" is the folder in which the process works on that drive
	}
	at, rest := PlainPath(path), ""
	for {
		_, err := IdentityOf(at)
		place, placeErr := realPlace(at)
		if err == nil || placeErr == nil {
			if placeErr != nil {
				place = at
			}
			return namesFrom(place, at, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if _, there := os.Lstat(at); there == nil {
			return nil, fmt.Errorf("%s: %w", at, ErrNoIdentity) // a link to a place where nothing is
		}
		parent := filepath.Dir(at)
		if parent == at {
			return nil, nil
		}
		at, rest = parent, "/"+foldedName(filepath.Base(at))+rest
	}
}

// namesFrom is IdentityNames for place, the real path of what is at path.
func namesFrom(place, path, rest string) []string {
	realPath := filepath.ToSlash(strings.ToLower(place))
	names := []string{}
	if id, err := IdentityOf(path); err == nil {
		names = append(names, id.name()+rest)
	}
	for below := rest; ; {
		parent := filepath.Dir(place)
		if parent == place {
			break
		}
		below = "/" + foldedName(filepath.Base(place)) + below
		if id, err := IdentityOf(parent); err == nil {
			names = append(names, id.name()+below)
		}
		place = parent
	}
	return append(names, strings.TrimSuffix(realPath, "/")+rest)
}

func (id FileID) name() string { return fmt.Sprintf("id:%x-%x", id.Volume, id.Index) }

// foldedName is one text for all spellings of a name that Windows can take for one: in any letter
// case, and with dots and spaces at its end.
func foldedName(name string) string {
	return strings.ToLower(strings.ToUpper(TrimNames(name, "/")))
}
