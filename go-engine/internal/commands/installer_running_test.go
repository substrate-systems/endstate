// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

func withPatience(t *testing.T, patience time.Duration) {
	old := installerPatience
	t.Cleanup(func() { installerPatience = old })
	installerPatience = patience
}

// asAnotherProcess makes the next command one of another process: it does not share the lock.
func asAnotherProcess(t *testing.T) {
	old := packageManagers
	t.Cleanup(func() { packageManagers = old })
	packageManagers = &packageManagerUse{}
}

const (
	setupProgram = `C:\Users\Example\AppData\Local\Temp\is-1.tmp\setup.exe`
	paintProgram = `C:\Program Files\Example\Paint.exe`
)

func TestInstaller_TheFileNamesItWhileItRuns(t *testing.T) {
	c := live(t, nil)
	began := time.Now().Add(-time.Second)
	var seen *installerFile
	c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		return c.winget.works(request, func(process int) {
			if seen = readInstallerFile(); seen == nil || seen.Process != process || !seen.runs() {
				t.Errorf("the file says %+v, want the process %d", seen, process)
			}
			if interruptedUpdate() != nil {
				t.Error("an update that runs counts as cut off")
			}
		})
	}
	if _, said, _ := liveRun(t, InstallUpdatesFlags{}, paint, mixer); slices.ContainsFunc(said, func(line string) bool { return strings.HasPrefix(line, "waiting installer") }) {
		t.Errorf("a short update waits for its installer: %q", said)
	}
	if seen == nil || seen.Source != "winget" || seen.Ref != "Example.Paint" || seen.Name != "Example Paint" || seen.Since.Before(began) || seen.Asking || seen.Boot != "one" {
		t.Errorf("the file said %+v", seen)
	}
	if fileExists(installerFilePath()) {
		t.Error("the file stays after the update")
	}
}

// A kill directly after the start leaves a file that names this run, so the next look says that an update
// was cut off.
func TestInstaller_TheFileIsThereBeforeTheStart(t *testing.T) {
	c := live(t, nil)
	c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		request.Watch.Prepare()
		file := readInstallerFile()
		if file == nil || file.Process != os.Getpid() || file.Asking || file.Ref != "Example.Paint" || !file.runs() || interruptedUpdate() != nil {
			t.Fatalf("the file says %+v", file)
		}
		c.programs.end(os.Getpid())
		if cut := interruptedUpdate(); cut == nil || cut.Ref != "Example.Paint" {
			t.Errorf("after the end of this run it is %+v", cut)
		}
		return c.winget.works(request, func(process int) {
			if file := readInstallerFile(); file == nil || file.Process != process {
				t.Errorf("after the start, the file says %+v", file)
			}
		})
	}
	if _, _, err := liveRun(t, InstallUpdatesFlags{}, paint); err != nil {
		t.Fatal(err)
	}
	if fileExists(installerFilePath()) {
		t.Error("the file stays")
	}

	// A program that does not start leaves the update of before as it was.
	left := aLeftFile(proclist.Process{ID: 7, Born: 7}, time.Hour)
	leaveInstaller(t, left)
	c.winget.update["Example.Mixer"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		request.Watch.Prepare()
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonNotAvailable}, errors.New("no program")
	}
	if _, _, err := liveRun(t, InstallUpdatesFlags{}, mixer); err != nil {
		t.Fatal(err)
	}
	if cut := interruptedUpdate(); cut == nil || cut.Ref != "Example.Paint" {
		t.Errorf("the update of before is %+v", cut)
	}
}

// The ten minutes can be over in the moment in which the update ends.
func TestInstaller_TheTimeIsOverAfterTheEnd(t *testing.T) {
	live(t, nil)
	var said bytes.Buffer
	watch := watchInstaller(events.NewEmitterWithWriter("run", true, &said), UpdatedApp{Source: "winget", Ref: "Example.Paint"})
	watch.onStarting()
	watch.takesLong(watch.file.item())
	if !strings.Contains(said.String(), `"installer"`) {
		t.Fatalf("a long update says %q", said.String())
	}
	watch.close()
	said.Reset()
	watch.takesLong(watch.file.item())
	if said.Len() > 0 {
		t.Errorf("an update that has ended says %q", said.String())
	}
}

