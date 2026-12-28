package bundle

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestConfigPathIncluded(t *testing.T) {
	cases := []struct {
		path  string
		globs []string
		want  bool
	}{
		{"tool.lua", nil, true},
		{"tool.lua", []string{"*.lua"}, true},
		{"deep/below/tool.lua", []string{"*.lua"}, true},
		{"Deep/TOOL.LUA", []string{"*.lua"}, true},
		{`deep\tool.lua`, []string{"*.lua"}, true},
		{"tool.lua.bak", []string{"*.lua"}, false},
		{"tool.lua~", []string{"*.lua"}, false},
		{"tool.lua/token", []string{"*.lua"}, false}, // the folder has the name, the file has not
		{"token", []string{"*.lua"}, false},
		{"stylua.toml", []string{"*.lua", "stylua.toml"}, true},
		{"theme/classic.xml", []string{`theme\*.xml`}, true},
		{"theme/deep/classic.xml", []string{"theme/*.xml"}, false},
		{"other/classic.xml", []string{"theme/*.xml"}, false},
		{"other/theme/classic.xml", []string{"theme/*.xml"}, false},
		{"theme/deep/below/classic.xml", []string{"theme/**/*.xml"}, true},
		{"theme/classic.xml", []string{"theme/**/*.xml"}, true},
		{"deep/theme/classic.xml", []string{"**/theme/*.xml"}, true},
		{"theme/classic.xml", []string{"**/theme/*.xml"}, true},
		{"tool.lua", []string{"[", "*.lua"}, true}, // a malformed pattern lets nothing travel
		{"[", []string{"["}, false},
	}
	for _, c := range cases {
		if got := ConfigPathIncluded(c.path, c.globs); got != c.want {
			t.Errorf("ConfigPathIncluded(%q, %q) = %v, want %v", c.path, c.globs, got, c.want)
		}
	}
}

// The list belongs to one entry: another folder of the same module keeps its
// files, and a file that the module names itself needs no list.
var includeEntries = []modules.CaptureFile{
	{Source: "scripts", Dest: "apps/test/scripts", IncludeGlobs: []string{"*.lua"}},
	{Source: "themes", Dest: "apps/test/themes"},
	{Source: "single.ini", Dest: "apps/test/single.ini", IncludeGlobs: []string{"*.lua"}},
}

func TestCollectConfigFilesTakesOnlyTheNamedFilesOfAFolder(t *testing.T) {
	root, staging := t.TempDir(), t.TempDir()
	writeIncludeFixture(t, root)
	mod := &modules.Module{ID: "apps.test", Capture: &modules.CaptureDef{ExcludeGlobs: []string{"**/private.lua"}}}
	for _, entry := range includeEntries {
		entry.Source = filepath.Join(root, entry.Source)
		mod.Capture.Files = append(mod.Capture.Files, entry)
	}
	if _, _, err := CollectConfigFiles(mod, staging); err != nil {
		t.Fatal(err)
	}
	requireIncludedFiles(t, filepath.Join(staging, "configs", "test"))
}

func TestCollectConfigSetTakesOnlyTheNamedFilesOfAFolder(t *testing.T) {
	root, staging := t.TempDir(), t.TempDir()
	writeIncludeFixture(t, root)
	capture := &modules.CaptureDef{ExcludeGlobs: []string{"**/private.lua"}}
	for _, entry := range includeEntries {
		entry.Source, entry.Dest = "${instance.root}/"+entry.Source, entry.Source
		capture.Files = append(capture.Files, entry)
	}
	plan := testConfigSetCapturePlan(root, capture)
	if _, err := CollectConfigSet(plan, staging); err != nil {
		t.Fatal(err)
	}
	payloads, err := filepath.Glob(filepath.Join(staging, "configs", "*"))
	if err != nil || len(payloads) != 1 {
		t.Fatalf("payload folders %v (%v), want one", payloads, err)
	}
	requireIncludedFiles(t, payloads[0])
}

func writeIncludeFixture(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{
		"scripts/tool.lua", "scripts/deep/other.LUA", "scripts/private.lua",
		"scripts/token", "scripts/deep/tool.lua.bak", "scripts/deep/settings.hsh",
		"themes/dark.theme", "single.ini",
	} {
		writeCaptureFile(t, filepath.Join(root, filepath.FromSlash(name)), []byte(name))
	}
}

