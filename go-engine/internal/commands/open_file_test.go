// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A run that could not write one file of a folder keeps the others, is not complete, and can be
// undone after the file is free again.
func TestARunWithAnOpenFileIsNotComplete(t *testing.T) {
	inventedHome(t)
	setup, target := t.TempDir(), filepath.Join(t.TempDir(), "app")
	t.Cleanup(func() { // a copy of a folder that refused writes refuses them too
		for _, root := range []string{os.Getenv("ENDSTATE_ROOT"), os.Getenv("ENDSTATE_STATE_ROOT"), target} {
			_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
				if err != nil || !entry.IsDir() {
					return err
				}
				return os.Chmod(path, 0o700)
			})
		}
	})
	own := map[string]string{"aside": "own", "busy/one": "own"}
	writeTree(t, target, own)
	writeTree(t, filepath.Join(setup, "app"), map[string]string{"aside": "saved", "busy/one": "saved"})
	text, err := json.Marshal(map[string]any{
		"version": 1, "apps": []any{},
		"restore": []any{map[string]any{"type": "copy", "source": "./app", "target": target, "backup": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := write(t, filepath.Join(setup, "manifest.jsonc"), string(text))

	closeFile := holdFileOpen(t, filepath.Join(target, "busy", "one"))
	data, envErr := RunApply(ApplyFlags{Manifest: manifest, EnableRestore: true})
	closeFile()
	if envErr != nil {
		t.Fatalf("RunApply: %+v", envErr)
	}
	result := data.(*ApplyResult)
	if result.Outcome != "partial" || result.ConfigResultFields == nil || len(result.RestoreItems) != 1 || result.RestoreItems[0].Status != "failed" {
		t.Fatalf("outcome %q, fields %+v", result.Outcome, result.ConfigResultFields)
	}
	if want := "busy/one is open in another program. Close it and set up again. The other files of this folder were set up."; runtime.GOOS == "windows" && result.RestoreItems[0].Error != want {
		t.Errorf("error = %q, want %q", result.RestoreItems[0].Error, want)
	}
	if got, err := os.ReadFile(filepath.Join(target, "aside")); err != nil || string(got) != "saved" {
		t.Errorf("the other file has %q, %v", got, err)
	}
	if _, envErr := RunRevert(RevertFlags{}); envErr != nil {
		t.Fatalf("RunRevert: %+v", envErr)
	}
	if got := readTree(t, target); got["aside"] != "own" || got["busy/one"] != "own" {
		t.Errorf("after the undo: %v", got)
	}
}
