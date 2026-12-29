// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// bundleMetadataEntry is the archive-root path of the capture metadata.
const bundleMetadataEntry = "metadata.json"

// BundleEntryPath gives the path that an entry of a bundle has below the folder of an
// extraction. The extraction and the readers of the archive both use it, so they get the
// same manifest and the same metadata.
func BundleEntryPath(name string) (string, error) { return bundleEntryPathOn(runtime.GOOS, name) }

func bundleEntryPathOn(goos, name string) (string, error) {
	entry := bundleEntryPath(goos, name)
	if goos == "windows" && hasNamelessPart(entry) {
		return "", fmt.Errorf("%w: a name in the entry %q has only dots and spaces", ErrBundleEntries, name)
	}
	return filepath.FromSlash(entry), nil
}

// IsBundleManifest says that an entry of a bundle is its manifest, by the name that every reader uses.
func IsBundleManifest(name string) bool {
	entry, err := BundleEntryPath(name)
	return err == nil && entry == BundleManifestEntry
}

// hasNamelessPart reports a name of only dots and spaces, other than the two that every path can
// have. Windows drops them, so such a name can stand for the folder above it.
func hasNamelessPart(slashed string) bool {
	return slices.ContainsFunc(strings.Split(slashed, "/"), func(name string) bool {
		return name != "." && name != ".." && strings.Trim(name, ". ") == ""
	})
}

func bundleEntryPath(goos, name string) string {
	slashed := cleanUnder(strings.ReplaceAll(name, `\`, "/"))
	if goos == "windows" {
		slashed = safepath.TrimNames(slashed, "/")
	}
	for _, root := range []string{BundleManifestEntry, bundleMetadataEntry} {
		if slashed == root || goos != "linux" && strings.EqualFold(slashed, root) {
			return root
		}
	}
	if goos == "windows" {
		return slashed
	}
	return cleanUnder(name) // elsewhere a backslash can be a part of a file name
}

// cleanUnder is path.Join(".", name). It gives a clean name back without a copy: a save can have a million of them.
func cleanUnder(name string) string {
	if strings.HasPrefix(name, "/") {
		return path.Join(".", name)
	}
	return path.Clean(name)
}

// bundleFolders returns a check whether a path relative to the bundle is a folder in it,
// from the names of its entries. The name of a folder entry ends with a slash.
func bundleFolders(goos string, entries []string) func(path string) bool {
	key := func(name string) string {
		if name = bundleEntryPath(goos, name); goos != "linux" {
			name = strings.ToLower(name) // the extracted files are found in any case
		}
		return name
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := key(entry)
		if strings.HasSuffix(entry, "/") {
			name += "/"
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return func(path string) bool {
		name := key(path)
		at, _ := slices.BinarySearch(names, name+"/")
		if name == "." || at < len(names) && strings.HasPrefix(names[at], name+"/") {
			return true
		}
		if _, isFile := slices.BinarySearch(names, name); isFile {
			return false
		}
		return goos != "linux" && hasOtherNames(name)
	}
}

// hasOtherNames reports a path that can stand for a file with another name outside Linux:
// Windows gives a file a short name with a tilde, takes a colon as the start of a part of a
// file and drops dots and spaces at the end, and letters beyond ASCII have more than one
// spelling. Only the extracted files show what such a path is.
func hasOtherNames(slashed string) bool {
	return strings.ContainsAny(slashed, "~:") ||
		strings.Contains(slashed+"/", "./") || strings.Contains(slashed+"/", " /") ||
		strings.ContainsFunc(slashed, func(r rune) bool { return r > unicode.MaxASCII })
}
