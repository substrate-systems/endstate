// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configvalidate"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// No save of a shipped module has to pass a check for a settings file that it does not hold,
// and it keeps the check for one that it holds.
func TestNoShippedModuleAsksASaveForAFileThatItDoesNotHold(t *testing.T) {
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	holds := func(all bool) func(string, string) bool { return func(string, string) bool { return all } }
	kept, sets := 0, 0
	for _, goos := range modules.PlatformOSes() {
		for _, module := range modules.FilterCatalogForPlatform(catalog, goos) {
			empty, err := capturedModuleVerifies([]*modules.Module{module}, nil, holds(false))
			if err != nil {
				t.Fatal(err)
			}
			full, err := capturedModuleVerifies([]*modules.Module{module}, nil, holds(true))
			if err != nil {
				t.Fatal(err)
			}
			for _, verify := range empty {
				if module.ChecksSettings(modules.VerifyDef{Type: verify.Type, Path: verify.Path}) {
					t.Errorf("%s: a save without %s has a check for it", module.ID, verify.Path)
				}
			}
			for _, verify := range full {
				if definition := (modules.VerifyDef{Type: verify.Type, Path: verify.Path}); module.ChecksSettings(definition) {
					kept++
					if !module.Brings(definition, func(string) bool { return true }) {
						t.Errorf("%s: no restore of the module brings %s", module.ID, verify.Path)
					}
				}
			}
			if module.Config == nil {
				continue
			}
			for _, set := range module.Config.Sets {
				for _, generation := range set.Generations {
					sets++
					root := t.TempDir()
					if err := configvalidate.ValidateStaging(root, configvalidate.ForSave(root, generation.Validate)); err != nil {
						t.Errorf("%s %s %s: a save that lacks its optional files fails: %v", module.ID, set.ID, generation.ID, err)
					}
				}
			}
		}
	}
	if kept < 100 || sets == 0 {
		t.Errorf("%d checks kept and %d generations read: the test does not see the catalogue", kept, sets)
	}
}
