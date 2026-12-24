// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
)

// RestoreCopy implements the copy restore strategy. It handles both file and
// directory copy, with exclude glob matching, up-to-date detection and backup.
func RestoreCopy(entry RestoreAction, source, target string, opts RestoreOptions) (*RestoreResult, error) {
	result := &RestoreResult{
		Source: source,
		Target: target,
	}
	boundary := targetBoundary(opts)

	// Check source exists.
	srcInfo, err := boundary.stat("source-stat", source)
	if err != nil {
		if os.IsNotExist(err) {
			result.Status = "failed"
			result.Error = requiredSourceMissingMessage
			return result, nil
		}
		return nil, err
	}

	if srcInfo.IsDir() {
		return restoreCopyDir(entry, source, target, opts)
	}
	return restoreCopyFile(entry, source, target, opts)
}

// restoreCopyFile copies a single file from source to target.
func restoreCopyFile(entry RestoreAction, source, target string, opts RestoreOptions) (*RestoreResult, error) {
	result := &RestoreResult{
		Source: source,
		Target: target,
	}
	boundary := targetBoundary(opts)

	// Up-to-date detection via hash comparison.
	upToDate, err := isUpToDateWithBoundary(source, target, boundary)
	if err == nil && upToDate {
		result.Status = "skipped_up_to_date"
		return result, nil
	}
	if err != nil && opts.ValidationContext != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("target snapshot failed: %v", err)
		return result, nil
	}

	// The write refuses such a source too. A preview says it, and a run says it before it
	// records and backs up anything.
	if _, err := boundary.regularSource(source); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("copy failed: %v", err)
		return result, nil
	}

	// Dry-run: report what would happen.
	if opts.DryRun {
		result.Status = "restored"
		return result, nil
	}
	finished, ok := beginFileWrite(entry, target, result, opts)
	if !ok {
		return result, nil
	}

	// Ensure target directory exists.
	targetDir := filepath.Dir(target)
	if err := boundary.mkdirAll("target-directory-mkdir", targetDir, 0755); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("cannot create target directory: %v", err)
		return result, nil
	}

	// Copy file.
	if err := boundary.atomicCopy("target-atomic-copy", source, target); err != nil {
		result.Status = "failed"
		result.Error = writeFailure("copy failed", err, target)
		return result, nil
	}
	finished()

	result.Status = "restored"
	return result, nil
}

// restoreCopyDir copies a directory tree from source to target, supporting
// exclude patterns. A file that a program holds open does not stop the others, but the
// entry then failed and names it.
func restoreCopyDir(entry RestoreAction, source, target string, opts RestoreOptions) (*RestoreResult, error) {
	result := &RestoreResult{
		Source: source,
		Target: target,
	}
	boundary := targetBoundary(opts)
	excludePatterns := entry.Exclude
	excludeFunc := func(relPath string) bool {
		return isPathExcluded(relPath, excludePatterns)
	}
	if err := validateRestoreCopyTreeWithBoundary(source, target, excludeFunc, boundary); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("unsafe directory copy: %v", err)
		return result, nil
	}
	upToDate, err := isCopyDirectoryUpToDate(source, target, excludeFunc, boundary)
	if err == nil && upToDate {
		result.Status = "skipped_up_to_date"
		return result, nil
	}
	if err != nil && opts.ValidationContext != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("target snapshot failed: %v", err)
		return result, nil
	}

	// Dry-run: report what would happen.
	if opts.DryRun {
		result.Status = "restored"
		return result, nil
	}
	finished, ok := beginFileWrite(entry, target, result, opts)
	if !ok {
		return result, nil
	}

	// Ensure target directory exists.
	if err := boundary.mkdirAll("target-directory-mkdir", target, 0755); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("cannot create target directory: %v", err)
		return result, nil
	}

	// Walk source and copy.
	var open []string
	written := false
	err = walkTreeWithBoundary(source, boundary, "copy", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := boundary.authorizeIO("copy-source-member", path); err != nil {
			return err
		}
		if isLinkOrReparse(info) {
			return fmt.Errorf("source path member is a link or reparse point")
		}

		relPath, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}

		if relPath == "." {
			return nil
		}

		// Check excludes.
		if len(excludePatterns) > 0 && excludeFunc(relPath) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		destPath := filepath.Join(target, relPath)
		if err := ValidateFilesystemTarget(destPath); err != nil {
			return err
		}

		if info.IsDir() {
			return boundary.mkdirAll("copy-target-member-mkdir", destPath, info.Mode())
		}

		if err := boundary.atomicCopy("copy-target-member", path, destPath); err != nil {
			if !heldOpen(err, destPath) {
				return err
			}
			if same, err := isUpToDateWithBoundary(path, destPath, boundary); err != nil || !same {
				open = append(open, filepath.ToSlash(relPath))
			}
			return nil
		}
		written = true
		return nil
	})

	if err != nil || len(open) > 0 {
		result.Status = "failed"
		switch {
		case err == nil && written:
			result.Error = openFiles(open) + othersStay
		case err == nil:
			result.Error = openFiles(open)
		case len(open) > 0:
			result.Error = fmt.Sprintf("directory copy failed: %v. %s", err, openFiles(open))
		default:
			result.Error = fmt.Sprintf("directory copy failed: %v", err)
		}
		return result, nil
	}
	finished()

	result.Status = "restored"
	return result, nil
}

