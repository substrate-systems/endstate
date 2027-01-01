// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/configvalidate"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

const (
	CaptureBundleStatusSkipped    = "skipped"
	CaptureBundleStatusFailed     = "failed"
	CaptureBundleDiagnosticEmpty  = "CONFIG_CAPTURE_EMPTY"
	CaptureBundleDiagnosticFailed = "CONFIG_CAPTURE_FAILED"
	LegacyCaptureStatusCaptured   = "captured"
	LegacyCaptureStatusSkipped    = "skipped"
	LegacyCaptureStatusFailed     = "failed"
)

// captureTargetCollisionWarning is the friendly, jargon-free notice surfaced
// when two captured modules claim the same restore target and the capture-time
// collision guard keeps a single deterministic winner. See
// collectLegacyCaptureLanes.
const captureTargetCollisionWarning = "Some settings were captured by more than one app. Endstate kept a single clean copy so your restore won't conflict."

// CaptureBundleRequest is the typed input for generation-aware bundle
// creation. Modules contains the matched catalog modules; generation plans are
// already resolved against one pinned catalog snapshot.
type CaptureBundleRequest struct {
	ManifestPath    string
	OutputPath      string
	EndstateVersion string
	// OS is the system that the capture ran on, as its manifest names it. Empty is this one.
	OS              string
	Modules         []*modules.Module
	GenerationPlans []ConfigSetCapturePlan
	OnStage         func(Stage)
	// RequireUsefulPayload rejects a settings-only capture when every selected
	// file was unavailable. It costs an empty capture, never a useful payload.
	RequireUsefulPayload bool
	// IncidentalModules names modules whose payload is not useful on its own, such as a
	// desktop setting that the person did not ask for.
	IncidentalModules map[string]bool
	// PreplanningDiagnostics carries deterministic catalog/discovery/generation
	// refusals that produced no executable collection plan. They are reported
	// and persisted exactly like collection-time diagnostics.
	PreplanningDiagnostics []CaptureBundleDiagnostic
	// Share marks this bundle as produced for sharing rather than self-rebuild.
	// It makes restore entries merge-preferring and blanks the machine name.
	Share           bool
	WithoutKept     map[string]bool
	OmitMachineName bool
	// Keep, when set, takes over the settings of an earlier save that this run does not read.
	Keep *KeptSettings
	// Record, when set, can add to the manifest of the new save what the capture says about itself. found has
	// what this run made of each module.
	Record func(save *manifest.Manifest, found *CaptureBundleResult)
	// Name is the human label for the bundle (--name), recorded in metadata.
	Name string
	// Looks holds, by app ID, what the screens show of the apps.
	Looks map[string]Look
	// LooksAtEnd, when set, gives Looks once everything else is staged. The caller can still read them until then.
	LooksAtEnd func() map[string]Look
	// ValidationContext virtualizes capture-side host I/O only. Nil preserves
	// production collection and publication behavior.
	ValidationContext *validationmode.Context
}

// CaptureBundleDiagnostic records a non-fatal per-config-set capture outcome.
// A failed or empty set never changes the version decision or falls back to a
// flat legacy restore lane.
type CaptureBundleDiagnostic struct {
	CaptureID   string `json:"captureId"`
	ModuleID    string `json:"moduleId"`
	ConfigSetID string `json:"configSetId"`
	InstanceID  string `json:"instanceId"`
	Status      string `json:"status"`
	Code        string `json:"code"`
	Detail      string `json:"detail,omitempty"`
	// Withheld marks an empty set whose every file its module keeps private.
	Withheld bool `json:"-"`
	// Unread marks settings that can be there although this run did not look: an older save can hold them.
	Unread bool `json:"-"`
}

// CaptureBundleResult describes the artifact that was actually produced.
type CaptureBundleResult struct {
	BundleSchemaVersion    string
	ManifestVersion        int
	ConfigCaptures         []manifest.ConfigCapture
	LegacyConfigLanes      []manifest.LegacyConfigLane
	ConfigCapturesIncluded []string
	ConfigModulesIncluded  []string
	ConfigModulesSkipped   []string
	Diagnostics            []CaptureBundleDiagnostic
	CaptureWarnings        []string
	LegacyModules          []LegacyModuleCaptureResult
	SensitiveExcluded      int
	// Earlier is what KeptSettings.Save has and a capture of today does not take.
	Earlier  []EarlierSettings
	KeptOnly map[string][]KeptOnlyCapture
	// Saved says for each module that this run read what of it is in the new save.
	Saved map[string]SavedSettings
	// HomeNotHeld has the files for Home Manager that the new save names and does not hold.
	HomeNotHeld []manifest.RestoreEntry
	// Logins are the modules with an address with a login in the settings files of the new save.
	Logins []SavedLogin
	// Cut are the modules with an address that a save for others leaves out, because it can hold a login.
	Cut []SavedLogin
}

// LegacyModuleCaptureResult exposes facts from the single schema-v1
// collection pass that actually populated the artifact. Paths are the final
// portable zip paths, including mixed-v2 lane rewriting.
type LegacyModuleCaptureResult struct {
	ModuleID        string
	Paths           []string
	FilesCaptured   int
	SecretsExcluded int
	Status          string
	// Conflicts are registry capture entries skipped because the module's own
	// secret declaration contradicts them.
	Conflicts []modules.RegistryCaptureConflict
	// Warnings are plain-language notes about settings this capture could not
	// carry, such as a value that could not be read.
	Warnings []string
	// Reason says why some or all settings were not saved; empty when none was.
	Reason string
	// ByHand are those of Paths that nothing in the finished bundle restores.
	ByHand []string
}

// LegacyCaptureID returns a deterministic, opaque module-scoped identity in a
// domain distinct from generation CaptureID values.
func LegacyCaptureID(moduleID string) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte("endstate\x00legacy-config-capture\x00v1\x00"))
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(moduleID)))
	_, _ = hash.Write(length[:])
	_, _ = hash.Write([]byte(moduleID))
	return "legacy-" + hex.EncodeToString(hash.Sum(nil))
}

// ProjectCapturePlanningManifest produces the declaration/provenance view used
// to validate an already-selected capture plan before collection starts. It is
// deliberately a planning projection, not a claim that collection succeeded;
// the final artifact is still assembled only from collected results below.
// Keeping this projection in bundle makes legacy rewriting and generation
// provenance share the production source of truth.
func ProjectCapturePlanningManifest(apps []manifest.App, legacyModules []*modules.Module, plans []ConfigSetCapturePlan) (*manifest.Manifest, error) {
	projected := &manifest.Manifest{Version: 1, Apps: append([]manifest.App(nil), apps...)}
	if len(plans) > 0 {
		projected.Version = 2
	}
	verifiedModules := map[string]struct{}{}
	appendVerifies := func(mod *modules.Module) {
		if mod == nil {
			return
		}
		if _, exists := verifiedModules[mod.ID]; exists {
			return
		}
		verifiedModules[mod.ID] = struct{}{}
		projected.Verify = append(projected.Verify, projectModuleVerifies(mod)...)
	}

	legacy := append([]*modules.Module(nil), legacyModules...)
	sort.SliceStable(legacy, func(left, right int) bool {
		if legacy[left] == nil {
			return false
		}
		if legacy[right] == nil {
			return true
		}
		return legacy[left].ID < legacy[right].ID
	})
	seenLegacy := map[string]struct{}{}
	for _, mod := range legacy {
		if mod == nil || mod.EffectiveSchemaVersion() != 1 {
			continue
		}
		if _, duplicate := seenLegacy[mod.ID]; duplicate {
			continue
		}
		seenLegacy[mod.ID] = struct{}{}
		projected.ConfigModules = append(projected.ConfigModules, mod.ID)
		layoutID := legacyModuleDirName(mod.ID)
		legacyCaptureID := ""
		payloadRoot := ""
		if projected.Version == 2 {
			legacyCaptureID = LegacyCaptureID(mod.ID)
			payloadRoot = ConfigPayloadRoot(mod.ID, legacyCaptureID)
			layoutID = strings.TrimPrefix(payloadRoot, "configs/")
			projected.LegacyConfigLanes = append(projected.LegacyConfigLanes, manifest.LegacyConfigLane{
				CaptureID: legacyCaptureID, ModuleID: mod.ID, ModuleSchemaVersion: 1,
				PayloadRoot: payloadRoot,
			})
		}
		for _, restore := range mod.Restore {
			entry := rewriteLegacyRestore(restore, layoutID)
			entry.FromModule = mod.ID
			entry.LegacyCaptureID = legacyCaptureID
			projected.Restore = append(projected.Restore, entry)
		}
		appendVerifies(mod)
	}

	planning := append([]ConfigSetCapturePlan(nil), plans...)
	sort.SliceStable(planning, func(left, right int) bool {
		return capturePlanIdentity(planning[left]) < capturePlanIdentity(planning[right])
	})
	for _, plan := range planning {
		snapshot, err := moduleSnapshotIdentity(plan.Module)
		if err != nil {
			return nil, err
		}
		captureID := CaptureID(plan.Module.ID, plan.Set.ID, plan.Instance.ID)
		projected.ConfigCaptures = append(projected.ConfigCaptures, projectConfigCapture(
			plan, ConfigPayloadRoot(plan.Module.ID, captureID), []manifest.PayloadManifestEntry{}, snapshot,
		))
		appendVerifies(plan.Module)
	}
	return projected, nil
}

