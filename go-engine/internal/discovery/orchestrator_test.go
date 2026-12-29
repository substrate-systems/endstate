// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

type fakeAdapter struct {
	id     string
	result AdapterInventory
	err    error
}

func (adapter fakeAdapter) ID() string { return adapter.id }
func (adapter fakeAdapter) Inventory(context.Context) (AdapterInventory, error) {
	return adapter.result, adapter.err
}

type cancelingAdapter struct{ cancel context.CancelFunc }

func (cancelingAdapter) ID() string { return "z-canceling-source" }
func (adapter cancelingAdapter) Inventory(context.Context) (AdapterInventory, error) {
	adapter.cancel()
	return AdapterInventory{}, context.Canceled
}

func TestDiscoveryCancellationDoesNotPublishPartialInventory(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	orchestrator := Orchestrator{
		Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
		Adapters: []Adapter{
			fakeAdapter{id: "a-readable", result: AdapterInventory{Items: []InventoryItem{{Source: "debian", Ref: "ripgrep"}}}},
			cancelingAdapter{cancel: cancel},
		},
	}
	result, err := orchestrator.Discover(ctx, Request{})
	if !errors.Is(err, context.Canceled) || len(result.Resolved) != 0 {
		t.Fatalf("cancellation published partial inventory: result=%+v error=%v", result, err)
	}
}

// slowAdapter answers only when its time is over. It has read a part by then, as an adapter
// that ignores one failed command of several.
type slowAdapter struct{ id string }

func (adapter slowAdapter) ID() string { return adapter.id }
func (adapter slowAdapter) Inventory(ctx context.Context) (AdapterInventory, error) {
	<-ctx.Done()
	return AdapterInventory{Items: []InventoryItem{{Source: "debian", Ref: "part", Explicit: true}}}, nil
}

