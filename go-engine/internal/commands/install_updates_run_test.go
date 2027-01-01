// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// programs is what runs on an invented computer. The process of the test is always there.
type programs struct {
	mu         sync.Mutex
	list       []proclist.Process
	paths      map[int]string
	last       int
	boot       string
	started    time.Time
	noStart    bool // the start time of the computer cannot be read
	unreadable bool // the list cannot be read
	step       func()
}

func newPrograms() *programs {
	return &programs{paths: map[int]string{}, last: 1 << 20, boot: "one", started: time.Now().Add(-time.Hour), list: []proclist.Process{{ID: os.Getpid(), Born: 5, Name: "endstate.exe"}}}
}

func (p *programs) use(t *testing.T) {
	t.Helper()
	list, path, boot, started, look := processListFn, processPathFn, processBootFn, computerStartedFn, installerLook
	t.Cleanup(func() {
		processListFn, processPathFn, processBootFn, computerStartedFn, installerLook = list, path, boot, started, look
	})
	installerLook = 5 * time.Millisecond
	processListFn = func() ([]proclist.Process, error) {
		p.happens()
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.unreadable {
			return nil, errors.New("no list")
		}
		return slices.Clone(p.list), nil
	}
	processPathFn = func(id int) string { p.mu.Lock(); defer p.mu.Unlock(); return p.paths[id] }
	processBootFn = func() string { p.mu.Lock(); defer p.mu.Unlock(); return p.boot }
	computerStartedFn = func() (time.Time, error) {
		p.happens()
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.noStart {
			return time.Time{}, errors.New("no time")
		}
		return p.started, nil
	}
}

func (p *programs) happens() {
	if p.step != nil {
		p.step()
	}
}

func (p *programs) start(parent int, path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last++
	p.list = append(p.list, proclist.Process{ID: p.last, Parent: parent, Born: uint64(p.last), Name: path[strings.LastIndexAny(path, `\/`)+1:]})
	p.paths[p.last] = path
	return p.last
}

func (p *programs) end(id int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = slices.DeleteFunc(p.list, func(process proclist.Process) bool { return process.ID == id })
}

// updater is a package manager that changes nothing but its own list.
type updater struct {
	fakeStates
	t        *testing.T
	programs *programs
	versions map[string][]string // by the name of the app; no entry: not installed
	update   map[string]func(driver.UpdateRequest) (driver.UpdateResult, error)
	started  []string
	busy     bool
}

func newUpdater(t *testing.T, programs *programs, versions map[string]string) *updater {
	u := &updater{t: t, programs: programs, versions: map[string][]string{}, update: map[string]func(driver.UpdateRequest) (driver.UpdateResult, error){}}
	for ref, version := range versions {
		u.versions[ref] = []string{version}
	}
	return u
}

func (u *updater) States(ctx context.Context) (map[string]driver.AppState, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	states := map[string]driver.AppState{}
	for ref, versions := range u.versions {
		states[strings.ToLower(ref)] = driver.AppState{Versions: versions}
	}
	return states, nil
}

func (u *updater) Installed(ctx context.Context, ref string) ([]string, error) {
	if u.err != nil {
		return nil, u.err
	}
	return u.versions[ref], ctx.Err()
}

// Update does what the test says, and else the update works.
func (u *updater) Update(_ context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	u.t.Helper()
	if u.busy || !inUse(packageManagerLockPathFn()) {
		u.t.Errorf("%s starts beside another one (%v) or without the lock", request.Ref, u.busy)
	}
	u.busy = true
	defer func() { u.busy = false }()
	u.started = append(u.started, request.Ref+" "+request.Version)
	if special := u.update[request.Ref]; special != nil {
		return special(request)
	}
	return u.works(request, nil)
}

// works runs one program. during happens while it runs.
func (u *updater) works(request driver.UpdateRequest, during func(process int)) (driver.UpdateResult, error) {
	process := u.programs.start(os.Getpid(), `C:\Example\manager.exe`)
	request.Watch.Start(process)
	if during != nil {
		during(process)
	}
	u.versions[request.Ref] = []string{request.Version}
	u.programs.end(process)
	request.Watch.End()
	return driver.UpdateResult{Status: driver.StatusUpdated, Version: request.Version}, nil
}

func (u *updater) answers(result driver.UpdateResult) func(driver.UpdateRequest) (driver.UpdateResult, error) {
	return func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		process := u.programs.start(os.Getpid(), `C:\Example\manager.exe`)
		request.Watch.Start(process)
		u.programs.end(process)
		request.Watch.End()
		if result.Version != "" {
			u.versions[request.Ref] = []string{result.Version}
		}
		return result, errors.New("a text that nobody may see")
	}
}

// wingetUpdater has no list of its own on the computer, like the real one.
type wingetUpdater struct {
	driver.Driver
	*updater
}

func (wingetUpdater) States() {}

type liveComputer struct {
	*updating
	winget, choco, flatpak *updater
	store                  *saves.Store
}

