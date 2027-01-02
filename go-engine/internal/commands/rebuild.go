// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// RebuildFlags holds the parsed CLI flags for the rebuild command.
type RebuildFlags struct {
	Choices string
	// Links is as for ApplyFlags.
	Links string
	// From is the required input: a local .endstate (or legacy .zip) capture bundle or a .jsonc
	// manifest path. URL input is rejected in v0.
	From string
	// DryRun previews the plan without installing, restoring, or verifying.
	DryRun bool
	// Confirm authorizes a live run (restore on, not a dry run). Without it a
	// live rebuild refuses with CONFIRMATION_REQUIRED before any mutation.
	Confirm bool
	// NoRestore installs and verifies but skips configuration restore. A
	// no-restore run is non-destructive and needs no confirmation.
	NoRestore bool
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// RestoreFilter preserves module-level restore filtering through rebuild's
	// composed apply pipeline.
	RestoreFilter string
	// RestoreTargets contains repeatable capture-to-target mappings.
	RestoreTargets []string
	// BootstrapBackends authorizes installing and verifying selected absent
	// package backends before package mutation.
	BootstrapBackends bool
	// NoBootstrap forces selected absent backend lanes to be skipped.
	NoBootstrap bool
	// Only limits the rebuild to a comma-separated subset of the bundle's app
	// ids, propagated to apply so installs, config restore, and verification all
	// see the same selection. Lets a recipient take part of a shared setup.
	Only string
	// InstallAdded names the additions to install, as for apply.
	InstallAdded string
}

// RebuildBundleInfo describes the extracted capture bundle. It is nil for a
// bare-manifest rebuild (no extraction). Metadata fields are best-effort: they
// are populated from the bundle's metadata.json when present and readable, and
// omitted otherwise.
type RebuildBundleInfo struct {
	// Extracted is true when the input was a bundle that was extracted to a temp
	// directory for the duration of the pipeline.
	Extracted bool `json:"extracted"`
	// SchemaVersion is the bundle metadata schema version (best-effort).
	SchemaVersion string `json:"schemaVersion,omitempty"`
	// CapturedAt is the bundle capture timestamp (best-effort).
	CapturedAt string `json:"capturedAt,omitempty"`
	// MachineName is the machine the bundle was captured on (best-effort).
	MachineName string `json:"machineName,omitempty"`
	// EndstateVersion is the engine version that produced the bundle (best-effort).
	EndstateVersion string `json:"endstateVersion,omitempty"`
	// ConfigModulesIncluded lists the config modules bundled into the zip
	// (best-effort).
	ConfigModulesIncluded []string `json:"configModulesIncluded,omitempty"`
}

// RebuildResult is the data payload for the rebuild command JSON envelope. Apply
// and Verify carry the underlying command results (an *ApplyResult / *VerifyResult
// interface value); Verify is omitted on a dry run.
type RebuildResult struct {
	From    string             `json:"from"`
	Bundle  *RebuildBundleInfo `json:"bundle,omitempty"`
	DryRun  bool               `json:"dryRun"`
	Restore string             `json:"restore"` // "enabled" | "disabled"
	Apply   interface{}        `json:"apply"`
	Verify  interface{}        `json:"verify,omitempty"`
	Unread  *SaveUnread        `json:"unread,omitempty"`
	// RestoreEntries lists what a restore of this manifest can write.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	*ConfigResultFields
	flags *RebuildFlags // as the person gave them, for the commands of the text
}

// RunRebuild executes the one-command fresh-machine flow: it resolves and
// validates the --from input, gates a live run behind --confirm (refusing
// before any mutation), extracts a bundle when needed, then composes the
// existing apply and verify pipelines.
//
// Restore is ON by default; pass --no-restore to install without touching
// configuration, or --dry-run to preview. Verify failures are data, not a
// command error: a rebuild whose post-install verification reports drift still
// returns a success envelope (precedent: schedule run).
func RunRebuild(flags RebuildFlags) (interface{}, *envelope.Error) {
	result, err := answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runRebuild(notes, flags) })
	if r, ok := result.(*RebuildResult); ok && r != nil {
		r.flags = &flags
	}
	return result, err
}

