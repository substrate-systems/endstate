// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// ---------------------------------------------------------------------------
// A whole run in another process, which a test can leave alone or end
// ---------------------------------------------------------------------------

// folderManager is a package manager whose apps are files of a folder. The installer of Vendor.Two
// starts, and goes on when the test writes the file "go on".
type folderManager struct{ folder string }

func (m folderManager) Name() string { return "winget" }
func (m folderManager) Detect(ref string) (bool, string, error) {
	return fileExists(filepath.Join(m.folder, ref)), ref, nil
}

func (m folderManager) Install(ref string) (*driver.InstallResult, error) {
	if err := os.WriteFile(filepath.Join(m.folder, "started "+ref), nil, 0o600); err != nil {
		return nil, err
	}
	if ref == "Vendor.Two" && !m.has("go on") {
		return nil, errors.New("the test went away")
	}
	return &driver.InstallResult{Status: driver.StatusInstalled}, os.WriteFile(filepath.Join(m.folder, ref), nil, 0o600)
}

func (m folderManager) Uninstall(ref string) (*driver.UninstallResult, error) {
	return &driver.UninstallResult{Status: driver.StatusUninstalled}, os.Remove(filepath.Join(m.folder, ref))
}

func (m folderManager) UninstallSource(ref, _ string, _ driver.UpdateWatch) (*driver.UninstallResult, error) {
	return m.Uninstall(ref)
}

func (m folderManager) Copies(_ context.Context, ref, _ string) ([]string, error) {
	if fileExists(filepath.Join(m.folder, ref)) {
		return []string{"1.0"}, nil
	}
	return nil, nil
}

// has waits for a file.
func (m folderManager) has(name string) bool {
	for deadline := time.Now().Add(longEnough); !fileExists(filepath.Join(m.folder, name)); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			return false
		}
	}
	return true
}

// wholeRun is the other process: main around one command.
func wholeRun(command, folder, input string) {
	SurviveClosedOutput()
	withDriverFn(folderManager{folder}, func() {
		var failure *envelope.Error
		switch command {
		case "apply":
			_, failure = RunApply(ApplyFlags{Manifest: input, Events: "jsonl"})
		case "rebuild":
			_, failure = RunRebuild(RebuildFlags{From: input, Confirm: true, Events: "jsonl"})
		case "restore":
			_, failure = RunRestore(RestoreFlags{Manifest: input, EnableRestore: true, Events: "jsonl"})
		case "rollback":
			_, failure = RunRollback(RollbackFlags{Confirm: true, Events: "jsonl"})
		}
		answer := "done"
		if failure != nil {
			answer = failure.Message
		}
		fmt.Println(answer)
		_ = os.WriteFile(filepath.Join(folder, "answer"), []byte(answer), 0o600)
	})
}

type runningCommand struct {
	folderManager
	process *exec.Cmd
	output  *os.File
	events  *bufio.Scanner
}

// startWholeRun also gives this process the state folder of the run, to read its history.
func startWholeRun(t *testing.T, command, lock, input string) runningCommand {
	t.Helper()
	folder := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", folder)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	process := exec.Command(os.Args[0], "-test.run=^$")
	process.Env = append(os.Environ(), otherRunKind+"=whole "+command, otherRunLock+"="+lock, otherRunMarker+"="+folder, otherRunInput+"="+input)
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		process.Env = append(process.Env, name+"="+folder)
	}
	process.Stdout, process.Stderr = write, write
	err = process.Start()
	_ = write.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Process.Kill(); _ = process.Wait(); _ = read.Close() })
	return runningCommand{folderManager{folder}, process, read, bufio.NewScanner(read)}
}

// until reads the output up to the event that says all words.
func (r runningCommand) until(t *testing.T, words ...string) {
	t.Helper()
	for r.events.Scan() {
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(r.events.Text(), `"`+word+`"`) }) {
			return
		}
	}
	t.Fatalf("the run ended without an event of %q", words)
}

// history describes the records that rollback reads, the oldest first.
func history(t *testing.T) string {
	t.Helper()
	all, err := provision.List()
	if err != nil {
		t.Fatal(err)
	}
	var records []string
	for _, g := range slices.Backward(all) {
		record := fmt.Sprintf("%d %s", g.Number, g.Backend)
		for _, ref := range g.AddedRefs {
			record += " +" + ref
		}
		for _, ref := range g.RemovedRefs {
			record += " -" + ref
		}
		if g.HomeManager != nil {
			record += " home"
		}
		if g.Partial {
			record += " partial"
		}
		records = append(records, record)
	}
	return strings.Join(records, ", ")
}