func TestLeftFiles(t *testing.T) {
	t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
	c := live(t, nil)
	folder, old := t.TempDir(), leftFilesFolderFn
	defer func() { leftFilesFolderFn = old }()
	leftFilesFolderFn = func() string { return folder }
	beside := filepath.Dir(installerFilePath())
	running, gone := strconv.Itoa(c.programs.start(1, "")), strconv.Itoa(c.programs.start(1, ""))
	id, _ := strconv.Atoi(gone)
	c.programs.end(id)
	stay, go_ := map[string]bool{}, map[string]bool{}
	put := func(stays bool, elements ...string) {
		path := filepath.Join(elements...)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		if stays {
			stay[path] = true
		} else {
			go_[path] = true
		}
	}
	for maker, stays := range map[string]bool{gone: false, running: true, strconv.Itoa(os.Getpid()): true} {
		put(stays, folder, "endstate-save-"+maker+"-11", "newest.endstate")
		put(stays, folder, "endstate-update-"+maker+"-11.txt")
		put(stays, folder, "endstate-output-"+maker+"-11.txt")
		put(stays, folder, "endstate-task-"+maker+"-11.xml")
		put(true, folder, "endstate-ask-"+maker+"-11", "ask") // Homebrew can ask again
		for _, name := range []string{"endstate-apply-", "endstate-capture-bundle-", "endstate-legacy-capture-", ".endstate-stage-", ".endstate-config-dry-run-"} {
			put(stays, bundle.UnpackPlace(), name+maker+"-11", "manifest.jsonc")
		}
		put(stays, folder, "endstate-apply-"+maker+"-11", "manifest.jsonc") // where an earlier version unpacked
		put(stays, beside, ".endstate-write-"+maker+"-11")
	}
	put(true, folder, "endstate-save-"+gone) // no name that Endstate gives
	put(true, folder, "my-endstate-save-"+gone+"-11")
	put(true, folder, "photos-"+gone+"-11")
	put(true, folder, "deeper", "endstate-save-"+gone+"-11")
	put(true, folder, ".endstate-write-"+gone+"-11")
	put(true, beside, "endstate-save-"+gone+"-11")
	put(true, beside, ".endstate-write-1234567")

	// Released engines gave no process, so only the age says that nobody needs such a folder.
	aged := func(stays bool, age time.Duration, elements ...string) {
		put(stays, append(elements, "manifest.jsonc")...)
		when := time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(elements...), when, when); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"endstate-apply-", "endstate-bundle-", "endstate-capture-bundle-", "endstate-legacy-capture-", ".endstate-stage-", ".endstate-config-dry-run-", "endstate-capture-meta-", "endstate-preview-"} {
		aged(false, 25*time.Hour, folder, name+"1062882706")
		aged(true, 23*time.Hour, folder, name+"1062882707")
		aged(true, 25*time.Hour, folder, name+"mine")
		aged(true, 25*time.Hour, bundle.UnpackPlace(), name+"1062882706")
	}
	aged(true, 25*time.Hour, folder, "endstate-apply-")
	path := filepath.Join(folder, "endstate-ask-"+gone+"-12")
	put(false, path, "ask")
	if err := os.Chtimes(path, time.Now().Add(-25*time.Hour), time.Now().Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	aged(true, 25*time.Hour, folder, "photos-1062882706")

	check := func(when string, cleared bool) {
		for path := range stay {
			if !fileExists(path) {
				t.Errorf("%s: %s is gone", when, path)
			}
		}
		for path := range go_ {
			if fileExists(path) == cleared {
				t.Errorf("%s: %s is there: %v", when, path, !cleared)
			}
		}
	}
	c.programs.unreadable = true
	clearLeftFiles()
	for path := range go_ { // the age needs no list
		if strings.Contains(path, "-1062882706") {
			if fileExists(path) {
				t.Errorf("nobody can list the programs: %s is there", path)
			}
			delete(go_, path)
		}
	}
	check("nobody can list the programs", false)
	c.programs.unreadable = false
	if _, _, err := liveRun(t, InstallUpdatesFlags{}, notes(nil)); err != nil {
		t.Fatal(err)
	}
	check("the next run", true)
	path = filepath.Join(folder, "endstate-save-"+gone+"-11", "newest.endstate")
	put(false, path)

	// Another run starts while this one looks. The list of programs does not have it yet.
	list := processListFn
	processListFn = func() ([]proclist.Process, error) {
		programs, err := list()
		put(true, folder, "endstate-save-4000000-11", "newest.endstate")
		return programs, err
	}
	put(false, folder, "endstate-apply-"+gone+"-11", "manifest.jsonc")
	clearLeftFiles()
	processListFn = list
	check("a run that starts meanwhile", true)
	delete(stay, filepath.Join(folder, "endstate-save-4000000-11", "newest.endstate"))

	// Each command that unpacks a save removes the folder of a run that somebody ended.
	put(false, folder, "endstate-apply-"+gone+"-11", "manifest.jsonc")
	put(false, bundle.UnpackPlace(), "endstate-apply-"+gone+"-11", "manifest.jsonc")
	save := filepath.Join(t.TempDir(), "saved")
	writeTree(t, save, map[string]string{"manifest.jsonc": `{ "version": 1, "name": "saved", "apps": [] }`})
	aged(false, 25*time.Hour, folder, "endstate-apply-1062882708")
	unpacked, remove, failure := unpackSave(zipFolder(t, save), "", nil)
	if failure != nil {
		t.Fatalf("unpack: %+v", failure)
	}
	if maker := safepath.MakerOf(filepath.Base(filepath.Dir(unpacked)), "endstate-apply-"); maker != os.Getpid() {
		t.Errorf("the folder %s names the process %d", unpacked, maker)
	}
	remove()
	check("the next save that is unpacked", true)

	put(false, folder, "endstate-apply-"+gone+"-11", "manifest.jsonc")
	put(false, bundle.UnpackPlace(), "endstate-apply-"+gone+"-11", "manifest.jsonc")
	seenLinux(t, nil, nil) // so that no package manager of this computer answers
	if _, err := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "saved.jsonc"), Update: true, Manifest: zipFolder(t, save)}); err != nil {
		t.Fatal(err)
	}
	check("a capture that updates a save", true)

	put(false, path)
	if _, err := RunSaves(SavesFlags{Subcommand: "refresh", LocalOnly: true}); err != nil {
		t.Fatal(err)
	}
	check("the next look", true)
}

