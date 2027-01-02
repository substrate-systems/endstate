// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// configRestoreBuildRequest is the read-only command boundary shared by
// restore-capable commands. Production command wiring is intentionally left
// for the orchestration slice.
type configRestoreBuildRequest struct {
	Manifest       *manifest.Manifest
	ManifestPath   string
	RepoRoot       string
	RestoreFilter  string
	RestoreTargets []string
	// Export is the folder that a restore reads a source from first. It is "" without one.
	Export string
	// Catalog is the unfiltered catalogue when the command has it already.
	Catalog map[string]*modules.Module
}

// configRestoreInputs is an immutable command-scoped view of all restore
// inputs. Generation and explicit legacy lanes are kept separate from
// anonymous inline restores so the latter never acquire fabricated resolution
// identity.
type configRestoreInputs struct {
	hasConfigPayloads bool
	generationSources []configRestoreSource
	legacyLanes       []configRestoreLegacyLane
	ordinaryRestores  []manifest.RestoreEntry
	targetMappings    map[string]string
	// setupApps are the apps of the whole setup, also those that this run leaves out.
	setupApps []manifest.App
	// selection holds the restore filter and what it needs to select an entry. It is nil
	// without a filter, because only a filter asks which module owns an entry.
	selection *restoreEntrySelection
}

type configRestoreSource struct {
	source          planner.SourceCapture
	payloadRoot     string
	payloadManifest []manifest.PayloadManifestEntry
	selected        bool
	crossed         *manifest.CrossedSetting // of ConfigCapture
}

type configRestoreLegacyLane struct {
	captureID      string
	moduleID       string
	configSetID    string
	payloadRoot    string
	restoreEntries []manifest.RestoreEntry
	selected       bool
	reason         planner.ResolutionReason // for a lane that is not selected, instead of the filter
	cause, remedy  string                   // the words for reason, when its own do not say enough
}

type configRestoreInputErrorDetail struct {
	CaptureID string `json:"captureId,omitempty"`
	Field     string `json:"field"`
	Value     string `json:"value,omitempty"`
	Reason    string `json:"reason"`
}

func emptyConfigRestoreInputs() configRestoreInputs {
	return configRestoreInputs{
		generationSources: []configRestoreSource{},
		legacyLanes:       []configRestoreLegacyLane{},
		ordinaryRestores:  []manifest.RestoreEntry{},
		targetMappings:    map[string]string{},
	}
}

// buildConfigRestoreInputs snapshots manifest-owned restore facts without
// reading bundled module snapshots. It reads the current catalog only to apply a
// restore filter to the restore entries. Explicit target
// mappings are validated against every generation-aware capture before module
// filtering, then mappings for filtered captures are discarded.
func buildConfigRestoreInputs(request configRestoreBuildRequest) (configRestoreInputs, *envelope.Error) {
	inputs := emptyConfigRestoreInputs()
	if request.Manifest == nil {
		return inputs, invalidConfigRestoreInput("manifest", "", "manifest is nil")
	}
	inputs.setupApps = request.Manifest.Apps

	version, ok := request.Manifest.Version.(int)
	if !ok || (version != 1 && version != 2) {
		return inputs, invalidConfigRestoreInput("version", fmt.Sprint(request.Manifest.Version), "loaded manifest version is not exactly 1 or 2")
	}

	knownCaptures := make(map[string]struct{}, len(request.Manifest.ConfigCaptures))
	for _, capture := range request.Manifest.ConfigCaptures {
		knownCaptures[capture.CaptureID] = struct{}{}
	}
	mappings, mappingErr := parseRestoreTargetMappings(request.RestoreTargets, knownCaptures)
	if mappingErr != nil {
		return inputs, mappingErr
	}

	filter := parseConfigRestoreFilter(request.RestoreFilter)
	if version == 1 {
		saved := slices.ContainsFunc(request.Manifest.ConfigCaptures, func(set manifest.ConfigCapture) bool { return set.Crossed == nil })
		if saved || len(request.Manifest.LegacyConfigLanes) != 0 {
			return inputs, invalidConfigRestoreInput("version", "1", "manifest v1 cannot contain v2 config lanes")
		}
		if envErr := buildV1ConfigRestoreInputs(&inputs, request.Manifest.Restore); envErr != nil {
			return emptyConfigRestoreInputs(), envErr
		}
		if envErr := addConfigSets(&inputs, request, mappings, filter); envErr != nil {
			return emptyConfigRestoreInputs(), envErr
		}
	} else if envErr := buildV2ConfigRestoreInputs(&inputs, request, mappings, filter); envErr != nil {
		return emptyConfigRestoreInputs(), envErr
	}
	if len(filter) > 0 && len(request.Manifest.Restore)+len(request.Manifest.ConfigCaptures) > 0 {
		inputs.selection = &restoreEntrySelection{
			filter: filter, owners: newRestoreEntryOwners(hostCatalog(request.Catalog, request.RepoRoot), request.ManifestPath, request.Export),
		}
		if len(request.Manifest.Restore) > 0 {
			inputs.selection.apply(&inputs)
		}
	}
	return inputs, nil
}

