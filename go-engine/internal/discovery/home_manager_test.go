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
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestHomeManagerAdapterObservesUnboundSettingsWithoutReadingPayload(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, ".config", "ripgrep", "ripgreprc")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("--hidden\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	registry := &hmregistry.Registry{Entries: []hmregistry.Entry{{
		ID: "ripgrep", Program: "ripgrep", DisplayName: "ripgrep",
		PackageID: "ripgrep", ModuleID: "apps.ripgrep",
		Disposition: hmregistry.FileRoundTrip, Codec: "bounded-regular-file-v1",
		Targets: []hmregistry.Target{{Coordinate: "${xdg.config}/ripgrep/ripgreprc"}},
	}}}
	filesystem := &authorityObservationFS{}
	inventory, err := (HomeManagerAdapter{
		Registry: registry, FS: filesystem,
		Environment: config.PathEnvironment{
			GOOS: "linux", Home: home, Env: map[string]string{},
		},
	}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Settings) != 1 {
		t.Fatalf("settings = %+v", inventory.Settings)
	}
	candidate := inventory.Settings[0]
	if candidate.ID != "apps.ripgrep" || candidate.Portability != PortabilityConfigOnly {
		t.Fatalf("candidate = %+v", candidate)
	}
	if len(candidate.Actions) != 0 || filesystem.opens != 0 {
		t.Fatalf("unbound payload was authorized or read: actions=%v opens=%d", candidate.Actions, filesystem.opens)
	}
	if len(candidate.Evidence) != 1 || candidate.Evidence[0].Ref != "${xdg.config}/ripgrep/ripgreprc" {
		t.Fatalf("evidence = %+v", candidate.Evidence)
	}
	if len(inventory.SettingsFiles) != 0 || len(inventory.Warnings) != 1 || inventory.Warnings[0].Code != "settings_adapter_unbound" {
		t.Fatalf("unbound plans or diagnostics: %+v", inventory)
	}

}

func TestHomeManagerAdapterSkipsExcludedMissingAndLinkedTargets(t *testing.T) {
	home := t.TempDir()
	realSource := filepath.Join(home, "real.conf")
	if err := os.WriteFile(realSource, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".config", "linked", "config")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realSource, link); err != nil {
		t.Fatal(err)
	}
	registry := &hmregistry.Registry{Entries: []hmregistry.Entry{
		{ID: "excluded", Program: "excluded", DisplayName: "Excluded", Disposition: hmregistry.Excluded, Targets: []hmregistry.Target{{Coordinate: "${xdg.config}/excluded/config"}}},
		{ID: "linked", Program: "linked", DisplayName: "Linked", Disposition: hmregistry.FileRoundTrip, Codec: "bounded-regular-file-v1", Targets: []hmregistry.Target{{Coordinate: "${xdg.config}/linked/config"}}},
		{ID: "missing", Program: "missing", DisplayName: "Missing", Disposition: hmregistry.FileRoundTrip, Codec: "bounded-regular-file-v1", Targets: []hmregistry.Target{{Coordinate: "${xdg.config}/missing/config", Optional: true}}},
	}}
	inventory, err := (HomeManagerAdapter{Registry: registry, Environment: config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}}}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Settings) != 0 || len(inventory.SettingsFiles) != 0 {
		t.Fatalf("unsafe or absent settings escaped: %+v", inventory)
	}
	if inventory.Ignored != 1 {
		t.Fatalf("ignored = %d, want linked live target only", inventory.Ignored)
	}
}

func TestHomeManagerAdapterDoesNotAuthorizeGitDenylistCodec(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, ".gitconfig")
	if err := os.WriteFile(source, []byte("[user]\nname = Example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := &hmregistry.Registry{Entries: []hmregistry.Entry{{
		ID: "git", Program: "git", DisplayName: "Git", ModuleID: "apps.git",
		Disposition: hmregistry.CuratedCodec, Codec: "git-config-safe-v1",
		Targets: []hmregistry.Target{{Coordinate: "${home}/.gitconfig"}},
	}}}
	inventory, err := (HomeManagerAdapter{
		Registry:    registry,
		Environment: config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}},
	}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.SettingsFiles) != 0 || len(inventory.Settings) != 1 || len(inventory.Settings[0].Actions) != 0 {
		t.Fatalf("curated plans = %+v", inventory.SettingsFiles)
	}
}

