// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"path"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// SavedFolder gives the folder that a save keeps for the files of the module id: that of its
// lane in a manifest v2, and the one with the name of the module in a manifest v1. It is ""
// when the save names no folder of its own for the module.
func SavedFolder(saved *manifest.SavedElsewhere, id string) string {
	if saved.Version != 2 {
		return "configs/" + legacyModuleDirName(id)
	}
	folder, users := "", map[string]int{}
	use := func(root string) string {
		root = strings.TrimPrefix(PortableSource(root), "./")
		users[strings.ToLower(root)]++
		return root
	}
	for _, capture := range saved.ConfigCaptures {
		use(capture.PayloadRoot)
	}
	for _, lane := range saved.LegacyConfigLanes {
		if root := use(lane.PayloadRoot); lane.ModuleID == id {
			folder = root
		}
	}
	if name, inside := strings.CutPrefix(folder, "configs/"); !inside || name == "" || name == ".." || strings.Contains(name, "/") || path.Clean(folder) != folder || users[strings.ToLower(folder)] != 1 {
		return ""
	}
	return folder
}

// SavedSource gives the place in the save of a source that a module declares, below folder, the
// one of the module.
func SavedSource(declared, folder string) string {
	return rewriteSourcePath(declared, strings.TrimPrefix(folder, "configs/"))
}

// FileOfASave says of a file of an earlier save, by its place on the system from and its size,
// whether a save of today has the file and one of crossings brings it. It is the one answer to
// this question: what a run writes, what it checks and what it names as staying all follow it.
// It asks as saveRules does, but by the text of the module: this computer is another one, so a
// folder of the old computer has no value here.
func FileOfASave(m *modules.Module, crossings []modules.Crossing, from string) func(place string, size int64) bool {
	if form := m.SavedOn(from); form != nil { // with its rules for the places there
		to := crossings
		m, crossings = form, nil
		for _, crossing := range form.Crossings(from) {
			if slices.ContainsFunc(to, func(c modules.Crossing) bool { return c.Name == crossing.Name }) {
				crossings = append(crossings, crossing)
			}
		}
	}
	rules := &saveRules{module: m}
	if m.Secrets != nil {
		for _, pattern := range filesystemSecretPatterns(m.Secrets.Files) {
			rules.secrets = append(rules.secrets, modules.TargetPlace(pattern))
		}
	}
	for _, crossing := range crossings {
		rules.places = append(rules.places, savedPlace{path: modules.TargetPlace(crossing.On(from).Target),
			source: modules.TargetPlace(crossing.File.Source), file: crossing.File, exclude: m.Capture.ExcludeGlobs})
	}
	return func(place string, size int64) bool {
		place = modules.TargetPlace(place)
		return !isOversizedInstaller(place, size) && rules.takes(place) && !slices.ContainsFunc(crossings, func(crossing modules.Crossing) bool {
			folder := modules.TargetPlace(crossing.On(from).Target)
			inside, below := rest(folder, place)
			return below && (inside != "" && excludedBelow(folder, inside, crossing.Restore.Exclude) || inside == "" && matchesExcludeGlobs(path.Base(place), crossing.Restore.Exclude))
		})
	}
}
