// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// maxSteps bounds the folders and links on the way to one file, so that a ring
// of links ends.
const maxSteps = 255

var errPlace = errors.New("the path leads to a place where no icon is read")

// openLocal opens a file whose path a stranger wrote. It asks the network
// nothing: the text of the path and the drive are checked before anything is
// opened, and each part of the path before the next one.
func openLocal(file string) (*os.File, error) {
	volume := filepath.VolumeName(file)
	if safepath.NetworkShare(file) != "" || !filepath.IsAbs(file) || !localVolume(volume) {
		return nil, errPlace
	}
	return openInside(volume+string(filepath.Separator), file[len(volume)+1:])
}

// openInside opens a file or folder below root, and every link on the way must
// end below root too. os.Root alone would also refuse the absolute links that
// stay inside, and Nix packages are full of them. It still guards each step, in
// case a part changes after it was looked at.
func openInside(root, name string) (*os.File, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	done, rest := ".", strings.Split(filepath.ToSlash(name), "/")
	for steps := 0; len(rest) > 0; steps++ {
		if steps == maxSteps {
			return nil, errPlace
		}
		next := path.Join(done, rest[0])
		rest = rest[1:]
		info, err := r.Lstat(next)
		if err != nil {
			return nil, err
		}
		if mayLeaveComputer(info) {
			return nil, errPlace
		}
		switch info.Mode().Type() {
		case 0, fs.ModeDir:
			done = next
		case fs.ModeSymlink:
			target, err := r.Readlink(next)
			if err != nil {
				return nil, err
			}
			if path.IsAbs(target) {
				inside, ok := strings.CutPrefix(target, root+"/")
				if !ok {
					return nil, errPlace
				}
				target, done = inside, "."
			}
			rest = append(strings.Split(target, "/"), rest...)
		default: // opening a pipe waits for its other end
			return nil, errKind
		}
	}
	return r.Open(done)
}
