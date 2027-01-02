// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// BundleMetadata is the metadata.json content written into the zip bundle.
type BundleMetadata struct {
	SchemaVersion          string   `json:"schemaVersion"`
	ManifestVersion        int      `json:"manifestVersion,omitempty"`
	CapturedAt             string   `json:"capturedAt"`
	MachineName            string   `json:"machineName"`
	EndstateVersion        string   `json:"endstateVersion"`
	ConfigCapturesIncluded []string `json:"configCapturesIncluded,omitempty"`
	ConfigModulesIncluded  []string `json:"configModulesIncluded"`
	ConfigModulesSkipped   []string `json:"configModulesSkipped"`
	CaptureWarnings        []string `json:"captureWarnings"`
	// OS is the host the bundle was captured on (runtime.GOOS). Written on every
	// bundle so a consumer can refuse a cross-OS apply: the module catalog has no
	// non-Windows package identity and module paths are Windows-shaped, so a
	// cross-OS apply would transfer almost nothing. Absent on bundles written
	// before this field existed, which are accepted for compatibility.
	OS string `json:"os,omitempty"`
	// Share marks a bundle produced for sharing rather than self-rebuild. Share
	// bundles prefer merging config onto the recipient's rather than replacing it.
	Share bool `json:"share,omitempty"`
	// Name is the human label given at capture time (--name), carried so a
	// recipient can see what they were handed.
	Name string `json:"name,omitempty"`
	// Redaction records what share-mode redaction changed and, importantly, which
	// payload files it could not read. Present only on share bundles.
	Redaction *RedactionReport `json:"redaction,omitempty"`
	// PersonalFiles names the disk with the documents and photos that were saved with this
	// setup. See SetPersonalFiles. Never on share bundles.
	PersonalFiles *PersonalFiles `json:"personalFiles,omitempty"`
}

// Stage identifies a truthful bundle work boundary reported to the caller.
// The bundle package deliberately does not depend on the streaming events
// package; capture owns the translation to event schema v1.
type Stage string

const (
	StageSettings  Stage = "settings"
	StagePackaging Stage = "packaging"
)

// ModuleCollectionResult is the authoritative result of collecting one
// matched config module for both the archive and capture envelope.
type ModuleCollectionResult struct {
	ID                     string
	AppID                  string
	DisplayName            string
	WingetRefs             []string
	ChocolateyRefs         []string
	Paths                  []string
	FilesCaptured          int
	Status                 string
	Warnings               []string
	Errors                 []string
	SensitiveExcludedCount int
}

// BundleReport preserves collection evidence even when a later manifest,
// archive, or atomic-publication step fails.
type BundleReport struct {
	Metadata               BundleMetadata
	Modules                []ModuleCollectionResult
	SensitiveExcludedCount int
}

// payloadPathPattern matches ./payload/apps/<id> sources with an optional
// descendant in restore entries for rewriting to the zip layout.
var payloadPathPattern = regexp.MustCompile(`^\./payload/apps/([^/]+)(?:/(.+))?$`)

// CreateBundle creates a zip bundle containing the manifest, collected config
// files, and metadata.
//
// The algorithm:
//  1. Stage manifest as manifest.jsonc in a temp directory
//  2. For each matched module with capture.files, collect config files into
//     staging under configs/<module-dir-name>/
//  3. Inject module restore entries into the staged manifest with path
//     rewriting: ./payload/apps/<id>/ becomes ./configs/<module-dir-name>/
//  4. Write metadata.json with timestamp, machine name, version info
//  5. Create zip atomically (write to temp file, rename to final path)
func CreateBundle(manifestPath string, matchedModules []*modules.Module, outputPath string, version string) error {
	_, err := CreateBundleWithReport(manifestPath, matchedModules, outputPath, version, nil)
	return err
}