func validateCaptureModuleIdentities(candidates []*modules.Module, plans []ConfigSetCapturePlan) error {
	all := append([]*modules.Module(nil), candidates...)
	for _, plan := range plans {
		all = append(all, plan.Module)
	}
	seen := make(map[string]string, len(all))
	for _, mod := range all {
		if mod == nil {
			continue
		}
		identity, err := captureModuleObjectIdentity(mod)
		if err != nil {
			return fmt.Errorf("capture bundle: module identity for %s: %w", mod.ID, err)
		}
		if previous, exists := seen[mod.ID]; exists && previous != identity {
			return fmt.Errorf("capture bundle: ambiguous capture module identity for %s", mod.ID)
		}
		seen[mod.ID] = identity
	}
	return nil
}

// captureModuleObjectIdentity binds decisions to the exact semantic module
// object used by collection. Revision alone is insufficient for hand-built v1
// modules, while ID alone lets a foreign duplicate donate verifier authority.
func captureModuleObjectIdentity(mod *modules.Module) (string, error) {
	if mod == nil {
		return "", fmt.Errorf("module is nil")
	}
	canonical, err := json.Marshal(mod)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte("endstate\x00capture-module-object\x00v1\x00"))
	_, _ = hash.Write([]byte(mod.Revision))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write(canonical)
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ErrNothingCaptured ends a capture that had to hold settings and got none.
var ErrNothingCaptured = errors.New("no supported configuration files were captured; no setup was saved")

// CreateCaptureBundle creates either a v1 compatibility bundle or a
// structurally isolated v2 bundle. Only successful, nonempty generation
// captures enable v2.
func CreateCaptureBundle(request CaptureBundleRequest) (*CaptureBundleResult, error) {
	if strings.TrimSpace(request.ManifestPath) == "" || strings.TrimSpace(request.OutputPath) == "" {
		return nil, fmt.Errorf("capture bundle: manifestPath and outputPath are required")
	}
	// Validation mode rejects a registry secret contradiction before any I/O.
	// Production instead filters secrets and skips contradictory entries while
	// collecting, so one module never fails the whole capture.
	if request.ValidationContext != nil {
		selected := append([]*modules.Module(nil), request.Modules...)
		for _, plan := range request.GenerationPlans {
			selected = append(selected, plan.Module)
		}
		if err := preflightRegistryCaptureBoundaries(selected, request.ValidationContext); err != nil {
			return nil, err
		}
	}
	if err := validateCaptureModuleIdentities(request.Modules, request.GenerationPlans); err != nil {
		return nil, err
	}
	if request.ValidationContext != nil {
		moduleID := request.ValidationContext.Descriptor().ModuleID
		for _, target := range []struct {
			coordinate string
			path       string
		}{{"manifestPath", request.ManifestPath}, {"outputPath", request.OutputPath}} {
			if err := request.ValidationContext.ValidateSandboxPath(filepath.Clean(target.path)); err != nil {
				return nil, captureIsolation(moduleID, target.coordinate, "path", target.coordinate, err)
			}
		}
	}
	var baseManifest *manifest.Manifest
	var err error
	var validationCaptureApp *manifest.App
	if request.ValidationContext != nil && strings.EqualFold(request.ValidationContext.Descriptor().Inventory.Driver, "validation") {
		inventory := request.ValidationContext.Descriptor().Inventory
		expected := manifest.App{ID: inventory.AppID, Refs: map[string]string{"windows": inventory.Ref}, Driver: inventory.Driver, Source: inventory.Source, DisplayName: inventory.DisplayName}
		validationCaptureApp = &expected
		baseManifest, err = manifest.LoadManifestForValidationCapture(request.ManifestPath, expected)
	} else {
		baseManifest, err = manifest.LoadManifest(request.ManifestPath)
	}
	if err != nil {
		if request.ValidationContext != nil {
			return nil, captureIsolation(captureRequestModuleID(request), "manifestPath", "path", "manifestPath", validationmode.ErrUnsafePath)
		}
		if manifest.IsTooLarge(err) {
			return nil, errManifestTooLarge
		}
		return nil, fmt.Errorf("capture bundle: load source manifest: %w", err)
	}

	kept, err := openKept(request)
	if errors.Is(err, ErrNoSpace) {
		return nil, fmt.Errorf("%w that this capture updates. Free some space on the disk with the folder %s, then try again", ErrNoSpace, UnpackPlace())
	}
	if refused := (*NameError)(nil); errors.As(err, &refused) {
		return nil, refused
	}
	if err != nil {
		return nil, err
	}
	defer kept.close()

	stagingRoot, err := createCaptureWorkRoot(request.ValidationContext, StagingPrefix)
	if err != nil {
		return nil, fmt.Errorf("capture bundle: create staging root: %w", err)
	}
	defer removeStaging(stagingRoot)

	if request.OnStage != nil && (len(request.Modules) > 0 || len(request.GenerationPlans) > 0) {
		request.OnStage(StageSettings)
	}

	plans := append([]ConfigSetCapturePlan(nil), request.GenerationPlans...)
	sort.SliceStable(plans, func(left, right int) bool {
		return capturePlanIdentity(plans[left]) < capturePlanIdentity(plans[right])
	})
	configCaptures := make([]manifest.ConfigCapture, 0, len(plans))
	successfulGenerationModules := make([]*modules.Module, 0, len(plans))
	successfulPlans := make([]ConfigSetCapturePlan, 0, len(plans))
	diagnostics := append([]CaptureBundleDiagnostic(nil), request.PreplanningDiagnostics...)
	var generationWarnings []string
	sensitiveExcluded := 0
	for _, plan := range plans {
		capture, excluded, diagnostic, isolationErr := collectGenerationCapture(plan, stagingRoot, request.ValidationContext, &generationWarnings, request.Share)
		if isolationErr != nil {
			return nil, isolationErr
		}
		sensitiveExcluded += excluded
		if diagnostic != nil {
			diagnostics = append(diagnostics, *diagnostic)
			continue
		}
		warning, validationErr := validateCapturedPayload(plan, *capture, stagingRoot, request.ValidationContext)
		if validationErr != nil {
			return nil, validationErr
		}
		if warning != "" {
			generationWarnings = append(generationWarnings, warning)
		}
		configCaptures = append(configCaptures, *capture)
		successfulGenerationModules = append(successfulGenerationModules, plan.Module)
		successfulPlans = append(successfulPlans, plan)
	}
	sort.Slice(configCaptures, func(left, right int) bool { return configCaptures[left].CaptureID < configCaptures[right].CaptureID })
	sortCaptureDiagnostics(diagnostics)

	keptCaptures, err := kept.captures(stagingRoot, successfulGenerationModules, request.Modules, configCaptures)
	if err != nil {
		return nil, err
	}
	savedCaptures := slices.Concat(configCaptures, keptCaptures)
	slices.SortFunc(savedCaptures, func(a, b manifest.ConfigCapture) int { return strings.Compare(a.CaptureID, b.CaptureID) })

	manifestVersion := 1
	bundleSchemaVersion := "1.0"
	if len(savedCaptures) > 0 {
		manifestVersion = 2
		bundleSchemaVersion = "2.0"
	}
	captureModules := request.Modules
	var deniedModules []string
	if request.Share {
		// Drop account- and device-bound modules whole rather than scrubbing them.
		// Their value to a recipient is near zero and partially redacting a
		// credential-shaped store is a bad trade.
		captureModules, deniedModules = partitionShareDeniedModules(captureModules)
	}
	legacy, err := collectLegacyCaptureLanes(captureModules, stagingRoot, manifestVersion == 2, request.ValidationContext, request.omitsKeptOnly)
	if err != nil {
		return nil, err
	}
	if err := kept.flat(stagingRoot, manifestVersion == 2, legacy, successfulPlans); err != nil {
		return nil, err
	}
	if request.RequireUsefulPayload && !kept.any() && !slices.ContainsFunc(successfulGenerationModules, func(module *modules.Module) bool { return !request.IncidentalModules[module.ID] }) {
		useful := false
		for _, module := range legacy.modules {
			useful = useful || module.Status == LegacyCaptureStatusCaptured && module.FilesCaptured > 0
		}
		if !useful {
			return nil, fmt.Errorf("capture bundle: %w", ErrNothingCaptured)
		}
	}

	verifiedModules := append([]*modules.Module(nil), legacy.capturedModules...)
	verifiedModules = append(verifiedModules, successfulGenerationModules...)
	baseManifest.Verify, err = capturedModuleVerifies(verifiedModules, legacy.capturedValues, legacy.saved(stagingRoot))
	if err != nil {
		return nil, err
	}
	baseManifest.Verify = kept.verifies(baseManifest.Verify, legacy.restores, stagingRoot)
	homeOutside, err := kept.home(baseManifest, stagingRoot)
	if err != nil {
		return nil, err
	}
	for _, moduleID := range deniedModules {
		legacy.modules = append(legacy.modules, LegacyModuleCaptureResult{ModuleID: moduleID, Status: LegacyCaptureStatusSkipped, Reason: CaptureReasonAccountBound})
	}
	prepareCaptureManifest(baseManifest, manifestVersion, savedCaptures, legacy)
	if err := kept.tooManyParts(len(baseManifest.Restore)); err != nil {
		return nil, err
	}
	if baseManifest.ComputerID != "" { // a file for others says nothing of this capture
		baseManifest.UnreadSettings = unreadSettings(append(baseManifest.UnreadSettings, kept.unread(request.Modules)...), diagnostics, legacy.modules)
	}
	if request.Record != nil {
		request.Record(baseManifest, &CaptureBundleResult{ConfigCaptures: configCaptures, Diagnostics: diagnostics, LegacyModules: legacy.modules})
	}
	legacy.markByHand(successfulPlans, baseManifest.Restore)
	var redaction RedactionReport
	if request.Share {
		// Redact before the merge sniff, because redaction rewrites payload bytes
		// and the sniff decides on those bytes. Doing it the other way round could
		// classify a file that redaction then changes.
		var redactErr error
		redaction, redactErr = redactShareTree(stagingRoot, captureHostname(), captureAccount())
		if redactErr != nil {
			if request.ValidationContext != nil {
				return nil, captureIsolation(captureRequestModuleID(request), "share.redaction", "portable", "configs", validationmode.ErrUnsafePath)
			}
			return nil, fmt.Errorf("capture bundle: redact share payloads: %w", redactErr)
		}
		if redaction.FilesChanged > 0 { // a restore refuses a set whose files do not fit their checksums
			for i := range baseManifest.ConfigCaptures {
				capture := &baseManifest.ConfigCaptures[i]
				payload, err := containedHostPath(stagingRoot, capture.PayloadRoot)
				if err == nil {
					capture.PayloadManifest, err = BuildPayloadManifest(payload)
				}
				if err != nil {
					return nil, fmt.Errorf("capture bundle: checksums of the share payloads: %w", err)
				}
			}
		}
		// Decided at capture time and encoded in the restore types, so an older
		// engine applying this bundle still merges. Runs after the manifest is
		// assembled so it sees the final rewritten ./configs/ sources it needs to
		// sniff.
		baseManifest.Restore = preferMergeForShare(baseManifest.Restore, stagingRoot)
	}
	stagedManifest, err := resolveCapturePortable(request.ValidationContext, captureRequestModuleID(request), "manifest.publish", stagingRoot, "manifest.jsonc")
	if err != nil {
		return nil, err
	}
	manifestBytes, err := jsontext.MarshalIndent(baseManifest, "  ")
	if err != nil {
		return nil, fmt.Errorf("capture bundle: marshal manifest: %w", err)
	}
	if err := os.WriteFile(stagedManifest, manifestBytes, 0o644); err != nil {
		if request.ValidationContext != nil {
			return nil, captureIsolation(captureRequestModuleID(request), "manifest.publish", "portable", "manifest.jsonc", validationmode.ErrUnsafePath)
		}
		return nil, fmt.Errorf("capture bundle: write manifest: %w", err)
	}
	var strictErr error
	if validationCaptureApp != nil {
		_, strictErr = manifest.LoadProjectedManifestForValidationCapture(stagedManifest, *validationCaptureApp)
	} else {
		_, strictErr = manifest.LoadManifest(stagedManifest)
	}
	if strictErr != nil {
		if request.ValidationContext != nil {
			return nil, captureIsolation(captureRequestModuleID(request), "manifest.publish", "portable", "manifest.jsonc", validationmode.ErrUnsafePath)
		}
		if manifest.IsTooLarge(strictErr) {
			return nil, errManifestTooLarge
		}
		return nil, fmt.Errorf("capture bundle: strict final manifest validation: %w", strictErr)
	}

	captureIDs := make([]string, 0, len(savedCaptures))
	for _, capture := range savedCaptures {
		captureIDs = append(captureIDs, capture.CaptureID)
	}
	captureWarnings := append([]string(nil), legacy.warnings...)
	captureWarnings = append(captureWarnings, generationWarnings...)
	for _, denied := range deniedModules {
		captureWarnings = append(captureWarnings,
			"share mode omitted "+denied+": its configuration is account- or device-bound and is not portable to another person")
	}
	for _, diagnostic := range diagnostics {
		captureWarnings = append(captureWarnings, captureBundleDiagnosticWarning(diagnostic))
	}
	for index := range captureWarnings {
		captureWarnings[index] = withoutAccount(captureWarnings[index])
	}
	sort.Strings(captureWarnings)
	machineName := captureHostname()
	if request.Share || request.OmitMachineName {
		// The hostname is an identifier of the sender, and a share bundle is
		// handed to someone else.
		machineName = ""
	}
	metadata := BundleMetadata{
		SchemaVersion:         bundleSchemaVersion,
		CapturedAt:            time.Now().UTC().Format(time.RFC3339),
		MachineName:           machineName,
		EndstateVersion:       request.EndstateVersion,
		ConfigModulesIncluded: nonNilStrings(legacy.included),
		ConfigModulesSkipped:  nonNilStrings(legacy.skipped),
		CaptureWarnings:       nonNilStrings(captureWarnings),
		OS:                    cmp.Or(request.OS, runtime.GOOS),
		Share:                 request.Share,
		Name:                  request.Name,
	}
	if request.Share {
		metadata.Redaction = &redaction
	}
	if manifestVersion == 2 {
		metadata.ManifestVersion = manifestVersion
		metadata.ConfigCapturesIncluded = nonNilStrings(captureIDs)
	}
	metadataBytes, err := jsontext.MarshalIndent(metadata, "  ")
	if err != nil {
		return nil, fmt.Errorf("capture bundle: marshal metadata: %w", err)
	}
	metadataPath, err := resolveCapturePortable(request.ValidationContext, captureRequestModuleID(request), "metadata.publish", stagingRoot, "metadata.json")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(metadataPath, metadataBytes, 0o644); err != nil {
		if request.ValidationContext != nil {
			return nil, captureIsolation(captureRequestModuleID(request), "metadata.publish", "portable", "metadata.json", validationmode.ErrUnsafePath)
		}
		return nil, fmt.Errorf("capture bundle: write metadata: %w", err)
	}
	if request.LooksAtEnd != nil {
		request.Looks = request.LooksAtEnd()
	}
	if err := writeLooks(stagingRoot, request.Looks); err != nil {
		return nil, fmt.Errorf("capture bundle: write looks: %w", err)
	}
	saved := settingsInSave(stagingRoot, legacy, successfulPlans, baseManifest.Restore)
	if request.OnStage != nil {
		request.OnStage(StagePackaging)
	}
	earlier, homeNotHeld := kept.report(homeOutside), homeFilesNotHeld(*baseManifest, stagingRoot)
	keptOnly, keptOnlyChanges := keptOnlyInBundle(stagingRoot, legacy, request, kept)
	earlier = append(earlier, keptOnlyChanges...)
	kept.forgetFiles() // the archive needs memory for each file too
	search := newLoginSearch(baseManifest, legacy.stages, successfulPlans, request.Keep)
	if err := writeCaptureZipAtomicallyUsing(stagingRoot, request.OutputPath, request.ValidationContext != nil, publishSave, search); err != nil {
		if request.ValidationContext != nil {
			return nil, captureIsolation(captureRequestModuleID(request), "outputPath", "path", "outputPath", validationmode.ErrUnsafePath)
		}
		return nil, err
	}

	return &CaptureBundleResult{
		BundleSchemaVersion:    bundleSchemaVersion,
		ManifestVersion:        manifestVersion,
		ConfigCaptures:         append([]manifest.ConfigCapture(nil), configCaptures...),
		LegacyConfigLanes:      append([]manifest.LegacyConfigLane(nil), legacy.lanes...),
		ConfigCapturesIncluded: nonNilStrings(captureIDs),
		ConfigModulesIncluded:  nonNilStrings(legacy.included),
		ConfigModulesSkipped:   nonNilStrings(legacy.skipped),
		Diagnostics:            append([]CaptureBundleDiagnostic(nil), diagnostics...),
		CaptureWarnings:        nonNilStrings(captureWarnings),
		LegacyModules:          cloneLegacyModuleResults(legacy.modules),
		SensitiveExcluded:      sensitiveExcluded,
		Earlier:                earlier,
		KeptOnly:               keptOnly,
		Saved:                  saved,
		HomeNotHeld:            homeNotHeld,
		Logins:                 search.owned(search.found),
		Cut:                    search.owned(redaction.cut),
	}, nil
}

