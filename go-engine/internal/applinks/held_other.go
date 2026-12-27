// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package applinks

import (
	"io/fs"
	"os"
	"syscall"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Outside Windows no app is installed from a link. Here the steps have the same results for the tests, by
// the path of what is open and without the promise that nobody else works on it.

func holdFolder(path string) (*os.File, error) { return safepath.OpenToRead(path) }

func holdFile(path string) (*os.File, error) { return safepath.OpenToRead(path) }

func holdToRead(path string) (*os.File, error) { return safepath.OpenToRead(path) }

func moveHeld(held *os.File, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return &os.LinkError{Op: "rename", Old: held.Name(), New: to, Err: fs.ErrExist}
	}
	return os.Rename(held.Name(), to)
}

func deleteHeld(held *os.File) error {
	info, err := held.Stat()
	if err == nil && info.IsDir() {
		return deleteEmpty(held.Name())
	}
	return os.Remove(held.Name())
}

func deleteEmpty(path string) error { return syscall.Rmdir(path) }
