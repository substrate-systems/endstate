// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmatrix"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func inspectCaptureContractArtifact(runtime *scenarioRuntime, zipPath string) (captureContractEvidence, *Failure) {
	if runtime == nil || runtime.CapturePlan == nil || runtime.validationContext() == nil ||
		runtime.validationContext().ValidateSandboxPath(zipPath) != nil || !fixtureContained(runtime.Root, zipPath) {
		return captureContractEvidence{}, fail(CodeIsolationFailure, "capture", "artifact", "capture contract artifact left validation authority")
	}
	if runtime.CapturePlan.generationPlan != nil {
		adapter, failure := captureContractGenerationRuntime(runtime)
		if failure != nil {
			return captureContractEvidence{}, failure
		}
		evidence, failure := inspectGenerationCaptureArtifact(adapter, zipPath)
		if failure != nil {
			return captureContractEvidence{}, failure
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(manifest.StripJsoncComments(evidence.V2.Entries["manifest.jsonc"]), &fields) != nil || !captureContractVerifierProjectionExact(fields["verify"], runtime) {
			return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "manifest.verify", "flat schema-v3 verifier differs from production")
		}
		count := len(evidence.V2.Capture.PayloadManifest)
		return captureContractEvidence{ArtifactPath: zipPath, AssertionCounts: map[string]int{
			validationmatrix.AssertionCaptured: count, validationmatrix.AssertionContent: count,
			validationmatrix.AssertionPayload: count, validationmatrix.AssertionProvenance: 1,
		}}, nil
	}
	info, err := os.Lstat(zipPath)
	if err != nil || safepath.IsLinkOrReparse(info) || !info.Mode().IsRegular() {
		return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "artifact", "capture contract artifact is absent, linked, or not regular")
	}
	entries, failure := readCaptureArtifactEntries(zipPath)
	if failure != nil {
		return captureContractEvidence{}, failure
	}
	if len(runtime.CapturePlan.Targets) == 0 || len(entries) != len(runtime.CapturePlan.Targets)+2 {
		return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "artifact", "capture contract ZIP does not contain the exact payload set")
	}
	expectedPayloadKeys := make(map[string]struct{}, len(runtime.CapturePlan.Targets))
	for _, target := range runtime.CapturePlan.Targets {
		expectedPayloadKeys[strings.ToLower(captureContractArtifactFile(runtime, target))] = struct{}{}
	}
	if !captureContractArtifactNamesExact(zipPath, captureContractArtifactNames(runtime)...) {
		return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "artifact", "capture contract ZIP member casing or portable names are not exact")
	}
	for name, data := range entries {
		if name != "manifest.jsonc" && name != "metadata.json" {
			if _, exists := expectedPayloadKeys[name]; !exists {
				return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "artifact", "capture contract ZIP contains a foreign member")
			}
		}
		if leaked(data, runtime.forbiddenOutputValues()...) {
			return captureContractEvidence{}, fail(CodeArtifactContract, "capture", "artifact", "capture contract ZIP leaks validation authority")
		}
	}
	for _, target := range runtime.CapturePlan.Targets {
		payload, exists := entries[strings.ToLower(captureContractArtifactFile(runtime, target))]
		if !exists || !reflect.DeepEqual(payload, target.Content) {
			return captureContractEvidence{}, fail(CodeArtifactContract, "capture", target.Coordinate, "capture contract ZIP lacks the exact deterministic payload")
		}
	}
	if failure := validateCaptureContractManifest(runtime, entries["manifest.jsonc"]); failure != nil {
		return captureContractEvidence{}, failure
	}
	if failure := validateCaptureContractMetadata(runtime, entries["metadata.json"]); failure != nil {
		return captureContractEvidence{}, failure
	}
	count := len(runtime.CapturePlan.Targets)
	return captureContractEvidence{ArtifactPath: zipPath, AssertionCounts: map[string]int{
		validationmatrix.AssertionCaptured: count, validationmatrix.AssertionContent: count,
		validationmatrix.AssertionPayload: count, validationmatrix.AssertionProvenance: count,
	}}, nil
}