func (request CaptureBundleRequest) omitsKeptOnly(id string) bool {
	return request.Share || request.WithoutKept[id]
}

func collectGenerationCapture(plan ConfigSetCapturePlan, stagingRoot string, context *validationmode.Context, warnings *[]string, share bool) (*manifest.ConfigCapture, int, *CaptureBundleDiagnostic, error) {
	diagnostic := capturePlanDiagnostic(plan)
	collection, err := CollectConfigSetWithValidation(plan, stagingRoot, context)
	if err != nil {
		var isolation *CaptureIsolationError
		if errors.As(err, &isolation) {
			return nil, 0, nil, err
		}
		diagnostic.Status = CaptureBundleStatusFailed
		diagnostic.Code = captureBundleErrorCode(err)
		diagnostic.Detail = err.Error()
		return nil, 0, &diagnostic, nil
	}
	if len(collection.unportableNames) > 0 {
		if share {
			*warnings = append(*warnings, fmt.Sprintf("Some %s settings have names Endstate cannot carry.", plan.Module.DisplayName))
		} else {
			for _, name := range collection.unportableNames {
				*warnings = append(*warnings, fmt.Sprintf("Endstate left %s settings %q behind because of the name.", plan.Module.DisplayName, withoutAccount(name)))
			}
		}
	}
	if collection.FilesCollected == 0 {
		removeCapturePayload(stagingRoot, collection.PayloadRoot)
		diagnostic.Status = CaptureBundleStatusSkipped
		diagnostic.Code = CaptureBundleDiagnosticEmpty
		diagnostic.Detail = "generation capture produced no regular files"
		diagnostic.Withheld = collection.SecretsExcluded > 0
		return nil, collection.SecretsExcluded, &diagnostic, nil
	}
	payloadHost, err := resolveCapturePortable(context, plan.Module.ID, "payloadRoot", stagingRoot, collection.PayloadRoot)
	if err != nil {
		removeCapturePayload(stagingRoot, collection.PayloadRoot)
		if context != nil {
			return nil, collection.SecretsExcluded, nil, captureIsolation(plan.Module.ID, "payloadRoot", "portable", collection.PayloadRoot, validationmode.ErrUnsafePath)
		}
		diagnostic.Status = CaptureBundleStatusFailed
		diagnostic.Code = ConfigCaptureUnsafePath
		diagnostic.Detail = err.Error()
		return nil, collection.SecretsExcluded, &diagnostic, nil
	}
	payloadManifest, err := BuildPayloadManifest(payloadHost)
	if err == nil {
		err = VerifyPayloadManifest(payloadHost, payloadManifest)
	}
	if err != nil {
		removeCapturePayload(stagingRoot, collection.PayloadRoot)
		if context != nil {
			return nil, collection.SecretsExcluded, nil, captureIsolation(plan.Module.ID, "payloadRoot", "portable", collection.PayloadRoot, validationmode.ErrUnsafePath)
		}
		diagnostic.Status = CaptureBundleStatusFailed
		diagnostic.Code = captureBundleErrorCode(err)
		diagnostic.Detail = err.Error()
		return nil, collection.SecretsExcluded, &diagnostic, nil
	}
	snapshot, err := WriteModuleSnapshot(stagingRoot, plan.Module)
	if err != nil {
		removeCapturePayload(stagingRoot, collection.PayloadRoot)
		if context != nil {
			return nil, collection.SecretsExcluded, nil, captureIsolation(plan.Module.ID, "captureModule.snapshotPath", "portable", "provenance/modules", validationmode.ErrUnsafePath)
		}
		diagnostic.Status = CaptureBundleStatusFailed
		diagnostic.Code = captureBundleErrorCode(err)
		diagnostic.Detail = err.Error()
		return nil, collection.SecretsExcluded, &diagnostic, nil
	}

	capture := projectConfigCapture(plan, collection.PayloadRoot, payloadManifest, snapshot)
	return &capture, collection.SecretsExcluded, nil, nil
}

