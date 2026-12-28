// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// The desktop entry of an app says in its Comment what the app is. Each function gives that line, or
// nothing. It is untrusted text.

// CommentOfFlatpak reads it for an installed app of Flatpak.
func CommentOfFlatpak(id string) string {
	comment, _ := inFlatpak(id, func(root, id string) (string, error) {
		if text := valueOfEntry(root, flatpakFolder(id)+"export/share/applications/"+id+".desktop", "Comment"); text != "" {
			return text, nil
		}
		return "", errKind
	})
	return comment
}

// CommentOfNix reads it for the store paths of an installed Nix package.
func CommentOfNix(storePaths []string) string { return nixComment(nix.StoreRoot, storePaths) }

func nixComment(store string, storePaths []string) string {
	for _, path := range storePaths {
		if name, inside := strings.CutPrefix(path, store+"/"); inside {
			if entry := onlyEntry(store, name+"/share/applications"); entry != "" {
				return valueOfEntry(store, entry, "Comment")
			}
		}
	}
	return ""
}

// CommentOfDesktopEntry reads it for a package of the distribution.
func CommentOfDesktopEntry(name string) string { return desktopComment(dataFolders(), name) }

func desktopComment(folders []string, name string) string {
	if !plainFileName(name) {
		return ""
	}
	for _, folder := range folders {
		if file := entryNamed(folder, name); file != "" {
			return valueOfEntry(folder, "applications/"+file, "Comment")
		}
	}
	return ""
}
