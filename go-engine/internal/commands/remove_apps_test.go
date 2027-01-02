// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// remover is a package manager whose uninstallers do what a test says.
type remover struct {
	name     string
	copies   map[string][]string // the versions that are installed
	unread   bool                // it cannot list them
	does     map[string]func(watch driver.UpdateWatch) *driver.UninstallResult
	calls    []string // source:ref
	together []string
	look     func(ref string) // before each answer of Copies
}

func (r *remover) Name() string                                  { return r.name }
func (r *remover) Detect(string) (bool, string, error)           { return false, "", nil }
func (r *remover) Install(string) (*driver.InstallResult, error) { return &driver.InstallResult{}, nil }
func (r *remover) Uninstall(string) (*driver.UninstallResult, error) {
	panic("an uninstaller that nobody watches")
}
func (r *remover) Together(refs []string) { r.together = append(r.together, refs...) }

func (r *remover) UninstallSource(ref, source string, watch driver.UpdateWatch) (*driver.UninstallResult, error) {
	r.calls = append(r.calls, source+":"+ref)
	if does := r.does[ref]; does != nil {
		return does(watch), nil
	}
	delete(r.copies, ref)
	return &driver.UninstallResult{Status: driver.StatusUninstalled}, nil
}

func (r *remover) Copies(_ context.Context, ref, _ string) ([]string, error) {
	if r.unread {
		return nil, errors.New("no list")
	}
	if r.look != nil {
		r.look(ref)
	}
	return r.copies[ref], nil
}

// windowsWithApps is a Windows computer on which two runs added apps.
type windowsWithApps struct {
	winget, choco *remover
	programs      *programs
}

func newWindowsWithApps(t *testing.T) *windowsWithApps {
	t.Helper()
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	ownPackageManagerLock(t)
	w := &windowsWithApps{
		winget:   &remover{name: "winget", copies: map[string][]string{"Example.Notes": {"1"}, "Example.Paint": {"1"}, "Example.Old": {"1"}}, does: map[string]func(driver.UpdateWatch) *driver.UninstallResult{}},
		choco:    &remover{name: "chocolatey", copies: map[string][]string{"example-tool": {"1"}, "other-tool": {"1"}}, does: map[string]func(driver.UpdateWatch) *driver.UninstallResult{}},
		programs: newPrograms(),
	}
	w.programs.use(t)
	look, pause, patience, system, resolve, realize, first := removalLook, removalPause, installerPatience, hostOSFn, rollbackDriverFn, newRealizerFn, newDriverFn
	t.Cleanup(func() {
		removalLook, removalPause, installerPatience, hostOSFn, rollbackDriverFn, newRealizerFn, newDriverFn = look, pause, patience, system, resolve, realize, first
	})
	removalLook, removalPause = 40*time.Millisecond, time.Millisecond
	hostOSFn = func() string { return "windows" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	newDriverFn = func() (driver.Driver, error) { return w.winget, nil }
	rollbackDriverFn = func(name string) (driver.Driver, error) {
		if name != "chocolatey" {
			return nil, errors.New("no " + name)
		}
		return w.choco, nil
	}
	seedDriverGeneration(t, "winget", "run-1", "Example.Old")
	seedDriverGeneration(t, "winget", "run-2", "Example.Notes", "Example.Paint")
	seedDriverGeneration(t, "chocolatey", "run-2", "example-tool", "other-tool")
	return w
}

func rolledBack(t *testing.T, flags RollbackFlags) (*RollbackResult, *envelope.Error) {
	t.Helper()
	data, failure := RunRollback(flags)
	result, _ := data.(*RollbackResult)
	return result, failure
}

func refsWith(warnings []CommandWarning, code string) (names []string) {
	for _, w := range warnings {
		if w.Code == code {
			names = append(names, w.Driver+":"+w.Ref)
		}
	}
	slices.Sort(names)
	return names
}

// The uninstaller of an app's maker can delete what nobody can bring back, so an undo starts none.
func TestAnUndoLeavesTheAppsOfWindows(t *testing.T) {
	w := newWindowsWithApps(t)
	stay := []string{"chocolatey:example-tool", "chocolatey:other-tool", "winget:Example.Notes", "winget:Example.Paint"}
	for _, flags := range []RollbackFlags{{DryRun: true}, {RunID: "run-2", Confirm: true}} {
		r, failure := rolledBack(t, flags)
		if failure != nil {
			t.Fatal(failure)
		}
		if got := refsWith(r.Warnings, warningAppLeft); !slices.Equal(got, stay) || len(r.RemovedRefs)+len(r.FailedRefs) != 0 || r.Partial {
			t.Errorf("%+v: it leaves %v, removed %v, failed %v", flags, got, r.RemovedRefs, r.FailedRefs)
		}
		if hint := r.Warnings[0].TerminalHint; !strings.Contains(hint, "endstate rollback --remove-apps "+r.Warnings[0].Driver+":"+r.Warnings[0].Ref+" --dry-run") {
			t.Errorf("hint = %q", hint)
		}
		if !strings.Contains(r.Warning, "Chocolatey itself stays on this computer.") {
			t.Errorf("%+v does not say that Chocolatey stays: %q", flags, r.Warning)
		}
	}
	if len(w.winget.calls)+len(w.choco.calls) != 0 {
		t.Errorf("it removed %v %v", w.winget.calls, w.choco.calls)
	}
	// The run is closed, so the one before it can be undone, and then there is none.
	if r, failure := rolledBack(t, RollbackFlags{RunID: "run-1", Confirm: true}); failure != nil || !slices.Equal(refsWith(r.Warnings, warningAppLeft), []string{"winget:Example.Old"}) || r.Warning != "" {
		t.Errorf("the undo of the run before = %+v, %v", r, failure)
	}
	if _, failure := rolledBack(t, RollbackFlags{Confirm: true}); failure == nil || failure.Code != envelope.ErrGenerationNotFound {
		t.Errorf("a third undo says %v", failure)
	}
	// A pick works after the undo.
	if r, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:example.notes", Confirm: true}); failure != nil || !slices.Equal(r.RemovedRefs, []string{"Example.Notes"}) {
		t.Errorf("the pick = %+v, %v", r, failure)
	}
}

