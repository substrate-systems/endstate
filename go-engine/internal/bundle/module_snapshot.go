// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// ModuleSnapshot identifies the immutable canonical module bytes stored for
// inspection. It deliberately does not expose a parsed executable authority.
type ModuleSnapshot struct {
	Path        string
	ContentHash string
}

// WriteModuleSnapshot writes the catalog-load-pinned canonical bytes without
// rereading Module.FilePath. Identical snapshots deduplicate; conflicts never
// overwrite existing bytes.
func WriteModuleSnapshot(stagingRoot string, mod *modules.Module) (ModuleSnapshot, error) {
	snapshot, err := moduleSnapshotIdentity(mod)
	if err != nil {
		return ModuleSnapshot{}, err
	}
	canonical := mod.CanonicalSnapshot()
	portablePath := snapshot.Path
	if err := ensureNoLinksInExistingPath(stagingRoot); err != nil {
		return ModuleSnapshot{}, integrityPathError(err, stagingRoot)
	}
	destination, err := containedHostPath(stagingRoot, portablePath)
	if err != nil {
		return ModuleSnapshot{}, integrityPathError(err, portablePath)
	}
	if err := ensureNoLinksInExistingPath(filepath.Dir(destination)); err != nil {
		return ModuleSnapshot{}, integrityPathError(err, filepath.Dir(destination))
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "create snapshot directory: %v", err)
	}
	if err := ensureNoLinksInExistingPath(filepath.Dir(destination)); err != nil {
		return ModuleSnapshot{}, integrityPathError(err, filepath.Dir(destination))
	}

	if info, err := os.Lstat(destination); err == nil {
		if isLinkOrReparse(info) {
			return ModuleSnapshot{}, integrityError(IntegrityLinkUnsupported, portablePath, "snapshot destination is a link or reparse point")
		}
		if !info.Mode().IsRegular() {
			return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "snapshot destination is not a regular file")
		}
		existing, err := os.ReadFile(destination)
		if err != nil {
			return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "read existing snapshot: %v", err)
		}
		if string(existing) != string(canonical) || hashBytes(existing) != mod.Revision {
			return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "existing snapshot bytes conflict")
		}
		return snapshot, nil
	} else if !os.IsNotExist(err) {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "inspect snapshot destination: %v", err)
	}

	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "create snapshot: %v", err)
	}
	removeOnError := true
	defer func() {
		_ = file.Close()
		if removeOnError {
			_ = os.Remove(destination)
		}
	}()
	if _, err := file.Write(canonical); err != nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "write snapshot: %v", err)
	}
	if err := checkpoint.Flush(file.Name(), file.Sync); err != nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "sync snapshot: %v", err)
	}
	if err := file.Close(); err != nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, portablePath, "close snapshot: %v", err)
	}
	removeOnError = false
	return snapshot, nil
}

func moduleSnapshotIdentity(mod *modules.Module) (ModuleSnapshot, error) {
	if mod == nil {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, "", "module is nil")
	}
	canonical := mod.CanonicalSnapshot()
	if len(canonical) == 0 || !payloadHashPattern.MatchString(mod.Revision) || hashBytes(canonical) != mod.Revision {
		return ModuleSnapshot{}, integrityError(IntegritySnapshotConflict, mod.ID, "module has no valid pinned canonical snapshot/revision")
	}
	safeID := safeSnapshotID(mod.ID)
	portablePath := path.Join("provenance", "modules", safeID+"-"+mod.Revision+".json")
	return ModuleSnapshot{Path: portablePath, ContentHash: mod.Revision}, nil
}

// VerifyModuleSnapshot checks the immutable source evidence and its recorded
// identity. Parsed source declarations never become target execution authority.
func VerifyModuleSnapshot(bundleRoot string, capture manifest.ConfigCapture) error {
	_, err := new(ModuleSnapshots).VerifyLink(bundleRoot, capture)
	return err
}

// ModuleSnapshots checks many captures. It keeps the last module file that it read, because the captures of
// one module name the same one.
type ModuleSnapshots struct {
	path, hash string
	source     *modules.Module // nil when the text is no module
	platform   string
	projected  *modules.Module // source for platform
}

// read gives the hash and the module of the file at hostPath.
func (s *ModuleSnapshots) read(hostPath string) (string, *modules.Module, error) {
	if s.path == hostPath {
		return s.hash, s.source, nil
	}
	raw, _, err := configdoc.SavedJSON.Read(hostPath)
	if err != nil {
		return "", nil, err
	}
	// The module comes from the bytes that have this hash.
	*s = ModuleSnapshots{path: hostPath, hash: hashBytes(raw)}
	if source, err := modules.ParseModuleJSON(raw); err == nil {
		s.source = source
	}
	return s.hash, s.source, nil
}