func TestInstaller_ALongOneIsSaidOnce(t *testing.T) {
	for name, asking := range map[string]bool{"a program": false, "a window that nobody answers": true} {
		t.Run(name, func(t *testing.T) {
			c := live(t, nil)
			withPatience(t, 30*time.Millisecond)
			c.choco.update["example-tool"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
				wait := func(int) {
					time.Sleep(150 * time.Millisecond)
					file := readInstallerFile()
					if file == nil || file.Asking != asking || !file.runs() {
						t.Errorf("the file says %+v", file)
					}
					if file != nil && asking && file.Process != os.Getpid() {
						t.Errorf("behind the window is %+v, want this run", file)
					}
					asAnotherProcess(t)
					if _, busy := usePackageManagers(events.NewEmitter("", false), ""); busy == nil || busy.Code != envelope.ErrInstallerRunning {
						t.Errorf("another run: %+v", busy)
					}
				}
				request.Watch.Ask()
				if asking {
					wait(0)
					return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: "1.4"}, nil
				}
				return c.choco.works(request, wait)
			}
			result, said, _ := liveRun(t, InstallUpdatesFlags{}, tool(nil), notes(nil))
			from, to := slices.Index(said, "item example-tool updating"), slices.IndexFunc(said, func(line string) bool {
				return strings.HasPrefix(line, "item example-tool updated") || strings.HasPrefix(line, "item example-tool skipped")
			})
			if from < 0 || to != from+2 || said[from+1] != "waiting installer example-tool" {
				t.Errorf("events = %q", said)
			}
			want := "given"
			if asking {
				want = "refused"
			}
			if got := result.Permission.Asks[0].Answer; got != want {
				t.Errorf("answer = %q, want %q", got, want)
			}
			if fileExists(installerFilePath()) {
				t.Error("the file stays")
			}
		})
	}
}

