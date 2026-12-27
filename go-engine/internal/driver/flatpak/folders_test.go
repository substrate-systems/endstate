// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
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
	d := &Driver{ExecCommand: scripted(map[string]response{"list --app --columns=application,name,version,installation": {stdout: "org.example.Listed\tListed\t2\tsystem\n"}}, &calls),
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

func TestAppBirthTimeReadsTheFolderThatSurvivesAnUpdate(t *testing.T) {
	const ref = "org.example.Reader"
	user := t.TempDir()
	app := makeFolder(t, user, "app", ref)
	branch := makeFolder(t, app, "x86_64", "stable")
	old := makeFolder(t, branch, "previous-commit")
	makeFolder(t, app, "x86_64", "empty-branch")
	created := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	read := func(path string) time.Time {
		if path != branch {
			t.Errorf("reading creation time of %q, want %q", path, branch)
		}
		return created
	}
	if got, absent := appBirthTime(user, ref, read); absent || !got.Equal(created) {
		t.Errorf("initial copy = %v, absent %v", got, absent)
	}
	makeFolder(t, branch, "next-commit")
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if got, absent := appBirthTime(user, ref, read); absent || !got.Equal(created) {
		t.Errorf("updated copy = %v, absent %v", got, absent)
	}
	if got, absent := appBirthTime(user, ref, func(string) time.Time { return time.Time{} }); absent || !got.IsZero() {
		t.Errorf("copy with no birth time = %v, absent %v", got, absent)
	}
	makeFolder(t, app, "aarch64", "stable", "another-commit")
	if got, absent := appBirthTime(user, ref, read); absent || !got.IsZero() {
		t.Errorf("two deployments = %v, absent %v", got, absent)
	}
}

// The app ID folder is as old as the setup here, and the copy in it is the person's own.
func TestAppBirthTimeReadsTheBranchThatIsThereNow(t *testing.T) {
	const ref = "org.example.Reader"
	user := t.TempDir()
	stable := makeFolder(t, user, "app", ref, "x86_64", "stable")
	makeFolder(t, stable, "commit")
	beta := makeFolder(t, user, "app", ref, "x86_64", "beta")
	makeFolder(t, beta, "commit")
	if err := os.RemoveAll(stable); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2025, 1, 2, 12, 0, 0, 0, time.UTC)
	got, absent := appBirthTime(user, ref, func(path string) time.Time {
		if path != beta {
			t.Errorf("reading creation time of %q, want %q", path, beta)
		}
		return created
	})
	if absent || !got.Equal(created) {
		t.Errorf("the other branch = %v, absent %v", got, absent)
	}
}

func TestAppBirthTimeDoesNotCallARuntimeAbsent(t *testing.T) {
	const ref = "org.example.Platform"
	user := t.TempDir()
	if _, absent := appBirthTime(user, ref, folderBirthTime); !absent {
		t.Error("nothing is there, and it does not count as absent")
	}
	makeFolder(t, user, "runtime", ref, "x86_64", "1", "commit")
	if got, absent := appBirthTime(user, ref, folderBirthTime); absent || !got.IsZero() {
		t.Errorf("runtime = %v, absent %v, want uncertain", got, absent)
	}
}