func buildV1ConfigRestoreInputs(
	inputs *configRestoreInputs,
	restores []manifest.RestoreEntry,
) *envelope.Error {
	grouped := make(map[string][]manifest.RestoreEntry)
	for index, entry := range restores {
		if entry.LegacyCaptureID != "" {
			return invalidConfigRestoreInput(fmt.Sprintf("restore[%d].legacyCaptureId", index), entry.LegacyCaptureID, "manifest v1 cannot carry explicit v2 legacy identity")
		}
		if entry.FromModule == "" {
			inputs.ordinaryRestores = append(inputs.ordinaryRestores, cloneConfigRestoreEntry(entry))
			continue
		}
		if strings.TrimSpace(entry.FromModule) != entry.FromModule {
			return invalidConfigRestoreInput(fmt.Sprintf("restore[%d].fromModule", index), entry.FromModule, "manifest v1 module identity is ambiguous")
		}
		grouped[entry.FromModule] = append(grouped[entry.FromModule], cloneConfigRestoreEntry(entry))
	}

	moduleIDs := make([]string, 0, len(grouped))
	for moduleID := range grouped {
		moduleIDs = append(moduleIDs, moduleID)
	}
	sort.Strings(moduleIDs)
	inputs.hasConfigPayloads = len(moduleIDs) > 0
	for _, moduleID := range moduleIDs {
		inputs.legacyLanes = append(inputs.legacyLanes, configRestoreLegacyLane{
			captureID:      bundle.LegacyCaptureID(moduleID),
			moduleID:       moduleID,
			configSetID:    "legacy",
			restoreEntries: cloneConfigRestoreEntries(grouped[moduleID]),
			selected:       true,
		})
	}
	return nil
}

func buildV2ConfigRestoreInputs(
	inputs *configRestoreInputs,
	request configRestoreBuildRequest,
	mappings map[string]string,
	filter map[string]struct{},
) *envelope.Error {
	manifestValue := request.Manifest
	inputs.hasConfigPayloads = len(manifestValue.LegacyConfigLanes) > 0
	if envErr := addConfigSets(inputs, request, mappings, filter); envErr != nil {
		return envErr
	}

	lanesByID := make(map[string]configRestoreLegacyLane, len(manifestValue.LegacyConfigLanes))
	for index, lane := range manifestValue.LegacyConfigLanes {
		payloadRoot, envErr := resolveConfigPayloadRoot(
			request.ManifestPath, lane.CaptureID, fmt.Sprintf("legacyConfigLanes[%d].payloadRoot", index), lane.PayloadRoot,
		)
		if envErr != nil {
			return envErr
		}
		lanesByID[lane.CaptureID] = configRestoreLegacyLane{
			captureID: lane.CaptureID, moduleID: lane.ModuleID, configSetID: "legacy",
			payloadRoot: payloadRoot, restoreEntries: []manifest.RestoreEntry{},
		}
	}
	overlapping := configPayloadRootLookup(manifestValue)
	for index, entry := range manifestValue.Restore {
		if entry.LegacyCaptureID == "" && entry.FromModule == "" {
			if root, overlaps := overlapping(entry.Source); overlaps {
				return invalidConfigRestoreInput(
					fmt.Sprintf("restore[%d].source", index), entry.Source,
					fmt.Sprintf("anonymous ordinary restore source overlaps config payload root %q", root),
				)
			}
			inputs.ordinaryRestores = append(inputs.ordinaryRestores, cloneConfigRestoreEntry(entry))
			continue
		}
		lane, exists := lanesByID[entry.LegacyCaptureID]
		if entry.LegacyCaptureID == "" || !exists || entry.FromModule != lane.moduleID {
			return invalidConfigRestoreInputWithCapture(
				entry.LegacyCaptureID, fmt.Sprintf("restore[%d].legacyCaptureId", index), entry.LegacyCaptureID,
				"manifest v2 flat restore is not associated with one explicit validated legacy lane",
			)
		}
		lane.restoreEntries = append(lane.restoreEntries, cloneConfigRestoreEntry(entry))
		lanesByID[entry.LegacyCaptureID] = lane
	}
	allLanes := make([]configRestoreLegacyLane, 0, len(lanesByID))
	for _, lane := range lanesByID {
		if len(lane.restoreEntries) == 0 {
			return invalidConfigRestoreInputWithCapture(lane.captureID, "legacyConfigLanes", lane.captureID, "explicit legacy lane has no associated restore entries")
		}
		allLanes = append(allLanes, lane)
	}
	sort.Slice(allLanes, func(left, right int) bool {
		if allLanes[left].captureID != allLanes[right].captureID {
			return allLanes[left].captureID < allLanes[right].captureID
		}
		return allLanes[left].moduleID < allLanes[right].moduleID
	})
	for index := range allLanes {
		allLanes[index].selected = true
		inputs.legacyLanes = append(inputs.legacyLanes, allLanes[index])
	}
	return nil
}

