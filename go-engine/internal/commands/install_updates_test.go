// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// fakeStates is a package manager that knows only its local list. Anything else that a dry run
// asked of it would end the test.
type fakeStates struct {
	driver.Driver
	states map[string]driver.AppState
	err    error
}

func (f fakeStates) States(context.Context) (map[string]driver.AppState, error) {
	return f.states, f.err
}

// updating is an invented computer whose apps get updates.
type updating struct {
	goos          string
	administrator bool
	listed        []arp.Entry
	managers      map[string]driver.Driver
	catalog       map[string]*modules.Module
	running       []string
	noProcesses   bool // the list of processes cannot be read
	save          string
	programs      *programs
}

func (u updating) use(t *testing.T) *saves.Store {
	t.Helper()
	goos, rights, listed, manager, catalog, processesOf, kept := hostOSFn, hasAdministratorRightsFn, readARPInventoryFn, updateDriverFn, loadModuleCatalogFn, settingProcesses, keptSavesFn
	t.Cleanup(func() {
		hostOSFn, hasAdministratorRightsFn, readARPInventoryFn, updateDriverFn, loadModuleCatalogFn, settingProcesses, keptSavesFn = goos, rights, listed, manager, catalog, processesOf, kept
	})
	hostOSFn = func() string { return u.goos }
	hasAdministratorRightsFn = func() bool { return u.administrator }
	readARPInventoryFn = func() []arp.Entry { return u.listed }
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) { return u.catalog, nil }
	settingProcesses = processes(u.running...)
	if u.noProcesses {
		settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return nil, errors.New("no list") })
	}
	updateDriverFn = func(_, name string) (driver.Driver, error) {
		if fake := u.managers[name]; fake != nil {
			return fake, nil
		}
		return fakeStates{}, nil
	}
	withPackageManagerLock(t, filepath.Join(t.TempDir(), "endstate", "package-managers.lock"))
	if u.programs == nil {
		u.programs = newPrograms()
	}
	u.programs.use(t)
	store := saves.New(filepath.Join(t.TempDir(), "saves"))
	keptSavesFn = func() *saves.Store { return store }
	if u.save != "" {
		folder := t.TempDir()
		write(t, filepath.Join(folder, "manifest.jsonc"), u.save)
		if _, err := store.Add(saves.List{}, saves.NewSave{Kind: saves.ByHand, At: time.Unix(0, 0), File: zipFolder(t, folder)}, saves.Notes{}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func write(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func seenUpdates(t *testing.T, rows ...AvailableUpdate) string {
	t.Helper()
	text, _ := json.Marshal(map[string]any{"updates": rows})
	return write(t, filepath.Join(t.TempDir(), "rows.json"), string(text))
}

func dryRun(t *testing.T, rows ...AvailableUpdate) InstallUpdatesResult {
	t.Helper()
	data, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: seenUpdates(t, rows...), DryRun: true})
	if cmdErr != nil {
		t.Fatalf("the dry run failed: %+v", cmdErr)
	}
	return data.(InstallUpdatesResult)
}

func notes(change func(*AvailableUpdate)) AvailableUpdate {
	row := AvailableUpdate{Source: "winget", Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0", Listed: &ListedApp{ID: `ARP\User\X64\ExampleNotes`, Version: "2.5.0"}}
	if change != nil {
		change(&row)
	}
	return row
}

func tool(change func(*AvailableUpdate)) AvailableUpdate {
	row := AvailableUpdate{Source: "chocolatey", Ref: "example-tool", Version: "1.4", Available: "1.5.0"}
	if change != nil {
		change(&row)
	}
	return row
}

func draw(change func(*AvailableUpdate)) AvailableUpdate {
	row := AvailableUpdate{Source: "flatpak", Ref: "org.example.Draw", Version: "4.1", Available: "4.2"}
	if change != nil {
		change(&row)
	}
	return row
}

func cask(change func(*AvailableUpdate)) AvailableUpdate {
	row := AvailableUpdate{Source: "brew", Ref: "cask:player", Name: "Example Player", Version: "3.0", Available: "3.1"}
	if change != nil {
		change(&row)
	}
	return row
}

func mac(player driver.AppState) updating {
	return updating{goos: "darwin", managers: map[string]driver.Driver{"brew": fakeStates{states: map[string]driver.AppState{"cask:player": player}}}}
}

// Homebrew ends an open app before it updates it, and the work in it that is not saved is gone.
func TestInstallUpdates_AnOpenAppOfAMac(t *testing.T) {
	for name, test := range map[string]struct {
		state             driver.AppState
		want, permission  string
		canRetry, message bool
	}{
		"open":                {driver.AppState{Open: true, OpenKnown: true}, "skipped app_open", "not_needed", true, true},
		"closed":              {driver.AppState{OpenKnown: true}, "to_update", "not_needed", false, false},
		"nobody knows":        {driver.AppState{}, "to_update", "not_needed", false, true},
		"it has an installer": {driver.AppState{OpenKnown: true, NeedsPermission: true}, "to_update", "needed", false, false},
		"nobody can type":     {driver.AppState{OpenKnown: true, NeedsPermission: true, NoPermission: true}, "failed needs_administrator", "needed", false, true},
		"it has a service":    {driver.AppState{OpenKnown: true, MayNeedPermission: true}, "to_update", "unknown", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			test.state.Versions = []string{"3.0"}
			mac(test.state).use(t)
			app := dryRun(t, cask(nil)).Apps[0]
			if got := strings.TrimSpace(app.Status + " " + app.Reason); got != test.want || app.Permission != test.permission || app.CanRetry != test.canRetry || (app.Message != "") != test.message {
				t.Errorf("%+v", app)
			}
		})
	}
}

func installed(ref string, versions ...string) driver.Driver {
	if len(versions) == 0 {
		return fakeStates{states: map[string]driver.AppState{}}
	}
	return fakeStates{states: map[string]driver.AppState{ref: {Name: "Example Label", Versions: versions}}}
}

var notesEntry = arp.Entry{LocalIdentifier: `ARP\User\X64\ExampleNotes`, Key: "ExampleNotes", Publisher: "Example", DisplayName: "Example Notes 2", DisplayVersion: "2.5.0"}

func windowsSave(app string) string {
	return `{"version": 1, "name": "computer", "apps": [` + app + `]}`
}

func TestInstallUpdates_WhatADryRunSaysOfOneApp(t *testing.T) {
	windows := func(change func(*updating)) updating {
		computer := updating{goos: "windows", listed: []arp.Entry{notesEntry}, managers: map[string]driver.Driver{"chocolatey": installed("example-tool", "1.4.0")}}
		if change != nil {
			change(&computer)
		}
		return computer
	}
	linux := func(versions ...string) updating {
		return updating{goos: "linux", managers: map[string]driver.Driver{"flatpak": installed("org.example.draw", versions...)}}
	}
	heldNotes := windowsSave(`{"id": "notes", "refs": {"windows": "example.notes"}, "version": "2.5.0"}`)
	for name, test := range map[string]struct {
		computer updating
		row      AvailableUpdate
		want     string
	}{
		"Winget": {windows(nil), notes(nil), "to_update"},
		"Winget, another text for the version": {windows(func(u *updating) {
			u.listed = []arp.Entry{{LocalIdentifier: `ARP\User\X64\ExampleNotes`, DisplayVersion: "2.5.0.1234"}}
		}), notes(nil), "to_update"},
		"Winget, the entry is gone": {windows(func(u *updating) { u.listed = nil }), notes(nil), "to_update"},
		"Winget, the new version is there": {windows(func(u *updating) {
			u.listed = []arp.Entry{{LocalIdentifier: `ARP\User\X64\ExampleNotes`, DisplayVersion: "2.6.0"}}
		}), notes(nil), "to_update"},
		"Winget names no version": {windows(nil), notes(func(u *AvailableUpdate) { u.Available = "" }), "skipped new_version_unknown"},
		"held in the save":        {windows(func(u *updating) { u.save = heldNotes }), notes(nil), "skipped held_in_save"},
		"in the save, and not held": {windows(func(u *updating) {
			u.save = windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}, "seenVersion": "2.5.0"}`)
		}), notes(nil), "to_update"},
		"another source holds the same name": {windows(func(u *updating) {
			u.save = windowsSave(`{"id": "tool", "driver": "chocolatey", "refs": {"windows": "Example.Notes"}, "version": "2.5.0"}`)
		}), notes(nil), "to_update"},
		"a Chocolatey package held in the save": {windows(func(u *updating) {
			u.save = windowsSave(`{"id": "tool", "driver": "chocolatey", "refs": {"windows": "example-tool"}, "version": "1.4"}`)
		}), tool(nil), "skipped held_in_save"},
		"held by the package manager": {windows(nil), tool(func(u *AvailableUpdate) { u.Held = true }), "skipped held_by_package_manager"},
		"Endstate":                    {windows(nil), notes(func(u *AvailableUpdate) { u.Ref = "substratesystems.endstate" }), "skipped endstate_itself"},
		"App Installer":               {windows(nil), notes(func(u *AvailableUpdate) { u.Ref = "microsoft.appinstaller" }), "skipped package_manager_itself"},
		"the Store":                   {windows(nil), notes(func(u *AvailableUpdate) { u.Source = "msstore" }), "skipped not_supported"},
		"Nix":                         {linux(), notes(func(u *AvailableUpdate) { u.Source = "nix" }), "skipped not_supported"},
		"Winget on Linux":             {linux(), notes(nil), "skipped not_supported"},
		"Homebrew on Windows":         {windows(nil), cask(nil), "skipped not_supported"},

		"Chocolatey, the same version in another text": {windows(nil), tool(nil), "to_update"},
		"Chocolatey, the offered version":              {windows(func(u *updating) { u.managers["chocolatey"] = installed("example-tool", "1.5") }), tool(nil), "present already_current"},
		"Chocolatey, a third version":                  {windows(func(u *updating) { u.managers["chocolatey"] = installed("example-tool", "1.4.9") }), tool(nil), "skipped version_changed"},
		"Chocolatey, gone":                             {windows(func(u *updating) { u.managers["chocolatey"] = installed("example-tool") }), tool(nil), "skipped not_installed"},
		"Chocolatey, no readable version":              {windows(func(u *updating) { u.managers["chocolatey"] = installed("example-tool", "") }), tool(nil), "to_update"},
		"Chocolatey is gone":                           {windows(func(u *updating) { u.managers["chocolatey"] = fakeStates{err: fmt.Errorf("no: %w", exec.ErrNotFound)} }), tool(nil), "failed not_available"},
		"Chocolatey has a list that nobody can read":   {windows(func(u *updating) { u.managers["chocolatey"] = fakeStates{err: errors.New("no")} }), tool(nil), "to_update"},

		"Flatpak":                             {linux("4.1"), draw(nil), "to_update"},
		"Flatpak, the offered version":        {linux("4.2"), draw(nil), "present already_current"},
		"Flatpak, one of two copies is old":   {linux("4.2", "4.1"), draw(nil), "to_update"},
		"Flatpak, a third version":            {linux("4.1.5"), draw(nil), "to_update"},
		"Flatpak, a new build of one version": {linux("4.1"), draw(func(u *AvailableUpdate) { u.Available = "4.1" }), "to_update"},
		"Flatpak names no version":            {linux(""), draw(func(u *AvailableUpdate) { u.Version, u.Available = "", "" }), "to_update"},
		"Flatpak with a version in the save": {updating{goos: "linux", managers: map[string]driver.Driver{"flatpak": installed("org.example.draw", "4.1")},
			save: windowsSave(`{"id": "draw", "driver": "flatpak", "refs": {"linux": "org.example.Draw"}, "version": "4.1"}`)}, draw(nil), "to_update"},
		"Flatpak, gone": {linux(), draw(nil), "skipped not_installed"},

		"Homebrew":                   {mac(driver.AppState{Versions: []string{"3.0"}, OpenKnown: true}), cask(nil), "to_update"},
		"Homebrew, the offered one":  {mac(driver.AppState{Versions: []string{"3.1"}, OpenKnown: true}), cask(nil), "present already_current"},
		"Homebrew, a third version":  {mac(driver.AppState{Versions: []string{"3.0.5"}, OpenKnown: true}), cask(nil), "skipped version_changed"},
		"Homebrew, a pinned package": {mac(driver.AppState{Versions: []string{"3.0"}, OpenKnown: true}), cask(func(u *AvailableUpdate) { u.Held = true }), "skipped held_by_package_manager"},
		"Homebrew is gone":           {updating{goos: "darwin", managers: map[string]driver.Driver{"brew": fakeStates{err: exec.ErrNotFound}}}, cask(nil), "failed not_available"},
		"Homebrew, held in the save": {func() updating {
			computer := mac(driver.AppState{Versions: []string{"3.0"}, OpenKnown: true})
			computer.save = `{"version": 1, "name": "computer", "apps": [{"id": "player", "driver": "brew", "refs": {"darwin": "cask:player"}, "version": "3.0"}]}`
			return computer
		}(), cask(nil), "skipped held_in_save"},
	} {
		t.Run(name, func(t *testing.T) {
			test.computer.use(t)
			result := dryRun(t, test.row)
			app := result.Apps[0]
			if got := strings.TrimSpace(app.Status + " " + app.Reason); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
			if said := app.Message != ""; said != (test.computer.goos == "windows" && app.Status == updateToDo) {
				t.Errorf("message = %q", app.Message)
			}
			if app.Newest != (test.row.Source == "flatpak") || app.CanRetry || app.Version != test.row.Version || app.Available != test.row.Available {
				t.Errorf("row = %+v", app)
			}
			if wantSave := test.computer.save == ""; (result.Save != nil) != wantSave || wantSave && !reflect.DeepEqual(*result.Save, RunSave{Status: "no_save"}) {
				t.Errorf("save = %+v", result.Save)
			}
		})
	}
}

func TestInstallUpdates_OrderAndPermission(t *testing.T) {
	entries := []arp.Entry{notesEntry, {LocalIdentifier: `ARP\Machine\X86\Mixer`, Key: "Mixer", Publisher: "Example"}}
	rows := []AvailableUpdate{
		{Source: "chocolatey", Ref: "chocolatey", Version: "2.0", Available: "2.1"},
		notes(nil),
		{Source: "winget", Ref: "Example.Unknown", Version: "1", Available: "2"},
		{Source: "winget", Ref: "Example.Mixer", Version: "1", Available: "2"}, // found through the save
		tool(nil),
		tool(func(u *AvailableUpdate) { u.Ref, u.Held = "held-tool", true }),
	}
	states := fakeStates{states: map[string]driver.AppState{"chocolatey": {Versions: []string{"2.0"}}, "example-tool": {Versions: []string{"1.4"}}}}
	computer := updating{
		goos: "windows", listed: entries, managers: map[string]driver.Driver{"chocolatey": states},
		save: windowsSave(`{"id": "mixer", "refs": {"windows": "Example.Mixer"}, "displayName": "Example Mixer", "fingerprint": {"key": "mixer", "publisher": "Example"}}`),
	}
	show := func(result InstallUpdatesResult) (all []string) {
		for _, app := range result.Apps {
			all = append(all, fmt.Sprintf("%s %s %d", app.Ref, app.Permission, app.Ask))
		}
		return all
	}
	computer.use(t)
	result := dryRun(t, rows...)
	want := []string{"Example.Mixer needed 1", "example-tool needed 2", "held-tool needed 0", "Example.Unknown unknown 3", "Example.Notes not_needed 0", "chocolatey needed 4"}
	if got := show(result); !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if result.Apps[0].Name != "Example Mixer" {
		t.Errorf("the name of the save is missing: %+v", result.Apps[0])
	}
	asks := []PermissionAsk{
		{1, false, []AppName{{"winget", "Example.Mixer"}}, ""}, {2, true, []AppName{{"chocolatey", "example-tool"}}, ""},
		{3, false, []AppName{{"winget", "Example.Unknown"}}, ""}, {4, true, []AppName{{"chocolatey", "chocolatey"}}, ""},
	}
	if !reflect.DeepEqual(result.Permission.Asks, asks) {
		t.Errorf("asks = %+v, want %+v", result.Permission.Asks, asks)
	}
	if want := (InstallUpdatesSummary{Total: 6, ToUpdate: 5, Skipped: 1}); result.Summary != want {
		t.Errorf("summary = %+v, want %+v", result.Summary, want)
	}

	computer.administrator = true
	computer.use(t)
	result = dryRun(t, rows...)
	if got := show(result); len(result.Permission.Asks) != 0 || strings.Contains(strings.Join(got, ","), " needed") || got[len(got)-1] != "chocolatey not_needed 0" {
		t.Errorf("with the rights: %q, asks %+v", got, result.Permission.Asks)
	}
	if text, _ := json.Marshal(result.Permission); string(text) != `{"asks":[]}` {
		t.Errorf("no window is %s", text)
	}
}

func TestInstallUpdates_OpenApps(t *testing.T) {
	yes, no := true, false
	icon := func(value string) []arp.Entry {
		entry := notesEntry
		entry.DisplayIcon = value
		return []arp.Entry{entry}
	}
	running := func(path string) *programs {
		p := newPrograms()
		p.start(1, path)
		return p
	}
	catalog := map[string]*modules.Module{"apps.notes": {ID: "apps.notes", Matches: modules.MatchCriteria{Winget: []string{"Example.Notes"}, Exe: []string{"notes*.exe"}}}}
	for name, test := range map[string]struct {
		computer updating
		row      AvailableUpdate
		want     *bool
		status   string
	}{
		"the module knows the program":  {updating{goos: "windows", catalog: catalog, running: []string{"Notes64.exe"}}, notes(nil), &yes, "skipped app_open"},
		"the module wins over the list": {updating{goos: "windows", catalog: catalog, listed: icon(`C:\Example\helper.exe`), running: []string{"helper.exe"}}, notes(nil), &no, "to_update "},
		"the list knows the program":    {updating{goos: "windows", listed: icon(`"C:\Program Files\Example, Inc\Notes.exe",0`), running: []string{"notes.EXE"}}, notes(nil), &yes, "skipped app_open"},
		"closed":                        {updating{goos: "windows", listed: icon(`C:\Example\Notes.exe`), running: []string{"other.exe"}}, notes(nil), &no, "to_update "},
		"the list names a launcher":     {updating{goos: "windows", listed: icon(`C:\Example\Launcher.exe,0`), programs: running(`c:\example\app\Notes.exe`)}, notes(nil), nil, "to_update "},
		"its folder has a variable":     {updating{goos: "windows", listed: icon(`%ProgramFiles%\Example\Notes.exe`)}, notes(nil), nil, "to_update "},
		"its folder has a short name":   {updating{goos: "windows", listed: icon(`C:\PROGRA~1\Example\Notes.exe`)}, notes(nil), nil, "to_update "},
		"the icon has no folder":        {updating{goos: "windows", listed: icon(`Notes.exe`)}, notes(nil), nil, "to_update "},
		"a launcher with other slashes": {updating{goos: "windows", listed: icon(`C:/Example/Launcher.exe`), programs: running(`C:\Example\Notes.exe`)}, notes(nil), nil, "to_update "},
		"another folder has its name":   {updating{goos: "windows", listed: icon(`C:\Example\Launcher.exe`), programs: running(`C:\Example 2\Other.exe`)}, notes(nil), &no, "to_update "},
		"the list names an uninstaller": {updating{goos: "windows", listed: icon(`C:\Example\unins000.exe`)}, notes(nil), nil, "to_update "},
		"the list names an icon":        {updating{goos: "windows", listed: icon(`C:\Example\notes.ico`)}, notes(nil), nil, "to_update "},
		"the list names a stored setup": {updating{goos: "windows", listed: icon(`C:\ProgramData\Package Cache\{1}\Notes.exe`)}, notes(nil), nil, "to_update "},
		"nobody knows the program":      {updating{goos: "windows"}, notes(nil), nil, "to_update "},
		"nobody knows what runs":        {updating{goos: "windows", noProcesses: true, listed: icon(`C:\Example\Notes.exe`)}, notes(nil), nil, "to_update "},
		"an open Flatpak app": {updating{goos: "linux", managers: map[string]driver.Driver{"flatpak": fakeStates{states: map[string]driver.AppState{
			"org.example.draw": {Name: "Example Draw", Versions: []string{"4.1"}, Open: true, OpenKnown: true}}}}}, draw(nil), &yes, "to_update "},
	} {
		t.Run(name, func(t *testing.T) {
			test.computer.use(t)
			app := dryRun(t, test.row).Apps[0]
			if !reflect.DeepEqual(app.Open, test.want) || app.Status+" "+app.Reason != test.status {
				t.Errorf("row = %+v, open %v", app, app.Open)
			}
			message := ""
			if test.want == nil {
				message = "Endstate cannot tell whether Example Notes is open. Save your work and close it first."
			} else if app.Reason == "app_open" {
				message = "Example Notes is open. Close it, then try again."
			}
			if open := app.Reason == "app_open"; open != app.CanRetry || app.Message != message {
				t.Errorf("canRetry %v, message %q", app.CanRetry, app.Message)
			}
		})
	}
}

func TestInstallUpdates_TheFile(t *testing.T) {
	updating{goos: "windows"}.use(t)
	const row = `{"source":"winget","ref":"Example.Notes","version":"< 2.0","available":"2.0 beta 1","later":1}`
	const other = `{"source":"chocolatey","ref":"example-tool","version":"1","available":"2","held":true}`
	utf16LE := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(`{"updates":[` + row + `]}`)) {
		utf16LE = append(utf16LE, byte(unit), byte(unit>>8))
	}
	ref := func(ref string) string {
		text, _ := json.Marshal(map[string]any{"updates": []AvailableUpdate{{Source: "winget", Ref: ref, Version: "1", Available: "2"}}})
		return string(text)
	}
	choco := func(ref string) string {
		text, _ := json.Marshal(map[string]any{"updates": []AvailableUpdate{{Source: "chocolatey", Ref: ref, Version: "1", Available: "2"}}})
		return string(text)
	}
	version := func(source, version string) string {
		text, _ := json.Marshal(map[string]any{"updates": []AvailableUpdate{{Source: source, Ref: "Example.Notes", Version: "1", Available: version}}})
		return string(text)
	}
	for name, test := range map[string]struct {
		file, only string
		want       string // the names of the apps, or the code of the error
	}{
		"rows":                      {`{"updates":[` + row + `,` + other + `]}`, "", "example-tool Example.Notes"},
		"an answer of updates":      {`{"command":"updates","success":true,"data":{"count":1,"updates":[` + row + `]}}`, "", "Example.Notes"},
		"a mark at the start":       {"\xef\xbb\xbf" + `{"updates":[` + row + `]}`, "", "Example.Notes"},
		"Windows PowerShell":        {string(utf16LE), "", "Example.Notes"},
		"only one":                  {`{"updates":[` + row + `,` + other + `]}`, "winget:example.notes", "Example.Notes"},
		"only both":                 {`{"updates":[` + row + `,` + other + `]}`, "winget:Example.Notes, chocolatey:example-tool", "example-tool Example.Notes"},
		"only an unknown one":       {`{"updates":[` + row + `]}`, "winget:Example.Notes,winget:Example.Paint", "MANIFEST_VALIDATION_ERROR"},
		"only without a source":     {`{"updates":[` + row + `]}`, "Example.Notes", "MANIFEST_VALIDATION_ERROR"},
		"no JSON":                   {`{"updates":[`, "", "PLAN_PARSE_ERROR"},
		"no rows":                   {`{"updates":[]}`, "", "PLAN_PARSE_ERROR"},
		"another answer":            {`{"command":"scan","data":{"apps":[]}}`, "", "PLAN_PARSE_ERROR"},
		"one app twice":             {`{"updates":[` + row + `,` + strings.Replace(row, "Example.Notes", "example.notes", 1) + `]}`, "", "PLAN_PARSE_ERROR"},
		"no source":                 {`{"updates":[{"ref":"Example.Notes","version":"1","available":"2"}]}`, "", "PLAN_PARSE_ERROR"},
		"no ref":                    {ref(""), "", "PLAN_PARSE_ERROR"},
		"a ref with a space":        {ref("Example.Notes --all"), "", "PLAN_PARSE_ERROR"},
		"a ref that is an option":   {ref("--all"), "", "PLAN_PARSE_ERROR"},
		"every package":             {choco("All"), "", "PLAN_PARSE_ERROR"},
		"two packages in one":       {choco("example-tool;other"), "", "PLAN_PARSE_ERROR"},
		"all as a part of a name":   {choco("all-in-one"), "", "all-in-one"},
		"a ref with a quote":        {ref(`Example"Notes`), "", "PLAN_PARSE_ERROR"},
		"a ref with a new line":     {ref("Example\nNotes"), "", "PLAN_PARSE_ERROR"},
		"a version as an option":    {version("winget", "--force"), "", "PLAN_PARSE_ERROR"},
		"an option after a space":   {version("winget", " --force"), "", "PLAN_PARSE_ERROR"},
		"a version with a quote":    {version("winget", `2" --force "`), "", "PLAN_PARSE_ERROR"},
		"a version with a space":    {version("chocolatey", "2 --force"), "", "PLAN_PARSE_ERROR"},
		"an option for Chocolatey":  {version("chocolatey", "--force"), "", "PLAN_PARSE_ERROR"},
		"a slash for Chocolatey":    {version("chocolatey", "/force"), "", "PLAN_PARSE_ERROR"},
		"a ref with a slash":        {`{"updates":[{"source":"chocolatey","ref":"/force","version":"1","available":"2"}]}`, "", "PLAN_PARSE_ERROR"},
		"an option for another one": {version("nix", "-f"), "", "PLAN_PARSE_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			path := write(t, filepath.Join(t.TempDir(), "seen.json"), test.file)
			data, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: path, Only: test.only, DryRun: true})
			got := ""
			if cmdErr != nil {
				got = string(cmdErr.Code)
			} else {
				var names []string
				for _, app := range data.(InstallUpdatesResult).Apps {
					names = append(names, app.Ref)
				}
				got = strings.Join(names, " ")
			}
			if got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
	for path, want := range map[string]envelope.ErrorCode{"": envelope.ErrManifestValidationError, filepath.Join(t.TempDir(), "none.json"): envelope.ErrPlanNotFound, t.TempDir(): envelope.ErrPlanParseError} {
		if _, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: path, DryRun: true}); cmdErr == nil || cmdErr.Code != want {
			t.Errorf("--from %q: %+v, want %s", path, cmdErr, want)
		}
	}
}

// Without the list of saves nobody knows which apps the person holds.
func TestInstallUpdates_ADamagedOrNewerListOfSaves(t *testing.T) {
	computer := updating{goos: "windows", save: windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}, "version": "2.5.0"}`)}
	for name, test := range map[string]struct {
		change func(folder string, names []string) error
		want   envelope.ErrorCode
	}{
		"damaged": {func(folder string, _ []string) error {
			return os.WriteFile(filepath.Join(folder, "index.json"), []byte("{"), 0o600)
		}, envelope.ErrManifestParseError},
		"missing": {func(folder string, _ []string) error { return os.Remove(filepath.Join(folder, "index.json")) }, envelope.ErrManifestParseError},
		"newer": {func(folder string, _ []string) error {
			return os.WriteFile(filepath.Join(folder, "index.json"), []byte(`{"schemaVersion":2,"revision":4,"saves":[]}`), 0o600)
		}, envelope.ErrSchemaIncompatible},
		"newer and not readable": {func(folder string, _ []string) error {
			return os.WriteFile(filepath.Join(folder, "index.json"), []byte(`{"schemaVersion":2,"saves":7}`), 0o600)
		}, envelope.ErrSchemaIncompatible},
		"the file of the save is gone": {func(folder string, names []string) error {
			i := slices.IndexFunc(names, func(name string) bool { return name != "index.json" })
			return os.Remove(filepath.Join(folder, names[i]))
		}, envelope.ErrManifestParseError},
	} {
		t.Run(name, func(t *testing.T) {
			store := computer.use(t)
			folder := store.Path(saves.File{})
			before := readTree(t, folder)
			if err := test.change(folder, slices.Collect(maps.Keys(before))); err != nil {
				t.Fatal(err)
			}
			_, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: seenUpdates(t, notes(nil)), DryRun: true})
			if cmdErr == nil || cmdErr.Code != test.want || cmdErr.Remediation == "" {
				t.Errorf("error = %+v, want %s", cmdErr, test.want)
			}
		})
	}
}

func TestInstallUpdates_ADryRunWritesNothing(t *testing.T) {
	store := updating{goos: "windows", save: windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}}`)}.use(t)
	home, _ := os.UserHomeDir()
	beforeSaves, beforeHome := readTree(t, store.Path(saves.File{})), readTree(t, home)
	dryRun(t, notes(nil), tool(nil))
	if fileExists(filepath.Dir(packageManagerLockPathFn())) {
		t.Error("the dry run used the lock")
	}
	if !reflect.DeepEqual(readTree(t, store.Path(saves.File{})), beforeSaves) || !reflect.DeepEqual(readTree(t, home), beforeHome) {
		t.Error("the dry run changed a file")
	}
}