// Some installers start a second program and end, and the package manager ends with them.
func TestInstaller_AProgramThatOutlivesItsPackageManager(t *testing.T) {
	for name, test := range map[string]struct {
		path   string
		hidden bool // Windows does not give the folder
		counts bool
	}{
		"an installer in a temporary folder":  {setupProgram, false, true},
		"a stored installer":                  {`C:\ProgramData\Package Cache\{1}\any.exe`, false, true},
		"an installer of Windows Installer":   {`C:\Windows\Installer\MSI1.tmp`, false, true},
		"Windows Installer":                   {`C:\Windows\System32\msiexec.exe`, true, true},
		"the app that the installer opens":    {paintProgram, false, false},
		"an app in a folder with that word":   {`C:\Program Files\Example Temp\Example.exe`, false, false},
		"an app whose folder nobody can read": {`C:\Program Files\Example\setup.exe`, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := live(t, nil)
			child, after := 0, ""
			c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
				manager := c.programs.start(os.Getpid(), `C:\Example\manager.exe`)
				request.Watch.Start(manager)
				between := c.programs.start(manager, `C:\Example\between.exe`)
				child = c.programs.start(between, test.path)
				if test.hidden {
					c.programs.paths[child] = ""
				}
				stranger := c.programs.start(1, setupProgram) // of another program
				defer c.programs.end(stranger)
				time.Sleep(20 * installerLook) // the watch has to see the child while its parent runs
				c.programs.end(between)
				c.programs.end(manager)
				ended := make(chan struct{})
				go func() { request.Watch.End(); close(ended) }()
				// A slow machine takes a while to write the file.
				for limit := time.Now().Add(10 * time.Second); after == ""; {
					file := readInstallerFile()
					names := file != nil && file.Process == child && file.runs()
					if !names && time.Now().After(limit) {
						t.Errorf("the file says %+v, want the process %d", file, child)
					}
					select {
					case <-ended:
						after = "at once"
					case <-time.After(20 * installerLook):
						if names || time.Now().After(limit) {
							c.programs.end(child)
							<-ended
							after = "after it"
						}
					}
				}
				return driver.UpdateResult{Status: driver.StatusUpdated, Version: request.Version}, nil
			}
			result, _, _ := liveRun(t, InstallUpdatesFlags{}, paint)
			want := "at once"
			if test.counts {
				want = "after it"
			}
			if after != want || result.Summary.Updated != 1 {
				t.Errorf("the run went on %s, want %s; %+v", after, want, result.Apps)
			}
		})
	}
}

// Windows gives the ID of a program that ended to a new one.
func TestInstaller_AnIDThatAnotherProgramGets(t *testing.T) {
	programs := newPrograms()
	programs.use(t)
	manager := programs.start(os.Getpid(), `C:\Example\manager.exe`)
	watch := &installerWatch{program: manager, known: map[int]proclist.Process{manager: {ID: manager, Parent: os.Getpid(), Born: uint64(manager), Name: "manager.exe"}}}
	older := programs.start(manager, setupProgram)
	programs.list[len(programs.list)-1].Born = 3 // its real parent had the same ID before
	child := programs.start(manager, setupProgram)
	if got := watch.look(); len(got) != 2 || slices.ContainsFunc(got, func(p proclist.Process) bool { return p.ID == older }) {
		t.Errorf("the update has %+v", got)
	}
	programs.end(child)
	programs.start(1, paintProgram)
	programs.list[len(programs.list)-1].ID = child
	if got := watch.look(); len(got) != 1 || got[0].ID != manager {
		t.Errorf("the update has %+v, and the new program is another one", got)
	}
}

func leaveInstaller(t *testing.T, file any) {
	t.Helper()
	text, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(installerFilePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, installerFilePath(), string(text))
}

