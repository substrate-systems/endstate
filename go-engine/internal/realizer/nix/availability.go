// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// availabilityExpr evaluates each requested flake attribute and returns
// { <id> = null | "<reason>"; }. Reasons form a closed set: not_found, unfree,
// broken, insecure, unavailable (meta.available is false for another reason,
// such as an unsupported platform) and eval_failed.
//
// The evaluation needs --impure for builtins.currentSystem and for getFlake
// on an indirect ref such as "nixpkgs". Impure mode lets NIXPKGS_ALLOW_UNFREE
// and friends flip meta.available, while `nix profile add` evaluates purely and
// ignores them. So unfree, broken and insecure are read from meta directly,
// never from meta.available, which keeps the answer equal to the pure switch.
const availabilityExpr = `let
  req = builtins.fromJSON "%s";
  system = builtins.currentSystem;
  split = s: builtins.filter builtins.isString (builtins.split "\\." s);
  getPath = set: path: builtins.foldl' (acc: k: if acc != null && builtins.isAttrs acc && builtins.hasAttr k acc then acc.${k} else null) set path;
  lookup = flake: path:
    let hits = builtins.filter (v: v != null) (map (root: if root == null then null else getPath root path)
      [ (flake.packages.${system} or null) (flake.legacyPackages.${system} or null) flake ]);
    in if hits == [] then null else builtins.head hits;
  reasonOf = r:
    let
      pkg = lookup (builtins.getFlake r.flake) (split r.attr);
      meta = if builtins.isAttrs pkg then (pkg.meta or {}) else {};
    in
      if pkg == null then "not_found"
      else if meta.unfree or false then "unfree"
      else if meta.broken or false then "broken"
      else if meta.insecure or false then "insecure"
      else if !(meta.available or true) then "unavailable"
      else if (builtins.tryEval (builtins.seq pkg.drvPath true)).success then null
      else "eval_failed";
  safeReason = r: let res = builtins.tryEval (reasonOf r); in if res.success then res.value else "eval_failed";
in builtins.listToAttrs (map (r: { name = r.id; value = safeReason r; }) req)`

type availabilityRequest struct {
	ID    string `json:"id"`
	Flake string `json:"flake"`
	Attr  string `json:"attr"`
}

// Unavailable implements realizer.AvailabilityChecker with one `nix eval` over
// every flake#attr installable in toAdd. Installables without an attribute
// fragment (store paths, a flake's default package) are not checked.
func (b *Backend) Unavailable(toAdd []realizer.Installable) (map[string]string, error) {
	var reqs []availabilityRequest
	for _, ins := range toAdd {
		flake, attr, ok := strings.Cut(b.ResolveInstallable(ins.Ref), "#")
		if !ok || flake == "" || attr == "" {
			continue
		}
		attr, _, _ = strings.Cut(attr, "^") // drop an output selector such as ^bin
		reqs = append(reqs, availabilityRequest{ID: ins.ID, Flake: flake, Attr: attr})
	}
	if len(reqs) == 0 {
		return map[string]string{}, nil
	}
	payload, err := json.Marshal(reqs)
	if err != nil {
		return nil, err
	}
	expr := fmt.Sprintf(availabilityExpr, nixStringEscape(string(payload)))
	stdout, stderr, exit, err := b.Run("eval", "--json", "--impure", "--expr", expr)
	if err != nil {
		return nil, err
	}
	if exit != 0 {
		return nil, fmt.Errorf("nix eval exited %d: %s", exit, strings.TrimSpace(string(stderr)))
	}
	var answers map[string]*string
	if err := json.Unmarshal(stdout, &answers); err != nil {
		return nil, fmt.Errorf("parse nix eval output: %w", err)
	}
	out := map[string]string{}
	for id, reason := range answers {
		if reason != nil {
			out[id] = *reason
		}
	}
	return out, nil
}

// nixStringEscape makes s safe inside a double-quoted Nix string.
func nixStringEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "${", `\${`).Replace(s)
}
