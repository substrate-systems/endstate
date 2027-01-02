// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/commands"
)

const (
	captureContractWarningCode    = "inventory_union_skipped"
	captureContractWarningMessage = "The installed-software list was not added, because without an answer from Winget nobody can say which of its entries belong to a package."
)

func validateCaptureContractCommandEvidence(raw []byte, events []map[string]any, runtime *scenarioRuntime, artifactBase string) *Failure {
	if runtime == nil || runtime.CapturePlan == nil || len(runtime.CapturePlan.Targets) == 0 {
		return fail(CodeEnvelopeContract, "capture", "data", "capture contract runtime authority is absent")
	}
	var data map[string]json.RawMessage
	fields := []string{"appsIncluded", "modulesWithoutApp", "configModules", "configModuleMap", "packageModuleMap", "outputPath", "outputFormat",
		"configsIncluded", "configsSkipped", "configsCaptureErrors", "sanitized", "isExample", "counts", "captureWarnings", "privateContent", "warnings", "configCapture", "manifest"}
	if runtime.CapturePlan.generationPlan != nil {
		fields = append(fields, "bundleSchemaVersion", "manifestVersion")
	}
	if rejectDuplicateJSONFields(raw) != nil || json.Unmarshal(raw, &data) != nil || !exactRawFields(data, fields...) {
		return fail(CodeEnvelopeContract, "capture", "data", "capture result has a malformed, duplicate, or foreign field shape")
	}
	if failure := validateCaptureContractWarnings(data["warnings"]); failure != nil {
		return failure
	}
	wantArtifact := "$ENDSTATE_ROOT/manifests/" + artifactBase
	if failure := validateCaptureContractApp(data["appsIncluded"], data["modulesWithoutApp"], runtime); failure != nil {
		return failure
	}
	if failure := validateCaptureContractModule(data["configModules"], runtime); failure != nil {
		return failure
	}
	if failure := validateCaptureOwnership(data, runtime); failure != nil {
		return failure
	}
	var outputPath, outputFormat string
	if json.Unmarshal(data["outputPath"], &outputPath) != nil || portableCapturePath(outputPath) != wantArtifact ||
		json.Unmarshal(data["outputFormat"], &outputFormat) != nil || outputFormat != "zip" {
		return fail(CodeEnvelopeContract, "capture", "outputPath", "capture artifact reference is not the exact ZIP")
	}
	if !rawStringArrayEquals(data["configsIncluded"], []string{captureContractModuleName(runtime)}) || !rawStringArrayEquals(data["configsSkipped"], []string{}) ||
		!rawStringArrayEquals(data["configsCaptureErrors"], []string{}) || !rawStringArrayEquals(data["captureWarnings"], []string{}) {
		return fail(CodeEnvelopeContract, "capture", "configsIncluded", "capture module outcome is not one successful config")
	}
	if !privateContentOfOnly(data["privateContent"], runtime.Module.ID) {
		return fail(CodeEnvelopeContract, "capture", "privateContent", "private content names more than the captured module")
	}
	var sanitized, isExample bool
	if json.Unmarshal(data["sanitized"], &sanitized) != nil || sanitized || json.Unmarshal(data["isExample"], &isExample) != nil || isExample {
		return fail(CodeEnvelopeContract, "capture", "flags", "capture contract used a sanitized or example projection")
	}
	var counts struct {
		FilteredRuntimes, Included, TotalFound, SensitiveExcludedCount, FilteredStoreApps, Skipped int
	}
	if json.Unmarshal(data["counts"], &counts) != nil || !rawHasExactFields(data["counts"], "filteredRuntimes", "included", "totalFound", "sensitiveExcludedCount", "filteredStoreApps", "skipped") ||
		counts.FilteredRuntimes != 0 || counts.Included != 1 || counts.TotalFound != 1 || counts.SensitiveExcludedCount != 0 || counts.FilteredStoreApps != 0 || counts.Skipped != 0 {
		return fail(CodeEnvelopeContract, "capture", "counts", "capture inventory counts are not the exact singleton")
	}
	if failure := validateCaptureContractDeclaration(data["configCapture"], runtime, false); failure != nil {
		return failure
	}
	var manifestRef map[string]json.RawMessage
	var manifestValue struct{ Name, Path string }
	if json.Unmarshal(data["manifest"], &manifestRef) != nil || !exactRawFields(manifestRef, "name", "path") || json.Unmarshal(data["manifest"], &manifestValue) != nil ||
		manifestValue.Name != "captured" || portableCapturePath(manifestValue.Path) != wantArtifact {
		return fail(CodeEnvelopeContract, "capture", "manifest", "capture manifest reference is not exact")
	}
	if runtime.CapturePlan.generationPlan != nil {
		adapter, failure := captureContractGenerationRuntime(runtime)
		if failure != nil {
			return failure
		}
		expected, failure := expectedCaptureContractGeneration(runtime)
		if failure != nil {
			return failure
		}
		if failure := validateV2CaptureEnvelope(raw, adapter, expected); failure != nil {
			return failure
		}
	}
	return validateCaptureContractEvents(events, runtime, wantArtifact)
}