// live is a computer whose apps a run can update.
func live(t *testing.T, change func(*liveComputer)) *liveComputer {
	t.Helper()
	programs := newPrograms()
	c := &liveComputer{updating: &updating{goos: "windows", listed: []arp.Entry{notesEntry}, programs: programs}}
	c.winget = newUpdater(t, programs, map[string]string{"Example.Notes": "2.5.0", "Example.Paint": "3.1", "Example.Mixer": "1.0"})
	c.choco = newUpdater(t, programs, map[string]string{"example-tool": "1.4"})
	c.flatpak = newUpdater(t, programs, map[string]string{"org.example.Draw": "4.1"})
	c.managers = map[string]driver.Driver{"winget": wingetUpdater{updater: c.winget}, "chocolatey": c.choco, "flatpak": c.flatpak}
	if change != nil {
		change(c)
	}
	c.store = c.updating.use(t)
	return c
}

func app(source, ref, version, available string) AvailableUpdate {
	return AvailableUpdate{Source: source, Ref: ref, Name: "Example " + ref[strings.LastIndexAny(ref, ".-")+1:], Version: version, Available: available}
}

var (
	paint = app("winget", "Example.Paint", "3.1", "3.2")
	mixer = app("winget", "Example.Mixer", "1.0", "1.1")
)

// liveRun runs the command and gives its answer and its events as lines.
func liveRun(t *testing.T, flags InstallUpdatesFlags, rows ...AvailableUpdate) (InstallUpdatesResult, []string, *envelope.Error) {
	t.Helper()
	if flags.From == "" {
		flags.From = seenUpdates(t, rows...)
	}
	flags.Events = "jsonl"
	lines := &eventLog{t: t}
	defer events.ActivateDefaultWriter(lines)()
	data, cmdErr := RunInstallUpdates(flags)
	if cmdErr != nil {
		return InstallUpdatesResult{}, lines.said, cmdErr
	}
	return data.(InstallUpdatesResult), lines.said, nil
}

type eventLog struct {
	t      *testing.T
	said   []string
	before func(line string) error
}

func (l *eventLog) Write(line []byte) (int, error) {
	event := readSample[sampleEvent](l.t, line)
	said := event.Event + " " + event.Phase + event.For + event.ID
	if event.Status != "" {
		said += " " + strings.TrimSpace(event.Status+" "+*event.Reason)
	}
	if event.Ask > 0 {
		said += fmt.Sprint(" ", event.Ask)
	}
	if event.NewVersion {
		said += " new"
	}
	for _, item := range event.Items {
		said += " " + item.ID
	}
	if event.Event == "summary" {
		said += fmt.Sprint(" ", event.Total, event.Success, event.Skipped, event.Failed)
	}
	if l.before != nil {
		if err := l.before(said); err != nil {
			return 0, err
		}
	}
	l.said = append(l.said, said)
	return len(line), nil
}

func showRows(result InstallUpdatesResult) (all []string) {
	for _, app := range result.Apps {
		all = append(all, strings.Join(strings.Fields(fmt.Sprint(app.Ref, " ", app.Status, " ", app.Reason, " ", app.InstalledVersion, " ", app.CanRetry)), " "))
	}
	return all
}

func TestInstallUpdates_ARunGoesOnAfterAFailureAndANo(t *testing.T) {
	c := live(t, func(c *liveComputer) {
		c.listed = append(c.listed, arp.Entry{LocalIdentifier: `ARP\Machine\X64\Paint`}, arp.Entry{LocalIdentifier: `ARP\Machine\X64\Mixer`})
		c.winget.update["Example.Paint"] = c.winget.answers(driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed, Version: "3.1"})
		c.winget.update["Example.Mixer"] = c.winget.answers(driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: "1.0"})
	})
	held := tool(func(u *AvailableUpdate) { u.Ref, u.Held = "held-tool", true })
	inList := func(row AvailableUpdate, id string) AvailableUpdate { row.Listed = &ListedApp{ID: id}; return row }
	result, said, cmdErr := liveRun(t, InstallUpdatesFlags{}, notes(nil), inList(paint, `ARP\Machine\X64\Paint`), inList(mixer, `ARP\Machine\X64\Mixer`), tool(nil), held)
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	if got, want := showRows(result), []string{
		"Example.Paint failed update_failed 3.1 true", "Example.Mixer skipped cancelled_by_user 1.0 true", "example-tool updated 1.5.0 false",
		"held-tool skipped held_by_package_manager false", "Example.Notes updated 2.6.0 false",
	}; !slices.Equal(got, want) {
		t.Errorf("rows = %q\nwant   %q", got, want)
	}
	if result.Apps[0].Message != "The update of Example Paint did not work. The app is still on version 3.1." ||
		result.Apps[1].Message != "Windows did not get your yes. The app stays on version 1.0." || result.Apps[2].Message != "" {
		t.Errorf("messages = %q, %q, %q", result.Apps[0].Message, result.Apps[1].Message, result.Apps[2].Message)
	}
	if got, want := said, []string{
		"phase install-updates",
		"waiting permission 1 Example.Paint", "item Example.Paint updating", "item Example.Paint failed update_failed",
		"waiting permission 2 Example.Mixer", "item Example.Mixer updating", "item Example.Mixer skipped cancelled_by_user",
		"waiting permission 3 example-tool", "item example-tool updating", "item example-tool updated",
		"item held-tool skipped held_by_package_manager",
		"item Example.Notes updating", "item Example.Notes updated",
		"summary install-updates 5 2 2 1",
	}; !slices.Equal(got, want) {
		t.Errorf("events = %q\nwant     %q", got, want)
	}
	if result.DryRun || result.Stopped || result.Save == nil || result.Save.Status != "no_save" || result.AlsoChanged != nil {
		t.Errorf("result = %+v, save %+v", result, result.Save)
	}
	if want := (InstallUpdatesSummary{Total: 5, Updated: 2, Skipped: 2, Failed: 1}); result.Summary != want {
		t.Errorf("summary = %+v, want %+v", result.Summary, want)
	}
	if got := []string{result.Permission.Asks[0].Answer, result.Permission.Asks[1].Answer, result.Permission.Asks[2].Answer}; !slices.Equal(got, []string{"unknown", "refused", "unknown"}) {
		t.Errorf("answers = %q", got)
	}
	if fileExists(c.store.Path(saves.File{})) || fileExists(installerFilePath()) || inUse(packageManagerLockPathFn()) {
		t.Error("the run made a save, or left its file or the lock behind")
	}
}

