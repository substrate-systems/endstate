// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	realizernix "github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

type runnerFunc func(context.Context, Command) ([]byte, error)

func (run runnerFunc) Run(ctx context.Context, command Command) ([]byte, error) {
	return run(ctx, command)
}

type inventoryRealizer struct {
	set realizer.Set
	err error
}

func (backend inventoryRealizer) Name() string                   { return "nix" }
func (backend inventoryRealizer) Current() (realizer.Set, error) { return backend.set, backend.err }
func (backend inventoryRealizer) Plan([]realizer.Installable) (realizer.Diff, error) {
	return realizer.Diff{}, nil
}
func (backend inventoryRealizer) Realize([]realizer.Installable) (realizer.Result, error) {
	return realizer.Result{}, nil
}

func TestRealizerInventoryAdapterPreservesLockedProfileIntent(t *testing.T) {
	adapter := RealizerInventoryAdapter{
		Realizer: inventoryRealizer{set: realizer.Set{Elements: map[string]realizer.Element{
			"ripgrep": {
				Name: "ripgrep", AttrPath: "legacyPackages.x86_64-linux.ripgrep",
				OriginalURL: "github:NixOS/nixpkgs/original#ripgrep",
				URL:         "github:NixOS/nixpkgs/locked#ripgrep",
				StorePaths:  []string{"/nix/store/00000000000000000000000000000000-ripgrep-14.1.1"},
			},
		}}},
		DefaultInput: "github:NixOS/nixpkgs/release",
	}
	inventory, err := adapter.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if adapter.ID() != "endstate-profile" || len(inventory.Resolved) != 1 {
		t.Fatalf("inventory = %+v", inventory)
	}
	intent := inventory.Resolved[0]
	if intent.ID != "ripgrep" || intent.Installable != "github:NixOS/nixpkgs/locked#ripgrep" || intent.Input != "github:NixOS/nixpkgs/locked" {
		t.Fatalf("intent = %+v", intent)
	}
	if len(intent.Evidence) != 1 || intent.Evidence[0].Version != "14.1.1" || intent.Evidence[0].Source != "endstate-profile" {
		t.Fatalf("evidence = %+v", intent.Evidence)
	}
}

func TestRealizerInventoryAdapterScopesUnavailableAndReadFailures(t *testing.T) {
	if _, err := (RealizerInventoryAdapter{}).Inventory(context.Background()); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("nil realizer error = %v, want not available", err)
	}
	want := errors.New("profile unreadable")
	_, err := (RealizerInventoryAdapter{Realizer: inventoryRealizer{err: want}}).Inventory(context.Background())
	if !errors.Is(err, want) {
		t.Fatalf("read error = %v, want wrapped %v", err, want)
	}
}

// A missing Nix executable is the machine's state, not a profile read failure.
func TestRealizerInventoryAdapterReportsMissingNixAsNotAvailable(t *testing.T) {
	missingNix := &realizernix.Backend{
		Profile: filepath.Join(t.TempDir(), "profile"),
		Run: func(...string) ([]byte, []byte, int, error) {
			return nil, nil, -1, &exec.Error{Name: "nix", Err: exec.ErrNotFound}
		},
	}
	if _, err := (RealizerInventoryAdapter{Realizer: missingNix}).Inventory(context.Background()); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("missing nix error = %v, want not available", err)
	}
	// Nix was found and reported a different classified failure.
	denied := &realizer.Error{Code: envelope.ErrPermissionDenied, Subcode: "permission", Stage: "spawn"}
	if _, err := (RealizerInventoryAdapter{Realizer: inventoryRealizer{err: denied}}).Inventory(context.Background()); err == nil || errors.Is(err, ErrNotAvailable) {
		t.Fatalf("classified read failure = %v, want a source failure", err)
	}
}

func TestProfileInstallableUsesFullAttributeWhenLockedURLHasNoFragment(t *testing.T) {
	element := realizer.Element{
		Name: "go", AttrPath: "legacyPackages.x86_64-linux.go",
		URL: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111",
	}
	got := profileInstallable(profileAttribute("go", element), element, "github:NixOS/nixpkgs/release")
	want := "github:NixOS/nixpkgs/1111111111111111111111111111111111111111#legacyPackages.x86_64-linux.go"
	if got != want {
		t.Fatalf("profile installable = %q, want %q", got, want)
	}
}