// on gives the module that read gave last, as it is for platform.
func (s *ModuleSnapshots) on(platform string) *modules.Module {
	if s.platform != platform {
		s.platform, s.projected = platform, modules.ProjectModuleForPlatform(s.source, platform)
	}
	return s.projected
}

// VerifyLink also reports exact source-generation linkage without
// strengthening the established schema-v2 same-platform integrity contract.
func (s *ModuleSnapshots) VerifyLink(bundleRoot string, capture manifest.ConfigCapture) (bool, error) {
	recordedPath := capture.CaptureModule.SnapshotPath
	portablePath, err := normalizePortablePath(recordedPath)
	if err != nil || portablePath != recordedPath || !strings.HasPrefix(portablePath, "provenance/modules/") {
		return false, integrityError(IntegrityUnsafePath, recordedPath, "module snapshot must be a canonical path under provenance/modules/")
	}
	hostPath, err := containedHostPath(bundleRoot, portablePath)
	if err != nil {
		return false, integrityPathError(err, recordedPath)
	}
	if err := ensureNoLinksInExistingPath(hostPath); err != nil {
		if os.IsNotExist(err) {
			return false, integrityError(IntegritySnapshotMissing, recordedPath, "module snapshot is missing")
		}
		return false, integrityPathError(err, recordedPath)
	}
	info, err := os.Lstat(hostPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, integrityError(IntegritySnapshotMissing, recordedPath, "module snapshot is missing")
		}
		return false, integrityError(IntegritySnapshotMissing, recordedPath, "inspect module snapshot: %v", err)
	}
	if isLinkOrReparse(info) {
		return false, integrityError(IntegrityLinkUnsupported, recordedPath, "module snapshot is a link or reparse point")
	}
	if !info.Mode().IsRegular() {
		return false, integrityError(IntegrityNotRegular, recordedPath, "module snapshot is not a regular file")
	}
	hash, source, err := s.read(hostPath)
	if err != nil {
		return false, integrityError(IntegritySnapshotConflict, recordedPath, "read module snapshot: %v", err)
	}
	if !payloadHashPattern.MatchString(capture.CaptureModule.ContentHash) || hash != capture.CaptureModule.ContentHash {
		return false, integrityError(IntegritySnapshotHashMismatch, recordedPath, "module snapshot SHA-256 does not match captureModule.contentHash")
	}
	if source == nil || source.EffectiveSchemaVersion() != capture.CaptureModule.SchemaVersion {
		return false, integrityError(IntegritySnapshotConflict, recordedPath, "snapshot schema does not match captureModule.schemaVersion")
	}
	if source.EffectiveSchemaVersion() == 3 {
		if source.ID != capture.ModuleID || !manifest.IsSupportedConfigPlatform(capture.SourcePlatform) ||
			(capture.SourceInstance.Evidence != nil && capture.SourceInstance.Evidence.Platform != "" && capture.SourceInstance.Evidence.Platform != capture.SourcePlatform) {
			return false, integrityError(IntegritySnapshotConflict, recordedPath, "snapshot module or source platform does not match capture")
		}
		source = s.on(capture.SourcePlatform)
		if source == nil || source.Config == nil {
			return false, integrityError(IntegritySnapshotConflict, recordedPath, "snapshot source variant has no config generations")
		}
	}
	// Exact legacy linkage authorizes mappings without changing same-platform reads.
	if source.ID == capture.ModuleID && source.Config != nil {
		for _, set := range source.Config.Sets {
			if set.ID != capture.ConfigSetID {
				continue
			}
			for _, generation := range set.Generations {
				if generation.ID == capture.SourceGeneration && generation.Fingerprint == capture.SourceGenerationFingerprint {
					return true, nil
				}
			}
		}
	}
	if capture.CaptureModule.SchemaVersion == 3 {
		return false, integrityError(IntegritySnapshotConflict, recordedPath, "snapshot source generation or fingerprint does not match capture")
	}
	return false, nil
}

func safeSnapshotID(moduleID string) string {
	var builder strings.Builder
	var pendingSeparator rune
	for _, character := range strings.ToLower(moduleID) {
		alphanumeric := (character >= '0' && character <= '9') || (character >= 'a' && character <= 'z')
		if alphanumeric {
			if pendingSeparator != 0 && builder.Len() > 0 {
				builder.WriteRune(pendingSeparator)
			}
			pendingSeparator = 0
			builder.WriteRune(character)
			continue
		}
		if character == '.' || character == '_' || character == '-' {
			if pendingSeparator == 0 {
				pendingSeparator = character
			} else {
				pendingSeparator = '-'
			}
		} else {
			pendingSeparator = '-'
		}
	}
	safe := builder.String()
	if safe == "" {
		return "module"
	}
	return safe
}

func hashBytes(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
