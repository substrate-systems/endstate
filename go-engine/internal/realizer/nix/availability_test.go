// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// The filter must cost one evaluation for the whole set and map answers back
// to package references, because an app ID can be shared; null means available.
func TestUnavailable_OneEvaluationForTheSet(t *testing.T) {
	var calls [][]string
	b := &Backend{Pin: "github:NixOS/nixpkgs/abc", Run: func(args ...string) ([]byte, []byte, int, error) {
		calls = append(calls, args)
		return []byte(`{"ripgrep":null,"vscode":"unfree","nixpkgs#nosuchpkg^bin":"not_found"}`), nil, 0, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{
		{ID: "rg", Ref: "ripgrep"},
		{ID: "code", Ref: "vscode"},
		{ID: "code", Ref: "nixpkgs#nosuchpkg^bin"},
		{ID: "store", Ref: "/nix/store/abc-foo"},
	})
	if err != nil {
		t.Fatalf("Unavailable: %v", err)
	}
	if len(calls) != 1 || calls[0][0] != "eval" {
		t.Fatalf("nix calls = %v, want exactly one eval", calls)
	}
	if len(got) != 2 || got["vscode"] != "unfree" || got["nixpkgs#nosuchpkg^bin"] != "not_found" {
		t.Errorf("unavailable = %v, want vscode=unfree and nosuchpkg=not_found", got)
	}
	expr := calls[0][len(calls[0])-1]
	start, end := strings.Index(expr, `fromJSON "`)+len(`fromJSON "`), strings.Index(expr, `";`)
	unescaped := strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\${`, "${").Replace(expr[start:end])
	var reqs []availabilityRequest
	if err := json.Unmarshal([]byte(unescaped), &reqs); err != nil {
		t.Fatalf("embedded request is not JSON after Nix unescaping: %v\n%s", err, expr[start:end])
	}
	want := []availabilityRequest{
		{Ref: "ripgrep", Flake: "github:NixOS/nixpkgs/abc", Attr: "ripgrep"},
		{Ref: "vscode", Flake: "github:NixOS/nixpkgs/abc", Attr: "vscode"},
		{Ref: "nixpkgs#nosuchpkg^bin", Flake: "nixpkgs", Attr: "nosuchpkg"},
	}
	if len(reqs) != len(want) {
		t.Fatalf("requests = %+v, want %+v (store paths are not checked)", reqs, want)
	}
	for i := range want {
		if reqs[i] != want[i] {
			t.Errorf("request %d = %+v, want %+v", i, reqs[i], want[i])
		}
	}
}

// A failing evaluation is an error, so apply realizes the set unfiltered
// instead of reporting every app as unavailable.
func TestUnavailable_EvalFailureIsAnError(t *testing.T) {
	b := &Backend{Pin: "nixpkgs", Run: func(args ...string) ([]byte, []byte, int, error) {
		return nil, []byte("error: cannot fetch"), 1, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{{ID: "rg", Ref: "ripgrep"}})
	if err == nil || got != nil {
		t.Fatalf("Unavailable = %v, %v; want an error and no answers", got, err)
	}
}
