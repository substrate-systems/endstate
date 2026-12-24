// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// updateApp is one app as it really is. The run knows of it only what it reads.
type updateApp struct {
	AppName
	version  string // "" when it is not installed
	offered  string
	program  string // known to Windows, for an app that can be open
	open     bool
	scope    string // of its uninstall entry
	inSave   bool
	held     bool // in the save
	byHand   bool // held by the package manager
	restart  bool // its last update waits for a restart
	outcome  string
	inFile   bool
	starts   int
	rowSaw   string // its version when its row was made
	rowOpen  bool
	finished int // rows in the events
}

// updateComputer is an invented computer with everything that can go wrong on it.
type updateComputer struct {
	*testing.T
	mu       sync.Mutex
	rand     *rand.Rand
	goos     string
	programs *programs
	store    *saves.Store
	apps     []*updateApp
	lock     string

	steps   int    // until the end of the run, and never when it is 0
	how     string // it ends: the power goes, or somebody ends the program
	dead    bool
	busy    atomic.Pointer[updateApp]
	running int       // the program of the update, when it outlived its run
	cutOff  []AppName // what scan may name as cut off; an empty name: nothing
	due     map[AppName]bool
	mayBe   map[AppName]bool // recorded or not, because the run ended in between
	allowed int              // starts of one app
	stop    string
	closed  bool
	beside  func()
	during  string // what else happens while an app updates
	said    []string
}

var outcomes = []string{"works", "works", "works", "restart", "nothing", "fails", "fails but works", "no", "no but works", "manager is gone", "no internet", "is open", "by hand", "cannot look", "leaves an installer", "opens the app"}

// step is a place where a run can end.
func (c *updateComputer) step() {
	c.mu.Lock()
	if !c.dead && c.steps > 0 {
		if c.steps--; c.steps == 0 {
			c.dead = true
			if c.how == "power" {
				c.programs.mu.Lock()
				c.programs.list = c.programs.list[:1]
				c.programs.mu.Unlock()
			}
		}
	}
	dead := c.dead
	c.mu.Unlock()
	if dead {
		runtime.Goexit()
	}
}

func (c *updateComputer) app(source, ref string) *updateApp {
	at := slices.IndexFunc(c.apps, func(a *updateApp) bool { return a.Source == source && strings.EqualFold(a.Ref, ref) })
	if at < 0 {
		return nil
	}
	return c.apps[at]
}

type updateManager struct {
	driver.Driver
	*updateComputer
	source string
}

type updateManagerWithList struct{ updateManager }

func (m updateManagerWithList) States(ctx context.Context) (map[string]driver.AppState, error) {
	m.step()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	states := map[string]driver.AppState{}
	for _, app := range m.apps {
		if app.Source == m.source && app.version != "" {
			states[strings.ToLower(app.Ref)] = driver.AppState{Versions: []string{app.version}, Open: app.open, OpenKnown: m.goos == "linux"}
		}
	}
	return states, nil
}

func (m updateManager) Installed(_ context.Context, ref string) ([]string, error) {
	m.step()
	if app := m.app(m.source, ref); app != nil && app.version != "" {
		return []string{app.version}, nil
	}
	return nil, nil
}

