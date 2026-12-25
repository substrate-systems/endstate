// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	officeFile = ".config/libreoffice/4/user/registrymodifications.xcu"
	officeHead = `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + "\n"
	officeTail = "</oor:items>\n"
)

var officeApps = []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Office"}}}

// officeCatalog has a preference of each type. The settings file is below the HOME of
// the test, whatever the shell sets.
func officeCatalog(t *testing.T) Catalog {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", "")
	low, high := int64(0), int64(3)
	def := func(kind, group, key string) modules.PortableSettingDef {
		target := modules.SettingTarget{Format: modules.FormatLibreOffice, File: officeFile, Section: "/org.openoffice.Office." + group, Key: key}
		return modules.PortableSettingDef{Type: kind, Targets: map[string]modules.SettingTarget{"linux": target, "windows": target}}
	}
	move, direction, tips := def("boolean", "Calc/Input", "MoveSelection"), def("integer", "Calc/Input", "MoveSelectionDirection"), def("boolean", "Common/Misc", "ShowTipOfTheDay")
	direction.Minimum, direction.Maximum = &low, &high
	return Catalog{"apps.office": {
		ID: "apps.office", PortableSettingsRequireAppClosed: true,
		PortableSettings: map[string]modules.PortableSettingDef{"move": move, "direction": direction, "tips": tips},
		Platforms:        map[string]modules.PlatformVariant{"linux": {Install: &modules.PlatformInstall{Ref: "org.example.Office", Driver: "flatpak"}}},
	}}
}

func officeSettings(values ...string) (out []manifest.PortableSetting) {
	for i := 0; i < len(values); i += 2 {
		out = append(out, manifest.PortableSetting{AppID: "app", ModuleID: "apps.office", ID: values[i], SourceOS: "windows", Value: json.RawMessage(values[i+1])})
	}
	return out
}

func officeItem(group, key, value string) string {
	return `<item oor:path="/org.openoffice.Office.` + group + `"><prop oor:name="` + key + `" oor:op="fuse"><value>` + value + "</value></prop></item>\n"
}

func officeLeft(t *testing.T, home, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, officeFile))
	if want == "" && os.IsNotExist(err) {
		return
	}
	if err != nil || string(data) != want {
		t.Fatalf("left %q (%v)\nwant %q", data, err, want)
	}
}

// Each type is captured, written into a file that LibreOffice wrote, and undone
// to the same bytes. Everything else in the file stays, with either line end: a
// checkout on Windows can give the recorded file the other one.
func TestLibreOfficeValuesOfEachTypeAndTheWayBack(t *testing.T) {
	recorded, err := os.ReadFile("../configdoc/testdata/registrymodifications.xcu")
	if err != nil {
		t.Fatal(err)
	}
	real := strings.ReplaceAll(string(recorded), "\r\n", "\n")
	for name, end := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			// replace fails when the file has no such text, so no case checks nothing.
			replace := func(text, from, to string) string {
				t.Helper()
				from, to = strings.ReplaceAll(from, "\n", end), strings.ReplaceAll(to, "\n", end)
				if !strings.Contains(text, from) {
					t.Fatalf("the file has no %q", from)
				}
				return strings.Replace(text, from, to, 1)
			}
			catalog, home := officeCatalog(t), t.TempDir()
			before := replace(strings.ReplaceAll(real, "\n", end), officeTail,
				officeItem("Calc/Input", "MoveSelection", "true")+officeItem("Common/Misc", "ShowTipOfTheDay", "true")+officeTail)
			putSettings(t, home, officeFile, before)
			changes := applyAll(t, catalog, home, officeApps, officeSettings("move", "false", "direction", "2", "tips", "false"))
			want := replace(before, `"MoveSelection" oor:op="fuse"><value>true<`, `"MoveSelection" oor:op="fuse"><value>false<`)
			want = replace(want, `"ShowTipOfTheDay" oor:op="fuse"><value>true<`, `"ShowTipOfTheDay" oor:op="fuse"><value>false<`)
			want = replace(want, officeTail, officeItem("Calc/Input", "MoveSelectionDirection", "2")+officeTail)
			if after, err := os.ReadFile(filepath.Join(home, officeFile)); err != nil || string(after) != want {
				t.Fatalf("the write changed something else than the three values (%v)", err)
			}
			values, notes := catalog.Capture(home, "linux", officeApps, nil)
			got := map[string]string{}
			for _, v := range values {
				got[v.ID] = string(v.Value)
			}
			if len(notes) != 0 || len(got) != 3 || got["move"] != "false" || got["direction"] != "2" || got["tips"] != "false" {
				t.Fatalf("captured %v, notes %+v", got, notes)
			}
			undoAll(t, catalog, home, changes)
			officeLeft(t, home, before)
		})
	}
}

// Without a profile apply writes a file as LibreOffice writes it, and undo takes
// it away again. What LibreOffice put into it by then stays.
func TestLibreOfficeWithoutAProfile(t *testing.T) {
	catalog, home := officeCatalog(t), t.TempDir()
	settings := officeSettings("move", "false", "direction", "2")
	changes := applyAll(t, catalog, home, officeApps, settings)
	written := officeHead + officeItem("Calc/Input", "MoveSelection", "false") + officeItem("Calc/Input", "MoveSelectionDirection", "2") + officeTail
	officeLeft(t, home, written)
	undoAll(t, catalog, home, changes)
	officeLeft(t, home, "")

	changes = applyAll(t, catalog, home, officeApps, settings)
	own := officeItem("Common/Misc", "FirstRun", "false")
	// LibreOffice sorts the items when it writes.
	putSettings(t, home, officeFile, officeHead+officeItem("Calc/Input", "MoveSelection", "false")+own+officeItem("Calc/Input", "MoveSelectionDirection", "2")+officeTail)
	undoAll(t, catalog, home, changes)
	officeLeft(t, home, officeHead+own+officeTail)

	// Both values are gone already and nothing else came: the file goes too.
	changes = applyAll(t, catalog, home, officeApps, officeSettings("tips", "false"))
	officeLeft(t, home, officeHead+own+officeItem("Common/Misc", "ShowTipOfTheDay", "false")+officeTail)
	undoAll(t, catalog, home, changes)
	if err := os.Remove(filepath.Join(home, officeFile)); err != nil {
		t.Fatal(err)
	}
	changes = applyAll(t, catalog, home, officeApps, settings)
	putSettings(t, home, officeFile, officeHead+officeTail)
	undoAll(t, catalog, home, changes)
	officeLeft(t, home, "")
}

// One value that is not understood leaves all preferences of the app unread and
// unwritten. A value that is understood and not carried stays behind alone.
func TestLibreOfficeIsReadAsAWholeOrNotAtAll(t *testing.T) {
	move := officeItem("Calc/Input", "MoveSelection", "true")
	const direction = "MoveSelectionDirection"
	for name, tc := range map[string]struct {
		items string
		want  string // what capture says of "move" beside the one that is odd
		odd   string // and of the odd one
	}{
		"nothing odd":            {officeItem("Calc/Input", direction, "1"), "true", "1"},
		"a number out of bounds": {officeItem("Calc/Input", direction, "9"), "true", ReasonNotCarried},
		"no number":              {officeItem("Calc/Input", direction, "down"), ReasonUnreadable, ReasonUnreadable},
		"a number with a zero":   {officeItem("Calc/Input", direction, "01"), ReasonUnreadable, ReasonUnreadable},
		"a number with a plus":   {officeItem("Calc/Input", direction, "+1"), ReasonUnreadable, ReasonUnreadable},
		"a hexadecimal number":   {officeItem("Calc/Input", direction, "0x1"), ReasonUnreadable, ReasonUnreadable},
		"a space":                {officeItem("Calc/Input", direction, " 1"), ReasonUnreadable, ReasonUnreadable},
		"no text":                {officeItem("Calc/Input", direction, ""), ReasonUnreadable, ReasonUnreadable},
		"twice":                  {officeItem("Calc/Input", direction, "1") + officeItem("Calc/Input", direction, "1"), ReasonUnreadable, ReasonUnreadable},
		"another one twice":      {officeItem("X", "y", "1") + officeItem("X", "y", "1"), ReasonUnreadable, ReasonUnreadable},
		"finalized":              {strings.Replace(officeItem("Calc/Input", direction, "1"), ` oor:op=`, ` oor:finalized="true" oor:op=`, 1), ReasonUnreadable, ReasonUnreadable},
		"finalized elsewhere":    {strings.Replace(officeItem("X", "y", "1"), ` oor:op=`, ` oor:finalized="true" oor:op=`, 1), ReasonUnreadable, ReasonUnreadable},
		"typed":                  {strings.Replace(officeItem("Calc/Input", direction, "1"), ` oor:op=`, ` oor:type="xs:int" oor:op=`, 1), ReasonUnreadable, ReasonUnreadable},
		"nil":                    {strings.Replace(officeItem("Calc/Input", direction, "1"), "<value>1</value>", `<value xsi:nil="true"/>`, 1), ReasonUnreadable, ReasonUnreadable},
		"DOCTYPE":                {"<!DOCTYPE x>", ReasonUnreadable, ReasonUnreadable},
	} {
		catalog, home := officeCatalog(t), t.TempDir()
		content := officeHead + move + tc.items + officeTail
		putSettings(t, home, officeFile, content)
		values, notes := catalog.Capture(home, "linux", officeApps, nil)
		got := map[string]string{}
		for _, v := range values {
			got[v.ID] = string(v.Value)
		}
		for _, note := range notes {
			for _, id := range note.IDs {
				got[id] = note.Reason
			}
		}
		if got["move"] != tc.want || got["direction"] != tc.odd {
			t.Errorf("%s: captured %v", name, got)
		}
		result, change := catalog.Inspect(home, "linux", officeApps, officeSettings("move", "false")[0])
		if refused := tc.want == ReasonUnreadable; refused != (change == nil) || refused != (result.Reason == ReasonUnreadable) {
			t.Errorf("%s: plan gives %+v", name, result)
		}
		officeLeft(t, home, content)
	}
}

// The file broke, or the person chose another value, between apply and undo.
func TestLibreOfficeUndoStopsBeforeWhatItDoesNotKnow(t *testing.T) {
	for name, tc := range map[string]struct{ content, want string }{
		"another value": {officeHead + officeItem("Calc/Input", "MoveSelectionDirection", "3") + officeTail, "conflict"},
		"broken":        {officeHead, "open"},
		"twice":         {officeHead + strings.Repeat(officeItem("Calc/Input", "MoveSelectionDirection", "2"), 2) + officeTail, "open"},
	} {
		catalog, home := officeCatalog(t), t.TempDir()
		putSettings(t, home, officeFile, officeHead+officeTail)
		change := applyAll(t, catalog, home, officeApps, officeSettings("direction", "2"))[0]
		putSettings(t, home, officeFile, tc.content)
		err := catalog.Execute(home, "linux", change, true, false)
		got := "undone"
		if IsConflict(err) {
			got = "conflict"
		} else if err != nil {
			got = "open"
		}
		if got != tc.want {
			t.Errorf("%s: %s (%v), want %s", name, got, err, tc.want)
		}
		officeLeft(t, home, tc.content)
	}
	if got := string(configdoc.NewXCU()); got != officeHead+officeTail {
		t.Errorf("a new file is %q", got)
	}
}
