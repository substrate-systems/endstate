// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// Tests replace the store root with a fake built activation and lower the bound.
var (
	homeStoreRoot  = nix.StoreRoot
	homeEntryLimit = nix.MaxHomeEntries
)

// builtHomeLeaves is the exact leaf inventory of one built activation package.
type builtHomeLeaves struct {
	home string
	dirs []nix.HomeFilesDir
}

type builtHomeLeavesRead struct {
	leaves *builtHomeLeaves
	err    error
}

// readBuiltHomeLeaves lists what activation links below the home directory it
// inherits. Home Manager links `$HOME/<path>` and refuses to run when `$HOME`
// differs from `home.homeDirectory`, so the inherited home is the placement root
// even for an activation-only flake that exposes no parent configuration.
func readBuiltHomeLeaves(resolution *realizer.InputResolution) (*builtHomeLeaves, error) {
	if resolution == nil || len(resolution.Outputs) != 1 {
		return nil, fmt.Errorf("generated Home Manager activation has no single built output")
	}
	return readHomeLeaves(resolution.OutputPaths[resolution.Outputs[0]])
}

func readHomeLeaves(output string) (*builtHomeLeaves, error) {
	if output == "" {
		return nil, fmt.Errorf("no built Home Manager activation is recorded")
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the home directory that activation inherits is unavailable")
	}
	dirs, err := nix.ReadHomeFiles(output, homeStoreRoot, homeEntryLimit)
	if err != nil {
		return nil, err
	}
	return &builtHomeLeaves{home: filepath.Clean(home), dirs: dirs}, nil
}

// builtLeaves reads each built activation once: the captured placement check and
// the unified collision check then share one walk.
func (home *preparedHomeManager) builtLeaves(resolution *realizer.InputResolution) (*builtHomeLeaves, error) {
	if read, ok := home.leafReads[resolution]; ok {
		return read.leaves, read.err
	}
	leaves, err := readBuiltHomeLeaves(resolution)
	if err != nil && home.leafError == nil {
		home.leafError = err
	}
	if home.leafReads == nil {
		home.leafReads = map[*realizer.InputResolution]builtHomeLeavesRead{}
	}
	home.leafReads[resolution] = builtHomeLeavesRead{leaves: leaves, err: err}
	return leaves, err
}

// blockDiagnostic names why a built tree could not be read; it is empty when no
// read failed.
func (home *preparedHomeManager) blockDiagnostic() string {
	if home == nil || home.leafError == nil {
		return ""
	}
	return home.leafError.Error()
}

// builtLeafClaims returns the file claims of the activation that this apply would
// run. It reads nothing when no activation was prepared.
func (home *preparedHomeManager) builtLeafClaims() ([]string, error) {
	if home.resolution == nil {
		return nil, nil
	}
	leaves, err := home.builtLeaves(home.resolution)
	if err != nil {
		return nil, err
	}
	return leaves.claims(), nil
}

// claims maps every leaf to file claims, one set per lexical or aliased identity
// of its directory. The aliases of each tree directory resolve once, from the
// identities of its parent. Resolving every directory's full ancestor chain with
// restore.FilesystemTargetIdentities instead rescanned the same ancestors for each
// directory, which grows with depth times directory count on large trees.
func (leaves *builtHomeLeaves) claims() []string {
	identities := map[string][]string{"": homeDirectoryIdentities(leaves.home)}
	var directory func(dir string) []string
	directory = func(dir string) []string {
		if known, ok := identities[dir]; ok {
			return known
		}
		parent, name := path.Split(dir)
		var own []string
		for _, identity := range directory(strings.TrimSuffix(parent, "/")) {
			own = append(own, identity+"/"+name)
		}
		live := filepath.Join(leaves.home, filepath.FromSlash(dir))
		// A live link in the directory's own place adds the identity of its referent.
		if resolved, err := filepath.EvalSymlinks(live); err == nil && !slices.Contains(own, filepath.ToSlash(resolved)) {
			if identity, err := restore.FilesystemTargetIdentity(resolved); err == nil && !slices.Contains(own, filepath.ToSlash(identity)) {
				own = append(own, filepath.ToSlash(identity))
			}
		}
		identities[dir] = own
		return own
	}
	var claims []string
	for _, dir := range leaves.dirs {
		for _, identity := range directory(dir.Dir) {
			for _, name := range dir.Names {
				claims = append(claims, "file\x00"+identity+"/"+name)
			}
		}
	}
	return claims
}

