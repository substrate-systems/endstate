// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func CheckExecutable(executable string) error {
	info, err := os.Lstat(executable)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 || info.Mode()&os.ModeSetuid != 0 {
		return ErrUnavailable
	}
	return trustedPath(executable, info)
}

func trustedPath(path string, info os.FileInfo) error {
	var err error
	for {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != 0 || info.Mode().Perm()&0o022 != 0 {
			return ErrUnavailable
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
		info, err = os.Lstat(path)
		if err != nil || !info.IsDir() {
			return ErrUnavailable
		}
	}
}

func OwnedByCurrentUser(info os.FileInfo) bool {
	return ownedBy(info, os.Geteuid())
}

func ownedBy(info os.FileInfo, user int) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == user && (!info.Mode().IsRegular() || stat.Nlink == 1)
}

// CheckStateDir prevents a local user from supplying a removal receipt.
func CheckStateDir(dir string) error {
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || trustedPath(path, info) != nil {
			return errors.New("native receipts require a protected system directory")
		}
	}
	return nil
}

// administratorsOwn has the same answer for each user who asks.
func administratorsOwn(info os.FileInfo) bool {
	return (info.IsDir() || info.Mode().IsRegular()) && ownedBy(info, 0) && info.Mode().Perm()&0o022 == 0
}

// CheckCatalog keeps administrator replay independent of user-writable mappings.
// If the installed catalogue is untrusted, user plans remain available. The answer is the
// same for each user, so a plan can say which catalogue the administrator would accept.
func CheckCatalog(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return ErrCatalog
	}
	for _, name := range []string{"modules", "catalog"} {
		base := filepath.Join(root, name)
		err := filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil || !administratorsOwn(info) {
				return ErrUnavailable
			}
			if path == base {
				return trustedPath(path, info)
			}
			return nil
		})
		if err != nil {
			return ErrCatalog
		}
	}
	return nil
}
