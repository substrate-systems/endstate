// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// ComputeFileHash returns the hex-encoded SHA256 hash of the file at path.
func ComputeFileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("cannot open file for hashing: %w", err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("error reading file for hash: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// IsUpToDate compares SHA256 hashes of source and target files. Returns true
// if both files exist and have identical content.
func IsUpToDate(sourcePath, targetPath string) (bool, error) {
	// If target doesn't exist, it's not up-to-date.
	if _, err := os.Stat(targetPath); os.IsNotExist(err) {
		return false, nil
	}

	sourceHash, err := ComputeFileHash(sourcePath)
	if err != nil {
		return false, err
	}

	targetHash, err := ComputeFileHash(targetPath)
	if err != nil {
		return false, err
	}

	return sourceHash == targetHash, nil
}

// CreateBackup copies the target file or directory to backupDir, organised
// by SHA256 hash of the target path. Returns the path where the backup was
// stored.
func CreateBackup(targetPath, backupDir string) (string, error) {
	return CreateBackupWithValidation(targetPath, backupDir, nil)
}

func isUpToDateWithBoundary(sourcePath, targetPath string, boundary legacyValidationBoundary) (bool, error) {
	if boundary.context == nil {
		return IsUpToDate(sourcePath, targetPath)
	}
	if _, err := boundary.stat("target-up-to-date-stat", targetPath); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	sourceData, err := boundary.readFile("source-up-to-date-read", sourcePath)
	if err != nil {
		return false, err
	}
	targetData, err := boundary.readFile("target-up-to-date-read", targetPath)
	if err != nil {
		return false, err
	}
	sourceHash := sha256.Sum256(sourceData)
	targetHash := sha256.Sum256(targetData)
	return sourceHash == targetHash, nil
}

// CreateBackupWithValidation is CreateBackup. It returns after the copy is on the disk, with
// each folder entry that leads to it. In validation mode it authorizes every operation again.
func CreateBackupWithValidation(targetPath, backupDir string, context *validationmode.Context) (string, error) {
	boundary := legacyValidationBoundary{context: context, backupDir: backupDir}
	if err := boundary.authorizeBackupDir(backupDir); err != nil {
		return "", err
	}
	if err := boundary.refuseFolderAround(targetPath, backupDir); err != nil {
		return "", err
	}
	pathHash := sha256.Sum256([]byte(targetPath))
	subDir := hex.EncodeToString(pathHash[:])
	backupDest := filepath.Join(backupDir, subDir)
	if err := boundary.mkdirAllDurable("backup-destination-mkdir", backupDest, 0o755); err != nil {
		return "", fmt.Errorf("cannot create backup directory: %w", err)
	}
	info, err := boundary.stat("backup-source-stat", targetPath)
	if err != nil {
		return "", fmt.Errorf("cannot stat target for backup: %w", err)
	}
	baseName := filepath.Base(targetPath)
	dest := filepath.Join(backupDest, baseName)
	if _, err := boundary.lstat("backup-destination-lstat", dest); err == nil {
		for ordinal := 1; ; ordinal++ {
			actionDir := filepath.Join(backupDest, fmt.Sprintf("action-%06d", ordinal))
			if err := boundary.mkdir("backup-action-directory-mkdir", actionDir, 0o755); os.IsExist(err) {
				continue
			} else if err != nil {
				return "", fmt.Errorf("allocate unique backup directory: %w", err)
			}
			dest = filepath.Join(actionDir, baseName)
			break
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect backup destination: %w", err)
	}
	if info.IsDir() {
		if err := copyDirRecursiveWithBoundary(targetPath, dest, nil, boundary, "backup"); err != nil {
			return "", fmt.Errorf("backup directory copy failed: %w", err)
		}
	} else if err := boundary.atomicCopy("backup-atomic-copy", targetPath, dest); err != nil {
		return "", fmt.Errorf("backup file copy failed: %w", err)
	}
	if err := syncCopy(dest, backupDest); err != nil {
		return "", fmt.Errorf("sync backup: %w", err)
	}
	return dest, nil
}

// refuseFolderAround refuses a folder that contains backupDir, before anything is written: the copy
// would be a part of what it copies.
func (boundary legacyValidationBoundary) refuseFolderAround(target, backupDir string) error {
	info, err := boundary.stat("backup-around-stat", target)
	if err != nil || !info.IsDir() {
		return nil // the backup itself reports the error
	}
	folder := filepath.Clean(backupDir)
	for {
		if resolved, err := filepath.EvalSymlinks(folder); err == nil {
			folder = resolved
			break
		}
		if folder == filepath.Dir(folder) {
			break
		}
		folder = filepath.Dir(folder)
	}
	for ; ; folder = filepath.Dir(folder) {
		if above, err := os.Stat(folder); err == nil && os.SameFile(above, info) {
			return fmt.Errorf("this folder contains the folder where Endstate keeps its state, so Endstate cannot keep a copy of it")
		}
		if folder == filepath.Dir(folder) {
			return nil
		}
	}
}

// copyFile copies a single file from src to dst, creating parent directories
// as needed.
func copyFile(src, dst string) error {
	return atomicRestoreCopy("", src, dst)
}

// copyDirRecursive copies a directory tree from src to dst. If exclude is
// non-nil, paths matching the exclude checker are skipped. Returns a list of
// warnings (e.g. for locked files) and an error if a non-recoverable issue
// occurs. A link is copied as a link, except on Windows, where most accounts may
// not make one.
func copyDirRecursive(src, dst string, exclude func(relPath string) bool) error {
	var folders folderModes
	err := filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		if relPath == "." {
			return folders.make(dst, info)
		}

		if exclude != nil && exclude(relPath) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		destPath := filepath.Join(dst, relPath)

		if info.IsDir() && !isLinkOrReparse(info) {
			return folders.make(destPath, info)
		}
		if isLinkOrReparse(info) && runtime.GOOS != "windows" {
			text, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(text, destPath)
		}
		if isLinkOrReparse(info) || !info.Mode().IsRegular() {
			return &safepath.UnsupportedPathError{Path: path, Info: info}
		}
		return copyFile(path, destPath)
	})
	if err != nil {
		return err
	}
	return folders.apply()
}

// folderModes gives the folders of a copy the modes of the original after their content is
// there, because a folder that may not be written could not be filled.
type folderModes []struct {
	path string
	mode os.FileMode
}

func (f *folderModes) make(path string, original os.FileInfo) error {
	mode := original.Mode().Perm()
	*f = append(*f, struct {
		path string
		mode os.FileMode
	}{path, mode})
	return os.MkdirAll(path, mode|0o700)
}

func (f folderModes) apply() error {
	if runtime.GOOS == "windows" {
		// The mode is only the read-only attribute there, which would make the removal of the
		// copy fail.
		return nil
	}
	for _, folder := range slices.Backward(f) {
		if err := os.Chmod(folder.path, folder.mode); err != nil {
			return err
		}
	}
	return nil
}

func copyDirRecursiveWithBoundary(
	src, dst string,
	exclude func(relPath string) bool,
	boundary legacyValidationBoundary,
	operation string,
) error {
	if boundary.context == nil {
		return copyDirRecursive(src, dst, exclude)
	}
	if err := boundary.authorizeIO(operation+"-walk-root", src); err != nil {
		return err
	}
	return walkTreeWithBoundary(src, boundary, operation, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := boundary.authorizeIO(operation+"-source-member", path); err != nil {
			return err
		}
		if isLinkOrReparse(info) {
			return fmt.Errorf("restore source member is a link or reparse point")
		}
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return boundary.mkdirAll(operation+"-destination-root-mkdir", dst, 0o755)
		}
		if exclude != nil && exclude(relPath) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		destPath := filepath.Join(dst, relPath)
		if info.IsDir() {
			return boundary.mkdirAll(operation+"-destination-member-mkdir", destPath, info.Mode())
		}
		return boundary.atomicCopy(operation+"-member-atomic-copy", path, destPath)
	})
}
