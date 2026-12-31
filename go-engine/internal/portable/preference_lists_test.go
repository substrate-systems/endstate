// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// preferencesOf writes each target of a module's single preferences as one line: the system,
// the format and the file, then the preference with its range or words, its group and its key.
func preferencesOf(m *modules.Module) []string {
	var lines []string
	for id, def := range m.PortableSettings {
		kind := def.Type
		if def.Minimum != nil || def.Maximum != nil {
			kind += " "
			if def.Minimum != nil {
				kind += fmt.Sprint(*def.Minimum)
			}
			kind += ".."
			if def.Maximum != nil {
				kind += fmt.Sprint(*def.Maximum)
			}
		}
		if len(def.Values) > 0 {
			kind += " " + strings.Join(def.Values, "|")
		}
		if def.With != "" {
			kind += " with " + def.With
		}
		for goos, target := range def.Targets {
			address := target.Key
			if target.Section != "" {
				address = "[" + target.Section + "] " + target.Key
			}
			if target.ActivateKey != "" {
				address += " while " + target.ActivateKey + "=" + target.ActivateValue
			}
			lines = append(lines, fmt.Sprintf("%s %s %s: %s: %s: %s",
				goos, target.Format, cmp.Or(target.File, target.RegistryKey, target.Handler), id, kind, address))
		}
	}
	return lines
}

// listedPreferences reads a list. A line that starts with a space is a preference, and it is in
// every place of the lines right above its block.
func listedPreferences(text string) []string {
	var lines, places []string
	inBlock := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		preference, found := strings.CutPrefix(line, "  ")
		if !found {
			if inBlock {
				places = nil
			}
			places, inBlock = append(places, line), false
			continue
		}
		inBlock = true
		for _, place := range places {
			lines = append(lines, place+": "+preference)
		}
	}
	return lines
}

// An app keeps an unknown key in its file and shows nothing of it, so a mistyped key passes a
// sample and also a run of the app. So each module has a list in testdata/preferences with
// every preference, its range or words, its file, its group and its key, compared one by one
// with the source of the app that its first lines name. A list that starts with "As shipped in
// Endstate 2.40.0" was not compared again: it only keeps what that release had. A new preference
// needs a second line there, and the test is red until then. Write it from the source, not from
// the module.
func TestEveryPreferenceIsTheOneOfItsList(t *testing.T) {
	catalog := shippedCatalog(t)
	lists, err := os.ReadDir(filepath.Join("testdata", "preferences"))
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range lists {
		// The catalogue leaves out a module that has a mistake.
		if m := catalog["apps."+strings.TrimSuffix(list.Name(), ".txt")]; m == nil || len(m.PortableSettings) == 0 {
			t.Errorf("%s: the catalogue has no such module with single preferences", list.Name())
		}
	}
	for id, m := range catalog {
		if len(m.PortableSettings) == 0 {
			continue
		}
		name := filepath.Join("testdata", "preferences", strings.TrimPrefix(id, "apps.")+".txt")
		text, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s has single preferences and no list. Write %s from the source of the app", id, name)
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(text), "# ") {
			t.Errorf("%s does not name its source", name)
		}
		module, list := preferencesOf(m), listedPreferences(string(text))
		slices.Sort(module)
		slices.Sort(list)
		if again := slices.Compact(slices.Clone(list)); len(again) != len(list) {
			t.Errorf("%s names a preference twice", name)
		}
		for _, line := range module {
			if !slices.Contains(list, line) {
				t.Errorf("%s: not in its list: %s", id, line)
			}
		}
		for _, line := range list {
			if !slices.Contains(module, line) {
				t.Errorf("%s: only in its list: %s", id, line)
			}
		}
	}
}

// The test above sees each kind of mistake in a module.
func TestAMistypedPreferenceIsNotInItsList(t *testing.T) {
	list := listedPreferences("# source\n\nwindows ini app.ini\nlinux ini app/app.ini\n  view.size: integer 1..9: [View] size\n\nlinux ini other.ini\n  view.word: choice a|b: word\n")
	low, high := int64(1), int64(9)
	size := func(windows, linux modules.SettingTarget, high *int64) modules.PortableSettingDef {
		return modules.PortableSettingDef{Type: "integer", Minimum: &low, Maximum: high,
			Targets: map[string]modules.SettingTarget{"windows": windows, "linux": linux}}
	}
	windows := modules.SettingTarget{Format: "ini", File: "app.ini", Section: "View", Key: "size"}
	linux := modules.SettingTarget{Format: "ini", File: "app/app.ini", Section: "View", Key: "size"}
	word := modules.PortableSettingDef{Type: "choice", Values: []string{"a", "b"},
		Targets: map[string]modules.SettingTarget{"linux": {Format: "ini", File: "other.ini", Key: "word"}}}
	key, group, file, ten := linux, linux, linux, int64(10)
	key.Key, group.Section, file.File = "Size", "Views", "app.ini"
	otherWord := word
	otherWord.Values = []string{"a", "c"}
	for name, tc := range map[string]struct {
		size, word modules.PortableSettingDef
		same       bool
	}{
		"as in the source": {size(windows, linux, &high), word, true},
		"another key":      {size(windows, key, &high), word, false},
		"another group":    {size(windows, group, &high), word, false},
		"another file":     {size(windows, file, &high), word, false},
		"another range":    {size(windows, linux, &ten), word, false},
		"no upper limit":   {size(windows, linux, nil), word, false},
		"another word":     {size(windows, linux, &high), otherWord, false},
	} {
		module := preferencesOf(&modules.Module{PortableSettings: map[string]modules.PortableSettingDef{"view.size": tc.size, "view.word": tc.word}})
		slices.Sort(module)
		slices.Sort(list)
		if slices.Equal(module, list) != tc.same {
			t.Errorf("%s: %v and %v", name, module, list)
		}
	}
}
