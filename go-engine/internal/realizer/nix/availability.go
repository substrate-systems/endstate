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
// such as an unsupported platform), eval_failed and unfree_scope.
//
// Approved requests run in a separate pure evaluation so only their explicit
// predicate can authorize unfree evaluation. Ordinary refs may be indirect and
// need impure evaluation; inspect their explicit policy metadata before checking
// availability, which may be influenced by the environment.
const availabilityExpr = `let
  req = builtins.fromJSON "%s";
  approvedPackage = (%s);
  split = s: builtins.filter builtins.isString (builtins.split "\\." s);
  getPath = set: path: builtins.foldl' (acc: k: if acc != null && builtins.isAttrs acc && builtins.hasAttr k acc then acc.${k} else null) set path;
  lookup = flake: system: path:
    let hits = builtins.filter (v: v != null) (map (root: if root == null then null else getPath root path)
      [ (flake.packages.${system} or null) (flake.legacyPackages.${system} or null) flake ]);
    in if hits == [] then null else builtins.head hits;
  reasonOf = r:
    let
      approved = r.approved or false;
      system = if approved then "%s" else builtins.currentSystem;
      flake = builtins.getFlake r.flake;
      pkg = if approved then approvedPackage { nixpkgs = flake; inherit system; attr = split r.attr; }
            else lookup flake system (split r.attr);
      meta = if builtins.isAttrs pkg then (pkg.meta or {}) else {};
    in
      if pkg == null then "not_found"
      else if !approved && (meta.unfree or false) then "unfree"
      else if meta.broken or false then "broken"
      else if meta.insecure or false then "insecure"
      else if !(meta.available or true) then "unavailable"
      else if (builtins.tryEval (builtins.seq pkg.drvPath true)).success then null
      else "eval_failed";
  safeReason = r: let res = builtins.tryEval (reasonOf r); in if res.success then res.value else "eval_failed";
in builtins.listToAttrs (map (r: { name = r.ref; value = safeReason r; }) req)`

type availabilityRequest struct {
	Ref      string `json:"ref"`
	Flake    string `json:"flake"`
	Attr     string `json:"attr"`
	Approved bool   `json:"approved,omitempty"`
}

// Unavailable checks original installable requests before Prepare rewrites their
// native inputs, and answers by Ref. Store paths and default flake packages have no attribute to check.
func (b *Backend) Unavailable(toAdd []realizer.Installable) (map[string]string, error) {
	var ordinary, approved []availabilityRequest
	out := map[string]string{}
	for _, ins := range toAdd {
		if ins.AllowUnfree {
			approval, err := b.unfreeApproval(ins.Ref)
			if err != nil {
				out[ins.Ref] = "unfree_scope"
				continue
			}
			approved = append(approved, availabilityRequest{Ref: ins.Ref, Flake: approval.lockedRef(), Attr: ins.Ref, Approved: true})
			continue
		}
		flake, attr, ok := strings.Cut(b.ResolveInstallable(ins.Ref), "#")
		if !ok || flake == "" || attr == "" {
			continue
		}
		attr, _, _ = strings.Cut(attr, "^") // drop an output selector such as ^bin
		ordinary = append(ordinary, availabilityRequest{Ref: ins.Ref, Flake: flake, Attr: attr})
	}
	if err := b.checkAvailability(out, ordinary, "--impure"); err != nil {
		return nil, err
	}
	if err := b.checkAvailability(out, approved, pureEvaluationOptions...); err != nil {
		return nil, err
	}
	return out, nil
}

func (b *Backend) checkAvailability(out map[string]string, reqs []availabilityRequest, options ...string) error {
	if len(reqs) == 0 {
		return nil
	}
	payload, err := json.Marshal(reqs)
	if err != nil {
		return err
	}
	expr := fmt.Sprintf(availabilityExpr, nixStringEscape(string(payload)), approvedPackageExpr, nixSystem())
	args := append([]string{"eval", "--json"}, options...)
	stdout, stderr, exit, err := b.Run(append(args, "--expr", expr)...)
	if err != nil {
		return err
	}
	if exit != 0 {
		return fmt.Errorf("nix eval exited %d: %s", exit, strings.TrimSpace(string(stderr)))
	}
	var answers map[string]*string
	if err := json.Unmarshal(stdout, &answers); err != nil {
		return fmt.Errorf("parse nix eval output: %w", err)
	}
	for _, req := range reqs {
		reason, exists := answers[req.Ref]
		if !exists {
			return fmt.Errorf("nix eval returned no availability answer for %q", req.Ref)
		}
		if reason != nil {
			out[req.Ref] = *reason
		}
	}
	return nil
}

// nixStringEscape makes s safe inside a double-quoted Nix string. It shares
// nixString's escaping so the two cannot drift apart.
func nixStringEscape(s string) string {
	quoted := nixString(s)
	return quoted[1 : len(quoted)-1]
}