// A setup can install Chocolatey as an app of the save. Then a warning names it with the other apps that stay.
func TestAnUndoNamesAChocolateyOfTheSaveOnce(t *testing.T) {
	newWindowsWithApps(t)
	seedDriverGeneration(t, "winget", "run-3", "Chocolatey.Chocolatey")
	seedDriverGeneration(t, "chocolatey", "run-3", "example-late")
	r, failure := rolledBack(t, RollbackFlags{RunID: "run-3", Confirm: true})
	if failure != nil || !slices.Equal(refsWith(r.Warnings, warningAppLeft), []string{"chocolatey:example-late", "winget:Chocolatey.Chocolatey"}) || r.Warning != "" {
		t.Errorf("%+v, %v", r, failure)
	}
}

// A rollback to the middle of a run undoes only a part of it, so that run stays open.
func TestARollbackToAGenerationClosesOnlyWholeRuns(t *testing.T) {
	newWindowsWithApps(t)
	seedDriverGeneration(t, "winget", "run-3", "Example.Late")
	if r, failure := rolledBack(t, RollbackFlags{To: "2", Confirm: true}); failure != nil || len(refsWith(r.Warnings, warningAppLeft)) != 3 {
		t.Fatalf("%+v, %v", r, failure)
	}
	all, err := provision.List()
	if err != nil {
		t.Fatal(err)
	}
	var closed []string
	for _, g := range all {
		if g.Rollback {
			closed = append(closed, g.RevertsRunID)
		}
	}
	if !slices.Equal(closed, []string{"run-3"}) {
		t.Errorf("closed %q, want only run-3", closed)
	}
}

