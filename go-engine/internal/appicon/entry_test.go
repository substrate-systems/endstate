// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
)

// lnk writes a start menu entry with an ID list, a name, its target on a local drive and its icon.
func lnk(target, icon string, index int32, wide bool) []byte {
	le := binary.LittleEndian
	text := func(s string) []byte {
		if !wide {
			return append([]byte(s), 0)
		}
		var out []byte
		for _, letter := range append(utf16.Encode([]rune(s)), 0) {
			out = le.AppendUint16(out, letter)
		}
		return out
	}
	flags := uint32(1 | 1<<2)
	if target != "" {
		flags |= 1 << 1
	}
	if icon != "" {
		flags |= 1 << 6
	}
	if wide {
		flags |= 1 << 7
	}
	data := make([]byte, 0x4C)
	le.PutUint32(data, 0x4C)
	copy(data[4:], "\x01\x14\x02\x00\x00\x00\x00\x00\xC0\x00\x00\x00\x00\x00\x00\x46")
	le.PutUint32(data[20:], flags)
	le.PutUint32(data[56:], uint32(index))
	data = append(data, 3, 0, 9, 9, 9) // the ID list
	if target != "" {
		header := 0x1C
		if wide {
			header = 0x24
		}
		info := make([]byte, header)
		le.PutUint32(info[4:], uint32(header))
		le.PutUint32(info[8:], 1)
		at := uint32(len(info))
		if wide { // the plain form lacks the letters that its code page does not have
			info = append(info, "C:\\?.exe\x00"...)
			le.PutUint32(info[28:], uint32(len(info)))
			info = append(info, text(target)...)
			le.PutUint32(info[32:], uint32(len(info)-2))
		} else {
			info = append(info, text(target)...)
		}
		le.PutUint32(info[16:], at)
		info = append(info, 0)
		le.PutUint32(info[24:], uint32(len(info)-1))
		le.PutUint32(info, uint32(len(info)))
		data = append(data, info...)
	}
	for _, s := range []string{"a comment", icon} {
		if s == "" {
			continue
		}
		data = le.AppendUint16(data, uint16(len(utf16.Encode([]rune(s)))))
		written := text(s)
		data = append(data, written[:len(written)-len(text(""))]...)
	}
	return data
}

func TestReadShortcut(t *testing.T) {
	for name, test := range map[string]struct {
		data         []byte
		target, icon string
	}{
		"plain":            {lnk(`C:\Notes\notes.exe`, `%ProgramFiles%\Notes\n.ico`, -3, false), `C:\Notes\notes.exe`, `%ProgramFiles%\Notes\n.ico,-3`},
		"wide":             {lnk(`C:\Nötes\nötes.exe`, `C:\Nötes\n.ico`, 0, true), `C:\Nötes\nötes.exe`, `C:\Nötes\n.ico,0`},
		"only a target":    {lnk(`C:\Notes\notes.exe`, "", 0, true), `C:\Notes\notes.exe`, ""},
		"only an icon":     {lnk("", `C:\Notes\n.ico`, 1, true), "", `C:\Notes\n.ico,1`},
		"an unknown page":  {lnk(`C:\Nötes\notes.exe`, "", 0, false), "", ""},
		"nothing":          {nil, "", ""},
		"another file":     {make([]byte, 200), "", ""},
		"neither of these": {lnk("", "", 0, true), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := readShortcut(test.data)
			if got.target != test.target || got.icon != test.icon || ok != (test.target+test.icon != "") {
				t.Errorf("got %+v %v", got, ok)
			}
		})
	}
	whole := lnk(`C:\Notes\notes.exe`, `C:\Notes\n.ico`, 0, true)
	for length := range whole { // a cut file, which must not end the engine
		readShortcut(whole[:length])
	}
}

func FuzzShortcut(f *testing.F) {
	f.Add(lnk(`C:\Notes\notes.exe`, `C:\Notes\n.ico`, 0, true))
	f.Add(lnk(`C:\Notes\notes.exe`, `C:\Notes\n.ico`, 0, false))
	f.Fuzz(func(_ *testing.T, data []byte) { readShortcut(data) })
}

func TestShortcutsBelowReadsTheFoldersOfTheStartMenu(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "Example"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"Notes.lnk":         lnk(`C:\Notes\notes.exe`, "", 0, true),
		"Example/Paint.LNK": lnk(`C:\Paint\paint.exe`, "", 0, true),
		"broken.lnk":        []byte("no entry"),
		"large.lnk":         append(lnk(`C:\Large\large.exe`, "", 0, true), make([]byte, maxShortcut)...),
		"page.url":          lnk(`C:\Page\page.exe`, "", 0, true),
	} {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	for _, link := range shortcutsBelow(folder) {
		names = append(names, link.name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"Notes", "Paint"}) {
		t.Errorf("read %q", names)
	}
}