func aLeftFile(process proclist.Process, age time.Duration) installerFile {
	return installerFile{Source: "winget", Ref: "Example.Paint", Name: "Example Paint", Since: time.Now().Add(-age).UTC().Truncate(time.Second), Process: process.ID, Born: process.Born, Boot: "one"}
}

// The run of the installer was killed, so the lock is free.
func TestInstaller_AnotherCommandAndAnInstallerWithoutItsRun(t *testing.T) {
	const old, young = 11 * time.Minute, time.Minute
	for name, test := range map[string]struct {
		age    time.Duration
		change func(*programs, *installerFile)
		want   string // goes on, waits or fails
	}{
		"it runs for a minute":          {young, nil, "waits"},
		"it runs for eleven minutes":    {old, nil, "fails"},
		"it ended":                      {old, func(p *programs, f *installerFile) { p.end(f.Process) }, "goes on"},
		"another program has its ID":    {old, func(p *programs, f *installerFile) { f.Born-- }, "goes on"},
		"another start of the computer": {old, func(p *programs, f *installerFile) { f.Boot = "zero" }, "goes on"},
		"its start is unknown":          {old, func(p *programs, f *installerFile) { f.Born = 0 }, "fails"},
		"its start is unknown, and the computer started since": {old, func(p *programs, f *installerFile) {
			f.Born, p.started = 0, time.Now().Add(-time.Minute)
		}, "goes on"},
		"nobody knows when the computer started": {old, func(p *programs, f *installerFile) { f.Born, p.noStart = 0, true }, "fails"},
		"nobody can list the programs":           {old, func(p *programs, f *installerFile) { p.unreadable = true }, "fails"},
		"a permission window that is open":       {old, func(p *programs, f *installerFile) { f.Asking = true }, "fails"},
		"the file names no program":              {old, func(p *programs, f *installerFile) { f.Process = 0 }, "goes on"},
		"the file names no app":                  {old, func(p *programs, f *installerFile) { f.Ref = "" }, "goes on"},
	} {
		t.Run(name, func(t *testing.T) {
			programs := newPrograms()
			programs.use(t)
			ownPackageManagerLock(t)
			setup := programs.start(1, setupProgram)
			file := aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, test.age)
			if test.change != nil {
				test.change(programs, &file)
			}
			leaveInstaller(t, file)
			lines := &eventLog{t: t, before: func(line string) error {
				if strings.HasPrefix(line, "waiting") {
					programs.end(setup)
				}
				return nil
			}}
			defer events.ActivateDefaultWriter(lines)()
			release, busy := usePackageManagers(events.NewEmitter("run", true), "apply")
			got := "goes on"
			if len(lines.said) > 0 {
				got = "waits"
				if want := []string{"phase apply", "waiting package-managers Example.Paint"}; !slices.Equal(lines.said, want) {
					t.Errorf("events = %q", lines.said)
				}
			}
			if busy != nil {
				got = "fails"
				detail := busy.Detail.(map[string]string)
				if busy.Code != envelope.ErrInstallerRunning || busy.Message != "Example Paint is still being updated." || busy.Remediation == "" ||
					detail["source"] != "winget" || detail["ref"] != "Example.Paint" || detail["name"] != "Example Paint" || detail["since"] != file.Since.Format(time.RFC3339) {
					t.Errorf("error = %+v", busy)
				}
				if inUse(packageManagerLockPathFn()) {
					t.Error("a command that failed holds the lock")
				}
			} else {
				release()
			}
			if got != test.want {
				t.Errorf("another command %s, want %s", got, test.want)
			}
		})
	}
	t.Run("a damaged file", func(t *testing.T) {
		newPrograms().use(t)
		ownPackageManagerLock(t)
		leaveInstaller(t, "no object")
		if release, busy := usePackageManagers(events.NewEmitter("", false), ""); busy != nil {
			t.Errorf("another command: %+v", busy)
		} else {
			release()
		}
	})
}