func TestOnlyThePickedAppGoes(t *testing.T) {
	w := newWindowsWithApps(t)
	preview, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", DryRun: true})
	if failure != nil || !slices.Equal(preview.RemovedRefs, []string{"Example.Notes"}) || len(w.winget.calls) != 0 {
		t.Fatalf("preview = %+v, %v, %v", preview, failure, w.winget.calls)
	}
	for _, says := range []string{uninstallerDataWarning, laterSetupWarning} {
		if !strings.Contains(preview.Warning, says) {
			t.Errorf("the preview does not say %q: %q", says, preview.Warning)
		}
	}
	for range 2 { // the second pick finds no such app any more
		r, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true})
		if len(w.winget.calls) != 1 || w.winget.calls[0] != "winget:Example.Notes" || len(w.choco.calls) != 0 {
			t.Fatalf("calls %v %v", w.winget.calls, w.choco.calls)
		}
		if failure != nil && failure.Code != envelope.ErrManifestValidationError || failure == nil && (!slices.Equal(r.RemovedRefs, []string{"Example.Notes"}) || r.NewGeneration == 0) {
			t.Errorf("%+v, %v", r, failure)
		}
	}
	// The run stays open: a pick undoes no run.
	r, failure := rolledBack(t, RollbackFlags{DryRun: true})
	if failure != nil || slices.Contains(refsWith(r.Warnings, warningAppLeft), "winget:Example.Notes") || len(r.Warnings) != 3 {
		t.Errorf("the undo after the pick = %+v, %v", r, failure)
	}
}

func TestARemovalThatIsRefusedChangesNothing(t *testing.T) {
	w := newWindowsWithApps(t)
	for name, test := range map[string]struct {
		flags RollbackFlags
		code  envelope.ErrorCode
	}{
		"all without a run":    {RollbackFlags{RemoveApps: "all", Confirm: true}, envelope.ErrManifestValidationError},
		"with --to":            {RollbackFlags{RemoveApps: "winget:Example.Notes", To: "1", Confirm: true}, envelope.ErrManifestValidationError},
		"with the preferences": {RollbackFlags{RemoveApps: "winget:Example.Notes", EnableRestore: true, Confirm: true}, envelope.ErrManifestValidationError},
		"an unknown app":       {RollbackFlags{RemoveApps: "winget:Example.Notes,winget:Example.Mine", Confirm: true}, envelope.ErrManifestValidationError},
		"another source":       {RollbackFlags{RemoveApps: "chocolatey:Example.Notes", Confirm: true}, envelope.ErrManifestValidationError},
		"an app of another run": {RollbackFlags{RemoveApps: "winget:Example.Old", RunID: "run-2", Confirm: true},
			envelope.ErrManifestValidationError},
		"an unknown run": {RollbackFlags{RemoveApps: "all", RunID: "run-9", Confirm: true}, envelope.ErrGenerationNotFound},
		"without a yes":  {RollbackFlags{RemoveApps: "winget:Example.Notes"}, envelope.ErrConfirmationRequired},
	} {
		if _, failure := rolledBack(t, test.flags); failure == nil || failure.Code != test.code {
			t.Errorf("%s: %+v, want %s", name, failure, test.code)
		}
	}
	if all, err := provision.List(); err != nil || len(all) != 3 || len(w.winget.calls)+len(w.choco.calls) != 0 {
		t.Errorf("%d records, %v, calls %v %v", len(all), err, w.winget.calls, w.choco.calls)
	}
}

