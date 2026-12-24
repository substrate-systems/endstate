// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
)

// installations gives the folder of the user, the one of the system, and those that an administrator
// added.
func installations() []string {
	folders := []string{cmp.Or(os.Getenv("FLATPAK_SYSTEM_DIR"), "/var/lib/flatpak")}
	if user := os.Getenv("FLATPAK_USER_DIR"); user != "" {
		folders = append(folders, user)
	} else if user, err := config.ResolveHostEnginePath("${xdg.data}/flatpak"); err == nil {
		folders = append(folders, user)
	}
	files, _ := filepath.Glob(filepath.Join(cmp.Or(os.Getenv("FLATPAK_CONFIG_DIR"), "/etc/flatpak"), "installations.d", "*.conf"))
	for _, file := range files {
		text, _ := os.ReadFile(file)
		for line := range strings.Lines(string(text)) {
			if name, folder, _ := strings.Cut(line, "="); strings.TrimSpace(name) == "Path" && filepath.IsAbs(strings.TrimSpace(folder)) {
				folders = append(folders, strings.TrimSpace(folder))
			}
		}
	}
	return folders
}

// appsIn gives the IDs of the apps with a version in installation, as app/ID/architecture/branch/commit.
func appsIn(installation string) (ids []string, err error) {
	entries, err := os.ReadDir(filepath.Join(installation, "app"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the apps of Flatpak cannot be read: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() && holds(filepath.Join(installation, "app", entry.Name()), 3) {
			ids = append(ids, entry.Name())
		}
	}
	return ids, nil
}

// holds says whether folder has an entry at depth. A folder that cannot be read can have one.
func holds(folder string, depth int) bool {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for _, entry := range entries {
		if depth == 1 || entry.IsDir() && holds(filepath.Join(folder, entry.Name()), depth-1) {
			return true
		}
	}
	return false
}