func projectConfigCapture(plan ConfigSetCapturePlan, payloadRoot string, payloadManifest []manifest.PayloadManifestEntry, snapshot ModuleSnapshot) manifest.ConfigCapture {
	evidence := plan.Instance.Evidence
	return manifest.ConfigCapture{
		CaptureID:      CaptureID(plan.Module.ID, plan.Set.ID, plan.Instance.ID),
		ModuleID:       plan.Module.ID,
		ConfigSetID:    plan.Set.ID,
		SourcePlatform: plan.Module.Platform,
		SourceInstance: manifest.ConfigSourceInstance{
			ID:                plan.Instance.ID,
			DetectorID:        plan.Instance.DetectorID,
			RawVersion:        plan.Instance.Version.Raw,
			NormalizedVersion: plan.Instance.Version.Normalized,
			Evidence: &manifest.ConfigSourceInstanceEvidence{
				Type: evidence.Type, AppID: evidence.AppID, Backend: evidence.Backend,
				Platform: evidence.Platform, Ref: evidence.Ref, Driver: evidence.Driver,
			},
		},
		SourceGeneration:            plan.Generation.ID,
		SourceGenerationFingerprint: plan.Generation.Fingerprint,
		CaptureModule: manifest.CaptureModuleProvenance{
			SchemaVersion: plan.Module.AuthoredSchemaVersion(), ContentHash: snapshot.ContentHash, SnapshotPath: snapshot.Path,
		},
		PayloadRoot:     payloadRoot,
		PayloadManifest: payloadManifest,
	}
}

// validateCapturedPayload runs the target generation's own declarative
// validations against the freshly staged payload — the identical rules restore
// staging will later enforce (migration.Stage -> configvalidate.ValidateStaging,
// configrestore -> ValidateResolved). Before this ran at capture time a payload
// that could never pass those rules was still shipped, and the user only found
// out when a restore refused it on another machine.
//
// A payload that fails is KEPT, not dropped: restore staging will refuse it
// anyway, so dropping here would silently strip the user's settings with no
// record, contrary to the invariant that losing settings must never be an
// invisible downgrade. Instead the caller surfaces a friendly warning marking
// the set as possibly-unrestorable, and returns "" when the payload is clean.
func validateCapturedPayload(plan ConfigSetCapturePlan, capture manifest.ConfigCapture, stagingRoot string, context *validationmode.Context) (string, error) {
	if plan.Generation == nil || len(plan.Generation.Validate) == 0 {
		return "", nil
	}
	payloadHost, err := resolveCapturePortable(context, plan.Module.ID, "payloadRoot", stagingRoot, capture.PayloadRoot)
	if err != nil {
		if context != nil {
			return "", err
		}
		return "", nil
	}
	if err := configvalidate.ValidateStaging(payloadHost, configvalidate.ForSave(payloadHost, plan.Generation.Validate)); err != nil {
		return capturePayloadValidationWarning(plan.Module), nil
	}
	return "", nil
}

// capturePayloadValidationWarning renders the user-facing, jargon-free warning
// for a captured set that cannot pass its module's restore-staging validations.
func capturePayloadValidationWarning(mod *modules.Module) string {
	name := ""
	if mod != nil {
		name = strings.TrimSpace(mod.DisplayName)
		if name == "" {
			name = legacyModuleDirName(mod.ID)
		}
	}
	if name == "" {
		name = "an app"
	}
	return fmt.Sprintf("Settings for %s were saved but may not restore cleanly on another machine.", name)
}

type legacyCaptureCollection struct {
	lanes           []manifest.LegacyConfigLane
	restores        []manifest.RestoreEntry
	moduleIDs       []string
	capturedModules []*modules.Module
	// capturedValues holds, per captured module ID, the named registry values
	// read on this PC. Restore and verify entries bind to them.
	capturedValues  map[string][]CapturedRegistryValue
	included        []string
	skipped         []string
	warnings        []string
	modules         []LegacyModuleCaptureResult
	omittedKeptOnly map[string]map[int]bool
	// stages are the modules whose restore entries the bundle carries.
	stages []stagedLegacyRestores
}

// legacyModuleRead is what the settings of one module gave, before a save says anything about it.
type legacyModuleRead struct {
	workRoot        string
	left            []leftOut
	kept            *keptOnlyCollector
	emptyFolders    map[string]struct{}
	files           []string
	large           map[int]struct{}
	secretsExcluded int
	fileErr         error // this module fails, and the save goes on
	registryKeys    RegistryCollection
	registryErr     error
	registryValues  RegistryCollection
	valuesErr       error
	err             error // the save fails
}

// readLegacyModule copies the settings of mod to a work folder that the caller removes. It touches nothing
// that the reading of another module uses.
func readLegacyModule(mod *modules.Module, context *validationmode.Context, omitKeptOnly func(string) bool) *legacyModuleRead {
	read := &legacyModuleRead{emptyFolders: map[string]struct{}{}}
	if read.workRoot, read.err = createCaptureWorkRoot(context, LegacyStagingPrefix); read.err != nil {
		read.err = fmt.Errorf("capture bundle: create legacy staging for %s: %w", mod.ID, read.err)
		return read
	}
	if len(mod.KeptOnly) > 0 && mod.Config == nil {
		read.kept = &keptOnlyCollector{
			omit:  omitKeptOnly != nil && omitKeptOnly(mod.ID),
			rules: mod.KeptOnly, sources: map[string][]int{}, aliases: map[string][]int{}, omitted: map[int]bool{},
		}
	}
	isolated := func(err error) bool { // it ends the save, and nothing more is read
		var isolation *CaptureIsolationError
		if errors.As(err, &isolation) {
			read.err = err
		}
		return read.err != nil
	}
	read.files, read.secretsExcluded, read.fileErr = collectConfigFiles(mod, read.workRoot, context, &read.left, read.kept, read.emptyFolders)
	isolated(read.fileErr)
	if read.fileErr != nil {
		return read
	}
	if read.registryKeys, read.registryErr = collectRegistryKeyCapture(mod, read.workRoot, context); isolated(read.registryErr) {
		return read
	}
	if read.registryValues, read.valuesErr = collectRegistryValueCapture(mod, read.workRoot, context); isolated(read.valuesErr) {
		return read
	}
	var err error
	if read.files, read.large, err = removeTooLarge(mod, legacyModuleDirName(mod.ID), read.workRoot, read.files, &read.left); err != nil {
		read.err = fmt.Errorf("capture bundle: module %s: %w", mod.ID, err)
	}
	return read
}

// maxModulesAtOnce bounds the modules whose settings are read side by side: each can hold a file of its
// settings in memory and start a program that reads the registry.
var maxModulesAtOnce = 6

// eachModule calls read for each index below n, side by side, and none after one gives false. In a validation
// one follows the other.
func eachModule(n int, context *validationmode.Context, read func(int) (goOn bool)) {
	atOnce := min(maxModulesAtOnce, runtime.NumCPU())
	if context != nil {
		atOnce = 1
	}
	safepath.SideBySide(atOnce, n, read)
}

