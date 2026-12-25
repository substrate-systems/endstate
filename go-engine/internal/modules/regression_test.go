// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestPowerToysModule_LeavesUpdatesDirBehind is a regression guard for the
// PowerToys self-update installer bloat.
//
// Background: substrate PR #15's hosted-backup e2e verification surfaced a
// 377 MiB profile push. Inventory revealed a single 376 MiB file at
// configs/powertoys/powertoys/Updates/powertoysusersetup-0.98.1-x64.exe —
// PowerToys' downloaded self-update installer, captured as if it were
// config. The PowerToys module's excludeGlobs covered
// Logs/Temp/Cache/GPUCache/Crashpad but not the Updates/ dir where the
// installer accumulates.
//
// The module now names the files that it captures. This test asserts that none
// of them is, contains or lies in the Updates/ dir, so the same regression
// can't slip back in.
func TestPowerToysModule_LeavesUpdatesDirBehind(t *testing.T) {
	// Load the real production modules catalog (not testdata).
	modulesRoot := filepath.Join("..", "..", "..", "modules", "apps")
	catalog, err := LoadCatalog(modulesRoot)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	mod, ok := catalog["apps.powertoys"]
	if !ok {
		t.Fatal("apps.powertoys module not in catalog (did the module dir move?)")
	}
	if mod.Capture == nil {
		t.Fatal("apps.powertoys has no Capture section")
	}
	if len(mod.Capture.Files) == 0 {
		t.Fatal("apps.powertoys captures no file")
	}
	updates := `%localappdata%\microsoft\powertoys\updates\`
	for _, file := range mod.Capture.Files {
		source := strings.ToLower(file.Source) + `\`
		if strings.HasPrefix(updates, source) || strings.HasPrefix(source, updates) {
			t.Errorf("apps.powertoys captures %s, which takes the self-update installers of Updates (~400 MiB) along", file.Source)
		}
	}
}
