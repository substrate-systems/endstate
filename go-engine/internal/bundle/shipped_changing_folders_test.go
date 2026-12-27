// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// changingFolderNotSaved names the modules of apps whose settings folder has a changing
// name and that save nothing from it. The page says it, with the name of the app here.
var changingFolderNotSaved = map[string]string{
	"dxo-photolab": "DxO PhotoLab",
	"premiere-pro": "Adobe Premiere Pro",
	"thunderbird":  "Mozilla Thunderbird",
}

// A capture and a restore take each path as it is written, so a wildcard in one of them
// saved nothing without a word. A folder with a changing name goes through a detector,
// and an app without one is on the page as not saved.
func TestShippedModulesFindEachChangingFolder(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "what-a-save-holds.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, notSaved, found := strings.Cut(strings.ReplaceAll(string(page), "\r\n", "\n"), "\n## Nothing is saved\n")
	notSaved, _, ended := strings.Cut(notSaved, "\n## ")
	if !found || !ended {
		t.Fatal("the page has no part about apps of which nothing is saved")
	}
	listed := func(app string) bool {
		return regexp.MustCompile(`(?m)^> (.*, )?` + regexp.QuoteMeta(app) + `(,.*)?$`).MatchString(notSaved)
	}

	detected := 0
	for id, module := range loadShippedCatalogue(t) {
		for _, file := range everyCapturedFile(module) {
			if strings.ContainsAny(file.Source, "*?[") {
				t.Errorf("%s: a capture reads %s as a name, not as a wildcard, so it saves nothing", id, file.Source)
			}
		}
		configs := []*modules.ConfigDef{module.Config}
		restores, verifies := slices.Clone(module.Restore), slices.Clone(module.Verify)
		for _, variant := range module.Platforms {
			configs = append(configs, variant.Config)
			restores, verifies = append(restores, variant.Restore...), append(verifies, variant.Verify...)
		}
		saves := len(everyCapturedFile(module)) > 0
		for _, config := range configs {
			if config == nil {
				continue
			}
			for _, set := range config.Sets {
				for _, generation := range set.Generations {
					restores = append(restores, generation.Restore...)
				}
			}
			for _, detector := range config.InstanceDetectors {
				if detector.Type != "path" || !strings.ContainsAny(detector.Glob, "*?[") {
					continue
				}
				detected++
				portable := strings.ReplaceAll(detector.Glob, `\`, "/")
				if strings.ContainsAny(path.Dir(portable), "*?[") {
					t.Errorf("%s: the detector %s has a wildcard above the last folder", id, detector.Glob)
				}
				if !strings.HasPrefix(detector.VersionPattern, "^") || !strings.HasSuffix(detector.VersionPattern, "$") {
					t.Errorf("%s: the detector %s takes a folder that has only a part of the name", id, detector.Glob)
				}
				if app := module.DisplayName; !saves || listed(app) {
					t.Errorf("%s: the page says that nothing of %s is saved", id, app)
				}
			}
		}
		for _, restore := range restores {
			if strings.ContainsAny(restore.Target, "*?[") && restore.Type != "delete-glob" {
				t.Errorf("%s: a restore writes to %s as a name, not as a wildcard", id, restore.Target)
			}
		}
		for _, verify := range verifies {
			if strings.ContainsAny(verify.Path, "*?[") {
				t.Errorf("%s: the check of %s never holds", id, verify.Path)
			}
		}
		if app := changingFolderNotSaved[id]; app != "" && (saves || !listed(app) || !strings.HasPrefix(module.Notes, "Install-only. ")) {
			t.Errorf("%s: the module saves %t, the page lists it %t, and the notes begin %.40q", id, saves, listed(app), module.Notes)
		}
	}
	if detected == 0 {
		t.Error("no module finds a changing folder")
	}
}