func collectLegacyCaptureLanes(candidates []*modules.Module, stagingRoot string, mixedV2 bool, context *validationmode.Context, omitKeptOnly func(string) bool) (*legacyCaptureCollection, error) {
	legacy := &legacyCaptureCollection{capturedValues: map[string][]CapturedRegistryValue{}, omittedKeptOnly: map[string]map[int]bool{}}
	mods := append([]*modules.Module(nil), candidates...)
	sort.SliceStable(mods, func(left, right int) bool {
		if mods[left] == nil {
			return false
		}
		if mods[right] == nil {
			return true
		}
		return mods[left].ID < mods[right].ID
	})
	seen := make(map[string]struct{}, len(mods))
	mods = slices.DeleteFunc(mods, func(mod *modules.Module) bool {
		if mod == nil || mod.EffectiveSchemaVersion() != 1 {
			return true
		}
		_, duplicate := seen[mod.ID]
		seen[mod.ID] = struct{}{}
		return duplicate
	})
	// Each module has a work folder of its own, so their settings are read side by side. What a save says
	// about them is put together below, in the order of the modules.
	reads := make([]*legacyModuleRead, len(mods))
	defer func() {
		for _, read := range reads {
			if read != nil && read.workRoot != "" {
				_ = os.RemoveAll(read.workRoot)
			}
		}
	}()
	eachModule(len(mods), context, func(i int) bool {
		if mixedV2 && len(mods[i].Restore) == 0 {
			return true
		}
		reads[i] = readLegacyModule(mods[i], context, omitKeptOnly)
		return reads[i].err == nil
	})
	staged := make([]stagedLegacyRestores, 0, len(mods))
	for i, mod := range mods {
		shortID := legacyModuleDirName(mod.ID)
		if mixedV2 && len(mod.Restore) == 0 {
			legacy.skipped = append(legacy.skipped, shortID)
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s: captured legacy payload has no flat restore actions", mod.ID))
			legacy.modules = append(legacy.modules, LegacyModuleCaptureResult{ModuleID: mod.ID, Paths: []string{}, Status: LegacyCaptureStatusSkipped, Reason: CaptureReasonNoRestore})
			continue
		}
		read := reads[i]
		if read.err != nil {
			return nil, read.err
		}
		workRoot, left, emptyFolders := read.workRoot, read.left, read.emptyFolders
		fileCollected, secretsExcluded := read.files, read.secretsExcluded
		if read.kept != nil {
			legacy.omittedKeptOnly[mod.ID] = read.kept.omitted
		}
		if read.fileErr != nil {
			_ = os.RemoveAll(workRoot)
			legacy.skipped = append(legacy.skipped, shortID)
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s: %v", mod.ID, read.fileErr))
			legacy.modules = append(legacy.modules, LegacyModuleCaptureResult{
				ModuleID: mod.ID, Paths: []string{}, SecretsExcluded: secretsExcluded, Status: LegacyCaptureStatusFailed,
				Reason: collectionFailureReason(read.fileErr, workRoot),
			})
			continue
		}
		registryKeys, registryErr := read.registryKeys, read.registryErr
		registryValues, registryValuesErr := read.registryValues, read.valuesErr
		hadCollectionError := registryErr != nil || registryValuesErr != nil
		if registryErr != nil {
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s registry: %v", mod.ID, registryErr))
		}
		if registryValuesErr != nil {
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s registry values: %v", mod.ID, registryValuesErr))
		}
		secretsExcluded += registryKeys.SecretsExcluded
		conflicts := append(append([]modules.RegistryCaptureConflict(nil), registryKeys.Conflicts...), registryValues.Conflicts...)
		moduleWarnings := leftOutWarnings(mod, left)
		if len(conflicts) > 0 {
			warning := RegistrySecretConflictWarning(mod)
			legacy.warnings = append(legacy.warnings, warning)
			moduleWarnings = append(moduleWarnings, warning)
		}
		// Explain each setting that could not be carried before the empty exit
		// below: a module without any value still owes the user these warnings.
		unbound, unboundWarnings := unboundRegistryRestores(mod, registryValues, registryValuesErr)
		maps.Copy(unbound, read.large)
		for index, restore := range mod.Restore {
			if _, empty := emptyFolders[PortableSource(rewriteSourcePath(restore.Source, shortID))]; empty {
				unbound[index] = struct{}{}
			}
		}
		moduleWarnings = append(moduleWarnings, unboundWarnings...)
		collected := append(fileCollected, registryKeys.Paths...)
		collected = append(collected, registryValues.Paths...)
		reason := registryLossReason(workRoot, registryErr, registryValuesErr, registryValues.Unreadable, conflicts)
		if lost := leftOutReason(left); lost != "" && reason != CaptureReasonNotReadable && reason != CaptureReasonRequiredFileMissing {
			reason = lost
		}
		if len(collected) == 0 {
			_ = os.RemoveAll(workRoot)
			if reason == "" && secretsExcluded > 0 {
				reason = CaptureReasonWithheld
			} else if reason == "" {
				reason = CaptureReasonNotFound
			}
			legacy.skipped = append(legacy.skipped, shortID)
			status := LegacyCaptureStatusSkipped
			if hadCollectionError || leftOutReason(left) == CaptureReasonNotReadable {
				status = LegacyCaptureStatusFailed
			}
			legacy.modules = append(legacy.modules, LegacyModuleCaptureResult{
				ModuleID: mod.ID, Paths: []string{}, SecretsExcluded: secretsExcluded, Status: status,
				Conflicts: conflicts, Warnings: moduleWarnings, Reason: reason,
			})
			continue
		}

		layoutID := shortID
		legacyCaptureID := ""
		var err error
		if mixedV2 {
			legacyCaptureID = LegacyCaptureID(mod.ID)
			// The full LegacyCaptureID stays the lane's identity; the on-disk
			// folder gets a human-readable name so mixed-v2 bundles read like
			// plain v1 ones (configs/powertoys-135f78ef/) instead of an opaque
			// configs/legacy-<64hex>/.
			layoutID = strings.TrimPrefix(ConfigPayloadRoot(mod.ID, legacyCaptureID), "configs/")
		}
		sourceRoot := filepath.Join(workRoot, "configs", shortID)
		if context != nil {
			sourceRoot, err = resolveCapturePortable(context, mod.ID, "legacy.sourceRoot", workRoot, path.Join("configs", shortID))
			if err != nil {
				_ = os.RemoveAll(workRoot)
				return nil, err
			}
		}
		destinationRoot, err := resolveCapturePortable(context, mod.ID, "legacy.payloadRoot", stagingRoot, path.Join("configs", layoutID))
		if err != nil {
			_ = os.RemoveAll(workRoot)
			return nil, fmt.Errorf("capture bundle: legacy root for %s: %w", mod.ID, err)
		}
		if err := os.MkdirAll(filepath.Dir(destinationRoot), 0o755); err != nil {
			_ = os.RemoveAll(workRoot)
			if context != nil {
				return nil, captureIsolation(mod.ID, "legacy.payloadRoot", "portable", path.Join("configs", layoutID), validationmode.ErrUnsafePath)
			}
			return nil, fmt.Errorf("capture bundle: create legacy parent for %s: %w", mod.ID, err)
		}
		if err := os.Rename(sourceRoot, destinationRoot); err != nil {
			_ = os.RemoveAll(workRoot)
			if context != nil {
				return nil, captureIsolation(mod.ID, "legacy.payloadRoot", "portable", path.Join("configs", layoutID), validationmode.ErrUnsafePath)
			}
			return nil, fmt.Errorf("capture bundle: stage legacy payload for %s: %w", mod.ID, err)
		}
		_ = os.RemoveAll(workRoot)

		legacy.included = append(legacy.included, shortID)
		legacy.moduleIDs = append(legacy.moduleIDs, mod.ID)
		legacy.capturedModules = append(legacy.capturedModules, mod)
		legacy.capturedValues[mod.ID] = registryValues.Values
		legacy.modules = append(legacy.modules, LegacyModuleCaptureResult{
			ModuleID:        mod.ID,
			Paths:           rewriteLegacyCollectionPaths(collected, shortID, layoutID),
			FilesCaptured:   len(collected),
			SecretsExcluded: secretsExcluded,
			Status:          LegacyCaptureStatusCaptured,
			Conflicts:       conflicts,
			Warnings:        moduleWarnings,
			Reason:          reason,
		})
		if mixedV2 {
			legacy.lanes = append(legacy.lanes, manifest.LegacyConfigLane{
				CaptureID: legacyCaptureID, ModuleID: mod.ID, ModuleSchemaVersion: 1, PayloadRoot: path.Join("configs", layoutID),
			})
		}
		staged = append(staged, stagedLegacyRestores{
			mod: mod, shortID: shortID, layoutID: layoutID, legacyCaptureID: legacyCaptureID,
			values: registryValues.Values, unbound: unbound,
		})
	}

	// Capture-time target-collision guard (defense-in-depth behind the
	// catalog-integrity invariant): only successfully captured modules are staged
	// above, so resolving collisions here — after collection, before emitting
	// restore entries — keeps exactly one deterministic winner per overlapping
	// target. Without this, two modules claiming the same target both ship a
	// restore entry and the restore planner then fails BOTH sets
	// (internal/planner/config_collision.go), leaving the colliding settings
	// silently unrestorable.
	dropped, collided := resolveLegacyTargetCollisions(staged)
	if collided {
		legacy.warnings = append(legacy.warnings, captureTargetCollisionWarning)
	}
	for _, stage := range staged {
		dropSet := dropped[stage.mod.ID]
		entries := make([]manifest.RestoreEntry, 0, len(stage.mod.Restore))
		for restoreIndex, restore := range stage.mod.Restore {
			if _, drop := dropSet[restoreIndex]; drop {
				continue
			}
			if _, unbound := stage.unbound[restoreIndex]; unbound {
				continue
			}
			entry := rewriteLegacyRestore(restore, stage.layoutID)
			if valueType, data, bound := boundRegistryValue(restore, stage.values); bound {
				entry.ValueType, entry.Data = valueType, data
			}
			// Module provenance travels with every bundle, not just mixed-v2 ones.
			// Without it, only the source path of an entry says to which module it
			// belongs, so --only and a restore filter could leave it out.
			entry.FromModule = stage.mod.ID
			// LegacyCaptureID stays v2-only: the v1 input validator rejects a
			// manifest that carries explicit v2 legacy identity.
			if mixedV2 {
				entry.LegacyCaptureID = stage.legacyCaptureID
			}
			entries = append(entries, entry)
		}
		// Every restore entry this module declared lost a target collision, so it
		// contributes nothing to the flat restore list. Keeping its lane would
		// leave a lane no restore entry references — which strict manifest
		// validation rejects, failing the whole capture — over a payload the
		// winner already restores. Drop the lane with the entries instead of
		// shipping half a module.
		if len(entries) == 0 && len(stage.mod.Restore) > 0 {
			reason := CaptureReasonNoRestore
			if len(dropSet) > 0 {
				reason = CaptureReasonDuplicateSettings
			}
			legacy.dropLegacyLane(stage, stagingRoot, reason)
			continue
		}
		legacy.restores = append(legacy.restores, entries...)
		legacy.stages = append(legacy.stages, stage)
		if len(dropSet) > 0 {
			lost := make([]manifest.RestoreEntry, 0, len(dropSet))
			for restoreIndex := range dropSet {
				lost = append(lost, rewriteLegacyRestore(stage.mod.Restore[restoreIndex], stage.layoutID))
			}
			legacy.dropPlaces(stage, lost, stagingRoot)
		}
	}
	sort.Strings(legacy.included)
	sort.Strings(legacy.skipped)
	sort.Strings(legacy.warnings)
	sort.Strings(legacy.moduleIDs)
	sort.Slice(legacy.lanes, func(left, right int) bool { return legacy.lanes[left].CaptureID < legacy.lanes[right].CaptureID })
	sort.SliceStable(legacy.restores, func(left, right int) bool {
		return restoreSortKey(legacy.restores[left]) < restoreSortKey(legacy.restores[right])
	})
	sort.Slice(legacy.modules, func(left, right int) bool { return legacy.modules[left].ModuleID < legacy.modules[right].ModuleID })
	return legacy, nil
}