func (m updateManager) Update(_ context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	app := m.app(m.source, request.Ref)
	if app == nil {
		m.Errorf("%s:%s is no app of this computer", m.source, request.Ref)
		return driver.UpdateResult{Status: driver.StatusFailed}, nil
	}
	app.starts++
	switch {
	case !app.inFile, request.Version != app.offered && m.source != "flatpak":
		m.Errorf("%s starts with version %s, and the file has %v %s", app.Ref, request.Version, app.inFile, app.offered)
	case app.starts > m.allowed:
		m.Errorf("%s starts %d times", app.Ref, app.starts)
	case app.held && m.source != "flatpak", app.byHand, app.restart, m.goos == "windows" && app.open && app.program != "":
		m.Errorf("it must not start: %+v", app)
	case m.busy.Load() != nil, !inUse(m.lock):
		m.Errorf("%s starts beside %+v or without the lock", app.Ref, m.busy.Load())
	}
	if fileExists(m.stop) || m.closed {
		m.Errorf("%s starts after a stop", app.Ref)
	}
	m.busy.Store(app)
	before, program := app.version, 0
	result := func(status, reason, version string) (driver.UpdateResult, error) {
		m.step()
		m.busy.Store(nil)
		if program > 0 {
			m.cutOff = []AppName{{}}
		}
		if status == driver.StatusUpdated && app.outcome == "restart" {
			app.restart, m.mayBe[app.AppName] = true, true
			return driver.UpdateResult{Status: status, Version: version, RebootRequired: true}, nil
		}
		return driver.UpdateResult{Status: status, Reason: reason, Version: version}, errors.New("a text of the package manager")
	}
	m.step()
	if app.outcome == "manager is gone" {
		return result(driver.StatusFailed, driver.ReasonNotAvailable, before)
	}
	if m.source == "chocolatey" {
		m.cutOff = append(m.cutOff, AppName{}) // its window replaces what scan said before
		request.Watch.Ask()
		m.step()
		if strings.HasPrefix(app.outcome, "no") && app.outcome != "nothing" && app.outcome != "no internet" {
			return result(driver.StatusSkipped, driver.ReasonCancelledByUser, before)
		}
	}
	program = m.programs.start(os.Getpid(), `C:\Example\manager.exe`)
	m.cutOff, m.running = []AppName{app.AppName}, program
	request.Watch.Start(program)
	m.step()
	m.happens(app)
	child := 0
	switch app.outcome {
	case "leaves an installer":
		child = m.programs.start(program, setupProgram)
		time.Sleep(3 * installerLook)
	case "opens the app":
		m.programs.start(program, paintProgram)
		time.Sleep(3 * installerLook)
	}
	m.step()
	if slices.Contains([]string{"works", "restart", "fails but works", "no but works", "cannot look", "leaves an installer", "opens the app"}, app.outcome) {
		app.version = app.offered
	}
	m.step()
	m.programs.end(program)
	if child > 0 {
		m.running = child
		time.AfterFunc(5*installerLook, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if !m.dead {
				m.programs.end(child)
			}
		})
	}
	request.Watch.End()
	if slices.ContainsFunc(m.programs.now(), func(id int) bool { return id == child || id == program }) {
		m.Errorf("the run goes on beside the installer of %s", app.Ref)
	}
	m.running = 0
	switch app.outcome {
	case "nothing":
		return result(driver.StatusFailed, driver.ReasonVersionUnchanged, app.version)
	case "fails", "fails but works":
		return result(driver.StatusFailed, driver.ReasonUpdateFailed, app.version)
	case "no", "no but works":
		switch app.Source {
		case "winget":
			return result(driver.StatusSkipped, driver.ReasonClosedOrNotAllowed, app.version)
		case "chocolatey":
			return result(driver.StatusSkipped, driver.ReasonInstallerClosed, app.version)
		}
		return result(driver.StatusFailed, driver.ReasonUpdateFailed, app.version) // Flatpak has no such code
	case "no internet":
		return result(driver.StatusFailed, driver.ReasonUnreachable, app.version)
	case "is open":
		app.open = true
		return result(driver.StatusSkipped, driver.ReasonAppOpen, app.version)
	case "by hand":
		return result(driver.StatusFailed, driver.ReasonUpdateByHand, app.version)
	case "cannot look":
		return result(driver.StatusFailed, driver.ReasonUpdateFailed, "")
	}
	return result(driver.StatusUpdated, "", app.version)
}

func (p *programs) now() (ids []int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, process := range p.list {
		ids = append(ids, process.ID)
	}
	return ids
}

// happens is what the person and other programs do while an app updates.
func (c *updateComputer) happens(now *updateApp) {
	other := c.apps[c.rand.Intn(len(c.apps))]
	if other == now || other.finished > 0 {
		other = nil
	}
	switch c.during {
	case "stop":
		write(c.T, c.stop, "")
	case "close":
		c.closed = true
	case "open":
		if other != nil {
			other.open = !other.open
		}
	case "change":
		if other != nil {
			other.version = []string{"", "1.7", other.offered}[c.rand.Intn(3)]
		}
	case "beside":
		c.beside()
	}
	c.during = ""
}

