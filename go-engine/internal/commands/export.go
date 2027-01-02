// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// ExportFlags holds the parsed CLI flags for the export-config command.
type ExportFlags struct {
	// Manifest is the path to the .jsonc manifest file.
	Manifest string
	// Export is the output directory path for the export.
	Export string
	// DryRun previews the export without copying files.
	DryRun bool
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
}

// ExportData is the data payload for the export-config command JSON envelope.
type ExportData struct {
	ExportPath  string   `json:"exportPath"`
	ExportCount int      `json:"exportCount"`
	SkipCount   int      `json:"skipCount"`
	WarnCount   int      `json:"warnCount"`
	Warnings    []string `json:"warnings,omitempty"`
}

// RunExport executes the export-config command: reads manifest restore entries
// and copies from system target paths to the export directory at the source
// relative path (inverse of restore). Also copies the manifest as
// manifest.snapshot.jsonc.
func RunExport(flags ExportFlags) (interface{}, *envelope.Error) {
	runID := buildRunID("export")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")

	// --- 1. Load manifest ---
	mf, envelopeErr := loadManifest(flags.Manifest)
	if envelopeErr != nil {
		return nil, envelopeErr
	}

	emitter.EmitPhase("export")

	// Resolve export directory.
	manifestDir := filepath.Dir(flags.Manifest)
	absManifestDir, _ := filepath.Abs(manifestDir)

	exportDir := flags.Export
	if exportDir == "" {
		exportDir = filepath.Join(absManifestDir, "export")
	}
	exportDir, _ = filepath.Abs(exportDir)

	exportCount := 0
	skipCount := 0
	var warnings []string
	copying := &exportCopy{folder: exportDir, space: bundle.KeepSpace(exportDir)}

	// --- 2. Process restore entries (inverse: target -> source) ---
	for _, entry := range mf.Restore {
		// Expand target path (system path), as a restore does.
		target := config.ExpandPath(entry.Target)

		outside := func() {
			message := "Source is outside the export folder: " + entry.Source
			warnings = append(warnings, message)
			skipCount++
			emitter.EmitItem(entry.Source, "export", "skipped", reasonOutsideExport, message, "")
		}
		// The place of the entry in the export folder, where a restore looks for it.
		exportDest, inside := restore.SourceInExport(entry.Source, exportDir)
		if !inside {
			outside()
			continue
		}

		share, err := "", error(nil)
		if flags.DryRun {
			share, err = safepath.LeadsToShare("", target)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Cannot export %s: %v", target, err))
			skipCount++
			continue
		}
		if share != "" {
			emitter.EmitItem(entry.Source, "export", "would_export", restore.ReasonNetworkPathNotChecked, share+" is on a network share, so a preview does not look there", "")
			exportCount++
			continue
		}

		// Check if system target exists.
		info, err := os.Stat(target)
		if os.IsNotExist(err) {
			skipCount++
			emitter.EmitItem(entry.Source, "export", "skipped", "missing_target", "System path not found: "+target, "")
			continue
		}

		if err == nil {
			err = exportable(info, target, exportDest, exportDir)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Cannot export %s: %v", target, err))
			skipCount++
			continue
		}

		if flags.DryRun {
			emitter.EmitItem(entry.Source, "export", "would_export", "", fmt.Sprintf("Would copy %s -> %s", target, exportDest), "")
			exportCount++
			continue
		}

		// Create parent directory.
		if err := copying.space.MakeFolders(filepath.Dir(exportDest), 0755); err != nil {
			warnings = append(warnings, fmt.Sprintf("Cannot create directory for %s: %v", exportDest, spaceError(err)))
			skipCount++
			continue
		}

		// Copy target to export destination.
		if info.IsDir() {
			left, err := copying.dir(target, exportDest)
			if len(left) > 0 {
				warnings = append(warnings, fmt.Sprintf("Left out of the copy of %s, because Endstate copies only ordinary files: %s", target, someNames(left)))
			}
			if errors.Is(err, errLeavesExport) {
				outside()
				continue
			} else if err != nil {
				warnings = append(warnings, fmt.Sprintf("Failed to copy directory %s: %v", target, err))
				skipCount++
				continue
			}
		} else {
			if err := copying.file(target, exportDest); err != nil {
				warnings = append(warnings, fmt.Sprintf("Failed to copy file %s: %v", target, err))
				skipCount++
				continue
			}
		}

		emitter.EmitItem(entry.Source, "export", "exported", "", "Exported "+target, "")
		exportCount++
	}

	// --- 3. Copy manifest as snapshot ---
	if !flags.DryRun {
		absManifest, _ := filepath.Abs(flags.Manifest)
		snapshotDest := filepath.Join(exportDir, "manifest.snapshot.jsonc")
		if !restore.StaysBelow(exportDir, snapshotDest) {
			warnings = append(warnings, "Failed to copy manifest snapshot: manifest.snapshot.jsonc leads out of the export folder")
		} else if err := copying.file(absManifest, snapshotDest); err != nil {
			warnings = append(warnings, fmt.Sprintf("Failed to copy manifest snapshot: %v", err))
		}
	}

	emitter.EmitSummary("export", exportCount+skipCount, exportCount, skipCount, 0)

	return &ExportData{
		ExportPath:  exportDir,
		ExportCount: exportCount,
		SkipCount:   skipCount,
		WarnCount:   len(warnings),
		Warnings:    warnings,
	}, nil
}

