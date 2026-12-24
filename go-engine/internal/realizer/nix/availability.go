// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"encoding/json"
	"errors"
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
	Attr string `json:"attr"` // empty for the default package of its source
}

// packageSource is a flake with the packages that apply asks of it.
type packageSource struct {
	name     string // what an answer calls it
	ref      string // what Nix reads
	approved bool   // the packages have an explicit unfree approval
	reqs     []availabilityRequest
}

// Unavailable checks original installable requests before Prepare rewrites their
// native inputs, and answers by Ref. A store path has nothing to check. Every
// evaluation is pure, as the install is.
//
// A source that cannot be read, the engine's pin included, costs only its own
// apps. An error means that Nix itself does not work or gives no usable answer: it
// says nothing about the apps.
func (b *Backend) Unavailable(toAdd []realizer.Installable) (map[string]realizer.Unavailability, error) {
	pin := &packageSource{name: b.Pin, ref: b.Pin}
	approved := &packageSource{name: b.Pin, approved: true}
	sources, byRef := []*packageSource{pin}, map[string]*packageSource{b.Pin: pin}
	out := map[string]realizer.Unavailability{}
	for _, ins := range toAdd {
		if ins.AllowUnfree {
			approval, err := b.unfreeApproval(ins.Ref)
			if err != nil {
				out[ins.Ref] = realizer.Unavailability{Reason: "unfree_scope"}
				continue
			}
			approved.ref = approval.lockedRef()
			approved.reqs = append(approved.reqs, availabilityRequest{Ref: ins.Ref, Attr: ins.Ref})
			continue
		}
		// An output selector such as ^bin belongs to neither the source nor the attribute.
		ref, attr, named := strings.Cut(b.ResolveInstallable(ins.Ref), "#")
		if named {
			attr, _, _ = strings.Cut(attr, "^")
		} else if i := strings.LastIndexByte(ref, '^'); i >= 0 {
			ref = ref[:i]
		}
		if ref == "" || !named && storePath(ref) {
			continue
		}
		source := byRef[ref]
		if source == nil {
			source = &packageSource{name: ref, ref: ref}
			sources, byRef[ref] = append(sources, source), source
		}
		source.reqs = append(source.reqs, availabilityRequest{Ref: ins.Ref, Attr: attr})
	}
	for _, source := range append(sources, approved) {
		if err := b.checkSource(out, source); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// checkSource checks the packages of one source in one evaluation. When that
// fails and the source can be read, it checks each package by itself, so one that
// cannot be evaluated costs no other. A default package is always checked by
// itself, because only Nix knows where the source keeps it.
func (b *Backend) checkSource(out map[string]realizer.Unavailability, source *packageSource) error {
	var together, alone []availabilityRequest
	for _, req := range source.reqs {
		if req.Attr == "" {
			alone = append(alone, req)
		} else {
			together = append(together, req)
		}
	}
	if len(together) != 0 {
		failure, err := b.evaluate(out, together, source.sharedCheck(together))
		if err != nil {
			return err
		}
		if failure != "" {
			alone = source.reqs
		}
	}
	if len(alone) == 0 {
		return nil
	}
	cause, err := b.whyUnreadable(source.ref)
	if err != nil {
		return err
	}
	for _, req := range alone {
		if cause != "" {
			out[req.Ref] = realizer.Unavailability{Reason: realizer.ReasonSourceUnreadable, Source: source.name, Cause: cause}
			continue
		}
		one := []availabilityRequest{req}
		// The reference of the install finds the package as the install does.
		check := []string{"--no-write-lock-file", "--apply", "package: " + formatAvailabilityExpr(one, false, "_: package"), "--", b.ResolveInstallable(req.Ref)}
		if source.approved {
			check = source.sharedCheck(one)
		}
		failure, err := b.evaluate(out, one, check)
		if err != nil {
			return err
		}
		if strings.Contains(failure, "does not provide attribute") {
			out[req.Ref] = realizer.Unavailability{Reason: "not_found"}
		} else if failure != "" {
			out[req.Ref] = realizer.Unavailability{Reason: "eval_failed"}
		}
	}
	return nil
}

// sharedCheck returns the arguments that check reqs in one evaluation.
func (s *packageSource) sharedCheck(reqs []availabilityRequest) []string {
	if s.approved {
		// Only the explicit predicate can authorize these, so they never share an
		// evaluation with ordinary packages.
		packageOf := fmt.Sprintf(`attr: (%s) { inherit system attr; nixpkgs = builtins.getFlake "%s"; }`, approvedPackageExpr, nixStringEscape(s.ref))
		return []string{"--expr", formatAvailabilityExpr(reqs, true, packageOf)}
	}
	// Nix evaluates the reference itself, so a local flake with uncommitted
	// edits reads as it does for the install.
	return []string{"--no-write-lock-file", "--apply", "flake: " + formatAvailabilityExpr(reqs, false, flakePackageExpr), "--", s.ref + "#."}
}

// whyUnreadable returns what Nix says when it cannot read the source, and nothing
// when it can. `nix flake metadata` fetches the source, reads its flake.nix and
// completes its locks, but evaluates no output. So its success proves that the
// source answers, whatever its packages do. Its failure does not tell a source
// that is out of reach from one that holds no usable flake.
//
// A store that Nix cannot open fails every command, so it is an error instead.
func (b *Backend) whyUnreadable(source string) (string, error) {
	cause, err := b.failureOf("flake", "metadata", "--json", "--no-write-lock-file", "--", source)
	if err != nil || cause == "" {
		return "", err
	}
	if failure, err := b.failureOf("store", "info"); err != nil {
		return "", err
	} else if failure != "" {
		return "", errors.New(failure)
	}
	return cause, nil
}

// failureOf runs Nix for its exit code alone.
func (b *Backend) failureOf(args ...string) (string, error) {
	_, stderr, exit, err := b.run(args...)
	return nixFailure(args[0]+" "+args[1], exit, stderr), err
}

func nixFailure(command string, exit int, stderr []byte) string {
	if exit == 0 {
		return ""
	}
	return fmt.Sprintf("nix %s exited %d: %s", command, exit, stripANSI(strings.TrimSpace(string(stderr))))
}

func formatAvailabilityExpr(reqs []availabilityRequest, approved bool, packageOf string) string {
	payload, _ := json.Marshal(reqs) // two strings always encode
	return fmt.Sprintf(availabilityExpr, nixStringEscape(string(payload)), nixSystem(), approved, packageOf)
}

// evaluate runs one check and adds its answers to out. It returns why the
// evaluation failed. Output that is no answer says nothing about a package, so it
// is an error, like a Nix that does not run.
func (b *Backend) evaluate(out map[string]realizer.Unavailability, reqs []availabilityRequest, check []string) (string, error) {
	args := append([]string{"eval", "--json"}, pureEvaluationOptions...)
	stdout, stderr, exit, err := b.run(append(args, check...)...)
	if err != nil {
		return "", err
	}
	if failure := nixFailure("eval", exit, stderr); failure != "" {
		return failure, nil
	}
	var answers map[string]*string
	if err := json.Unmarshal(stdout, &answers); err != nil {
		return "", fmt.Errorf("parse nix eval output: %w", err)
	}
	for _, req := range reqs {
		if _, exists := answers[req.Ref]; !exists {
			return "", fmt.Errorf("nix eval returned no availability answer for %q", req.Ref)
		}
		if reason := answers[req.Ref]; reason != nil {
			out[req.Ref] = realizer.Unavailability{Reason: *reason}
		}
	}
	return "", nil
}

// nixStringEscape makes s safe inside a double-quoted Nix string. It shares
// nixString's escaping so the two cannot drift apart.
func nixStringEscape(s string) string {
	quoted := nixString(s)
	return quoted[1 : len(quoted)-1]
}
