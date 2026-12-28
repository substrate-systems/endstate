// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	twoNixProgramsManifest = `{"version": 1, "name": "nix-only", "apps": [
  {"id": "ripgrep", "refs": {"linux": "nixpkgs#ripgrep"}},
  {"id": "jq", "refs": {"linux": "nixpkgs#jq"}}
]}`
	oneNixProgramManifest = `{"version": 1, "name": "nix-and-flatpak", "apps": [
  {"id": "jq", "refs": {"linux": "nixpkgs#jq"}},
  {"id": "code", "driver": "flatpak", "refs": {"linux": "com.visualstudio.code"}}
]}`
	flatpakOnlyManifest = `{"version": 1, "name": "flatpak-only", "apps": [
  {"id": "code", "driver": "flatpak", "refs": {"linux": "com.visualstudio.code"}}
]}`
	terminalSetupCommand = "sudo start-the-daemon"
)

// linuxWithoutNix makes the real pre-step see a Linux host whose Nix does not
// work. The realizer fails every read the way a stopped daemon does, so a command
// that still asks it aborts.
func linuxWithoutNix(t *testing.T, bs *bootstrap.Bootstrapper) *fakeBrewDriver {
	t.Helper()
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	flatpakDriver := &fakeBrewDriver{installed: map[string]bool{}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpakDriver, nil }, fakeHostPackages{manager: distro.DNF})

	silent := &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "daemon"}
	origRealizer, origPreStep, origBootstrapper := newRealizerFn, bootstrapBackendsFn, newBootstrapperFn
	newRealizerFn = func() (realizer.Realizer, error) {
		return &fakeRealizer{currentErr: silent, planErr: silent}, nil
	}
	bootstrapBackendsFn = realEnsureBackends
	newBootstrapperFn = func() *bootstrap.Bootstrapper { return bs }
	t.Cleanup(func() {
		newRealizerFn, bootstrapBackendsFn, newBootstrapperFn = origRealizer, origPreStep, origBootstrapper
	})
	return flatpakDriver
}

func bootstrapperWithoutNix(t *testing.T, needsTerminal bool) *bootstrap.Bootstrapper {
	return &bootstrap.Bootstrapper{
		Detect:  func(bootstrap.Backend) (bool, error) { return false, nil },
		Install: func(bootstrap.Backend) error { t.Error("the setup ran"); return nil },
		Verify:  func(bootstrap.Backend) (bool, error) { return false, nil },
		NixSetup: func() bootstrap.Setup {
			return bootstrap.Setup{Command: "engine-setup", TerminalCommand: terminalSetupCommand, NeedsTerminal: needsTerminal}
		},
	}
}

// setupWarnings returns the backend_setup_* warnings, and checks that none names
// a backend product outside its command.
func setupWarnings(t *testing.T, warnings []CommandWarning) []CommandWarning {
	t.Helper()
	var out []CommandWarning
	for _, w := range warnings {
		if !strings.HasPrefix(w.Code, "backend_setup_") {
			continue
		}
		prose, _, _ := strings.Cut(w.Message, "`")
		if strings.Contains(strings.ToLower(prose), "nix") {
			t.Errorf("%s names a backend product: %q", w.Code, w.Message)
		}
		out = append(out, w)
	}
	return out
}

// readOnlyRun is one read-only command, reduced to its warnings and to the ids it
// reports as skipped because of the backend.
type readOnlyRun struct {
	name string
	run  func(path string) ([]CommandWarning, []string, *envelope.Error)
}

func readOnlyRuns() []readOnlyRun {
	const reason = "backend_unavailable"
	return []readOnlyRun{
		{"plan", func(path string) ([]CommandWarning, []string, *envelope.Error) {
			result, eerr := RunPlan(PlanFlags{Manifest: path})
			if eerr != nil {
				return nil, nil, eerr
			}
			var ids []string
			for _, a := range result.(*PlanResult).Actions {
				if a.CurrentStatus == "skipped" && a.Reason == reason {
					ids = append(ids, a.ID)
				}
			}
			return result.(*PlanResult).Warnings, ids, nil
		}},
		{"verify", func(path string) ([]CommandWarning, []string, *envelope.Error) {
			result, eerr := RunVerify(VerifyFlags{Manifest: path})
			if eerr != nil {
				return nil, nil, eerr
			}
			var ids []string
			for _, item := range result.(*VerifyResult).Results {
				if item.Status == "skip" && item.Reason == reason {
					ids = append(ids, item.ID)
				}
			}
			return result.(*VerifyResult).Warnings, ids, nil
		}},
		{"dry run", func(path string) ([]CommandWarning, []string, *envelope.Error) {
			result, eerr := RunApply(ApplyFlags{Manifest: path, DryRun: true})
			if eerr != nil {
				return nil, nil, eerr
			}
			var ids []string
			for _, a := range result.(*ApplyResult).Actions {
				if a.Status == "skipped" && a.Reason == reason {
					ids = append(ids, a.ID)
				}
			}
			return result.(*ApplyResult).Warnings, ids, nil
		}},
	}
}

