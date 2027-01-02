// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// An error after the installs leaves their history and their result. An undo then
// takes the packages of Nix back, and leaves the apps that Winget installed.
func TestARefusalAfterTheInstallsKeepsTheirResultAndHistory(t *testing.T) {
	keepBoxSeams(t)
	for option, world := range map[string]string{"--prune": boxOwnNix, "--repin": boxLanes} {
		b := newBox(t, world, "success")
		result, envErr, err := typedRun("apply", "--manifest", b.path(boxSetup), option)
		if err != nil || envErr == nil || envErr.Code != envelope.ErrInternalError || !strings.Contains(envErr.Message, "--confirm") {
			t.Fatalf("%s: %+v %v", option, envErr, err)
		}
		run, ok := result.(*ApplyResult)
		if !ok || run == nil || run.Summary.Success != 2 || run.StateRunID == "" {
			t.Fatalf("%s: the installs are not in the result: %+v", option, result)
		}
		text := Text(run, true)
		if option == "--prune" && !strings.Contains(text, "To try again, which also removes extra: endstate apply ") {
			t.Errorf("the text does not say that the next run removes an app:\n%s", text)
		}
		undo, stay := "endstate rollback --run-id "+run.StateRunID, world == boxLanes
		if stay {
			undo = "An undo leaves the apps that the run added."
		}
		if !strings.Contains(text, undo) || !strings.Contains(text, option+" --confirm") {
			t.Errorf("%s: the text has no undo or no next step:\n%s", option, text)
		}
		if b.apps["here"] != "1" || b.apps["extra"] == "" {
			t.Errorf("%s changed the computer without --confirm: %v", option, b.apps)
		}
		if _, envErr, _ = typedRun("rollback", "--run-id", run.StateRunID, "--confirm"); envErr != nil || (b.apps["tool"] != "") != stay || (b.apps["other"] != "") != stay || b.apps["here"] == "" {
			t.Errorf("%s: after the rollback %v, %+v", option, b.apps, envErr)
		}
	}
}

func TestARunThatCannotWriteItsHistorySaysSo(t *testing.T) {
	keepBoxSeams(t)
	b := newBox(t, boxLanes, "no history")
	result, envErr, _ := typedRun("apply", "--manifest", b.path(boxSetup))
	if envErr != nil {
		t.Fatalf("a package driver gives a warning, not %+v", envErr)
	}
	run := result.(*ApplyResult)
	warnings := 0 // the run tries it for each app, and says so once
	for _, w := range run.Warnings {
		if w.Code == WarningHistoryNotWritten {
			warnings++
		}
	}
	if warnings != 1 || run.Summary.Failed != 0 {
		t.Errorf("%d warnings: %+v", warnings, run)
	}
	if text := Text(run, false); strings.Contains(text, "endstate rollback") || !strings.Contains(text, "remove them yourself: Example.Tool (tool), Example.Other (other)") {
		t.Errorf("the undo of a run without history:\n%s", text)
	}

	b = newBox(t, boxOwnNix, "no history")
	result, envErr, _ = typedRun("apply", "--manifest", b.path(boxSetup))
	if envErr == nil || envErr.Code != "PROVENANCE_WRITE_FAILED" {
		t.Fatalf("Nix: %+v", envErr)
	}
	if text := Text(result, true); strings.Contains(text, "endstate rollback") || !strings.Contains(text, "remove them yourself: tool, other") {
		t.Errorf("the undo of a run without history:\n%s", text)
	}
}

// An app that is gone after its install has its reason in the JSON. The counts stay.
func TestAnAppThatIsGoneAfterItsInstallHasItsReason(t *testing.T) {
	keepBoxSeams(t)
	for _, world := range []string{boxLanes, boxOwnNix} {
		b := newBox(t, world, "success")
		usual, _, _ := typedRun("apply", "--manifest", b.path(boxSetup), "--only", "tool,other")
		b = newBox(t, world, "success")
		b.gone = "tool"
		result, envErr, _ := typedRun("apply", "--manifest", b.path(boxSetup), "--only", "tool,other")
		run, ok := result.(*ApplyResult)
		if envErr != nil || !ok {
			t.Fatalf("%s: %+v", world, envErr)
		}
		for _, a := range run.Actions {
			switch {
			case a.ID == "tool" && (a.Status != "installed" || a.Reason != "missing" || a.Message == ""):
				t.Errorf("%s: the app that is gone: %+v", world, a)
			case a.ID == "other" && (a.Status != "installed" || a.Reason != ""):
				t.Errorf("%s: the app that is there: %+v", world, a)
			}
		}
		if run.Summary.Failed != 0 || run.Summary.Success != 2 || run.Outcome != usual.(*ApplyResult).Outcome {
			t.Errorf("%s: %+v, %s", world, run.Summary, run.Outcome)
		}
	}
}

