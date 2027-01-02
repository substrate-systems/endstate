// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var keyboardTiers = map[string]string{"keyboard": "windows-settings", "kde-key-repeat-delay": "desktop", "kde-key-repeat-rate": "desktop"}

// keyboardRoot writes each body to the place of its module.
func keyboardRoot(t *testing.T, bodies map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range bodies {
		dir := filepath.Join(root, "modules", keyboardTiers[name], name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// shippedKeyboard gives the shipped modules of the repeat of keys by their folder.
func shippedKeyboard(t *testing.T) map[string]string {
	t.Helper()
	bodies := map[string]string{}
	for name, tier := range keyboardTiers {
		body, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", tier, name, "module.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		bodies[name] = string(body)
	}
	return bodies
}

// Every entry of both tables, against even steps between the two ends that Windows documents.
func TestEveryStepOfTheKeyboardHasItsValueInPlasma(t *testing.T) {
	catalog, problems, err := GetCatalogWithDiagnostics(keyboardRoot(t, shippedKeyboard(t)))
	if err != nil || len(problems) != 0 {
		t.Fatalf("%v %v", problems, err)
	}
	speeds := []int64{
		3, 3, 4, 5, 6, 7, 8, 9, 10, 10, 11, 12, 13, 14, 15, 16,
		17, 18, 18, 19, 20, 21, 22, 23, 24, 25, 26, 26, 27, 28, 29, 30,
	}
	want := map[string]struct {
		steps        []int64
		start, usual int64
	}{"KeyboardDelay": {[]int64{250, 500, 750, 1000}, 1, 600}, "KeyboardSpeed": {speeds, 31, 25}}
	values := WindowsValues(catalog, PlatformLinux)
	if len(values) != 2 || len(WindowsValues(catalog, PlatformDarwin))+len(WindowsValues(catalog, PlatformWindows)) != 0 {
		t.Fatalf("values %+v", values)
	}
	for _, value := range values {
		table := want[value.From.ValueName]
		if len(value.From.Map) != len(table.steps) || *value.From.Default != table.usual {
			t.Errorf("%s: %+v", value.From.ValueName, value.From)
		}
		for step, number := range table.steps {
			to, start, ok := value.From.Convert("REG_SZ", strconv.Itoa(step))
			if !ok || to != number || start != (int64(step) == table.start) {
				t.Errorf("%s %d: %d %t %t, want %d", value.From.ValueName, step, to, start, ok, number)
			}
		}
		for _, saved := range [][2]string{{"REG_SZ", strconv.Itoa(len(table.steps))}, {"REG_SZ", "-1"}, {"REG_SZ", "1.5"}, {"REG_SZ", ""}, {"REG_DWORD", "1"}} {
			if _, _, ok := value.From.Convert(saved[0], saved[1]); ok {
				t.Errorf("%s takes %q", value.From.ValueName, saved)
			}
		}
	}
}

func TestACopyOfFromWindowsSharesNothing(t *testing.T) {
	start, usual := int64(1), int64(2)
	from := &FromWindowsDef{Start: &start, Default: &usual, Map: []FromWindowsValue{{From: 1, To: 2}}}
	clone := from.Clone()
	*clone.Start, *clone.Default, clone.Map[0].To = 9, 9, 9
	if *from.Start != 1 || *from.Default != 2 || from.Map[0].To != 2 || (*FromWindowsDef)(nil).Clone() != nil {
		t.Errorf("the original changed: %+v", from)
	}
}

func TestFromWindowsIsRefusedWithoutAProof(t *testing.T) {
	for name, change := range map[string][2]string{
		"another module":       {`"module": "windows-settings.keyboard"`, `"module": "windows-settings.mouse"`},
		"a value it saves not": {`"valueName": "KeyboardDelay"`, `"valueName": "InitialKeyboardIndicators"`},
		"another key":          {`"key": "HKCU\\Control Panel\\Keyboard"`, `"key": "HKCU\\Control Panel\\Mouse"`},
		"a value taken twice":  {`"valueName": "KeyboardDelay"`, `"valueName": "KeyboardSpeed"`},
		"a from twice":         {`{"from": 1, "to": 500}`, `{"from": 0, "to": 500}`},
		"a to out of bounds":   {`"to": 250`, `"to": 99`},
		"a default too high":   {`"default": 600`, `"default": 5001`},
		"no default":           {`"default": 600,`, ``},
		"no start":             {`"start": 1,`, ``},
		"a start not in map":   {`"start": 1,`, `"start": 4,`},
		"another type":         {`"valueType": "REG_SZ"`, `"valueType": "REG_BINARY"`},
	} {
		bodies := shippedKeyboard(t)
		changed := strings.Replace(bodies["kde-key-repeat-delay"], change[0], change[1], 1)
		if changed == bodies["kde-key-repeat-delay"] {
			t.Fatalf("%s: nothing changed", name)
		}
		bodies["kde-key-repeat-delay"] = changed
		catalog, problems, err := GetCatalogWithDiagnostics(keyboardRoot(t, bodies))
		if err != nil {
			t.Fatal(err)
		}
		if len(catalog) != 2 || !slices.ContainsFunc(problems, func(p CatalogDiagnostic) bool { return p.Code == DiagnosticInvalidFromWindows }) {
			t.Errorf("%s: %d modules, %v", name, len(catalog), problems)
		}
	}
}