func TestReadOnly_SilentNixIsOneWarningAndSkippedPrograms(t *testing.T) {
	for _, command := range readOnlyRuns() {
		for _, test := range []struct {
			name, manifest string
			needsTerminal  bool
			wantCode       string
			wantIDs        string
			wantCount      string
		}{
			{"setup possible, only Nix programs", twoNixProgramsManifest, false, WarningBackendSetupRequired, "ripgrep,jq", "2 programs"},
			{"setup possible, with Flatpak", oneNixProgramManifest, false, WarningBackendSetupRequired, "jq", "1 program "},
			{"setup needs a terminal", twoNixProgramsManifest, true, WarningBackendSetupManual, "ripgrep,jq", "2 programs"},
		} {
			t.Run(command.name+"/"+test.name, func(t *testing.T) {
				linuxWithoutNix(t, bootstrapperWithoutNix(t, test.needsTerminal))
				warnings, ids, eerr := command.run(writeTempManifest(t, test.manifest))
				if eerr != nil {
					t.Fatalf("a silent daemon aborted the command: %+v", eerr)
				}
				if got := strings.Join(ids, ","); got != test.wantIDs {
					t.Errorf("skipped programs = %q, want %q", got, test.wantIDs)
				}
				got := setupWarnings(t, warnings)
				if len(got) != 1 || got[0].Code != test.wantCode {
					t.Fatalf("setup warnings = %+v, want one %s", got, test.wantCode)
				}
				if !strings.Contains(got[0].Message, test.wantCount) {
					t.Errorf("message = %q, want the count %q", got[0].Message, test.wantCount)
				}
				if strings.Contains(got[0].Message, terminalSetupCommand) != test.needsTerminal {
					t.Errorf("message = %q, command expected: %v", got[0].Message, test.needsTerminal)
				}
			})
		}
	}
}

func TestReadOnly_NoSetupWarningWhenNoProgramNeedsNix(t *testing.T) {
	for _, command := range readOnlyRuns() {
		t.Run(command.name, func(t *testing.T) {
			linuxWithoutNix(t, bootstrapperWithoutNix(t, false))
			warnings, _, eerr := command.run(writeTempManifest(t, flatpakOnlyManifest))
			if eerr != nil {
				t.Fatal(eerr)
			}
			if got := setupWarnings(t, warnings); len(got) != 0 {
				t.Errorf("setup warnings = %+v, want none", got)
			}
		})
	}
}

// An apply without an answer to the setup says what its preview said: how many programs
// wait for it, and the command where the person has to run it. With --no-bootstrap the
// person has answered.
func TestRunApply_Linux_WithoutAnAnswerSaysWhatThePreviewSaid(t *testing.T) {
	for _, needsTerminal := range []bool{false, true} {
		run := func(flags ApplyFlags) []CommandWarning {
			linuxWithoutNix(t, bootstrapperWithoutNix(t, needsTerminal))
			flags.Manifest = writeTempManifest(t, twoNixProgramsManifest)
			result, eerr := RunApply(flags)
			if eerr != nil {
				t.Fatal(eerr)
			}
			return setupWarnings(t, result.(*ApplyResult).Warnings)
		}
		preview, applied := run(ApplyFlags{DryRun: true}), run(ApplyFlags{})
		if len(preview) != 1 || !reflect.DeepEqual(applied, preview) {
			t.Errorf("needs a terminal: %t: apply warns %+v, its preview %+v", needsTerminal, applied, preview)
		}
		if declined := run(ApplyFlags{NoBootstrap: true}); len(declined) != 0 {
			t.Errorf("needs a terminal: %t: a declined setup is offered again: %+v", needsTerminal, declined)
		}
	}
}

