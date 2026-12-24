// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

// ResolveRepoRoot returns the absolute path to the Endstate repo root.
//
// Resolution order:
//  1. ENDSTATE_ROOT environment variable (if set and non-empty).
//  2. Walk up from the directory containing the running executable, looking for
//     ".release-please-manifest.json" — the repo root is the directory that
//     contains it. This identifies a repo checkout.
//  3. Walk up again looking for a "modules/apps" or "catalog/packages"
//     directory. These identify an installed layout without a repo marker.
//  4. If no source produces a result, returns an empty string and the caller
//     must handle the missing-root case.
func ResolveRepoRoot() string {
	root, _ := resolveRepoRoot()
	return root
}

// resolveRepoRoot also reports whether the root comes from an installed catalog.
func resolveRepoRoot() (string, bool) {
	if root := os.Getenv("ENDSTATE_ROOT"); root != "" {
		return root, false
	}

	exe, err := os.Executable()
	if err != nil {
		return "", false
	}

	// Resolve symlinks so we start from the real binary location.
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", false
	}
	return rootOf(exe)
}

// rootOf is the root that the engine exe finds without ENDSTATE_ROOT.
func rootOf(exe string) (root string, installed bool) {
	start := filepath.Dir(exe)

	if root := walkUpFor(start, func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, ".release-please-manifest.json"))
		return err == nil
	}); root != "" {
		return root, false
	}

	// Installed layout: no repo marker exists, because bootstrap does not write
	// one. Fall back to the catalog itself — an install that carries modules is
	// a usable root. From <install>\bin\lib\endstate.exe this resolves <install>\bin.
	//
	// Ordering is deliberate: this runs only where the marker walk already
	// returned nothing, so a repo checkout and an ENDSTATE_ROOT override both
	// still win and existing behaviour is unchanged. Without this step a
	// PATH-invoked binary resolves no root at all, and capture silently emits an
	// app-list-only manifest with none of the config modules that are the point.
	root = walkUpFor(start, hasInstalledCatalog)
	return root, root != ""
}