// One package manager that does not answer must cost neither the others nor the whole run.
func TestDiscovery_ASourceThatDoesNotAnswerInTimeFailsAlone(t *testing.T) {
	native := InventoryItem{Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", Version: "14.1", Explicit: true}
	orchestrator := Orchestrator{
		Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
		Adapters: []Adapter{slowAdapter{"a-slow"}, fakeAdapter{id: "b-native", result: AdapterInventory{Items: []InventoryItem{native}}}, slowAdapter{"c-slow"}},
	}
	result, err := orchestrator.Discover(context.Background(), Request{SourceTimeout: 10 * time.Millisecond})
	if err != nil || len(result.Resolved) != 1 || len(result.Unresolved) != 0 {
		t.Fatalf("resolved = %+v, unresolved = %+v, error = %v; want only the app of the source that answered", result.Resolved, result.Unresolved, err)
	}
	for i, want := range []string{"failed timed_out", "succeeded", "failed timed_out"} {
		got := string(result.Sources[i].State)
		if diagnostic := result.Sources[i].Diagnostic; diagnostic != nil {
			got += " " + diagnostic.Code
		}
		if got != want {
			t.Errorf("source %s = %s, want %s", result.Sources[i].ID, got, want)
		}
	}
}

func testPackageCatalog(t *testing.T) *packagecatalog.Catalog {
	t.Helper()
	dir := t.TempDir()
	data := `{"schemaVersion":1,"id":"ripgrep","displayName":"ripgrep","nix":{"attribute":"ripgrep"},"aliases":{"debian":["ripgrep"],"desktop":["ripgrep.desktop"]},"configModule":"apps.ripgrep"}`
	if err := os.WriteFile(filepath.Join(dir, "ripgrep.jsonc"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := packagecatalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestOrchestratorScopesFailuresAndReconcilesDeterministically(t *testing.T) {
	items := []InventoryItem{
		{Source: "debian", Kind: EvidencePackage, Ref: "unmapped", DisplayName: "Unmapped", Explicit: true, UserFacing: true},
		{Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1", Explicit: true},
		{Source: "desktop", Kind: EvidenceDesktop, Ref: "ripgrep.desktop", DisplayName: "ripgrep", UserFacing: true},
	}
	makeOrchestrator := func(items []InventoryItem) Orchestrator {
		return Orchestrator{
			Adapters: []Adapter{
				fakeAdapter{id: "z-failed", err: errors.New("malformed inventory")},
				fakeAdapter{id: "a-unavailable", err: ErrNotAvailable},
				fakeAdapter{id: "m-native", result: AdapterInventory{Items: items, Ignored: 7}},
			},
			Catalog:      testPackageCatalog(t),
			NixpkgsInput: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111",
		}
	}

	first, err := makeOrchestrator(items).Discover(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Sources) != 3 || first.Sources[0].ID != "a-unavailable" || first.Sources[2].ID != "z-failed" {
		t.Fatalf("source statuses are not deterministic: %+v", first.Sources)
	}
	if len(first.Resolved) != 1 || first.Resolved[0].ID != "ripgrep" || len(first.Resolved[0].Evidence) != 2 {
		t.Fatalf("resolved intents = %+v", first.Resolved)
	}
	if first.Resolved[0].Installable != "github:NixOS/nixpkgs/1111111111111111111111111111111111111111#ripgrep" {
		t.Fatalf("installable = %q", first.Resolved[0].Installable)
	}
	if len(first.Unresolved) != 1 || first.Unresolved[0].Reason != "mapping_missing" {
		t.Fatalf("unresolved = %+v", first.Unresolved)
	}
	if first.Counts != (Counts{Discovered: 2, Resolved: 1, Selected: 1, Unresolved: 1, Ignored: 7}) {
		t.Fatalf("counts = %+v", first.Counts)
	}
	if len(first.Settings) != 0 {
		t.Fatalf("a package-to-module association was presented as detected live settings: %+v", first.Settings)
	}
	if len(first.Warnings) != 1 || first.Warnings[0].Source != "z-failed" {
		t.Fatalf("warnings = %+v", first.Warnings)
	}

	reversed := append([]InventoryItem(nil), items...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	second, err := makeOrchestrator(reversed).Discover(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(first)
	two, _ := json.Marshal(second)
	if string(one) != string(two) {
		t.Fatalf("input ordering changed result:\n%s\n%s", one, two)
	}
}

func TestLinuxDiscoveryCountsReconcile(t *testing.T) {
	for _, selection := range []struct {
		name         string
		only         []string
		selected     int
		plans        int
		skipSettings bool
	}{
		{name: "all", selected: 3, plans: 4},
		{name: "module", only: []string{"apps.ripgrep"}, selected: 1, plans: 1},
		{name: "settings only", only: []string{"standalone"}, selected: 1, plans: 1},
		{name: "equal package and settings ids", only: []string{"ripgrep"}, selected: 2, plans: 3},
		{name: "sanitize packages", selected: 1, skipSettings: true},
		{name: "sanitize settings only", only: []string{"standalone"}, skipSettings: true},
	} {
		t.Run(selection.name, func(t *testing.T) {
			candidates := []SettingsCandidate{
				{ID: "apps.ripgrep", ModuleID: "apps.ripgrep", PackageID: "ripgrep", Actions: []SettingsAction{SettingsCapture}},
				{ID: "alternate", PackageID: "ripgrep", Actions: []SettingsAction{SettingsCapture}},
				{ID: "standalone", Actions: []SettingsAction{SettingsCapture}},
				{ID: "ripgrep", Actions: []SettingsAction{SettingsCapture}},
				{ID: "review-only"},
			}
			plans := make([]SettingsFilePlan, 0, 4)
			for _, candidate := range candidates[:4] {
				plans = append(plans, SettingsFilePlan{CandidateID: candidate.ID, Target: "${home}/" + candidate.ID, Source: filepath.Join(t.TempDir(), "config")})
			}
			result, err := (Orchestrator{
				Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
				Adapters: []Adapter{
					fakeAdapter{id: "packages", result: AdapterInventory{Ignored: 7, Items: []InventoryItem{
						{Source: "debian", Ref: "ripgrep", Explicit: true},
						{Source: "desktop", Ref: "ripgrep.desktop", UserFacing: true},
						{Source: "debian", Ref: "unmapped", Explicit: true},
						{Source: "debian", Ref: "unmapped", Explicit: true},
					}}},
					fakeAdapter{id: "settings", result: AdapterInventory{Settings: candidates, SettingsFiles: plans}},
				},
			}).Discover(context.Background(), Request{Only: selection.only, SkipSettingsCapture: selection.skipSettings})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Resolved) != 1 || len(result.Settings) != 5 || len(result.Unresolved) != 1 {
				t.Fatalf("selection truncated the public inventory: %+v", result)
			}
			data, err := json.Marshal(result.Counts)
			if err != nil {
				t.Fatal(err)
			}
			var counts map[string]int
			if err := json.Unmarshal(data, &counts); err != nil {
				t.Fatal(err)
			}
			for name, want := range map[string]int{"discovered": 5, "resolved": 1, "settings": 3, "settingsOnly": 2, "unresolved": 2, "ignored": 7, "selected": selection.selected} {
				if counts[name] != want {
					t.Errorf("counts.%s = %d, want %d; counts=%s", name, counts[name], want, data)
				}
			}
			if len(result.Sources) != 2 || result.Sources[0].Discovered != 4 || result.Sources[1].Discovered != 5 {
				t.Errorf("raw source observations changed: %+v", result.Sources)
			}
			if len(result.SettingsFiles) != selection.plans {
				t.Errorf("selected private plans = %d, want %d", len(result.SettingsFiles), selection.plans)
			}
		})
	}
}

func TestOrchestratorMarksDetectedSettingsResolvedWhenPackageEvidenceExists(t *testing.T) {
	orchestrator := Orchestrator{
		Adapters: []Adapter{
			fakeAdapter{id: "home-manager", result: AdapterInventory{Settings: []SettingsCandidate{{
				ID: "apps.ripgrep", ModuleID: "apps.ripgrep", DisplayName: "ripgrep settings",
				PackageID: "ripgrep", Portability: PortabilityConfigOnly,
				Actions:  []SettingsAction{SettingsCapture, SettingsRestore},
				Evidence: []Evidence{{Source: "home-manager", Kind: EvidenceConfig, Ref: "${xdg.config}/ripgrep/ripgreprc"}},
			}}}},
			fakeAdapter{id: "native", result: AdapterInventory{Items: []InventoryItem{{
				Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", Explicit: true,
			}}}},
		},
		Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
	}

	result, err := orchestrator.Discover(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Settings) != 1 || result.Settings[0].Portability != PortabilityResolved {
		t.Fatalf("settings = %+v, want one detected resolved settings candidate", result.Settings)
	}
}

func TestOrchestratorFailsOnlyWithoutTrustworthySelectedSource(t *testing.T) {
	orchestrator := Orchestrator{Adapters: []Adapter{
		fakeAdapter{id: "missing", err: ErrNotAvailable},
		fakeAdapter{id: "broken", err: errors.New("permission denied")},
	}}
	result, err := orchestrator.Discover(context.Background(), Request{})
	if err == nil {
		t.Fatal("Discover accepted a run with no trustworthy source")
	}
	if len(result.Sources) != 2 || result.Sources[0].State != SourceFailed || result.Sources[1].State != SourceNotAvailable || len(result.Warnings) != 1 {
		t.Fatalf("failed discovery lost source health: %+v", result)
	}
	if len(result.Resolved)+len(result.Settings)+len(result.Unresolved)+len(result.SettingsFiles) != 0 {
		t.Fatalf("failed discovery published candidates or execution plans: %+v", result)
	}

	orchestrator.Adapters = append(orchestrator.Adapters, fakeAdapter{id: "empty-but-readable", result: AdapterInventory{}})
	if _, err := orchestrator.Discover(context.Background(), Request{}); err != nil {
		t.Fatalf("a trustworthy empty source should scope the other failures: %v", err)
	}
}

func TestOrchestratorReconcilesManagedProfileWithNativeEvidence(t *testing.T) {
	orchestrator := Orchestrator{
		Adapters: []Adapter{
			fakeAdapter{id: "endstate-profile", result: AdapterInventory{Resolved: []ResolvedIntent{{
				ID: "ripgrep", DisplayName: "ripgrep", Attribute: "ripgrep",
				Input: "github:NixOS/nixpkgs/profile", Installable: "github:NixOS/nixpkgs/profile#ripgrep",
				MappingRevision: "endstate-profile-v1",
				Evidence:        []Evidence{{Source: "endstate-profile", Kind: EvidencePackage, Ref: "github:NixOS/nixpkgs/profile#ripgrep"}},
			}}}},
			fakeAdapter{id: "native", result: AdapterInventory{Items: []InventoryItem{{
				Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", Version: "14.1", Explicit: true,
			}}}},
		},
		Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
	}
	result, err := orchestrator.Discover(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Resolved) != 1 {
		t.Fatalf("resolved = %+v", result.Resolved)
	}
	intent := result.Resolved[0]
	if intent.Installable != "github:NixOS/nixpkgs/profile#ripgrep" || len(intent.Evidence) != 2 {
		t.Fatalf("reconciled intent = %+v", intent)
	}
	if result.Counts.Discovered != 1 || result.Counts.Resolved != 1 {
		t.Fatalf("counts = %+v", result.Counts)
	}
}

func TestOrchestratorPrefersEndstateProfileOverDuplicateUserProfileIntent(t *testing.T) {
	orchestrator := Orchestrator{Adapters: []Adapter{
		fakeAdapter{id: "endstate-profile", result: AdapterInventory{Resolved: []ResolvedIntent{{
			ID: "ripgrep", DisplayName: "ripgrep", Attribute: "ripgrep",
			Input: "github:NixOS/nixpkgs/endstate", Installable: "github:NixOS/nixpkgs/endstate#ripgrep",
			MappingRevision: "endstate-profile-v1",
			Evidence:        []Evidence{{Source: "endstate-profile", Kind: EvidencePackage, Ref: "github:NixOS/nixpkgs/endstate#ripgrep"}},
		}}}},
		fakeAdapter{id: "nix-user-profile", result: AdapterInventory{Resolved: []ResolvedIntent{{
			ID: "ripgrep", DisplayName: "ripgrep", Attribute: "legacyPackages.x86_64-linux.ripgrep",
			Input: "github:NixOS/nixpkgs/user", Installable: "github:NixOS/nixpkgs/user#legacyPackages.x86_64-linux.ripgrep",
			MappingRevision: "nix-user-profile-v1",
			Evidence:        []Evidence{{Source: "nix-user-profile", Kind: EvidencePackage, Ref: "github:NixOS/nixpkgs/user#legacyPackages.x86_64-linux.ripgrep"}},
		}}}},
	}}
	result, err := orchestrator.Discover(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Resolved) != 1 || result.Resolved[0].Installable != "github:NixOS/nixpkgs/endstate#ripgrep" || len(result.Resolved[0].Evidence) != 2 {
		t.Fatalf("reconciled profile intent = %+v", result.Resolved)
	}
}

// This checks the public boundary, including wrapped failures and exit code zero.
func TestDiscoveryDiagnosticsKeepOnlyTypedFacts(t *testing.T) {
	for _, test := range []struct {
		name    string
		failure error
		want    string
	}{
		{name: "command", failure: &CommandError{Path: "/private/command", ExitCode: 0}, want: `{"code":"command_failed","exitCode":0}`},
		{name: "output bound", failure: fmt.Errorf("raw wrapper: %w", &OutputLimitError{Path: "/private/command", Limit: 1024}), want: `{"code":"output_limit_exceeded","limit":1024}`},
		{name: "unknown", failure: errors.New("raw backend /private/command"), want: `{"code":"source_failed"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := (Orchestrator{Adapters: []Adapter{fakeAdapter{id: "failed", err: test.failure}}}).Discover(context.Background(), Request{})
			if err == nil || len(result.Sources) != 1 {
				t.Fatalf("missing failed source: result=%+v err=%v", result, err)
			}
			data, marshalErr := json.Marshal(result)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			var body struct {
				Sources []struct {
					Diagnostic json.RawMessage `json:"diagnostic"`
				} `json:"sources"`
			}
			if err := json.Unmarshal(data, &body); err != nil {
				t.Fatal(err)
			}
			var diagnostic, expected map[string]any
			if err := json.Unmarshal(body.Sources[0].Diagnostic, &diagnostic); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(test.want), &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(diagnostic, expected) || strings.Contains(string(data), "raw") || strings.Contains(string(data), "/private/") {
				t.Fatalf("unsafe or missing typed diagnostic: %s", data)
			}
		})
	}
}

func TestDiscoverWithAdaptersPreservesFailedSourceHealth(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	result, err := DiscoverWithAdapters(context.Background(), Request{SelectedSources: []string{"failed"}}, fakeAdapter{id: "failed", err: errors.New("unreadable")})
	if err == nil || len(result.Sources) != 1 || result.Sources[0].State != SourceFailed || len(result.Warnings) != 1 {
		t.Fatalf("discovery entry point erased source health: result=%+v err=%v", result, err)
	}
}

// callAdapter asks a function, as a source asks its program.
type callAdapter struct {
	id  string
	ask func(context.Context) AdapterInventory
}

func (adapter callAdapter) ID() string { return adapter.id }
func (adapter callAdapter) Inventory(ctx context.Context) (AdapterInventory, error) {
	return adapter.ask(ctx), ctx.Err()
}

// Sources that need each other's lock wait for each other. All others answer at the same time, and the result
// has them in its own order.
func TestTheSourcesAnswerAtTheSameTime(t *testing.T) {
	var together sync.WaitGroup // each source waits until all others were asked too
	var adapters []Adapter
	for _, id := range []string{"c-source", "a-source", "b-source"} {
		together.Add(1)
		adapters = append(adapters, callAdapter{id, func(ctx context.Context) AdapterInventory {
			together.Done()
			all := make(chan struct{})
			go func() { together.Wait(); close(all) }()
			select {
			case <-all:
			case <-ctx.Done():
			}
			return AdapterInventory{Items: []InventoryItem{{Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", Version: id, Explicit: true}}}
		}})
	}
	locks := map[string]*sync.Mutex{"nix": {}, "rpm": {}}
	for id, program := range map[string]string{"endstate-profile": "nix", "nix-user-profile": "nix", "rpm-explicit": "rpm", "zypper-explicit": "rpm"} {
		adapters = append(adapters, callAdapter{id, func(context.Context) AdapterInventory {
			if !locks[program].TryLock() {
				t.Errorf("two questions to %s at the same time", program)
				return AdapterInventory{}
			}
			defer locks[program].Unlock()
			time.Sleep(20 * time.Millisecond)
			return AdapterInventory{}
		}})
	}
	result, err := Orchestrator{Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release", Adapters: adapters}.
		Discover(context.Background(), Request{SourceTimeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	var sources, versions []string
	for _, source := range result.Sources {
		sources = append(sources, source.ID+" "+string(source.State))
	}
	for _, evidence := range result.Resolved[0].Evidence {
		versions = append(versions, evidence.Version)
	}
	if got, want := strings.Join(sources, ", "), "a-source succeeded, b-source succeeded, c-source succeeded, endstate-profile succeeded, nix-user-profile succeeded, rpm-explicit succeeded, zypper-explicit succeeded"; got != want {
		t.Errorf("sources = %s\nwant      %s", got, want)
	}
	if got := strings.Join(versions, ", "); got != "a-source, b-source, c-source" {
		t.Errorf("evidence = %s", got)
	}
}

// When a run ends, no source goes on, and one that waited for its turn is not asked any more.
func TestTheEndOfARunEndsEachSource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var asked, running atomic.Int32
	ask := func(ctx context.Context) AdapterInventory {
		running.Add(1)
		defer running.Add(-1)
		if asked.Add(1) == 2 {
			cancel()
		}
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		return AdapterInventory{}
	}
	_, err := Orchestrator{Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release", Adapters: []Adapter{
		callAdapter{"a-source", ask}, callAdapter{"endstate-profile", ask}, callAdapter{"nix-user-profile", ask},
	}}.Discover(ctx, Request{SourceTimeout: 20 * time.Second})
	if !errors.Is(err, context.Canceled) || running.Load() != 0 || asked.Load() != 2 {
		t.Errorf("error %v, %d sources still run, %d were asked", err, running.Load(), asked.Load())
	}
}
