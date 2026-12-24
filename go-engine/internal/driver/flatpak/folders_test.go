// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func makeFolder(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Flatpak leaves out an app with a damaged version, or without its active link, and still succeeds.
func TestEnumerateInstalled_NamesAnAppThatFlatpakLeavesOut(t *testing.T) {
	system, user := t.TempDir(), t.TempDir()
	makeFolder(t, system, "app", "org.example.Listed", "x86_64", "stable", "0123")
	makeFolder(t, system, "app", "org.example.Damaged", "x86_64", "stable", "0123")
	makeFolder(t, system, "app", "org.example.Removed", "x86_64", "stable")
	makeFolder(t, user, "app", "org.example.Damaged", "x86_64", "stable", "4567")
	closed := makeFolder(t, user, "app", "org.example.Closed")
	want := []string{"org.example.Damaged", "org.example.Listed"}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
		want = slices.Insert(want, 0, "org.example.Closed")
	}
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{"list --app --columns=application,name,version,installation": {stdout: "org.example.Listed\tListed\t2\tuser\n"}}, &calls),
		Installations: func() []string { return []string{system, user, filepath.Join(user, "missing")} }}
	apps, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, app := range apps {
		got = append(got, app.Ref)
		if app.Unreadable != (app.Ref != "org.example.Listed") {
			t.Errorf("%s: unreadable %t", app.Ref, app.Unreadable)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("apps = %q, want %q", got, want)
	}

	if len(want) == 3 {
		if err := os.Chmod(filepath.Join(system, "app"), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(system, "app"), 0o755) })
		if _, err := d.EnumerateInstalled(); err == nil {
			t.Error("a folder of apps that nobody can read is no failure")
		}
	}
}

func TestInstallations(t *testing.T) {
	config := t.TempDir()
	t.Setenv("FLATPAK_CONFIG_DIR", config)
	t.Setenv("FLATPAK_SYSTEM_DIR", "/example/system")
	t.Setenv("FLATPAK_USER_DIR", "/example/user")
	text := "[Installation \"disk\"]\n# Path=/no\nPath = /example/disk\nDisplayName=Path=/no\nPath=relative\n"
	if err := os.WriteFile(filepath.Join(makeFolder(t, config, "installations.d"), "disk.conf"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []string{"/example/system", "/example/user", "/example/disk"}
	if runtime.GOOS == "windows" {
		want = want[:2] // no such path is whole there
	}
	if got := installations(); !slices.Equal(got, want) {
		t.Errorf("installations = %q, want %q", got, want)
	}
}