// Write gets the events of a run.
func (c *updateComputer) Write(line []byte) (int, error) {
	event := readSample[sampleEvent](c.T, line)
	c.step()
	if event.Event == "item" && event.Status != "updating" {
		if app := c.app(event.Driver, event.ID); app != nil {
			app.rowSaw, app.rowOpen = app.version, app.open
			app.finished++
			if app.restart && event.RebootRequired {
				c.due[app.AppName] = true
			}
		}
	}
	if c.closed {
		return 0, errors.New("the pipe is closed")
	}
	c.said = append(c.said, strings.TrimSpace(fmt.Sprint(event.Event, " ", event.For, event.Driver, ":", event.ID, " ", event.Status)))
	return len(line), nil
}

func (c *updateComputer) RunningProcessBasenames(context.Context) (names []string, err error) {
	for _, app := range c.apps {
		if app.open && app.program != "" {
			names = append(names, app.program)
		}
	}
	return names, nil
}

// packages is what the package managers of Windows list after a run.
func (c *updateComputer) packages(flags CaptureFlags) (found []enumeratedCapturePackage, _ []CommandWarning, _ *envelope.Error) {
	c.step()
	for _, source := range []string{"winget", "msstore", "chocolatey"} {
		flags.answered(source, nil)
	}
	for _, app := range c.apps {
		if app.version == "" {
			continue
		}
		pkg := driver.InstalledPackage{Ref: app.Ref, DisplayName: app.Ref, Version: app.version, Source: app.Source, InventoryRelationshipKnown: true}
		if app.scope != "" {
			pkg.InventoryLocalIdentifiers = []string{`ARP\` + app.scope + `\X64\` + app.Ref}
		}
		found = append(found, enumeratedCapturePackage{Driver: app.Source, Package: pkg})
	}
	return found, nil, nil
}

// savedVersions gives the version of each app of the newest save, and what else the save says of it.
func (c *updateComputer) savedVersions() (versions, rest map[AppName]string) {
	c.Helper()
	list, err := c.store.Read()
	current, there := list.CurrentSave()
	if err != nil || !there {
		if err != nil {
			c.Errorf("the saves: %v", err)
		}
		return nil, nil
	}
	kept, err := readKept(c.store, current)
	if err != nil {
		c.Errorf("the save: %v", err)
		return nil, nil
	}
	versions, rest = map[AppName]string{}, map[AppName]string{}
	for i, app := range keptContent(kept.save).Apps {
		name := AppName{app.Source, app.Ref}
		versions[name], rest[name] = app.Version, kept.save.Apps[i].ID+" "+kept.save.Apps[i].Version
	}
	return versions, rest
}

// checkSave compares the save after a run with the one before, and with the computer.
func (c *updateComputer) checkSave(result *InstallUpdatesResult, before, rest map[AppName]string) {
	c.Helper()
	versions, restNow := c.savedVersions()
	if !maps.Equal(rest, restNow) {
		c.Errorf("the save has %q and had %q", restNow, rest)
	}
	changed := false
	for name, version := range versions {
		app := c.app(name.Source, name.Ref)
		want := before[name]
		if result != nil && app.version != "" && !app.held && c.goos == "windows" {
			want = app.version
		}
		if changed = changed || version != before[name]; version != want && (result != nil || version != before[name] && version != app.version) {
			c.Errorf("the save has %s %q and had %q, and the app is on %q; %+v", name, version, before[name], app.version, result)
		}
	}
	if result == nil {
		return
	}
	status := map[bool]string{true: "saved", false: "nothing_to_save"}[changed]
	if len(rest) == 0 {
		status = "no_save"
	}
	if c.goos == "windows" && result.Save.Status != status {
		c.Errorf("save = %+v, want %s", result.Save, status)
	}
	for _, row := range result.Apps {
		name := AppName{row.Source, row.Ref}
		if want := versions[name] != "" && versions[name] == row.InstalledVersion; len(rest) > 0 && row.InstalledVersion != "" && (row.InSave == nil || *row.InSave != want) {
			c.Errorf("%s has inSave %v, and the save has %q", row.Ref, row.InSave, versions[name])
		}
	}
	for _, also := range result.AlsoChanged {
		if versions[also.AppName] != also.To || before[also.AppName] != also.From || slices.ContainsFunc(result.Apps, func(row UpdatedApp) bool { return row.Source == also.Source && row.Ref == also.Ref }) {
			c.Errorf("alsoChanged has %+v, and the save went from %q to %q", also, before[also.AppName], versions[also.AppName])
		}
	}
}

func newUpdateComputer(t *testing.T, random *rand.Rand) *updateComputer {
	c := &updateComputer{T: t, rand: random, goos: []string{"windows", "windows", "linux"}[random.Intn(3)], programs: newPrograms(), cutOff: []AppName{{}}, due: map[AppName]bool{}, mayBe: map[AppName]bool{}}
	one := func(of ...string) string { return of[random.Intn(len(of))] }
	var listed []arp.Entry
	var saved []string
	for i := range 3 + random.Intn(4) {
		app := &updateApp{version: "1.0", offered: "2.0"}
		app.Source, app.Ref = "flatpak", fmt.Sprintf("org.example.App%d", i)
		if c.goos == "windows" {
			app.Source, app.Ref = one("winget", "winget", "chocolatey"), fmt.Sprintf("Example.App%d", i)
			app.byHand = random.Intn(12) == 0
			if app.scope = one("", "User", "Machine"); app.scope != "" {
				entry := arp.Entry{LocalIdentifier: `ARP\` + app.scope + `\X64\` + app.Ref, Key: app.Ref, Publisher: "Example"}
				if random.Intn(2) == 0 {
					app.program = fmt.Sprintf("app%d.exe", i)
					entry.DisplayIcon = `C:\Example\` + app.program
				}
				listed = append(listed, entry)
			}
		}
		if app.inSave = random.Intn(2) == 0; app.inSave {
			version := ""
			if app.held = random.Intn(4) == 0; app.held {
				version = `, "version": "1.0"`
			}
			saved = append(saved, fmt.Sprintf(`{"id": "app%d", "driver": %q, "refs": {%q: %q}%s}`, i, app.Source, c.goos, app.Ref, version))
		}
		c.apps = append(c.apps, app)
	}
	computer := updating{goos: c.goos, listed: listed, programs: c.programs, managers: map[string]driver.Driver{
		"winget":     updateManager{updateComputer: c, source: "winget"},
		"chocolatey": updateManagerWithList{updateManager{updateComputer: c, source: "chocolatey"}},
		"flatpak":    updateManagerWithList{updateManager{updateComputer: c, source: "flatpak"}},
	}}
	if len(saved) > 0 {
		computer.save = windowsSave(strings.Join(saved, ","))
		if c.goos == "windows" {
			computer.save = strings.Replace(computer.save, "{", fmt.Sprintf(`{"computerId": %q, `, computerID()), 1)
		}
	}
	if c.goos == "windows" {
		c.programs.boot = "" // it has no name for a start of the computer
	}
	c.store = computer.use(t)
	settingProcesses = c
	enumerate, capture := enumerateCapturePackagesFn, captureGOOSFn
	t.Cleanup(func() { enumerateCapturePackagesFn, captureGOOSFn = enumerate, capture })
	captureGOOSFn = hostOSFn
	enumerateCapturePackagesFn = c.packages
	installerLook = time.Millisecond
	c.lock = packageManagerLockPathFn()
	started := computerStartedFn
	computerStartedFn = func() (time.Time, error) { c.step(); return started() }
	list := processListFn
	processListFn = func() (processes []proclist.Process, err error) {
		c.mu.Lock()
		dead := c.dead
		c.mu.Unlock()
		if dead {
			runtime.Goexit() // the threads of a run end with it
		}
		return list()
	}
	return c
}

var (
	stillOn = regexp.MustCompile(`is still on version (\S+)\.|stays on version (\S+)\.`)
	isThere = regexp.MustCompile(`version (\S+) is there\.`)
)

// run starts the command, and gives nil when the run did not come to its end.
func (c *updateComputer) run(flags InstallUpdatesFlags) (*InstallUpdatesResult, *envelope.Error) {
	packageManagers = &packageManagerUse{}
	var answer *InstallUpdatesResult
	var failure *envelope.Error
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		data, cmdErr := RunInstallUpdates(flags)
		if failure = cmdErr; cmdErr == nil {
			result := data.(InstallUpdatesResult)
			answer = &result
		}
	}()
	select {
	case <-ended:
	case <-time.After(longEnough):
		c.Fatalf("the run waits without an end; the file says %+v, the programs are %v, the lock is used: %v; events %q", readInstallerFile(), c.programs.now(), inUse(c.lock), c.said)
	}
	return answer, failure
}

// checkRows compares each sentence of an answer with the computer as it was then.
func (c *updateComputer) checkRows(result InstallUpdatesResult, before map[AppName]string, saw func(*updateApp) string) {
	c.Helper()
	counts := InstallUpdatesSummary{Total: len(result.Apps)}
	for _, row := range result.Apps {
		app := c.app(row.Source, row.Ref)
		is, bad := saw(app), func(why string) { c.Helper(); c.Errorf("%s: %+v, and the app is %+v", why, row, app) }
		if row.InstalledVersion != "" && row.InstalledVersion != is {
			bad("another version")
		}
		if found := stillOn.FindStringSubmatch(row.Message); found != nil && found[1]+found[2] != is {
			bad("the message names another version")
		}
		if found := isThere.FindStringSubmatch(row.Message); found != nil && (found[1] != is || is == before[app.AppName] || row.CanRetry) {
			bad("the message says that a new version is there")
		}
		if strings.Contains(row.Message, "package manager") {
			bad("a text of the package manager")
		}
		if there := row.InstalledVersion != "" && is == app.offered && row.Status != "updated"; row.NewVersionPresent != there {
			bad("newVersionPresent")
		}
		started := app.starts > 0
		switch row.Status {
		case "updated":
			counts.Updated++
			if is != app.offered || !started {
				bad("it is not updated")
			}
			if row.RebootRequired != app.restart {
				bad("the restart")
			}
		case "present":
			counts.Present++
			if is != app.offered {
				bad("it is not present")
			}
		case "skipped":
			counts.Skipped++
			switch row.Reason {
			case "not_installed":
				if is != "" {
					bad("it is there")
				}
			case "version_changed":
				if is == "" || is == before[app.AppName] && is == row.Version || is == app.offered {
					bad("it has no third version")
				}
			case "held_in_save":
				if !app.held {
					bad("nobody holds it")
				}
			case "held_by_package_manager":
				if !app.byHand {
					bad("nobody holds it")
				}
			case "app_open":
				if !app.rowOpen && c.allowed == 1 {
					bad("it is closed")
				}
			case "cancelled_by_user":
				if app.outcome != "no" && app.outcome != "no but works" || row.Source != "chocolatey" || row.Permission != "needed" {
					bad("nobody said no")
				}
			case "installer_closed":
				if !started || app.outcome != "no" && app.outcome != "no but works" || row.Permission != "not_needed" && row.Source != "chocolatey" {
					bad("nobody closed its installer")
				}
			case "closed_or_not_allowed":
				if !started || app.outcome != "no" && app.outcome != "no but works" || row.Permission == "not_needed" || row.Source != "winget" {
					bad("Endstate knows better")
				}
			default:
				bad("no known reason")
			}
		case "failed":
			counts.Failed++
			if row.Reason == "reboot_required" && !app.restart {
				bad("no restart is due")
			}
			if row.Reason == "version_not_read" && started {
				bad("it started")
			}
			if row.Reason != "reboot_required" && row.Reason != "version_not_read" && !started {
				bad("nothing started")
			}
			if row.InstalledVersion == app.offered && row.CanRetry {
				bad("there is nothing to try again")
			}
		case "not_started":
			counts.NotStarted++
			if started && c.allowed == 1 {
				bad("it started")
			}
			if !result.Stopped {
				bad("the run says that it was not stopped")
			}
		default:
			bad("no known status")
		}
	}
	if counts != result.Summary {
		c.Errorf("summary = %+v, want %+v", result.Summary, counts)
	}
	if result.Stopped && !fileExists(c.stop) && !c.closed {
		c.Error("nobody stopped the run")
	}
	for i, ask := range result.Permission.Asks {
		app := c.app(ask.Apps[0].Source, ask.Apps[0].Ref)
		no := app.outcome == "no" || app.outcome == "no but works"
		program := app.starts > 0 && app.outcome != "manager is gone" && !(app.Source == "chocolatey" && no)
		if ask.Number != i+1 || ask.Answer == "given" && !program || ask.Answer == "refused" && !no || c.allowed == 1 && ask.Answer == "not_asked" && program && app.outcome != "by hand" ||
			!slices.Contains([]string{"given", "refused", "not_asked", "unknown"}, ask.Answer) {
			c.Errorf("window %+v, and the app is %+v", ask, app)
		}
	}
}

// checkFiles compares what the engine remembers with the computer.
func (c *updateComputer) checkFiles() {
	c.Helper()
	if got := interruptedUpdate(); got == nil && !slices.Contains(c.cutOff, AppName{}) || got != nil && !slices.Contains(c.cutOff, got.AppName) {
		c.Errorf("cut off = %+v, want one of %+v", got, c.cutOff)
	}
	due, err := dueRestarts()
	if err != nil {
		c.Error(err)
	}
	names := map[AppName]bool{}
	for _, app := range due {
		if app.Reason != "" {
			c.Errorf("due = %+v", app)
		}
		if names[app.AppName] = true; c.mayBe[app.AppName] {
			c.due[app.AppName] = true
		}
	}
	if !reflect.DeepEqual(names, c.due) {
		c.Errorf("restarts = %v, want %v", names, c.due)
	}
	for _, app := range c.apps {
		app.restart = c.due[app.AppName] // nobody can know one that was not recorded
	}
	clear(c.mayBe)
}

// One computer goes through some runs. Nothing that ends a run between two steps may make the next
// answer wrong or start something that the person did not choose.
func TestInstallUpdates_GeneratedRuns(t *testing.T) {
	sequences := int64(60)
	if testing.Short() {
		sequences = 20
	}
	for seed := range sequences {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) { aSequenceOfRuns(t, rand.New(rand.NewSource(seed))) })
		if t.Failed() {
			return // the same fault, again and again
		}
	}
}

func aSequenceOfRuns(t *testing.T, random *rand.Rand) {
	c := newUpdateComputer(t, random)
	withPatience(t, time.Hour)
	uses := packageManagers
	t.Cleanup(func() { packageManagers = uses })
	defer time.Sleep(5 * installerLook) // the last look of a run that ended
	defer events.ActivateDefaultWriter(c)()
	for range 4 {
		var rows []AvailableUpdate
		var only []string
		versions := map[AppName]string{}
		c.allowed, c.closed, c.said = 1, false, nil
		c.stop = filepath.Join(t.TempDir(), "stop")
		for _, app := range c.apps {
			if app.version == app.offered && random.Intn(3) > 0 {
				app.offered = fmt.Sprint(app.offered, ".1") // a newer one came out
			}
			app.starts, app.finished, app.open = 0, 0, random.Intn(4) == 0
			app.outcome = outcomes[random.Intn(len(outcomes))]
			if app.Source == "flatpak" && app.outcome == "restart" {
				app.outcome = "works"
			}
			versions[app.AppName] = app.version
			seen := app.version
			if seen == "" || seen == app.offered || random.Intn(10) == 0 {
				seen = "0.9" // an old file
			}
			row := AvailableUpdate{Source: app.Source, Ref: app.Ref, Version: seen, Available: app.offered, Held: app.byHand}
			if app.scope != "" {
				row.Listed = &ListedApp{ID: `ARP\` + app.scope + `\X64\` + app.Ref}
			}
			if random.Intn(5) > 0 {
				rows = append(rows, row)
				if app.inFile = random.Intn(5) > 0; app.inFile {
					only = append(only, app.Source+":"+app.Ref)
				}
			} else {
				app.inFile = false
			}
		}
		if len(only) == 0 {
			continue
		}
		flags := InstallUpdatesFlags{From: seenUpdates(t, rows...), Only: strings.Join(only, ","), StopFile: c.stop, Events: "jsonl"}
		c.steps, c.how = 0, []string{"power", "killed"}[random.Intn(2)]
		if random.Intn(2) == 0 {
			c.steps = 1 + random.Intn(12*len(only))
		}
		if random.Intn(8) == 0 {
			write(t, c.stop, "")
		}
		c.during = []string{"", "stop", "close", "open", "change", "beside"}[random.Intn(6)]
		beside := make(chan func(), 1)
		besideRuns := false
		c.beside = func() {
			besideRuns, c.allowed = true, 2
			packageManagers = &packageManagerUse{}
			second := random.Intn(2) == 0
			go func() {
				check := func() {}
				defer func() { beside <- check }() // also when the power goes
				if second {
					quiet := flags
					quiet.Events = ""
					data, cmdErr := RunInstallUpdates(quiet)
					check = func() {
						if cmdErr != nil {
							t.Errorf("the second run: %+v", cmdErr)
							return
						}
						c.checkRows(data.(InstallUpdatesResult), versions, func(app *updateApp) string { return app.version })
					}
					return
				}
				release, busy, ok := takePackageManagers(context.Background(), func(*installerFile) {}, false) // as the daily run does
				if busy != nil || !ok {
					t.Errorf("the daily run: %+v", busy)
					return
				}
				defer release()
				c.step() // it can have ended too
				if app := c.busy.Load(); app != nil {
					t.Errorf("the daily run looks while %s updates", app.Ref)
				}
			}()
		}
		had, rest := c.savedVersions()
		result, failure := c.run(flags)
		check := func() {}
		if besideRuns {
			check = <-beside
		}
		c.mu.Lock()
		dead := c.dead
		c.steps = 0
		c.mu.Unlock()
		switch {
		case failure != nil:
			t.Fatalf("the run: %+v", failure)
		case result != nil:
			if !besideRuns {
				c.checkRows(*result, versions, func(app *updateApp) string { return app.rowSaw })
				for _, app := range c.apps {
					if want := map[bool]int{true: 1}[app.inFile]; app.finished != want {
						t.Errorf("%s ends %d times in the events, want %d", app.Ref, app.finished, want)
					}
					updating := fmt.Sprintf("item %s:%s updating", app.Source, app.Ref)
					if started := app.starts > 0; !c.closed && started != slices.Contains(c.said, updating) {
						t.Errorf("%s started: %v, events %q", app.Ref, started, c.said)
					}
				}
			}
		case !dead:
			t.Fatal("no answer")
		}
		if !dead {
			check()
		}
		for tries := 0; c.dead && inUse(c.lock) && tries < 20; tries++ {
			runtime.GC() // a process that ends closes its files, and these runs share one
			time.Sleep(5 * time.Millisecond)
		}
		if inUse(c.lock) {
			t.Error("somebody holds the lock")
		}
		if besideRuns {
			result = nil // the other run may have written the save after this one
		}
		c.checkSave(result, had, rest)
		if c.dead {
			c.afterTheEnd(flags)
		}
		c.checkFiles()
		if random.Intn(3) == 0 {
			c.restarts()
			c.checkFiles()
		}
		if t.Failed() {
			t.Logf("events: %q", c.said)
			return
		}
	}
}

// restarts is a real restart of the computer.
func (c *updateComputer) restarts() {
	c.programs.mu.Lock()
	c.programs.list, c.programs.started = c.programs.list[:1], time.Now()
	if c.programs.boot != "" {
		c.programs.boot += "+"
	}
	c.programs.mu.Unlock()
	clear(c.due)
	clear(c.mayBe)
	for _, app := range c.apps {
		app.restart = false
	}
}

// afterTheEnd brings the computer back after a run that did not end by itself.
func (c *updateComputer) afterTheEnd(flags InstallUpdatesFlags) {
	c.Helper()
	time.Sleep(3 * installerLook)
	c.mu.Lock()
	c.dead, c.steps = false, 0
	c.mu.Unlock()
	c.programs.mu.Lock()
	c.programs.list[0].Born++ // the next run is another process
	c.programs.mu.Unlock()
	app := c.busy.Swap(nil)
	c.during = ""
	if app == nil {
		c.running = 0
	}
	if c.how == "power" {
		c.running = 0
		c.restarts()
		return
	}
	if !slices.Contains(c.programs.now(), c.running) {
		return
	}
	// Its installer goes on alone. Nobody may start another one, and nobody waits without an end.
	starts := app.starts
	installerPatience = 0
	for _, dry := range []bool{false, true} {
		flags.DryRun = dry
		if _, failure := c.run(flags); failure == nil || failure.Code != envelope.ErrInstallerRunning || failure.Detail.(map[string]string)["ref"] != app.Ref {
			c.Errorf("beside the installer of %s: %+v", app.Ref, failure)
		}
	}
	installerPatience = time.Hour
	if app.starts != starts {
		c.Errorf("%s started again", app.Ref)
	}
	if got := interruptedUpdate(); got != nil {
		c.Errorf("its installer still runs, and %+v is cut off", got)
	}
	c.programs.end(c.running)
	c.running = 0
}
