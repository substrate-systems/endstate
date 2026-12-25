// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package profilepath

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/gofrs/flock"
	"golang.org/x/sys/unix"
)

const userBin = ".local/bin"

type exposurePaths struct {
	home    string
	profile string
	state   string
	bin     string
}

// Inspect previews changes without creating directories, links, or state.
func Inspect(home, profile, state string) (Result, error) {
	paths, err := validatePaths(home, profile, state)
	if err != nil {
		return Result{}, err
	}
	preview, _, _, err := paths.plan()
	return preview, err
}

// Sync exposes profile executables and removes links that Endstate still owns.
func Sync(home, profile, state string) (Result, error) {
	paths, err := validatePaths(home, profile, state)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(paths.state, 0700); err != nil {
		return Result{}, err
	}
	lockPath, err := safepath.Resolve(paths.state, "profile-path.lock")
	if err != nil {
		return Result{}, err
	}
	lockInfo, err := os.Lstat(lockPath)
	if err == nil && !lockInfo.Mode().IsRegular() {
		return Result{}, errors.New("profile exposure lock must be a regular file")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Result{}, err
	}
	lock := flock.New(lockPath, flock.SetFlag(os.O_CREATE|unix.O_NOFOLLOW|unix.O_NONBLOCK))
	if err := lock.Lock(); err != nil {
		return Result{}, fmt.Errorf("lock profile exposure: %w", err)
	}
	defer lock.Close()

	plan, owned, forgotten, err := paths.plan()
	if err != nil {
		return Result{}, err
	}
	if len(plan.Added)+len(plan.Removed) == 0 {
		if forgotten {
			return plan, paths.writeLedger(owned)
		}
		return plan, nil
	}
	if err := safepath.MkdirParent(paths.home, userBin+"/entry", 0755); err != nil {
		return Result{}, err
	}
	bin, err := os.OpenRoot(paths.bin)
	if err != nil {
		return Result{}, err
	}
	defer bin.Close()

	return paths.apply(bin, plan, owned, forgotten)
}

func validatePaths(home, profile, state string) (exposurePaths, error) {
	if !filepath.IsAbs(home) || !filepath.IsAbs(profile) || !filepath.IsAbs(state) {
		return exposurePaths{}, errors.New("home, profile, and state must be absolute paths")
	}
	paths := exposurePaths{
		home: filepath.Clean(home), profile: filepath.Clean(profile), state: filepath.Clean(state),
		bin: filepath.Join(home, filepath.FromSlash(userBin)),
	}
	if err := safepath.ValidateRoot(paths.home); err != nil {
		return exposurePaths{}, fmt.Errorf("validate home: %w", err)
	}
	// The profile itself is a symlink managed by Nix. Its parent and our write
	// destinations must not resolve through links.
	for _, dir := range []string{paths.bin, filepath.Dir(paths.profile), paths.state} {
		for {
			err := safepath.ValidateRoot(dir)
			if err == nil {
				break
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return exposurePaths{}, err
			}
			dir = filepath.Dir(dir)
		}
	}
	return paths, nil
}

func (paths exposurePaths) plan() (Result, map[string]linkIdentity, bool, error) {
	owned, err := paths.readLedger()
	if err != nil {
		return Result{}, nil, false, err
	}
	profileBin := filepath.Join(paths.profile, "bin")
	entries, err := os.ReadDir(profileBin)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Result{}, nil, false, err
	}
	wanted := make(map[string]bool, len(entries)+len(owned))
	for name := range owned {
		wanted[name] = false
	}
	for _, entry := range entries {
		path := filepath.Join(profileBin, entry.Name())
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Result{}, nil, false, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			continue
		}
		if err := unix.Access(path, unix.X_OK); err != nil {
			if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return Result{}, nil, false, err
		}
		if !validName(entry.Name()) {
			return Result{}, nil, false, fmt.Errorf("invalid executable name %q", entry.Name())
		}
		wanted[entry.Name()] = true
	}
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	slices.Sort(names)
	result := Result{Added: []string{}, Removed: []string{}, Conflicts: []string{}}
	forgotten := false
	for _, name := range names {
		dest := filepath.Join(paths.bin, name)
		info, err := os.Lstat(dest)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Result{}, nil, false, err
		}
		if identity, recorded := owned[name]; recorded {
			if exists && identity.matches(info) {
				if !wanted[name] {
					result.Removed = append(result.Removed, name)
				}
				continue
			}
			delete(owned, name)
			forgotten = true
		}
		if exists {
			result.Conflicts = append(result.Conflicts, name)
		} else if wanted[name] {
			result.Added = append(result.Added, name)
		}
	}
	return result, owned, forgotten, nil
}

func (paths exposurePaths) apply(bin *os.Root, plan Result, owned map[string]linkIdentity, forgotten bool) (Result, error) {
	result := Result{Added: []string{}, Removed: []string{}, Conflicts: plan.Conflicts}
	if len(plan.Added) > 0 {
		staging := ".endstate-" + rand.Text()
		if err := bin.Mkdir(staging, 0700); err != nil {
			return result, err
		}
		defer bin.RemoveAll(staging)
		for _, name := range plan.Added {
			stagedLink := filepath.Join(staging, name)
			if err := bin.Symlink(filepath.Join(paths.profile, "bin", name), stagedLink); err != nil {
				return result, err
			}
			info, err := bin.Lstat(stagedLink)
			if err != nil {
				return result, err
			}
			owned[name] = identityOf(info)
		}
		// Persist ownership before publishing. Linking the staged inode keeps its
		// identity and fails atomically if a user path appeared after inspection.
		if err := paths.writeLedger(owned); err != nil {
			return result, err
		}
		forgotten = false
		for _, name := range plan.Added {
			err := bin.Link(filepath.Join(staging, name), name)
			if errors.Is(err, fs.ErrExist) {
				result.Conflicts = append(result.Conflicts, name)
				delete(owned, name)
				forgotten = true
				continue
			}
			if err != nil {
				return result, err
			}
			result.Added = append(result.Added, name)
		}
	}
	for _, name := range plan.Removed {
		info, err := bin.Lstat(name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return result, err
		}
		if err == nil {
			if owned[name].matches(info) {
				if err := bin.Remove(name); err != nil {
					return result, err
				}
				result.Removed = append(result.Removed, name)
			} else {
				result.Conflicts = append(result.Conflicts, name)
			}
		}
		delete(owned, name)
		forgotten = true
	}
	slices.Sort(result.Conflicts)
	if forgotten {
		return result, paths.writeLedger(owned)
	}
	return result, nil
}
