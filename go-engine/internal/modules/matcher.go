// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	slashpath "path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// MatchModulesForApps matches captured apps against the config module catalog.
// For each module with a capture section, it checks:
//   - Whether an app's Windows ref matches the matcher for its selected driver
//   - Whether any module's matches.pathExists paths exist on the filesystem
//
// A module in its form for another system than Windows needs an app with a package that it
// names there.
//
// Only modules with capture sections are returned. Results are sorted by
// module ID for deterministic output.
func MatchModulesForApps(catalog map[string]*Module, apps []manifest.App) []*Module {
	return matchModulesForApps(catalog, apps, true, true)
}

// MatchModulesForAppsIncludingInstall matches package-backed modules even when
// they deliberately declare no capture lane. Apply and verify use this to
// retain install-only module identity and ownership; capture keeps using
// MatchModulesForApps so it cannot invent configuration payloads.
func MatchModulesForAppsIncludingInstall(catalog map[string]*Module, apps []manifest.App) []*Module {
	return matchModulesForApps(catalog, apps, true, false)
}

// MatchModulesForAppsSelective matches apps against the catalog by package
// reference only (winget/chocolatey), ignoring matches.pathExists and names. A
// name can be the start of another program's, so it chooses nothing here.
//
// Under an explicit selection (--only), a module that merely has a path on this
// filesystem is not part of the selection — it has to be named. 141 of 357
// catalog modules declare pathExists, and the branch below checks it against the
// filesystem without consulting the app list at all, so including it would pull
// in configs for most installed apps regardless of what the user picked. That is
// a payload leak precisely when the artifact is being handed to another person.
func MatchModulesForAppsSelective(catalog map[string]*Module, apps []manifest.App) []*Module {
	return matchModulesForApps(catalog, apps, false, true)
}

func matchModulesForApps(catalog map[string]*Module, apps []manifest.App, includePathExists, requireCapture bool) []*Module {
	if len(catalog) == 0 || len(apps) == 0 {
		return nil
	}

	// Collect Windows refs by selected driver. An omitted driver retains the
	// legacy Winget default; explicit drivers never cross-match.
	wingetIDs := make(map[string]bool)
	chocolateyIDs := make(map[string]bool)
	for _, app := range apps {
		ref := app.Refs["windows"]
		if ref == "" {
			continue
		}
		switch {
		case strings.EqualFold(app.Driver, "chocolatey"):
			chocolateyIDs[strings.ToLower(ref)] = true
		case app.Driver == "" || strings.EqualFold(app.Driver, "winget"):
			wingetIDs[ref] = true
		}
	}

	var matched []*Module

	for _, mod := range catalog {
		hasCapture := moduleHasCaptureDeclarations(mod)
		// Only consider modules with a legacy capture lane or at least one
		// schema-v2 generation capture lane.
		if requireCapture && !hasCapture {
			continue
		}

		// Off Windows, only the package proves the app: a name is no proof, and the paths
		// of the module are those of Windows.
		if mod.IsSavedOn() {
			if slices.ContainsFunc(apps, func(app manifest.App) bool { return mod.Names(app, mod.Platform) }) {
				matched = append(matched, mod)
			}
			continue
		}

		isMatch := false

		// Check winget ID matches.
		for _, wingetPattern := range mod.Matches.Winget {
			if wingetIDs[wingetPattern] {
				isMatch = true
				break
			}
		}

		// Check Chocolatey ID matches.
		if !isMatch {
			for _, chocolateyPattern := range mod.Matches.Chocolatey {
				if chocolateyIDs[strings.ToLower(chocolateyPattern)] {
					isMatch = true
					break
				}
			}
		}

		// Check pathExists matches (expand env vars, check filesystem).
		if !isMatch && includePathExists && hasCapture {
			for _, pathPattern := range mod.Matches.PathExists {
				if pathExistsOnHost(pathPattern) {
					isMatch = true
					break
				}
			}
		}

		if isMatch {
			matched = append(matched, mod)
		}
	}

	// Sort deterministically by module ID.
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID < matched[j].ID
	})

	return matched
}

// Names reports whether app is a package on goos that the module names.
func (m *Module) Names(app manifest.App, goos string) bool {
	ref := PackageIdentity(goos, app.Driver, app.Refs[goos])
	return ref != "" && slices.Contains(m.SourceIdentities(), ref)
}

// ListedAs says whether name, from the system's list of installed software, is one that the
// module expects. A name is no proof: another program's can start with the same words.
func (m *Module) ListedAs(name string) bool {
	return slices.ContainsFunc(m.listedNames(), func(expected *regexp.Regexp) bool { return expected.MatchString(name) })
}

func moduleHasCaptureDeclarations(mod *Module) bool {
	if mod == nil {
		return false
	}
	if mod.Capture.HasCaptureWork() {
		return true
	}
	if mod.Config == nil {
		return false
	}
	for _, set := range mod.Config.Sets {
		for _, generation := range set.Generations {
			if generation.Capture.HasCaptureWork() {
				return true
			}
		}
	}
	return false
}

// SavesSettings says whether a capture takes any setting for m.
func (m *Module) SavesSettings() bool { return moduleHasCaptureDeclarations(m) }

// ProgramOnHost says whether a program that m names in matches.pathExists is there. It
// starts none. A settings file is no proof, because it stays when the app is removed.
func (m *Module) ProgramOnHost() bool {
	return slices.ContainsFunc(m.Matches.PathExists, func(path string) bool {
		return strings.HasSuffix(strings.ToLower(path), ".exe") && pathExistsOnHost(path)
	})
}

