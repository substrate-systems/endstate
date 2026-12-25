// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package nix implements realizer.Realizer for Nix via `nix profile`. It uses
// `nix profile add` (the supported verb, not the deprecated `install` alias) and
// reads `nix profile list --json`, classifying failures to engine error codes
// from the process exit code + internal-json activity + whether the profile
// generation advanced. Installs go into an Endstate-managed profile so the
// engine owns the generation lineage.
package nix

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// Runner executes `nix <args...>` and returns captured stdout/stderr, the
// process exit code, and a non-nil error ONLY for spawn failures (binary
// missing/unrunnable) — an expected non-zero exit is reported via exitCode with
// a nil error. It is an injection point so tests stay hermetic.
type Runner func(args ...string) (stdout, stderr []byte, exitCode int, err error)

// ScriptRunner executes a store-path script (e.g. a home-manager generation's
// `activate`) and follows the same exit/err convention as Runner. It is a
// SEPARATE seam from Runner because `activate` is a store-path executable, not a
// `nix` subcommand, so it is invoked directly rather than through `nix`.
type ScriptRunner func(path string, args ...string) (stdout, stderr []byte, exitCode int, err error)

// Backend implements realizer.Realizer over the Nix CLI.
type Backend struct {
	prepared []realizer.Installable
	rootDirs []string
	// Script executes an activation script; nil selects the native process.
	Script ScriptRunner
	// Profile is the Endstate-managed nix profile path.
	Profile string
	// Pin is the base flakeref a bare attribute is expanded against (e.g.
	// "nixpkgs" or a rev-pinned "github:NixOS/nixpkgs/<rev>").
	Pin string
	// HomePin exposes the Home Manager input paired with the release's Nixpkgs
	// input. Generated configurations use ENDSTATE_HOME_MANAGER_PIN when set.
	HomePin string
	// Run executes nix; defaults to the real exec runner.
	Run Runner
	// runScript executes a store-path script (a home-manager generation's
	// `activate`) for RollbackHome; nil means the real exec runner. Tests inject a
	// stub so the re-activation path is exercised hermetically.
	runScript ScriptRunner
	// genFn overrides generation reading; nil means read the profile symlink.
	// Tests (in-package) set this to drive Realize's atomicity detection
	// hermetically without a real generation switch.
	genFn func() int
}

// gen returns the active generation number, via genFn when set (tests) else by
// reading the profile symlink.
func (b *Backend) gen() int {
	if b.genFn != nil {
		return b.genFn()
	}
	return b.generation()
}

// New returns a Backend with the default Endstate-managed profile, pin, and a
// real exec runner.
func New() *Backend {
	return &Backend{Profile: DefaultProfile(), Pin: defaultPin(), HomePin: defaultHomePin(), Run: defaultRunner}
}

// Name satisfies realizer.Realizer.
func (b *Backend) Name() string { return "nix" }

// DefaultProfile returns the Endstate-managed nix profile path, overridable via
// ENDSTATE_NIX_PROFILE. It follows the XDG state-dir convention rather than a
// hardcoded absolute path.
func DefaultProfile() string {
	if p := os.Getenv("ENDSTATE_NIX_PROFILE"); p != "" {
		return p
	}
	return filepath.Join(profileStateHome(), "endstate", "nix-profile")
}

