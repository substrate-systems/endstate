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
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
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
	if err == nil && (upToDate || savesAsTheSame(entry, source, target, boundary)) {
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
	if errors.Is(err, safepath.ErrNotOrdinary) { // the target, because the source is one
		result.Status = "failed"
		result.Error = fmt.Sprintf("copy failed: %s %v", target, safepath.ErrNotOrdinary)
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

// savesAsTheSame reports whether a save of target would hold what source is. Then target differs only in
// what the rule of its module leaves out of a save, such as a login, and that would be lost.
func savesAsTheSame(entry RestoreAction, source, target string, boundary legacyValidationBoundary) bool {
	if entry.AsSaved == nil {
		return false
	}
	own, err := boundary.readSettings("target-up-to-date-read", target, configdoc.SavedLines)
	if err != nil {
		return false
	}
	saved, err := boundary.readSettings("source-up-to-date-read", source, configdoc.SavedLines)
	if err != nil {
		return false
	}
	own, err = entry.AsSaved(own)
	return err == nil && bytes.Equal(own, saved)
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
		return isPathExcluded(target, relPath, excludePatterns) || entry.Files != nil && !entry.Files[filepath.ToSlash(relPath)]
	}
	if err := validateRestoreCopyTreeWithBoundary(source, target, excludeFunc, boundary); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("unsafe directory copy: %v", err)
		if differs := otherKind(""); errors.As(err, &differs) {
			result.Error = differs.Error()
		}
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
	if folder, err := os.Stat(source); err == nil && FolderHolds(folder, target) {
		result.Status = "failed"
		result.Error = "unsafe directory copy: the target is in the folder that is copied, so the copy would copy itself"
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
		if excludeFunc(relPath) {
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
		if sourceInfo.Size() != targetInfo.Size() {
			return errCopyDirectoryNotUpToDate
		}
		sourceHash, err := boundary.hashRegularFile("copy-up-to-date-source-member-read", sourcePath)
		if err != nil {
			return err
		}
		targetHash, err := boundary.hashRegularFile("copy-up-to-date-target-member-read", targetPath)
		if err != nil {
			return err
		}
		if sourceHash != targetHash {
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
		member := filepath.Join(target, relative)
		if err := ValidateFilesystemTarget(member); err != nil {
			return err
		}
		if there, err := os.Lstat(member); err == nil && there.IsDir() != info.IsDir() && (there.IsDir() || there.Mode().IsRegular()) {
			if there.IsDir() {
				return otherKind(fmt.Sprintf("this computer has a folder at %s, and the setup has a file for it. Nothing was changed", member))
			}
			return otherKind(fmt.Sprintf("this computer has a file at %s, and the setup has a folder for it. Nothing was changed", member))
		}
		return nil
	})
}

// otherKind says that a folder and a file have one place. A run could write only a part before it stops there.
type otherKind string

func (e otherKind) Error() string { return string(e) }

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

// isPathExcluded checks a member below the target folder with the exact production matcher
// used by capture so wildcard directory semantics cannot drift by direction.
func isPathExcluded(folder, relPath string, patterns []string) bool {
	for _, pattern := range patterns {
		matched, err := bundle.ConfigPathMatchesExcludeGlob(folder, relPath, pattern)
		if err == nil && matched {
			return true
		}
	}

	return false
}