// A run that updates names its app as soon as it has one, and passes the ten minutes while others wait.
func TestInstaller_AWaitThatPassesTheTenMinutes(t *testing.T) {
	programs := newPrograms()
	programs.use(t)
	free := holdPackageManagers(t, ownPackageManagerLock(t))
	defer free()
	lines := &eventLog{t: t, before: func(line string) error {
		if line == "waiting package-managers" {
			setup := programs.start(1, setupProgram)
			leaveInstaller(t, aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, installerPatience-2*time.Second))
		}
		return nil
	}}
	defer events.ActivateDefaultWriter(lines)()
	_, busy := usePackageManagers(events.NewEmitter("run", true), "apply")
	if busy == nil || busy.Code != envelope.ErrInstallerRunning {
		t.Errorf("error = %+v", busy)
	}
	if want := []string{"phase apply", "waiting package-managers", "waiting package-managers Example.Paint"}; !slices.Equal(lines.said, want) {
		t.Errorf("events = %q, want %q", lines.said, want)
	}
}

func TestInstaller_NoCommandStartsAPackageManagerBesideALongOne(t *testing.T) {
	stateDir := scheduledState(t, false)
	c := live(t, func(c *liveComputer) { c.save = windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}}`) })
	setup := c.programs.start(1, setupProgram)
	leaveInstaller(t, aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, time.Hour))
	manager := &watchedDriver{used: func(what string) { t.Errorf("%s beside an installer", what) }}
	withCaptureEnumerators(t, nil, nil)
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{notesEntry} }
	resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) {
		t.Error("a list of a package manager beside an installer")
		return manager, nil
	}
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seedWingetGen(t, "Vendor.One")
	from := seenUpdates(t, notes(nil))
	saved := savesComputer{t, computerID(), t.TempDir()}.file("saved", 1, saveContent{Name: "computer", ReadSources: allOfWindows}, nil)
	all := append(commandsThatWait(t),
		waitingCommand{"updates", "", func() (interface{}, *envelope.Error) { return RunUpdates(UpdatesFlags{Events: "jsonl"}) }},
		waitingCommand{"install-updates", "", func() (interface{}, *envelope.Error) {
			return RunInstallUpdates(InstallUpdatesFlags{From: from, Events: "jsonl"})
		}},
		waitingCommand{"install-updates --dry-run", "", func() (interface{}, *envelope.Error) {
			return RunInstallUpdates(InstallUpdatesFlags{From: from, DryRun: true, Events: "jsonl"})
		}},
		waitingCommand{"saves keep", "", func() (interface{}, *envelope.Error) {
			return RunSaves(SavesFlags{Subcommand: "keep", From: saved, Events: "jsonl"})
		}},
		waitingCommand{"schedule run", "", func() (interface{}, *envelope.Error) { return RunSchedule(ScheduleFlags{Subcommand: "run"}) }},
	)
	withDriverFn(manager, func() {
		for _, command := range all {
			t.Run(command.name, func(t *testing.T) {
				before, kept := filesBelow(t, stateDir), filesBelow(t, c.store.Path(saves.File{}))
				lines := captureEvents(t)
				answer, cmdErr := command.run()
				if strings.HasPrefix(command.name, "scan") {
					if cmdErr != nil {
						t.Fatal(cmdErr)
					}
					sources := map[string]string{}
					for _, source := range answer.(ScanResult).Sources {
						sources[source.Source] = source.Status + " " + source.Reason
					}
					for _, name := range []string{"winget", "msstore", "chocolatey"} {
						if sources[name] != "failed installer_running" {
							t.Errorf("%s = %q", name, sources[name])
						}
					}
					if !strings.Contains(fmt.Sprint(answer.(ScanResult).Apps), "Example Notes 2") {
						t.Errorf("the apps of the computer are missing: %+v", answer.(ScanResult).Apps)
					}
					if sources["uninstall_list"] != "succeeded " || answer.(ScanResult).Interrupted != nil {
						t.Errorf("answer = %+v", answer)
					}
				} else if cmdErr == nil || cmdErr.Code != envelope.ErrInstallerRunning {
					t.Errorf("error = %+v, want INSTALLER_RUNNING", cmdErr)
				}
				early := command.name == "capture" || strings.HasPrefix(command.name, "scan") // they show the uninstall list at once
				said := slices.DeleteFunc(lines.rest(), func(event string) bool {
					return early && (event == "phase capture" || event == "phase scan" || event == "installed-app")
				})
				if len(said) != 0 {
					t.Errorf("events = %q", said)
				}
				if after := filesBelow(t, stateDir); !slices.Equal(before, after) {
					t.Errorf("files = %q, before %q", after, before)
				}
				if after := filesBelow(t, c.store.Path(saves.File{})); !slices.Equal(kept, after) {
					t.Errorf("saves = %q, before %q", after, kept)
				}
			})
		}
	})
	if answer, cmdErr := RunSaves(SavesFlags{Subcommand: "list"}); cmdErr != nil {
		t.Errorf("saves list: %+v %+v", answer, cmdErr)
	}
	if len(c.winget.started) != 0 {
		t.Errorf("started %q", c.winget.started)
	}
}

func TestInstaller_AnUpdateThatWasCutOff(t *testing.T) {
	c := live(t, nil)
	setup := c.programs.start(1, setupProgram)
	left := aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, time.Hour)
	want := &InterruptedUpdate{AppName: AppName{"winget", "Example.Paint"}, Name: "Example Paint", Since: left.Since.Format(time.RFC3339)}

	leaveInstaller(t, left)
	if got := interruptedUpdate(); got != nil {
		t.Errorf("it still runs, and is %+v", got)
	}
	c.programs.end(setup)
	if got := interruptedUpdate(); got == nil || *got != *want {
		t.Errorf("cut off = %+v, want %+v", got, want)
	}
	left.Asking = true
	leaveInstaller(t, left)
	if got := interruptedUpdate(); got != nil {
		t.Errorf("only a window was open, and it is %+v", got)
	}
	left.Asking = false
	leaveInstaller(t, left)

	// A no starts nothing, so the line stays. The next update that starts replaces it.
	c.choco.update["example-tool"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		request.Watch.Ask()
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: "1.4"}, nil
	}
	if _, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, tool(nil)); cmdErr != nil {
		t.Fatal(cmdErr)
	}
	if got := interruptedUpdate(); got == nil || *got != *want {
		t.Errorf("after a no it is %+v, want %+v", got, want)
	}
	if _, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, notes(nil)); cmdErr != nil {
		t.Fatal(cmdErr)
	}
	if got := interruptedUpdate(); got != nil {
		t.Errorf("after the next update it is %+v", got)
	}
}

// Nothing may look gone or new because nobody could ask its package manager.
func TestInstaller_AScanBesideItComparesWithoutAPackageManager(t *testing.T) {
	c := live(t, nil)
	recordWindows(t, nil)
	path := saveOf(t)
	captureGOOSFn = func() string { return "windows" }
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{
			{Key: "Studio_is1", DisplayName: "Studio Suite", Publisher: "Example", DisplayVersion: "20.0"},
			{Key: "ExampleNew", DisplayName: "Example New", Publisher: "Example", DisplayVersion: "1.0"},
		}
	}
	setup := c.programs.start(1, setupProgram)
	leaveInstaller(t, aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, time.Hour))
	answer := scan(t, ScanFlags{Manifest: path})
	want := []string{
		"uninstall_list ExampleNew not_checked/source_failed", "winget Vendor.Mixer not_checked/source_failed", "msstore 9NBLGGH4NNS1 not_checked/source_failed",
		"winget Vendor.Player not_checked/source_failed", "chocolatey ripgrep not_checked/source_failed", "uninstall_list Studio_is1 moved/newer",
	}
	if got := answer.rows(); !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}

	// The entry that Windows does not open is there.
	entries := readARPInventoryFn()
	readARPInventoryFn = func() []arp.Entry { return entries[1:] }
	closedUninstallKeys = []string{"Studio_is1"}
	want[len(want)-1] = "uninstall_list Studio_is1 not_checked/source_failed"
	if got := scan(t, ScanFlags{Manifest: path}).rows(); !slices.Equal(got, want) {
		t.Errorf("rows with a closed entry = %q, want %q", got, want)
	}
}