// Profile locations use native host paths and ignore relative XDG roots.
func profileStateHome() string {
	if base := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(base) {
		return base
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state")
}

func defaultPin() string {
	if p := os.Getenv("ENDSTATE_NIXPKGS_PIN"); p != "" {
		return p
	}
	inputs, err := releaseinputs.Load()
	if err != nil {
		panic(fmt.Sprintf("invalid embedded Nix input manifest: %v", err))
	}
	return inputs.Nixpkgs.FlakeRef
}

// defaultHomePin selects the Home Manager input for generated configurations.
// The release owns its compatible revision-locked pair; an environment override
// remains inspectable in the generated configuration's effective resolution.
func defaultHomePin() string {
	if p := os.Getenv("ENDSTATE_HOME_MANAGER_PIN"); p != "" {
		return p
	}
	inputs, err := releaseinputs.Load()
	if err != nil {
		panic(fmt.Sprintf("invalid embedded Nix input manifest: %v", err))
	}
	return inputs.HomeManager.FlakeRef
}

// nixArgs returns the full nix argv with the experimental features the
// flake/nix-command verbs require. They are inserted BEFORE the first bare `--`
// separator so a `nix run <pin> -- <prog args>` invocation passes the flag to
// nix rather than to the downstream program (e.g. home-manager, which would
// reject it). When there is no bare `--` (the `nix profile` verbs) the flag is
// appended at the end, exactly as before.
func nixArgs(args []string) []string {
	feat := []string{"--extra-experimental-features", "nix-command flakes"}
	for i, a := range args {
		if a == "--" {
			out := make([]string, 0, len(args)+len(feat))
			out = append(out, args[:i]...)
			out = append(out, feat...)
			out = append(out, args[i:]...)
			return out
		}
	}
	return append(append([]string{}, args...), feat...)
}

// nixBin resolves the nix binary: ENDSTATE_NIX_BIN, else PATH, else the
// Determinate default install location.
func nixBin() string {
	if p := bootstrap.NixBinary(); p != "" {
		return p
	}
	return "/nix/var/nix/profiles/default/bin/nix"
}

// defaultRunner runs the real nix CLI, forcing the experimental features the
// `nix profile`/flake commands require (harmless if already enabled).
func defaultRunner(args ...string) ([]byte, []byte, int, error) {
	cmd := exec.Command(nixBin(), nixArgs(args)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr := cmd.Run()
	if runErr == nil {
		return out.Bytes(), errb.Bytes(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		// Expected non-zero exit; not a spawn failure.
		return out.Bytes(), errb.Bytes(), exitErr.ExitCode(), nil
	}
	// Spawn failure (binary missing, not executable, etc.).
	return out.Bytes(), errb.Bytes(), -1, runErr
}

// defaultScriptRunner runs a store-path script directly (e.g. a home-manager
// generation's `activate`), inheriting the engine's environment, and follows the
// same exit/err convention as defaultRunner.
func defaultScriptRunner(path string, args ...string) ([]byte, []byte, int, error) {
	cmd := exec.Command(path, args...)
	// Home Manager's native driver 0 owns its profile at writeBoundary. Preserve
	// ambient driver hooks and set only its supported backup variable per process.
	cmd.Env = append(os.Environ(), "HOME_MANAGER_BACKUP_EXT=endstate-backup")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr := cmd.Run()
	if runErr == nil {
		return out.Bytes(), errb.Bytes(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return out.Bytes(), errb.Bytes(), exitErr.ExitCode(), nil
	}
	return out.Bytes(), errb.Bytes(), -1, runErr
}

// execScript runs a store-path script via runScript when set (tests) else the
// real exec runner.
func (b *Backend) execScript(path string, args ...string) ([]byte, []byte, int, error) {
	if b.Script != nil {
		return b.Script(path, args...)
	}
	if b.runScript != nil {
		return b.runScript(path, args...)
	}
	return defaultScriptRunner(path, args...)
}

// ResolveInstallable expands a manifest ref into a concrete nix installable. A
// bare attribute ("ripgrep") is expanded against the pin ("nixpkgs#ripgrep"); a
// ref already in flakeref/installable form (containing '#' or a known scheme) is
// returned verbatim so power users can pin per-app.
func (b *Backend) ResolveInstallable(ref string) string {
	r := strings.TrimSpace(ref)
	if strings.Contains(r, "#") {
		return r
	}
	// The URI parser recognises schemes without maintaining a second Nix
	// protocol registry. Native Nix still validates the complete installable.
	if parsed, err := url.Parse(r); err == nil && parsed.Scheme != "" {
		return r
	}
	if strings.HasPrefix(r, "/") || strings.HasPrefix(r, ".") {
		return r
	}
	return b.Pin + "#" + r
}

// bareRef returns the bare attribute that names an installed package: a saved manifest
// records the pinned source, and a request without one means the same package at the
// revision that is installed. It is "" for a package of another source.
func (b *Backend) bareRef(r *realizer.InputResolution) string {
	if r == nil {
		return ""
	}
	source, attribute, _ := strings.Cut(r.ExpandedRef, "#")
	if repository := flakeRepository(source); repository == "" || repository != flakeRepository(b.Pin) {
		return ""
	}
	return attribute
}

// flakeRepository returns the GitHub repository of a flakeref without its revision, or ""
// for every other form, and for a folder or another host that the query names.
func flakeRepository(ref string) string {
	path, query, _ := strings.Cut(ref, "?")
	path, github := strings.CutPrefix(path, "github:")
	parts := strings.SplitN(path, "/", 3)
	if !github || len(parts) < 2 || strings.Contains(query, "dir=") || strings.Contains(query, "host=") {
		return ""
	}
	return strings.ToLower(parts[0] + "/" + parts[1])
}

// generation reads the active generation number from the profile symlink
// (<profile> -> <profile>-<N>-link). Returns 0 when the profile does not exist.
func (b *Backend) generation() int {
	target, err := os.Readlink(b.Profile)
	if err != nil {
		return 0
	}
	base := strings.TrimSuffix(filepath.Base(target), "-link")
	if i := strings.LastIndex(base, "-"); i >= 0 {
		if n, err := strconv.Atoi(base[i+1:]); err == nil {
			return n
		}
	}
	return 0
}

// Current reads the installed set via `nix profile list --json`.
func (b *Backend) Current() (realizer.Set, error) {
	empty := realizer.Set{Elements: map[string]realizer.Element{}, Generation: b.generation()}
	stdout, stderr, exit, err := b.Run("profile", "list", "--profile", b.Profile, "--json")
	if err != nil {
		return empty, classify(-1, parseInternalJSON(stderr), false)
	}
	if exit != 0 {
		return empty, &realizer.Error{Code: envelope.ErrRealizerUnavailable, Stage: "inventory", Subcode: "profile_read"}
	}
	set, perr := parseProfileList(stdout)
	if perr != nil || len(bytes.TrimSpace(stdout)) == 0 {
		return empty, &realizer.Error{Code: envelope.ErrRealizerUnavailable, Stage: "inventory", Subcode: "profile_json"}
	}
	set.Generation = b.generation()
	provision.BindResolutions(set, b.prepared)
	for key, element := range set.Elements {
		element.DefaultRef = b.bareRef(element.Resolution)
		set.Elements[key] = element
	}
	return set, nil
}

// Plan computes the diff between desired installables and the current set,
// without mutating state. An installable is considered present when its leaf
// attribute matches an installed element name or attrPath.
func (b *Backend) Plan(desired []realizer.Installable) (realizer.Diff, error) {
	// A read-only preview compares requested identities with local evidence.
	// Apply prepares immutable inputs before it mutates the profile.
	cur, err := b.Current()
	if err != nil {
		return realizer.Diff{}, err
	}
	var d realizer.Diff
	for _, ins := range desired {
		if installablePresent(cur, ins) {
			d.Present = append(d.Present, ins)
		} else {
			d.ToAdd = append(d.ToAdd, ins)
		}
	}
	return d, nil
}

// isPresent reports whether ref's leaf attribute matches an installed element.
func isPresent(set realizer.Set, ref string) bool {
	leaf := attrLeaf(ref)
	if leaf == "" {
		return false
	}
	if element, ok := set.Elements[leaf]; ok && element.ID == "" {
		return true
	}
	for _, e := range set.Elements {
		if e.ID == "" && (e.Name == leaf || attrLeaf(e.AttrPath) == leaf) {
			return true
		}
	}
	return false
}

// Realize adds the given installables in one `nix profile add`, an atomic
// generation switch. It receives only the to-add set. A failed add leaves the
// prior generation intact (spike-confirmed). When the failure belongs to single
// packages, Realize leaves exactly those out, lists them in Result.Failed and
// adds the rest, so a run still makes at most one generation. Otherwise
// Result.Err carries the classified engine code for the whole set.
func (b *Backend) Realize(toAdd []realizer.Installable) (realizer.Result, error) {
	res := realizer.Result{FromGeneration: -1, ToGeneration: -1}
	if len(toAdd) == 0 {
		cur, _ := b.Current()
		res.After = cur
		res.FromGeneration, res.ToGeneration = cur.Generation, cur.Generation
		return res, nil
	}

	if needsPreparation(toAdd) {
		defer func() { b.FinalizePreparation(res.Advanced) }()
		var err error
		toAdd, err = b.Prepare(toAdd)
		if err != nil {
			if rerr, ok := err.(*realizer.Error); ok {
				res.Err = rerr
				return res, nil
			}
			return res, err
		}
	}
	// Only this backend's native preflight authorizes a profile mutation. A
	// foreign DTO must be prepared first; otherwise the caller retries explicitly.
	for _, item := range toAdd {
		owned := false
		for _, prepared := range b.prepared {
			if item.ID == prepared.ID && item.Ref == prepared.Ref && item.AllowUnfree == prepared.AllowUnfree && item.Resolution == prepared.Resolution {
				owned = true
				break
			}
		}
		if !owned {
			res.Err = unresolved(fmt.Errorf("mutation has no prepared native resolution"))
			return res, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(b.Profile), 0o755); err != nil {
		res.Err = &realizer.Error{Code: envelope.ErrInternalError, Subcode: "profile-dir", Stage: "commit", Raw: err.Error()}
		return res, nil
	}

	// Each round learns a build failure or a conflict that it did not know, so
	// the loop ends. The set follows from what is known, in request order: the
	// first of two conflicting packages stays, and one stays out only while the
	// package that blocks it is in.
	known := setKnowledge{failed: map[int]realizer.ItemFailure{}, conflicts: map[[2]int]*realizer.Error{}}
	var remaining []int
	for {
		remaining, res.Failed = known.settle(toAdd)
		if len(remaining) == 0 {
			break
		}
		items := make([]realizer.Installable, len(remaining))
		for i, position := range remaining {
			items[i] = toAdd[position]
		}
		res.Err = nil
		p, err := b.add(items, &res)
		if err != nil {
			res.Err = err
			return res, nil
		}
		if res.Err == nil || res.Advanced || !b.learn(&known, toAdd, remaining, p, res.Err) {
			break
		}
	}
	if !res.Advanced {
		// Nothing was installed, so only the failures of single packages stand.
		res.Failed = known.failed
	}

	if res.Advanced {
		for _, position := range remaining {
			if err := b.observeOutputs(toAdd[position].Resolution); err != nil {
				res.Err = &realizer.Error{Code: envelope.ErrInstallFailed, Subcode: "output-provenance", Stage: "commit", Raw: err.Error()}
				break
			}
		}
	}
	cur, _ := b.Current()
	res.After = cur
	return res, nil
}

// setKnowledge is what failed adds showed about the requested packages, by
// position in the request.
type setKnowledge struct {
	// failed holds each package that fails whatever else is in the set.
	failed map[int]realizer.ItemFailure
	// conflicts holds pairs that cannot be in one profile, the earlier one first.
	conflicts map[[2]int]*realizer.Error
}

// settle returns the packages to add and why each other one stays out.
func (k setKnowledge) settle(items []realizer.Installable) ([]int, map[int]realizer.ItemFailure) {
	var in []int
	out := map[int]realizer.ItemFailure{}
next:
	for i := range items {
		if failure, bad := k.failed[i]; bad {
			out[i] = failure
			continue
		}
		for _, earlier := range in {
			if err := k.conflicts[[2]int{earlier, i}]; err != nil {
				out[i] = realizer.ItemFailure{Err: err, ConflictsWith: items[earlier].Ref}
				continue next
			}
		}
		in = append(in, i)
	}
	return in, out
}

// add runs one `nix profile add` over items and records the generation change
// and the classified failure in res. It returns an error only when an item has
// no usable prepared identity.
func (b *Backend) add(items []realizer.Installable, res *realizer.Result) (parsedLog, *realizer.Error) {
	args := []string{"profile", "add", "--profile", b.Profile}
	for _, ins := range items {
		mutation, err := mutationRef(ins)
		if err != nil {
			return parsedLog{}, unresolved(err)
		}
		args = append(args, mutation)
	}
	before := b.gen()
	res.FromGeneration = before
	_, stderr, exit, err := b.Run(append(args, "--log-format", "internal-json")...)
	p := parseInternalJSON(stderr)
	if err != nil { // spawn failure
		res.Err = classify(-1, p, false)
		return p, nil
	}
	after := b.gen()
	res.ToGeneration = after
	res.Advanced = after > before
	if exit != 0 || !res.Advanced {
		res.Err = classify(exit, p, res.Advanced)
	}
	return p, nil
}

func mutationRef(ins realizer.Installable) (string, error) {
	r := ins.Resolution
	source := strings.TrimPrefix(r.WrapperURL, "path:")
	if !storePath(source) || !strings.HasPrefix(r.AttrPath, "packages."+nixSystem()+".p") || len(r.Outputs) == 0 {
		return "", fmt.Errorf("invalid prepared native identity")
	}
	_, attr, _ := strings.Cut(r.AttrPath, "packages."+nixSystem()+".")
	mutation := r.WrapperURL + "#" + attr + "^" + strings.Join(r.Outputs, ",")
	if mutation != r.MutationRef {
		return "", fmt.Errorf("prepared mutation reference changed")
	}
	return mutation, nil
}

// learn records which packages of set caused a failed add, and reports whether it
// found any. Only a failure that belongs to a package is searched: a daemon,
// permission, network or store failure would meet every package, so nothing is
// blamed and the set fails.
func (b *Backend) learn(known *setKnowledge, items []realizer.Installable, set []int, p parsedLog, failure *realizer.Error) bool {
	if failure.Subcode == "collision" { // needs no connection
		installed, _ := b.Current()
		return known.learnConflict(items, set, p, failure, installed)
	}
	if p.offline() && failure.Code == envelope.ErrInstallFailed && failure.Subcode != "store" {
		failure.Subcode = "network"
		return false
	}
	switch failure.Subcode {
	case "build", "eval", "":
	default:
		return false
	}
	if failure.Code != envelope.ErrInstallFailed {
		return false
	}
	failed := map[int]realizer.ItemFailure{}
	for _, position := range set {
		mutation, err := mutationRef(items[position])
		if err != nil {
			return false
		}
		_, stderr, exit, err := b.Run("build", "--no-link", mutation, "--log-format", "internal-json")
		if err != nil {
			return false
		}
		if exit == 0 {
			continue
		}
		log := parseInternalJSON(stderr)
		own := classify(exit, log, false)
		if own.Code != envelope.ErrInstallFailed || own.Subcode == "network" || own.Subcode == "store" || log.offline() {
			return false // the backend failed during the search, which proves nothing
		}
		switch {
		case log.warned("network"):
			own.Subcode = "network" // the connection can be the cause of this one
		case own.Subcode == "":
			own.Subcode = "build"
		}
		failed[position] = realizer.ItemFailure{Err: own}
	}
	for position, own := range failed {
		known.failed[position] = own
	}
	return len(failed) > 0
}

// conflictPaths captures the two files that Nix names in a file conflict. Nix has the second text
// when neither file is in a package that somebody asked for.
var conflictPaths = regexp.MustCompile(`(?s)(?:already provides the following file:\s*"?(/[^\n"]+).*?from the new package:\s*"?(/[^\n"]+)|conflict for the following files:\s*"?(/[^\n"]+)"?\s*"?(/[^\n"]+))`)

// learnConflict records the package to leave out of a file conflict. Nix orders
// the two by profile element name, so its "new" package can be the one that is
// already installed. The installed one stays; of two requested packages the
// later one is left out.
func (k *setKnowledge) learnConflict(items []realizer.Installable, set []int, p parsedLog, failure *realizer.Error, installed realizer.Set) bool {
	found := conflictPaths.FindStringSubmatch(strings.Join(p.errorMsgs, "\n"))
	if found == nil {
		return false
	}
	files := [2]string{found[1] + found[3], found[2] + found[4]}
	outputs := func(position int) []string {
		return slices.Collect(maps.Values(items[position].Resolution.OutputPaths))
	}
	owner := func(file string) int {
		for _, position := range set {
			if slices.Contains(outputs(position), storeRoot(file)) {
				return position
			}
		}
		return -1
	}
	later, earlier, earlierPath := owner(files[0]), owner(files[1]), storeRoot(files[1])
	if later < earlier {
		later, earlier, earlierPath = earlier, later, storeRoot(files[0])
	}
	if later == earlier {
		// Nix follows a link to a folder, and it knows only the packages that somebody asked for. So
		// it can name one package twice, or none. Those that have the file are the two.
		var with []int
		for _, position := range set {
			if position != later && hasFile(outputs(position), files) {
				with = append(with, position)
			}
		}
		there := slices.ContainsFunc(slices.Collect(maps.Values(installed.Elements)), func(element realizer.Element) bool {
			return hasFile(element.StorePaths, files)
		})
		switch {
		case there && later >= 0:
			earlier = -1
		case there && len(with) > 0:
			later = with[0]
		case later >= 0 && len(with) > 0:
			later, earlier = max(later, with[0]), min(later, with[0])
		case len(with) > 1:
			later, earlier = with[1], with[0]
		default:
			return false
		}
	}
	if earlier >= 0 {
		k.conflicts[[2]int{earlier, later}] = failure
		return true
	}
	for _, element := range installed.Elements {
		if hasFile(element.StorePaths, files) { // the shortest name is the one without an output
			earlierPath = slices.MinFunc(element.StorePaths, func(a, b string) int { return len(a) - len(b) })
		}
	}
	_, name, _ := strings.Cut(path.Base(earlierPath), "-")
	k.failed[later] = realizer.ItemFailure{Err: failure, ConflictsWithInstalled: name}
	return true
}

// conflictStore is the store in the messages of Nix. A test has its own.
var conflictStore = StoreRoot

// storeRoot is the store path that has the file.
func storeRoot(file string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(file, conflictStore+"/"), "/")
	return conflictStore + "/" + name
}

// hasFile reports whether a package with these store paths puts one of the files into a profile.
func hasFile(storePaths []string, files [2]string) bool {
	return slices.ContainsFunc(ProfilePaths(storePaths), func(path string) bool {
		return slices.ContainsFunc(files[:], func(file string) bool {
			root := storeRoot(file)
			_, err := os.Lstat(filepath.Join(path, strings.TrimPrefix(file, root)))
			return path == root || err == nil
		})
	})
}

// ProfilePaths are the store paths that a package puts into a profile: its own and those of the
// packages that it brings with it.
func ProfilePaths(storePaths []string) []string {
	paths := slices.Clone(storePaths)
	for i := 0; i < len(paths); i++ {
		more, _ := os.ReadFile(filepath.Join(paths[i], "nix-support", "propagated-user-env-packages"))
		for _, path := range strings.Fields(string(more)) {
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	return paths
}

func needsPreparation(items []realizer.Installable) bool {
	for _, item := range items {
		if item.Resolution == nil {
			return true
		}
	}
	return false
}

func installablePresent(set realizer.Set, ins realizer.Installable) bool {
	for _, element := range set.Elements {
		if realizer.Matches(element, ins) {
			return true
		}
	}
	return isPresent(set, ins.Ref)
}
