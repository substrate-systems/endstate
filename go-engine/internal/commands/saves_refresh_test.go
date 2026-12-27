// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// pc is an invented Windows computer: its apps, its package managers and its uninstall list. The
// commands read it as they read a real one.
type pc struct {
	savesComputer
	now      time.Time
	apps     []*pcApp
	fails    map[string]error // by source; uninstall_list as well
	details  string           // "none" when Winget does not say which entries a package has, and "no names" when it names none either
	programs *programs
	after    func() // when an update has ended
	asked    int    // how often somebody asked the package managers
}

type pcApp struct {
	source, ref, name, key, publisher, version string
	listed                                     string // the version in the uninstall list, when it is another text
	title                                      string // the name in the uninstall list, when it is another one
	outcome                                    driver.UpdateResult
}

// inTheList is the version that its uninstall entry has.
func (a *pcApp) inTheList() string { return cmp.Or(a.listed, a.version) }

func (a *pcApp) String() string { return a.source + " " + a.ref + " " + a.version }

func newPC(t *testing.T, apps ...*pcApp) *pc {
	t.Helper()
	c := &pc{savesComputer: newSavesComputer(t, "windows"), now: savesDay, apps: apps, fails: map[string]error{}, programs: newPrograms()}
	withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
	c.programs.use(t)
	records := chocolateyRecordsFn
	t.Cleanup(func() { chocolateyRecordsFn = records })
	chocolateyRecordsFn = c.records
	enumerate, list, listErr, now, manager, rights, observer := enumerateCapturePackagesFn, readARPInventoryFn, uninstallListErrorFn, savesNowFn, updateDriverFn, hasAdministratorRightsFn, settingProcesses
	t.Cleanup(func() {
		enumerateCapturePackagesFn, readARPInventoryFn, uninstallListErrorFn, savesNowFn, updateDriverFn, hasAdministratorRightsFn, settingProcesses = enumerate, list, listErr, now, manager, rights, observer
	})
	enumerateCapturePackagesFn = c.packages
	readARPInventoryFn = c.uninstallList
	uninstallListErrorFn = func() error { return c.fails["uninstall_list"] }
	savesNowFn = func() time.Time { return c.now }
	updateDriverFn = func(_, name string) (driver.Driver, error) {
		if name == "chocolatey" {
			return pcManagerWithList{pcManager{pc: c, source: name}}, nil
		}
		return pcManager{pc: c, source: name}, nil
	}
	hasAdministratorRightsFn = func() bool { return false }
	settingProcesses = processes()
	return c
}

// records are the packages in the folder of Chocolatey, which nobody has to ask.
func (c *pc) records() (packages []driver.InstalledPackage, err error) {
	if err := c.fails["chocolatey"]; err != nil {
		return nil, err
	}
	found, _, _ := c.packages(CaptureFlags{sources: captureSources{}, failures: map[string]string{}})
	c.asked--
	for _, app := range found {
		if app.Driver == "chocolatey" {
			packages = append(packages, app.Package)
		}
	}
	return packages, nil
}

