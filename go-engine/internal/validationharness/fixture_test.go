// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmatrix"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func TestFixturePlanDeterministicFilesDirectoriesOptionalAndExclusion(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	firstContext := fixtureValidationContext(t, mod.ID, scenario.ID)
	first, failure := compileFixturePlan(firstContext, mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	secondContext := fixtureValidationContext(t, mod.ID, scenario.ID)
	second, failure := compileFixturePlan(secondContext, mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	if len(first.Targets) != 2 || len(second.Targets) != 2 {
		t.Fatalf("targets = %d/%d, want 2", len(first.Targets), len(second.Targets))
	}
	for index := range first.Targets {
		if first.Targets[index].Captured != second.Targets[index].Captured || first.Targets[index].Mutated != second.Targets[index].Mutated {
			t.Fatalf("target %d sentinel is not deterministic", index)
		}
	}
	if first.Targets[0].Directory || !first.Targets[1].Directory || !first.Targets[0].Optional || len(first.Targets[1].OverlappingExcluded) == 0 {
		t.Fatalf("compiled fixture shape = %+v", first.Targets)
	}

	if failure := first.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	if failure := first.CompareCaptureSeed(); failure != nil {
		t.Fatal(failure)
	}
	for _, excluded := range first.Targets[1].OverlappingExcluded {
		if _, err := os.Stat(excluded.Path); err != nil {
			t.Fatalf("excluded fixture was not materialized: %v", err)
		}
	}
	if failure := first.Mutate(); failure != nil {
		t.Fatal(failure)
	}
	if failure := first.CompareMutated(); failure != nil {
		t.Fatal(failure)
	}
	if failure := first.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	if failure := first.CompareCaptureSeed(); failure != nil {
		t.Fatalf("repeat materialization did not converge: %v", failure)
	}
	directory := first.Targets[1].Resolved
	if _, err := os.Stat(filepath.Join(directory, filepath.Base(directory))); !os.IsNotExist(err) {
		t.Fatalf("directory copy nested itself at %s", directory)
	}
}

func productionFixturePlan(t *testing.T, moduleID string) (*modules.Module, *FixturePlan) {
	t.Helper()
	repo := productionLiveRepoRoot(t)
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules[moduleID]
	record := catalog.Records[moduleID]
	if mod == nil || len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("%s catalog authority = module=%+v scenarios=%+v", moduleID, mod, record.Synthetic.Scenarios)
	}
	scenario := record.Synthetic.Scenarios[0]
	definitions, failure := compileFixtureDefinitionsAt(repo, mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	return mod, plan
}

// Dolphin names the files that it takes from Config, so its verifier checks the
// folder itself. No target may cover that folder, or an unnamed file travels.
func TestProductionDolphinAutoFixtureNamesTheFilesOfConfig(t *testing.T) {
	_, plan := productionFixturePlan(t, "apps.dolphin-emulator")
	files, directories := 0, 0
	for index, target := range plan.Targets {
		if target.Directory {
			directories++
		} else {
			files++
		}
		if strings.HasSuffix(target.Authored, `\Config`) {
			t.Fatalf("Dolphin takes the whole Config folder: %+v", target)
		}
		for other := range plan.Targets[:index] {
			if fixtureTargetRootsOverlap(target.Resolved, plan.Targets[other].Resolved) {
				t.Fatalf("Dolphin fixture target roots overlap: %q and %q", target.Resolved, plan.Targets[other].Resolved)
			}
		}
	}
	if files != 18 || directories != 8 {
		t.Fatalf("Dolphin targets = %d files and %d directories, want 18 and 8", files, directories)
	}
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
}

func TestProductionClinkAutoFixtureUsesOneDirectoryAndItsExclusions(t *testing.T) {
	repo := productionLiveRepoRoot(t)
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules["apps.clink"]
	record := catalog.Records["apps.clink"]
	if mod == nil || len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("Clink catalog authority = module=%+v scenarios=%+v", mod, record.Synthetic.Scenarios)
	}
	scenario := record.Synthetic.Scenarios[0]
	definitions, failure := compileFixtureDefinitionsAt(repo, mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	if len(definitions.Entries) != 1 || definitions.Entries[0].Destination != "apps/clink/profile" {
		t.Fatalf("Clink capture destination = %+v, want existing profile lane", definitions.Entries)
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	if len(plan.Targets) != 1 {
		t.Fatalf("Clink targets = %+v, want one parent directory", plan.Targets)
	}
	target := plan.Targets[0]
	if !target.Directory || target.Authored != `%LOCALAPPDATA%\clink` || target.PayloadPath != filepath.Join(target.Resolved, "clink_settings") {
		t.Fatalf("Clink target = %+v", target)
	}
	if len(target.CaptureExcluded) != len(mod.Capture.ExcludeGlobs) || len(target.RestoreExcluded)+len(target.OverlappingExcluded) != 0 {
		t.Fatalf("Clink exclusions = capture:%+v restore:%+v overlap:%+v", target.CaptureExcluded, target.RestoreExcluded, target.OverlappingExcluded)
	}
}

func TestProductionRipgrepSchemaV3WindowsFixtureMapsEngineCoordinates(t *testing.T) {
	repo := productionLiveRepoRoot(t)
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules["apps.ripgrep"]
	record := catalog.Records["apps.ripgrep"]
	if mod == nil || mod.SourceSchemaVersion != 3 || mod.Platform != "windows" || len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("ripgrep catalog authority = module=%+v scenarios=%+v", mod, record.Synthetic.Scenarios)
	}
	scenario := record.Synthetic.Scenarios[0]
	plan, failure := compileCaptureContractAt(repo, mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	validationContext := fixtureValidationContext(t, mod.ID, scenario.ID)
	for index := range plan.Targets {
		resolved, err := validationContext.ResolveHostPath(plan.Targets[index].AuthoredSource, validationmode.HostPathPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		plan.Targets[index].Resolved = resolved
	}
	if len(plan.Targets) != 2 {
		t.Fatalf("ripgrep fixture targets = %+v, want two", plan.Targets)
	}
	profile, _ := validationContext.VirtualRoot("USERPROFILE")
	appData, _ := validationContext.VirtualRoot("APPDATA")
	want := map[string]string{
		"${home}/.ripgreprc":                filepath.Join(profile, ".ripgreprc"),
		"${windows.appdata}/ripgrep/config": filepath.Join(appData, "ripgrep", "config"),
	}
	for _, target := range plan.Targets {
		if target.Resolved != want[target.AuthoredSource] {
			t.Fatalf("ripgrep fixture target %q resolved to %q, want %q", target.AuthoredSource, target.Resolved, want[target.AuthoredSource])
		}
	}
}

func TestProductionKodiV1ArtifactFlattensNestedDestination(t *testing.T) {
	repo := productionLiveRepoRoot(t)
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules["apps.kodi"]
	record := catalog.Records["apps.kodi"]
	if mod == nil || len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("Kodi catalog authority = module=%+v scenarios=%+v", mod, record.Synthetic.Scenarios)
	}
	scenario := record.Synthetic.Scenarios[0]
	definitions, failure := compileFixtureDefinitionsAt(repo, mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	for _, target := range plan.Targets {
		if target.Destination != "apps/kodi/userdata/keymaps" {
			continue
		}
		if got, want := v1ArtifactPayloadPath(mod.ID, target.Destination), "configs/kodi/keymaps"; got != want {
			t.Fatalf("flattened v1 payload root = %q, want %q", got, want)
		}
		if got, want := v1RestoreSource(mod.ID, target.Destination), "./configs/kodi/keymaps"; got != want {
			t.Fatalf("rewritten v1 restore source = %q, want %q", got, want)
		}
		if got, ok := targetArtifactPayloadName(mod.ID, target); !ok || got != "configs/kodi/keymaps/"+fixturePayloadName {
			t.Fatalf("Kodi artifact member = %q, %t", got, ok)
		}
		return
	}
	t.Fatal("Kodi keymaps capture target is absent")
}

func TestFixtureComparisonDetectsContentMismatch(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	if err := os.WriteFile(plan.Targets[0].PayloadPath, []byte("wrong"), 0o600); err != nil {
		t.Fatal(err)
	}
	if failure := plan.CompareCaptured(); failure == nil || failure.Code != CodeContentMismatch {
		t.Fatalf("failure = %+v", failure)
	}
}

// The round trip starts no app, so it writes the sign of the first start of LibreOffice
// itself. It does so after the capture, which has to be the same as without the sign.
func TestFixtureWritesTheSignOfTheFirstStart(t *testing.T) {
	for folder, wanted := range map[string]bool{`LibreOffice\\4\\user`: true, "Fixture": false} {
		text := strings.ReplaceAll(directoryFixtureModuleJSON, `Fixture\\`, folder+`\\`)
		if wanted && text == directoryFixtureModuleJSON {
			t.Fatal("the module has no folder to rename")
		}
		mod, err := modules.ParseModuleJSON([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		scenario, definitions := directoryFixtureDefinitions(t, mod)
		context := fixtureValidationContext(t, mod.ID, scenario.ID)
		plan, failure := compileFixturePlan(context, mod, scenario, definitions)
		if failure != nil {
			t.Fatal(failure)
		}
		if failure := plan.MaterializeCaptured(); failure != nil {
			t.Fatal(failure)
		}
		file := filepath.Join(filepath.Dir(plan.Targets[0].Resolved), "registrymodifications.xcu")
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("the capture sees the sign: %v", err)
		}
		if failure := plan.Mutate(); failure != nil {
			t.Fatal(failure)
		}
		data, err := os.ReadFile(file)
		if started, _ := modules.LibreOfficeStarted(data); started != wanted || !wanted && !os.IsNotExist(err) {
			t.Fatalf("%s: a sign after the mutation: %v, %v", folder, started, err)
		}
		if failure := plan.CompareMutated(); failure != nil {
			t.Fatal(failure)
		}
	}
}

func TestFixtureComparisonRejectsExtraDirectoryDescendant(t *testing.T) {
	plan := fixtureScenarioRuntime(t).Plan
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	if failure := plan.Mutate(); failure != nil {
		t.Fatal(failure)
	}
	for _, target := range plan.Targets {
		if err := os.WriteFile(target.PayloadPath, []byte(target.Captured), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	extra := filepath.Join(plan.Targets[1].Resolved, "unexpected.txt")
	if err := os.WriteFile(extra, []byte("unexpected"), 0o600); err != nil {
		t.Fatal(err)
	}
	if failure := plan.CompareCaptured(); failure == nil || failure.Code != CodeContentMismatch {
		t.Fatalf("extra descendant failure = %+v", failure)
	}
}

func TestFixturePlanRejectsUnwitnessableExcludeGlob(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	definitions.Entries[1].TargetExclude = []string{"**/profile-??.tmp"}
	if _, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions); failure == nil || failure.Code != CodeUnsupportedFixture {
		t.Fatalf("unwitnessable exclude failure = %+v", failure)
	}
}

func TestFixturePlanWitnessesWildcardDirectoryExcludeWithProductionMatcher(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	definitions.Entries[1].TargetExclude = []string{"**/Crash*/**"}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	witnesses := plan.Targets[1].RestoreExcluded
	if len(witnesses) != 1 {
		t.Fatalf("wildcard directory witnesses = %+v, want exactly one", witnesses)
	}
	if got, want := witnesses[0].Relative, "Crashfixture/"+fixturePayloadName; got != want {
		t.Fatalf("wildcard directory witness = %q, want %q", got, want)
	}
	matched, err := bundle.ConfigPathMatchesExcludeGlob("", witnesses[0].Relative, "**/Crash*/**")
	if err != nil || !matched {
		t.Fatalf("production matcher witness = %t, %v; want true, nil", matched, err)
	}
}

func TestExcludedFixtureRelativesWitnessesBasenameWildcardsWithProductionMatcher(t *testing.T) {
	patterns := []string{"**/clink_history*", "**/met*.vmd"}
	witnesses, ok := excludedFixtureRelatives(patterns)
	if !ok || !exactStrings(witnesses, []string{"clink_historyfixture", "metfixture.vmd"}) {
		t.Fatalf("basename wildcard witnesses = %v, %t", witnesses, ok)
	}
	for index, witness := range witnesses {
		matched, err := bundle.ConfigPathMatchesExcludeGlob("", witness, patterns[index])
		if err != nil || !matched {
			t.Fatalf("production matcher witness %q for %q = %t, %v", witness, patterns[index], matched, err)
		}
	}
}

func TestExcludedFixtureRelativesRejectsUnsafeOrUnreachablePatterns(t *testing.T) {
	for _, pattern := range []string{"../history*", "**/profile-??.tmp", "**/broken[.tmp", "**/nested/path*.tmp"} {
		if witnesses, ok := excludedFixtureRelatives([]string{pattern}); ok || witnesses != nil {
			t.Fatalf("unsafe pattern %q witnesses = %v, %t", pattern, witnesses, ok)
		}
	}
}

func TestFixturePlanWitnessesWildcardGlobalDirectoryExcludeWithProductionMatcher(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	for index := range definitions.Entries {
		definitions.Entries[index].GlobalExclude = []string{"**/Crash*/**"}
	}
	first, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	second, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	for _, plan := range []*FixturePlan{first, second} {
		witnesses := plan.Targets[1].CaptureExcluded
		if len(witnesses) != 1 {
			t.Fatalf("wildcard global directory witnesses = %+v, want exactly one", witnesses)
		}
		if got, want := witnesses[0].Relative, "Crashfixture/"+fixturePayloadName; got != want {
			t.Fatalf("wildcard global directory witness = %q, want %q", got, want)
		}
		matched, err := bundle.ConfigPathMatchesExcludeGlob("", witnesses[0].Relative, "**/Crash*/**")
		if err != nil || !matched {
			t.Fatalf("production matcher global witness = %t, %v; want true, nil", matched, err)
		}
	}
	if first.Targets[1].CaptureExcluded[0].Relative != second.Targets[1].CaptureExcluded[0].Relative {
		t.Fatal("wildcard global directory witness is not deterministic")
	}
}

func TestFixturePlanClassifiesConcreteRestoreWitnessMatchingGlobalCapturePattern(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	for index := range definitions.Entries {
		definitions.Entries[index].GlobalExclude = []string{"**/*fixture*"}
	}
	definitions.Entries[1].TargetExclude = []string{"**/Logs/**"}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	target := plan.Targets[1]
	if len(target.CaptureExcluded) != 1 || len(target.RestoreExcluded) != 0 || len(target.OverlappingExcluded) != 1 {
		t.Fatalf("concrete global/restore roles = capture:%+v restore:%+v overlap:%+v", target.CaptureExcluded, target.RestoreExcluded, target.OverlappingExcluded)
	}
	witness := target.OverlappingExcluded[0]
	if !exactStrings(witness.CapturePatterns, []string{"**/*fixture*"}) || !exactStrings(witness.RestorePatterns, []string{"**/Logs/**"}) {
		t.Fatalf("concrete global/restore witness = %+v", witness)
	}
}

func TestFixturePlanSeparatesCaptureAndRestoreExcludeWitnesses(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(splitExcludeFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	target := &plan.Targets[1]
	if len(target.CaptureExcluded) != 1 || len(target.RestoreExcluded) != 1 || len(target.OverlappingExcluded) != 0 {
		t.Fatalf("exclusion roles = capture:%+v restore:%+v overlap:%+v", target.CaptureExcluded, target.RestoreExcluded, target.OverlappingExcluded)
	}
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	assertFixtureWitnessContent(t, target.CaptureExcluded[0].Path, target.CaptureExcluded[0].Captured)
	assertFixtureWitnessContent(t, target.RestoreExcluded[0].Path, target.RestoreExcluded[0].Captured)
	if failure := plan.Mutate(); failure != nil {
		t.Fatal(failure)
	}
	if _, err := os.Lstat(target.CaptureExcluded[0].Path); !os.IsNotExist(err) {
		t.Fatalf("capture-only witness survived target mutation: %v", err)
	}
	assertFixtureWitnessContent(t, target.RestoreExcluded[0].Path, target.RestoreExcluded[0].Mutated)
	if failure := plan.MaterializeRestored(); failure != nil {
		t.Fatal(failure)
	}
	if failure := plan.CompareCaptured(); failure != nil {
		t.Fatalf("restore-only witness was not preserved through restore: %+v", failure)
	}
}

func TestFixturePlanRestoresNonExcludedCaptureAncestorDirectories(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	for index := range definitions.Entries {
		definitions.Entries[index].GlobalExclude = []string{`**\HeidiSQL\Backups\**`}
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	target := plan.Targets[1]
	ancestor := filepath.Join(target.Resolved, "HeidiSQL")
	excluded := filepath.Join(ancestor, "Backups")
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	if failure := plan.CompareCaptureSeed(); failure != nil {
		t.Fatal(failure)
	}
	if failure := plan.Mutate(); failure != nil {
		t.Fatal(failure)
	}
	if _, err := os.Lstat(ancestor); !os.IsNotExist(err) {
		t.Fatalf("mutated fixture retained capture-only ancestor: %v", err)
	}
	if failure := plan.MaterializeRestored(); failure != nil {
		t.Fatal(failure)
	}
	info, err := os.Lstat(ancestor)
	if err != nil || !info.IsDir() {
		t.Fatalf("restored fixture omitted retained capture ancestor: info=%v err=%v", info, err)
	}
	if _, err := os.Lstat(excluded); !os.IsNotExist(err) {
		t.Fatalf("restored fixture materialized excluded descendant: %v", err)
	}
	if failure := plan.CompareRestored(); failure != nil {
		t.Fatalf("restored fixture rejected retained capture ancestor: %+v", failure)
	}
	if failure := plan.Mutate(); failure != nil {
		t.Fatal(failure)
	}
	if _, err := os.Lstat(ancestor); !os.IsNotExist(err) {
		t.Fatalf("reverted fixture retained capture-only ancestor: %v", err)
	}
}

func TestFixturePlanRestoresRetainedAncestorAlreadyCreatedByNestedPayload(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	mod.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `%APPDATA%\Fixture\profiles\Foo\settings.json`}}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	for index := range definitions.Entries {
		definitions.Entries[index].GlobalExclude = []string{`**\Foo\Backups\**`}
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	target := &plan.Targets[1]
	if !containsFixtureRelative(target.RetainedCaptureAncestorDirs, "Foo") {
		t.Fatalf("retained capture ancestors = %#v, want Foo", target.RetainedCaptureAncestorDirs)
	}
	if failure := plan.MaterializeRestored(); failure != nil {
		t.Fatalf("restore with payload-created retained ancestor: %+v", failure)
	}
	if failure := plan.CompareRestored(); failure != nil {
		t.Fatalf("restored comparison with payload-created retained ancestor: %+v", failure)
	}
	if failure := plan.Mutate(); failure != nil {
		t.Fatalf("mutated fixture changed semantics: %+v", failure)
	}
	if failure := plan.CompareMutated(); failure != nil {
		t.Fatalf("mutated comparison changed semantics: %+v", failure)
	}
}

func TestRetainedCaptureAncestorDirectoryRejectsFileCollision(t *testing.T) {
	plan := fixtureScenarioRuntime(t).Plan
	target := &plan.Targets[1]
	target.RetainedCaptureAncestorDirs = []string{"Foo"}
	path := filepath.Join(target.Resolved, "Foo")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not-a-directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if failure := plan.materializeRetainedCaptureAncestorDirs(target); failure == nil || failure.Code != CodeIsolationFailure {
		t.Fatalf("file collision failure = %+v", failure)
	}
}

func TestProductionCatalogCaptureExcludesRetainNonExcludedAncestors(t *testing.T) {
	repo := productionLiveRepoRoot(t)
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		moduleID, retained string
	}{
		{moduleID: "apps.heidisql", retained: "HeidiSQL"},
	} {
		t.Run(test.moduleID, func(t *testing.T) {
			mod := catalog.Modules[test.moduleID]
			scenario := catalog.Records[test.moduleID].Synthetic.Scenarios[0]
			definitions, failure := compileFilesystemFixtureDefinitions(mod, scenario, false)
			if failure != nil {
				t.Fatal(failure)
			}
			plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
			if failure != nil {
				t.Fatal(failure)
			}
			var target *FixtureTarget
			for index := range plan.Targets {
				if plan.Targets[index].Directory {
					target = &plan.Targets[index]
					break
				}
			}
			if target == nil || !containsFixtureRelative(target.RetainedCaptureAncestorDirs, test.retained) {
				t.Fatalf("retained capture ancestors = %+v, want %q", target, test.retained)
			}
			if failure := plan.MaterializeCaptured(); failure != nil {
				t.Fatal(failure)
			}
			if failure := plan.Mutate(); failure != nil {
				t.Fatal(failure)
			}
			retainedPath := filepath.Join(target.Resolved, filepath.FromSlash(test.retained))
			if _, err := os.Lstat(retainedPath); !os.IsNotExist(err) {
				t.Fatalf("mutated fixture retained capture-only ancestor: %v", err)
			}
			if failure := plan.MaterializeRestored(); failure != nil {
				t.Fatal(failure)
			}
			if info, err := os.Lstat(retainedPath); err != nil || !info.IsDir() {
				t.Fatalf("restored fixture omitted retained capture ancestor: info=%v err=%v", info, err)
			}
			if failure := plan.CompareRestored(); failure != nil {
				t.Fatal(failure)
			}
		})
	}
}

func containsFixtureRelative(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(catalogPath(value), catalogPath(want)) {
			return true
		}
	}
	return false
}

func TestFixturePlanModelsCaptureRestoreExcludeOverlapWithoutRestoreClaim(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	target := plan.Targets[1]
	if len(target.CaptureExcluded) != 0 || len(target.RestoreExcluded) != 0 || len(target.OverlappingExcluded) != 1 {
		t.Fatalf("overlapping exclusion was overclaimed: capture:%+v restore:%+v overlap:%+v", target.CaptureExcluded, target.RestoreExcluded, target.OverlappingExcluded)
	}
}

func assertFixtureWitnessContent(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("fixture witness %s = %q, %v; want %q", filepath.Base(path), data, err, want)
	}
}

func TestFixturePlanAcceptsFileOnlyNonmatchingGlobalExcludeWithoutWitness(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(fixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	mod.Capture.ExcludeGlobs = []string{`**\*.log`}
	scenario := fixtureScenario()
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Directory || len(plan.Targets[0].CaptureExcluded) != 0 {
		t.Fatalf("file-only nonmatching global exclude plan = %+v", plan)
	}
}

func TestFixturePlanRejectsFileOnlyGlobalExcludeMatchingExactSourceBasename(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(fixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	mod.Capture.ExcludeGlobs = []string{`**\settings.json`}
	scenario := fixtureScenario()
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	if plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions); plan != nil || failure == nil || failure.Code != CodeUnsupportedFixture || failure.Coordinate != "capture.files[0]" {
		t.Fatalf("matching file-only global exclude plan=%+v failure=%+v", plan, failure)
	}
}

func TestFixturePlanRejectsMalformedFileOnlyGlobalExclude(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(fixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	mod.Capture.ExcludeGlobs = []string{`**\broken[.tmp`}
	scenario := fixtureScenario()
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	if plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions); plan != nil || failure == nil || failure.Code != CodeUnsupportedFixture || failure.Coordinate != "capture.excludeGlobs[0]" {
		t.Fatalf("malformed file-only global exclude plan=%+v failure=%+v", plan, failure)
	}
}

func TestFixturePlanMixedGlobalExcludeRejectsMatchingDirectFile(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(directoryFixtureModuleJSON))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	for index := range definitions.Entries {
		definitions.Entries[index].GlobalExclude = []string{`**\settings.json`}
	}
	if plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions); plan != nil || failure == nil || failure.Code != CodeUnsupportedFixture || failure.Coordinate != "capture.files[0]" {
		t.Fatalf("matching mixed global exclude plan=%+v failure=%+v", plan, failure)
	}
}

func TestFixturePlanRejectsOverlappingTargetRootsBeforeMaterialization(t *testing.T) {
	for _, targets := range [][2]string{
		{`%APPDATA%\Fixture\Profiles`, `%APPDATA%\fixture\profiles`},
		{`%APPDATA%\Fixture/Profiles`, `%APPDATA%\fixture\Profiles\Nested`},
	} {
		mod, err := modules.ParseModuleJSON([]byte(fixtureTargetTopologyModuleJSON(targets[0], targets[1])))
		if err != nil {
			t.Fatal(err)
		}
		scenario := fixtureScenario()
		definitions, failure := compileFixtureDefinitions(mod, scenario)
		if failure != nil {
			t.Fatal(failure)
		}
		plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
		if plan != nil || failure == nil || failure.Code != CodeUnsupportedFixture {
			t.Fatalf("overlapping targets plan=%+v failure=%+v", plan, failure)
		}
	}

	mod, err := modules.ParseModuleJSON([]byte(fixtureTargetTopologyModuleJSON(`%APPDATA%\Fixture\Profiles`, `%APPDATA%\Fixture\ProfilesBackup`)))
	if err != nil {
		t.Fatal(err)
	}
	scenario := fixtureScenario()
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	if plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions); failure != nil || len(plan.Targets) != 2 {
		t.Fatalf("sibling target plan=%+v failure=%+v", plan, failure)
	}
}

func TestRoundtripFixtureRejectsRestoreWithoutBackupEvidence(t *testing.T) {
	raw := strings.Replace(directoryFixtureModuleJSON, `"backup":true`, `"backup":false`, 1)
	mod, err := modules.ParseModuleJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, failure := compileFixtureDefinitions(mod, fixtureScenario()); failure == nil || failure.Code != CodeUnsupportedFixture || failure.Coordinate != "restore[0]" {
		t.Fatalf("failure = %+v", failure)
	}
}

func TestCompileFixtureDefinitionsRejectsWildcardAuthoredOperationsBeforePlanning(t *testing.T) {
	repositoryRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := modules.LoadCatalog(filepath.Join(repositoryRoot, "modules", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	blender := catalog["apps.blender"]
	if blender == nil {
		t.Fatal("apps.blender is absent from catalog")
	}
	invented := func(source, target string) *modules.Module {
		module := *blender
		module.Restore = []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/blender/example.xml", Target: target, Backup: true}}
		module.Capture = &modules.CaptureDef{Files: []modules.CaptureFile{{Source: source, Dest: "apps/blender/example.xml"}}}
		return &module
	}
	blenderVerifying := func(path string) *modules.Module {
		module := *blender
		module.Verify = []modules.VerifyDef{{Type: "file-exists", Path: path}}
		return &module
	}

	for _, test := range []struct {
		name       string
		module     *modules.Module
		coordinate string
	}{
		{name: "restore target", module: invented(`%APPDATA%\Example\Editor\example.xml`, `%APPDATA%\Example\Editor*\example.xml`), coordinate: "restore[0].target"},
		{name: "capture source", module: invented(`%APPDATA%\Example\Editor*\example.xml`, `%APPDATA%\Example\Editor\example.xml`), coordinate: "capture.files[0].source"},
		{name: "Blender file verifier", module: blenderVerifying(`%ProgramFiles%\Blender Foundation\Blender*\blender.exe`), coordinate: "verify[0].path"},
		{name: "Blender file verifier character class", module: blenderVerifying(`%ProgramFiles%\Blender Foundation\Blender[0-9]\blender.exe`), coordinate: "verify[0].path"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, failure := compileFixtureDefinitions(test.module, fixtureScenario())
			if failure == nil || failure.Code != CodeUnsupportedFixture || failure.Phase != "fixture" || failure.Coordinate != test.coordinate || failure.Detail != "authored operation does not support wildcard paths" {
				t.Fatalf("failure = %+v", failure)
			}
		})
	}
}

func directoryFixtureDefinitions(t *testing.T, mod *modules.Module) (validationmatrix.Scenario, fixtureDefinitions) {
	t.Helper()
	scenario := fixtureScenario()
	scenario.Fixture = validationmatrix.Fixture{Type: validationmatrix.FixtureDeclarative}
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	definitions.Entries[0].Kind = fixtureKindFile
	definitions.Entries[1].Kind = fixtureKindDirectory
	return scenario, definitions
}

// A module can name a file that can hold a login, so that a setup of a person can bring it. No save has it.
func TestAWithheldFileHasNoPartInTheSave(t *testing.T) {
	mod, err := modules.ParseModuleJSON([]byte(strings.Replace(directoryFixtureModuleJSON, `"sensitivity":"none",`,
		`"sensitivity":"low","secrets":{"files":["%APPDATA%\\Fixture\\settings.json"],"warning":"It can hold a login."},`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	scenario, definitions := directoryFixtureDefinitions(t, mod)
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	if len(plan.Targets) != 1 || !plan.Targets[0].Directory || len(plan.Withheld) != 1 || plan.OperationCount() != 1 || len(plan.RestoreTargets()) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	allWithheld := *mod
	allWithheld.Secrets = &modules.SecretsDef{Files: []string{`%APPDATA%\Fixture\settings.json`}}
	alone := fixtureDefinitions{Entries: definitions.Entries[:1]}
	if whole, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), &allWithheld, scenario, alone); failure != nil || len(whole.Targets) != 1 || len(whole.Withheld) != 0 {
		t.Errorf("a module of which nothing is saved: %+v, %+v", whole, failure)
	}
	wide := *mod
	wide.Secrets = &modules.SecretsDef{Files: []string{`%APPDATA%\Fixture\settings.*`}}
	if expected, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), &wide, scenario, definitions); failure != nil || len(expected.Targets) != 2 || len(expected.Withheld) != 0 {
		t.Errorf("a wider secret takes a file out of what the save must have: %+v, %+v", expected, failure)
	}
	content := func() string {
		data, err := os.ReadFile(plan.Withheld[0].Resolved)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, step := range []struct {
		name      string
		make, see func() *Failure
		want      string
	}{
		{"at the capture", plan.MaterializeCaptured, plan.CompareCaptureSeed, plan.Withheld[0].Captured},
		{"before the restore", plan.Mutate, plan.CompareMutated, plan.Withheld[0].Mutated},
		{"after the restore", plan.MaterializeRestored, plan.CompareRestored, plan.Withheld[0].Mutated},
	} {
		if failure := step.make(); failure != nil {
			t.Fatalf("%s: %+v", step.name, failure)
		}
		if failure := step.see(); failure != nil || content() != step.want {
			t.Errorf("%s: %+v, content %q", step.name, failure, content())
		}
	}
	if err := os.WriteFile(plan.Withheld[0].Resolved, []byte(plan.Withheld[0].Captured), 0o600); err != nil {
		t.Fatal(err)
	}
	type row struct{ target, status string }
	own, foreign := row{plan.Targets[0].Authored, "restored"}, row{strings.ToUpper(plan.Withheld[0].Authored), "skipped_missing_source"}
	for _, test := range []struct {
		rows []row
		want bool
	}{{[]row{own, foreign}, true}, {[]row{own}, false}, {[]row{own, foreign, foreign}, true}, {[]row{own, {foreign.target, "restored"}}, false}} {
		rest, exact := withoutWithheld(plan, test.rows, func(r row) restoreRow { return restoreRow{target: r.target, status: r.status} })
		if exact != test.want || exact && len(rest) != len(test.rows)-1 {
			t.Errorf("rows %v: %v, %v", test.rows, rest, exact)
		}
	}
	if plan.CompareRestored() == nil {
		t.Error("a restore that wrote the withheld file was accepted")
	}
	if failure := plan.MaterializeOptionalAbsent(); failure != nil {
		t.Fatal(failure)
	}
	if _, err := os.Stat(plan.Withheld[0].Resolved); !os.IsNotExist(err) {
		t.Errorf("the withheld file is there: %v", err)
	}
}

func TestFixtureMutationRefusesLinkedMember(t *testing.T) {
	plan := fixtureScenarioRuntime(t).Plan
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	external := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(external, []byte("outside-sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(plan.Targets[1].Resolved, "linked.txt")
	if err := os.Symlink(external, link); err != nil {
		t.Skipf("host cannot create a test link: %v", err)
	}
	if failure := plan.Mutate(); failure == nil || failure.Code != CodeIsolationFailure {
		t.Fatalf("failure = %+v", failure)
	}
	data, err := os.ReadFile(external)
	if err != nil || string(data) != "outside-sentinel" {
		t.Fatalf("external link target changed: %q err=%v", data, err)
	}
}

func TestFixtureComparisonRejectsPayloadLinkSwap(t *testing.T) {
	plan := fixtureScenarioRuntime(t).Plan
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	target := plan.Targets[0]
	external := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(external, []byte(target.Captured), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target.PayloadPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, target.PayloadPath); err != nil {
		t.Skipf("host cannot create a test link: %v", err)
	}
	if failure := plan.CompareCaptured(); failure == nil || failure.Code != CodeIsolationFailure {
		t.Fatalf("failure = %+v", failure)
	}
}

func TestFixtureCleanupDoesNotUseRecursiveRemoveAll(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate fixture test")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "fixture.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "os.RemoveAll(") {
		t.Fatal("fixture cleanup must use guarded postorder non-recursive removal")
	}
}

func TestFixtureCleanupRejectsFileToDirectorySwapBeforeRemoval(t *testing.T) {
	plan := fixtureScenarioRuntime(t).Plan
	if failure := plan.MaterializeCaptured(); failure != nil {
		t.Fatal(failure)
	}
	target := &plan.Targets[0]
	entries, err := fixtureTreePostorder(target.Resolved)
	if err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(filepath.Dir(target.Resolved), "later-sibling.txt")
	if err := os.WriteFile(sibling, []byte("preserve-me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target.Resolved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target.Resolved, 0o700); err != nil {
		t.Fatal(err)
	}
	if failure := plan.removeFixtureEntries(target, entries); failure == nil || failure.Code != CodeIsolationFailure {
		t.Fatalf("failure = %+v", failure)
	}
	if info, err := os.Stat(target.Resolved); err != nil || !info.IsDir() {
		t.Fatalf("swapped target was removed: info=%v err=%v", info, err)
	}
	data, err := os.ReadFile(sibling)
	if err != nil || string(data) != "preserve-me" {
		t.Fatalf("later sibling changed: %q err=%v", data, err)
	}
}

func fixtureValidationContext(t *testing.T, moduleID, scenarioID string) *validationmode.Context {
	t.Helper()
	root, err := os.MkdirTemp(os.TempDir(), "endstate-validation-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	nonce := strings.TrimPrefix(filepath.Base(root), "endstate-validation-")
	descriptor := validationmode.Descriptor{
		SchemaVersion: 1, ScenarioID: scenarioID, Nonce: nonce, ModuleID: moduleID,
		Inventory: validationmode.Inventory{AppID: "vendor-fixture", Driver: "winget", Ref: "Vendor.Fixture", DisplayName: "Fixture", InitialState: "present"},
	}
	data, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".endstate"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".endstate", "validation-mode.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(validationmode.TestModeEnvironment, "1")
	t.Setenv(validationmode.RootEnvironment, root)
	context, err := validationmode.LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	restore, err := context.Activate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restore() })
	return context
}

const directoryFixtureModuleJSON = `{
  "id":"apps.fixture","displayName":"Fixture","sensitivity":"none",
  "matches":{"winget":["Vendor.Fixture"]},
  "verify":[{"type":"file-exists","path":"%APPDATA%\\Fixture\\settings.json"}],
  "restore":[
    {"type":"copy","source":"./payload/apps/fixture/settings.json","target":"%APPDATA%\\Fixture\\settings.json","backup":true,"optional":true},
    {"type":"copy","source":"./payload/apps/fixture/profiles","target":"%APPDATA%\\Fixture\\profiles","backup":true,"exclude":["**\\Cache\\**"]}
  ],
  "capture":{"files":[
    {"source":"%APPDATA%\\Fixture\\settings.json","dest":"apps/fixture/settings.json","optional":true},
    {"source":"%APPDATA%\\Fixture\\profiles","dest":"apps/fixture/profiles"}
  ],"excludeGlobs":["**\\Cache\\**"]}
}`

const splitExcludeFixtureModuleJSON = `{
  "id":"apps.fixture","displayName":"Fixture","sensitivity":"none",
  "matches":{"winget":["Vendor.Fixture"]},
  "verify":[{"type":"file-exists","path":"%APPDATA%\\Fixture\\settings.json"}],
  "restore":[
    {"type":"copy","source":"./payload/apps/fixture/settings.json","target":"%APPDATA%\\Fixture\\settings.json","backup":true,"optional":true},
    {"type":"copy","source":"./payload/apps/fixture/profiles","target":"%APPDATA%\\Fixture\\profiles","backup":true,"exclude":["**\\RestoreOnly\\**"]}
  ],
  "capture":{"files":[
    {"source":"%APPDATA%\\Fixture\\settings.json","dest":"apps/fixture/settings.json","optional":true},
    {"source":"%APPDATA%\\Fixture\\profiles","dest":"apps/fixture/profiles"}
  ],"excludeGlobs":["**\\CaptureOnly\\**"]}
}`

func fixtureTargetTopologyModuleJSON(first, second string) string {
	return fmt.Sprintf(`{
  "id":"apps.fixture","displayName":"Fixture","sensitivity":"none",
  "matches":{"winget":["Vendor.Fixture"]},
  "restore":[
    {"type":"copy","source":"./payload/apps/fixture/first","target":%q,"backup":true},
    {"type":"copy","source":"./payload/apps/fixture/second","target":%q,"backup":true}
  ],
  "capture":{"files":[
    {"source":%q,"dest":"apps/fixture/first"},
    {"source":%q,"dest":"apps/fixture/second"}
  ]}
}`, first, second, first, second)
}

// A folder with include globs takes only the files that they name, so the
// fixture must have such a name.
func TestIncludedFixtureNameTravelsFromItsFolder(t *testing.T) {
	for _, c := range []struct {
		globs []string
		want  string
	}{
		{nil, "endstate-validation-fixture.txt"},
		{[]string{"*.lua", "*.toml"}, "endstate-validation-fixture.lua"},
		{[]string{"themes/**/*.xml"}, "themes/endstate-validation-fixture.xml"},
		{[]string{"**/lib/*.py"}, "lib/endstate-validation-fixture.py"},
		{[]string{"[", "init.lua"}, "init.lua"},
	} {
		if got, ok := includedFixtureName(c.globs); !ok || got != c.want {
			t.Errorf("includedFixtureName(%q) = %q, %v, want %q", c.globs, got, ok, c.want)
		}
	}
	if got, ok := includedFixtureName([]string{"["}); ok {
		t.Errorf("a list that names nothing gave %q", got)
	}
}