// addConfigSets adds the config sets of the manifest to inputs.
func addConfigSets(
	inputs *configRestoreInputs,
	request configRestoreBuildRequest,
	mappings map[string]string,
	filter map[string]struct{},
) *envelope.Error {
	manifestValue := request.Manifest
	inputs.hasConfigPayloads = inputs.hasConfigPayloads || len(manifestValue.ConfigCaptures) > 0

	allSources := make([]configRestoreSource, 0, len(manifestValue.ConfigCaptures))
	for index, capture := range manifestValue.ConfigCaptures {
		if capture.SourceInstance.Evidence == nil {
			return invalidConfigRestoreInputWithCapture(
				capture.CaptureID, fmt.Sprintf("configCaptures[%d].sourceInstance.evidence", index), "", "source evidence is missing",
			)
		}
		var payloadRoot, message string
		if capture.Crossed != nil {
			payloadRoot, _ = filepath.Abs(filepath.Join(filepath.Dir(request.ManifestPath), filepath.FromSlash(capture.PayloadRoot)))
			if capture.Crossed.Ready {
				message = capture.Crossed.Message
			}
		} else {
			var envErr *envelope.Error
			if payloadRoot, envErr = resolveConfigPayloadRoot(
				request.ManifestPath, capture.CaptureID, fmt.Sprintf("configCaptures[%d].payloadRoot", index), capture.PayloadRoot,
			); envErr != nil {
				return envErr
			}
		}
		evidence := capture.SourceInstance.Evidence
		allSources = append(allSources, configRestoreSource{
			source: planner.SourceCapture{
				CaptureID: capture.CaptureID, ModuleID: capture.ModuleID, ConfigSetID: capture.ConfigSetID,
				Instance: planner.SourceInstance{
					ID: capture.SourceInstance.ID, DetectorID: capture.SourceInstance.DetectorID,
					RawVersion: capture.SourceInstance.RawVersion, NormalizedVersion: capture.SourceInstance.NormalizedVersion,
					Evidence: planner.InstanceEvidence{
						Type: evidence.Type, AppID: evidence.AppID, Backend: evidence.Backend,
						Platform: evidence.Platform, Ref: evidence.Ref, Driver: evidence.Driver,
					},
				},
				SourcePlatform: capture.SourcePlatform, Generation: capture.SourceGeneration, GenerationFingerprint: capture.SourceGenerationFingerprint,
				ModuleRevision: capture.CaptureModule.ContentHash, CaptureModuleSchemaVersion: capture.CaptureModule.SchemaVersion,
				Message: message,
			},
			crossed:         capture.Crossed,
			payloadRoot:     payloadRoot,
			payloadManifest: clonePayloadManifest(capture.PayloadManifest),
		})
	}
	sort.Slice(allSources, func(left, right int) bool {
		leftSource := allSources[left].source
		rightSource := allSources[right].source
		if leftSource.CaptureID != rightSource.CaptureID {
			return leftSource.CaptureID < rightSource.CaptureID
		}
		if leftSource.ModuleID != rightSource.ModuleID {
			return leftSource.ModuleID < rightSource.ModuleID
		}
		return leftSource.ConfigSetID < rightSource.ConfigSetID
	})
	selectedCaptureIDs := make(map[string]struct{}, len(allSources))
	for index := range allSources {
		allSources[index].selected = configRestoreFilterIncludes(filter, allSources[index].source.ModuleID)
		inputs.generationSources = append(inputs.generationSources, allSources[index])
		if allSources[index].selected {
			selectedCaptureIDs[allSources[index].source.CaptureID] = struct{}{}
		}
	}
	for captureID, targetID := range mappings {
		if _, selected := selectedCaptureIDs[captureID]; selected {
			inputs.targetMappings[captureID] = targetID
		}
	}
	return nil
}