func validateSelectedCaptureOrigin(fields map[string]json.RawMessage) *Failure {
	if captureOS, ok := liveRawString(fields["captureOs"]); !ok || captureOS != "windows" {
		return fail(CodeArtifactContract, "capture", "manifest.captureOs", "capture host does not match the Windows scenario")
	}
	if string(fields["additiveOnly"]) != "true" {
		return fail(CodeArtifactContract, "capture", "manifest.additiveOnly", "a selected capture must not authorize removals")
	}
	return nil
}

func validateCaptureContractManifest(runtime *scenarioRuntime, raw []byte) *Failure {
	var fields map[string]json.RawMessage
	clean := manifest.StripJsoncComments(raw)
	wantFields := []string{"version", "name", "captured", "captureOs", "additiveOnly", "apps", "configModules"}
	if len(captureContractVerifies(runtime)) != 0 {
		wantFields = append(wantFields, "verify")
	}
	if len(runtime.CapturePlan.Restores) != 0 {
		wantFields = append(wantFields, "restore")
	}
	if rejectDuplicateJSONFields(clean) != nil || json.Unmarshal(clean, &fields) != nil || !exactRawFields(fields, wantFields...) {
		return fail(CodeArtifactContract, "capture", "manifest", "capture contract manifest has a foreign, absent, or explicitly empty legacy field")
	}
	if failure := validateSelectedCaptureOrigin(fields); failure != nil {
		return failure
	}
	var version int
	var name, capturedAt string
	if json.Unmarshal(fields["version"], &version) != nil || version != 1 || json.Unmarshal(fields["name"], &name) != nil || name != "captured" ||
		json.Unmarshal(fields["captured"], &capturedAt) != nil {
		return fail(CodeArtifactContract, "capture", "manifest", "capture contract manifest identity is not exact schema v1")
	}
	if _, err := time.Parse(time.RFC3339, capturedAt); err != nil {
		return fail(CodeArtifactContract, "capture", "manifest", "capture contract manifest timestamp is invalid")
	}
	var apps []map[string]json.RawMessage
	if json.Unmarshal(fields["apps"], &apps) != nil || len(apps) != 1 || !exactRawFields(apps[0], capturedAppFields(runtime.Inventory)...) {
		return fail(CodeArtifactContract, "capture", "manifest.apps", "capture contract app projection is not an exact singleton")
	}
	var app struct {
		ID, DisplayName, SeenVersion, SeenSource string
		Refs                                     map[string]string
	}
	appRaw, _ := json.Marshal(apps[0])
	if json.Unmarshal(appRaw, &app) != nil || app.SeenVersion != runtime.Inventory.Version || app.SeenSource != capturedAppSource(runtime.Inventory) || app.ID != runtime.Inventory.AppID || app.DisplayName != runtime.Inventory.DisplayName ||
		len(app.Refs) != 1 || app.Refs["windows"] != runtime.Inventory.Ref {
		return fail(CodeArtifactContract, "capture", "manifest.apps", "capture contract app identity differs from validation inventory")
	}
	if !captureContractVerifierProjectionExact(fields["verify"], runtime) {
		return fail(CodeArtifactContract, "capture", "manifest.verify", "capture contract verifier differs from production")
	}
	var moduleIDs []string
	if json.Unmarshal(fields["configModules"], &moduleIDs) != nil || len(moduleIDs) != 1 || moduleIDs[0] != runtime.CapturePlan.ModuleID {
		return fail(CodeArtifactContract, "capture", "manifest.configModules", "capture contract module provenance differs from production")
	}
	if len(runtime.CapturePlan.Restores) != 0 && !captureContractRestoreProjectionExact(fields["restore"], runtime) {
		return fail(CodeArtifactContract, "capture", "manifest.restore", "capture contract restore projection differs from production")
	}
	return nil
}

// captureContractVerifies gives the checks that a save of the fixture has. The fixture has
// every file that the module captures.
func captureContractVerifies(runtime *scenarioRuntime) []manifest.VerifyEntry {
	var want []manifest.VerifyEntry
	for _, verifier := range runtime.CapturePlan.Verifiers {
		if mod := runtime.Module; mod != nil && mod.ChecksSettings(verifier) && !mod.Brings(verifier, func(string) bool { return true }) {
			continue
		}
		want = append(want, manifest.VerifyEntry{Type: verifier.Type, Command: verifier.Command, Path: verifier.Path, ValueName: verifier.ValueName, ValueType: verifier.ValueType, Data: verifier.Data})
	}
	return want
}