func runRebuild(notes *commandNotes, flags RebuildFlags) (interface{}, *envelope.Error) {
	// --- 1. Validate the input (read-only checks; no side effects) ---
	from := strings.TrimSpace(flags.From)
	if from == "" {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--from is required").
			WithRemediation("Provide a local .endstate bundle (or the legacy .zip) or a .jsonc manifest path, e.g. --from MyProfile.endstate.")
	}
	if strings.Contains(from, "://") {
		return nil, envelope.NewError(
			envelope.ErrNotSupported,
			"URL input is not supported for rebuild").
			WithDetail(map[string]string{"from": from}).
			WithRemediation("URL input is not supported; download the bundle and pass a local path.")
	}
	if validationErr := preflightActiveValidationSandboxPaths(validationSandboxTarget("rebuild.input", from)); validationErr != nil {
		return nil, validationErr
	}
	if _, statErr := os.Stat(from); errors.Is(statErr, os.ErrNotExist) {
		return nil, envelope.NewError(
			envelope.ErrManifestNotFound,
			"The specified rebuild input does not exist.").
			WithDetail(map[string]string{"path": from}).
			WithRemediation("Check the file path and ensure the bundle or manifest exists.")
	}

	// --- 2. Confirmation gate — nothing has been mutated above this line ---
	// A live run (restore on, not a dry run) requires explicit consent. The
	// --dry-run (preview) and --no-restore (install-only) lanes are
	// non-destructive and proceed without it.
	if !flags.DryRun && !flags.NoRestore && !flags.Confirm {
		return nil, envelope.NewError(
			envelope.ErrConfirmationRequired,
			"rebuild installs apps and restores configuration; confirmation is required").
			WithRemediation("Re-run with --confirm to proceed, or --dry-run to preview.")
	}

	// The apply and the verify below use the package managers as one run. A person who
	// stops the wait must not leave an extracted bundle, so it comes first.
	runID := buildRunID("apply")
	emitter := newApplyEmitterFn(runID, flags.Events == "jsonl")
	release, busy := usePackageManagers(emitter, "plan")
	if busy != nil {
		return nil, busy
	}
	defer release()

	// --- 3. Resolve the manifest: extract a bundle, or use a bare manifest ---
	manifestPath := from
	var bundleInfo *RebuildBundleInfo
	var sourceOS *string
	if bundle.IsBundle(from) {
		// The extracted files must outlive install, restore and verify.
		var read *manifest.Manifest
		var failure *envelope.Error
		if currentValidationMode == nil { // a validation run has a manifest of its own form
			if read, failure = loadManifestFor(from, ""); failure != nil {
				return nil, failure
			}
		}
		extracted, remove, failure := unpackSave(from, "rebuild.bundle.extraction", read)
		if failure != nil {
			return nil, failure
		}
		defer remove()
		manifestPath = extracted

		bundleInfo = &RebuildBundleInfo{Extracted: true}
		sourceOS = new(string)
		if md, ok := readBundleMetadata(filepath.Dir(manifestPath)); ok {
			bundleInfo.SchemaVersion = md.SchemaVersion
			bundleInfo.CapturedAt = md.CapturedAt
			bundleInfo.MachineName = md.MachineName
			bundleInfo.EndstateVersion = md.EndstateVersion
			bundleInfo.ConfigModulesIncluded = md.ConfigModulesIncluded
			*sourceOS = md.OS
		}
		if read != nil {
			*sourceOS = read.CaptureOS
		}
	}

	// --- 4. Apply (plan → install → restore) ---
	restoreState := "enabled"
	if flags.NoRestore {
		restoreState = "disabled"
	}
	applyFlags := rebuildApplyFlags(flags, manifestPath)
	applyFlags.bundleOS = sourceOS
	if bundleInfo != nil {
		applyFlags.save = from
	}
	applyFlags.runID, applyFlags.emitter = runID, emitter
	applyResult, applyErr := runApply(notes, applyFlags)
	result := &RebuildResult{From: from, Bundle: bundleInfo, DryRun: flags.DryRun, Restore: restoreState, Apply: applyResult}
	if applied, ok := applyResult.(*ApplyResult); ok {
		result.ConfigResultFields = applied.ConfigResultFields
		result.RestoreEntries = applied.RestoreEntries
		result.Unread, applied.Unread = applied.Unread, nil
		applied.Manifest.Path = from
	}
	if applyErr != nil {
		return result, applyErr
	}

	// --- 5. Verify (skipped on dry-run) ---
	// Verify is a superset of apply's Phase 3: it re-detects apps and dispatches
	// the manifest's verify[] block and version-drift checks. Its per-item
	// failures are data (summary.fail), not an envelope error.
	if flags.DryRun {
		return result, nil
	}
	var restored []registryValueIdentity
	if result.ConfigResultFields != nil {
		restored = restoredRegistryValues(result.RestoreItems)
	}
	var waiting []waitingFolder
	if result.ConfigResultFields != nil {
		waiting = waitingFolders(result.ConfigResolutions, resolveRepoRootFn())
	}
	var verifyErr *envelope.Error
	// A verify that cannot run leaves what the apply did, so the result keeps it.
	result.Verify, verifyErr = RunVerify(VerifyFlags{Choices: flags.Choices, bundleOS: sourceOS, Only: flags.Only,
		Manifest:               manifestPath,
		Events:                 flags.Events,
		restoredRegistryValues: restored,
		waitingFolders:         waiting,
		RestoreFilter:          flags.RestoreFilter,
		restoreTargets:         append([]string(nil), flags.RestoreTargets...),
		NoRestore:              flags.NoRestore,
		includesNamed:          true,
	})
	if verified, ok := result.Verify.(*VerifyResult); ok && verified != nil {
		verified.Manifest.Path = from
	}
	return result, verifyErr
}

