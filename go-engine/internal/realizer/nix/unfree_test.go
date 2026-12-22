// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

func TestAvailabilitySeparatesApprovedRequestsFromDefaultPolicy(t *testing.T) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	b := &Backend{Pin: inputs.Nixpkgs.FlakeRef, Run: func(args ...string) ([]byte, []byte, int, error) {
		calls++
		expr := args[len(args)-1]
		if slices.Contains(args, "--apply") {
			if expr != inputs.Nixpkgs.FlakeRef+"#." || strings.Contains(strings.Join(args, " "), `\"ref\":\"fixture`) {
				t.Fatalf("approved package entered the ordinary evaluation: %q", args)
			}
			return []byte(`{"ordinaryFixture":"unfree"}`), nil, 0, nil
		}
		if !slices.Contains(args, "pure-eval") || !strings.Contains(expr, "narHash=") || strings.Contains(expr, "example.test") {
			t.Fatalf("approval was evaluated outside the release scope: %q", args)
		}
		return []byte(`{"fixture":null,"fixtureWithDependency":"eval_failed"}`), nil, 0, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{
		{ID: "ordinary", Ref: "ordinaryFixture"},
		{ID: "approved", Ref: "fixture", AllowUnfree: true},
		{ID: "dependency", Ref: "fixtureWithDependency", AllowUnfree: true},
		{ID: "explicit", Ref: "https://example.test/flake#fixture", AllowUnfree: true},
	})
	want := map[string]string{"ordinaryFixture": "unfree", "fixtureWithDependency": "eval_failed", "https://example.test/flake#fixture": "unfree_scope"}
	if err != nil || calls != 2 || !reflect.DeepEqual(reasonsOf(got), want) {
		t.Fatalf("Unavailable = %v, %v; eval calls = %d", got, err, calls)
	}
}

// Approved packages keep their own policy when they are checked one by one, and
// an unreadable release input is named without its hash.
func TestAvailabilityOfApprovedPackagesWhenTheSharedCheckFails(t *testing.T) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, readable := range []bool{true, false} {
		b := &Backend{Pin: inputs.Nixpkgs.FlakeRef, Run: func(args ...string) ([]byte, []byte, int, error) {
			last := args[len(args)-1]
			switch {
			case args[0] == "store":
				return nil, nil, 0, nil
			case !strings.Contains(last, "narHash="):
				t.Fatalf("the check left the release scope: %q", args)
			case args[0] == "flake" && readable:
				return []byte("{}"), nil, 0, nil
			case args[0] == "eval" && readable && !strings.Contains(last, "stuckFixture"):
				return []byte(`{"fixture":null}`), nil, 0, nil
			}
			return nil, []byte("error: no answer"), 1, nil
		}}
		got, err := b.Unavailable([]realizer.Installable{
			{ID: "approved", Ref: "fixture", AllowUnfree: true}, {ID: "stuck", Ref: "stuckFixture", AllowUnfree: true},
		})
		want := map[string]string{"stuckFixture": "eval_failed"}
		if !readable {
			want = map[string]string{"fixture": "source_unreadable", "stuckFixture": "source_unreadable"}
		}
		if err != nil || !reflect.DeepEqual(reasonsOf(got), want) {
			t.Errorf("Unavailable with readable %t = %+v, %v; want %v", readable, got, err, want)
		}
		if !readable && got["fixture"].Source != inputs.Nixpkgs.FlakeRef {
			t.Errorf("source = %q, want %q", got["fixture"].Source, inputs.Nixpkgs.FlakeRef)
		}
	}
}

func TestUnfreeApprovalFreezesTheNativePackageWithoutChangingTheSwitch(t *testing.T) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := json.Marshal(map[string]any{
		"url": inputs.Nixpkgs.FlakeRef,
		"locked": map[string]string{
			"type": "github", "rev": inputs.Nixpkgs.Revision, "narHash": inputs.Nixpkgs.NarHash,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	generation := 0
	var switches [][]string
	b := &Backend{Profile: filepath.Join(t.TempDir(), "profile"), Pin: inputs.Nixpkgs.FlakeRef, genFn: func() int { return generation }}
	b.Run = func(args ...string) ([]byte, []byte, int, error) {
		if args[0] == "flake" {
			if !strings.Contains(args[len(args)-1], "narHash=") {
				t.Fatalf("approval omitted the shipped NAR hash: %q", args)
			}
			return metadata, nil, 0, nil
		}
		if args[0] == "eval" || (args[0] == "build" && slices.Contains(args, "--dry-run")) {
			if !slices.Contains(args, "pure-eval") || !strings.HasSuffix(args[len(args)-1], "#approved") {
				t.Fatalf("native resolution did not select the pure approved flake: %q", args)
			}
		}
		if output, ok := nativeResolutionFixture(args); ok {
			return output, nil, 0, nil
		}
		if args[0] == "profile" && args[1] == "add" {
			switches = append(switches, args)
			generation++
		}
		return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
	}
	defer b.FinalizePreparation(false)
	items, err := b.Prepare([]realizer.Installable{{ID: "example", Ref: "nested.fixture", AllowUnfree: true}})
	if err != nil {
		t.Fatal(err)
	}
	resolved := items[0].Resolution
	if resolved.Source.Strength != "immutable" || resolved.Source.URL != inputs.Nixpkgs.FlakeRef || resolved.Priority != 5 || resolved.OutputPaths["out"] != "/nix/store/package" {
		t.Fatalf("resolution lost native provenance, output, or priority: %+v", resolved)
	}
	result, err := b.Realize(items)
	if err != nil || result.Err != nil || !result.Advanced || len(switches) != 1 || !slices.Contains(switches[0], resolved.MutationRef) {
		t.Fatalf("Realize = %+v, %v; native switches = %v", result, err, switches)
	}
	encoded, err := json.Marshal(items)
	if err != nil || strings.Contains(strings.ToLower(string(encoded)), "allowunfree") {
		t.Fatalf("recorded output retained transient approval: %s, %v", encoded, err)
	}
}

func TestUnfreeApprovalRefusesUntrustedInputsBeforeNativeResolution(t *testing.T) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ pin, ref, expected string }{
		{"github:example/untrusted/branch", "example", "release Nixpkgs pin"},
		{inputs.Nixpkgs.FlakeRef, "nixpkgs#example", "bare Nixpkgs attribute"},
		{inputs.Nixpkgs.FlakeRef, "example^out", "bare Nixpkgs attribute"},
		{inputs.Nixpkgs.FlakeRef, "example", "does not match the release Nixpkgs input"},
	} {
		t.Run(test.expected+" "+test.ref, func(t *testing.T) {
			b := &Backend{Profile: filepath.Join(t.TempDir(), "profile"), Pin: test.pin, Run: func(args ...string) ([]byte, []byte, int, error) {
				if args[0] != "flake" || test.ref != "example" || test.pin != inputs.Nixpkgs.FlakeRef {
					t.Fatalf("out-of-scope package reached native resolution: %q", args)
				}
				return []byte(fmt.Sprintf(`{"url":%q,"locked":{"rev":%q,"narHash":"different hash"}}`, test.pin, inputs.Nixpkgs.Revision)), nil, 0, nil
			}}
			_, err := b.Prepare([]realizer.Installable{{ID: "outside", Ref: test.ref, AllowUnfree: true}})
			failure, ok := err.(*realizer.Error)
			if !ok || !strings.Contains(failure.Raw, test.expected) || !strings.Contains(failure.Raw, "outside") {
				t.Fatalf("Prepare = %+v; want %q", failure, test.expected)
			}
		})
	}
}
