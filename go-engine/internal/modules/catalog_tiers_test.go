// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
)

// productionRepoRoot is the repository root relative to this test file.
func productionRepoRoot() string {
	return filepath.Join("..", "..", "..")
}

// TestGetCatalogLoadsEveryShippedModuleFile catches a shipped module file that
// the production catalog never loads: a whole tier directory that GetCatalog
// does not enumerate, or a module that loads with a diagnostic and silently
// drops out. Every modules/<tier>/<dir>/module.jsonc must be in the catalog.
func TestGetCatalogLoadsEveryShippedModuleFile(t *testing.T) {
	repoRoot := productionRepoRoot()
	shipped, err := filepath.Glob(filepath.Join(repoRoot, "modules", "*", "*", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	if len(shipped) < 300 {
		t.Fatalf("found only %d shipped module files; wrong repository root?", len(shipped))
	}

	catalog, diagnostics, err := GetCatalogWithDiagnostics(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range diagnostics {
		t.Errorf("catalog diagnostic for %s: %s", diagnostic.FilePath, diagnostic.Message)
	}

	loaded := make([]string, 0, len(catalog))
	for _, mod := range catalog {
		loaded = append(loaded, filepath.Clean(mod.FilePath))
	}
	want := make([]string, 0, len(shipped))
	for _, path := range shipped {
		want = append(want, filepath.Clean(path))
	}
	sort.Strings(loaded)
	sort.Strings(want)
	if len(loaded) != len(want) {
		t.Fatalf("GetCatalog loaded %d modules, %d module files ship", len(loaded), len(want))
	}
	for index := range want {
		if loaded[index] != want[index] {
			t.Fatalf("loaded module file %s, shipped file %s", loaded[index], want[index])
		}
	}
}

// Each kind of addition has one module, except .NET, which the catalogue does not have. The list that an editor
// keeps has full paths, so no module saves it.
func TestOneShippedModuleForEachKindOfAddition(t *testing.T) {
	catalog, err := GetCatalog(productionRepoRoot())
	if err != nil {
		t.Fatal(err)
	}
	owners := map[string][]string{}
	for id, mod := range catalog {
		if mod.Additions == "" {
			continue
		}
		owners[mod.Additions] = append(owners[mod.Additions], id)
		if mod.Capture == nil {
			continue
		}
		for _, file := range mod.Capture.Files {
			if strings.Contains(file.Source, "extensions.json") {
				t.Errorf("%s saves %s", id, file.Source)
			}
		}
	}
	for _, kind := range additions.Kinds() {
		want := 1
		if kind == additions.DotNet {
			want = 0
		}
		if len(owners[kind]) != want {
			t.Errorf("modules of %s = %v, want %d", kind, owners[kind], want)
		}
	}
}
