// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// RunBootstrap installs the running binary to the user-local Endstate
// directory with its runtime catalog and creates a symlink on the user PATH.
func RunBootstrap(flags BootstrapFlags) (interface{}, *envelope.Error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to determine home directory: %s", err.Error()),
		)
	}

	dataHome, err := config.ResolveEnginePath("${xdg.data}", config.PathEnvironment{
		GOOS: runtime.GOOS, Home: home, Env: map[string]string{"XDG_DATA_HOME": os.Getenv("XDG_DATA_HOME")},
	})
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to resolve the user data directory: %s", err.Error()),
		)
	}
	installDir := filepath.Join(dataHome, "endstate", "bin")
	libDir := filepath.Join(installDir, "lib")

	binDir := filepath.Join(home, ".local", "bin")
	shimPath := filepath.Join(binDir, "endstate")
	destBinary := filepath.Join(libDir, "endstate")
	// Never replace a different installation or a caller-owned executable.
	if _, e := os.Lstat(shimPath); !os.IsNotExist(e) {
		target, err := os.Readlink(shimPath)
		if err != nil || filepath.Clean(target) != destBinary {
			return nil, envelope.NewError(envelope.ErrInstallFailed, "The user bin directory already has another endstate command. Move it before bootstrap.")
		}
	}

	// Create directories.
	if err := os.MkdirAll(libDir, 0755); err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to create install directory: %s", err.Error()),
		)
	}

	// Get the path of the currently running binary.
	exePath, err := os.Executable()
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to determine executable path: %s", err.Error()),
		)
	}

	// Resolve symlinks to get the real path.
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to resolve executable path: %s", err.Error()),
		)
	}

	sourceRoot := flags.RepoRoot
	if sourceRoot == "" {
		sourceRoot = config.ResolveRepoRoot()
	}
	if err := verifyDistribution(sourceRoot, exePath); err != nil {
		return nil, envelope.NewError(envelope.ErrArtifactVersionMismatch, "The executable and runtime catalogue do not match. Extract the complete release archive and try again.")
	}
	catalogInstalled, err := installCatalog(sourceRoot, installDir, "bundles")
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to install runtime catalog: %s", err.Error()),
		)
	}

	// Copy binary to lib/endstate. If the running binary already resolves to
	// the install target (a re-bootstrap of the installed copy), skip the copy
	// rather than truncating the binary we are executing.
	resolvedDest, derr := filepath.EvalSymlinks(destBinary)
	selfCopy := derr == nil && resolvedDest == exePath
	if selfCopy {
		err = os.Chmod(destBinary, 0755)
	} else {
		err = safepath.AtomicCopyFile(exePath, destBinary, 0755)
	}
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to install binary: %s", err.Error()),
		)
	}

	// Create/re-point the symlink at $HOME/.local/bin/endstate.
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to create bin directory: %s", err.Error()),
		)
	}

	// Rename over the previous shim so callers always have a runnable path.
	shimTempDir, err := os.MkdirTemp(binDir, ".endstate-")
	if err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, fmt.Sprintf("Failed to stage symlink: %s", err))
	}
	defer os.RemoveAll(shimTempDir)
	shimTempPath := filepath.Join(shimTempDir, "endstate")
	if err := os.Symlink(destBinary, shimTempPath); err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to create symlink: %s", err.Error()),
		)
	}
	if err := os.Rename(shimTempPath, shimPath); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, fmt.Sprintf("Failed to replace symlink: %s", err))
	}

	// Never edit PATH or shell rc files on Unix. If the symlink directory is
	// not already on PATH, surface a one-line hint to stderr so the human
	// message helps without changing the JSON payload shape.
	if !isInUserPath(binDir) {
		fmt.Fprintf(os.Stderr, "Hint: add %s to your PATH to run `endstate` directly.\n", binDir)
	}

	return &BootstrapData{
		InstallPath:      installDir,
		ShimPath:         shimPath,
		CatalogInstalled: catalogInstalled,
	}, nil
}

// isInUserPath checks whether dir is present in the current PATH environment
// variable.
func isInUserPath(dir string) bool {
	pathEnv := os.Getenv("PATH")
	normalised := filepath.Clean(dir)

	for _, entry := range filepath.SplitList(pathEnv) {
		if filepath.Clean(entry) == normalised {
			return true
		}
	}
	return false
}

// A bare executable or checkout has no archive seal. Check a packaged set
// once at bootstrap, before replacing any installed file.
func verifyDistribution(root, exe string) error {
	if root == "" {
		return nil
	}
	const seal = "catalog/runtime.sha256"
	expected, _, err := safepath.ReadRegularFileBounded(filepath.Join(root, seal), 128)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	paths := []string{"endstate"}
	for _, name := range []string{"modules", "catalog", "bundles"} {
		err := filepath.Walk(filepath.Join(root, name), func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("invalid distribution resource")
			}
			if rel != seal {
				paths = append(paths, rel)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(paths)
	sum := sha256.New()
	for _, rel := range paths {
		path := filepath.Join(root, rel)
		if rel == "endstate" {
			path = exe
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%x  %s\n", hash.Sum(nil), rel)
	}
	if fmt.Sprintf("%x", sum.Sum(nil)) != strings.TrimSpace(string(expected)) {
		return fmt.Errorf("mismatched distribution")
	}
	return nil
}