// A later setup added the app again and uses it.
func TestAllAppsOfARunLeavesWhatALaterSetupAdded(t *testing.T) {
	w := newWindowsWithApps(t)
	seedDriverGeneration(t, "winget", "run-3", "Example.Paint")
	r, failure := rolledBack(t, RollbackFlags{RunID: "run-2", RemoveApps: allOfRun, Confirm: true})
	if failure != nil || !sameSet(r.RemovedRefs, []string{"Example.Notes", "example-tool", "other-tool"}) ||
		!slices.Equal(refsWith(r.Warnings, warningAppLeft), []string{"winget:Example.Paint"}) {
		t.Errorf("%+v, %v", r, failure)
	}
	if !slices.Equal(w.choco.together, []string{"example-tool", "other-tool"}) {
		t.Errorf("one call of Chocolatey for %v", w.choco.together)
	}
	// Chocolatey gets only the apps that the person picked.
	w = newWindowsWithApps(t)
	if r, failure = rolledBack(t, RollbackFlags{RemoveApps: "chocolatey:other-tool", Confirm: true}); failure != nil || !slices.Equal(w.choco.together, []string{"other-tool"}) || len(w.choco.calls) != 1 {
		t.Errorf("%+v, %v, one call for %v", r, failure, w.choco.together)
	}
}

// Only a look says that an app is gone, and a failure says why.
func TestWhatARemovalSays(t *testing.T) {
	did := func(status string, refused bool) func(driver.UpdateWatch) *driver.UninstallResult {
		return func(driver.UpdateWatch) *driver.UninstallResult {
			return &driver.UninstallResult{Status: status, Refused: refused}
		}
	}
	for name, test := range map[string]struct {
		change     func(w *windowsWithApps)
		code, says string // no code: it is removed
		starts     int
	}{
		"gone already": {func(w *windowsWithApps) { delete(w.winget.copies, "Example.Notes") }, "", "", 0},
		"it goes a moment later": {func(w *windowsWithApps) {
			w.winget.does["Example.Notes"] = did(driver.StatusUninstalled, false)
			looks := 0
			w.winget.look = func(ref string) {
				if looks++; looks > 3 {
					delete(w.winget.copies, ref)
				}
			}
		}, "", "", 1},
		"it stays":       {func(w *windowsWithApps) { w.winget.does["Example.Notes"] = did(driver.StatusUninstalled, false) }, warningRemovalUnknown, "does not know yet whether", 1},
		"it fails":       {func(w *windowsWithApps) { w.winget.does["Example.Notes"] = did(driver.StatusFailed, false) }, warningRemovalFailed, "still installed", 1},
		"no to Windows":  {func(w *windowsWithApps) { w.winget.does["Example.Notes"] = did(driver.StatusFailed, true) }, warningRemovalFailed, "administrator's permission", 1},
		"nobody can say": {func(w *windowsWithApps) { w.winget.unread = true }, warningRemovalFailed, "started nothing", 0},
		"two versions": {func(w *windowsWithApps) {
			w.winget.copies["Example.Notes"] = []string{"1", "2"}
			w.winget.does["Example.Notes"] = did(driver.StatusFailed, false)
		}, warningRemovalFailed, "Several versions", 1},
		"one of two copies": {func(w *windowsWithApps) {
			w.winget.copies["Example.Notes"] = []string{"1", "1"}
			w.winget.does["Example.Notes"] = func(driver.UpdateWatch) *driver.UninstallResult {
				w.winget.copies["Example.Notes"] = []string{"1"}
				return &driver.UninstallResult{Status: driver.StatusUninstalled}
			}
		}, warningRemovalFailed, "another one is still installed", 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWindowsWithApps(t)
			test.change(w)
			r, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true})
			if len(w.winget.calls) != test.starts {
				t.Errorf("%d uninstallers, want %d", len(w.winget.calls), test.starts)
			}
			all, _ := provision.List()
			if test.code == "" {
				if failure != nil || !slices.Equal(r.RemovedRefs, []string{"Example.Notes"}) || !all[0].Rollback {
					t.Errorf("%+v, %v", r, failure)
				}
				return
			}
			if failure == nil || failure.Code != envelope.ErrRollbackFailed || !strings.Contains(failure.Message, test.says) ||
				!slices.Equal(refsWith(r.Warnings, test.code), []string{"winget:Example.Notes"}) || !slices.Equal(r.FailedRefs, []string{"Example.Notes"}) || !r.Partial || all[0].Rollback {
				t.Errorf("%+v, %+v", r, failure)
			}
			if installerFilePath() != "" && fileExists(installerFilePath()) {
				t.Error("the file of an uninstaller that ended stays")
			}
		})
	}
}

