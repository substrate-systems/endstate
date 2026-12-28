// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

func TestEveryKeptOnlyModuleSavesFilesItsRestoreLeavesAlone(t *testing.T) {
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, mod := range catalog {
		for _, kept := range mod.KeptOnly {
			found = true
			t.Run(mod.ID+"/"+kept.Dest+"/"+kept.Files, func(t *testing.T) {
				checkKeptDirectoryRestore(t, mod, kept)
			})
		}
	}
	if !found {
		t.Fatal("no module declares kept-only files")
	}
}

func checkKeptDirectoryRestore(t *testing.T, mod *modules.Module, kept modules.KeptOnlyDef) {
	t.Helper()
	if mod.Config != nil || mod.Capture == nil {
		t.Fatal("kept-only files need a legacy directory capture")
	}
	witness, ok := excludedFixtureRelatives([]string{kept.Files})
	if !ok {
		t.Fatalf("no fixture filename for %q", kept.Files)
	}
	name := filepath.FromSlash(witness[0])
	captureIndex := slices.IndexFunc(mod.Capture.Files, func(file modules.CaptureFile) bool {
		return catalogPath(file.Dest) == catalogPath(kept.Dest)
	})
	restoreIndex := slices.IndexFunc(mod.Restore, func(entry modules.RestoreDef) bool {
		return entry.Type == "copy" && payloadDestination(entry.Source) == catalogPath(kept.Dest)
	})
	if captureIndex < 0 || restoreIndex < 0 {
		t.Fatal("kept-only files need a matching capture and copy restore")
	}

	dir := t.TempDir()
	t.Setenv("ENDSTATE_STATE_ROOT", filepath.Join(dir, "state"))
	captureFile, restoreEntry := mod.Capture.Files[captureIndex], mod.Restore[restoreIndex]
	if !slices.ContainsFunc(restoreEntry.Exclude, func(glob string) bool {
		return strings.EqualFold(catalogPath(glob), catalogPath(kept.Files))
	}) {
		t.Fatal("the directory restore must exclude the kept-only pattern")
	}
	captureFile.Source = filepath.Join(dir, "host", filepath.Base(filepath.FromSlash(kept.Dest)))
	restoreEntry.Target = filepath.Join(dir, "target", filepath.Base(filepath.FromSlash(kept.Dest)))
	fixture := *mod
	capture := *mod.Capture
	capture.Files = []modules.CaptureFile{captureFile}
	capture.RegistryKeys, capture.RegistryValues = nil, nil
	fixture.Capture, fixture.Restore, fixture.Verify = &capture, []modules.RestoreDef{restoreEntry}, nil

	keptFile := filepath.Join(captureFile.Source, name)
	if err := os.MkdirAll(filepath.Dir(keptFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keptFile, []byte("bytes in the save"), 0o600); err != nil {
		t.Fatal(err)
	}
	source, archive := filepath.Join(dir, "input.json"), filepath.Join(dir, "fixture.endstate")
	input := `{"version":1,"name":"fixture","captureOS":"windows","apps":[]}`
	if err := os.WriteFile(source, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: source, OutputPath: archive, OS: "windows", Modules: []*modules.Module{&fixture},
	})
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := bundle.ExtractBundle(archive)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(extracted)) })
	mf, err := manifest.LoadManifest(extracted)
	if err != nil || len(mf.Restore) != 1 {
		t.Fatalf("expected one directory restore in the bundle: %v, %+v", err, mf)
	}
	entry := mf.Restore[0]
	saved := filepath.Join(filepath.Dir(extracted), filepath.FromSlash(strings.TrimPrefix(entry.Source, "./")))
	if got, err := os.ReadFile(filepath.Join(saved, name)); err != nil || string(got) != "bytes in the save" {
		t.Fatalf("saved file = %q, %v", got, err)
	}

	action := restore.RestoreAction{Type: entry.Type, Source: saved, Target: entry.Target, Exclude: entry.Exclude}
	target := filepath.Join(entry.Target, name)
	if result, err := restore.RestoreCopy(action, saved, entry.Target, restore.RestoreOptions{}); err != nil || result.Status == "failed" {
		t.Fatalf("restore of fixture = %+v, %v", result, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("restore created a kept file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("already here"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := restore.RestoreCopy(action, saved, entry.Target, restore.RestoreOptions{}); err != nil || result.Status == "failed" {
		t.Fatalf("restore of fixture = %+v, %v", result, err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "already here" {
		t.Fatalf("kept file at target = %q, %v", got, err)
	}
}