// The engine sees only the window that it opens itself, for Chocolatey.
func TestInstallUpdates_WhatThePersonAnswered(t *testing.T) {
	for name, test := range map[string]struct {
		app        UpdatedApp
		asked      bool
		hasStarted bool
		want       string
	}{
		"a yes for Chocolatey":                     {UpdatedApp{Source: "chocolatey", Status: "failed"}, true, true, "given"},
		"a no for Chocolatey":                      {UpdatedApp{Source: "chocolatey", Status: "skipped", Reason: "cancelled_by_user"}, true, false, "refused"},
		"the window did not open":                  {UpdatedApp{Source: "chocolatey", Status: "failed", Reason: "blocked_by_policy"}, true, false, "unknown"},
		"no window for Chocolatey":                 {UpdatedApp{Source: "chocolatey", Status: "failed", Reason: "not_available"}, false, false, "not_asked"},
		"Winget updated an app of the computer":    {UpdatedApp{Source: "winget", Status: "updated", Permission: "needed"}, false, true, "given"},
		"Winget updated an app of unknown rights":  {UpdatedApp{Source: "winget", Status: "updated", Permission: "unknown"}, false, true, "unknown"},
		"a no for Winget":                          {UpdatedApp{Source: "winget", Status: "skipped", Reason: "cancelled_by_user"}, false, true, "refused"},
		"an uninstaller of Winget that cannot ask": {UpdatedApp{Source: "winget", Status: "failed", Reason: "update_by_hand"}, false, true, "not_asked"},
		"a closed window of Winget, or a no":       {UpdatedApp{Source: "winget", Status: "skipped", Reason: "closed_or_not_allowed", Permission: "needed"}, false, true, "unknown"},
		"a failure of Winget":                      {UpdatedApp{Source: "winget", Status: "failed", Reason: "update_failed", Permission: "needed"}, false, true, "unknown"},
		"nothing started":                          {UpdatedApp{Source: "winget", Status: "present"}, false, false, "not_asked"},
	} {
		if got := (&installerWatch{asked: test.asked, started: test.hasStarted}).answer(test.app); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}

// Somebody closes an installer that needs no permission any more. Windows had its yes, or never asked.
func TestInstallUpdates_AnInstallerThatSomebodyClosed(t *testing.T) {
	const closed, noYes = " was not updated: its installer was closed or stopped. The app is still on version ", "Windows did not get your yes. The app stays on version "
	const either = " was not updated: its installer was closed, or permission was not given. The app is still on version "
	skipped := func(reason, version string) driver.UpdateResult {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: reason, Version: version}
	}
	for name, test := range map[string]struct {
		row           AvailableUpdate
		listed        string // the entry in the uninstall list
		administrator bool
		no            bool // in the window that Endstate or Winget opens
		message       string
		answer        string
		reason        string
	}{
		"after a yes":            {row: tool(nil), message: "example-tool" + closed + "1.4.", answer: "given", reason: "installer_closed"},
		"after a no":             {row: tool(nil), no: true, message: noYes + "1.4.", answer: "refused"},
		"with rights":            {row: tool(nil), administrator: true, message: "example-tool" + closed + "1.4.", reason: "installer_closed"},
		"an app of the person":   {row: mixer, listed: `ARP\User\X64\Mixer`, message: "Example Mixer" + closed + "1.0.", reason: "installer_closed"},
		"an app of the computer": {row: mixer, listed: `ARP\Machine\X64\Mixer`, message: "Example Mixer" + either + "1.0.", answer: "unknown", reason: "closed_or_not_allowed"},
		"an app of nobody knows": {row: mixer, message: "Example Mixer" + either + "1.0.", answer: "unknown", reason: "closed_or_not_allowed"},
		"a no that Winget got":   {row: mixer, listed: `ARP\Machine\X64\Mixer`, no: true, message: noYes + "1.0.", answer: "refused"},
		"Winget with all rights": {row: mixer, administrator: true, message: "Example Mixer" + closed + "1.0.", reason: "installer_closed"},
	} {
		t.Run(name, func(t *testing.T) {
			c := live(t, func(c *liveComputer) {
				c.listed = append(c.listed, arp.Entry{LocalIdentifier: test.listed})
			})
			rights := hasAdministratorRightsFn
			t.Cleanup(func() { hasAdministratorRightsFn = rights })
			hasAdministratorRightsFn = func() bool { return test.administrator }
			c.winget.update["Example.Mixer"] = c.winget.answers(skipped("closed_or_not_allowed", "1.0"))
			if test.no {
				c.winget.update["Example.Mixer"] = c.winget.answers(skipped("cancelled_by_user", "1.0"))
			}
			c.choco.update["example-tool"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
				if !test.administrator {
					request.Watch.Ask()
				}
				if test.no {
					return skipped("cancelled_by_user", "1.4"), nil
				}
				return c.choco.answers(skipped("installer_closed", "1.4"))(request)
			}
			if test.listed != "" {
				test.row.Listed = &ListedApp{ID: test.listed}
			}
			result, said, cmdErr := liveRun(t, InstallUpdatesFlags{}, test.row)
			if cmdErr != nil {
				t.Fatal(cmdErr)
			}
			if want := "item " + test.row.Ref + " skipped " + cmp.Or(test.reason, "cancelled_by_user"); !slices.Contains(said, want) {
				t.Errorf("the events %q lack %q", said, want)
			}
			if app := result.Apps[0]; app.Message != test.message || app.Status != "skipped" || app.Reason != cmp.Or(test.reason, "cancelled_by_user") || !app.CanRetry {
				t.Errorf("%+v", app)
			}
			if asks := result.Permission.Asks; test.answer == "" && len(asks) != 0 || test.answer != "" && (len(asks) != 1 || asks[0].Answer != test.answer) {
				t.Errorf("asks = %+v, want %q", asks, test.answer)
			}
		})
	}
}