func TestAnAppThatIsGoneAfterItsInstallWithHomebrewHasItsReason(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	setup := writeTempManifest(t, `{"version":1,"name":"brew","apps":[{"id":"hello","driver":"brew","refs":{"darwin":"hello"}}]}`)
	packages := &forgetfulBrew{fakeBrewDriver{installed: map[string]bool{}}}
	withRealizerAndBrew(&fakeRealizer{currentSet: realizer.Set{Elements: map[string]realizer.Element{}}}, func() (driver.Driver, error) { return packages, nil }, func() {
		result, envErr := RunApply(ApplyFlags{Manifest: setup})
		if envErr != nil {
			t.Fatalf("%+v", envErr)
		}
		run := result.(*ApplyResult)
		if len(run.Actions) != 1 || run.Actions[0].Status != "installed" || run.Actions[0].Reason != driver.ReasonMissing || run.Actions[0].Message == "" {
			t.Errorf("the app that is gone: %+v", run.Actions)
		}
		if text := Text(run, false); !strings.Contains(text, missingAfterApply) {
			t.Errorf("the text does not say it:\n%s", text)
		}
	})
}

// Homebrew alone changed the computer. An error after it leaves its result too.
func TestAFailedActivationAfterAnInstallWithHomebrewKeepsItsResult(t *testing.T) {
	setup := &manifest.Manifest{Version: 1, Name: "brew", HomeManager: &manifest.HomeManagerConfig{Flake: "/dot#bad"}}
	apps := []manifest.App{{ID: "hello", Driver: "brew", Refs: map[string]string{"darwin": "hello", "linux": "hello"}}}
	for _, there := range []bool{false, true} {
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		packages := &fakeBrewDriver{installed: map[string]bool{"hello": there}}
		nix := &fakeRealizer{homeErr: &realizer.Error{Code: envelope.ErrInstallFailed, Subcode: "eval", Stage: "eval"}}
		result, envErr := runApplyRealizer(ApplyFlags{Manifest: "brew", EnableRestore: true}, setup, nix, noopEmitter(), "run-brew", nil, nil, nil, apps, packages)
		if envErr == nil || envErr.Code != envelope.ErrInstallFailed || nix.activateCalls != 1 {
			t.Fatalf("there %v: the activation did not fail: %+v", there, envErr)
		}
		run, ok := result.(*ApplyResult)
		if there {
			if ok && run != nil {
				t.Errorf("a run that changed nothing has a result: %+v", run)
			}
			continue
		}
		if !ok || run == nil || run.Summary.Success != 1 || len(run.Actions) != 1 || run.Actions[0].ID != "hello" || run.Actions[0].Status != "installed" {
			t.Errorf("the install is not in the result: %+v", result)
		}
	}
}

// forgetfulBrew says that it installed an app, and does not have it afterwards.
type forgetfulBrew struct{ fakeBrewDriver }

func (f *forgetfulBrew) Install(ref string) (*driver.InstallResult, error) {
	return &driver.InstallResult{Status: driver.StatusInstalled}, nil
}

// A filter goes with the commands from verify over plan to apply.
func TestTheFilterGoesWithTheNextCommands(t *testing.T) {
	keepBoxSeams(t)
	b := newBox(t, boxLanes, "success")
	words := []string{"verify", "--manifest", b.path(boxSetup), "--restore-filter", "apps.tool"}
	for _, next := range []string{"To see what would change", "To install, and to put back the settings too", ""} {
		result, envErr, err := typedRun(words...)
		if err != nil || envErr != nil {
			t.Fatalf("%q: %+v %v", words, envErr, err)
		}
		text := Text(result, false)
		words = nil
		for _, printed := range printedCommands(text) {
			if printed.sentence == next {
				words = shellWords(t, printed.line)
			}
		}
		if next != "" && words == nil {
			t.Fatalf("no line %q in\n%s", next, text)
		}
	}
	if got, want := b.look().files, map[string]string{"here": "here of the person", "tool": "tool of the setup"}; !maps.Equal(got, want) {
		t.Errorf("the files are %v, want %v", got, want)
	}
}