func createCaptureWorkRoot(context *validationmode.Context, prefix string) (string, error) {
	if context == nil {
		return makeUnpacked(prefix)
	}
	parent := filepath.Join(context.Root(), "state", "capture-work")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", captureIsolation(context.Descriptor().ModuleID, "capture.workRoot", "portable", "capture-work", validationmode.ErrUnsafePath)
	}
	if err := context.ValidateSandboxPath(parent); err != nil {
		return "", captureIsolation(context.Descriptor().ModuleID, "capture.workRoot", "portable", "capture-work", err)
	}
	root, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return "", captureIsolation(context.Descriptor().ModuleID, "capture.workRoot", "portable", "capture-work", validationmode.ErrUnsafePath)
	}
	return root, nil
}

func captureRequestModuleID(request CaptureBundleRequest) string {
	if request.ValidationContext != nil {
		return request.ValidationContext.Descriptor().ModuleID
	}
	return "capture"
}

// stagedLegacyRestores holds a successfully captured schema-v1 module whose
// restore entries are emitted only after the capture-time collision guard has
// picked a winner for every overlapping target.
type stagedLegacyRestores struct {
	mod             *modules.Module
	shortID         string
	layoutID        string
	legacyCaptureID string
	// values are the named registry values captured for this module.
	values []CapturedRegistryValue
	// unbound lists registry-set restore indices that name a captured value
	// which was absent or of an unsupported type, and restores whose source
	// file is too large or whose source folder yielded no file.
	unbound map[int]struct{}
}

// dropLegacyLane removes every trace of a staged module that lost all of its
// restore entries to target collisions: the lane, the manifest module listing,
// and the staged payload nothing would restore. The module is reported as
// skipped rather than captured so the capture summary matches what the bundle
// actually carries.
func (legacy *legacyCaptureCollection) dropLegacyLane(stage stagedLegacyRestores, stagingRoot, reason string) {
	lanes := legacy.lanes[:0]
	for _, lane := range legacy.lanes {
		if lane.ModuleID != stage.mod.ID {
			lanes = append(lanes, lane)
		}
	}
	legacy.lanes = lanes

	moduleIDs := legacy.moduleIDs[:0]
	for _, moduleID := range legacy.moduleIDs {
		if moduleID != stage.mod.ID {
			moduleIDs = append(moduleIDs, moduleID)
		}
	}
	legacy.moduleIDs = moduleIDs

	included := legacy.included[:0]
	for _, shortID := range legacy.included {
		if shortID != stage.shortID {
			included = append(included, shortID)
		}
	}
	legacy.included = included
	legacy.skipped = append(legacy.skipped, stage.shortID)

	for index, module := range legacy.modules {
		if module.ModuleID != stage.mod.ID {
			continue
		}
		legacy.modules[index].Status = LegacyCaptureStatusSkipped
		legacy.modules[index].Paths = []string{}
		legacy.modules[index].FilesCaptured = 0
		if reason == CaptureReasonDuplicateSettings || legacy.modules[index].Reason == "" {
			legacy.modules[index].Reason = reason
		}
	}

	if payloadRoot, err := containedHostPath(stagingRoot, path.Join("configs", stage.layoutID)); err == nil {
		_ = os.RemoveAll(payloadRoot)
	}
}

// dropPlaces takes the files of lost out of a module that keeps other restore entries: another module
// has the place of each lost entry. The module says so with its reason.
func (legacy *legacyCaptureCollection) dropPlaces(stage stagedLegacyRestores, lost []manifest.RestoreEntry, stagingRoot string) {
	layout := filepath.Join(stagingRoot, "configs", stage.layoutID)
	for _, entry := range lost {
		from, err := savedPath(stagingRoot, PortableSource(entry.Source))
		if !isRelative(entry.Source) || err != nil {
			continue
		}
		var files []string
		_ = filepath.WalkDir(from, func(file string, item fs.DirEntry, err error) error {
			if err == nil && !item.IsDir() {
				files = append(files, file)
			}
			return nil
		})
		for _, file := range files {
			name, err := filepath.Rel(stagingRoot, file)
			if err != nil || restoreReads(legacy.restores, filepath.ToSlash(name)) {
				continue
			}
			_ = os.Remove(file)
			for folder := filepath.Dir(file); folder != layout && os.Remove(folder) == nil; folder = filepath.Dir(folder) {
				continue // a folder with something else in it stays
			}
		}
	}
	for index := range legacy.modules {
		module := &legacy.modules[index]
		if module.ModuleID != stage.mod.ID {
			continue
		}
		module.Reason = CaptureReasonDuplicateSettings
		module.Paths = slices.DeleteFunc(module.Paths, func(saved string) bool {
			_, err := os.Lstat(filepath.Join(stagingRoot, filepath.FromSlash(saved)))
			return os.IsNotExist(err)
		})
		module.FilesCaptured = len(module.Paths)
	}
}

// resolveLegacyTargetCollisions expands every staged module's restore targets to
// canonical claims (the same host transform the restore planner applies) and,
// for each cross-module overlap, drops the losing module's colliding restore
// entry. It returns the per-module set of restore indices to drop and whether
// any collision was resolved. Two entries within one module may legitimately
// re-target the same path, so only cross-module overlaps are collisions.
func resolveLegacyTargetCollisions(staged []stagedLegacyRestores) (map[string]map[int]struct{}, bool) {
	type indexedClaim struct {
		stageIndex   int
		restoreIndex int
		claim        configtarget.Claim
	}
	claims := make([]indexedClaim, 0)
	for stageIndex, stage := range staged {
		for restoreIndex, restore := range stage.mod.Restore {
			if _, unbound := stage.unbound[restoreIndex]; unbound {
				// An entry that will not be emitted claims no target, so it
				// can never displace another module's captured value.
				continue
			}
			claim, ok := legacyRestoreClaim(restore)
			if !ok {
				continue
			}
			claims = append(claims, indexedClaim{stageIndex: stageIndex, restoreIndex: restoreIndex, claim: claim})
		}
	}

	dropped := make(map[string]map[int]struct{})
	markDrop := func(moduleID string, restoreIndex int) {
		set := dropped[moduleID]
		if set == nil {
			set = make(map[int]struct{})
			dropped[moduleID] = set
		}
		set[restoreIndex] = struct{}{}
	}

	collided := false
	for left := 0; left < len(claims); left++ {
		for right := left + 1; right < len(claims); right++ {
			leftClaim, rightClaim := claims[left], claims[right]
			if leftClaim.stageIndex == rightClaim.stageIndex {
				continue
			}
			if !configtarget.ClaimsOverlap(leftClaim.claim, rightClaim.claim) {
				continue
			}
			leftMod := staged[leftClaim.stageIndex].mod
			rightMod := staged[rightClaim.stageIndex].mod
			if legacyModuleBeats(leftMod, rightMod) {
				markDrop(rightMod.ID, rightClaim.restoreIndex)
			} else {
				markDrop(leftMod.ID, leftClaim.restoreIndex)
			}
			collided = true
		}
	}
	return dropped, collided
}