// homeDirectoryIdentities returns the lexical identity of a directory with every
// alias through its live ancestors, and through the directory itself. Slash
// separated, without a trailing slash.
func homeDirectoryIdentities(directory string) []string {
	identities, err := restore.FilesystemTargetIdentities(directory)
	if err != nil {
		// The declared placement is still a known lexical claim.
		identities = []string{directory}
	} else if resolved, err := filepath.EvalSymlinks(directory); err == nil {
		if identity, err := restore.FilesystemTargetIdentity(resolved); err == nil && !slices.Contains(identities, identity) {
			identities = append(identities, identity)
		}
	}
	for index, identity := range identities {
		identities[index] = strings.TrimSuffix(filepath.ToSlash(identity), "/")
	}
	return identities
}

// missingTargets returns the placements that are not leaves of this activation.
func (leaves *builtHomeLeaves) missingTargets(targets []string) []string {
	wanted := make(map[string]string, len(targets))
	var missing []string
	for _, target := range targets {
		relative, err := nix.HomeRelativeTarget(target)
		if err != nil {
			missing = append(missing, target)
			continue
		}
		wanted[relative] = target
	}
	for _, dir := range leaves.dirs {
		for _, name := range dir.Names {
			delete(wanted, path.Join(dir.Dir, name))
		}
	}
	for _, target := range wanted {
		missing = append(missing, target)
	}
	return missing
}

// keepActiveFiles blocks an activation that would remove files of the active
// configuration: Home Manager removes the files that the new activation does not hold.
// A preview compares the evaluated targets. When they are not all known, it does not
// block, and the warning about the incomplete check stands.
func (home *preparedHomeManager) keepActiveFiles(r realizer.Realizer, prepared *realizer.HomePreparation, flags ApplyFlags) configRestoreBlock {
	unknown := func(err error) configRestoreBlock {
		home.leafError = fmt.Errorf("the files of the active Home Manager configuration could not be listed: %w", err)
		return configRestoreBlock{reason: planner.ReasonTargetDetectionFailed}
	}
	active, err := r.(realizer.HomeObserver).ObserveHome()
	if err != nil {
		return unknown(err)
	}
	if !active.Present || flags.DryRun && (prepared.FlatTargets == nil || prepared.RecursiveDeclarations) {
		return configRestoreBlock{}
	}
	files, err := readHomeLeaves(active.ActivationOutput)
	if err != nil {
		return unknown(err)
	}
	held := map[string]bool{}
	if flags.DryRun {
		for _, target := range prepared.FlatTargets {
			if relative, err := nix.HomeRelativeTarget(target); err == nil {
				held[relative] = true
			}
		}
	} else {
		built, err := home.builtLeaves(prepared.Resolution)
		if err != nil {
			return configRestoreBlock{reason: planner.ReasonTargetDetectionFailed}
		}
		for _, file := range built.paths() {
			held[file] = true
		}
	}
	removed := slices.DeleteFunc(files.paths(), func(file string) bool { return held[file] })
	if len(removed) == 0 {
		return configRestoreBlock{}
	}
	slices.Sort(removed)
	named := removed[:min(len(removed), 3)]
	cause := "Activating only the selected settings would remove files of the active Home Manager configuration: ~/" + strings.Join(named, ", ~/")
	if more := len(removed) - len(named); more > 0 {
		cause += fmt.Sprintf(" and %d more", more)
	}
	remedy := "Name in the filter every module that placed these files. If they come from your own Home Manager configuration, leave the selected settings out of the filter."
	if flags.Only != "" {
		remedy = "Name every app or module that placed these files in --only, and its module in --restore-filter when you give one. If they come from your own Home Manager configuration, leave the selected settings out."
	}
	if flags.homeLeftOut {
		remedy += " If the Home Manager configuration of this setup placed them, add " + manifestEntriesWord + " to --restore-filter."
	}
	return configRestoreBlock{reason: planner.ReasonHomeFilesWouldBeRemoved, cause: cause + ".", remedy: remedy}
}

// paths lists the leaves as slash paths below the home directory.
func (leaves *builtHomeLeaves) paths() []string {
	var paths []string
	for _, dir := range leaves.dirs {
		for _, name := range dir.Names {
			paths = append(paths, path.Join(dir.Dir, name))
		}
	}
	return paths
}

// anyClaimOverlaps reports whether one claim overlaps any claim in the list.
func anyClaimOverlaps(claims []string, claim string) bool {
	for _, candidate := range claims {
		if concreteConfigRestoreClaimsOverlap(candidate, claim) {
			return true
		}
	}
	return false
}
