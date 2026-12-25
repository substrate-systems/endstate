//go:build windows

// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func TestPrepareGuardsAndToolsMaterializesRegistryKeyExistsVerifier(t *testing.T) {
	repositoryRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := modules.LoadCatalog(filepath.Join(repositoryRoot, "modules", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, moduleID string
		// A verifier in front of the shipped ones moves the registry verifier.
		leading []modules.VerifyDef
	}{
		{name: "first verifier", moduleID: "apps.mediainfo"},
		{name: "second verifier", moduleID: "apps.mediainfo", leading: []modules.VerifyDef{
			{Type: "file-exists", Path: `%ProgramFiles%\MediaInfo\MediaInfo.exe`},
		}},
		{name: "other module", moduleID: "apps.mobaxterm"},
	} {
		t.Run(test.name, func(t *testing.T) {
			index := len(test.leading)
			runtime := fixtureScenarioRuntime(t)
			t.Cleanup(func() {
				if runtime.RegistryFixture != nil {
					if err := runtime.RegistryFixture.Cleanup(); err != nil {
						t.Error(err)
					}
				}
			})
			shipped := catalog[test.moduleID]
			if shipped == nil {
				t.Fatalf("module %s is absent", test.moduleID)
			}
			module := *shipped
			module.Verify = append(append([]modules.VerifyDef(nil), test.leading...), shipped.Verify...)
			runtime.Module = &module
			runtime.GuardRoot = t.TempDir()
			if len(runtime.Module.Verify) <= index || runtime.Module.Verify[index].Type != "registry-key-exists" {
				t.Fatalf("registry verifier = %+v, want verify[%d] registry-key-exists", runtime.Module, index)
			}
			fixture, err := validationmode.NewRegistryFixture(runtime.validationContext())
			if err != nil {
				t.Fatal(err)
			}
			runtime.RegistryFixture = fixture
			if err := runtime.RegistryFixture.Cleanup(); err != nil {
				t.Fatal(err)
			}

			if err := runtime.prepareGuardsAndTools(); err != nil {
				setup, ok := registryVerifierFixtureSetup(err)
				if !ok || setup.verifierIndex != index || setup.verifierKind != "registry-key-exists" || setup.cause == nil {
					t.Fatalf("registry fixture setup = %+v, classified=%v, want verify[%d] registry-key-exists", setup, ok, index)
				}
				t.Fatalf("registry fixture setup failed: %v", setup.cause)
			}
			if runtime.RegistryFixture == nil {
				t.Fatal("registry verifier fixture was not created")
			}
			mapped, err := runtime.validationContext().MapHKCU(runtime.Module.Verify[index].Path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(strings.ToLower(mapped), strings.ToLower(runtime.validationContext().RegistryNamespace()+`\`)) {
				t.Fatalf("registry verifier mapped outside namespace: %q", mapped)
			}
		})
	}
}