func validateCaptureOwnership(data map[string]json.RawMessage, runtime *scenarioRuntime) *Failure {
	owner := runtime.Inventory.Ref
	wantPackages := 1
	if runtime.Inventory.Driver == "validation" {
		owner, wantPackages = runtime.Module.ID, 0
	}
	var moduleMap map[string]string
	if json.Unmarshal(data["configModuleMap"], &moduleMap) != nil || len(moduleMap) != 1 || moduleMap[owner] != runtime.Module.ID {
		return fail(CodeEnvelopeContract, "capture", "configModuleMap", "capture module ownership is not exact")
	}
	var packageMap map[string][]string
	packageKey := runtime.Inventory.Driver + ":" + runtime.Inventory.Ref
	if json.Unmarshal(data["packageModuleMap"], &packageMap) != nil || packageMap == nil || len(packageMap) != wantPackages || wantPackages != 0 && !exactStrings(packageMap[packageKey], []string{runtime.Module.ID}) {
		return fail(CodeEnvelopeContract, "capture", "packageModuleMap", "capture package ownership is not exact")
	}
	return nil
}

func validateCaptureContractWarnings(raw json.RawMessage) *Failure {
	var warnings []map[string]json.RawMessage
	if json.Unmarshal(raw, &warnings) != nil || len(warnings) != 1 || !exactRawFields(warnings[0], "code", "message") {
		return fail(CodeEnvelopeContract, "capture", "warnings", "capture contract warnings are not an exact singleton")
	}
	var warning struct{ Code, Message string }
	encoded, _ := json.Marshal(warnings[0])
	if json.Unmarshal(encoded, &warning) != nil || warning.Code != captureContractWarningCode || warning.Message != captureContractWarningMessage {
		return fail(CodeEnvelopeContract, "capture", "warnings", "capture contract warning differs from production")
	}
	return nil
}

func validateCaptureContractApp(raw, withoutApp json.RawMessage, runtime *scenarioRuntime) *Failure {
	var values []map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) != 1 || !exactRawFields(values[0], "source", "name", "id", "manifestId", "excludeId", "names", "moduleIds") {
		return fail(CodeEnvelopeContract, "capture", "appsIncluded", "captured app evidence is not an exact singleton")
	}
	var app struct {
		Source, Name, ID, ManifestID, ExcludeID string
		Names, ModuleIDs                        []string
	}
	value, _ := json.Marshal(values[0])
	source := runtime.Inventory.Source
	if source == "" {
		source = runtime.Inventory.Driver
	}
	if json.Unmarshal(value, &app) != nil || app.Source != source || app.Name != runtime.Inventory.DisplayName ||
		app.ID != runtime.Inventory.Ref || app.ManifestID != runtime.Inventory.AppID || app.ExcludeID != source+":"+runtime.Inventory.Ref || !slices.Contains(app.Names, app.ExcludeID) {
		return fail(CodeEnvelopeContract, "capture", "appsIncluded", "captured app identity differs from validation inventory")
	}
	if !exactStrings(app.ModuleIDs, []string{runtime.Module.ID}) || string(withoutApp) != "[]" {
		return fail(CodeEnvelopeContract, "capture", "appsIncluded", "captured app does not own exactly its module")
	}
	return nil
}