// A profile whose only realizer-lane app is checked by hand needs no package, so
// it never asks for the administrator password.
func TestRunApply_Linux_ManualAppStartsNoSetup(t *testing.T) {
	linuxWithoutNix(t, bootstrapperWithoutNix(t, false))
	path := writeTempManifest(t, `{"version": 1, "name": "manual", "apps": [
  {"id": "tool", "manual": {"verifyPath": "/nonexistent/tool", "instructions": "x"}}
]}`)
	result, eerr := RunApply(ApplyFlags{Manifest: path, BootstrapBackends: true})
	if eerr != nil {
		t.Fatal(eerr)
	}
	if got := setupWarnings(t, result.(*ApplyResult).Warnings); len(got) != 0 {
		t.Errorf("setup warnings = %+v, want none", got)
	}
}

// Every outcome of a consented setup keeps the other lanes running, skips the Nix
// program and is named by one code.
func TestRunApply_Linux_ConsentedSetupSaysHowItEnded(t *testing.T) {
	failWith := func(failure bootstrap.SetupFailure) error {
		return &bootstrap.SetupError{Failure: failure, Err: errors.New("raw tool output")}
	}
	for _, test := range []struct {
		name          string
		needsTerminal bool
		installErr    error
		wantCode      string
		wantCommand   bool
		wantEvent     bool
	}{
		{"needs a terminal", true, nil, WarningBackendSetupManual, true, false},
		{"window closed", false, failWith(bootstrap.SetupCancelled), WarningBackendSetupCancelled, false, false},
		{"not authorized", false, failWith(bootstrap.SetupNotAuthorized), WarningBackendSetupNotAuthorized, true, false},
		{"update staged", false, failWith(bootstrap.SetupBlocked), WarningBackendSetupBlocked, false, false},
		{"update stored", false, failWith(bootstrap.SetupUpdateStored), WarningBackendSetupBlocked, false, false},
		{"repositories unreachable", false, failWith(bootstrap.SetupSourcesUnavailable), WarningBackendSetupFailed, false, true},
		{"step failed", false, failWith(bootstrap.SetupFailed), WarningBackendSetupFailed, true, true},
		{"the account has no name", false, failWith(bootstrap.SetupAccountUnknown), WarningBackendSetupFailed, false, false},
		{"SELinux refuses it", false, failWith(bootstrap.SetupUnsupported), WarningBackendSetupFailed, false, true},
		{"daemon silent after the step", false, nil, WarningBackendSetupFailed, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			bs := bootstrapperWithoutNix(t, test.needsTerminal)
			if !test.needsTerminal {
				bs.Install = func(bootstrap.Backend) error { return test.installErr }
			}
			flatpakDriver := linuxWithoutNix(t, bs)
			emitter, stream := captureBootstrapEmitter()
			origEmitter := newApplyEmitterFn
			newApplyEmitterFn = func(string, bool) *events.Emitter { return emitter }
			t.Cleanup(func() { newApplyEmitterFn = origEmitter })

			raw, eerr := RunApply(ApplyFlags{Manifest: writeTempManifest(t, oneNixProgramManifest), BootstrapBackends: true, Events: "jsonl"})
			if eerr != nil {
				t.Fatalf("an unfinished setup aborted the run: %+v", eerr)
			}
			result := raw.(*ApplyResult)
			if !hasAction(result.Actions, "jq", "nix", "skipped") || len(flatpakDriver.installCalls) != 1 {
				t.Errorf("actions = %+v, Flatpak installs = %v; want jq skipped and the other lane to run", result.Actions, flatpakDriver.installCalls)
			}
			got := setupWarnings(t, result.Warnings)
			if len(got) != 1 || got[0].Code != test.wantCode {
				t.Fatalf("setup warnings = %+v, want one %s", got, test.wantCode)
			}
			if strings.Contains(got[0].Message, terminalSetupCommand) != test.wantCommand {
				t.Errorf("message = %q, command expected: %v", got[0].Message, test.wantCommand)
			}
			if strings.Contains(got[0].Message, "raw tool output") {
				t.Errorf("message carries raw tool output: %q", got[0].Message)
			}
			if event := strings.Contains(stream.String(), `"event":"error"`); event != test.wantEvent {
				t.Errorf("error event = %v, want %v: %s", event, test.wantEvent, stream.String())
			}
		})
	}
}

