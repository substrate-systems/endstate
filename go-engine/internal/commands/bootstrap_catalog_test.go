// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// seedCatalog builds a minimal source tree shaped like the repo: modules/apps
// with one module, a payload tree, and the reviewed package identity catalog.
func seedCatalog(t *testing.T, root string, moduleIDs ...string) {
	t.Helper()
	for _, id := range moduleIDs {
		dir := filepath.Join(root, "modules", "apps", id)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), []byte(`{"id":"apps.`+id+`"}`), 0644); err != nil {
			t.Fatal(err)
		}
	}
	payload := filepath.Join(root, "payload", "apps")
	if err := os.MkdirAll(payload, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "seed.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	packages := filepath.Join(root, "catalog", "packages")
	if err := os.MkdirAll(packages, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packages, "seed.jsonc"), []byte(`{"schemaVersion":1}`), 0644); err != nil {
		t.Fatal(err)
	}
}

// TestInstallCatalog_CopiesRuntimeCatalogs is the core of the fix: an install
// must carry both config modules and reviewed native-to-Nix package mappings.
func TestInstallCatalog_CopiesRuntimeCatalogs(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	seedCatalog(t, src, "vscode", "git")

	installed, err := installCatalog(src, dst)
	if err != nil {
		t.Fatalf("installCatalog: %v", err)
	}

	if len(installed) != 3 {
		t.Errorf("expected all runtime catalog trees installed, got %v", installed)
	}
	for _, rel := range []string{
		filepath.Join("modules", "apps", "vscode", "module.jsonc"),
		filepath.Join("modules", "apps", "git", "module.jsonc"),
		filepath.Join("payload", "apps", "seed.txt"),
		filepath.Join("catalog", "packages", "seed.jsonc"),
	} {
		if _, statErr := os.Stat(filepath.Join(dst, rel)); statErr != nil {
			t.Errorf("expected %s in the install, got %v", rel, statErr)
		}
	}
}

// TestInstallCatalog_RefreshDropsRemovedModules verifies a refresh replaces
// rather than unions. A stale catalog is worse than none: capture would match
// against module definitions that no longer exist upstream.
func TestInstallCatalog_RefreshDropsRemovedModules(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	// A previous install left a module that upstream has since deleted.
	stale := filepath.Join(dst, "modules", "apps", "retired-app")
	if err := os.MkdirAll(stale, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "module.jsonc"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	seedCatalog(t, src, "vscode")

	if _, err := installCatalog(src, dst); err != nil {
		t.Fatalf("installCatalog: %v", err)
	}

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a refresh must drop modules removed upstream, not union with them")
	}
	if _, err := os.Stat(filepath.Join(dst, "modules", "apps", "vscode", "module.jsonc")); err != nil {
		t.Errorf("current module missing after refresh: %v", err)
	}
}

func TestCatalogRefreshPreservesTheCurrentModulesIfAnotherSourceIsInvalid(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	seedCatalog(t, dst, "previous")
	seedCatalog(t, src, "next")
	if err := os.Symlink(filepath.Join(src, "modules"), filepath.Join(src, "bundles")); err != nil {
		t.Skip(err)
	}
	if _, err := installCatalog(src, dst, "bundles"); err == nil {
		t.Fatal("accepted a linked catalogue root")
	}
	if _, err := os.Stat(filepath.Join(dst, "modules", "apps", "previous", "module.jsonc")); err != nil {
		t.Fatalf("working module lost on failed refresh: %v", err)
	}
}

// TestInstallCatalog_SamePathIsNotDestructive covers re-bootstrapping from an
// already-installed binary, where the resolved source IS the install. Without
// the guard the remove-then-copy would delete the catalog it is copying.
func TestInstallCatalog_SamePathIsNotDestructive(t *testing.T) {
	dir := t.TempDir()
	seedCatalog(t, dir, "vscode")

	installed, err := installCatalog(dir, dir)
	if err != nil {
		t.Fatalf("installCatalog: %v", err)
	}

	if len(installed) != 3 {
		t.Errorf("expected all runtime catalog trees reported as present, got %v", installed)
	}
	if _, err := os.Stat(filepath.Join(dir, "modules", "apps", "vscode", "module.jsonc")); err != nil {
		t.Errorf("copying a tree onto itself destroyed it: %v", err)
	}
}

// TestInstallCatalog_MissingSourceIsNotAnError covers a bare binary downloaded
// outside any repo or GUI layout: nothing to copy, but the shim and PATH entry
// are still worth installing, so bootstrap must not fail.
func TestInstallCatalog_MissingSourceIsNotAnError(t *testing.T) {
	installed, err := installCatalog(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("absent source trees must not fail bootstrap: %v", err)
	}
	if len(installed) != 0 {
		t.Errorf("expected nothing installed, got %v", installed)
	}
}

// TestInstallCatalog_EmptySourceRootIsNoOp covers an unresolvable root.
func TestInstallCatalog_EmptySourceRootIsNoOp(t *testing.T) {
	installed, err := installCatalog("", t.TempDir())
	if err != nil {
		t.Fatalf("empty source root must be a no-op, got %v", err)
	}
	if installed != nil {
		t.Errorf("expected nil, got %v", installed)
	}
}

// A link inside a catalogue tree used to be left out of the copy without a word,
// so the install looked complete. The refresh must fail and keep the working copy.
func TestInstallCatalog_RefusesALinkInsideTheTree(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	seedCatalog(t, dst, "previous")
	seedCatalog(t, src, "next")
	if err := os.Symlink(filepath.Join(src, "modules", "apps", "next"), filepath.Join(src, "modules", "apps", "alias")); err != nil {
		t.Skip(err)
	}
	if _, err := installCatalog(src, dst); err == nil {
		t.Fatal("copied a catalogue tree that holds a link")
	}
	if _, err := os.Stat(filepath.Join(dst, "modules", "apps", "previous", "module.jsonc")); err != nil {
		t.Fatalf("working module lost on failed refresh: %v", err)
	}
}

func TestRunBootstrap_RestoresCatalogueWhenSecondRenameFails(t *testing.T) {
	src, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_DATA_HOME", root)
	dir := filepath.Join(root, "endstate", "bin")
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", root)
		dir = filepath.Join(root, "Endstate", "bin")
		t.Setenv("PATH", dir)
	}
	seedCatalog(t, src, "next")
	seedCatalog(t, dir, "previous")
	seedCatalog(t, dir, "another")
	failure := errors.New("cannot publish staged catalogue")
	original := publishCatalogTree
	t.Cleanup(func() { publishCatalogTree = original })
	publishCatalogTree = func(_, target string) error {
		if target != filepath.Join(dir, "modules") {
			t.Fatalf("unexpected first publish: %s", target)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("earlier catalogue was not moved aside: %v", err)
		}
		return failure
	}
	if _, err := RunBootstrap(BootstrapFlags{RepoRoot: src}); err == nil ||
		err.Code != envelope.ErrInternalError || !strings.Contains(err.Message, failure.Error()) {
		t.Fatalf("bootstrap error = %+v, want the rename failure", err)
	}
	for name, want := range map[string]string{
		"modules/apps/previous/module.jsonc": `{"id":"apps.previous"}`,
		"modules/apps/another/module.jsonc":  `{"id":"apps.another"}`,
		"payload/apps/seed.txt":              "x",
		"catalog/packages/seed.jsonc":        `{"schemaVersion":1}`,
	} {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("earlier %s = %q, %v, want %q", name, got, err, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "modules", "apps", "next")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("new module should be absent, got %v", err)
	}
}