func TestAStartMenuEntryIsOfTheProgram(t *testing.T) {
	t.Setenv("ProgramFiles", `C:\Program Files`)
	t.Setenv("SystemRoot", `C:\Windows`)
	links := []shortcut{
		{"Example Notes", `C:\Notes\notes.exe`, `C:\Notes\n.ico,0`},
		{"Start painting", `C:\Program Files\Paint\bin\paint.exe`, ""},
		{"Paint again", `C:\Program Files\Paint\bin\paint.exe`, ""},
		{"Uninstall Paint", `C:\Program Files\Paint\unins000.exe`, ""},
		{"Office Write", `C:\Program Files\Office\write.exe`, ""},
		{"Office Count", `C:\Program Files\Office\count.exe`, ""},
		{"Painting tools", `C:\Program Files\Painting\tools.exe`, ""},
		{"Remove it", `C:\Gone\remove-setup.exe`, ""},
	}
	for name, test := range map[string]struct {
		entry arp.Entry
		want  []string
	}{
		"its name without the version": {arp.Entry{DisplayName: "Example Notes 2.4 (x64)", DisplayVersion: "2.4"}, []string{`C:\Notes\n.ico,0`, `C:\Notes\notes.exe`}},
		"a program in its folder":      {arp.Entry{DisplayName: "Colours", InstallLocation: `"C:\Program Files\Paint\"`}, []string{`C:\Program Files\Paint\bin\paint.exe`}},
		"several programs":             {arp.Entry{DisplayName: "Office", InstallLocation: `C:\Program Files\Office`}, nil},
		"only what removes it":         {arp.Entry{DisplayName: "Other", InstallLocation: `C:\Gone`}, nil},
		"the folder of all programs":   {arp.Entry{DisplayName: "Other", InstallLocation: `C:\Program Files`}, nil},
		"the folder of Windows":        {arp.Entry{DisplayName: "Other", InstallLocation: `C:\Windows\System32`}, nil},
		"a whole drive":                {arp.Entry{DisplayName: "Other", InstallLocation: `C:\`}, nil},
		"another program":              {arp.Entry{DisplayName: "Example Notes Viewer"}, nil},
		"no name":                      {arp.Entry{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := linkedIcons(test.entry, links); !slices.Equal(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestTheProgramWithTheNameOfItsEntry(t *testing.T) {
	for name, test := range map[string]struct {
		title string
		files []string
		want  string
	}{
		"the whole name":            {"Example Notes 3.1", []string{"notes.exe", "ExampleNotes.exe"}, "ExampleNotes.exe"},
		"the last word":             {"Example Notes 3.1", []string{"notes.exe", "helper.exe", "notes.dll"}, "notes.exe"},
		"the first word":            {"VLC media player", []string{"vlc.exe", "vlc-cache-gen.exe"}, "vlc.exe"},
		"two that fit":              {"Example Notes", []string{"example.exe", "notes.exe"}, ""},
		"a setup":                   {"Notes Setup", []string{"setup.exe", "uninstall.exe"}, ""},
		"another program":           {"Example Notes", []string{"helper.exe"}, ""},
		"a sign that makes the app": {"Notes++", []string{"notes.exe", "notes++.exe"}, "notes++.exe"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := programNamed(arp.Entry{DisplayName: test.title}, test.files); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestPackedCode(t *testing.T) {
	for key, want := range map[string]string{
		"{12345678-9abc-def0-1234-56789abcdef0}":  "87654321CBA90FED21436587A9CBED0F",
		"{12345678-9ABC-DEF0-1234-56789ABCDEF0}x": "",
		"Notes_is1": "",
	} {
		if got := packedCode(key); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

func TestStoreLogoIsTheBestPictureOfTheApp(t *testing.T) {
	folder := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("AppxManifest.xml", []byte(`<?xml version="1.0" encoding="utf-8"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10">
  <Properties><Logo>Assets\Store.png</Logo></Properties>
  <Applications>
    <Application><uap:VisualElements AppListEntry="none" Square44x44Logo="Assets\Helper.png"/></Application>
    <Application><uap:VisualElements Square44x44Logo="Assets\Logo.png"/></Application>
  </Applications>
</Package>`))
	write("Assets/Store.png", pngBytes(t, drawn(50, 50)))
	write("Assets/Helper.png", pngBytes(t, drawn(20, 20)))
	check := func(side int) {
		t.Helper()
		icon, err := storeLogo(folder)
		if err != nil {
			t.Fatal(err)
		}
		wantDrawn(t, icon, side, side)
	}
	check(50)
	write("Assets/Logo.targetsize-32.png", pngBytes(t, drawn(32, 32)))
	check(32)
	write("Assets/Logo.scale-200.png", pngBytes(t, drawn(88, 88)))
	write("Assets/Logo.targetsize-256_contrast-black.png", pngBytes(t, drawn(24, 24)))
	write("Assets/Logo.targetsize-256_altform-lightunplated.png", pngBytes(t, drawn(24, 24)))
	write("Assets/LogoWide.scale-400.png", pngBytes(t, drawn(24, 24)))
	check(88)
}
