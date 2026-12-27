// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func writeSettings(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func linkSettings(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this account cannot make a link: %v", err)
	}
}

func savedSettings(t *testing.T, mod *modules.Module) (saved map[string]string, excluded int) {
	t.Helper()
	staging := t.TempDir()
	_, excluded, err := CollectConfigFiles(mod, staging)
	if err != nil {
		t.Fatal(err)
	}
	saved = map[string]string{}
	root := filepath.Join(staging, "configs", "demo")
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			data, _ := os.ReadFile(path)
			rel, _ := filepath.Rel(root, path)
			saved[filepath.ToSlash(rel)] = string(data)
		}
		return nil
	})
	return saved, excluded
}

func wantSettings(t *testing.T, saved map[string]string, want ...string) {
	t.Helper()
	for _, name := range want {
		if _, ok := saved[name]; !ok {
			t.Errorf("%s is not in the save %v", name, saved)
		}
	}
	if len(saved) != len(want) {
		t.Errorf("the save has %v, want only %q", saved, want)
	}
}

// A file belongs to the place where it really lies. What a module withholds there stays out
// under every other name.
func TestCaptureJudgesAFileByItsPlace(t *testing.T) {
	base := t.TempDir()
	app, other := filepath.Join(base, "app"), filepath.Join(base, "other")
	writeSettings(t, app, "settings.json", "account.json", "keys/one", "id.token", "junk.log", ".git/config", "Cache/data")
	writeSettings(t, other, "theme.json", "shared.json", "plain.json", "sign.json", "vault/two")
	linkSettings(t, "account.json", filepath.Join(app, "a-account"))
	linkSettings(t, filepath.Join(app, "keys", "one"), filepath.Join(app, "a-folder"))
	linkSettings(t, "id.token", filepath.Join(app, "a-pattern"))
	linkSettings(t, "junk.log", filepath.Join(app, "an-exclusion"))
	linkSettings(t, ".git/config", filepath.Join(app, "a-repository"))
	linkSettings(t, "Cache/data", filepath.Join(app, "a-cache"))
	linkSettings(t, filepath.Join(other, "theme.json"), filepath.Join(app, "a-theme"))
	// The withheld name is itself a link, and another link leads to the same file, one of
	// them over a second link.
	linkSettings(t, filepath.Join(other, "shared.json"), filepath.Join(app, "login.json"))
	linkSettings(t, filepath.Join(other, "shared.json"), filepath.Join(app, "same-file"))
	linkSettings(t, "login.json", filepath.Join(app, "over-two"))
	linkSettings(t, filepath.Join(other, "sign.json"), filepath.Join(app, "x.token"))
	linkSettings(t, filepath.Join(other, "sign.json"), filepath.Join(app, "same-sign"))
	linkSettings(t, filepath.Join(other, "plain.json"), filepath.Join(app, "vaulted"))
	linkSettings(t, "vaulted", filepath.Join(app, "over-a-name"))
	linkSettings(t, "../other/vault/two", filepath.Join(app, "above"))

	saved, excluded := savedSettings(t, &modules.Module{ID: "apps.demo",
		Capture: &modules.CaptureDef{
			Files:        []modules.CaptureFile{{Source: app, Dest: "app"}},
			ExcludeGlobs: []string{`**\*.log`},
		},
		Secrets: &modules.SecretsDef{Files: []string{
			filepath.Join(app, "account.json"), filepath.Join(app, "keys"), filepath.Join(app, "login.json"),
			filepath.Join(app, "*.token"), filepath.Join(other, "vault"), `**\vaulted`,
		}},
	})
	wantSettings(t, saved, "app/settings.json", "app/a-theme")
	if excluded != 14 { // the six names, and the eight links to them
		t.Errorf("%d withheld, want 14", excluded)
	}
}

// The same holds for a file that the module names, and for a folder on the way to it.
func TestCaptureJudgesACapturedFileByItsPlace(t *testing.T) {
	base := t.TempDir()
	app, near := filepath.Join(base, "app"), filepath.Join(base, "near")
	writeSettings(t, app, "account.json", "theme.json", "sub/notes", "sub/account.json")
	writeSettings(t, filepath.Join(base, "clone"), ".git/config")
	linkSettings(t, app, near)
	linkSettings(t, "account.json", filepath.Join(app, "settings.json"))
	linkSettings(t, filepath.Join(base, "clone", ".git", "config"), filepath.Join(app, "remote"))
	linkSettings(t, "theme.json", filepath.Join(app, "look.json"))

	var files []modules.CaptureFile
	for _, name := range []string{"settings.json", "account.json", "remote", "look.json", "sub"} {
		files = append(files, modules.CaptureFile{Source: filepath.Join(near, name), Dest: name, Optional: true})
	}
	saved, excluded := savedSettings(t, &modules.Module{ID: "apps.demo",
		Capture: &modules.CaptureDef{Files: files},
		Secrets: &modules.SecretsDef{Files: []string{filepath.Join(app, "account.json"), filepath.Join(app, "sub", "account.json")}},
	})
	wantSettings(t, saved, "look.json", "sub/notes")
	if excluded != 3 {
		t.Errorf("%d withheld, want 3", excluded)
	}
}