func requireIncludedFiles(t *testing.T, payload string) {
	t.Helper()
	var saved []string
	err := filepath.WalkDir(payload, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(payload, path)
			saved = append(saved, filepath.ToSlash(relative))
		}
		return err
	})
	want := []string{"scripts/deep/other.LUA", "scripts/tool.lua", "single.ini", "themes/dark.theme"}
	if slices.Sort(saved); err != nil || !slices.Equal(saved, want) {
		t.Errorf("saved %v (%v), want %v", saved, err, want)
	}
}

func TestCaptureFolderWithoutSavedFiles(t *testing.T) {
	for _, test := range []struct {
		name, file, reason         string
		optional, exclude, private bool
	}{
		{name: "required with no match", file: "draft.txt", reason: CaptureReasonNotFound},
		{name: "optional with no match", file: "draft.txt", optional: true, reason: CaptureReasonNotFound},
		{name: "excluded", file: "settings.lua", exclude: true, reason: CaptureReasonNotFound},
		{name: "withheld", file: "settings.lua", private: true, reason: CaptureReasonWithheld},
	} {
		t.Run(test.name, func(t *testing.T) {
			source, staging := t.TempDir(), t.TempDir()
			writeIncludeFile := filepath.Join(source, "sub", test.file)
			writeCaptureFile(t, writeIncludeFile, []byte("settings"))
			mod := &modules.Module{ID: "apps.example", Capture: &modules.CaptureDef{
				Files: []modules.CaptureFile{{Source: source, Dest: "scripts", IncludeGlobs: []string{"*.lua"}, Optional: test.optional}},
			}}
			if test.exclude {
				mod.Capture.ExcludeGlobs = []string{"*.lua"}
			}
			wantWithheld := 0
			if test.private {
				mod.Secrets = &modules.SecretsDef{Files: []string{writeIncludeFile}}
				wantWithheld = 1
			}
			paths, withheld, err := CollectConfigFiles(mod, staging)
			if err != nil || len(paths) != 0 || withheld != wantWithheld {
				t.Errorf("collected paths %v, withheld %d, error %v", paths, withheld, err)
			}
			if _, err := os.Stat(filepath.Join(staging, "configs", "example", "scripts")); !os.IsNotExist(err) {
				t.Errorf("the staging folder exists or could not be checked: %v", err)
			}
			legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, t.TempDir(), false, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := legacy.modules[0]
			if got.Status != LegacyCaptureStatusSkipped || got.Reason != test.reason || len(got.Paths) != 0 || got.SecretsExcluded != wantWithheld {
				t.Errorf("capture = %+v, want skipped with reason %s", got, test.reason)
			}
		})
	}
}

func TestCaptureFolderWhenNoneOfItsFilesCanBeRead(t *testing.T) {
	root := t.TempDir()
	writeSettings(t, root, "locked/no.lua", "other/settings.lua")
	open := openSettingsFile
	t.Cleanup(func() { openSettingsFile = open })
	openSettingsFile = func(name string) (*os.File, error) {
		if filepath.Base(name) == "no.lua" {
			return nil, fs.ErrPermission
		}
		return open(name)
	}
	staging := t.TempDir()
	mod := demoModule([]modules.CaptureFile{
		{Source: filepath.Join(root, "locked"), Dest: "locked", Optional: true},
		{Source: filepath.Join(root, "other"), Dest: "other"},
	}, nil, nil)
	mod.Restore = []modules.RestoreDef{
		{Type: "copy", Source: "./payload/apps/demo/locked", Target: filepath.Join(root, "locked"), Optional: true},
		{Type: "copy", Source: "./payload/apps/demo/other", Target: filepath.Join(root, "other")},
	}
	legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, staging, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := legacy.modules[0]
	if got.Status != LegacyCaptureStatusCaptured || got.Reason != CaptureReasonNotReadable ||
		!slices.Equal(got.Warnings, []string{"The save does not hold locked/no.lua of Demo, because " + whyUnreadable}) ||
		!slices.Equal(got.Paths, []string{"configs/demo/other"}) {
		t.Errorf("capture = %+v", got)
	}
	if len(legacy.restores) != 1 || legacy.restores[0].Source != "./configs/demo/other" {
		t.Errorf("restore entries = %+v", legacy.restores)
	}
	if _, err := os.Stat(filepath.Join(staging, "configs", "demo", "locked")); !os.IsNotExist(err) {
		t.Errorf("the staging folder exists or could not be checked: %v", err)
	}
}