// capturedAppFields are the fields of the app that an own save holds. It also
// records what was installed, and leaves out a version that nothing reported.
func capturedAppFields(inventory validationmode.Inventory) []string {
	fields := []string{"id", "refs", "displayName", "seenSource"}
	if inventory.Version != "" {
		fields = append(fields, "seenVersion")
	}
	return fields
}

func capturedAppSource(inventory validationmode.Inventory) string {
	if inventory.Source != "" {
		return inventory.Source
	}
	return inventory.Driver
}

func captureContractVerifierProjectionExact(raw json.RawMessage, runtime *scenarioRuntime) bool {
	if runtime == nil || runtime.CapturePlan == nil {
		return false
	}
	want := captureContractVerifies(runtime)
	if len(want) == 0 {
		return len(raw) == 0
	}
	encoded, err := json.Marshal(want)
	if err != nil {
		return false
	}
	var gotValue, wantValue any
	return json.Unmarshal(raw, &gotValue) == nil && json.Unmarshal(encoded, &wantValue) == nil && reflect.DeepEqual(gotValue, wantValue)
}

func captureContractRestoreProjectionExact(raw json.RawMessage, runtime *scenarioRuntime) bool {
	if runtime == nil || runtime.CapturePlan == nil {
		return false
	}
	want := captureContractRestoreProjection(runtime)
	encoded, err := json.Marshal(want)
	if err != nil {
		return false
	}
	var gotValue, wantValue any
	return json.Unmarshal(raw, &gotValue) == nil && json.Unmarshal(encoded, &wantValue) == nil && reflect.DeepEqual(gotValue, wantValue)
}

func captureContractRestoreProjection(runtime *scenarioRuntime) []manifest.RestoreEntry {
	entries := make([]manifest.RestoreEntry, 0, len(runtime.CapturePlan.Restores))
	for _, restore := range runtime.CapturePlan.Restores {
		entries = append(entries, manifest.RestoreEntry{
			Type: restore.Type, Source: v1RestoreSource(runtime.Module.ID, payloadDestination(restore.Source)), Target: restore.Target,
			Backup: restore.Backup, Optional: restore.Optional, FromModule: runtime.Module.ID,
		})
	}
	sort.SliceStable(entries, func(left, right int) bool {
		return strings.Join([]string{entries[left].Type, entries[left].Source, entries[left].Target}, "\x00") < strings.Join([]string{entries[right].Type, entries[right].Source, entries[right].Target}, "\x00")
	})
	return entries
}

func validateCaptureContractMetadata(runtime *scenarioRuntime, raw []byte) *Failure {
	var fields map[string]json.RawMessage
	if rejectDuplicateJSONFields(raw) != nil || json.Unmarshal(raw, &fields) != nil || !exactRawFields(fields, "schemaVersion", "capturedAt", "machineName", "endstateVersion", "configModulesIncluded", "configModulesSkipped", "captureWarnings", "os") {
		return fail(CodeArtifactContract, "capture", "metadata", "capture contract metadata has a foreign or absent field")
	}
	var metadata bundle.BundleMetadata
	if json.Unmarshal(raw, &metadata) != nil || metadata.SchemaVersion != "1.0" || metadata.ManifestVersion != 0 || metadata.OS != "windows" ||
		metadata.MachineName == "" || metadata.EndstateVersion == "" || !exactStrings(metadata.ConfigModulesIncluded, []string{captureContractModuleName(runtime)}) ||
		len(metadata.ConfigModulesSkipped) != 0 || len(metadata.CaptureWarnings) != 0 || len(metadata.ConfigCapturesIncluded) != 0 || metadata.Share || metadata.Redaction != nil {
		return fail(CodeArtifactContract, "capture", "metadata", "capture contract metadata identity or provenance is not exact")
	}
	if _, err := time.Parse(time.RFC3339, metadata.CapturedAt); err != nil {
		return fail(CodeArtifactContract, "capture", "metadata", "capture contract metadata timestamp is invalid")
	}
	return nil
}

func captureContractModuleName(runtime *scenarioRuntime) string {
	return strings.TrimPrefix(runtime.Module.ID, "apps.")
}

// captureContractArtifactFile is the one file that a target puts into the save.
func captureContractArtifactFile(runtime *scenarioRuntime, target CaptureContractTarget) string {
	payload := v1ArtifactPayloadPath(runtime.Module.ID, target.Destination)
	if target.Directory {
		payload += "/" + target.Included
	}
	return payload
}

