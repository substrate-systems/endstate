// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// Match the selected derivation's attribute bindings so a dependency cannot
// inherit approval by copying the name or metadata. The marker is metadata,
// which Nixpkgs excludes from build inputs.
const approvedPackageExpr = `{ nixpkgs, system, attr }:
  let
    allow = "endstateApprovedUnfree";
    bindings = attrs: builtins.mapAttrs (name: _: builtins.unsafeGetAttrPos name attrs)
      (builtins.removeAttrs attrs [ "finalPackage" "overrideAttrs" ]);
    pkgs = import nixpkgs {
      inherit system;
      config.allowUnfreePredicate = attrs:
        let marker = attrs.meta.${allow} or null;
        in marker != null && marker == bindings attrs;
    };
    pkg = pkgs.lib.attrByPath attr null pkgs;
  in
    if pkg == null then null
    else pkg.overrideAttrs (final: previous: {
      meta = (previous.meta or {}) // { ${allow} = bindings final; };
    })`

var pureEvaluationOptions = []string{"--option", "pure-eval", "true"}

type unfreeApproval struct {
	input releaseinputs.Input
	attr  []string
}

func (b *Backend) unfreeApproval(ref string) (unfreeApproval, error) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		return unfreeApproval{}, err
	}
	if b.Pin != inputs.Nixpkgs.FlakeRef {
		return unfreeApproval{}, fmt.Errorf("unfree approval requires the release Nixpkgs pin")
	}
	parts := strings.Split(ref, ".")
	for _, part := range parts {
		if !outputName(part) {
			return unfreeApproval{}, fmt.Errorf("unfree approval requires a bare Nixpkgs attribute")
		}
	}
	return unfreeApproval{input: inputs.Nixpkgs, attr: parts}, nil
}

func (a unfreeApproval) lockedRef() string {
	return a.input.FlakeRef + "?narHash=" + url.QueryEscape(a.input.NarHash)
}

func (a unfreeApproval) matches(lock json.RawMessage) bool {
	var source struct {
		Revision string `json:"rev"`
		NarHash  string `json:"narHash"`
	}
	return json.Unmarshal(lock, &source) == nil && source.Revision == a.input.Revision && source.NarHash == a.input.NarHash
}

func (a unfreeApproval) writeFlake(dir string) (string, error) {
	attr, err := json.Marshal(a.attr)
	if err != nil {
		return "", err
	}
	flake := fmt.Sprintf(`{
  inputs.nixpkgs.url = "%s";
  outputs = { self, nixpkgs }: {
    packages.%s.approved = (%s) {
      inherit nixpkgs;
      system = "%s";
      attr = builtins.fromJSON "%s";
    };
  };
}`, nixStringEscape(a.lockedRef()), nixSystem(), approvedPackageExpr, nixSystem(), nixStringEscape(string(attr)))
	if err := os.WriteFile(filepath.Join(dir, "flake.nix"), []byte(flake), 0600); err != nil {
		return "", err
	}
	return "path:" + filepath.ToSlash(dir) + "#approved", nil
}
