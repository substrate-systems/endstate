// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/gofrs/flock"
)

// BeginPreviewWithBoundary opens the config restore store for reading only,
// so a revert preview can list what a revert would undo. Unlike
// BeginLiveWithBoundary it creates no store directory and no lock file, runs no
// recovery and rewrites no target. It holds a shared lock, which waits for a
// live restore or revert and lets other previews run. A state directory with no
// store yields a guard with no history. The guard serves the read-only
// methods; every mutating method refuses it.
func BeginPreviewWithBoundary(
	ctx context.Context,
	stateDir string,
	registry RegistryMutator,
	boundary HostBoundary,
) (*Guard, error) {
	ctx = withHostBoundary(ctx, boundary)
	if ctx == nil {
		return nil, fmt.Errorf("config restore preview context is nil")
	}
	if stateDir == "" || !filepath.IsAbs(stateDir) || filepath.Clean(stateDir) != stateDir {
		return nil, fmt.Errorf("state directory must be a clean absolute path")
	}
	if err := validateHostIO(ctx, stateDir); err != nil {
		return nil, fmt.Errorf("validate state directory boundary: %w", err)
	}
	configRoot := filepath.Join(stateDir, "config-restore")
	storeRoot := filepath.Join(configRoot, "v1")
	guard := &Guard{
		desktop: desktopsettings.Backend(ctx), holdsRecords: holdsRecords(ctx), preview: true, registry: registry, boundary: boundary,
		storeRoot: storeRoot, transactions: filepath.Join(storeRoot, "transactions"),
		legacyMembers: filepath.Join(storeRoot, "legacy-members"), legacyReverts: filepath.Join(storeRoot, "legacy-reverts"),
		legacyRevertWork: filepath.Join(storeRoot, "legacy-revert-work"),
	}
	for _, path := range []string{configRoot, storeRoot} {
		if boundary != nil {
			if err := boundary.ValidateFilesystemTarget(path); err != nil {
				return nil, err
			}
		}
		if err := rejectExistingTargetLinks(path); err != nil {
			return nil, err
		}
	}
	if _, err := os.Lstat(storeRoot); os.IsNotExist(err) {
		// No store was ever created, so there is no history and nothing to lock.
		guard.storeAbsent = true
		return guard, nil
	} else if err != nil {
		return nil, fmt.Errorf("inspect config restore store: %w", err)
	}

	lockPath := filepath.Join(configRoot, "mutation.lock")
	if err := validateBoundaryHostIO(boundary, lockPath); err != nil {
		return nil, fmt.Errorf("validate config mutation lock boundary: %w", err)
	}
	if err := validateMutationLockPath(lockPath, true); err != nil {
		return nil, fmt.Errorf("validate config mutation lock: %w", err)
	}
	if _, err := os.Lstat(lockPath); os.IsNotExist(err) {
		// A store without its lock file has no running writer; opening the
		// shared lock would create the file.
		return guard, guard.takeStoppedRestores(ctx)
	}
	processLock := flock.New(lockPath)
	locked, err := processLock.TryRLockContext(ctx, configMutationLockPoll)
	if err != nil {
		return nil, fmt.Errorf("acquire config mutation lock: %w", err)
	}
	if !locked {
		return nil, fmt.Errorf("acquire config mutation lock: lock unavailable")
	}
	if err := validateMutationLockPath(lockPath, false); err != nil {
		_ = processLock.Unlock()
		return nil, fmt.Errorf("validate acquired config mutation lock: %w", err)
	}
	guard.lock = processLock
	if err := guard.takeStoppedRestores(ctx); err != nil {
		_ = processLock.Unlock()
		return nil, err
	}
	return guard, nil
}