// Nobody has to ask for a preview. So each removal itself says what an uninstaller can delete, before the first one
// starts and in the answer, also when it fails.
func TestEachRemovalSaysFirstWhatAnUninstallerCanDelete(t *testing.T) {
	for name, test := range map[string]struct {
		flags  RollbackFlags
		starts []string
		fails  bool
	}{
		"one app of Winget":     {RollbackFlags{RemoveApps: "winget:Example.Notes"}, []string{"Example.Notes"}, false},
		"one app of Chocolatey": {RollbackFlags{RemoveApps: "chocolatey:example-tool"}, []string{"example-tool"}, false},
		"several":               {RollbackFlags{RemoveApps: "winget:Example.Notes,chocolatey:example-tool"}, []string{"example-tool", "Example.Notes"}, false},
		"all":                   {RollbackFlags{RunID: "run-2", RemoveApps: allOfRun}, []string{"example-tool", "other-tool", "Example.Notes", "Example.Paint"}, false},
		"one that fails":        {RollbackFlags{RemoveApps: "winget:Example.Notes"}, []string{"Example.Notes"}, true},
		"one that is gone":      {RollbackFlags{RemoveApps: "winget:Example.Gone"}, nil, false},
	} {
		for _, stream := range []string{"", "jsonl"} {
			t.Run(name+" "+stream, func(t *testing.T) {
				w := newWindowsWithApps(t)
				if name == "one that is gone" {
					seedDriverGeneration(t, "winget", "run-3", "Example.Gone")
				}
				// What the person could read when each uninstaller started.
				terminal := filepath.Join(t.TempDir(), "stderr")
				out, err := os.Create(terminal)
				if err != nil {
					t.Fatal(err)
				}
				old := os.Stderr
				os.Stderr = out
				t.Cleanup(func() { os.Stderr = old; _ = out.Close() })
				read := func() string {
					text, _ := os.ReadFile(terminal)
					return string(text)
				}
				var first string
				for _, manager := range []*remover{w.winget, w.choco} {
					for _, ref := range test.starts {
						manager.does[ref] = func(driver.UpdateWatch) *driver.UninstallResult {
							if first == "" {
								first = read()
							}
							if test.fails {
								return &driver.UninstallResult{Status: driver.StatusFailed}
							}
							delete(manager.copies, ref)
							return &driver.UninstallResult{Status: driver.StatusUninstalled}
						}
					}
				}
				test.flags.Confirm, test.flags.Events = true, stream
				r, failure := rolledBack(t, test.flags)
				if (failure != nil) != test.fails || r == nil || len(w.winget.calls)+len(w.choco.calls) != len(test.starts) {
					t.Fatalf("%+v, %+v, started %v %v", r, failure, w.winget.calls, w.choco.calls)
				}
				starts := len(test.starts) > 0
				if strings.Contains(first, uninstallerDataWarning) != starts || strings.Contains(r.Warning, uninstallerDataWarning) != starts {
					t.Errorf("before the start it says %q, and the answer %q", first, r.Warning)
				}
				if starts && strings.Contains(first, `"status":"removing"`) != (stream != "") {
					t.Errorf("with the events %q it says %q", stream, first)
				}
			})
		}
	}
	// Without the yes, the refusal says it.
	newWindowsWithApps(t)
	if _, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes"}); failure == nil || !strings.Contains(failure.Message, uninstallerDataWarning) {
		t.Errorf("without a yes: %+v", failure)
	}
}