// A preview on a computer where the person first sets up Nix by hand says so with its command.
func TestAPreviewThatWaitsForThePersonSaysSo(t *testing.T) {
	keepBoxSeams(t)
	for command, option := range map[string]string{"apply": "--manifest", "rebuild": "--from"} {
		b := newBox(t, boxOwnNix, "needs a person")
		result, envErr, _ := typedRun(command, option, b.path(boxSetup), "--dry-run")
		if envErr != nil {
			t.Fatalf("%s: %+v", command, envErr)
		}
		if text := Text(result, false); strings.Contains(text, "To do it") || !strings.Contains(text, "After the command of the warning, do it with: endstate "+command) {
			t.Errorf("%s:\n%s", command, text)
		}
	}
}

func TestVerifyNamesTheCommandThatChangesTheVersions(t *testing.T) {
	keepBoxSeams(t)
	b := newBox(t, boxLanes, "success")
	b.apps["tool"], b.apps["other"] = "1", "1"
	result, _, _ := typedRun("verify", "--manifest", b.path(boxSetup), "--no-restore")
	want := "To change the versions that differ: endstate apply --manifest " + commandPath(b.path(boxSetup), "linux") + " --repin --confirm"
	if text := Text(result, false); !strings.Contains(text, want) || strings.Contains(text, "endstate plan") {
		t.Errorf("want %s in\n%s", want, text)
	}
}

func TestARestoreOfPreferencesAloneCountsNoSettings(t *testing.T) {
	keepBoxSeams(t)
	b := newBox(t, boxOwnNix, "success")
	setup := b.path("preferences.jsonc")
	if err := os.WriteFile(setup, []byte(`{"version":1,"name":"p","apps":[{"id":"tool","refs":{"linux":"tool"}}],
	  "settings":[{"appId":"tool","moduleId":"apps.tool","id":"tabs","sourceOs":"linux","value":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	result, envErr, _ := typedRun("restore", "--manifest", setup, "--enable-restore")
	if envErr != nil {
		t.Fatalf("%+v", envErr)
	}
	want := "Only an apply sets the preferences, and it installs the apps too: endstate apply --manifest " + setup + " --enable-restore"
	if text := Text(result, false); strings.Contains(text, "0 in the setup") || !strings.Contains(text, want) {
		t.Errorf("want %s in\n%s", want, text)
	}
}

func TestWithoutANetworkTheErrorSaysSo(t *testing.T) {
	failure := &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "network", Raw: "could not resolve host"}
	inputs := &realizer.Error{Code: realizer.ErrInputProvenanceUnresolved, Subcode: "network", Raw: "unable to download"}
	for name, test := range map[string]struct {
		got  *envelope.Error
		code envelope.ErrorCode
	}{
		"packages": {realizerEnvelopeError(failure), envelope.ErrRealizerUnavailable},
		"inputs":   {inputResolutionError(inputs), realizer.ErrInputProvenanceUnresolved},
	} {
		if got := test.got; got.Code != test.code || got.Message != noNetwork || got.Remediation != checkNetwork || got.Detail == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A server that answered with an error was reached, so the person is not sent to the connection.
func TestAFailedActivationNamesTheNetworkOnlyWithoutAnAnswer(t *testing.T) {
	for raw, offline := range map[string]bool{
		"error: unable to download 'https://example.invalid/x': Could not resolve hostname (6)":                             true,
		"error: unable to download 'https://example.invalid/x': HTTP error 503":                                             false,
		"warning: unable to download 'https://example.invalid/x': Could not resolve hostname (6)\nerror: activation failed": false,
	} {
		got := homeActivationError(&realizer.Error{Code: envelope.ErrInstallFailed, Subcode: "network", Raw: raw})
		if (got.Message == noNetwork && got.Remediation == checkNetwork) != offline || !strings.Contains(fmt.Sprint(got.Detail), raw) {
			t.Errorf("%q gives %+v", raw, got)
		}
	}
}
