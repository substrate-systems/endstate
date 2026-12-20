// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// RevertBackup keeps a copy of every file or directory that a revert is about
// to replace or delete, in one folder per revert run. A revert undoes a restore
// with the target as it is now, which may hold edits made after the restore, so
// it keeps the same promise as the restore itself: nothing is overwritten
// without a backup.
type RevertBackup struct {
	dir     string
	context *validationmode.Context
	saved   bool
}

// NewRevertBackup returns a backup that writes under dir. The folder is created
// when the first target is saved, so a revert that replaces nothing leaves none.
func NewRevertBackup(dir string, context *validationmode.Context) (*RevertBackup, error) {
	if dir == "" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil, fmt.Errorf("revert backup folder must be a clean absolute path")
	}
	return &RevertBackup{dir: dir, context: context}, nil
}

// Dir is the folder that holds the copies.
func (b *RevertBackup) Dir() string { return b.dir }

// Saved reports whether any copy was written.
func (b *RevertBackup) Saved() bool { return b != nil && b.saved }

// Save copies the file or directory at target into the backup folder. A target
// that does not exist has nothing to keep. A link is refused, as the revert
// refuses to replace one.
func (b *RevertBackup) Save(target string) error {
	if b == nil {
		return fmt.Errorf("a revert backup is required before a target is replaced")
	}
	boundary := legacyValidationBoundary{context: b.context, backupDir: b.dir}
	info, err := boundary.lstat("revert-backup-source-lstat", target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect revert target for backup: %w", err)
	}
	if isLinkOrReparse(info) {
		return fmt.Errorf("revert target %q is a link and cannot be backed up", target)
	}
	if _, err := CreateBackupWithValidation(target, b.dir, b.context); err != nil {
		return fmt.Errorf("back up revert target %q: %w", target, err)
	}
	b.saved = true
	return nil
}

// SaveRecord keeps content that describes a target which is not a file, such as
// a registry value or a desktop setting, grouped by the target's identity. The
// first copy of a name keeps the plain path; a later copy of the same identity
// and name goes into its own action-NNNNNN folder, as CreateBackup does for
// files, so no copy overwrites another.
func (b *RevertBackup) SaveRecord(identity, name string, content []byte) error {
	if b == nil {
		return fmt.Errorf("a revert backup is required before a target is replaced")
	}
	hash := sha256.Sum256([]byte(identity))
	dir := filepath.Join(b.dir, hex.EncodeToString(hash[:]))
	boundary := legacyValidationBoundary{context: b.context, backupDir: b.dir}
	if err := boundary.mkdirAll("revert-backup-record-mkdir", dir, 0o755); err != nil {
		return fmt.Errorf("create revert backup folder: %w", err)
	}
	dest := filepath.Join(dir, name)
	if _, err := boundary.lstat("revert-backup-record-lstat", dest); err == nil {
		for ordinal := 1; ; ordinal++ {
			actionDir := filepath.Join(dir, fmt.Sprintf("action-%06d", ordinal))
			if err := boundary.mkdir("revert-backup-record-action-mkdir", actionDir, 0o755); os.IsExist(err) {
				continue
			} else if err != nil {
				return fmt.Errorf("allocate unique revert backup folder: %w", err)
			}
			dest = filepath.Join(actionDir, name)
			break
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect revert backup record: %w", err)
	}
	if err := boundary.writeFile("revert-backup-record-write", dest, content, 0o600); err != nil {
		return fmt.Errorf("write revert backup record: %w", err)
	}
	b.saved = true
	return nil
}