func (c *pc) packages(flags CaptureFlags) (found []enumeratedCapturePackage, _ []CommandWarning, _ *envelope.Error) {
	c.asked++
	for _, source := range []string{"winget", "msstore", "chocolatey"} {
		flags.answered(source, c.fails[source])
	}
	for _, app := range c.apps {
		if app.source == "uninstall_list" || c.fails[app.source] != nil {
			continue
		}
		pkg := driver.InstalledPackage{Ref: app.ref, DisplayName: app.name, Version: app.version, Source: app.source, InventoryRelationshipKnown: true}
		manager := "winget"
		if app.source == "chocolatey" {
			pkg.Source, manager = "", "chocolatey"
		}
		if app.key != "" {
			pkg.InventoryLocalIdentifiers = []string{`ARP\Machine\X64\` + app.key}
		}
		if c.details != "" && manager == "winget" {
			pkg.InventoryRelationshipKnown, pkg.InventoryLocalIdentifiers = false, nil
			if c.details == "no names" {
				pkg.DisplayName = ""
			}
		}
		found = append(found, enumeratedCapturePackage{Driver: manager, Package: pkg})
	}
	return found, nil, nil
}

func (c *pc) uninstallList() []arp.Entry {
	entries := []arp.Entry{{Key: "ExampleUpdate", DisplayName: "Example Update"}} // without a publisher, it is no app
	for _, app := range c.apps {
		if app.key != "" && !slices.ContainsFunc(entries, func(e arp.Entry) bool { return e.Key == app.key && e.Publisher == app.publisher }) {
			entries = append(entries, arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + app.key, Key: app.key, DisplayName: cmp.Or(app.title, app.name), Publisher: app.publisher, DisplayVersion: app.inTheList(), DisplayIcon: app.key + ".exe"})
		}
	}
	return entries
}

type pcManager struct {
	driver.Driver
	*pc
	source string
}

// pcManagerWithList is Chocolatey, which has a list on the disk.
type pcManagerWithList struct{ pcManager }

func (m pcManagerWithList) States(context.Context) (map[string]driver.AppState, error) {
	states := map[string]driver.AppState{}
	for _, app := range m.apps {
		if app.source == m.source {
			states[strings.ToLower(app.ref)] = driver.AppState{Versions: []string{app.version}}
		}
	}
	return states, nil
}

func (m pcManager) find(ref string) *pcApp {
	at := slices.IndexFunc(m.apps, func(app *pcApp) bool { return app.source == m.source && strings.EqualFold(app.ref, ref) })
	if at < 0 {
		return nil
	}
	return m.apps[at]
}

func (m pcManager) Installed(_ context.Context, ref string) ([]string, error) {
	if app := m.find(ref); app != nil {
		return []string{app.version}, nil
	}
	return nil, nil
}

func (m pcManager) Update(_ context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	app := m.find(request.Ref)
	process := m.programs.start(os.Getpid(), `C:\Example\manager.exe`)
	request.Watch.Start(process)
	m.programs.end(process)
	request.Watch.End()
	if m.after != nil {
		defer m.after()
	}
	if app.outcome.Status != "" {
		return app.outcome, errors.New("a text of the package manager")
	}
	app.version = request.Version
	return driver.UpdateResult{Status: driver.StatusUpdated, Version: request.Version}, nil
}

func winApp(source, name, version string) *pcApp {
	app := &pcApp{source: source, ref: "Example." + name, name: "Example " + name, key: "Example" + name, publisher: name + " Ltd", version: version}
	switch source {
	case "uninstall_list":
		app.ref = app.key
	case "chocolatey":
		app.ref = "example-" + strings.ToLower(name)
	}
	return app
}

// byHand saves the computer as a person does: a capture first, and then saves keep.
func (c *pc) byHand(change func(*manifest.Manifest), leaveOut ...string) KeptFile {
	c.Helper()
	path, _ := seenCapture(c.T, CaptureFlags{Exclude: strings.Join(leaveOut, ",")})
	path = captureOutputPathForTest(path)
	changes := bundle.AppChanges{Record: map[string]json.RawMessage{"captured": json.RawMessage(fmt.Sprintf("%q", c.now.Format(time.RFC3339)))}}
	if change != nil {
		save, err := manifest.LoadManifestOrBundle(path)
		if err != nil {
			c.Fatal(err)
		}
		change(save)
		for _, app := range save.Apps {
			patch, _ := json.Marshal(map[string]any{"version": app.Version})
			if app.Version != "" {
				changes.Patch = append(changes.Patch, bundle.AppPatch{ID: app.ID, Patch: patch})
			}
		}
	}
	if err := bundle.ReplaceApps(path, path, changes); err != nil {
		c.Fatal(err)
	}
	kept := c.keep(path)
	c.later()
	return kept
}

func (c *pc) later() { c.now = c.now.Add(time.Minute) }

func (c *pc) switchOn(on bool) {
	c.Helper()
	if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
		c.Fatal(err)
	}
}

func (c *pc) refresh(flags SavesFlags) SavesRefresh {
	c.Helper()
	flags.Subcommand = "refresh"
	asked := c.asked
	answer, err := RunSaves(flags)
	if err != nil {
		c.Fatalf("refresh: %+v", err)
	}
	if flags.LocalOnly && c.asked > asked {
		c.Error("the local look asked a package manager")
	}
	result := *answer.(*SavesRefresh)
	c.checkLook(result)
	c.later()
	return result
}

// checkLook compares the answer with the list of saves: they have one look.
func (c *pc) checkLook(result SavesRefresh) {
	c.Helper()
	list := c.list()
	if result.Status == refreshNoSave || result.Status == refreshSwitchedOff {
		return
	}
	saved := result.Save
	result.Save = nil
	text, _ := json.Marshal(result)
	if string(list.LastLook) != string(text) {
		c.Errorf("lastLook = %s\nwant %s", list.LastLook, text)
	}
	if (saved != nil) != (result.Status == refreshSaved) || saved != nil && !reflect.DeepEqual(*saved, list.History[0]) {
		c.Errorf("%s: save = %+v, and the list begins with %+v", result.Status, saved, list.History[0])
	}
}

// has gives the apps of the newest save as "source ref version".
func (c *pc) has() []string { return appLines(c.newest()) }

func (c *pc) compared() []string {
	c.Helper()
	save, err := manifest.LoadManifestOrBundle(c.list().CompareWith.File)
	if err != nil {
		c.Fatal(err)
	}
	return appLines(save)
}

func appLines(save *manifest.Manifest) (lines []string) {
	for _, app := range keptContent(save).Apps {
		lines = append(lines, strings.TrimSpace(app.Source+" "+app.Ref+" "+app.Version))
	}
	slices.Sort(lines)
	return lines
}

func (c *pc) wantApps(what string, got []string, want ...string) {
	c.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		c.Errorf("%s has %q\nwant %q", what, got, want)
	}
}

func changeLines(changes []saves.Change) (lines []string) {
	for _, change := range changes {
		lines = append(lines, strings.Join(strings.Fields(change.Change+" "+change.Source+" "+change.Ref+" "+change.From+" > "+change.To), " "))
	}
	slices.Sort(lines)
	return lines
}

func waitingLines(result SavesRefresh) (lines []string) {
	for _, change := range result.NotSaved {
		lines = append(lines, change.Reason+": "+changeLines([]saves.Change{change.Change})[0])
	}
	slices.Sort(lines)
	return lines
}

func (c *pc) wantLines(what string, got []string, want ...string) {
	c.Helper()
	if slices.Sort(want); !slices.Equal(got, want) {
		c.Errorf("%s = %q\nwant %q", what, got, want)
	}
}

// scanChanges are the rows of scan with the save to compare with that are a change.
func (c *pc) scanChanges() (rows []string) {
	c.Helper()
	answer, err := RunScan(ScanFlags{Manifest: c.list().CompareWith.File})
	if err != nil {
		c.Fatalf("scan: %+v", err)
	}
	for _, row := range answer.(ScanResult).Apps {
		if row.Change != "same" && row.Change != "left_out" {
			rows = append(rows, row.Change+" "+row.Source+" "+row.Ref)
		}
	}
	slices.Sort(rows)
	return rows
}

func TestRefreshSavesNewAppsAndVersions(t *testing.T) {
	paint, notes, mixer, chess := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("chocolatey", "Mixer", "1.0"), winApp("uninstall_list", "Chess", "7")
	c := newPC(t, paint, notes, mixer, chess)

	if result := c.refresh(SavesFlags{}); result.Status != refreshNoSave || c.tree() != nil {
		t.Errorf("without a save: %+v, files %v", result, c.tree())
	}
	c.byHand(nil)
	c.wantApps("the save", c.has(), "winget Example.Paint 3.1", "winget Example.Notes 2.5", "chocolatey example-mixer 1.0", "uninstall_list ExampleChess 7")
	before := c.tree()
	paint.version = "3.2"
	if result := c.refresh(SavesFlags{}); result.Status != refreshSwitchedOff || !maps.Equal(c.tree(), before) {
		t.Errorf("the switch is off: %+v", result)
	}

	c.switchOn(true)
	viewer := winApp("winget", "Viewer", "1.0.2")
	c.apps = append(c.apps, viewer)
	chess.version, chess.key, chess.ref = "8", "ExampleChess8", "ExampleChess8"
	result := c.refresh(SavesFlags{})
	c.wantLines("changes", changeLines(result.Save.Changes), "moved winget Example.Paint 3.1 > 3.2", "new winget Example.Viewer > 1.0.2", "moved uninstall_list ExampleChess8 7 > 8")
	if result.Save.Kind != saves.Automatic || result.Save.Apps != 5 || result.LocalOnly || len(result.Sources) != 4 || !result.Save.CanUndo {
		t.Errorf("save = %+v, sources = %+v", result.Save, result.Sources)
	}
	c.wantApps("the save", c.has(), "winget Example.Paint 3.2", "winget Example.Notes 2.5", "chocolatey example-mixer 1.0", "uninstall_list ExampleChess8 8", "winget Example.Viewer 1.0.2")
	c.wantApps("the save to compare with", c.compared(), "winget Example.Paint 3.1", "winget Example.Notes 2.5", "chocolatey example-mixer 1.0", "uninstall_list ExampleChess 7")
	c.wantLines("unanswered", changeLines(c.list().Unanswered), changeLines(result.Save.Changes)...)

	for range 2 {
		if result := c.refresh(SavesFlags{}); result.Status != refreshUnchanged || len(result.NotSaved) > 0 {
			t.Errorf("the next day: %+v", result)
		}
	}
	if saved := len(c.list().History); saved != 2 {
		t.Errorf("%d saves", saved)
	}

	// A capture of this moment has the same apps, with every field.
	path, _ := seenCapture(t, CaptureFlags{})
	captured, err := manifest.LoadManifestOrBundle(captureOutputPathForTest(path))
	if err != nil {
		t.Fatal(err)
	}
	byID := func(apps []manifest.App) map[string]string {
		texts := map[string]string{}
		for _, app := range apps {
			texts[app.Refs["windows"]+app.DisplayName] = strings.Replace(savedLine(app), app.ID, "", 1)
		}
		return texts
	}
	if got, want := byID(c.newest().Apps), byID(captured.Apps); !maps.Equal(got, want) {
		t.Errorf("the save has  %v\na capture has %v", got, want)
	}
}

func TestRefreshSaysWhatWaits(t *testing.T) {
	paint, notes, chess, tool := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("uninstall_list", "Chess", "7"), winApp("chocolatey", "Tool", "1.4")
	music := winApp("winget", "Music", "1")
	music.publisher = "Example Studio"
	c := newPC(t, paint, notes, chess, tool, music)
	c.byHand(func(save *manifest.Manifest) {
		for i, app := range save.Apps {
			if app.Refs["windows"] == tool.ref {
				save.Apps[i].Version = "1.4"
			}
		}
	}, "example-music")
	c.switchOn(true)

	// The left-out app updates itself and gets another key: nobody can say that it is new.
	radio := winApp("uninstall_list", "Radio", "2")
	radio.publisher = music.publisher
	tool.version = "1.5"
	c.apps = []*pcApp{notes, tool, radio}
	first := c.now
	result := c.refresh(SavesFlags{})
	want := []string{
		"gone: gone winget Example.Paint 3.1 >", "gone: gone uninstall_list ExampleChess 7 >", "held: moved chocolatey example-tool 1.4 > 1.5",
		"may_be_left_out: new uninstall_list ExampleRadio > 2",
	}
	c.wantLines("notSaved", waitingLines(result), want...)
	if result.Status != refreshUnchanged || result.Save != nil {
		t.Errorf("%+v", result)
	}

	// It waits since the first look, and "Save them" does not take it in.
	notes.version = "2.6"
	result = c.refresh(SavesFlags{ByHand: true})
	c.wantLines("notSaved after Save them", waitingLines(result), want...)
	for _, change := range result.NotSaved {
		if !change.Since.Equal(first) {
			t.Errorf("%s waits since %v, want %v", change.Ref, change.Since, first)
		}
	}
	c.wantApps("the save", c.has(), "winget Example.Paint 3.1", "winget Example.Notes 2.6", "uninstall_list ExampleChess 7", "chocolatey example-tool 1.4")

	// A save by hand decides, and what waits later begins again.
	c.byHand(nil)
	c.apps = []*pcApp{tool, radio}
	if result = c.refresh(SavesFlags{}); len(result.NotSaved) != 1 || !result.NotSaved[0].Since.Equal(result.At) || result.NotSaved[0].Reason != "gone" {
		t.Errorf("after a save by hand: %+v", result.NotSaved)
	}
}

func TestRefreshWhileASourceFails(t *testing.T) {
	paint, notes, mixer, tool := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("winget", "Mixer", "1.0"), winApp("chocolatey", "Tool", "1.4")
	runtime := winApp("winget", "Runtime", "14.0")
	runtime.ref, runtime.name = "Microsoft.VCRedist.2015+.x64", "Example C++ Runtime"
	c := newPC(t, paint, notes, mixer, tool, winApp("msstore", "Player", "5"), runtime)
	c.byHand(nil)
	c.switchOn(true)

	paint.version, tool.version = "3.2", "1.5"
	chess, viewer := winApp("uninstall_list", "Chess", "7"), winApp("chocolatey", "Viewer", "1")
	c.apps = slices.DeleteFunc(append(c.apps, chess, viewer), func(app *pcApp) bool { return app == mixer })
	c.fails["winget"] = errors.New("no answer")
	result := c.refresh(SavesFlags{})
	c.wantLines("changes", changeLines(result.Save.Changes), "moved chocolatey example-tool 1.4 > 1.5", "new chocolatey example-viewer > 1")
	c.wantLines("notSaved", waitingLines(result), "needs_full_look: new uninstall_list ExampleChess > 7")
	c.wantApps("the save", c.has(), "winget Example.Paint 3.1", "winget Example.Notes 2.5", "winget Example.Mixer 1.0", "chocolatey example-tool 1.5", "chocolatey example-viewer 1", "msstore Example.Player 5")

	delete(c.fails, "winget")
	result = c.refresh(SavesFlags{})
	c.wantLines("changes", changeLines(result.Save.Changes), "moved winget Example.Paint 3.1 > 3.2", "new uninstall_list ExampleChess > 7")
	c.wantLines("notSaved", waitingLines(result), "gone: gone winget Example.Mixer 1.0 >")

	// The uninstall list fails: Winget still names its apps, and the save keeps their entries.
	c.fails["uninstall_list"] = errors.New("no answer")
	list := readARPInventoryFn
	readARPInventoryFn = func() []arp.Entry { return nil }
	if result = c.refresh(SavesFlags{}); result.Status != refreshUnchanged {
		t.Errorf("without the uninstall list: %+v", result.Save.Changes)
	}
	readARPInventoryFn = list
	delete(c.fails, "uninstall_list")

	c.fails["chocolatey"] = errors.New("no answer")
	c.apps = slices.DeleteFunc(c.apps, func(app *pcApp) bool { return app == tool })
	if result = c.refresh(SavesFlags{}); result.Status != refreshUnchanged {
		t.Errorf("Chocolatey fails: %+v", result)
	}
	c.wantLines("notSaved, where nobody can say that a package of Chocolatey is gone", waitingLines(result), "gone: gone winget Example.Mixer 1.0 >")
}

// A person saved while Winget did not answer. Its apps came from the uninstall list, and the next look
// gives them their source.
func TestRefreshAfterASaveWithoutWinget(t *testing.T) {
	paint, chess := winApp("winget", "Paint", "3.1"), winApp("uninstall_list", "Chess", "7")
	player := winApp("msstore", "Player", "5")
	c := newPC(t, paint, chess, player)
	c.fails["winget"] = errors.New("no answer")
	c.byHand(nil)
	c.wantApps("the save", c.has(), "msstore Example.Player 5", "uninstall_list ExamplePaint 3.1", "uninstall_list ExampleChess 7")
	delete(c.fails, "winget")
	c.switchOn(true)
	result := c.refresh(SavesFlags{})
	c.wantLines("changes", changeLines(result.Save.Changes), "moved winget Example.Paint >")
	c.wantApps("the save", c.has(), "msstore Example.Player 5", "winget Example.Paint 3.1", "uninstall_list ExampleChess 7")
	i := slices.IndexFunc(c.newest().Apps, func(app manifest.App) bool { return app.SeenSource == "winget" })
	if app := c.newest().Apps[i]; app.Refs["windows"] != "Example.Paint" {
		t.Errorf("a setup would not find it: %+v", app)
	}
}

func TestSaveThem(t *testing.T) {
	paint, notes := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5")
	c := newPC(t, paint, notes)
	c.byHand(nil)
	c.switchOn(true)
	paint.version = "3.2"
	c.refresh(SavesFlags{})
	c.apps = append(c.apps, winApp("winget", "Studio", "5"))
	c.refresh(SavesFlags{})
	both := []string{"moved winget Example.Paint 3.1 > 3.2", "new winget Example.Studio > 5"}
	c.wantLines("unanswered", changeLines(c.list().Unanswered), both...)
	c.wantLines("scan", c.scanChanges(), "moved winget Example.Paint", "new winget Example.Studio")

	c.switchOn(false) // the button works without the switch
	files := len(c.tree())
	result := c.refresh(SavesFlags{ByHand: true})
	c.wantLines("changes", changeLines(result.Save.Changes))
	c.wantLines("answers", changeLines(result.Save.Answers), both...)
	if result.Save.Kind != saves.Answer || len(c.tree()) != files {
		t.Errorf("the newest save holds them already: %+v, %d files", result.Save, len(c.tree()))
	}
	c.wantLines("scan after it", c.scanChanges())
	if result = c.refresh(SavesFlags{ByHand: true}); result.Status != refreshUnchanged || len(c.list().History) != 4 {
		t.Errorf("a second press: %+v", result)
	}

	notes.version = "2.6"
	result = c.refresh(SavesFlags{ByHand: true})
	c.wantLines("changes", changeLines(result.Save.Changes), "moved winget Example.Notes 2.5 > 2.6")
	c.wantLines("answers", changeLines(result.Save.Answers), "moved winget Example.Notes 2.5 > 2.6")
	c.wantLines("scan after a new change", c.scanChanges())
	if list := c.list(); len(list.Unanswered) != 0 || list.Newest.File != list.CompareWith.File {
		t.Errorf("%+v", list)
	}
}

func TestAnUndoneChangeWaits(t *testing.T) {
	undo := func(t *testing.T) (c *pc, paint, notes *pcApp, at time.Time) {
		paint, notes = winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5")
		c = newPC(t, paint, notes)
		c.byHand(nil)
		c.switchOn(true)
		paint.version = "3.2"
		at = c.now.Add(time.Minute)
		saved := c.refresh(SavesFlags{}).Save
		if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: saved.ID}); err != nil {
			t.Fatalf("undo: %+v", err)
		}
		c.later()
		paint.version, notes.version = "3.3", "2.6"
		result := c.refresh(SavesFlags{})
		c.wantLines("changes", changeLines(result.Save.Changes), "moved winget Example.Notes 2.5 > 2.6")
		c.wantLines("notSaved", waitingLines(result), "undone: moved winget Example.Paint 3.1 > 3.3")
		if !result.NotSaved[0].Since.Equal(at) {
			t.Errorf("it waits since %v, want %v", result.NotSaved[0].Since, at)
		}
		return c, paint, notes, at
	}
	want := func(c *pc, paint string) {
		c.Helper()
		c.wantApps("the save", c.has(), "winget Example.Paint "+paint, "winget Example.Notes 2.6")
	}
	t.Run("Save them", func(t *testing.T) {
		c, _, _, _ := undo(t)
		c.refresh(SavesFlags{ByHand: true})
		want(c, "3.3")
	})
	t.Run("Save them, and it is as before", func(t *testing.T) {
		c, paint, _, _ := undo(t)
		paint.version = "3.1"
		c.refresh(SavesFlags{ByHand: true})
		paint.version = "3.4"
		c.refresh(SavesFlags{})
		want(c, "3.4")
	})
	t.Run("a save by hand", func(t *testing.T) {
		c, paint, _, _ := undo(t)
		c.byHand(nil)
		paint.version = "3.4"
		c.refresh(SavesFlags{})
		want(c, "3.4")
	})
	t.Run("an update of it", func(t *testing.T) {
		c, _, _, _ := undo(t)
		c.install(app("winget", "Example.Paint", "3.3", "3.4"))
		want(c, "3.4")
	})
	t.Run("an update of it that worked and reported an error", func(t *testing.T) {
		c, paint, _, _ := undo(t)
		paint.outcome = driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed, Version: "3.4"}
		c.after = func() { paint.version = "3.4" }
		c.install(app("winget", "Example.Paint", "3.3", "3.4"))
		want(c, "3.4")
	})
	t.Run("an update of it that failed", func(t *testing.T) {
		c, paint, _, _ := undo(t)
		paint.outcome = driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed, Version: "3.3"}
		c.install(app("winget", "Example.Paint", "3.3", "3.4"))
		c.wantLines("notSaved", waitingLines(c.refresh(SavesFlags{})), "undone: moved winget Example.Paint 3.1 > 3.3")
	})
	t.Run("an update of another app", func(t *testing.T) {
		c, _, notes, _ := undo(t)
		notes.version = "2.6"
		c.install(app("winget", "Example.Notes", "2.6", "2.7"))
		c.wantApps("the save", c.has(), "winget Example.Paint 3.1", "winget Example.Notes 2.7")
		c.wantLines("notSaved", waitingLines(c.refresh(SavesFlags{})), "undone: moved winget Example.Paint 3.1 > 3.3")
	})
	t.Run("an update of it that left both saves as they were", func(t *testing.T) {
		paint := winApp("winget", "Paint", "3.1")
		c := newPC(t, paint)
		c.byHand(nil)
		c.switchOn(true)
		paint.version = "3.2"
		if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: c.refresh(SavesFlags{}).Save.ID}); err != nil {
			t.Fatalf("undo: %+v", err)
		}
		paint.version = "3.1"
		paint.outcome = driver.UpdateResult{Status: driver.StatusUpdated, Version: "3.1", RebootRequired: true}
		if result := c.install(app("winget", "Example.Paint", "3.1", "3.4")); result.Save.Status != "nothing_to_save" {
			t.Errorf("save = %+v", result.Save)
		}
		paint.version = "3.4" // after the restart
		c.refresh(SavesFlags{})
		c.wantApps("the save", c.has(), "winget Example.Paint 3.4")
	})
}

func TestRefreshThatCannotWork(t *testing.T) {
	paint := winApp("winget", "Paint", "3.1")
	c := newPC(t, paint, winApp("winget", "Notes", "2.5"))
	c.byHand(nil)
	c.switchOn(true)
	paint.version = "3.2"
	saved := c.has()
	for _, command := range []string{"refresh", "keep"} { // it would save, and the person asked for a look
		c.refused(SavesFlags{Subcommand: command, From: c.list().Newest.File, DryRun: true}, envelope.ErrManifestValidationError)
	}

	id := filepath.Join(filepath.Dir(filepath.Dir(c.list().Newest.File)), computerIDFile)
	text, err := os.ReadFile(id)
	if err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func(){
		"lost":        func() { _ = os.Remove(id) },
		"another one": func() { write(t, id, strings.Repeat("0", 32)) },
	} {
		damage()
		if result := c.refresh(SavesFlags{}); result.Status != refreshUnknown || result.NotSaved == nil || result.Sources == nil {
			t.Errorf("%s: %+v", name, result)
		}
	}
	write(t, id, string(text))
	c.wantApps("the save", c.has(), saved...)

	lock := packageManagerLockPathFn
	packageManagerLockPathFn = func() string { return "" }
	if err := c.refused(SavesFlags{Subcommand: "refresh"}, envelope.ErrManifestWriteFailed); err.Detail.(map[string]string)["reason"] != "lock_unavailable" {
		t.Errorf("detail = %v", err.Detail)
	}
	packageManagerLockPathFn = lock

	write(t, c.list().Newest.File, "damaged")
	c.refused(SavesFlags{Subcommand: "refresh"}, envelope.ErrManifestParseError)
}

// A look saves apps. The settings, the packages of the system and all else that the person saved stay
// as they were, also after a run that installs updates.
func TestALookLeavesTheSettingsAlone(t *testing.T) {
	paint := winApp("winget", "Paint", "3.1")
	c := newPC(t, paint)
	path := c.file("My PC", 1, saveContent{
		Name:        "My PC",
		Apps:        []manifest.App{{ID: "paint", Refs: map[string]string{"windows": paint.ref}, DisplayName: paint.name, SeenVersion: "3.1", SeenSource: "winget"}},
		ReadSources: allOfWindows, Inventory: map[string][]string{"dnf": {"example-package"}},
	}, map[string]string{"apps.tool": `{"theme": "dark"}`})
	c.keep(path)
	c.now = savesDay.Add(2 * time.Hour)
	c.switchOn(true)
	parts := func() map[string]string {
		archive, err := zip.OpenReader(c.list().Newest.File)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		texts := map[string]string{}
		for _, file := range archive.File {
			reader, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			text, _ := io.ReadAll(reader)
			texts[file.Name] = string(text)
		}
		save := c.newest()
		save.Apps = nil
		rest, _ := json.Marshal(save)
		texts["manifest.jsonc"] = string(rest)
		return texts
	}
	before := parts()
	if len(before) < 2 {
		t.Fatalf("the save has only %v", before)
	}
	paint.version = "3.2"
	if result := c.refresh(SavesFlags{}); result.Status != refreshSaved || !maps.Equal(parts(), before) {
		t.Errorf("%s, and the save has %v\nwant %v", result.Status, parts(), before)
	}
	c.install(app("winget", paint.ref, "3.2", "3.3"))
	c.wantApps("the save", c.has(), "winget Example.Paint 3.3")
	if !maps.Equal(parts(), before) {
		t.Errorf("after the run the save has %v\nwant %v", parts(), before)
	}
}

// Two entries fit one app of the save, and Winget says nothing about them.
func TestRefreshWhenTwoEntriesFit(t *testing.T) {
	chess := winApp("uninstall_list", "Chess", "7")
	c := newPC(t, winApp("winget", "Paint", "3.1"), chess)
	c.byHand(nil)
	c.switchOn(true)
	one, other := winApp("uninstall_list", "Chess", "8"), winApp("uninstall_list", "Chess", "9")
	one.key, one.ref, other.key, other.ref = "ChessA", "ChessA", "ChessB", "ChessB"
	c.apps = append(c.apps[:1], one, other)
	for _, byHand := range []bool{false, true} {
		result := c.refresh(SavesFlags{ByHand: byHand})
		c.wantLines("notSaved", waitingLines(result), "uncertain_match: not_checked uninstall_list ChessA > 8", "uncertain_match: not_checked uninstall_list ChessB > 9")
		c.wantApps("the save", c.has(), "winget Example.Paint 3.1", "uninstall_list ExampleChess 7")
	}
}

func TestRefreshOnLinux(t *testing.T) {
	c := newSavesComputer(t, "linux")
	withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
	recordLinux(t)
	path, _ := seenCapture(t, CaptureFlags{Exclude: "fd"})
	c.keep(captureOutputPathForTest(path))
	on := true
	if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
		t.Fatal(err)
	}
	refresh := func() SavesRefresh {
		answer, err := RunSaves(SavesFlags{Subcommand: "refresh"})
		if err != nil {
			t.Fatalf("refresh: %+v", err)
		}
		return *answer.(*SavesRefresh)
	}
	before := appLines(c.newest())
	if result := refresh(); result.Status != refreshUnchanged || len(result.NotSaved) > 0 {
		t.Errorf("nothing changed, and the look says %+v", result)
	}

	was := discoverLinuxFn
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, rz realizer.Realizer) (discovery.Result, error) {
		result, err := was(ctx, request, rz)
		for i, app := range result.Resolved {
			if app.ID == "jq" {
				result.Resolved[i].Evidence[0].Version = "1.8"
			}
		}
		// Another terminal finds other programs, so this one is no new app.
		result.Resolved = append(result.Resolved, discovery.ResolvedIntent{ID: "viewer", Installable: seenPin + "viewer", Evidence: []discovery.Evidence{{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "viewer"}}})
		result.Resolved = append(result.Resolved, discovery.ResolvedIntent{ID: "bat", Installable: seenPin + "bat", Evidence: []discovery.Evidence{{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "bat", Version: "0.25"}}})
		return result, err
	}
	newFlatpakDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "org.example.Draw", DisplayName: "Draw", Version: "4.1"}}}, nil
	}
	result := refresh()
	if result.Status != refreshSaved {
		t.Fatalf("%+v; before %q", result, before)
	}
	want := append([]string{"nix_user bat 0.25", "flatpak org.example.Draw 4.1"}, before...)
	for i, line := range want {
		want[i] = strings.Replace(line, "1.7", "1.8", 1)
	}
	slices.Sort(want)
	if got := appLines(c.newest()); !slices.Equal(got, want) {
		t.Errorf("the save has %q\nwant %q", got, want)
	}
	if len(result.NotSaved) != 1 || result.NotSaved[0].Reason != "gone" || result.NotSaved[0].Ref != "org.example.Notes" {
		t.Errorf("notSaved = %+v", result.NotSaved)
	}
}

// Only the package catalogue knows that the two are one app, so the look asks it before it adds the second.
func TestALookKeepsOutTheFlatpakOfALeftOutApp(t *testing.T) {
	c := newSavesComputer(t, "linux")
	withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"firefox": {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "firefox", Version: "130.0"}},
	})
	path, _ := seenCapture(t, CaptureFlags{Exclude: "firefox"})
	c.keep(captureOutputPathForTest(path))
	on := true
	if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
		t.Fatal(err)
	}
	newFlatpakDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{
			{Ref: "org.example.Notes", DisplayName: "Notes", Version: "3.1"},
			{Ref: "org.mozilla.firefox", DisplayName: "Firefox", Version: "130.0"},
			{Ref: "org.example.Draw", DisplayName: "Draw", Version: "4.1"},
		}}, nil
	}
	if _, err := RunSaves(SavesFlags{Subcommand: "refresh"}); err != nil {
		t.Fatalf("refresh: %+v", err)
	}
	save := c.newest()
	if got, want := appLines(save), []string{"flatpak org.example.Draw 4.1", "flatpak org.example.Notes 3.1"}; !slices.Equal(got, want) {
		t.Errorf("the save has %q, want %q", got, want)
	}
	if len(save.LeftOut) != 1 || save.LeftOut[0].Ref != "firefox" {
		t.Errorf("leftOut = %+v", save.LeftOut)
	}
}

// Two package managers can give the same ID to two apps. The first one is gone and stays in the save.
func TestTwoAppsOfOneID(t *testing.T) {
	winget, chocolatey := winApp("winget", "Paint", "1"), winApp("chocolatey", "Paint", "2")
	chocolatey.key, chocolatey.name = "OtherPaint", "Other Paint"
	c := newPC(t, winget)
	c.byHand(nil)
	c.switchOn(true)
	c.apps = []*pcApp{chocolatey}
	c.refresh(SavesFlags{})
	ids := map[string]string{}
	for _, app := range c.newest().Apps {
		ids[strings.ToLower(app.ID)] = app.Version
	}
	if len(ids) != 2 {
		t.Errorf("the save has the apps %v", ids)
	}
}

// A save by hand ends what waited before it, also when the same change comes again.
func TestAChangeWaitsSinceTheLastSaveByHand(t *testing.T) {
	paint, notes := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5")
	c := newPC(t, paint, notes)
	c.byHand(nil)
	c.switchOn(true)
	c.apps = []*pcApp{paint}
	c.refresh(SavesFlags{})
	c.apps = []*pcApp{paint, notes}
	c.byHand(nil)
	c.apps = []*pcApp{paint}
	if result := c.refresh(SavesFlags{}); len(result.NotSaved) != 1 || result.NotSaved[0].Since != result.At {
		t.Errorf("at %s: %+v", result.At, result.NotSaved)
	}
}

// The name can have the version in it, and finds the app under its next key.
func TestTheNameOfAnAppIsUpToDate(t *testing.T) {
	chess := winApp("uninstall_list", "Chess", "7")
	chess.name = "Example Chess 7"
	c := newPC(t, winApp("winget", "Paint", "3.1"), chess)
	c.byHand(nil)
	c.switchOn(true)
	chess.version, chess.name = "8", "Example Chess 8"
	c.refresh(SavesFlags{})
	if apps := c.newest().Apps; !slices.ContainsFunc(apps, func(app manifest.App) bool { return app.DisplayName == "Example Chess 8" }) {
		t.Errorf("the save has %+v", apps)
	}
}

// Chocolatey does not answer and no save has an app of it. A new entry can be one of its packages, and an
// entry of a package of Winget is none.
// Without details nobody can say which package a new entry belongs to, and without a name nobody can say
// whether the save has a package already. What the save has gets its new version all the same.
func TestALookWithoutDetailsOfWinget(t *testing.T) {
	for details, want := range map[string]struct{ changes, waiting []string }{
		"none": {
			[]string{"moved uninstall_list ExampleChess 1 > 2", "moved winget Example.Paint 1.0 > 2.0", "new winget Example.New > 1.0"},
			[]string{"needs_full_look: new uninstall_list ExampleFresh > 1.0", "needs_full_look: new uninstall_list ExampleNew > 1.0", "needs_full_look: new uninstall_list ToolHelp > 1.0"},
		},
		"no names": {
			[]string{"moved uninstall_list ExampleChess 1 > 2", "moved winget Example.Paint 1.0 > 2.0"},
			[]string{"needs_full_look: new uninstall_list ExampleFresh > 1.0", "needs_full_look: new uninstall_list ExampleNew > 1.0", "needs_full_look: new uninstall_list ToolHelp > 1.0", "needs_full_look: new winget Example.New > 1.0"},
		},
	} {
		t.Run(details, func(t *testing.T) {
			c := newPC(t, winApp("winget", "Paint", "1.0"), winApp("winget", "Tool", "1.0"), winApp("uninstall_list", "Chess", "1"))
			c.byHand(nil, "example-tool")
			c.switchOn(true)
			c.apps[0].version, c.apps[2].version = "2.0", "2"
			help := &pcApp{source: "uninstall_list", ref: "ToolHelp", name: "Drawing Helper", key: "ToolHelp", publisher: "Drawing Ltd", version: "1.0"} // a second entry of Tool
			c.apps = append(c.apps, winApp("winget", "New", "1.0"), winApp("uninstall_list", "Fresh", "1.0"), help)
			c.details = details
			for range 2 { // a second look says the same
				result := c.refresh(SavesFlags{})
				if result.Save != nil {
					c.wantLines("changes", changeLines(result.Save.Changes), want.changes...)
				}
				c.wantLines("notSaved", waitingLines(result), want.waiting...)
			}
			c.details = ""
			c.apps = c.apps[:len(c.apps)-1] // Winget says that Tool has it
			result := c.refresh(SavesFlags{})
			for _, line := range waitingLines(result) {
				t.Errorf("with details it still waits: %s", line)
			}
			c.wantApps("the save", c.has(), "winget Example.Paint 2.0", "uninstall_list ExampleChess 2", "winget Example.New 1.0", "uninstall_list ExampleFresh 1.0")
		})
	}
}

func TestANewEntryWhileChocolateyFails(t *testing.T) {
	c := newPC(t, winApp("winget", "Paint", "3.1"))
	c.byHand(nil)
	c.switchOn(true)
	c.fails["chocolatey"] = errors.New("no answer")
	c.apps = append(c.apps, winApp("uninstall_list", "Chess", "7"), winApp("winget", "Radio", "2"))
	result := c.refresh(SavesFlags{})
	c.wantLines("changes", changeLines(result.Save.Changes), "new winget Example.Radio > 2")
	c.wantLines("notSaved", waitingLines(result), "needs_full_look: new uninstall_list ExampleChess > 7")
	// The look did not decide it, so the next one names it too.
	c.wantLines("notSaved in a local look", waitingLines(c.local()), "needs_full_look: new uninstall_list ExampleChess > 7")
	delete(c.fails, "chocolatey")
	c.wantLines("changes of all sources", changeLines(c.refresh(SavesFlags{}).Save.Changes), "new uninstall_list ExampleChess > 7")
}
