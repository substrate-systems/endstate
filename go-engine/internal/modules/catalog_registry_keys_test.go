// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// reg.exe cuts a long path off in an export and says that it succeeded. So each key that a module saves
// or writes must be one that a restore takes, with room for the keys that revert puts beside it.
func TestEachRegistryKeyOfTheCatalogCanBeSavedAndPutBack(t *testing.T) {
	catalog, err := LoadCatalog(productionModulesRoot())
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	check := func(module, key string) {
		checked++
		if _, err := registryfile.RestorePlace(key); err != nil {
			t.Errorf("%s: %v", module, err)
		}
	}
	for id, module := range catalog {
		var restores []RestoreDef
		restores = append(restores, module.Restore...)
		if module.Capture != nil {
			for _, saved := range module.Capture.RegistryKeys {
				check(id, saved.Key)
			}
		}
		if module.Config != nil {
			for _, set := range module.Config.Sets {
				for _, generation := range set.Generations {
					restores = append(restores, generation.Restore...)
					if generation.Capture != nil {
						for _, saved := range generation.Capture.RegistryKeys {
							check(id, saved.Key)
						}
					}
				}
			}
		}
		for _, restore := range restores {
			if restore.Type == "registry-import" {
				check(id, restore.Target)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the catalogue has no registry key")
	}
}