// An app can leave the list while its uninstaller still shows a window. Then no other installer can start.
func TestAnAppThatIsGoneWhileItsUninstallerIsOpen(t *testing.T) {
	w := newWindowsWithApps(t)
	installerPatience = 30 * time.Millisecond
	hold, ended := make(chan struct{}), make(chan struct{})
	setup := 0
	t.Cleanup(func() { w.programs.end(setup); close(hold); <-ended })
	w.winget.does["Example.Notes"] = func(watch driver.UpdateWatch) *driver.UninstallResult {
		defer close(ended)
		delete(w.winget.copies, "Example.Notes")
		watch.Prepare()
		setup = w.programs.start(1, setupProgram)
		watch.Start(setup)
		<-hold
		watch.End()
		return &driver.UninstallResult{Status: driver.StatusUninstalled}
	}
	r, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true})
	if failure != nil || r.Partial || !slices.Equal(r.RemovedRefs, []string{"Example.Notes"}) || !slices.Equal(refsWith(r.Warnings, warningUninstallerOpen), []string{"winget:Example.Notes"}) {
		t.Errorf("%+v, %+v", r, failure)
	}
	if _, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Paint", Confirm: true}); failure == nil || failure.Code != envelope.ErrInstallerRunning {
		t.Errorf("the next removal: %+v", failure)
	}
}

// An update that was cut off stays known through the removal of another app, also while its uninstaller runs.
func TestARemovalKeepsTheUpdateThatWasCutOff(t *testing.T) {
	w := newWindowsWithApps(t)
	setup := w.programs.start(1, setupProgram)
	left := aLeftFile(proclist.Process{ID: setup, Born: uint64(setup)}, time.Hour)
	w.programs.end(setup)
	leaveInstaller(t, left)
	known := func(when string) {
		t.Helper()
		if cut := interruptedUpdate(); cut == nil || cut.Ref != left.Ref {
			t.Errorf("%s it is %+v", when, cut)
		}
	}
	known("before")
	w.winget.does["Example.Notes"] = func(watch driver.UpdateWatch) *driver.UninstallResult {
		watch.Prepare()
		uninstaller := w.programs.start(1, setupProgram)
		watch.Start(uninstaller)
		known("during the removal")
		w.programs.end(uninstaller)
		watch.End()
		delete(w.winget.copies, "Example.Notes")
		return &driver.UninstallResult{Status: driver.StatusUninstalled}
	}
	if r, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true}); failure != nil || len(r.RemovedRefs) != 1 {
		t.Fatalf("%+v, %+v", r, failure)
	}
	known("after")
}

// The package manager can go away between the setup and the removal.
func TestARemovalWithoutWinget(t *testing.T) {
	newWindowsWithApps(t)
	newDriverFn = func() (driver.Driver, error) { return nil, errors.New("winget: executable file not found") }
	if _, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true}); failure == nil || failure.Code != envelope.ErrWingetNotAvailable {
		t.Errorf("%+v", failure)
	}
	r, failure := rolledBack(t, RollbackFlags{RunID: "run-2", RemoveApps: allOfRun, Confirm: true})
	if failure != nil || !r.Partial || !sameSet(r.RemovedRefs, []string{"example-tool", "other-tool"}) || !sameSet(r.FailedRefs, []string{"Example.Notes", "Example.Paint"}) {
		t.Errorf("%+v, %+v", r, failure)
	}
}