func TestRealizerInventoryDoesNotInferAnInputFromOriginalURL(t *testing.T) {
	adapter := RealizerInventoryAdapter{DefaultInput: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111", Realizer: inventoryRealizer{set: realizer.Set{Elements: map[string]realizer.Element{"app": {Name: "app", AttrPath: "legacyPackages.x86_64-linux.app", OriginalURL: "flake:nixpkgs"}}}}}
	result, err := adapter.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Resolved) != 0 || len(result.Items) != 1 || len(result.Warnings) != 1 || result.Warnings[0].Code != "input_provenance_unavailable" {
		t.Fatalf("unknown source was relabelled as a release input: %+v", result)
	}
}

// The profile that Endstate writes names its elements p0, p1 and so on. Those
// names say nothing about the package and must not reach a report.
func TestRealizerInventoryNamesAndVersionsAppsThatEndstateInstalled(t *testing.T) {
	const wrapper = "path:/nix/store/11111111111111111111111111111111-metadata"
	storePaths := []string{"/nix/store/00000000000000000000000000000000-ripgrep-14.1.1"}
	adapter := RealizerInventoryAdapter{Realizer: inventoryRealizer{set: realizer.Set{Elements: map[string]realizer.Element{
		"p0": {
			ID: "search", Name: "p0", AttrPath: "packages.x86_64-linux.p0", URL: wrapper, StorePaths: storePaths,
			Resolution: &realizer.InputResolution{
				ExpandedRef: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111#ripgrep",
				Source:      realizer.InputSource{URL: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111", Strength: "immutable"},
			},
		},
		"p1": {Name: "p1", AttrPath: "packages.x86_64-linux.p1", URL: wrapper, StorePaths: storePaths},
	}}}}
	inventory, err := adapter.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Resolved) != 1 || len(inventory.Resolved[0].Evidence) != 1 {
		t.Fatalf("inventory = %+v", inventory)
	}
	if evidence := inventory.Resolved[0].Evidence[0]; evidence.Version != "14.1.1" || evidence.DisplayName != "search" {
		t.Fatalf("evidence = %+v, want search at 14.1.1", evidence)
	}
	if len(inventory.Items) != 1 || inventory.Items[0].Ref != "p1" || inventory.Items[0].DisplayName != "ripgrep" || inventory.Items[0].Version != "14.1.1" {
		t.Fatalf("items = %+v, want p1 shown as ripgrep 14.1.1", inventory.Items)
	}
}

// Neither package profile gives out an address with a login: not as the package, not in its
// evidence, not in the warning.
func TestProfilesGiveOutNoAddressWithALogin(t *testing.T) {
	const url = "git+https://user:sample-word@example.com/owner/tool?rev=0123456789abcdef0123456789abcdef01234567"
	profile := []byte(`{"version":3,"elements":{"tool":{"active":true,"attrPath":"packages.x86_64-linux.default","originalUrl":"` + url + `","url":"` + url + `","storePaths":["/nix/store/00000000000000000000000000000000-tool-1.0"]}}}`)
	set, err := realizernix.ParseProfileList(profile)
	if err != nil {
		t.Fatal(err)
	}
	owned, err := (RealizerInventoryAdapter{Realizer: inventoryRealizer{set: set}}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	user, err := (NixUserProfileAdapter{Runner: runnerFunc(func(context.Context, Command) ([]byte, error) { return profile, nil })}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, inventory := range map[string]AdapterInventory{"owned": owned, "user": user} {
		if strings.Contains(fmt.Sprintf("%+v", inventory), "sample-word") {
			t.Errorf("%s profile: the login is in the inventory: %+v", name, inventory)
		}
		if len(inventory.Items) != 1 || len(inventory.Warnings) != 1 || inventory.Warnings[0].Code != "input_provenance_unavailable" || inventory.Warnings[0].ItemID != "tool" {
			t.Errorf("%s profile: want the package by name with a warning: %+v", name, inventory)
		}
	}
}
