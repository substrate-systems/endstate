// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCatalogRegression_iTunesSecretsRemainPortableFileBoundaries(t *testing.T) {
	catalog, err := LoadCatalog(productionModulesRoot())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog["apps.itunes"]
	if mod == nil || mod.Secrets == nil {
		t.Fatalf("iTunes secret boundary is incomplete: %+v", mod)
	}
	for _, want := range []string{
		`%APPDATA%\Apple Computer\Preferences\ByHost`,
		`%USERPROFILE%\Apple`,
	} {
		if !slices.Contains(mod.Secrets.Files, want) {
			t.Errorf("iTunes secrets.files missing %q", want)
		}
	}
	for _, path := range mod.Secrets.Files {
		if strings.HasPrefix(path, "HKCU\\") {
			t.Errorf("iTunes secrets.files contains registry path %q", path)
		}
	}
	if !strings.Contains(mod.Secrets.Warning, "registry") {
		t.Errorf("iTunes secret warning no longer documents registry state: %q", mod.Secrets.Warning)
	}
}

func TestCatalogRegression_NextcloudSecretsDoNotTreatCredentialManagerProseAsFile(t *testing.T) {
	catalog, err := LoadCatalog(productionModulesRoot())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog["apps.nextcloud"]
	if mod == nil || mod.Secrets == nil {
		t.Fatalf("Nextcloud secret boundary is incomplete: %+v", mod)
	}
	for _, path := range mod.Secrets.Files {
		if strings.Contains(path, "Credential Manager") {
			t.Errorf("Nextcloud secrets.files contains explanatory prose %q", path)
		}
	}
	if !strings.Contains(mod.Secrets.Warning, "Windows Credential Manager") {
		t.Errorf("Nextcloud secret warning no longer documents Credential Manager state: %q", mod.Secrets.Warning)
	}
}

func TestCatalogRegression_AutoHotkeyVerifierUsesPortableProgramFilesRoot(t *testing.T) {
	catalog, err := LoadCatalog(productionModulesRoot())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog["apps.autohotkey"]
	if mod == nil || len(mod.Verify) != 1 {
		t.Fatalf("AutoHotkey verifier = %+v", mod)
	}
	if got, want := mod.Verify[0], (VerifyDef{Type: "file-exists", Path: `%ProgramFiles%\AutoHotkey\v2\AutoHotkey64.exe`}); got != want {
		t.Errorf("AutoHotkey verifier = %+v, want %+v", got, want)
	}
}

// A module file that exists but cannot be read must surface as a diagnostic.
// A directory is the portable stand-in: reading it fails on every OS.
func TestLoadCatalogWithDiagnostics_ReportsUnreadableModuleFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "broken", "module.jsonc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "notamodule"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, diagnostics, err := LoadCatalogWithDiagnostics(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticUnreadableModule || diagnostics[0].ModuleID != "apps.broken" || !diagnostics[0].AssociationUnknown {
		t.Fatalf("diagnostics = %+v, want one unreadable_module for apps.broken with an unknown association, and none for the folder without a module file", diagnostics)
	}
}

// A tier directory that exists but cannot be listed must surface as a
// diagnostic instead of an empty catalog. Permissions are the only portable
// way to make a listing fail, so the test skips where they are not enforced.
func TestLoadTierCatalogWithDiagnostics_ReportsUnreadableTierDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced here")
	}
	root := filepath.Join(t.TempDir(), "apps")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	catalog, diagnostics, err := LoadTierCatalogWithDiagnostics(root, AppsTier)
	if err != nil || len(catalog) != 0 {
		t.Fatalf("catalog = %v, err = %v, want an empty catalog and no error", catalog, err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticUnreadableModule || diagnostics[0].ModuleID != AppsTier {
		t.Fatalf("diagnostics = %+v, want one unreadable_module for the apps tier", diagnostics)
	}
}

// The modules directory itself must report the same failure as a tier below it.
func TestGetCatalogWithDiagnostics_ReportsUnreadableModulesDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced here")
	}
	repo := t.TempDir()
	root := filepath.Join(repo, "modules")
	if err := os.MkdirAll(filepath.Join(root, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	catalog, diagnostics, err := GetCatalogWithDiagnostics(repo)
	if err != nil || len(catalog) != 0 {
		t.Fatalf("catalog = %v, err = %v, want an empty catalog and no error", catalog, err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != DiagnosticUnreadableModule || diagnostics[0].ModuleID != "modules" {
		t.Fatalf("diagnostics = %+v, want one unreadable_module for the modules directory", diagnostics)
	}
}

// A tier directory that the install links in must load like a real one, and a
// link that leads nowhere must not count as a tier.
func TestCatalogTierDirs_FollowsSymlinkedTiers(t *testing.T) {
	repo := t.TempDir()
	real := filepath.Join(t.TempDir(), "apps")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(repo, "modules", "apps")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	if err := os.Symlink(filepath.Join(repo, "nowhere"), filepath.Join(repo, "modules", "dangling")); err != nil {
		t.Fatal(err)
	}
	tiers, err := CatalogTierDirs(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) != 1 || tiers[0].Name != "apps" {
		t.Fatalf("tiers = %+v, want only the linked apps tier", tiers)
	}
}
