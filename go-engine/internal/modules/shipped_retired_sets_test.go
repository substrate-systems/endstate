// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path/filepath"
	"slices"
	"testing"
)

// A released config set that its module no longer defines has its reason in former-targets.json,
// so that the restore of an older save can say why the set stays behind.
func TestEachRetiredConfigSetHasItsReason(t *testing.T) {
	root := filepath.Join("..", "..", "..", "modules")
	history, err := LoadGenerationHistory(filepath.Join(root, "generation-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil || len(catalog) == 0 {
		t.Fatalf("catalog of %d modules: %v", len(catalog), err)
	}
	for _, entry := range history.Generations {
		mod := catalog[entry.ModuleID]
		if mod == nil || mod.Config == nil || entry.Platform != "" {
			continue
		}
		defined := slices.ContainsFunc(mod.Config.Sets, func(set ConfigSetDef) bool { return set.ID == entry.ConfigSetID })
		named := slices.ContainsFunc(mod.Former, func(former FormerTarget) bool {
			return former.ConfigSet == entry.ConfigSetID && former.Reason != ""
		})
		if defined == named {
			t.Errorf("%s: config set %s defined = %v, reason in former-targets.json = %v", entry.ModuleID, entry.ConfigSetID, defined, named)
		}
	}
}
