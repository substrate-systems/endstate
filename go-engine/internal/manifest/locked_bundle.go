// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"errors"
	"io"
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

// CheckBundle refuses a content that OpenBundle or an extraction would refuse, and one without a
// manifest. The commands that read a save say what else is wrong with its manifest.
func CheckBundle(content io.ReaderAt, size int64) error {
	bundle, err := readBundle(content, size)
	if err != nil {
		return asDamaged(err)
	}
	if _, err := readBundleEntry(bundle.Reader, bundle.path(), BundleManifestEntry); err != nil {
		return err
	}
	if _, err := bundle.LoadManifest(); errors.Is(err, ErrBundleDamaged) || errors.Is(err, ErrBundleEntries) {
		return err
	}
	return nil
}

func readBundleFile(file *os.File) (*Bundle, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if locked, _ := lockedsave.IsLocked(file); locked {
		return nil, lockedsave.ErrLocked
	}
	bundle, err := readBundle(file, info.Size())
	if err != nil {
		return nil, err
	}
	bundle.file = file
	return bundle, nil
}

// IsLockedSave reports whether the file at path is a save that is locked with a password, whatever its
// name. A path that cannot be read gives false: the command that wants to read it says why.
func IsLockedSave(path string) bool {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	locked, err := lockedsave.IsLocked(file)
	return err == nil && locked
}