// The desktop app can close in the middle of a setup. The setup goes on, and its history has all of it.
func TestASetupGoesOnWhenItsAppCloses(t *testing.T) {
	run := startWholeRun(t, "apply", ownPackageManagerLock(t), twoAppManifest(t))
	run.until(t, "Vendor.One", "installed")
	_ = run.output.Close()
	write(t, filepath.Join(run.folder, "go on"), "")
	if err := run.process.Wait(); err != nil {
		t.Errorf("the run ended with its output: %v", err)
	}
	for _, ref := range []string{"Vendor.One", "Vendor.Two"} {
		if there, _, _ := run.Detect(ref); !there {
			t.Errorf("%s is not installed", ref)
		}
	}
	if got, want := history(t), "1 winget +Vendor.One +Vendor.Two"; got != want {
		t.Errorf("history = %q, want %q", got, want)
	}
}

// Nothing in the process can react to a kill, a crash or a power cut. An installer that was at work can go
// on alone. Its app stays, because nobody knows whether it was there before.
func TestASetupThatIsKilledCanBeUndone(t *testing.T) {
	run := startWholeRun(t, "apply", ownPackageManagerLock(t), twoAppManifest(t))
	if !run.has("started Vendor.Two") {
		t.Fatal("the second installer did not start")
	}
	if err := run.process.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = run.process.Wait()
	if got, want := history(t), "1 winget +Vendor.One partial"; got != want {
		t.Fatalf("history = %q, want %q", got, want)
	}
	write(t, filepath.Join(run.folder, "Vendor.Two"), "")
	withDriverFn(run.folderManager, func() {
		records, err := provision.List()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RunRollback(RollbackFlags{RunID: records[0].RunID, RemoveApps: allOfRun, Confirm: true}); err != nil {
			t.Fatal(err)
		}
	})
	if one, _, _ := run.Detect("Vendor.One"); one {
		t.Error("the rollback left the app that the run installed")
	}
	if two, _, _ := run.Detect("Vendor.Two"); !two {
		t.Error("the rollback removed an app that no answer of an installer names")
	}
}

// A person starts a setup, it waits for another run, and the person closes the app. The setup must not
// begin later, when nobody expects it any more.
func TestARunThatNobodyWatchesDoesNotStart(t *testing.T) {
	for _, command := range []string{"apply", "rebuild", "restore", "rollback"} {
		t.Run(command, func(t *testing.T) {
			lock, input := ownPackageManagerLock(t), twoAppManifest(t)
			another := holdPackageManagers(t, lock)
			run := startWholeRun(t, command, lock, input)
			run.until(t, "waiting")
			_ = run.output.Close()
			before := ""
			if command == "rollback" {
				before = "1 winget +Vendor.Old"
				write(t, filepath.Join(run.folder, "Vendor.Old"), "")
				seedWingetGen(t, "Vendor.Old")
			}
			write(t, filepath.Join(run.folder, "go on"), "")
			another()
			if err := run.process.Wait(); err != nil {
				t.Errorf("the run ended with its output: %v", err)
			}
			answer, _ := os.ReadFile(filepath.Join(run.folder, "answer"))
			if !strings.HasSuffix(string(answer), "Nothing was changed.") {
				t.Errorf("answer = %q", answer)
			}
			for _, change := range []string{filepath.Join(run.folder, "started Vendor.One"), filepath.Join(filepath.Dir(input), "target")} {
				if fileExists(change) {
					t.Errorf("it made %s", filepath.Base(change))
				}
			}
			if old, _, _ := run.Detect("Vendor.Old"); old != (command == "rollback") {
				t.Error("it removed the app of an earlier run")
			}
			if got := history(t); got != before {
				t.Errorf("history = %q, want %q", got, before)
			}
		})
	}
}

// The event contract promises the events of a rollback only when it waits.
func TestARollbackThatDoesNotWaitSendsNoEvents(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	ownPackageManagerLock(t)
	seedWingetGen(t, "Vendor.Old")
	lines, manager := captureEvents(t), folderManager{t.TempDir()}
	write(t, filepath.Join(manager.folder, "Vendor.Old"), "")
	withDriverFn(manager, func() {
		if _, err := RunRollback(RollbackFlags{Confirm: true, Events: "jsonl"}); err != nil {
			t.Fatal(err)
		}
	})
	if sent := lines.rest(); len(sent) != 0 {
		t.Errorf("events = %q", sent)
	}
}

