// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

const threeAppsOneFromWinget = `
	{"id":"a","refs":{"windows":"Example.A"}},
	{"id":"b","driver":"chocolatey","refs":{"windows":"example-b"}},
	{"id":"c","driver":"chocolatey","refs":{"windows":"example-c"}}`

// withoutChocolatey runs f on a Windows computer without Chocolatey. install is what the setup does.
func withoutChocolatey(t *testing.T, first bootstrap.SetupFailure, install error, f func(asked *int)) {
	t.Helper()
	asked, works := 0, false
	bs := &bootstrap.Bootstrapper{
		Detect: func(bootstrap.Backend) (bool, error) { return works, nil },
		Install: func(bootstrap.Backend) error {
			asked++
			works = install == nil
			return install
		},
		Verify: func(bootstrap.Backend) (bool, error) { return works, nil },
		ChocolateySetup: func() bootstrap.Setup {
			return bootstrap.Setup{Command: "winget install example", TerminalCommand: "winget install example", Failure: first}
		},
	}
	orig := bootstrapBackendsFn
	bootstrapBackendsFn = realEnsureBackends
	t.Cleanup(func() { bootstrapBackendsFn = orig })
	withBootstrapperOn("windows", bs, func() { f(&asked) })
}

func TestChocolateySetup_EveryCommandSaysWhatTheAppsWaitFor(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	const required = "2 apps here come from Chocolatey, a free service that installs apps on Windows. Endstate can set it up once. Windows then asks for an administrator's yes. Without it, these apps are left out and everything else goes on."
	for name, tc := range map[string]struct {
		first       bootstrap.SetupFailure
		install     error
		flags       ApplyFlags
		code, says  string // of the only warning, "" for none
		setups      int
		asksInEvent bool
	}{
		"nobody answered yet": {code: "backend_setup_required", says: required, asksInEvent: true},
		"a preview":           {flags: ApplyFlags{DryRun: true}, code: "backend_setup_required", says: required},
		"a no":                {flags: ApplyFlags{NoBootstrap: true}},
		"a yes":               {flags: ApplyFlags{BootstrapBackends: true}, setups: 1},
		"a yes, and then a no to Windows": {install: &bootstrap.SetupError{Failure: bootstrap.SetupCancelled, Err: errors.New("exit status 1")}, flags: ApplyFlags{BootstrapBackends: true}, setups: 1,
			code: "backend_setup_cancelled", says: "Windows did not get an administrator's yes, so Chocolatey is not set up and 2 apps are left out. To set it up, apply again and agree when Windows asks."},
		"a rule": {install: &bootstrap.SetupError{Failure: bootstrap.SetupNotAuthorized, Err: errors.New("exit status 1")}, flags: ApplyFlags{BootstrapBackends: true}, setups: 1,
			code: "backend_setup_not_authorized", says: "A rule of this computer does not allow the setup of Chocolatey, so 2 apps are left out. The person who manages this computer can change that."},
		"it fails": {install: errors.New("exit status 1"), flags: ApplyFlags{BootstrapBackends: true}, setups: 1,
			code: "backend_setup_failed", says: "The setup of Chocolatey did not finish, so 2 apps are left out. To see the cause, run this command in a terminal: `winget install example`"},
		"no WinGet": {first: bootstrap.SetupNoWinget,
			code: "backend_setup_blocked", says: "Endstate sets Chocolatey up through WinGet, and this computer has no WinGet, so 2 apps are left out. Install “App Installer” from the Microsoft Store, then try again."},
		"no WinGet, and a yes": {first: bootstrap.SetupNoWinget, flags: ApplyFlags{BootstrapBackends: true},
			code: "backend_setup_blocked", says: "Endstate sets Chocolatey up through WinGet, and this computer has no WinGet, so 2 apps are left out. Install “App Installer” from the Microsoft Store, then try again."},
		"a broken Chocolatey": {first: bootstrap.SetupFoundBroken, flags: ApplyFlags{BootstrapBackends: true},
			code: "backend_setup_blocked", says: "Chocolatey is on this computer but does not answer, and Endstate does not change it, so 2 apps are left out. Repair Chocolatey, then try again."},
	} {
		t.Run(name, func(t *testing.T) {
			winget := &laneTestDriver{name: "winget", installed: map[string]bool{}}
			choco := &laneTestDriver{name: "chocolatey", installed: map[string]bool{}}
			if tc.flags.DryRun { // it takes an answer of Chocolatey for a proof that it works
				choco.batchErr = exec.ErrNotFound
			}
			tc.flags.Manifest = writeLaneManifest(t, threeAppsOneFromWinget)
			tc.flags.Events = "jsonl"
			emitted := &bytes.Buffer{}
			withoutChocolatey(t, tc.first, tc.install, func(setups *int) {
				withNamedDriverLanes(t, map[string]driver.Driver{"winget": winget, "chocolatey": choco}, emitted, func() {
					raw, eerr := RunApply(tc.flags)
					if eerr != nil {
						t.Fatalf("RunApply = %v", eerr)
					}
					result := raw.(*ApplyResult)
					switch {
					case tc.code == "" && len(result.Warnings) != 0:
						t.Errorf("warnings = %+v, want none", result.Warnings)
					case tc.code != "" && (len(result.Warnings) != 1 || result.Warnings[0].Code != tc.code || result.Warnings[0].Driver != "chocolatey" || result.Warnings[0].Message != tc.says):
						t.Errorf("warnings = %+v, want %s: %s", result.Warnings, tc.code, tc.says)
					}
					set := tc.setups == 1 && tc.install == nil
					for _, action := range result.Actions[1:] {
						if set && action.Status != driver.StatusInstalled || !set && (action.Status != "skipped" || action.Reason != "backend_unavailable" || action.Message != "Chocolatey is not set up on this computer") {
							t.Errorf("app = %+v", action)
						}
					}
					if !tc.flags.DryRun && !slices.Equal(winget.installCalls, []string{"Example.A"}) {
						t.Errorf("the other app: %q", winget.installCalls)
					}
					if *setups != tc.setups {
						t.Errorf("%d setups, want %d", *setups, tc.setups)
					}
				})
			})
			if got := strings.Contains(emitted.String(), `"event":"consent"`); got != tc.asksInEvent {
				t.Errorf("consent event = %v: %s", got, emitted)
			}
		})
	}
}