// An uninstaller waits for an answer in a window. Endstate ends its wait, starts nothing beside it, and looks at the
// next pick whether the app is gone.
func TestNothingStartsBesideAnUninstallerThatWaits(t *testing.T) {
	w := newWindowsWithApps(t)
	rights := hasAdministratorRightsFn
	t.Cleanup(func() { hasAdministratorRightsFn = rights })
	hasAdministratorRightsFn = func() bool { return true } // each app has a call of its own
	installerPatience = 30 * time.Millisecond
	hold, ended := make(chan struct{}), make(chan struct{})
	setup := 0
	w.winget.does["Example.Notes"] = func(watch driver.UpdateWatch) *driver.UninstallResult {
		defer close(ended)
		watch.Prepare()
		setup = w.programs.start(1, setupProgram)
		watch.Start(setup)
		<-hold
		watch.End()
		return &driver.UninstallResult{Status: driver.StatusUninstalled}
	}
	r, failure := rolledBack(t, RollbackFlags{RunID: "run-2", RemoveApps: "winget:Example.Notes,winget:Example.Paint", Confirm: true})
	if failure == nil || failure.Code != envelope.ErrRollbackFailed || !r.Partial || !slices.Equal(r.FailedRefs, []string{"Example.Notes", "Example.Paint"}) ||
		!slices.Equal(refsWith(r.Warnings, warningRemovalUnknown), []string{"winget:Example.Notes"}) || !strings.Contains(failure.Message, "did not begin to remove Example.Paint") {
		t.Fatalf("%+v, %+v", r, failure)
	}
	if file := runningInstaller(); file == nil || file.Ref != "Example.Notes" || file.Action != removing || file.Process != setup {
		t.Fatalf("the file = %+v", file)
	}
	if cut := interruptedUpdate(); cut != nil {
		t.Errorf("a removal counts as an update that was cut off: %+v", cut)
	}
	for name, run := range map[string]func() *envelope.Error{
		"the same pick": func() *envelope.Error {
			_, failure := rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true})
			return failure
		},
		"a setup": func() *envelope.Error {
			_, failure := RunApply(ApplyFlags{Manifest: twoAppManifest(t)})
			return failure
		},
	} {
		if failure := run(); failure == nil || failure.Code != envelope.ErrInstallerRunning || !strings.Contains(failure.Message, "still being removed") {
			t.Errorf("%s beside it: %+v", name, failure)
		}
	}
	if len(w.winget.calls) != 1 {
		t.Errorf("started %v", w.winget.calls)
	}
	// The person answers.
	w.programs.end(setup)
	if cut := interruptedUpdate(); cut != nil {
		t.Errorf("a removal that ended counts as an update that was cut off: %+v", cut)
	}
	close(hold)
	<-ended
	delete(w.winget.copies, "Example.Notes")
	if r, failure = rolledBack(t, RollbackFlags{RemoveApps: "winget:Example.Notes", Confirm: true}); failure != nil || !slices.Equal(r.RemovedRefs, []string{"Example.Notes"}) || len(w.winget.calls) != 1 {
		t.Errorf("the next pick: %+v, %+v, started %v", r, failure, w.winget.calls)
	}
}

// Without the rights of an administrator, Chocolatey removes all its picked apps in one call.
func TestOneCallOfChocolateyThatWaits(t *testing.T) {
	w := newWindowsWithApps(t)
	rights := hasAdministratorRightsFn
	t.Cleanup(func() { hasAdministratorRightsFn = rights })
	hasAdministratorRightsFn = func() bool { return false }
	installerPatience = 30 * time.Millisecond
	hold, ended := make(chan struct{}), make(chan struct{})
	setup := 0
	t.Cleanup(func() { w.programs.end(setup); close(hold); <-ended })
	w.choco.does["example-tool"] = func(watch driver.UpdateWatch) *driver.UninstallResult {
		defer close(ended)
		watch.Prepare()
		setup = w.programs.start(1, setupProgram)
		watch.Start(setup)
		<-hold
		watch.End()
		return &driver.UninstallResult{Status: driver.StatusUninstalled}
	}
	delete(w.choco.copies, "other-tool")
	r, failure := rolledBack(t, RollbackFlags{RemoveApps: "chocolatey:example-tool,chocolatey:other-tool", Confirm: true})
	if failure != nil || !slices.Equal(r.RemovedRefs, []string{"other-tool"}) || !slices.Equal(refsWith(r.Warnings, warningRemovalUnknown), []string{"chocolatey:example-tool"}) {
		t.Errorf("%+v, %+v", r, failure)
	}
}

