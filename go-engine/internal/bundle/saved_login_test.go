// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	loginAddress = "http://ann:kite7@proxy:8080"
	loginSetting = `{"proxy":"` + loginAddress + `"}`
)

// editorModule has the settings file, the folder of snippets and the registry export of an editor.
func editorModule(dir string) *modules.Module {
	return &modules.Module{
		ID: "apps.kite-editor", DisplayName: "Kite Editor",
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{
			{Source: filepath.Join(dir, "settings.json"), Dest: "apps/kite-editor/settings.json", Optional: true},
			{Source: filepath.Join(dir, "snippets"), Dest: "apps/kite-editor/snippets", Optional: true},
			{Source: filepath.Join(dir, "options.reg"), Dest: "apps/kite-editor/options.reg", Optional: true},
		}},
		Restore: []modules.RestoreDef{
			{Type: "copy", Source: "./payload/apps/kite-editor/settings.json", Target: `%APPDATA%\Kite Editor\settings.json`, Optional: true},
			{Type: "copy", Source: "./payload/apps/kite-editor/snippets", Target: `%APPDATA%\Kite Editor\snippets`, Optional: true},
			{Type: "registry-import", Source: "./payload/apps/kite-editor/options.reg", Target: `HKCU\Software\Kite Editor`, Optional: true},
		},
	}
}

func wideText(text string) []byte { return encodeText(text, encodingUTF16LE) }

func TestASaveNamesTheSettingsWithALogin(t *testing.T) {
	const id = "apps.kite-editor"
	large := loginSetting + strings.Repeat(" ", maxSearchedFile)
	for name, test := range map[string]struct {
		files map[string][]byte
		want  []SavedLogin
	}{
		"a file":            {map[string][]byte{"settings.json": []byte(loginSetting)}, []SavedLogin{{ModuleID: id, Place: `%APPDATA%\Kite Editor\settings.json`, Files: 1}}},
		"a file in Unicode": {map[string][]byte{"settings.json": wideText(loginSetting)}, []SavedLogin{{ModuleID: id, Place: `%APPDATA%\Kite Editor\settings.json`, Files: 1}}},
		"a registry export": {map[string][]byte{"options.reg": wideText("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Kite Editor]\r\n\"Proxy\"=\"" + loginAddress + "\"\r\n")}, []SavedLogin{{ModuleID: id, Place: `HKCU\Software\Kite Editor`, Files: 1}}},
		"a text with variables in a registry export": {map[string][]byte{"options.reg": wideText(registryHead + "\"Proxy\"=hex(2):" + registryBytes16(loginAddress) + "\r\n")}, []SavedLogin{{ModuleID: id, Place: `HKCU\Software\Kite Editor`, Files: 1}}},
		"a list in a registry export":                {map[string][]byte{"options.reg": wideText(registryHead + "\"A\"=dword:00000001\r\n\"Environment\"=hex(7):" + registryBytes16("a=b", "set http_proxy="+loginAddress, "c=d", "") + "\r\n")}, []SavedLogin{{ModuleID: id, Place: `HKCU\Software\Kite Editor`, Files: 1}}},
		"a list without a login":                     {map[string][]byte{"options.reg": wideText(registryHead + "\"Environment\"=hex(7):" + registryBytes16("a=http://localhost", "b=c@d", "") + "\r\n")}, nil},
		"a file in a folder": {map[string][]byte{
			"snippets/a.txt": []byte("nothing"), "snippets/more/b.txt": []byte(loginAddress), "snippets/more/c.txt": []byte(loginAddress),
		}, []SavedLogin{{ModuleID: id, Place: `%APPDATA%\Kite Editor\snippets`, Files: 2}}},
		"a login behind the first part": {map[string][]byte{"settings.json": []byte(strings.Repeat(" ", maxSearchedFile-len(loginSetting)) + loginSetting)}, []SavedLogin{{ModuleID: id, Place: `%APPDATA%\Kite Editor\settings.json`, Files: 1}}},
		"a file over the limit":         {map[string][]byte{"settings.json": []byte(large)}, nil},
		"a binary file":                 {map[string][]byte{"settings.json": []byte("\x00" + loginSetting)}, nil},
		"plain settings":                {map[string][]byte{"settings.json": []byte(`{"proxy":"http://proxy:8080"}`)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir, app := t.TempDir(), t.TempDir()
			for file, content := range test.files {
				writeCaptureFile(t, filepath.Join(app, filepath.FromSlash(file)), content)
			}
			mod := editorModule(app)
			result, err := CreateCaptureBundle(testCaptureBundleRequest(t, dir, []*modules.Module{mod}, nil))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(result.Logins, test.want) {
				t.Errorf("logins = %+v, want %+v", result.Logins, test.want)
			}
			// Nothing is left out or changed because of it.
			saved := result.LegacyModules[0]
			if saved.Status != LegacyCaptureStatusCaptured || saved.Reason != "" || len(saved.Warnings) > 0 {
				t.Errorf("result = %+v", saved)
			}
			root := filepath.Dir(extractCaptureBundle(t, filepath.Join(dir, "capture.zip")))
			for file, content := range test.files {
				if got, err := os.ReadFile(filepath.Join(root, "configs", "kite-editor", filepath.FromSlash(file))); err != nil || !bytes.Equal(got, content) {
					t.Errorf("%s: the save has another content (%v)", file, err)
				}
			}
			// The save does not tell others where a login is.
			if metadata, err := os.ReadFile(filepath.Join(root, "metadata.json")); err != nil || strings.Contains(string(metadata), "login") {
				t.Errorf("metadata = %s (%v)", metadata, err)
			}
		})
	}
}