func hasInstalledCatalog(dir string) bool {
	for _, relative := range []string{filepath.Join("modules", "apps"), filepath.Join("catalog", "packages")} {
		info, err := os.Stat(filepath.Join(dir, relative))
		if err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// walkUpFor returns the nearest ancestor of start (inclusive) satisfying match,
// or "" if the filesystem root is reached without a hit.
func walkUpFor(start string, match func(dir string) bool) string {
	dir := start
	for {
		if match(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// StateRoot returns the directory Endstate writes run state into: backups, the
// restore journal, and state.json.
//
// ENDSTATE_STATE_ROOT overrides the location for callers that supply their own
// writable directory. Source checkouts, ENDSTATE_ROOT overrides, and Windows
// installs otherwise use root/state. Unix installs use the user state directory
// so the installed catalog can be read-only.
//
// Returns an empty string if no state location can be determined.
func StateRoot() string {
	return resolveStateRoot(os.Getenv("ENDSTATE_STATE_ROOT"), os.Getenv("XDG_STATE_HOME"))
}

// DefaultStateRoot returns the state root a process computes when its
// environment carries neither ENDSTATE_STATE_ROOT nor XDG_STATE_HOME. A native
// scheduler starts a scheduled run in such an environment, so a state root that
// differs from this value must travel in the registered command.
func DefaultStateRoot() string {
	return resolveStateRoot("", "")
}

// StateRootOfRun is the state root of `exe schedule run --root <root>` as a native scheduler starts it. An
// engine alone, without a catalog, has the root "".
func StateRootOfRun(exe, root string) string {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if own, installed := rootOf(exe); root == "" || filepath.Clean(root) == own {
		if state := stateRootOfEngine(own, installed, ""); state != "" {
			return state
		}
	}
	return filepath.Join(root, "state")
}

func resolveStateRoot(override, xdgStateHome string) string {
	if override != "" {
		return override
	}
	root, installed := resolveRepoRoot()
	return stateRootOfEngine(root, installed, xdgStateHome)
}

// stateRootOfEngine is the state root of an engine that found root by itself, or found none.
func stateRootOfEngine(root string, installed bool, xdgStateHome string) string {
	if root != "" && (!installed || runtime.GOOS == "windows") {
		return filepath.Join(root, "state")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return stateRootFor(runtime.GOOS, home, xdgStateHome)
}

// stateRootFor computes the user-scoped state directory for the given OS.
// Separators are written for the target OS so the result is host-independent
// and unit-testable from any platform.
func stateRootFor(goos, home, xdgStateHome string) string {
	switch goos {
	case "windows":
		return home + `\AppData\Local\Endstate\state`
	case "darwin":
		return home + "/Library/Application Support/Endstate/state"
	default:
		base := absoluteXDGRoot(xdgStateHome)
		if base == "" {
			base = home + "/.local/state"
		}
		return base + "/endstate"
	}
}

// ProfileDir returns the path to the Endstate profiles directory for the host
// platform. On Windows this is <home>\Documents\Endstate\Profiles; on Linux it
// follows the XDG Base Directory specification; on macOS it uses Application
// Support. Returns an empty string if the home directory cannot be determined.
func ProfileDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return profileDirFor(runtime.GOOS, home, os.Getenv("XDG_DATA_HOME"))
}

// profileDirFor computes the profiles directory for the given OS. Path
// separators are written explicitly for the target OS so the result is
// host-independent and unit-testable from any platform. The Windows path is
// unchanged from the historical Documents location.
func profileDirFor(goos, home, xdgDataHome string) string {
	switch goos {
	case "windows":
		return home + `\Documents\Endstate\Profiles`
	case "darwin":
		return home + "/Library/Application Support/Endstate/Profiles"
	default: // linux and other unix-likes
		base := absoluteXDGRoot(xdgDataHome)
		if base == "" {
			base = home + "/.local/share"
		}
		return base + "/endstate/profiles"
	}
}

// windowsEnvVarPattern matches %VAR_NAME% style variable references.
var windowsEnvVarPattern = regexp.MustCompile(`%([^%]+)%`)

// ExpandWindowsEnvVars replaces every %VAR% occurrence in s with the value of
// the corresponding environment variable. Unknown variables are left as-is
// (matching cmd.exe behaviour).
func ExpandWindowsEnvVars(s string) string {
	return windowsEnvVarPattern.ReplaceAllStringFunc(s, func(match string) string {
		// Strip the surrounding percent signs.
		name := match[1 : len(match)-1]
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		return match
	})
}

// ExpandEnvVars expands environment-variable references in s using the host
// platform's convention: %VAR% on Windows, $VAR / ${VAR} elsewhere. On Windows
// it is identical to ExpandWindowsEnvVars.
func ExpandEnvVars(s string) string {
	return expandEnvVarsFor(runtime.GOOS, s)
}

// expandEnvVarsFor expands environment variables in s for the given OS. Split
// from ExpandEnvVars so platform behavior is unit-testable from any host.
func expandEnvVarsFor(goos, s string) string {
	if goos == "windows" {
		return ExpandWindowsEnvVars(s)
	}
	return os.ExpandEnv(s)
}

// UserDir returns the folder for the few files that every run of one user must find:
// a run from the terminal, from the app and from the scheduler. Their environments
// differ, so no setting moves it, not ENDSTATE_STATE_ROOT and no XDG variable.
//
// Returns an empty string if the home folder is unknown.
func UserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return userDirFor(runtime.GOOS, home, os.Getenv("LOCALAPPDATA"))
}

// userDirFor writes separators for the target OS, as stateRootFor does.
func userDirFor(goos, home, localAppData string) string {
	if goos != "windows" {
		return home + "/.local/share/endstate"
	}
	if localAppData == "" {
		localAppData = home + `\AppData\Local`
	}
	return localAppData + `\Endstate`
}