func TestInstallUpdates_NobodyKnowsThePermissionWithoutTheList(t *testing.T) {
	for want, failure := range map[string]error{"unknown": errors.New("no answer"), "not_needed": nil} {
		facts := updateFacts{goos: "darwin", failures: map[string]error{"brew": failure}}
		if got := facts.permission("brew", driver.AppState{}, arp.Entry{}); got != want {
			t.Errorf("after %v the permission is %q, want %q", failure, got, want)
		}
	}
}

func TestInstallUpdates_WhatARowSaysAfterItsUpdate(t *testing.T) {
	row := func(source string) UpdatedApp {
		return UpdatedApp{Source: source, Ref: "x", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"}
	}
	yes := true
	open := row("flatpak")
	open.Open = &yes
	result := func(status, reason, version string) driver.UpdateResult {
		return driver.UpdateResult{Status: status, Reason: reason, Version: version}
	}
	const itIsThere = "The update of Example Notes reported an error, and version 2.6.0 is there. Check that the app works."
	for name, test := range map[string]struct {
		app    UpdatedApp
		before []string
		result driver.UpdateResult
		goos   string
		want   string // status, reason, canRetry
		says   string
	}{
		"updated":                            {row("winget"), []string{"2.5.0"}, result("updated", "", "2.6.0"), "windows", "updated  false", ""},
		"updated while it is open":           {open, []string{"2.5.0"}, result("updated", "", "2.6.0"), "linux", "updated  false", "Example Notes is open. It uses the new version after you close it and open it again."},
		"failed, and the new one is there":   {row("winget"), []string{"2.5.0"}, result("failed", "update_failed", "2.6.0"), "windows", "failed update_failed false", itIsThere},
		"a no, and the new one is there":     {row("winget"), []string{"2.5.0"}, result("skipped", "cancelled_by_user", "2.6.0"), "windows", "failed update_failed false", itIsThere},
		"failed, and the old one is unknown": {row("winget"), []string{""}, result("failed", "update_failed", "2.6.0"), "windows", "failed update_failed false", itIsThere},
		"failed, and nobody can compare":     {row("winget"), []string{""}, result("failed", "update_failed", "2.5.0"), "windows", "failed update_failed true", "The update of Example Notes did not work. The app is still on version 2.5.0."},
		"failed, and Homebrew has its list":  {UpdatedApp{Source: "brew", Ref: "cask:notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"}, []string{"2.5.0"}, driver.UpdateResult{Status: "failed", Reason: "needs_administrator", Version: "2.5.0", Begun: true}, "darwin", "failed needs_administrator true", "The update of Example Notes needs the password of an administrator, and the right one did not come. Try again with the password, or update it in the app itself or with Homebrew. Homebrew still lists version 2.5.0. Check that the app opens."},
		"failed, in another text":            {row("chocolatey"), []string{"2.5"}, result("failed", "update_failed", "2.5.0"), "windows", "failed update_failed true", "The update of Example Notes did not work. The app is still on version 2.5.0."},
		"nothing changed, says nobody":       {row("winget"), []string{"2.5.0"}, result("failed", "version_unchanged", ""), "windows", "failed version_unchanged true", "The update of Example Notes ended without an error, but Endstate could not read which version is installed now."},
		"failed, and nobody saw a version":   {row("winget"), []string{"2.5.0"}, result("failed", "update_failed", ""), "windows", "failed update_failed true", "The update of Example Notes did not work."},
		"a no":                               {row("winget"), []string{"2.5.0"}, result("skipped", "cancelled_by_user", "2.5.0"), "windows", "skipped cancelled_by_user true", "Windows did not get your yes. The app stays on version 2.5.0."},
		"a no on Linux":                      {row("flatpak"), []string{"2.5.0"}, result("skipped", "cancelled_by_user", "2.5.0"), "linux", "skipped cancelled_by_user true", "Endstate did not get your yes. The app stays on version 2.5.0."},
		"a no on a Mac":                      {UpdatedApp{Source: "brew", Ref: "cask:notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"}, []string{"2.5.0"}, driver.UpdateResult{Status: "skipped", Reason: "cancelled_by_user", Version: "2.5.0"}, "darwin", "skipped cancelled_by_user true", "The update of Example Notes needs the password of this Mac, and did not get it. The app stays on version 2.5.0."},
		"a late no on a Mac":                 {UpdatedApp{Source: "brew", Ref: "cask:notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"}, []string{"2.5.0"}, driver.UpdateResult{Status: "skipped", Reason: "cancelled_by_user", Version: "2.5.0", Begun: true}, "darwin", "skipped cancelled_by_user true", "The update of Example Notes needs the password of this Mac, and did not get it. Homebrew still lists version 2.5.0. Check that the app opens."},
		"open":                               {row("winget"), []string{"2.5.0"}, result("skipped", "app_open", "2.5.0"), "windows", "skipped app_open true", "Example Notes is open. Close it, then try again."},
		"by hand":                            {row("winget"), []string{"2.5.0"}, result("failed", "update_by_hand", "2.5.0"), "windows", "failed update_by_hand false", "Example Notes has to be updated by hand. The app is still on version 2.5.0."},
		"a restart first":                    {row("winget"), []string{"2.5.0"}, result("failed", "reboot_required", "2.5.0"), "windows", "failed reboot_required true", "Example Notes waits for a restart. Choose Restart in Windows; switching off and on is not enough."},
		"nothing changed":                    {row("winget"), []string{"2.5.0"}, result("failed", "version_unchanged", "2.5.0"), "windows", "failed version_unchanged true", "The update of Example Notes ended without an error, and there is no new version. The app is still on version 2.5.0."},
		"no rights":                          {row("flatpak"), []string{"2.5.0"}, result("failed", "needs_administrator", "2.5.0"), "linux", "failed needs_administrator false", "Your account may not update Example Notes. Ask an administrator of this computer to update it. The app is still on version 2.5.0."},
		"a rule":                             {row("winget"), []string{"2.5.0"}, result("failed", "blocked_by_policy", "2.5.0"), "windows", "failed blocked_by_policy false", "A rule of your organisation does not allow the update of Example Notes. Ask the person who manages this computer. The app is still on version 2.5.0."},
		"no longer offered":                  {row("winget"), []string{"2.5.0"}, result("failed", "not_offered", "2.5.0"), "windows", "failed not_offered false", "The source no longer has this version of Example Notes. Look for updates again. The app is still on version 2.5.0."},
	} {
		t.Run(name, func(t *testing.T) {
			test.app.finish(test.result, test.before, test.goos)
			if got := fmt.Sprint(test.app.Status, " ", test.app.Reason, " ", test.app.CanRetry); test.app.NewVersionPresent != (test.says == itIsThere) || got != test.want || test.app.Message != test.says {
				t.Errorf("got %q %q\nwant %q %q", got, test.app.Message, test.want, test.says)
			}
			if test.app.CheckApp != strings.HasSuffix(test.says, "Check that the app opens.") {
				t.Errorf("checkApp %v beside %q", test.app.CheckApp, test.says)
			}
		})
	}
}

// Minutes can pass between the start of a run and its last app.
func TestInstallUpdates_ARunLooksAgainBeforeEachApp(t *testing.T) {
	icon := func(entry arp.Entry, program string) arp.Entry { entry.DisplayIcon = program; return entry }
	for name, test := range map[string]struct {
		change func(c *liveComputer) // before the run
		during func(c *liveComputer) // while the first app updates
		want   string                // the row of the second app
		asks   int
	}{
		"the person opened it": {func(c *liveComputer) { c.listed = []arp.Entry{icon(notesEntry, `C:\Example\Notes.exe`)} },
			func(c *liveComputer) { settingProcesses = processes("notes.exe") }, "Example.Notes skipped app_open true", 1},
		"the person closed it": {func(c *liveComputer) {
			entry := icon(notesEntry, `C:\Example\Notes.exe`)
			entry.LocalIdentifier = `ARP\Machine\X64\Notes`
			c.listed, c.running = []arp.Entry{entry, {LocalIdentifier: `ARP\Machine\X64\Paint`}}, []string{"notes.exe"}
		}, func(c *liveComputer) { settingProcesses = processes() }, "Example.Notes updated 2.6.0 false", 2},
		"another program updated it": {nil, func(c *liveComputer) { c.winget.versions["Example.Notes"] = []string{"2.6.0"} }, "Example.Notes present already_current 2.6.0 false", 1},
		"it has a third version":     {nil, func(c *liveComputer) { c.winget.versions["Example.Notes"] = []string{"2.5.5"} }, "Example.Notes skipped version_changed 2.5.5 false", 1},
		"it is gone":                 {nil, func(c *liveComputer) { delete(c.winget.versions, "Example.Notes") }, "Example.Notes skipped not_installed false", 1},
		"Winget has no version":      {nil, func(c *liveComputer) { c.winget.versions["Example.Notes"] = []string{""} }, "Example.Notes updated 2.6.0 false", 1},
		"Winget says no version":     {nil, func(c *liveComputer) { c.winget.err = errors.New("no version") }, "Example.Notes failed version_not_read true", 1},
		"Winget does not answer":     {nil, func(c *liveComputer) { c.winget.err = driver.ErrUpdatesUnreachable }, "Example.Notes failed unreachable true", 1},
	} {
		t.Run(name, func(t *testing.T) {
			c := live(t, test.change)
			c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
				return c.winget.works(request, func(int) { test.during(c) })
			}
			row := notes(func(u *AvailableUpdate) {
				if len(c.listed) > 0 {
					u.Listed.ID = c.listed[0].LocalIdentifier
				}
			})
			first := paint
			first.Listed = &ListedApp{ID: `ARP\Machine\X64\Paint`}
			result, said, cmdErr := liveRun(t, InstallUpdatesFlags{}, first, row)
			if cmdErr != nil {
				t.Fatal(cmdErr)
			}
			at := slices.IndexFunc(result.Apps, func(app UpdatedApp) bool { return app.Ref == "Example.Notes" })
			if got := showRows(result)[at]; got != test.want {
				t.Errorf("row = %q, want %q", got, test.want)
			}
			started := slices.Contains(c.winget.started, "Example.Notes 2.6.0")
			if updated := result.Apps[at].Status == "updated"; updated != started || updated != slices.Contains(said, "item Example.Notes updating") {
				t.Errorf("started %v, events %q", started, said)
			}
			if len(result.Permission.Asks) != test.asks {
				t.Errorf("asks = %+v, want %d", result.Permission.Asks, test.asks)
			}
			for i, ask := range result.Permission.Asks {
				if j := slices.IndexFunc(result.Apps, func(app UpdatedApp) bool { return app.Ask == i+1 }); ask.Number != i+1 || j < 0 || result.Apps[j].Ref != ask.Apps[0].Ref {
					t.Errorf("window %d is of %+v, rows %+v", i+1, ask, result.Apps)
				}
			}
		})
	}
}