// configPayloadRootLookup gives a function that names the first config payload root which a restore source is
// in, or which is in that source.
func configPayloadRootLookup(manifestValue *manifest.Manifest) func(source string) (string, bool) {
	return indexConfigPayloadRoots(manifestValue, nil)
}

// indexConfigPayloadRoots can count index operations for the scaling test.
func indexConfigPayloadRoots(manifestValue *manifest.Manifest, probes *int) func(source string) (string, bool) {
	normalized := func(text string) string {
		return strings.ToLower(strings.TrimSuffix(path.Clean(strings.ReplaceAll(text, `\`, "/")), "/"))
	}
	var roots []string
	for _, capture := range manifestValue.ConfigCaptures {
		if capture.Crossed == nil {
			roots = append(roots, capture.PayloadRoot)
		}
	}
	for _, lane := range manifestValue.LegacyConfigLanes {
		roots = append(roots, lane.PayloadRoot)
	}
	at, within := map[string]int{}, map[string]int{} // the first root with that path, and the first in that folder
	add := func(places map[string]int, place string, index int) {
		if probes != nil {
			(*probes)++
		}
		if _, known := places[place]; !known {
			places[place] = index
		}
	}
	for index, root := range roots {
		root = normalized(root)
		add(at, root, index)
		for i, char := range root {
			if char == '/' {
				add(within, root[:i], index)
			}
		}
	}
	return func(source string) (string, bool) {
		source = strings.TrimSpace(source)
		if source == "" {
			return "", false
		}
		source = normalized(strings.TrimPrefix(strings.ReplaceAll(source, `\`, "/"), "./"))
		first := len(roots)
		look := func(places map[string]int, place string) {
			if probes != nil {
				(*probes)++
			}
			if index, known := places[place]; known {
				first = min(first, index)
			}
		}
		look(at, source)
		look(within, source)
		for i, char := range source {
			if char == '/' {
				look(at, source[:i])
			}
		}
		if first == len(roots) {
			return "", false
		}
		return roots[first], true
	}
}

func resolveConfigPayloadRoot(manifestPath, captureID, field, portableRoot string) (string, *envelope.Error) {
	manifestDir, err := filepath.Abs(filepath.Dir(manifestPath))
	if err != nil {
		return "", invalidConfigRestoreInputWithCapture(captureID, field, portableRoot, err.Error())
	}
	resolved, err := safepath.Resolve(manifestDir, portableRoot)
	if err == nil {
		err = safepath.ValidateRoot(resolved)
	}
	if err != nil {
		return "", invalidConfigRestoreInputWithCapture(captureID, field, portableRoot, err.Error())
	}
	return resolved, nil
}

// parseConfigRestoreFilter gives the names of a filter. For a module that got another name it
// gives both, because a save has the one of its own release.
func parseConfigRestoreFilter(value string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			result[item] = struct{}{}
			result[modules.CurrentID(item)] = struct{}{}
		}
	}
	return result
}

// CheckRestoreFilter refuses a restore filter that was given and names nothing. It would
// otherwise run as a restore without a filter, which restores everything.
func CheckRestoreFilter(value string) *envelope.Error {
	if len(parseConfigRestoreFilter(value)) > 0 {
		return nil
	}
	return envelope.NewError(envelope.ErrManifestValidationError, "--restore-filter names nothing to restore.").
		WithRemediation("Name one or more modules, separated by commas, for example --restore-filter apps.git,apps.vscode. To restore everything, leave the flag out.")
}

// manifestEntriesWord selects, in a restore filter, what the manifest itself declares
// and no module owns.
const manifestEntriesWord = "_manifest"

// leavesOutManifestEntries reports whether a restore filter was given without the word
// that selects what belongs to no module.
func leavesOutManifestEntries(restoreFilter string) bool {
	filter := parseConfigRestoreFilter(restoreFilter)
	_, named := filter[manifestEntriesWord]
	return len(filter) > 0 && !named
}

// leaveOutHomeManager takes the homeManager configuration out of a manifest when a
// restore filter does not select it, and reports whether it did. Nothing after this
// step then prepares, evaluates, activates or verifies that configuration.
func leaveOutHomeManager(mf *manifest.Manifest, restoreFilter string) bool {
	if !leavesOutManifestEntries(restoreFilter) {
		return false
	}
	mf.HomeOutside = nil
	if mf.HomeManager == nil {
		return false
	}
	mf.HomeManager = nil
	return true
}

func configRestoreFilterIncludes(filter map[string]struct{}, moduleID string) bool {
	if len(filter) == 0 {
		return true
	}
	if _, exists := filter[moduleID]; exists {
		return true
	}
	if strings.HasPrefix(moduleID, "apps.") {
		_, exists := filter[strings.TrimPrefix(moduleID, "apps.")]
		return exists
	}
	return false
}

func clonePayloadManifest(entries []manifest.PayloadManifestEntry) []manifest.PayloadManifestEntry {
	cloned := make([]manifest.PayloadManifestEntry, len(entries))
	copy(cloned, entries)
	return cloned
}

func cloneConfigRestoreEntries(entries []manifest.RestoreEntry) []manifest.RestoreEntry {
	cloned := make([]manifest.RestoreEntry, len(entries))
	for index := range entries {
		cloned[index] = cloneConfigRestoreEntry(entries[index])
	}
	return cloned
}

func cloneConfigRestoreEntry(entry manifest.RestoreEntry) manifest.RestoreEntry {
	cloned := entry
	cloned.Exclude = append([]string(nil), entry.Exclude...)
	if cloned.Exclude == nil {
		cloned.Exclude = []string{}
	}
	return cloned
}

func invalidConfigRestoreInput(field, value, reason string) *envelope.Error {
	return invalidConfigRestoreInputWithCapture("", field, value, reason)
}

func invalidConfigRestoreInputWithCapture(captureID, field, value, reason string) *envelope.Error {
	return envelope.NewError(envelope.ErrManifestValidationError, "Invalid configuration restore input.").
		WithDetail(configRestoreInputErrorDetail{CaptureID: captureID, Field: field, Value: value, Reason: reason}).
		WithRemediation("Use a manifest loaded and validated by Endstate, and keep every payload root inside the manifest directory without links or traversal.")
}

// unknownRestoreFilterModules returns the filter entries that name no module of
// the catalog, so a misspelt --restore-filter is reported instead of silently
// scoping a check to nothing. An empty catalog returns none: it says nothing
// about the entries.
func unknownRestoreFilterModules(value string, catalog map[string]*modules.Module) []string {
	if len(catalog) == 0 {
		return nil
	}
	var unknown []string
	for item := range parseConfigRestoreFilter(value) {
		known := item == manifestEntriesWord
		for id := range catalog {
			if configRestoreFilterIncludes(map[string]struct{}{modules.CurrentID(item): {}}, id) {
				known = true
				break
			}
		}
		if !known {
			unknown = append(unknown, item)
		}
	}
	sort.Strings(unknown)
	return unknown
}

// restoreFilterWarnings warns for each --restore-filter entry that names no
// module. The platform filter decides which modules run, not which names are
// modules, so entries are checked against the unfiltered catalog. A run that
// loaded none checks nothing: the filtered catalog drops modules whose names
// are valid, such as the Linux settings of a schema-v1 module.
func restoreFilterWarnings(filter string, unfiltered map[string]*modules.Module) []CommandWarning {
	var warnings []CommandWarning
	for _, id := range unknownRestoreFilterModules(filter, unfiltered) {
		warnings = append(warnings, CommandWarning{
			Code:     WarningRestoreFilterUnknownModule,
			Message:  "--restore-filter names " + id + ", which is not a module in the catalog, so it scopes no check.",
			ModuleID: id,
		})
	}
	return warnings
}