// A kill during a write leaves the file of that write. Only the lock says that it is not the file of a
// run at work.
func TestOnlyARunWithTheLockRemovesUnfinishedRecords(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seedWingetGen(t, "Vendor.One")
	var unfinished []string
	for _, folder := range []string{provision.Dir(), filepath.Join(provision.Dir(), "resolutions")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		unfinished = append(unfinished, filepath.Join(folder, safepath.TemporaryPrefix+"1234"))
	}
	left := func() (count int) {
		for _, path := range unfinished {
			if fileExists(path) {
				count++
			}
		}
		return count
	}

	unlock, failure := lockMachineState()
	if failure != nil {
		t.Fatal(failure)
	}
	for _, path := range unfinished {
		write(t, path, "{")
	}
	if _, second := lockMachineState(); second == nil {
		t.Error("two runs have the lock")
	}
	if got := left(); got != 2 {
		t.Errorf("without the lock: %d files left, want 2", got)
	}
	unlock()
	if unlock, failure = lockMachineState(); failure != nil {
		t.Fatal(failure)
	}
	defer unlock()
	if got := left(); got != 0 {
		t.Errorf("with the lock: %d files left, want 0", got)
	}
	if got, want := history(t), "1 winget +Vendor.One"; got != want {
		t.Errorf("history = %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// In this process
// ---------------------------------------------------------------------------

// closingOutput is an output whose reader goes away.
type closingOutput struct{ closed bool }

func (o *closingOutput) Write(line []byte) (int, error) {
	if o.closed {
		return 0, os.ErrClosed
	}
	return len(line), nil
}

// The setup of a package manager is the first change of a run that needs one.
func TestNobodySetsUpAPackageManagerForAPersonWhoIsGone(t *testing.T) {
	setups := 0
	bs := &bootstrap.Bootstrapper{
		Detect:  func(bootstrap.Backend) (bool, error) { return false, nil },
		Install: func(bootstrap.Backend) error { setups++; return nil },
		Verify:  func(bootstrap.Backend) (bool, error) { return true, nil },
	}
	originalBootstrapper, originalGOOS := newBootstrapperFn, bootstrapGOOSFn
	t.Cleanup(func() { newBootstrapperFn, bootstrapGOOSFn = originalBootstrapper, originalGOOS })
	newBootstrapperFn, bootstrapGOOSFn = func() *bootstrap.Bootstrapper { return bs }, func() string { return "windows" }

	for _, closes := range []bool{true, false} {
		setups = 0
		output := &closingOutput{}
		emitter := events.NewEmitterWithWriter("run", true, output)
		flags := ApplyFlags{BootstrapBackends: true, begun: new(bool)}
		emitter.EmitPhase("plan")
		emitter.EmitWaiting("package-managers")
		output.closed = closes
		_, ended := realEnsureBackends([]bootstrap.Backend{bootstrap.BackendChocolatey}, true, bootstrapConsent(flags), emitter)
		if (ended != nil) != closes || (setups == 0) != closes {
			t.Errorf("closed %v: %d setups, %+v", closes, setups, ended)
		}
		output.closed = true
		if ended := flags.openApply(emitter); (ended != nil) != closes {
			t.Errorf("closed %v before the setup, and now closed: %+v", closes, ended)
		}
	}
}

// historyAtEvents reads the events of a run and looks into the history at each new app or setting.
type historyAtEvents struct {
	t    *testing.T
	said []string
}

func (h *historyAtEvents) Write(line []byte) (int, error) {
	var event struct{ ID, Status string }
	if err := json.Unmarshal(line, &event); err != nil {
		h.t.Error(err)
	}
	if event.Status == "installed" || event.Status == "configured" {
		h.said = append(h.said, event.ID+": "+history(h.t))
	}
	return len(line), nil
}

// Whatever ends a run after an event, the history has what the event says. The kill above shows it for one
// package manager; each of them records on its own.
func TestTheHistoryHasEachAppBeforeItsEvent(t *testing.T) {
	apps := func(driver, system string, refs ...string) (apps []manifest.App) {
		for _, ref := range refs {
			apps = append(apps, manifest.App{ID: ref, Driver: driver, Refs: map[string]string{system: ref}})
		}
		return apps
	}
	for name, c := range map[string]struct {
		run  func(emitter *events.Emitter) *envelope.Error
		want []string
		end  string
	}{
		"Winget and Chocolatey, and another version of an app": {
			run: func(emitter *events.Emitter) (failure *envelope.Error) {
				input := writeLaneManifest(t, `{"id":"pinned","version":"2","refs":{"windows":"Vendor.Pinned"}},{"id":"one","refs":{"windows":"Vendor.One"}},
					{"id":"tool","driver":"chocolatey","refs":{"windows":"tool"}},{"id":"two","refs":{"windows":"Vendor.Two"}}`)
				winget := &laneTestDriver{name: "winget", installed: map[string]bool{"Vendor.Pinned": true}, versions: map[string]string{"Vendor.Pinned": "1"}}
				withNamedDriverLanes(t, map[string]driver.Driver{"winget": winget, "chocolatey": &laneTestDriver{name: "chocolatey"}}, nil, func() {
					_, failure = runApply(&commandNotes{}, ApplyFlags{Manifest: input, Repin: true, Confirm: true, emitter: emitter, runID: "run"})
				})
				return failure
			},
			want: []string{
				"Vendor.Pinned: 1 winget partial",
				"Vendor.One: 1 winget +Vendor.One partial",
				"tool: 1 winget +Vendor.One partial, 2 chocolatey +tool partial",
				"Vendor.Two: 1 winget +Vendor.One +Vendor.Two partial, 2 chocolatey +tool partial",
			},
			end: "1 winget +Vendor.One +Vendor.Two, 2 chocolatey +tool",
		},
		"Nix, its removals, Homebrew and Home Manager": {
			run: func(emitter *events.Emitter) *envelope.Error {
				setup := jqManifest()
				setup.HomeManager = &manifest.HomeManagerConfig{Flake: "github:example/config"}
				_, failure := runApplyRealizer(ApplyFlags{Manifest: "m.jsonc", Prune: true, Confirm: true, EnableRestore: true}, setup, &fakeRealizer{
					planDiff:      realizer.Diff{ToAdd: []realizer.Installable{{ID: "jq", Ref: "nixpkgs#jq"}}},
					currentSet:    driftSet(5),
					realizeResult: realizer.Result{Advanced: true, ToGeneration: 5},
					removeResult:  realizer.Result{Advanced: true, ToGeneration: 6},
					homeGenNum:    3,
				}, emitter, "run", nil, nil, nil, apps("brew", "darwin", "hello", "cask:paint"), &fakeBrewDriver{})
				return failure
			},
			want: []string{
				"nixpkgs#jq: 1 nix +nixpkgs#jq partial",
				"hello: 1 nix +nixpkgs#jq -ripgrep partial, 2 brew +hello partial",
				"cask:paint: 1 nix +nixpkgs#jq -ripgrep partial, 2 brew +hello +cask:paint partial",
				"github:example/config: 1 nix +nixpkgs#jq -ripgrep home partial, 2 brew +hello +cask:paint partial",
			},
			end: "1 nix +nixpkgs#jq -ripgrep home, 2 brew +hello +cask:paint",
		},
		"Flatpak": {
			run: func(emitter *events.Emitter) *envelope.Error {
				flatpaks := packageLaneSpec{driver: "flatpak", refKey: "linux", apps: apps("flatpak", "linux", "org.example.One", "org.example.Two"), drv: &fakeBrewDriver{}}
				_, failure := runApplyBrewOnly(ApplyFlags{sideLanes: sideLanes{packages: []packageLaneSpec{flatpaks}}}, &manifest.Manifest{}, nil, nil, nil, emitter, "run", nil, nil, nil)
				return failure
			},
			want: []string{
				"org.example.One: 1 flatpak +org.example.One partial",
				"org.example.Two: 1 flatpak +org.example.One +org.example.Two partial",
			},
			end: "1 flatpak +org.example.One +org.example.Two",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			ownPackageManagerLock(t)
			reader := &historyAtEvents{t: t}
			if failure := c.run(events.NewEmitterWithWriter("run", true, reader)); failure != nil {
				t.Fatal(failure)
			}
			if !reflect.DeepEqual(reader.said, c.want) {
				t.Errorf("history at the events:\n%s\nwant:\n%s", strings.Join(reader.said, "\n"), strings.Join(c.want, "\n"))
			}
			if got := history(t); got != c.end {
				t.Errorf("at the end = %q, want %q", got, c.end)
			}
		})
	}
}