// legacyRestoreClaim expands a schema-v1 restore target to its canonical claim
// using the exact host transform resolveRestoreTarget applies in the planner.
// Legacy modules carry no config instance, so an empty instance is used and only
// environment variables in the module-authored target are expanded. Restore
// types that declare no comparable target, or that fail to expand, are skipped
// so the guard only ever acts on a positively detected overlap.
func legacyRestoreClaim(restore modules.RestoreDef) (configtarget.Claim, bool) {
	var instance modules.ConfigInstance
	switch restore.Type {
	case "copy", "merge-json", "merge-ini", "append", "delete-glob":
		target, err := modules.ExpandInstancePath(restore.Target, instance, modules.HostPath)
		if err != nil {
			return configtarget.Claim{}, false
		}
		return configtarget.Claim{Kind: configtarget.Filesystem, Canonical: configtarget.CanonicalFilesystem(target)}, true
	case "registry-set":
		key, err := modules.ExpandInstanceTemplate(restore.Key, instance)
		if err != nil {
			return configtarget.Claim{}, false
		}
		valueName, err := modules.ExpandInstanceTemplate(restore.ValueName, instance)
		if err != nil {
			return configtarget.Claim{}, false
		}
		return configtarget.Claim{Kind: configtarget.Registry, Canonical: configtarget.CanonicalRegistry(key, valueName)}, true
	default:
		return configtarget.Claim{}, false
	}
}

// legacyModulePrecedence scores a module's matcher identity for collision
// tie-breaking. Higher wins: a package-identified module (winget/chocolatey)
// beats an installed-application match (exe/uninstall display name), which beats
// a pathExists-only module. This is the "more-specific matcher" ladder the
// collision precedence rule refers to.
func legacyModulePrecedence(mod *modules.Module) int {
	switch {
	case len(mod.Matches.Winget) > 0 || len(mod.Matches.Chocolatey) > 0:
		return 3
	case len(mod.Matches.Exe) > 0 || len(mod.Matches.UninstallDisplayName) > 0:
		return 2
	default:
		return 1
	}
}

// legacyModuleBeats reports whether left deterministically wins a target
// collision over right: higher matcher precedence first, then the
// lexicographically smaller module ID. Module IDs are unique, so this is a total
// order and always yields a single winner.
func legacyModuleBeats(left, right *modules.Module) bool {
	leftScore, rightScore := legacyModulePrecedence(left), legacyModulePrecedence(right)
	if leftScore != rightScore {
		return leftScore > rightScore
	}
	return left.ID < right.ID
}

func rewriteLegacyCollectionPaths(values []string, oldLayoutID, newLayoutID string) []string {
	paths := make([]string, 0, len(values))
	oldPrefix := "configs/" + oldLayoutID
	newPrefix := "configs/" + newLayoutID
	for _, value := range values {
		normalized := filepath.ToSlash(value)
		if normalized == oldPrefix || strings.HasPrefix(normalized, oldPrefix+"/") {
			normalized = newPrefix + strings.TrimPrefix(normalized, oldPrefix)
		}
		paths = append(paths, normalized)
	}
	sort.Strings(paths)
	return paths
}

func cloneLegacyModuleResults(values []LegacyModuleCaptureResult) []LegacyModuleCaptureResult {
	if values == nil {
		return []LegacyModuleCaptureResult{}
	}
	cloned := make([]LegacyModuleCaptureResult, len(values))
	for index, value := range values {
		cloned[index] = value
		cloned[index].Paths = nonNilStrings(value.Paths)
	}
	return cloned
}