// pathExistsOnHost reports whether a matches.pathExists entry resolves to
// something on this filesystem, after environment expansion.
//
// FindOnHost looks for the expanded path. Versioned install roots can only be expressed as
// wildcards — after-effects pins
// "%ProgramFiles%\Adobe\Adobe After Effects*\Support Files\AfterFX.exe" — and a
// bare Stat on such a pattern can never succeed, so those modules were silently
// undetectable. Glob is existence-checked by definition, so a wildcard that
// resolves to nothing stays unmatched rather than becoming a blanket match.
func pathExistsOnHost(pathPattern string) bool {
	_, found := FindOnHost(config.ExpandVariables(pathPattern))
	return found
}

// FindOnHost gives the first thing on this computer that path names, or path itself when there is none.
// path is expanded. In a name of it, "*" stands for any text, "?" for one character and "[0-9]" for one digit.
// Any other character is itself, as the brackets in "App [x64]". A name that has a wildcard of its own comes first.
func FindOnHost(path string) (found string, exists bool) {
	if _, err := os.Stat(path); err == nil {
		return path, true
	}
	volume := filepath.VolumeName(path) // it can have a "?" of its own
	if found, exists := findBelow(volume, path[len(volume):]); exists {
		return found, true
	}
	return path, false
}

var wildcard = regexp.MustCompile(`[*?]|\[0-9\]`)

// LeadsToShare is safepath.LeadsToShare for a path that FindOnHost takes: it also follows each name that
// a wildcard stands for, and lists no folder on a share. A wildcard can stand for a computer too.
func LeadsToShare(path string) (string, error) {
	volume := filepath.VolumeName(path)
	if share, err := shareBelow(volume, path[len(volume):]); share != "" || err != nil {
		return share, err
	}
	// The search first asks for the path as it is written, and a name can have these characters itself. The
	// list above does not show it in a folder that gives no list. Windows has no name with "*" or "?".
	if runtime.GOOS == "windows" {
		path = volume + strings.NewReplacer("*", "~", "?", "~").Replace(path[len(volume):])
	}
	share, err := safepath.LeadsToShare("", path)
	if errors.Is(err, fs.ErrPermission) {
		err = nil // the system opens nothing there either
	}
	return share, err
}

func shareBelow(start, rest string) (string, error) {
	name, end, found := wildcardName(rest)
	if !found {
		return safepath.LeadsToShare("", start+rest)
	}
	// "~" is in the name of no computer, and a name of Windows can have it. A folder that this person may not
	// open stops the search too, and each name below asks for it again.
	share, err := safepath.LeadsToShare("", start+wildcard.ReplaceAllString(rest, "~"))
	if share != "" || err != nil && !errors.Is(err, fs.ErrPermission) {
		return share, err
	}
	folder := start + rest[:name]
	if share, err = safepath.LeadsToShare("", cmp.Or(folder, ".")); share != "" || err != nil {
		return share, err
	}
	entries, _ := os.ReadDir(cmp.Or(folder, ".")) // what this cannot list, the search cannot list either
	for _, entry := range entries {
		if isNamed(entry.Name(), rest[name:end], runtime.GOOS == "windows") {
			share, err := shareBelow(folder+entry.Name(), rest[end:])
			if errors.Is(err, fs.ErrPermission) {
				continue // the search stops at the same folder, and another name can still be the one
			}
			if err != nil || share != "" {
				return share, err
			}
		}
	}
	return "", nil
}

// wildcardName gives where the first name of rest with a wildcard starts and ends.
func wildcardName(rest string) (name, end int, found bool) {
	first := wildcard.FindStringIndex(rest)
	if first == nil {
		return 0, 0, false
	}
	name, end = first[0], first[1]
	for name > 0 && !os.IsPathSeparator(rest[name-1]) {
		name--
	}
	for end < len(rest) && !os.IsPathSeparator(rest[end]) {
		end++
	}
	return name, end, true
}

// WithoutWildcards gives the folder of path above the first name with a wildcard, which the system could
// not follow. It gives the whole path when no name has one.
func WithoutWildcards(path string) string {
	for wildcard.MatchString(path[len(filepath.VolumeName(path)):]) && filepath.Dir(path) != path {
		path = filepath.Dir(path)
	}
	return path
}

// findBelow gives the first thing whose path is start and then rest, which can have wildcards.
func findBelow(start, rest string) (found string, exists bool) {
	name, end, wild := wildcardName(rest)
	if !wild {
		_, err := os.Stat(start + rest)
		return start + rest, err == nil
	}
	folder := start + rest[:name]
	entries, _ := os.ReadDir(cmp.Or(folder, "."))
	for _, entry := range entries {
		if isNamed(entry.Name(), rest[name:end], runtime.GOOS == "windows") {
			if found, exists := findBelow(folder+entry.Name(), rest[end:]); exists {
				return found, true
			}
		}
	}
	return "", false
}

// isNamed says whether pattern stands for name. Windows takes an upper and a lower case letter as the same.
func isNamed(name, pattern string, anyCase bool) bool {
	if anyCase {
		name, pattern = strings.ToLower(name), strings.ToLower(pattern)
	}
	matched, err := slashpath.Match(strings.NewReplacer("[0-9]", "[0-9]", `\`, `\\`, "[", `\[`).Replace(pattern), name)
	return err == nil && matched
}