var extractRebuildBundleFn = bundle.ExtractBundle
var extractRebuildBundleWithValidationFn = bundle.ExtractBundleWithValidation
var removeRebuildBundleWithValidationFn = bundle.RemoveExtractedBundleWithValidation

// unpackSave extracts the save at path. It gives the manifest in the new folder, and remove
// deletes that folder. A failure leaves nothing behind. place names the step in a validation run.
// The folder of a run that somebody ended goes away here, and the one of a run that still works
// stays. read is what the command has read from the save before: the save is opened again,
// so its setup must still be that one.
func unpackSave(path, place string, read *manifest.Manifest) (manifestPath string, remove func(), failure *envelope.Error) {
	mode := currentValidationMode
	var err error
	if mode != nil {
		manifestPath, err = extractRebuildBundleWithValidationFn(path, mode)
	} else {
		clearLeft(bundle.UnpackedPrefix)
		manifestPath, err = extractRebuildBundleFn(path)
	}
	if err != nil {
		if mode != nil && (errors.Is(err, validationmode.ErrUnsafePath) || errors.Is(err, validationmode.ErrGuardBudget)) {
			return "", nil, validationRuntimeIsolationFailure(place, "bundle-extraction", err)
		}
		if refused := saveNotUnpacked(path, err); refused != nil {
			return "", nil, refused
		}
		return "", nil, notUnpacked(path, err)
	}
	folder := filepath.Dir(manifestPath)
	remove = func() {
		if mode != nil {
			_ = removeRebuildBundleWithValidationFn(folder, mode)
		} else {
			_ = os.RemoveAll(folder)
		}
	}
	if read != nil {
		hash, err := manifest.HashOf(manifestPath)
		if err != nil {
			failure = notUnpacked(path, err)
		} else if hash != read.Hash {
			failure = manifestChanged("The setup file changed while Endstate read it.", "Run the same command again.", path, read.Hash, hash)
		}
		if failure != nil {
			remove()
			return "", nil, failure
		}
	}
	return manifestPath, remove, nil
}

// notUnpacked is the error for a reason that is not the content of the save, such as a file that cannot be
// written.
func notUnpacked(path string, err error) *envelope.Error {
	advice := "Try again."
	if errors.Is(err, bundle.ErrNoUnpackFolder) {
		advice = "Make sure that Endstate can write in the folder " + bundle.UnpackPlace() + ", then try again."
	}
	return envelope.NewError(envelope.ErrManifestParseError, "Endstate could not unpack this save.").
		WithDetail(map[string]string{"path": path, "error": err.Error()}).
		WithRemediation(advice)
}

func rebuildApplyFlags(flags RebuildFlags, manifestPath string) ApplyFlags {
	return ApplyFlags{Choices: flags.Choices, Links: flags.Links,
		Manifest:          manifestPath,
		DryRun:            flags.DryRun,
		EnableRestore:     !flags.NoRestore,
		Events:            flags.Events,
		RestoreFilter:     flags.RestoreFilter,
		RestoreTargets:    append([]string(nil), flags.RestoreTargets...),
		BootstrapBackends: flags.BootstrapBackends,
		NoBootstrap:       flags.NoBootstrap,
		Only:              flags.Only,
		InstallAdded:      flags.InstallAdded,
		validationRebuild: true,
	}
}

// readBundleMetadata best-effort reads metadata.json from an extracted bundle
// directory. metadata.json is plain JSON (not JSONC), so a direct unmarshal is
// correct here. Returns ok=false when the file is absent or unparseable; the
// caller then omits the metadata fields.
func readBundleMetadata(dir string) (*bundle.BundleMetadata, bool) {
	data, err := safepath.ReadOrdinaryFile(filepath.Join(dir, "metadata.json"), manifest.MaxMetadataBytes)
	if err != nil {
		return nil, false
	}
	var md bundle.BundleMetadata
	if err := json.Unmarshal(data, &md); err != nil {
		return nil, false
	}
	return &md, true
}