func TestInstallUpdates_StopWithAFile(t *testing.T) {
	c := live(t, nil)
	stop := filepath.Join(t.TempDir(), "stop")
	c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		return c.winget.works(request, func(int) { write(t, stop, "") })
	}
	rows := []AvailableUpdate{paint, mixer, notes(nil), tool(func(u *AvailableUpdate) { u.Held = true })}
	result, said, cmdErr := liveRun(t, InstallUpdatesFlags{StopFile: stop}, rows...)
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	want := []string{"example-tool skipped held_by_package_manager 1.4 false", "Example.Paint updated 3.2 false", "Example.Mixer not_started stopped true", "Example.Notes not_started stopped true"}
	if got := showRows(result); !slices.Equal(got, want) || !result.Stopped || result.Summary.NotStarted != 2 {
		t.Errorf("rows = %q, stopped %v, %+v", got, result.Stopped, result.Summary)
	}
	if last := said[len(said)-1]; last != "summary install-updates 4 1 3 0" || !slices.Contains(said, "item Example.Mixer not_started stopped") {
		t.Errorf("events = %q", said)
	}
	if result.Permission.Asks[1].Answer != "not_asked" {
		t.Errorf("asks = %+v", result.Permission.Asks)
	}

	// The same file stops a second run before its first app. Without the file the run finds the rest.
	c.winget.started = nil
	result, _, _ = liveRun(t, InstallUpdatesFlags{StopFile: stop}, rows...)
	if len(c.winget.started) != 0 || !result.Stopped || result.Summary.NotStarted != 3 {
		t.Errorf("a second run started %q, %+v", c.winget.started, result.Summary)
	}
	result, _, _ = liveRun(t, InstallUpdatesFlags{}, rows...)
	if got, want := showRows(result)[1], "Example.Paint present already_current 3.2 false"; got != want || result.Stopped || result.Summary.Updated != 2 {
		t.Errorf("the third run says %q, want %q; %+v", got, want, result.Summary)
	}
}