func TestInstallUpdates_Events(t *testing.T) {
	updating{goos: "windows", listed: []arp.Entry{notesEntry}, managers: map[string]driver.Driver{"chocolatey": installed("example-tool", "1.5")}}.use(t)
	from := seenUpdates(t, notes(nil), tool(nil))
	raw := captureStderr(t, func() {
		if _, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: from, DryRun: true, Events: "jsonl"}); cmdErr != nil {
			t.Fatal(cmdErr)
		}
	})
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		event := readSample[sampleEvent](t, []byte(line))
		got = append(got, strings.TrimSpace(fmt.Sprint(event.Event, " ", event.Phase, event.Driver, " ", event.Status, " ", event.Success, event.Skipped, event.Failed)))
	}
	want := []string{"phase install-updates  0 0 0", "item chocolatey present 0 0 0", "item winget to_update 0 0 0", "summary install-updates  2 0 0"}
	if !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// A client that lost the answer has only the events, so the last one of an app says what its row says.
func TestInstallUpdates_TheEventSaysThatARestartIsNeeded(t *testing.T) {
	for _, restart := range []bool{false, true} {
		row := UpdatedApp{Source: "winget", Ref: "Example.Notes", Name: "Example Notes", Status: driver.StatusUpdated, RebootRequired: restart}
		raw := captureStderr(t, func() { emitUpdatedApp(events.NewEmitter("run", true), row) })
		event := readSample[sampleEvent](t, []byte(raw))
		if event.RebootRequired != restart || strings.Contains(raw, "rebootRequired") != restart {
			t.Errorf("restart %v gives %s", restart, raw)
		}
		if event.ID != row.Ref || event.Driver != row.Source || event.Status != row.Status || event.Name != row.Name {
			t.Errorf("the event does not name the app: %s", raw)
		}
	}
}
