// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

// BootstrapFlags holds the parsed CLI flags for the bootstrap command.
type BootstrapFlags struct {
	// RepoRoot optionally specifies the source of the runtime catalog.
	RepoRoot string
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
}

// BootstrapData is the data payload returned by the bootstrap command. It
// reports the paths created and whether the user PATH was modified.
//
// On Windows, ShimPath is the path of the generated endstate.cmd shim. On
// Unix (linux/darwin), ShimPath is the path of the symlink that points at the
// installed binary, and AddedToPath is always false (the engine never edits
// shell rc files).
type BootstrapData struct {
	InstallPath string `json:"installPath"`
	ShimPath    string `json:"shimPath"`
	AddedToPath bool   `json:"addedToPath"`
	// CatalogInstalled names the runtime data trees copied into the install.
	CatalogInstalled []string `json:"catalogInstalled"`
}

// copyFile copies src to dst, overwriting dst if it exists. The destination is
// created with the default os.Create mode (0666 before umask); callers that
// need the destination to be executable adjust its mode after the copy.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	return out.Close()
}

// catalogDirs are the source trees an install needs in order to resolve config
// modules. Without them a PATH-invoked binary resolves no catalog and capture
// degrades to an app list with no settings — the thing that makes Endstate more
// than a package-list exporter.
var catalogDirs = []string{"modules", "payload", "catalog"}

var publishCatalogTree = os.Rename

// installCatalog refreshes the module catalog inside an install directory from
// sourceRoot. Trees absent at the source are skipped, not an error: a bare
// binary downloaded outside a repo or GUI layout has nothing to copy, and
// bootstrap still succeeds so the shim and PATH entry land.
//
// Returns the names of the trees actually installed.
func installCatalog(sourceRoot, installDir string, extraDirs ...string) ([]string, error) {
	if sourceRoot == "" {
		return nil, nil
	}
	staging, err := os.MkdirTemp(installDir, ".catalog-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(staging)
		}
	}()
	var installed, staged []string
	for _, name := range slices.Concat(catalogDirs, extraDirs) {
		src := filepath.Join(sourceRoot, name)
		info, err := os.Lstat(src)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("runtime tree %s is a symlink", name)
		}
		if os.IsNotExist(err) || (err == nil && !info.IsDir()) {
			continue
		}
		if err != nil {
			return installed, err
		}
		dst := filepath.Join(installDir, name)
		// Re-bootstrapping from an already-installed binary resolves the install
		// itself as the source. Copying a tree onto itself would be destructive,
		// so treat it as already current.
		if destInfo, err := os.Stat(dst); err == nil && os.SameFile(info, destInfo) {
			installed = append(installed, name)
			continue
		}
		// Prepare every tree before replacing any installed data. A failed
		// catalogue copy must leave the previous version usable.
		if err := copyTree(src, filepath.Join(staging, name)); err != nil {
			return nil, err
		}
		staged = append(staged, name)
		installed = append(installed, name)
	}
	var switched []string
	for _, name := range staged {
		dst := filepath.Join(installDir, name)
		previous := filepath.Join(staging, "old-"+name)
		err = os.Rename(dst, previous)
		if err == nil || os.IsNotExist(err) {
			switched = append(switched, name)
			err = publishCatalogTree(filepath.Join(staging, name), dst)
		}
		if err == nil {
			continue
		}
		var recovery error
		for i := len(switched) - 1; i >= 0; i-- {
			id := switched[i]
			target := filepath.Join(installDir, id)
			if e := os.Rename(target, filepath.Join(staging, "new-"+id)); e != nil && !os.IsNotExist(e) {
				recovery = errors.Join(recovery, e)
				continue
			}
			if e := os.Rename(filepath.Join(staging, "old-"+id), target); e != nil && !os.IsNotExist(e) {
				recovery = errors.Join(recovery, e)
			}
		}
		if recovery != nil {
			keep = true
			return nil, fmt.Errorf("catalogue repair needed in %s: %w", staging, errors.Join(err, recovery))
		}
		return nil, err
	}
	return installed, nil
}

// copyTree recursively copies the directory at src to dst.
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(src, path)
		if relErr != nil {
			return relErr
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// A link would be left out of the install and the catalogue would look
			// complete. Release archives and revision sync already refuse links.
			return fmt.Errorf("cannot install %s: links are not supported in the catalogue", path)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		return copyFile(path, target)
	})
}