// A place that a module writes over a linked folder is the same place, and what the module
// does not withhold is saved from there.
func TestCaptureKnowsAWithheldPlaceBehindALinkedFolder(t *testing.T) {
	base := t.TempDir()
	app, near := filepath.Join(base, "app"), filepath.Join(base, "near")
	writeSettings(t, app, "account.json", "theme.json", "lic/one")
	linkSettings(t, app, near)
	linkSettings(t, filepath.Join(app, "account.json"), filepath.Join(app, "settings.json"))
	linkSettings(t, filepath.Join(app, "lic", "one"), filepath.Join(app, "licence"))
	saved, _ := savedSettings(t, &modules.Module{ID: "apps.demo",
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: near + string(filepath.Separator), Dest: "app"}}},
		Secrets: &modules.SecretsDef{Files: []string{filepath.Join(near, "account.json"), filepath.Join(near, "**", "lic")}},
	})
	wantSettings(t, saved, "app/theme.json")
}

// A save does not follow a link to a folder. It keeps the rest of the settings and names the
// link.
func TestCaptureKeepsTheRestBesideALinkedFolder(t *testing.T) {
	base := t.TempDir()
	app, other := filepath.Join(base, "app"), filepath.Join(base, "other")
	writeSettings(t, app, "settings.json", "sub/more.json", "private/one", "Cache/data")
	writeSettings(t, other, "themes/dark.json")
	linkSettings(t, filepath.Join(other, "themes"), filepath.Join(app, "themes"))
	linkSettings(t, "../../other/themes", filepath.Join(app, "sub", "looks"))
	linkSettings(t, "nothing-there", filepath.Join(app, "lost"))
	linkSettings(t, "round", filepath.Join(app, "round"))
	// The module leaves these out anyway, so nobody has to know.
	linkSettings(t, "private", filepath.Join(app, "a-private"))
	linkSettings(t, filepath.Join(other, "themes"), filepath.Join(app, "logs"))
	linkSettings(t, "nothing-there", filepath.Join(app, "a.log"))

	mod := &modules.Module{ID: "apps.demo", DisplayName: "Demo",
		Capture: &modules.CaptureDef{
			Files: []modules.CaptureFile{
				{Source: app, Dest: "app"},
				{Source: filepath.Join(app, "themes"), Dest: "looks", Optional: true},
			},
			ExcludeGlobs: []string{`**\*.log`},
		},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: app}},
		Secrets: &modules.SecretsDef{Files: []string{filepath.Join(app, "private")}},
	}
	saved, _ := savedSettings(t, mod)
	wantSettings(t, saved, "app/settings.json", "app/sub/more.json")

	legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, t.TempDir(), false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := legacy.modules[0]
	if got.Status != LegacyCaptureStatusCaptured || got.Reason != CaptureReasonUnsafeLocation || got.SecretsExcluded != 2 {
		t.Errorf("result = %+v, want captured with %s and two withheld", got, CaptureReasonUnsafeLocation)
	}
	want := []string{"app/lost", "app/round", "app/sub/looks", "app/themes", "themes"}
	if len(got.Warnings) != len(want) {
		t.Fatalf("warnings = %q, want one for each of %q", got.Warnings, want)
	}
	for i, name := range want {
		if !strings.Contains(got.Warnings[i], " "+name+" of Demo") {
			t.Errorf("warning %q, want it to name %s of Demo", got.Warnings[i], name)
		}
	}
}

// Settings that are only a link to a folder are not in the save. A module that needs them
// has failed, as when they are missing.
func TestCaptureOfALinkedFolderAlone(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, "real/settings.json")
	linkSettings(t, "real", filepath.Join(base, "app"))
	for optional, want := range map[bool]string{true: LegacyCaptureStatusSkipped, false: LegacyCaptureStatusFailed} {
		legacy, err := collectLegacyCaptureLanes([]*modules.Module{{ID: "apps.demo",
			Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: filepath.Join(base, "app"), Dest: "app", Optional: optional}}},
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: base}},
		}}, t.TempDir(), false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := legacy.modules[0]
		if got.Status != want || got.Reason != CaptureReasonUnsafeLocation || len(got.Paths) != 0 || optional != (len(got.Warnings) == 1) {
			t.Errorf("optional %v: %+v, want %s with %s", optional, got, want, CaptureReasonUnsafeLocation)
		}
	}
}

// The name of a link is one that the module saves, and the one of its file is not. The person hears of it.
func TestCaptureNamesALinkToAFileWithAnotherName(t *testing.T) {
	app := filepath.Join(t.TempDir(), "app")
	writeSettings(t, app, "settings.lua", "keys.lua##os.Linux", "notes.txt")
	linkSettings(t, "keys.lua##os.Linux", filepath.Join(app, "keys.lua"))
	linkSettings(t, "notes.txt", filepath.Join(app, "more.txt"))
	mod := &modules.Module{ID: "apps.demo", DisplayName: "Demo",
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: app, Dest: "app", IncludeGlobs: []string{"*.lua"}}}},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: app}},
	}
	saved, _ := savedSettings(t, mod)
	wantSettings(t, saved, "app/settings.lua")
	legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, t.TempDir(), false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := legacy.modules[0]; len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], " app/keys.lua of Demo") {
		t.Errorf("result = %+v, want one warning for app/keys.lua", got)
	}
}
