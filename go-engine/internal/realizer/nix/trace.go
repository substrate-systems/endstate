// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// HasTrace says that this computer has, or had, a Nix. Its volume can be not mounted and its program can be
// broken, so a program that does not start proves no absence.
func HasTrace() bool { return hasTrace(filepath.Dir(StoreRoot)) }

func hasTrace(root string) bool {
	if os.Getenv("ENDSTATE_NIX_BIN") != "" || os.Getenv("ENDSTATE_NIX_PROFILE") != "" {
		return true
	}
	places := []string{root, DefaultProfile(), filepath.Join(profileStateHome(), "nix"), homeProfilePath()}
	home, err := os.UserHomeDir()
	if err != nil {
		return true // nobody can look there
	}
	places = append(places, filepath.Join(home, ".nix-profile"))
	for _, folder := range filepath.SplitList(os.Getenv("PATH")) {
		if folder != "" {
			places = append(places, filepath.Join(folder, "nix"))
		}
	}
	for _, place := range places {
		// A link that leads nowhere is a trace too, and so is a place that cannot be looked at.
		if _, err := os.Lstat(place); err == nil || !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return true
		}
	}
	return false
}
