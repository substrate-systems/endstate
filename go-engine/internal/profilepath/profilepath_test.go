// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package profilepath

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSyncExposesAndRemovesExecutablesFromProfileGenerations(t *testing.T) {
	home := t.TempDir()
	profile := filepath.Join(home, "profile")
	state := filepath.Join(home, "state")
	bin := filepath.Join(home, ".local", "bin")
	generation := filepath.Join(t.TempDir(), "generation")
	files := filepath.Join(generation, "bin")
	if err := os.MkdirAll(files, 0755); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(generation, "example-script")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf 'from the managed profile\\n'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "documentation"), []byte("sample"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tool, filepath.Join(files, "example-tool")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(generation, profile); err != nil {
		t.Fatal(err)
	}
	preview, err := Inspect(home, profile, state)
	if err != nil || !reflect.DeepEqual(preview.Added, []string{"example-tool"}) {
		t.Fatalf("Inspect = %+v, %v", preview, err)
	}
	for _, path := range []string{bin, state} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("Inspect created %s or failed to inspect it: %v", path, err)
		}
	}
	got, err := Sync(home, profile, state)
	if err != nil || !reflect.DeepEqual(got, preview) {
		t.Fatalf("Sync = %+v, %v; preview = %+v", got, err, preview)
	}
	find := exec.Command("/bin/sh", "-c", "command -v example-tool && example-tool")
	find.Env = []string{"PATH=" + bin}
	want := filepath.Join(bin, "example-tool") + "\nfrom the managed profile\n"
	if output, err := find.CombinedOutput(); err != nil || string(output) != want {
		t.Fatalf("PATH lookup = %q, %v; want %q", output, err, want)
	}
	if result, err := Sync(home, profile, state); err != nil || len(result.Added)+len(result.Removed)+len(result.Conflicts) != 0 {
		t.Fatalf("repeated Sync = %+v, %v", result, err)
	}
	if err := os.Remove(profile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), profile); err != nil {
		t.Fatal(err)
	}
	preview, err = Inspect(home, profile, state)
	if err != nil || !reflect.DeepEqual(preview.Removed, []string{"example-tool"}) {
		t.Fatalf("rollback Inspect = %+v, %v", preview, err)
	}
	if _, err := os.Lstat(filepath.Join(bin, "example-tool")); err != nil {
		t.Fatalf("Inspect removed the owned link: %v", err)
	}
	if result, err := Sync(home, profile, state); err != nil || !reflect.DeepEqual(result, preview) {
		t.Fatalf("rollback Sync = %+v, %v; preview = %+v", result, err, preview)
	}
	if _, err := os.Lstat(filepath.Join(bin, "example-tool")); !os.IsNotExist(err) {
		t.Fatalf("obsolete link still exists: %v", err)
	}
}

func TestSyncPreservesExistingAndReplacedTools(t *testing.T) {
	home := t.TempDir()
	profile := filepath.Join(home, "profile")
	state := filepath.Join(home, "state")
	bin := filepath.Join(home, ".local", "bin")
	profileBin := filepath.Join(profile, "bin")
	for _, dir := range []string{bin, profileBin} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"existing-tool", "edited-tool"} {
		if err := os.WriteFile(filepath.Join(profileBin, name), []byte("managed"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	existing := filepath.Join(bin, "existing-tool")
	if err := os.Symlink(filepath.Join(profileBin, "existing-tool"), existing); err != nil {
		t.Fatal(err)
	}
	if result, err := Sync(home, profile, state); err != nil || !reflect.DeepEqual(result.Conflicts, []string{"existing-tool"}) {
		t.Fatalf("Sync = %+v, %v", result, err)
	}
	edited := filepath.Join(bin, "edited-tool")
	// Rename a distinct symlink over the owned link even though its target agrees.
	replacement := filepath.Join(bin, "replacement")
	if err := os.Symlink(filepath.Join(profileBin, "edited-tool"), replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, edited); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(profile); err != nil {
		t.Fatal(err)
	}
	if result, err := Sync(home, profile, state); err != nil || len(result.Removed) != 0 || !reflect.DeepEqual(result.Conflicts, []string{"edited-tool"}) {
		t.Fatalf("Sync after removal = %+v, %v", result, err)
	}
	for _, path := range []string{edited, existing} {
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("user link %s changed: %v", path, err)
		}
	}
}

func TestSyncRefusesLinkedParentsAndMalformedLedger(t *testing.T) {
	home := t.TempDir()
	profile := filepath.Join(home, "profile")
	state := filepath.Join(home, "state")
	if err := os.Symlink(t.TempDir(), filepath.Join(home, ".local")); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func(string, string, string) (Result, error){Inspect, Sync} {
		if _, err := operation(home, profile, state); err == nil {
			t.Fatal("accepted a linked bin parent")
		}
		if _, err := operation(home, "relative", state); err == nil {
			t.Fatal("accepted a relative profile")
		}
	}
	if err := os.Remove(filepath.Join(home, ".local")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, ledgerName), []byte(`{"version":1,"links":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func(string, string, string) (Result, error){Inspect, Sync} {
		if _, err := operation(home, profile, state); err == nil {
			t.Fatal("accepted a malformed ledger")
		}
	}
}
