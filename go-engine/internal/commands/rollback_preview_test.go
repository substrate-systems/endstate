// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// seedNativeRun writes two Nix generations: an earlier run that installed jq and
// a later run that installed one more package and found jq already present.
func seedNativeRun(t *testing.T) {
	t.Helper()
	for _, g := range []*provision.Generation{
		{
			RunID: "run-1", Backend: "nix", Native: "1",
			Items:     []provision.ProvItem{{ID: "json", Ref: "nixpkgs#jq", Status: "installed"}},
			AddedRefs: []string{"nixpkgs#jq"},
		},
		{
			RunID: "run-2", Backend: "nix", Native: "2", PreviousNative: "1",
			Items: []provision.ProvItem{
				{ID: "search", Ref: "nixpkgs#ripgrep", Status: "installed"},
				{ID: "json", Ref: "nixpkgs#jq", Status: "present"},
			},
			AddedRefs: []string{"nixpkgs#ripgrep"},
		},
	} {
		if err := provision.Write(g); err != nil {
			t.Fatalf("seed generation: %v", err)
		}
	}
}

// A rollback preview names what the undo will remove. A person confirming an
// undo of a Nix package generation sees the packages and the apps that asked
// for them, and sees only what the run installed: a package that was already
// there stays out of the list.
func TestRollbackPreviewNamesThePackagesTheNativeSwitchRemoves(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags RollbackFlags
	}{
		{"the newest run by id", RollbackFlags{RunID: "run-2"}},
		{"the newest run", RollbackFlags{}},
		{"an earlier generation", RollbackFlags{To: "1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			seedNativeRun(t)
			fr := capableRealizer(setOf(2, "jq", "ripgrep"))
			flags := tc.flags
			flags.DryRun = true
			var result *RollbackResult
			withFakeRealizer(fr, func() {
				raw, env := RunRollback(flags)
				if env != nil {
					t.Fatalf("preview: %+v", env)
				}
				result = raw.(*RollbackResult)
			})
			if fr.rollbackCalls != 0 {
				t.Fatalf("the preview switched the package generation %d times", fr.rollbackCalls)
			}
			if want := []string{"nixpkgs#ripgrep"}; !reflect.DeepEqual(result.RemovedRefs, want) {
				t.Errorf("removedRefs = %v, want %v", result.RemovedRefs, want)
			}
			if want := []RollbackPackage{{ID: "search", Ref: "nixpkgs#ripgrep"}}; !reflect.DeepEqual(result.RemovedPackages, want) {
				t.Errorf("removedPackages = %+v, want %+v", result.RemovedPackages, want)
			}
		})
	}
}

// The PATH note belongs to an apply: it tells the person how to reach the
// commands the apply installed. An undo that removed them has nothing to
// advise, so its envelope carries no PATH note as a current warning.
func TestRollbackDoesNotRepeatTheApplyPathNote(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", filepath.Join(root, "bin"))
	seedNativeRun(t)

	backend := nix.New()
	backend.Profile = filepath.Join(root, "profile")
	activate := func(generation int) {
		_ = os.Remove(backend.Profile)
		if err := os.Symlink(fmt.Sprintf("profile-%d-link", generation), backend.Profile); err != nil {
			t.Fatal(err)
		}
	}
	activate(2)
	backend.Run = func(args ...string) ([]byte, []byte, int, error) {
		switch {
		case len(args) > 1 && args[0] == "profile" && args[1] == "list":
			return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
		case len(args) > 1 && args[0] == "profile" && args[1] == "rollback":
			activate(1)
			return nil, nil, 0, nil
		}
		t.Fatalf("unexpected nix call %v", args)
		return nil, nil, 1, nil
	}
	original := newRealizerFn
	newRealizerFn = func() (realizer.Realizer, error) { return backend, nil }
	t.Cleanup(func() { newRealizerFn = original })

	raw, env := RunRollback(RollbackFlags{RunID: "run-2", Confirm: true})
	if env != nil {
		t.Fatalf("rollback: %+v", env)
	}
	for _, w := range raw.(*RollbackResult).Warnings {
		if w.Code == "user_bin_not_on_path" {
			t.Errorf("the rollback envelope repeats the apply's PATH note: %+v", w)
		}
	}
}