// exportable says why target cannot be copied to dst in the folder export.
func exportable(info os.FileInfo, target, dst, export string) error {
	if folder, err := os.Stat(export); err == nil && restore.FolderHolds(folder, target) {
		return errors.New("it is in the folder of the export, so the copy would copy the export itself")
	}
	switch {
	case restore.FolderHolds(info, dst):
		return errors.New("this folder contains the folder of the export, so the copy would copy itself")
	case !info.IsDir() && !safepath.IsOrdinary(info):
		return fmt.Errorf("it %w", safepath.ErrNotOrdinary)
	}
	return nil
}

// exportCopy copies files into the folder of an export.
type exportCopy struct {
	folder string
	space  *bundle.Space // for all of the export together
}

// file copies a single ordinary file from src to dst. The copy allows other people no more than src does.
func (c *exportCopy) file(src, dst string) error {
	source, info, err := safepath.OpenOrdinary(src)
	if err != nil {
		return err
	}
	defer source.Close()
	if err := c.space.MakeFolders(filepath.Dir(dst), 0755); err != nil {
		return spaceError(err)
	}
	return spaceError(c.space.Replace(dst, source, func(content io.Reader) error {
		return safepath.AtomicWriteFrom(dst, content, info.Mode().Perm()|0o600)
	}))
}

// spaceError says ErrNoSpace in the words of an export.
func spaceError(err error) error {
	if errors.Is(err, bundle.ErrNoSpace) {
		return errors.New("there is not enough free space for the export")
	}
	return err
}

// errLeavesExport says that a link in the export folder leads out of it.
var errLeavesExport = errors.New("a link leads out of the export folder")

// dir copies a directory tree from src to dst. It writes nothing through a link that leads out of the
// export. left names what is no ordinary file, such as a pipe or a link to a folder.
func (c *exportCopy) dir(src, dst string) (left []string, err error) {
	err = filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		destPath := filepath.Join(dst, relPath)
		if there, err := os.Lstat(destPath); err == nil && safepath.IsLinkOrReparse(there) && !restore.StaysBelow(c.folder, destPath) {
			return errLeavesExport
		}

		if info.IsDir() {
			return spaceError(c.space.MakeFolders(destPath, info.Mode()|0o700)) // its files come next
		}

		err = c.file(path, destPath)
		if errors.Is(err, safepath.ErrNotOrdinary) && relPath != "." {
			left = append(left, filepath.ToSlash(relPath))
			return nil
		}
		return err
	})
	return left, err
}

// someNames writes out the first few names.
func someNames(names []string) string {
	const shown = 5
	if len(names) <= shown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:shown], ", "), len(names)-shown)
}