// saved returns a check whether the save holds a file or a folder of a module, named as in
// the source of its restore entry.
func (legacy *legacyCaptureCollection) saved(stagingRoot string) func(moduleID, source string) bool {
	return func(moduleID, source string) bool {
		for _, stage := range legacy.stages {
			if stage.mod.ID != moduleID {
				continue
			}
			for _, restore := range stage.mod.Restore {
				declared := path.Clean(strings.ReplaceAll(restore.Source, `\`, "/"))
				rest, below := strings.CutPrefix(path.Clean(source), declared)
				if !below || rest != "" && !strings.HasPrefix(rest, "/") {
					continue
				}
				saved := filepath.Join(stagingRoot, filepath.FromSlash(rewriteSourcePath(restore.Source, stage.layoutID)), filepath.FromSlash(rest))
				if _, err := os.Lstat(saved); err == nil {
					return true
				}
			}
		}
		return false
	}
}

func rewriteLegacyRestore(restore modules.RestoreDef, layoutID string) manifest.RestoreEntry {
	return manifest.RestoreEntry{
		Type: restore.Type, Source: rewriteSourcePath(restore.Source, layoutID), Target: restore.Target,
		Pattern: restore.Pattern, Reason: restore.Reason, Backup: restore.Backup, Optional: restore.Optional,
		Exclude: append([]string(nil), restore.Exclude...), Key: restore.Key, ValueName: restore.ValueName,
		ValueType: restore.ValueType, Data: restore.Data,
	}
}

func projectModuleVerifies(mod *modules.Module) []manifest.VerifyEntry {
	if mod == nil || len(mod.Verify) == 0 {
		return nil
	}
	projected := make([]manifest.VerifyEntry, 0, len(mod.Verify))
	for _, verify := range mod.Verify {
		projected = append(projected, manifest.VerifyEntry{
			Type: verify.Type, Command: verify.Command, Path: verify.Path,
			ValueName: verify.ValueName, ValueType: verify.ValueType, Data: verify.Data,
		})
	}
	return projected
}

// capturedModuleVerifies accepts only the exact module objects whose payloads
// made it into the artifact. It never looks a successful ID back up in the
// broader candidate set, where a foreign duplicate could donate authority.
// A registry-value-equals entry that names a captured value is bound to the
// captured type and data, marked with its module, and dropped when the value
// was absent or has an unsupported type.
// A check for a settings file is dropped when the save does not bring that file, because
// the restored computer does not get it from the save.
func capturedModuleVerifies(capturedModules []*modules.Module, capturedValues map[string][]CapturedRegistryValue, saved func(moduleID, source string) bool) ([]manifest.VerifyEntry, error) {
	ordered := append([]*modules.Module(nil), capturedModules...)
	sort.SliceStable(ordered, func(left, right int) bool {
		if ordered[left] == nil {
			return false
		}
		if ordered[right] == nil {
			return true
		}
		return ordered[left].ID < ordered[right].ID
	})
	seen := make(map[string]string, len(ordered))
	var projected []manifest.VerifyEntry
	for _, mod := range ordered {
		if mod == nil {
			continue
		}
		identity, err := captureModuleObjectIdentity(mod)
		if err != nil {
			return nil, err
		}
		if previous, duplicate := seen[mod.ID]; duplicate {
			if previous != identity {
				return nil, fmt.Errorf("capture bundle: ambiguous captured module identity for %s", mod.ID)
			}
			continue
		}
		seen[mod.ID] = identity
		for index, verify := range projectModuleVerifies(mod) {
			if mod.ChecksSettings(mod.Verify[index]) && !mod.Brings(mod.Verify[index], func(source string) bool { return saved(mod.ID, source) }) {
				continue
			}
			if verify.Type != "registry-value-equals" {
				projected = append(projected, verify)
				continue
			}
			definition := mod.Verify[index]
			if !mod.Capture.CapturesRegistryValue(definition.Path, definition.ValueName) {
				projected = append(projected, verify)
				continue
			}
			value, captured := findCapturedRegistryValue(capturedValues[mod.ID], definition.Path, definition.ValueName)
			if !captured || !value.Existed || !manifest.IsRegistrySetValueType(value.ValueType) {
				continue
			}
			verify.ValueType, verify.Data, verify.FromModule = value.ValueType, value.Data, mod.ID
			projected = append(projected, verify)
		}
	}
	return projected, nil
}

// RegistrySecretConflictWarning renders the one plain-language warning a
// module gets when some of its registry entries were skipped.
func RegistrySecretConflictWarning(mod *modules.Module) string {
	return fmt.Sprintf("Some %s settings were not captured because the module marks the same registry location as private. The rest of its settings were captured.", captureModuleName(mod))
}

func captureModuleName(mod *modules.Module) string {
	if mod == nil {
		return "app"
	}
	if name := strings.TrimSpace(mod.DisplayName); name != "" {
		return name
	}
	return legacyModuleDirName(mod.ID)
}

func findCapturedRegistryValue(values []CapturedRegistryValue, key, valueName string) (CapturedRegistryValue, bool) {
	for _, value := range values {
		if registryfile.SameKey(value.Key, key) && registryfile.SameValueName(value.ValueName, valueName) {
			return value, true
		}
	}
	return CapturedRegistryValue{}, false
}

// boundRegistryValue returns the captured type and data for a registry-set
// restore that names a value its module captures.
func boundRegistryValue(restore modules.RestoreDef, values []CapturedRegistryValue) (string, string, bool) {
	if restore.Type != "registry-set" {
		return "", "", false
	}
	value, found := findCapturedRegistryValue(values, restore.Key, restore.ValueName)
	if !found || !value.Existed || !manifest.IsRegistrySetValueType(value.ValueType) {
		return "", "", false
	}
	return value.ValueType, value.Data, true
}

// unboundRegistryRestores lists the registry-set restores whose captured value
// cannot be restored, with one plain-language warning for each that is lost. A restore
// that names no captured value keeps its authored type and data. A value that
// could not be read is reported as such, never as absent: collectionErr means
// the module's values were not captured at all.
func unboundRegistryRestores(mod *modules.Module, collection RegistryCollection, collectionErr error) (map[int]struct{}, []string) {
	unbound := map[int]struct{}{}
	var warnings []string
	for index, restore := range mod.Restore {
		if restore.Type != "registry-set" {
			continue
		}
		if !mod.Capture.CapturesRegistryValue(restore.Key, restore.ValueName) {
			continue
		}
		_, unreadable := findCapturedRegistryValue(collection.Unreadable, restore.Key, restore.ValueName)
		if collectionErr != nil || unreadable {
			unbound[index] = struct{}{}
			warnings = append(warnings, fmt.Sprintf("%s (%s) could not be read on this PC, so restore leaves it unchanged.", restore.ValueName, captureModuleName(mod)))
			continue
		}
		value, found := findCapturedRegistryValue(collection.Values, restore.Key, restore.ValueName)
		switch {
		case !found || !value.Existed:
			unbound[index] = struct{}{} // nothing is lost, so nothing is said
		case !manifest.IsRegistrySetValueType(value.ValueType):
			unbound[index] = struct{}{}
			warnings = append(warnings, fmt.Sprintf("%s (%s) has type %s, which restore cannot write, so restore leaves it unchanged.", restore.ValueName, captureModuleName(mod), value.ValueType))
		}
	}
	return unbound, warnings
}

func prepareCaptureManifest(base *manifest.Manifest, version int, captures []manifest.ConfigCapture, legacy *legacyCaptureCollection) {
	base.Version = version
	base.ConfigCaptures = nil
	base.LegacyConfigLanes = nil
	if version == 2 {
		base.ConfigCaptures = nonNilConfigCaptures(captures)
		base.LegacyConfigLanes = append([]manifest.LegacyConfigLane(nil), legacy.lanes...)
		base.ConfigModules = append([]string(nil), legacy.moduleIDs...)
		base.Restore = append([]manifest.RestoreEntry(nil), legacy.restores...)
		return
	}
	if len(legacy.moduleIDs) > 0 {
		base.ConfigModules = append([]string(nil), legacy.moduleIDs...)
	}
	if len(legacy.restores) > 0 {
		base.Restore = append([]manifest.RestoreEntry(nil), legacy.restores...)
	}
}

// errManifestTooLarge says that no reader would take the manifest of the new save.
var errManifestTooLarge = errors.New("the list of the apps and settings is too long for one save, so nothing was saved; leave out apps with --exclude, or make a new save without --update")

// removeStaging deletes the staging folder. The files go first and side by side, since a deletion waits for
// the system as an opening does. Each is named below its open folder, so no link leads the deletion out.
func removeStaging(root string) {
	const together = 32 // files of one folder for which it is opened once
	type someFiles struct {
		folder string
		names  []string
	}
	var all []someFiles
	_ = fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		last := len(all) - 1
		if last < 0 || all[last].folder != path.Dir(name) || len(all[last].names) == together {
			all, last = append(all, someFiles{folder: path.Dir(name)}), last+1
		}
		all[last].names = append(all[last].names, path.Base(name))
		return nil
	})
	if staging, err := os.OpenRoot(root); err == nil {
		safepath.SideBySide(safepath.FilesAtOnce, len(all), func(i int) bool {
			if folder, err := staging.OpenRoot(all[i].folder); err == nil {
				for _, name := range all[i].names {
					_ = folder.Remove(name)
				}
				_ = folder.Close()
			}
			return true
		})
		_ = staging.Close()
	}
	_ = os.RemoveAll(root) // the folders, and what could not be deleted above
}

func writeCaptureZipAtomically(stagingRoot, outputPath string) error {
	return writeCaptureZipAtomicallyUsing(stagingRoot, outputPath, false, publishSave, nil)
}

// writeCaptureZipAtomicallyUsing replaces the save at outputPath only by one that every reader takes. The
// app of a validation run has a driver that is not for people, and only that run reads such a save.
func writeCaptureZipAtomicallyUsing(stagingRoot, outputPath string, validation bool, replace func(temporary, destination string) error, search *loginSearch) error {
	outputAbs, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("capture bundle: resolve output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputAbs), 0o755); err != nil {
		return fmt.Errorf("capture bundle: create output directory: %w", err)
	}
	temporaryFile, err := os.CreateTemp(filepath.Dir(outputAbs), "."+filepath.Base(outputAbs)+".tmp-*")
	if err != nil {
		return fmt.Errorf("capture bundle: create temporary zip: %w", err)
	}
	temporary := temporaryFile.Name()
	defer os.Remove(temporary)
	if err := createZipFromDirFile(stagingRoot, temporaryFile, search); err != nil {
		return fmt.Errorf("capture bundle: create zip: %w", err)
	}
	// What no reader takes must not become a save.
	archive, err := manifest.OpenBundle(temporary)
	if err != nil && !errors.Is(err, manifest.ErrBundleDamaged) {
		return fmt.Errorf("capture bundle: check zip: %w", err)
	}
	if err == nil {
		_, err = archive.LoadManifest()
		_ = archive.Close()
	}
	if errors.Is(err, manifest.ErrBundleDamaged) {
		return errors.New("the settings are too many or too large for one save, so nothing was saved; leave out an app with large settings with --exclude")
	}
	if err != nil && !validation {
		return fmt.Errorf("capture bundle: check the new save: %w", err)
	}
	if err := replace(temporary, outputAbs); err != nil {
		return fmt.Errorf("capture bundle: publish zip: %w", err)
	}
	return nil
}

// unreadSettings adds the modules with settings that could not be collected, also when only a part
// could not.
func unreadSettings(known []string, diagnostics []CaptureBundleDiagnostic, legacy []LegacyModuleCaptureResult) []string {
	for _, diagnostic := range diagnostics {
		if diagnostic.Status == CaptureBundleStatusFailed || diagnostic.Unread {
			known = append(known, diagnostic.ModuleID)
		}
	}
	for _, module := range legacy {
		if module.Status == LegacyCaptureStatusFailed || module.Reason == CaptureReasonNotReadable || module.Reason == CaptureReasonTooLarge {
			known = append(known, module.ModuleID)
		}
	}
	slices.Sort(known)
	return slices.Compact(known)
}

func capturePlanIdentity(plan ConfigSetCapturePlan) string {
	if plan.Module == nil || plan.Set == nil {
		return ""
	}
	return CaptureID(plan.Module.ID, plan.Set.ID, plan.Instance.ID)
}

func capturePlanDiagnostic(plan ConfigSetCapturePlan) CaptureBundleDiagnostic {
	diagnostic := CaptureBundleDiagnostic{CaptureID: capturePlanIdentity(plan), InstanceID: plan.Instance.ID}
	if plan.Module != nil {
		diagnostic.ModuleID = plan.Module.ID
	}
	if plan.Set != nil {
		diagnostic.ConfigSetID = plan.Set.ID
	}
	return diagnostic
}

func captureBundleErrorCode(err error) string {
	if code := ConfigCaptureDiagnosticCode(err); code != "" {
		return code
	}
	if code := IntegrityDiagnosticCode(err); code != "" {
		return code
	}
	return CaptureBundleDiagnosticFailed
}

func captureBundleDiagnosticWarning(diagnostic CaptureBundleDiagnostic) string {
	return fmt.Sprintf(
		"config capture: captureId=%q moduleId=%q configSetId=%q status=%q code=%q detail=%q",
		diagnostic.CaptureID,
		diagnostic.ModuleID,
		diagnostic.ConfigSetID,
		diagnostic.Status,
		diagnostic.Code,
		withoutAccount(diagnostic.Detail), // before %q, which writes a quoted path in a way that is not found
	)
}

func removeCapturePayload(stagingRoot, portableRoot string) {
	if hostPath, err := containedHostPath(stagingRoot, portableRoot); err == nil {
		_ = os.RemoveAll(hostPath)
		// A skipped generation must leave no configs/ ZIP entry. Remove preserves nonempty siblings.
		_ = os.Remove(filepath.Join(stagingRoot, "configs"))
	}
}

func sortCaptureDiagnostics(diagnostics []CaptureBundleDiagnostic) {
	sort.SliceStable(diagnostics, func(left, right int) bool {
		leftKey := diagnostics[left].CaptureID + "\x00" + diagnostics[left].Code
		rightKey := diagnostics[right].CaptureID + "\x00" + diagnostics[right].Code
		return leftKey < rightKey
	})
}

func restoreSortKey(entry manifest.RestoreEntry) string {
	return strings.Join([]string{entry.LegacyCaptureID, entry.Type, entry.Source, entry.Target, entry.Key, entry.ValueName}, "\x00")
}

func legacyModuleDirName(moduleID string) string {
	return strings.TrimPrefix(moduleID, "apps.")
}

// captureAccount is the name of the person's own home folder.
func captureAccount() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Base(home)
}

func captureHostname() string {
	hostname, _ := os.Hostname()
	return hostname
}

func nonNilStrings(values []string) []string {
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func nonNilConfigCaptures(values []manifest.ConfigCapture) []manifest.ConfigCapture {
	if values == nil {
		return []manifest.ConfigCapture{}
	}
	return append([]manifest.ConfigCapture(nil), values...)
}

// partitionShareDeniedModules splits modules into those a share bundle may
// carry and those it must not, preserving order.
func partitionShareDeniedModules(mods []*modules.Module) (kept []*modules.Module, denied []string) {
	for _, mod := range mods {
		if mod != nil && ShareModuleDenied(mod.ID) {
			denied = append(denied, mod.ID)
			continue
		}
		kept = append(kept, mod)
	}
	sort.Strings(denied)
	return kept, denied
}