func TestRealEnsureBackends_ConsentShowsTheCommandOfThisHost(t *testing.T) {
	emitter, stream := captureBootstrapEmitter()
	withBootstrapper(bootstrapperWithoutNix(t, false), func() {
		_, _ = realEnsureBackends([]bootstrap.Backend{bootstrap.BackendNix}, true, Consent{Programs: 1}, emitter)
	})
	requests := consentLines(t, stream)
	if len(requests) != 1 {
		t.Fatalf("consent events = %v, want one", requests)
	}
	if details, _ := requests[0]["details"].([]interface{}); len(details) != 1 || details[0] != "engine-setup" {
		t.Errorf("consent details = %v, want the command this host would run", requests[0]["details"])
	}
}

// Before the password a person reads what their account keeps, and how it goes away again.
func TestLastingRight_IsSaidBeforeThePassword(t *testing.T) {
	undo := []string{"sudo gpasswd --delete person group", "sudo setfacl --remove user:person /example"}
	for _, test := range []struct {
		undo, needed []string
	}{{undo, []string{"lasting right", undo[0], undo[1]}}, {nil, nil}} {
		var before, during string
		var warned []CommandWarning
		bs := bootstrapperWithoutNix(t, false)
		bs.NixSetup = func() bootstrap.Setup {
			return bootstrap.Setup{Command: "engine-setup", TerminalCommand: terminalSetupCommand, Undo: test.undo}
		}
		bs.Install = func(bootstrap.Backend) error { _, err := os.Stderr.WriteString("Password: "); return err }
		emitter, _ := captureBootstrapEmitter()
		withBootstrapper(bs, func() {
			_, _ = realEnsureBackends([]bootstrap.Backend{bootstrap.BackendNix}, true, Consent{Programs: 1, Warn: func(w CommandWarning) { before, warned = before+w.Message, append(warned, w) }}, emitter)
			during = captureStderr(t, func() {
				_, _ = realEnsureBackends([]bootstrap.Backend{bootstrap.BackendNix}, true, Consent{Programs: 1, Granted: true}, emitter)
			})
		})
		if len(warned) != 1 || !slices.Equal(warned[0].UndoCommands, test.undo) {
			t.Errorf("the warning has the undo commands %+v, want %q", warned, test.undo)
		}
		text := Text(&PlanResult{Warnings: warned}, false)
		for _, command := range test.undo {
			if !strings.Contains(text, "\n    "+command+"\n") {
				t.Errorf("the text has no line of its own for %q:\n%s", command, text)
			}
		}
		during, _, asked := strings.Cut(during, "Password: ")
		if !asked || (during != "") != (test.undo != nil) || strings.Contains(before, "lasting right") != (test.undo != nil) {
			t.Errorf("with the way back %q the warning says %q, and the run %q before the password", test.undo, before, during)
		}
		for i, want := range test.needed {
			if i > 0 {
				want = "\n  " + want + "\n" // alone in its line
			}
			if !strings.Contains(during, want) {
				t.Errorf("%q does not say %q", during, want)
			}
		}
	}
}

// Endstate takes the unfinished Nix away for nobody, so the person gets the command.
func TestSetupWarning_SELinuxNamesTheRemovalOfTheUnfinishedNix(t *testing.T) {
	got := setupFailedWarning(3, bootstrap.SetupUnsupported, bootstrap.Setup{}).Message
	for _, want := range []string{"3 programs were skipped", "Trying again does not help", "`sudo /nix/nix-installer uninstall`"} {
		if !strings.Contains(got, want) {
			t.Errorf("the message %q does not say %q", got, want)
		}
	}
}

// A warning that goes to the terminal at once is one line too, whatever a program answered.
func TestSetupValues_AWarningOnTheTerminalIsOneLine(t *testing.T) {
	const own = "To install: endstate apply --manifest other"
	said := captureStderr(t, func() {
		updateSource("example", errors.New("x\n"+own))
		(&updateRun{emitter: events.NewEmitter("", false)}).warn("The list was not read", errors.New("x\n"+own))
	})
	if strings.Count(said, "x "+own) != 2 || strings.Contains(said, "\n"+own) {
		t.Errorf("the terminal shows\n%s", said)
	}
}
