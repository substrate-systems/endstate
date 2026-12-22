// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// availabilityExpr returns { <ref> = null | "<reason>"; } for the requested
// attributes. Reasons form a closed set: not_found, unfree, broken, insecure,
// unavailable (meta.available is false for another reason, such as an
// unsupported platform), eval_failed and unfree_scope.
//
// Its last value is the function that finds a package by its attribute path.
// Ordinary packages report their unfree license before meta.available, which
// Nixpkgs answers from its own configuration.
const availabilityExpr = `let
  req = builtins.fromJSON "%s";
  system = "%s";
  approved = %t;
  split = s: builtins.filter builtins.isString (builtins.split "\\." s);
  reasonOf = r:
    let
      pkg = packageOf (split r.attr);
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
  packageOf = %s;
in builtins.listToAttrs (map (r: { name = r.ref; value = safeReason r; }) req)`

// flakePackageExpr finds a package in the outputs of the flake in scope, in the
// places where Nix itself looks for it.
const flakePackageExpr = `path:
    let
      getPath = set: builtins.foldl' (acc: k: if acc != null && builtins.isAttrs acc && builtins.hasAttr k acc then acc.${k} else null) set path;
      hits = builtins.filter (v: v != null) (map (root: if root == null then null else getPath root)
        [ (flake.packages.${system} or null) (flake.legacyPackages.${system} or null) flake ]);
    in if hits == [] then null else builtins.head hits`

type availabilityRequest struct {
	Ref  string `json:"ref"`
	Attr string `json:"attr"`
}

// Unavailable checks original installable requests before Prepare rewrites their
// native inputs, and answers by Ref. Store paths and default flake packages have
// no attribute to check. Every evaluation is pure, as the install is.
//
// A source that cannot be evaluated costs only its own apps. Failure of the
// engine's pin, or of every source, is an error: it says nothing about the apps.
func (b *Backend) Unavailable(toAdd []realizer.Installable) (map[string]string, error) {
	bySource := map[string][]availabilityRequest{}
	sources := []string{b.Pin}
	var approved []availabilityRequest
	var approvedInput string
	out := map[string]string{}
	for _, ins := range toAdd {
		if ins.AllowUnfree {
			approval, err := b.unfreeApproval(ins.Ref)
			if err != nil {
				out[ins.Ref] = "unfree_scope"
				continue
			}
			approved = append(approved, availabilityRequest{Ref: ins.Ref, Attr: ins.Ref})
			approvedInput = approval.lockedRef()
			continue
		}
		source, attr, ok := strings.Cut(b.ResolveInstallable(ins.Ref), "#")
		if !ok || source == "" || attr == "" {
			continue
		}
		attr, _, _ = strings.Cut(attr, "^") // drop an output selector such as ^bin
		if bySource[source] == nil && source != b.Pin {
			sources = append(sources, source)
		}
		bySource[source] = append(bySource[source], availabilityRequest{Ref: ins.Ref, Attr: attr})
	}

	answered := false
	var failed []string
	var failure error
	for _, source := range sources {
		reqs := bySource[source]
		if len(reqs) == 0 {
			continue
		}
		// Nix evaluates the reference itself, so a local flake with uncommitted
		// edits reads as it does for the install.
		check := "flake: " + formatAvailabilityExpr(reqs, false, flakePackageExpr)
		if err := b.checkAvailability(out, reqs, "--no-write-lock-file", "--apply", check, "--", source+"#."); err != nil {
			if source == b.Pin {
				return nil, err
			}
			failed, failure = append(failed, source), err
			continue
		}
		answered = true
	}
	if len(approved) != 0 {
		// Only the explicit predicate can authorize these, so they never share an
		// evaluation with ordinary packages.
		packageOf := fmt.Sprintf(`attr: (%s) { inherit system attr; nixpkgs = builtins.getFlake "%s"; }`, approvedPackageExpr, nixStringEscape(approvedInput))
		if err := b.checkAvailability(out, approved, "--expr", formatAvailabilityExpr(approved, true, packageOf)); err != nil {
			return nil, err
		}
		answered = true
	}
	if failure != nil && !answered {
		return nil, failure
	}
	for _, source := range failed {
		for _, req := range bySource[source] {
			out[req.Ref] = "eval_failed"
		}
	}
	return out, nil
}

func formatAvailabilityExpr(reqs []availabilityRequest, approved bool, packageOf string) string {
	payload, _ := json.Marshal(reqs) // two strings always encode
	return fmt.Sprintf(availabilityExpr, nixStringEscape(string(payload)), nixSystem(), approved, packageOf)
}

func (b *Backend) checkAvailability(out map[string]string, reqs []availabilityRequest, target ...string) error {
	args := append([]string{"eval", "--json"}, pureEvaluationOptions...)
	stdout, stderr, exit, err := b.Run(append(args, target...)...)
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