// captureContractModuleFields are the fields that every entry of configModules has.
var captureContractModuleFields = []string{"displayName", "wingetRefs", "chocolateyRefs", "appId", "id", "paths", "filesCaptured", "status", "neverShared"}

func validateCaptureContractModule(raw json.RawMessage, runtime *scenarioRuntime) *Failure {
	var values []map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) != 1 {
		return fail(CodeEnvelopeContract, "capture", "configModules", "capture module result is not an exact singleton")
	}
	fields := captureContractModuleFields
	if _, oneWay := values[0]["byHand"]; oneWay {
		fields = append(slices.Clone(fields), "byHand")
	}
	if !exactRawFields(values[0], fields...) {
		return fail(CodeEnvelopeContract, "capture", "configModules", "capture module result is not an exact singleton")
	}
	var value struct {
		DisplayName, AppID, ID, Status    string
		WingetRefs, ChocolateyRefs, Paths []string
		ByHand                            []string
		FilesCaptured                     int
		NeverShared                       bool
	}
	rawValue, _ := json.Marshal(values[0])
	wantPaths := captureContractPayloadPaths(runtime)
	if json.Unmarshal(rawValue, &value) != nil || value.DisplayName != runtime.Module.DisplayName || value.AppID != captureContractModuleName(runtime) || value.ID != runtime.Module.ID ||
		value.Status != "captured" || value.FilesCaptured != len(wantPaths) || !captureContractReferencesExact(value.WingetRefs, value.ChocolateyRefs, runtime) || !exactStrings(value.Paths, wantPaths) ||
		value.NeverShared != bundle.ShareModuleDenied(value.ID) || slices.ContainsFunc(value.ByHand, func(path string) bool { return !slices.Contains(wantPaths, path) }) {
		return fail(CodeEnvelopeContract, "capture", "configModules", "capture module result is vacuous, foreign, or inexact")
	}
	return nil
}

func captureContractReferencesExact(winget, chocolatey []string, runtime *scenarioRuntime) bool {
	if runtime.Inventory.Driver == "validation" {
		return len(winget) == 0 && len(chocolatey) == 0
	}
	return runtime.Inventory.Driver == "winget" && exactStrings(winget, []string{runtime.Inventory.Ref}) && len(chocolatey) == 0
}

func captureContractPayloadPaths(runtime *scenarioRuntime) []string {
	if runtime == nil || runtime.CapturePlan == nil {
		return nil
	}
	paths := make([]string, 0, len(runtime.CapturePlan.Targets))
	for _, target := range runtime.CapturePlan.Targets {
		payload := v1ArtifactPayloadPath(runtime.Module.ID, target.Destination)
		if pinned := runtime.CapturePlan.generationPlan; pinned != nil {
			payload = bundle.ConfigPayloadRoot(runtime.Module.ID, bundle.CaptureID(runtime.Module.ID, pinned.Set.ID, pinned.Instance.ID)) + "/" + target.Destination
		}
		paths = append(paths, payload)
	}
	sort.Strings(paths)
	return paths
}

func captureContractDestinations(runtime *scenarioRuntime) []string {
	if runtime == nil || runtime.CapturePlan == nil {
		return nil
	}
	destinations := make([]string, 0, len(runtime.CapturePlan.Targets))
	for _, target := range runtime.CapturePlan.Targets {
		destinations = append(destinations, target.Destination)
	}
	sort.Strings(destinations)
	return destinations
}