func TestChocolateySetup_PlanAndVerifySayItToo(t *testing.T) {
	path := writeLaneManifest(t, `{"id":"b","driver":"chocolatey","refs":{"windows":"example-b"}}`)
	const want = "1 app here comes from Chocolatey, a free service that installs apps on Windows. Endstate can set it up once. Windows then asks for an administrator's yes. Without it, this app is left out and everything else goes on."
	check := func(command string, warnings []CommandWarning, status, reason string) {
		t.Helper()
		if len(warnings) != 1 || warnings[0].Code != "backend_setup_required" || warnings[0].Driver != "chocolatey" || warnings[0].Message != want {
			t.Errorf("%s: warnings = %+v", command, warnings)
		}
		if status != "skipped" || reason != "backend_unavailable" {
			t.Errorf("%s: the app is %s/%s", command, status, reason)
		}
	}
	withoutChocolatey(t, "", nil, func(setups *int) {
		withNamedDriverLanes(t, map[string]driver.Driver{}, nil, func() {
			raw, eerr := RunPlan(PlanFlags{Manifest: path})
			if eerr != nil {
				t.Fatal(eerr)
			}
			plan := raw.(*PlanResult)
			check("plan", plan.Warnings, plan.Actions[0].CurrentStatus, plan.Actions[0].Reason)
			if text := plan.String(); !strings.Contains(text, "--bootstrap-backends") {
				t.Errorf("the next command does not set Chocolatey up:\n%s", text)
			}
			raw, eerr = RunVerify(VerifyFlags{Manifest: path})
			if eerr != nil {
				t.Fatal(eerr)
			}
			verify := raw.(*VerifyResult)
			check("verify", verify.Warnings, verify.Results[0].Status, verify.Results[0].Reason)
		})
		if *setups != 0 {
			t.Error("a command that only reads set Chocolatey up")
		}
	})
}