// Another run can use the package managers for a long time.
func TestInstallUpdates_StopWhileItWaits(t *testing.T) {
	c := live(t, nil)
	stop := filepath.Join(t.TempDir(), "stop")
	free := holdPackageManagers(t, packageManagerLockPathFn())
	defer free()
	lines := &eventLog{t: t, before: func(line string) error {
		if strings.HasPrefix(line, "waiting package-managers") {
			write(t, stop, "")
		}
		return nil
	}}
	defer events.ActivateDefaultWriter(lines)()
	data, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: seenUpdates(t, notes(nil), tool(nil)), StopFile: stop, Events: "jsonl"})
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	result := data.(InstallUpdatesResult)
	if len(c.winget.started)+len(c.choco.started) != 0 || !result.Stopped || result.Summary.NotStarted != 2 {
		t.Errorf("rows = %q, started %q", showRows(result), c.winget.started)
	}
	if want := []string{"phase install-updates", "waiting package-managers", "item example-tool not_started stopped", "item Example.Notes not_started stopped", "summary install-updates 2 0 2 0"}; !slices.Equal(lines.said, want) {
		t.Errorf("events = %q, want %q", lines.said, want)
	}
}

// The person must not see a window of an app that they closed.
func TestInstallUpdates_StopWhenNobodyReadsTheEvents(t *testing.T) {
	for _, closed := range []string{"item Example.Paint updating", "item Example.Paint updated", "waiting permission 2 Example.Mixer", "item Example.Mixer updating"} {
		t.Run(closed, func(t *testing.T) {
			c := live(t, nil)
			lines := &eventLog{t: t, before: func(line string) error {
				if line == closed {
					return errors.New("the pipe is closed")
				}
				return nil
			}}
			defer events.ActivateDefaultWriter(lines)()
			data, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: seenUpdates(t, paint, mixer), Events: "jsonl"})
			if cmdErr != nil {
				t.Fatal(cmdErr)
			}
			result := data.(InstallUpdatesResult)
			want := []string{"Example.Paint 3.2"}
			if closed == "item Example.Paint updating" {
				want = nil // nobody saw that it starts
			}
			if !slices.Equal(c.winget.started, want) || !result.Stopped || result.Apps[1].Status != "not_started" {
				t.Errorf("started %q, want %q; %+v", c.winget.started, want, result.Apps)
			}
		})
	}
}