// CreateBundleWithReport creates the bundle and returns the exact module
// collection results used to build it. onStage is optional.
func CreateBundleWithReport(manifestPath string, matchedModules []*modules.Module, outputPath string, version string, onStage func(Stage)) (report BundleReport, retErr error) {
	report.Modules = []ModuleCollectionResult{}
	if err := preflightRegistryCaptureBoundaries(matchedModules, nil); err != nil {
		return report, err
	}
	stagingDir, err := os.MkdirTemp("", "endstate-bundle-")
	if err != nil {
		return report, fmt.Errorf("failed to create staging directory: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	// --- Stage 1: Copy manifest ---
	stagedManifest := filepath.Join(stagingDir, "manifest.jsonc")
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return report, fmt.Errorf("failed to read manifest %s: %w", manifestPath, err)
	}
	if err := os.WriteFile(stagedManifest, manifestData, 0644); err != nil {
		return report, fmt.Errorf("failed to stage manifest: %w", err)
	}

	// --- Stage 2a: Collect config files ---
	var included []string
	var skipped []string
	var captureWarnings []string
	if len(matchedModules) > 0 && onStage != nil {
		onStage(StageSettings)
	}

	for _, mod := range matchedModules {
		moduleDirName := mod.ID
		if strings.HasPrefix(moduleDirName, "apps.") {
			moduleDirName = moduleDirName[5:]
		}

		moduleResult := ModuleCollectionResult{
			ID:             mod.ID,
			AppID:          moduleDirName,
			DisplayName:    mod.DisplayName,
			WingetRefs:     nonNilStrings(mod.Matches.Winget),
			ChocolateyRefs: nonNilStrings(mod.Matches.Chocolatey),
			Paths:          []string{},
			Warnings:       []string{},
			Errors:         []string{},
			Status:         "skipped",
		}

		fileCollected, secretsExcluded, err := CollectConfigFiles(mod, stagingDir)
		moduleResult.SensitiveExcludedCount = secretsExcluded
		report.SensitiveExcludedCount += secretsExcluded
		moduleResult.Paths = nonNilStrings(fileCollected)
		moduleResult.FilesCaptured = len(fileCollected)
		if err != nil {
			if isRegistryCaptureBoundaryFailure(err) {
				return report, err
			}
			message := fmt.Sprintf("module %s: %v", mod.ID, err)
			captureWarnings = append(captureWarnings, message)
			moduleResult.Errors = append(moduleResult.Errors, message)
			moduleResult.Status = "error"
			skipped = append(skipped, moduleDirName)
			report.Modules = append(report.Modules, moduleResult)
			continue
		}

		regCollected, regErr := CollectRegistryKeys(mod, stagingDir)
		if regErr != nil {
			if isRegistryCaptureBoundaryFailure(regErr) {
				return report, regErr
			}
			message := fmt.Sprintf("module %s registry: %v", mod.ID, regErr)
			captureWarnings = append(captureWarnings, message)
			moduleResult.Errors = append(moduleResult.Errors, message)
			// Don't skip the whole module — file collection may have succeeded.
		}

		regValuesCollected, regValErr := CollectRegistryValues(mod, stagingDir)
		if regValErr != nil {
			if isRegistryCaptureBoundaryFailure(regValErr) {
				return report, regValErr
			}
			message := fmt.Sprintf("module %s registry values: %v", mod.ID, regValErr)
			captureWarnings = append(captureWarnings, message)
			moduleResult.Errors = append(moduleResult.Errors, message)
			// Don't skip the whole module — other collection may have succeeded.
		}

		collected := append(fileCollected, regCollected...)
		collected = append(collected, regValuesCollected...)

		if len(collected) > 0 {
			included = append(included, moduleDirName)
			moduleResult.Status = "captured"
		} else {
			skipped = append(skipped, moduleDirName)
		}
		moduleResult.Paths = nonNilStrings(collected)
		moduleResult.FilesCaptured = len(collected)
		report.Modules = append(report.Modules, moduleResult)
	}

	// --- Stage 2b: Inject configModules + restore entries with path rewriting ---
	if len(included) > 0 {
		m, err := manifest.LoadManifest(stagedManifest)
		if err != nil {
			return report, fmt.Errorf("failed to reload staged manifest: %w", err)
		}

		// Build set of included modules for filtering.
		includedSet := make(map[string]bool)
		for _, inc := range included {
			includedSet[inc] = true
		}

		// Build configModules list and rewritten restore entries.
		var configModuleIDs []string
		var rewrittenRestore []manifest.RestoreEntry

		for _, mod := range matchedModules {
			moduleDirName := mod.ID
			if strings.HasPrefix(moduleDirName, "apps.") {
				moduleDirName = moduleDirName[5:]
			}
			if !includedSet[moduleDirName] {
				continue
			}

			configModuleIDs = append(configModuleIDs, mod.ID)

			for _, r := range mod.Restore {
				entry := manifest.RestoreEntry{
					Type:     r.Type,
					Source:   rewriteSourcePath(r.Source, moduleDirName),
					Target:   r.Target,
					Backup:   r.Backup,
					Optional: r.Optional,
					Exclude:  r.Exclude,
					// Value-level registry-set fields have no payload source to
					// rewrite; carry them through verbatim so the bundle round-trips.
					Key:       r.Key,
					ValueName: r.ValueName,
					ValueType: r.ValueType,
					Data:      r.Data,
				}
				rewrittenRestore = append(rewrittenRestore, entry)
			}
		}

		// Update manifest.
		m.ConfigModules = configModuleIDs
		if len(rewrittenRestore) > 0 {
			m.Restore = rewrittenRestore
		}

		// Write updated manifest back.
		updatedData, err := jsontext.MarshalIndent(m, "  ")
		if err != nil {
			return report, fmt.Errorf("failed to marshal updated manifest: %w", err)
		}
		if err := os.WriteFile(stagedManifest, updatedData, 0644); err != nil {
			return report, fmt.Errorf("failed to write updated manifest: %w", err)
		}
	}

	// --- Stage 3: Write metadata.json ---
	hostname, _ := os.Hostname()

	metadata := BundleMetadata{
		SchemaVersion:         "1.0",
		CapturedAt:            time.Now().UTC().Format(time.RFC3339),
		MachineName:           hostname,
		EndstateVersion:       version,
		ConfigModulesIncluded: included,
		ConfigModulesSkipped:  skipped,
		CaptureWarnings:       captureWarnings,
	}
	// Ensure empty slices serialize as [] not null.
	if metadata.ConfigModulesIncluded == nil {
		metadata.ConfigModulesIncluded = []string{}
	}
	if metadata.ConfigModulesSkipped == nil {
		metadata.ConfigModulesSkipped = []string{}
	}
	if metadata.CaptureWarnings == nil {
		metadata.CaptureWarnings = []string{}
	}
	report.Metadata = metadata

	metadataBytes, err := jsontext.MarshalIndent(metadata, "  ")
	if err != nil {
		return report, fmt.Errorf("failed to marshal metadata: %w", err)
	}
	metadataPath := filepath.Join(stagingDir, "metadata.json")
	if err := os.WriteFile(metadataPath, metadataBytes, 0644); err != nil {
		return report, fmt.Errorf("failed to write metadata: %w", err)
	}

	// --- Stage 4: Create zip atomically ---
	if onStage != nil {
		onStage(StagePackaging)
	}
	if err := writeCaptureZipAtomically(stagingDir, outputPath); err != nil {
		return report, fmt.Errorf("failed to create zip: %w", err)
	}

	return report, nil
}

func isRegistryCaptureBoundaryFailure(err error) bool {
	var boundary *registrySecretBoundaryError
	return errors.As(err, &boundary)
}

// rewriteSourcePath converts ./payload/apps/<id>/<file> to
// ./configs/<moduleDirName>/<file> for the bundle layout.
func rewriteSourcePath(source string, moduleDirName string) string {
	// Normalize backslashes to forward slashes for matching.
	normalized := strings.ReplaceAll(source, "\\", "/")

	matches := payloadPathPattern.FindStringSubmatch(normalized)
	if matches != nil {
		leaf := matches[1]
		if matches[2] != "" {
			// Descendants retain the existing basename mapping.
			leaf = filepath.Base(matches[2])
		}
		return "./configs/" + moduleDirName + "/" + leaf
	}

	return source
}

// These bound what a zip holds in memory ahead of its writing: so many files, and so much of each one.
const (
	zipFilesInTurn = 64
	zipBytesAhead  = 128 << 10
)

// zipEntry is one name of a zip. ahead has the start of a file, and rest is the open file when there is more.
// login says that a file that is searched has an address with a login.
type zipEntry struct {
	path, name string
	info       os.FileInfo
	ahead      []byte
	rest       *os.File
	err        error
	searched   bool
	login      bool
}

// readAhead opens the file and reads what the zip may hold of it in memory.
func (e *zipEntry) readAhead() error {
	// Looked at again right before it is opened: the walk that found it can be ahead by many files.
	info, err := os.Lstat(e.path)
	if err != nil {
		return err
	}
	if err := zipTakes(e.path, info); err != nil {
		return err
	}
	file, err := os.Open(e.path)
	if err != nil {
		return err
	}
	e.ahead, err = io.ReadAll(io.LimitReader(file, zipBytesAhead))
	if err == nil && len(e.ahead) == zipBytesAhead {
		e.rest = file
		return nil
	}
	if e.searched {
		e.login = holdsLogin(e.ahead)
	}
	return errors.Join(err, file.Close())
}

func zipTakes(path string, info os.FileInfo) error {
	if isLinkOrReparse(info) {
		return fmt.Errorf("zip entry %q is a link or reparse point", path)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("zip entry %q is not a regular file", path)
	}
	return nil
}

// writeZipEntries writes the entries in their order. It opens and reads the files before that side by side,
// since nearly all the time of a small file goes there.
func writeZipEntries(w *zip.Writer, entries []zipEntry) error {
	defer func() {
		for _, entry := range entries {
			if entry.rest != nil {
				_ = entry.rest.Close()
			}
		}
	}()
	safepath.SideBySide(safepath.FilesAtOnce, len(entries), func(i int) bool {
		if entry := &entries[i]; !entry.info.IsDir() {
			entry.err = entry.readAhead()
		}
		return entries[i].err == nil
	})
	for i := range entries {
		entry := &entries[i]
		if entry.info.IsDir() {
			// Add trailing slash for directories in zip.
			if _, err := w.Create(entry.name + "/"); err != nil {
				return err
			}
			continue
		}
		// Create file entry in zip.
		header, err := zip.FileInfoHeader(entry.info)
		if err != nil {
			return err
		}
		header.Name = entry.name
		header.Method = zip.Deflate

		writer, err := w.CreateHeader(header)
		if err != nil {
			return err
		}
		if entry.err != nil {
			return entry.err
		}
		if _, err := writer.Write(entry.ahead); err != nil {
			return err
		}
		text := bytes.NewBuffer(entry.ahead)
		if entry.ahead = nil; entry.rest == nil {
			continue
		}
		rest := io.Reader(entry.rest)
		if entry.searched {
			rest = io.TeeReader(rest, text)
		}
		_, copyErr := io.Copy(writer, rest)
		closeErr := entry.rest.Close()
		if entry.rest = nil; copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
		if entry.searched {
			entry.login = holdsLogin(text.Bytes())
		}
	}
	return nil
}

// createZipFromDirFile writes a zip to an already-created file and owns the
// file from entry through Sync and Close. Every finalization error participates
// in the returned error so callers never publish a partially finalized zip.
// search can be nil. It gets the files that have an address with a login.
func createZipFromDirFile(srcDir string, zipFile *os.File, search *loginSearch) error {
	w := zip.NewWriter(zipFile)

	var found []zipEntry
	writeFound := func() error {
		entries := found
		found = nil
		err := writeZipEntries(w, entries)
		search.add(entries)
		return err
	}
	walkErr := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := zipTakes(path, info); err != nil {
			return err
		}

		// Skip the root directory itself.
		if path == srcDir {
			if !info.IsDir() {
				return fmt.Errorf("zip source root %q is not a directory", path)
			}
			return nil
		}

		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}

		// Use forward slashes in zip entries.
		name := filepath.ToSlash(relPath)
		found = append(found, zipEntry{path: path, name: name, info: info, searched: search.takes(name, info)})
		if len(found) < zipFilesInTurn {
			return nil
		}
		return writeFound()
	})
	if failed := writeFound(); failed != nil {
		walkErr = failed // the walk found these files before it ended
	}
	writerCloseErr := w.Close()
	syncErr := checkpoint.Flush(zipFile.Name(), zipFile.Sync)
	fileCloseErr := zipFile.Close()
	return errors.Join(walkErr, writerCloseErr, syncErr, fileCloseErr)
}
