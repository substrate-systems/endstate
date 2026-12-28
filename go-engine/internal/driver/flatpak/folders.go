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
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/config"
)

// installations gives the folder of the user, the one of the system, and those that an administrator
// added.
func installations() []string {
	folders := []string{cmp.Or(os.Getenv("FLATPAK_SYSTEM_DIR"), "/var/lib/flatpak")}
	if user := userInstallationFolder(); user != "" {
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

func userInstallationFolder() string {
	if folder := os.Getenv("FLATPAK_USER_DIR"); folder != "" {
		return folder
	}
	folder, _ := config.ResolveHostEnginePath("${xdg.data}/flatpak")
	return folder
}

// UserAppBirthTime reads the folder of the one branch that the current user has of an app.
// Flatpak keeps that folder through an update and deletes it at an uninstall, while the
// app ID folder above it stays as long as another branch does. A zero time with absent
// false means the copy is uncertain.
func UserAppBirthTime(ref string) (created time.Time, absent bool) {
	return appBirthTime(userInstallationFolder(), ref, folderBirthTime)
}

func appBirthTime(installation, ref string, birthTime func(string) time.Time) (time.Time, bool) {
	if installation == "" || !filepath.IsLocal(ref) || ref == "." || strings.ContainsAny(ref, `/\`) {
		return time.Time{}, false
	}
	folder := filepath.Join(installation, "app", ref)
	info, err := os.Lstat(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, !isRuntime(installation, ref)
	}
	if err != nil || !info.IsDir() {
		return time.Time{}, false
	}
	arches, err := os.ReadDir(folder)
	if err != nil {
		return time.Time{}, false
	}
	deployed := ""
	for _, arch := range arches {
		// Flatpak's current link at the top level is not an architecture.
		if arch.Type()&fs.ModeSymlink != 0 && arch.Name() != "current" {
			return time.Time{}, false
		}
		if !arch.IsDir() {
			continue
		}
		branches, err := os.ReadDir(filepath.Join(folder, arch.Name()))
		if err != nil {
			return time.Time{}, false
		}
		for _, branch := range branches {
			if branch.Type()&fs.ModeSymlink != 0 {
				return time.Time{}, false
			}
			if !branch.IsDir() {
				continue
			}
			path := filepath.Join(folder, arch.Name(), branch.Name())
			versions, err := os.ReadDir(path)
			if err != nil {
				return time.Time{}, false
			}
			if len(versions) != 0 {
				if deployed != "" {
					return time.Time{}, false
				}
				deployed = path
			}
		}
	}
	if deployed == "" {
		return time.Time{}, !isRuntime(installation, ref)
	}
	return birthTime(deployed), false
}

// isRuntime says whether ref can be a runtime or an extension, which Flatpak keeps beside the apps.
func isRuntime(installation, ref string) bool {
	_, err := os.Lstat(filepath.Join(installation, "runtime", ref))
	return !errors.Is(err, fs.ErrNotExist)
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