var errCopyDirectoryNotUpToDate = errors.New("copy directory is not up to date")

// isCopyDirectoryUpToDate compares the source projection copied by
// restoreCopyDir with the target. Copy is an overlay operation, so target-only
// members do not make the directory stale.
func isCopyDirectoryUpToDate(source, target string, exclude func(string) bool, boundary legacyValidationBoundary) (bool, error) {
	targetInfo, err := boundary.lstat("copy-up-to-date-target-root-lstat", target)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !targetInfo.IsDir() || isLinkOrReparse(targetInfo) {
		return false, nil
	}

	err = walkTreeWithBoundary(source, boundary, "copy-up-to-date", func(sourcePath string, sourceInfo os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if isLinkOrReparse(sourceInfo) {
			return fmt.Errorf("source path member is a link or reparse point")
		}
		relative, err := filepath.Rel(source, sourcePath)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if exclude != nil && exclude(relative) {
			if sourceInfo.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		targetPath := filepath.Join(target, relative)
		targetInfo, err := boundary.lstat("copy-up-to-date-target-member-lstat", targetPath)
		if os.IsNotExist(err) {
			return errCopyDirectoryNotUpToDate
		}
		if err != nil {
			return err
		}
		if isLinkOrReparse(targetInfo) || sourceInfo.IsDir() != targetInfo.IsDir() {
			return errCopyDirectoryNotUpToDate
		}
		if sourceInfo.IsDir() {
			return nil
		}
		if !sourceInfo.Mode().IsRegular() || !targetInfo.Mode().IsRegular() {
			return errCopyDirectoryNotUpToDate
		}
		sourceData, _, err := boundary.readRegularFile("copy-up-to-date-source-member-read", sourcePath)
		if err != nil {
			return err
		}
		targetData, _, err := boundary.readRegularFile("copy-up-to-date-target-member-read", targetPath)
		if err != nil {
			return err
		}
		if !bytes.Equal(sourceData, targetData) {
			return errCopyDirectoryNotUpToDate
		}
		return nil
	})
	if errors.Is(err, errCopyDirectoryNotUpToDate) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func validateRestoreCopyTree(source, target string, exclude func(string) bool) error {
	if err := ValidateFilesystemTarget(target); err != nil {
		return err
	}
	return filepath.Walk(source, func(sourcePath string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if isLinkOrReparse(info) {
			return fmt.Errorf("source path component %q is a link or reparse point", sourcePath)
		}
		relative, err := filepath.Rel(source, sourcePath)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if exclude != nil && exclude(relative) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("source path component %q is not a regular file", sourcePath)
		}
		return ValidateFilesystemTarget(filepath.Join(target, relative))
	})
}

func validateRestoreCopyTreeWithBoundary(source, target string, exclude func(string) bool, boundary legacyValidationBoundary) error {
	if boundary.context == nil {
		return validateRestoreCopyTree(source, target, exclude)
	}
	if err := boundary.authorizeIO("copy-tree-target", target); err != nil {
		return err
	}
	if err := boundary.authorizeIO("copy-tree-source-root", source); err != nil {
		return err
	}
	return walkTreeWithBoundary(source, boundary, "copy-preflight", func(sourcePath string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := boundary.authorizeIO("copy-tree-source-member", sourcePath); err != nil {
			return err
		}
		if isLinkOrReparse(info) {
			return fmt.Errorf("source path component is a link or reparse point")
		}
		relative, err := filepath.Rel(source, sourcePath)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if exclude != nil && exclude(relative) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return boundary.authorizeIO("copy-tree-target-member", filepath.Join(target, relative))
	})
}

// isPathExcluded checks a restore member with the exact production matcher
// used by capture so wildcard directory semantics cannot drift by direction.
func isPathExcluded(relPath string, patterns []string) bool {
	for _, pattern := range patterns {
		matched, err := bundle.ConfigPathMatchesExcludeGlob(relPath, pattern)
		if err == nil && matched {
			return true
		}
	}

	return false
}