func captureContractArtifactNames(runtime *scenarioRuntime) []string {
	moduleDirectory := "configs/" + captureContractModuleName(runtime) + "/"
	members := map[string]struct{}{}
	for _, target := range runtime.CapturePlan.Targets {
		file := captureContractArtifactFile(runtime, target)
		members[file] = struct{}{}
		if !target.Directory {
			continue
		}
		folder := v1ArtifactPayloadPath(runtime.Module.ID, target.Destination)
		for parent := path.Dir(file); strings.HasPrefix(parent+"/", folder+"/"); parent = path.Dir(parent) {
			members[parent+"/"] = struct{}{}
		}
		for _, relative := range target.Retained {
			members[folder+"/"+relative+"/"] = struct{}{}
		}
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	// The engine walks each folder in the order of its names, so a folder sorts
	// by its name alone, before the slash.
	walked := func(name string) string { return strings.ReplaceAll(name, "/", "\x00") }
	sort.Slice(names, func(left, right int) bool { return walked(names[left]) < walked(names[right]) })
	return append(append([]string{"configs/", moduleDirectory}, names...), "manifest.jsonc", "metadata.json")
}

func captureContractArtifactNamesExact(zipPath string, expected ...string) bool {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return false
	}
	defer reader.Close()
	if len(reader.File) != len(expected) {
		return false
	}
	for index, file := range reader.File {
		if file.Name != expected[index] {
			return false
		}
	}
	return true
}

// The capture-contract adapter shares generation artifact checks without
// claiming generation-v2 validation, restore, or migration proof.
func captureContractGenerationRuntime(runtime *scenarioRuntime) (*scenarioRuntime, *Failure) {
	if runtime == nil || runtime.Module == nil || !runtime.Module.UsesImplicitConfigGeneration() || runtime.CapturePlan == nil || runtime.CapturePlan.generationPlan == nil {
		return nil, fail(CodeGenerationContract, "capture", "plan", "flat schema-v3 generation authority is absent")
	}
	pinned := runtime.CapturePlan.generationPlan
	if pinned.Instance.ID == "" {
		return nil, fail(CodeGenerationContract, "capture", "instance", "flat schema-v3 instance was not bound during fixture planning")
	}
	plan := &V2FixturePlan{context: runtime.validationContext(), Instance: pinned.Instance, TargetInstance: pinned.Instance,
		CaptureID: bundle.CaptureID(pinned.Module.ID, pinned.Set.ID, pinned.Instance.ID),
		Compiled:  v2CompiledFixture{ModuleID: pinned.Module.ID, ModuleRevision: pinned.Module.Revision, Set: *pinned.Set, Generation: *pinned.Generation, TargetGeneration: *pinned.Generation},
	}
	for _, target := range runtime.CapturePlan.Targets {
		fixture := V2FixtureTarget{Coordinate: target.Coordinate, Authored: target.AuthoredSource, Destination: target.Destination, Resolved: target.Resolved, Optional: target.Optional,
			Members: []V2FixtureFile{{Relative: ".", Path: target.Resolved, Captured: target.Content}},
		}
		plan.CaptureTargets = append(plan.CaptureTargets, fixture)
		plan.Targets = append(plan.Targets, fixture)
	}
	adapter := *runtime
	adapter.V2Plan = plan
	return &adapter, nil
}

func expectedCaptureContractGeneration(runtime *scenarioRuntime) (manifest.ConfigCapture, *Failure) {
	pinned := runtime.CapturePlan.generationPlan
	projected, err := bundle.ProjectCapturePlanningManifest(nil, nil, []bundle.ConfigSetCapturePlan{*pinned})
	if err != nil || len(projected.ConfigCaptures) != 1 {
		return manifest.ConfigCapture{}, fail(CodeGenerationContract, "capture", "plan", "flat schema-v3 capture projection failed")
	}
	capture := projected.ConfigCaptures[0]
	for _, target := range runtime.CapturePlan.Targets {
		digest := sha256.Sum256(target.Content)
		capture.PayloadManifest = append(capture.PayloadManifest, manifest.PayloadManifestEntry{RelativePath: target.Destination, Size: int64(len(target.Content)), SHA256: fmt.Sprintf("%x", digest)})
	}
	return capture, nil
}