func TestASaveNamesALoginOfAConfigSet(t *testing.T) {
	dir, app := t.TempDir(), t.TempDir()
	plan := testGenerationCapturePlan(t, "apps.kite-paint", "main", app, false, false)
	writeCaptureFile(t, filepath.Join(app, "prefs.json"), []byte(loginSetting))
	result, err := CreateCaptureBundle(testCaptureBundleRequest(t, dir, []*modules.Module{plan.Module}, []ConfigSetCapturePlan{plan}))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ConfigCaptures) != 1 || len(result.Logins) != 1 {
		t.Fatalf("captures = %+v, logins = %+v", result.ConfigCaptures, result.Logins)
	}
	want := SavedLogin{ModuleID: "apps.kite-paint", Place: plan.Generation.Capture.Files[0].Dest, Files: 1}
	if result.Logins[0] != want {
		t.Errorf("login = %+v, want %+v", result.Logins[0], want)
	}
}

// An update keeps files that it does not read again. The save still has the login.
func TestAnUpdateNamesALoginThatStays(t *testing.T) {
	dir, app := t.TempDir(), t.TempDir()
	mod := editorModule(app)
	writeCaptureFile(t, mod.Capture.Files[0].Source, []byte(loginSetting))
	request := testCaptureBundleRequest(t, dir, []*modules.Module{mod}, nil)
	if _, err := CreateCaptureBundle(request); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mod.Capture.Files[0].Source); err != nil {
		t.Fatal(err)
	}
	request.Modules = nil
	request.Keep = &KeptSettings{Save: request.OutputPath, Catalog: map[string]*modules.Module{mod.ID: mod}, LeaveOut: true}
	result, err := CreateCaptureBundle(request)
	if err != nil {
		t.Fatal(err)
	}
	if want := []SavedLogin{{ModuleID: mod.ID, Place: `%APPDATA%\Kite Editor\settings.json`, Files: 1}}; !reflect.DeepEqual(result.Logins, want) {
		t.Errorf("logins = %+v, want %+v", result.Logins, want)
	}
}

// The look is at what others get: an address whose login is replaced has none any more.
func TestAShareNamesOnlyALoginThatIsStillThere(t *testing.T) {
	for text, holds := range map[string]bool{
		`{"proxy":"http://ann:kite7@proxy:8080"}`:                     false,
		`{"feed":"https://kites.test/a?token=a1b2c3d4e5"}`:            false,
		"{\"name\":\"caf\xe9\",\"proxy\":\"http://ann:kite7@proxy\"}": true, // no UTF-8, so nothing is redacted
	} {
		dir, app := t.TempDir(), t.TempDir()
		mod := editorModule(app)
		writeCaptureFile(t, mod.Capture.Files[0].Source, []byte(text))
		request := testCaptureBundleRequest(t, dir, []*modules.Module{mod}, nil)
		request.Share = true
		result, err := CreateCaptureBundle(request)
		if err != nil {
			t.Fatal(err)
		}
		if (len(result.Logins) == 1) != holds {
			t.Errorf("%q: logins = %+v, want one: %v", text, result.Logins, holds)
		}
	}
}