func TestOrchestratorCarriesSelectedPrivateSettingsPlansAndUpgradesPortability(t *testing.T) {
	plan := SettingsFilePlan{CandidateID: "apps.ripgrep", AdapterID: "home-manager-live", Target: "${xdg.config}/ripgrep/ripgreprc", Source: "/private/home/.config/ripgrep/ripgreprc"}
	orchestrator := Orchestrator{
		Adapters: []Adapter{fakeAdapter{id: "live", result: AdapterInventory{
			Items: []InventoryItem{{Source: "debian", Kind: EvidencePackage, Ref: "ripgrep", Explicit: true}},
			Settings: []SettingsCandidate{{
				ID: "apps.ripgrep", ModuleID: "apps.ripgrep", DisplayName: "ripgrep settings", PackageID: "ripgrep",
				Portability: PortabilityConfigOnly, Actions: []SettingsAction{SettingsCapture, SettingsRestore},
			}},
			SettingsFiles:  []SettingsFilePlan{plan},
			UnreadSettings: []SettingsCandidate{{ID: "apps.ripgrep", ModuleID: "apps.ripgrep", PackageID: "ripgrep"}, {ID: "apps.poetry", ModuleID: "apps.poetry"}},
		}}},
		Catalog: testPackageCatalog(t), NixpkgsInput: "github:NixOS/nixpkgs/release",
	}
	result, err := orchestrator.Discover(context.Background(), Request{Only: []string{"ripgrep"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.UnreadSettings, []string{"apps.ripgrep"}) {
		t.Fatalf("unread settings of the selection = %q", result.UnreadSettings)
	}
	all, err := orchestrator.Discover(context.Background(), Request{})
	if err != nil || !reflect.DeepEqual(all.UnreadSettings, []string{"apps.ripgrep", "apps.poetry"}) {
		t.Fatalf("unread settings = %q, %v", all.UnreadSettings, err)
	}
	none, err := orchestrator.Discover(context.Background(), Request{SkipSettingsCapture: true})
	if err != nil || len(none.UnreadSettings) != 0 {
		t.Fatalf("unread settings of a save without settings = %q, %v", none.UnreadSettings, err)
	}
	if len(result.Settings) != 1 || result.Settings[0].Portability != PortabilityResolved {
		t.Fatalf("settings = %+v", result.Settings)
	}
	if !reflect.DeepEqual(result.SettingsFiles, []SettingsFilePlan{plan}) {
		t.Fatalf("private plans = %+v", result.SettingsFiles)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	encoded := strings.TrimSpace(string(data))
	if strings.Contains(encoded, "/private/home") || strings.Contains(encoded, "settingsFiles") || strings.Contains(strings.ToLower(encoded), "unread") {
		t.Fatalf("private source leaked into discovery JSON: %s", encoded)
	}
}

// A linked file is a loss only for a module that would otherwise save it.
func TestHomeManagerAdapterNamesTheModuleOfAFileThatItCannotTake(t *testing.T) {
	registry, err := hmregistry.Load(filepath.Join("..", "..", "..", "catalog", "home-manager", "registry.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", "ripgrep", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := modules.ParseAndValidateModuleJSON(raw, "module.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	putFile := func(path string) string {
		path = filepath.Join(home, path)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("--hidden\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, link := range []string{".ripgreprc", ".gitconfig"} {
		if err := os.Symlink(putFile("dotfiles/"+link), filepath.Join(home, link)); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	}
	adapter := HomeManagerAdapter{Registry: registry, Modules: map[string]*modules.Module{mod.ID: mod}, Packages: testPackageCatalog(t).Entries(), Environment: config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}}}
	for _, metadataOnly := range []bool{false, true} {
		adapter.MetadataOnly = metadataOnly
		inventory, err := adapter.Inventory(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if inventory.Ignored != 2 {
			t.Fatalf("%d links were passed over, want 2: %+v", inventory.Ignored, inventory.Warnings)
		}
		var got, want []string
		for _, unread := range inventory.UnreadSettings {
			got = append(got, unread.ModuleID)
		}
		if !metadataOnly {
			want = []string{"apps.ripgrep"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("metadata only %v: the modules with an unread file are %q, want %q", metadataOnly, got, want)
		}
	}
	adapter.MetadataOnly = false
	for name, home := range map[string]string{"no home folder": "", "a home folder that cannot be looked into": putFile("plain")} {
		if home != "" && runtime.GOOS == "windows" {
			continue // Windows says of a file in a file that it is not there
		}
		adapter.Environment.Home = home
		inventory, err := adapter.Inventory(context.Background())
		if err != nil || len(inventory.UnreadSettings) == 0 || inventory.UnreadSettings[0].ModuleID != "apps.ripgrep" {
			t.Errorf("%s: the unread settings are %+v %v, want those of apps.ripgrep", name, inventory.UnreadSettings, err)
		}
	}
}

// This filesystem observes the production content-open boundary.
type authorityObservationFS struct{ opens int }

func (f *authorityObservationFS) Lstat(path string) (os.FileInfo, error) { return os.Lstat(path) }
func (f *authorityObservationFS) Open(path string) (homeManagerFile, error) {
	f.opens++
	return os.Open(path)
}

func TestHomeManagerBoundByteCodecRetainsMetadataWithoutOpeningPayload(t *testing.T) {
	registry, err := hmregistry.Load(filepath.Join("..", "..", "..", "catalog", "home-manager", "registry.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	var entry hmregistry.Entry
	for _, candidate := range registry.Entries {
		if candidate.ID == "ripgrep" {
			entry = candidate
		}
	}
	entry.Disposition = hmregistry.FileRoundTrip
	entry.Codec = "bounded-regular-file-v1"
	entry.Probe.Targets = nil
	for _, target := range entry.Targets {
		entry.Probe.Targets = append(entry.Probe.Targets, target.Coordinate)
	}
	entry.ReviewFingerprint, err = hmregistry.ReviewFingerprint(entry)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	environment := config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}}
	variant := modules.PlatformVariant{Realization: "endstate-restore", Matches: modules.MatchCriteria{}, HomeManagerAdapter: &modules.HomeManagerAdapterBinding{ID: entry.ID, ReviewFingerprint: entry.ReviewFingerprint, ConfigSetID: "default", GenerationID: "g1"}, Capture: &modules.CaptureDef{}}
	for index, target := range entry.Targets {
		dest := fmt.Sprintf("apps/ripgrep/settings-%d", index)
		variant.Capture.Files = append(variant.Capture.Files, modules.CaptureFile{Source: target.Coordinate, Dest: dest, Optional: target.Optional})
		variant.Restore = append(variant.Restore, modules.RestoreDef{Type: "copy", Source: "./payload/" + dest, Target: target.Coordinate, Optional: target.Optional, Backup: true})
		source, err := config.ResolveEnginePath(target.Coordinate, environment)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("--hidden\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(modules.Module{ModuleSchemaVersion: 3, ID: entry.ModuleID, DisplayName: "ripgrep", Sensitivity: "low", Platforms: map[string]modules.PlatformVariant{"linux": variant}})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := modules.ParseAndValidateModuleJSON(body, "module.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	other := *mod
	other.ID = "apps.unrelated"
	otherBody, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	otherModule, err := modules.ParseAndValidateModuleJSON(otherBody, "other.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	filesystem := &authorityObservationFS{}
	inventory, err := (HomeManagerAdapter{Registry: &hmregistry.Registry{Entries: []hmregistry.Entry{entry}}, Modules: map[string]*modules.Module{mod.ID: mod, otherModule.ID: otherModule}, Packages: testPackageCatalog(t).Entries(), Environment: environment, FS: filesystem}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Settings) != 1 || len(inventory.Settings[0].Evidence) != len(entry.Targets) || len(inventory.Settings[0].Actions) != 0 || len(inventory.SettingsFiles) != 0 || filesystem.opens != 0 || len(inventory.Warnings) != 1 || inventory.Warnings[0].Code != "settings_content_policy_unavailable" {
		t.Fatalf("bound metadata granted byte-codec payload authority: inventory=%+v opens=%d", inventory, filesystem.opens)
	}
}

func TestHomeManagerExcludedTargetRemainsVisibleWithoutPayloadAuthority(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings"), []byte("excluded content"), 0600); err != nil {
		t.Fatal(err)
	}
	filesystem := &authorityObservationFS{}
	inventory, err := (HomeManagerAdapter{Registry: &hmregistry.Registry{Entries: []hmregistry.Entry{{ID: "excluded", DisplayName: "Excluded", ModuleID: "apps.excluded", Disposition: hmregistry.Excluded, Targets: []hmregistry.Target{{Coordinate: "${home}/settings"}}}}}, Environment: config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}}, FS: filesystem}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Settings) != 1 || len(inventory.Settings[0].Evidence) != 1 || len(inventory.Settings[0].Actions) != 0 || len(inventory.SettingsFiles) != 0 || filesystem.opens != 0 || len(inventory.Warnings) != 1 || inventory.Warnings[0].Code != "settings_adapter_excluded" {
		t.Fatalf("excluded candidate lost evidence or gained payload authority: inventory=%+v opens=%d", inventory, filesystem.opens)
	}
}

func TestReviewedRipgrepObservationHonorsContentAndMetadataOnly(t *testing.T) {
	registry, err := hmregistry.Load(filepath.Join("..", "..", "..", "catalog", "home-manager", "registry.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", "ripgrep", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := modules.ParseAndValidateModuleJSON(raw, "module.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, content         string
		metadataOnly          bool
		opens, actions, plans int
		unread                int
	}{
		{"portable preferences", "--hidden\n", false, 1, 4, 1, 0},
		{"unsupported complete file", "--pre=external-command\n", false, 1, 0, 0, 1},
		{"metadata only", "--hidden\n", true, 0, 4, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.WriteFile(filepath.Join(home, ".ripgreprc"), []byte(test.content), 0600); err != nil {
				t.Fatal(err)
			}
			filesystem := &authorityObservationFS{}
			inventory, err := (HomeManagerAdapter{Registry: registry, Modules: map[string]*modules.Module{mod.ID: mod}, Packages: testPackageCatalog(t).Entries(), Environment: config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{}}, FS: filesystem, MetadataOnly: test.metadataOnly}).Inventory(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(inventory.Settings) != 1 || len(inventory.Settings[0].Evidence) != 1 || len(inventory.Settings[0].Actions) != test.actions || len(inventory.SettingsFiles) != test.plans || filesystem.opens != test.opens {
				t.Fatalf("unexpected observation capability: settings=%+v plans=%+v opens=%d", inventory.Settings, inventory.SettingsFiles, filesystem.opens)
			}
			if unread := inventory.UnreadSettings; len(unread) != test.unread || test.unread > 0 && unread[0].ModuleID != mod.ID {
				t.Fatalf("the modules with an unread file are %+v", unread)
			}
			if test.plans > 0 && inventory.SettingsFiles[0].Realization != "endstate-restore" {
				t.Fatal("native settings received Home Manager placement")
			}
			if test.actions == 0 && (len(inventory.Warnings) != 1 || inventory.Warnings[0].Code != "settings_content_unsupported") {
				t.Fatalf("unsupported content was not visible: %+v", inventory.Warnings)
			}
		})
	}
}