// Without the manager the row says so, and the others go on.
func TestInstallUpdates_AManagerThatIsNotThere(t *testing.T) {
	c := live(t, nil)
	managers := updateDriverFn
	updateDriverFn = func(goos, name string) (driver.Driver, error) {
		if name == "winget" {
			return nil, fmt.Errorf("no: %w", exec.ErrNotFound)
		}
		return managers(goos, name)
	}
	result, _, _ := liveRun(t, InstallUpdatesFlags{}, paint, tool(nil))
	if got, want := showRows(result), []string{"example-tool updated 1.5.0 false", "Example.Paint failed not_available false"}; !slices.Equal(got, want) || len(c.winget.started) != 0 {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestInstallUpdates_ADamagedListOfSavesStartsNothing(t *testing.T) {
	c := live(t, func(c *liveComputer) { c.save = windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}}`) })
	write(t, filepath.Join(c.store.Path(saves.File{}), "index.json"), "{")
	if _, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, notes(nil)); cmdErr == nil || cmdErr.Code != envelope.ErrManifestParseError || len(c.winget.started) != 0 || inUse(packageManagerLockPathFn()) {
		t.Errorf("error = %+v, started %q", cmdErr, c.winget.started)
	}
}

// slowUpdater is a package manager in another process. Its first update goes on until the test has
// closed the output.
type slowUpdater struct {
	driver.Driver
	folder string
}

func (u slowUpdater) Installed(context.Context, string) ([]string, error) {
	return []string{"1.0"}, nil
}

func (u slowUpdater) Update(_ context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	_ = os.WriteFile(filepath.Join(u.folder, request.Ref), nil, 0o600)
	for deadline := time.Now().Add(longEnough); !fileExists(filepath.Join(u.folder, "closed")) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	return driver.UpdateResult{Status: driver.StatusUpdated, Version: request.Version}, nil
}

// runWithAClosedOutput is the other process.
func runWithAClosedOutput(folder, from string) {
	SurviveClosedOutput()
	hostOSFn = func() string { return "windows" }
	readARPInventoryFn = func() []arp.Entry { return nil }
	keptSavesFn = func() *saves.Store { return saves.New(filepath.Join(folder, "saves")) }
	updateDriverFn = func(string, string) (driver.Driver, error) { return slowUpdater{folder: folder}, nil }
	answer, cmdErr := RunInstallUpdates(InstallUpdatesFlags{From: from, Events: "jsonl"})
	fmt.Println("the answer, which nobody reads")
	text, _ := json.Marshal(map[string]any{"data": answer, "error": cmdErr})
	_ = os.WriteFile(filepath.Join(folder, "answer.part"), text, 0o600)
	_ = os.Rename(filepath.Join(folder, "answer.part"), filepath.Join(folder, "answer"))
}

// An app that closes takes its end of the pipes with it. On Linux a write then ends the process,
// unless the engine prevents that.
func TestInstallUpdates_AClosedPipeEndsNoUpdate(t *testing.T) {
	folder, lock := t.TempDir(), ownPackageManagerLock(t)
	from := seenUpdates(t, app("winget", "Example.Paint", "1.0", "1.1"), app("winget", "Example.Mixer", "1.0", "1.1"))
	until := func(name string) {
		t.Helper()
		for deadline := time.Now().Add(longEnough); !fileExists(filepath.Join(folder, name)); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s never came", name)
			}
		}
	}
	process := exec.Command(os.Args[0], "-test.run=^$")
	process.Env = append(os.Environ(), otherRunKind+"=install-updates", otherRunLock+"="+lock, otherRunMarker+"="+folder, otherRunInput+"="+from)
	stdout, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := process.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Process.Kill(); _ = process.Wait() })
	until("Example.Paint")
	_, _ = stdout.Close(), stderr.Close()
	write(t, filepath.Join(folder, "closed"), "")
	until("answer")
	raw, err := os.ReadFile(filepath.Join(folder, "answer"))
	if err != nil {
		t.Fatal(err)
	}
	var answer struct{ Data InstallUpdatesResult }
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatal(err)
	}
	if got, want := showRows(answer.Data), []string{"Example.Paint updated 1.1 false", "Example.Mixer not_started stopped true"}; !slices.Equal(got, want) || !answer.Data.Stopped {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if fileExists(filepath.Join(folder, "Example.Mixer")) {
		t.Error("another app started")
	}
}

// The answer and the event say of each row that is not updated whether a new version is there all the same.
func TestInstallUpdates_TheNewVersionIsThereAllTheSame(t *testing.T) {
	for name, test := range map[string]struct {
		update driver.UpdateResult // of Example.Notes
		is     string              // before the run
		row    string
	}{
		"an error after the work":  {driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.6.0"}, "2.5.0", "failed update_failed new"},
		"a no after the work":      {driver.UpdateResult{Status: "skipped", Reason: "cancelled_by_user", Version: "2.6.0"}, "2.5.0", "failed update_failed new"},
		"a rule after the work":    {driver.UpdateResult{Status: "failed", Reason: "blocked_by_policy", Version: "2.6.0"}, "2.5.0", "failed blocked_by_policy new"},
		"somebody else updated it": {driver.UpdateResult{}, "2.6.0", "present already_current new"},
		"an error before the work": {driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.5.0"}, "2.5.0", "failed update_failed"},
		"a newer one is there":     {driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.6.1"}, "2.5.0", "failed update_failed new"},
		"closed after the work":    {driver.UpdateResult{Status: "skipped", Reason: "closed_or_not_allowed", Version: "2.6.0"}, "2.5.0", "failed update_failed new"},
		"open, and it is new":      {driver.UpdateResult{Status: "skipped", Reason: "app_open", Version: "2.6.1"}, "2.5.0", "skipped app_open new"},
		"nobody saw a version":     {driver.UpdateResult{Status: "failed", Reason: "update_failed"}, "2.5.0", "failed update_failed"},
		"it is updated":            {driver.UpdateResult{Status: "updated", Version: "2.6.0"}, "2.5.0", "updated"},
	} {
		t.Run(name, func(t *testing.T) {
			c := live(t, nil)
			c.winget.versions["Example.Notes"] = []string{test.is}
			c.winget.update["Example.Notes"] = c.winget.answers(test.update)
			result, said, cmdErr := liveRun(t, InstallUpdatesFlags{}, notes(nil))
			if cmdErr != nil {
				t.Fatal(cmdErr)
			}
			if !slices.Contains(said, "item Example.Notes "+test.row) {
				t.Errorf("the events are %q, want %q", said, test.row)
			}
			if app := result.Apps[0]; app.NewVersionPresent != strings.HasSuffix(test.row, " new") {
				t.Errorf("%+v", app)
			}
		})
	}
	// A new build of Flatpak can have the version of the old one.
	app := UpdatedApp{Source: "flatpak", Newest: true, Version: "4.1", Available: "4.1"}
	app.finish(driver.UpdateResult{Status: "failed", Reason: "unreachable", Version: "4.1"}, []string{"4.1"}, "linux")
	if app.seeNewVersion(false); app.NewVersionPresent {
		t.Errorf("%+v", app)
	}
	// Without an offered version, another one than before is the newest.
	app = UpdatedApp{Source: "flatpak", Newest: true, Version: "4.1"}
	app.finish(driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "4.2"}, []string{"4.1"}, "linux")
	if !app.NewVersionPresent {
		t.Errorf("%+v", app)
	}
}

// Without a dry run, nobody told the person that some installers close an open app.
func TestInstallUpdates_TheStartSaysThatTheAppCanBeOpen(t *testing.T) {
	live(t, nil)
	var said strings.Builder
	stop := events.ActivateDefaultWriter(&said)
	_, failure := RunInstallUpdates(InstallUpdatesFlags{From: seenUpdates(t, notes(nil)), Events: "jsonl"})
	stop()
	if failure != nil {
		t.Fatal(failure)
	}
	for line := range strings.Lines(said.String()) {
		if strings.Contains(line, `"updating"`) {
			if !strings.Contains(line, "Endstate cannot tell whether Example Notes is open.") {
				t.Errorf("the start says %s", line)
			}
			return
		}
	}
	t.Errorf("no start in %s", said.String())
}

func TestInstallUpdates_AtATerminalTooItSaysThatTheAppCanBeOpen(t *testing.T) {
	live(t, nil)
	from := seenUpdates(t, notes(nil))
	for _, dryRun := range []bool{false, true} {
		var result interface{}
		raw := captureStderr(t, func() {
			var failure *envelope.Error
			if result, failure = RunInstallUpdates(InstallUpdatesFlags{From: from, DryRun: dryRun}); failure != nil {
				t.Error(failure)
			}
		})
		if dryRun { // its answer says it
			raw += result.(InstallUpdatesResult).Apps[0].Message
		}
		if strings.Count(raw, "Endstate cannot tell whether Example Notes is open.") != 1 {
			t.Errorf("dry run %v says %q", dryRun, raw)
		}
	}
}