// The files after the limit of a save stay in it, and nobody looks at them.
func TestTheLookEndsAtTheLimitOfASave(t *testing.T) {
	dir := t.TempDir()
	for i := range 3 {
		writeCaptureFile(t, filepath.Join(dir, "configs", "kites", fmt.Sprintf("%d.txt", i)), []byte(loginAddress))
	}
	writeCaptureFile(t, filepath.Join(dir, "manifest.jsonc"), []byte(loginAddress))
	search := loginSearch{left: int64(2*len(loginAddress) + 1)}
	file, err := os.Create(filepath.Join(t.TempDir(), "save.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := createZipFromDirFile(dir, file, &search); err != nil {
		t.Fatal(err)
	}
	if len(search.found) != 2 || search.found[0] != "configs/kites/0.txt" || search.found[1] != "configs/kites/1.txt" {
		t.Errorf("found = %+v", search.found)
	}
	if names := zipEntryNames(t, file.Name()); len(names) != 4 {
		t.Errorf("the save has %q", names)
	}
}

// An update can keep a file as an entry of its own. Its name, and that of a folder above it, is not from the
// module, also when the module once had a place there.
func TestThePlaceOfALoginIsOneOfTheModule(t *testing.T) {
	kites := &modules.Module{ID: "apps.kites", Restore: []modules.RestoreDef{
		{Target: "~/.config/kites"}, {Target: "~/.config/kites/servers/"}, {Target: `%APPDATA%\Kites`},
	}}
	const name = "configs/earlier/kites/one.json"
	for target, want := range map[string]string{
		"~/.config/kites/servers/proxy.kites.test.json": "~/.config/kites/servers",
		"~/.config/kites/proxy.kites.test/a.json":       "~/.config/kites",
		`%APPDATA%\Kites\proxy.kites.test`:              `%APPDATA%\Kites`,
		"~/.config/kites":                               "~/.config/kites",
		"~/.config/kites-of-ann/a.json":                 "",
		"~/proxy.kites.test/a.json":                     "",
		"":                                              "",
	} {
		setup := &manifest.Manifest{Restore: []manifest.RestoreEntry{{FromModule: kites.ID, Source: "./" + name, Target: target}}}
		search := newLoginSearch(setup, nil, nil, &KeptSettings{Catalog: map[string]*modules.Module{kites.ID: kites}})
		search.found = []string{name}
		if got, want := search.owned(search.found), []SavedLogin{{ModuleID: kites.ID, Place: want, Files: 1}}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", target, got, want)
		}
	}
}

// A file that no entry and no module of the save names is one of no app. The files that Endstate itself writes
// are not looked at.
func TestTheLookKnowsWhoseAFileIs(t *testing.T) {
	setup := &manifest.Manifest{
		Restore:     []manifest.RestoreEntry{{Source: "./mine", Target: "~/a"}},
		HomeManager: &manifest.HomeManagerConfig{Config: `.\home\home.nix`},
	}
	kites := &modules.Module{ID: "apps.kites"}
	search := newLoginSearch(setup, nil, nil, &KeptSettings{Catalog: map[string]*modules.Module{kites.ID: kites}})
	for name, want := range map[string]*SavedLogin{
		"mine/a/b":             {},
		"home/home.nix":        {Home: true},
		"configs/kites/a.json": {ModuleID: kites.ID},
		"configs/other/a.json": nil,
		"home/other.nix":       nil,
		"manifest.jsonc":       nil,
		"metadata.json":        nil,
	} {
		owner, known := search.of(name)
		if known != (want != nil) || known && owner != *want {
			t.Errorf("%s belongs to %+v (%v), want %+v", name, owner, known, want)
		}
	}
}