// validateCaptureContractDeclaration checks what the capture says that the save holds of the module: everything
// that the module declares, or nothing when the computer has none of it.
func validateCaptureContractDeclaration(raw json.RawMessage, runtime *scenarioRuntime, absent bool) *Failure {
	var summary map[string]json.RawMessage
	fields := []string{"modules"}
	if runtime.CapturePlan.generationPlan != nil {
		fields = append(fields, "configSets", "counts", "diagnostics")
	}
	if json.Unmarshal(raw, &summary) != nil || !exactRawFields(summary, fields...) {
		return fail(CodeEnvelopeContract, "capture", "configCapture", "capture declaration summary has a foreign field")
	}
	var modules []map[string]json.RawMessage
	if json.Unmarshal(summary["modules"], &modules) != nil || len(modules) != 1 || !exactRawFields(modules[0], "id", "displayName", "entries", "files") {
		return fail(CodeEnvelopeContract, "capture", "configCapture", "capture declaration summary is not exact")
	}
	var value struct {
		ID, DisplayName string
		Entries         int
		Files           []string
	}
	rawValue, _ := json.Marshal(modules[0])
	wantEntries, wantFiles := len(runtime.CapturePlan.Restores), captureContractDestinations(runtime)
	if absent {
		wantEntries, wantFiles = 0, []string{}
	}
	if json.Unmarshal(rawValue, &value) != nil || value.ID != runtime.Module.ID || value.DisplayName != runtime.Module.DisplayName || value.Entries != wantEntries ||
		value.Files == nil || !exactStrings(value.Files, wantFiles) {
		return fail(CodeEnvelopeContract, "capture", "configCapture", "capture declaration differs from production")
	}
	return nil
}

func validateCaptureContractEvents(events []map[string]any, runtime *scenarioRuntime, wantArtifact string) *Failure {
	if len(events) != 7 || events[0]["event"] != "phase" || events[0]["phase"] != "capture" ||
		events[1]["event"] != "progress" || events[1]["phase"] != "capture" || events[1]["stage"] != "inventory" ||
		events[2]["event"] != "item" || events[3]["event"] != "progress" || events[3]["phase"] != "capture" || events[3]["stage"] != "settings" ||
		events[4]["event"] != "progress" || events[4]["phase"] != "capture" || events[4]["stage"] != "packaging" ||
		events[5]["event"] != "artifact" || events[6]["event"] != "summary" {
		return fail(CodeEventContract, "capture", "events", "capture event sequence is not exact")
	}
	item := events[2]
	if item["id"] != runtime.Inventory.Ref || !strings.EqualFold(fmt.Sprint(item["driver"]), runtime.Inventory.Driver) || item["name"] != runtime.Inventory.DisplayName ||
		item["status"] != "present" || item["reason"] != "detected" || item["message"] != "Detected "+runtime.Inventory.DisplayName {
		return fail(CodeEventContract, "capture", "item", "capture item event identity or status is not exact")
	}
	artifact := events[5]
	if artifact["phase"] != "capture" || artifact["kind"] != "manifest" || portableCapturePath(fmt.Sprint(artifact["path"])) != wantArtifact {
		return fail(CodeEventContract, "capture", "artifact", "capture artifact event is not exact")
	}
	total, totalOK := eventInteger(events[6], "total")
	success, successOK := eventInteger(events[6], "success")
	skipped, skippedOK := eventInteger(events[6], "skipped")
	failed, failedOK := eventInteger(events[6], "failed")
	if events[6]["phase"] != "capture" || !totalOK || !successOK || !skippedOK || !failedOK || total != 1 || success != 1 || skipped != 0 || failed != 0 {
		return fail(CodeEventContract, "capture", "summary", "capture summary is not the exact singleton success")
	}
	return nil
}

func portableCapturePath(value string) string { return strings.ReplaceAll(value, `\`, "/") }

// privateContentOfOnly accepts an empty list, for a module whose files hold no text that a person types, and else
// this module alone with one of the two reasons of the contract.
func privateContentOfOnly(raw json.RawMessage, moduleID string) bool {
	var found []commands.PrivateContent
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&found) != nil || found == nil || len(found) > 1 {
		return false
	}
	return len(found) == 0 || found[0].ModuleID == moduleID && found[0].DisplayName != "" &&
		(found[0].Reason == "login_found" || found[0].Reason == "can_hold_login")
}

func rawStringArrayEquals(raw json.RawMessage, want []string) bool {
	var got []string
	return json.Unmarshal(raw, &got) == nil && exactStrings(got, want)
}