// The person reads before the removal which app is open. A program of the Windows services counts for nobody.
func TestThePreviewOfARemovalNamesOpenApps(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	c := live(t, func(c *liveComputer) {
		entry := notesEntry
		entry.DisplayIcon = `C:\Example\Notes.exe`
		c.listed = []arp.Entry{entry}
		// The save says which entry of the uninstall list is the app.
		c.save = windowsSave(`{"id": "notes", "refs": {"windows": "Example.Notes"}, "fingerprint": {"key": "ExampleNotes", "publisher": "Example"}}`)
	})
	seedDriverGeneration(t, "winget", "run-1", "Example.Notes", "Example.Unknown")
	preview := func() []CommandWarning {
		t.Helper()
		r, failure := rolledBack(t, RollbackFlags{RunID: "run-1", RemoveApps: allOfRun, DryRun: true})
		if failure != nil {
			t.Fatal(failure)
		}
		return r.Warnings
	}
	about := func(warnings []CommandWarning, ref string) string {
		for _, w := range warnings {
			if w.Code == warningAppRunning && w.Ref == ref {
				return w.Message
			}
		}
		return ""
	}
	if says := about(preview(), "Example.Unknown"); !strings.Contains(says, "cannot tell whether Example.Unknown is open") {
		t.Errorf("an app whose program nobody knows: %q", says)
	}
	if says := about(preview(), "Example.Notes"); says != "" {
		t.Errorf("a closed app: %q", says)
	}
	c.programs.start(1, `C:\Example\Notes.exe`)
	if says := about(preview(), "Example.Notes"); !strings.HasPrefix(says, "Example Notes 2 is open. ") {
		t.Errorf("an open app: %q", says)
	}
	c.programs.mu.Lock()
	for i := range c.programs.list {
		c.programs.list[i].Service = true
	}
	c.programs.mu.Unlock()
	if says := about(preview(), "Example.Notes"); says != "" {
		t.Errorf("its service: %q", says)
	}
	c.programs.unreadable = true
	if says := about(preview(), "Example.Notes"); !strings.Contains(says, "cannot tell") {
		t.Errorf("without a list of the programs: %q", says)
	}
}

// The apps of a run can be gone already, or it added none.
func TestARunWithoutAnAppToRemove(t *testing.T) {
	w := newWindowsWithApps(t)
	if _, failure := rolledBack(t, RollbackFlags{RunID: "run-1", RemoveApps: allOfRun, Confirm: true}); failure != nil {
		t.Fatal(failure)
	}
	before, err := provision.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, flags := range []RollbackFlags{{DryRun: true}, {Confirm: true}} {
		flags.RunID, flags.RemoveApps = "run-1", allOfRun
		r, failure := rolledBack(t, flags)
		if failure != nil || r.Warning != "This run has no app that --remove-apps can remove." || len(r.RemovedRefs)+len(r.FailedRefs)+len(r.Warnings) > 0 || r.Partial || r.NewGeneration != 0 {
			t.Errorf("%+v: %+v, %+v", flags, r, failure)
		}
	}
	after, err := provision.List()
	if err != nil || len(after) != len(before) || len(w.winget.calls) != 1 {
		t.Errorf("%d records after %d, started %v, %v", len(after), len(before), w.winget.calls, err)
	}
}

// Chocolatey is an app of some saves. Its removal can take along what came through it.
func TestARemovalSaysWhatBecomesOfChocolatey(t *testing.T) {
	group := func(backend, ref string) rollbackDriverGroup {
		return rollbackDriverGroup{backend: backend, packages: []provision.PackageRecord{{Ref: ref}}}
	}
	for want, groups := range map[string][]rollbackDriverGroup{
		"":                  {group("winget", "Example.Notes")},
		"stays":             {group("chocolatey", "example-tool")},
		"can also delete":   {group("chocolatey", "example-tool"), group("winget", "Chocolatey.Chocolatey")},
		"can also delete a": {group("chocolatey", "chocolatey")},
	} {
		if says := removalOfChocolatey(groups); !strings.Contains(says, want) || want == "" && says != "" {
			t.Errorf("%+v: %q, want %q", groups, says, want)
		}
	}
}
