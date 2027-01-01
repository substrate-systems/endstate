// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

func noNix() *fakeRealizer {
	return &fakeRealizer{currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "spawn", Raw: "exec: nix: not found"}}
}

func TestAMacWithoutNixSavesItsHomebrewPackages(t *testing.T) {
	recordMac(t, noNix(), nil)
	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	hostOSFn = func() string { return "darwin" }
	path := filepath.Join(t.TempDir(), "save.jsonc")
	var answer any
	var failure *envelope.Error
	withFakeGenerations(nil, nil, func() { answer, failure = RunCapture(CaptureFlags{Out: path}) })
	if failure != nil {
		t.Fatal(failure)
	}
	result := answer.(*CaptureResult)
	if len(result.AppsIncluded) != 2 || len(result.Warnings) != 0 { // a manager that is not here is no loss
		t.Errorf("the save has %d apps, and warns with %+v", len(result.AppsIncluded), result.Warnings)
	}

	opened, failure := RunApply(ApplyFlags{Manifest: result.OutputPath, DryRun: true})
	if failure != nil {
		t.Fatal(failure)
	}
	if rows := opened.(*ApplyResult).Actions; len(rows) != 2 || rows[0].Driver != "brew" || rows[1].Driver != "brew" {
		t.Errorf("the save opens with %+v", rows)
	}
}

func TestAMacWithoutNixWritesNoEmptySave(t *testing.T) {
	for name, test := range map[string]struct {
		brew  *fakeBrewEnumerator
		flags CaptureFlags
		code  envelope.ErrorCode
		says  string
	}{
		"Homebrew has nothing":  {&fakeBrewEnumerator{}, CaptureFlags{}, envelope.ErrCaptureFailed, "nothing to save"},
		"for others":            {&fakeBrewEnumerator{}, CaptureFlags{Sanitize: true}, envelope.ErrCaptureFailed, "nothing to save"},
		"Homebrew fails":        {&fakeBrewEnumerator{err: errors.New("failed")}, CaptureFlags{}, envelope.ErrCaptureFailed, "could not be read"},
		"the person wants Nix":  {&fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello"}}}, CaptureFlags{Drivers: []string{"nix"}}, envelope.ErrRealizerUnavailable, ""},
		"the person wants both": {&fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello"}}}, CaptureFlags{Drivers: []string{"nix", "brew"}}, envelope.ErrRealizerUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			recordMac(t, noNix(), nil)
			newBrewDriverFn = func() (driver.Driver, error) { return test.brew, nil }
			test.flags.Out = filepath.Join(t.TempDir(), "save.jsonc")
			_, failure := RunCapture(test.flags)
			if failure == nil || failure.Code != test.code || !strings.Contains(failure.Message, test.says) {
				t.Errorf("got %+v, want %s with %q", failure, test.code, test.says)
			}
			if _, err := os.Stat(test.flags.Out); !os.IsNotExist(err) {
				t.Errorf("a save was written: %v", err)
			}
		})
	}
}

// A Nix that is there and does not answer can have packages that the save would then lack.
func TestAMacWhoseNixFailsSavesNothing(t *testing.T) {
	for name, fails := range map[string]*fakeRealizer{
		"its daemon is down":   {currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Raw: "daemon down"}},
		"its program is gone":  noNix(),
		"it cannot be started": {currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "spawn", Raw: "permission denied"}},
	} {
		t.Run(name, func(t *testing.T) {
			recordMac(t, fails, nil)
			nixHasTraceFn = func() bool { return true }
			out := filepath.Join(t.TempDir(), "save.jsonc")
			if _, failure := RunCapture(CaptureFlags{Out: out}); failure == nil || failure.Code != envelope.ErrRealizerUnavailable {
				t.Errorf("got %+v", failure)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("a save was written: %v", err)
			}
			if list := scan(t, ScanFlags{}); !slices.ContainsFunc(list.Sources, func(s ScanSource) bool { return s.Source == "nix" && s.Status == "failed" }) {
				t.Errorf("the list says %+v", list.Sources)
			}
		})
	}
}

// The save does not say that it read a Nix that is not here. A new package of Homebrew is new all the same.
func TestAMacWithoutNixKnowsANewPackage(t *testing.T) {
	recordMac(t, noNix(), nil)
	path := saveOf(t)
	if _, sources, _ := savedRecord(t, path); !slices.Equal(sources, []string{"brew", "other"}) {
		t.Errorf("the save says that it read %q", sources)
	}
	newBrewDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.12"}, {Ref: "cask:player", DisplayName: "player"}, {Ref: "later", DisplayName: "later", Version: "1.0"}}}, nil
	}
	apps := scan(t, ScanFlags{Manifest: path}).Apps
	if at := slices.IndexFunc(apps, func(row ScanApp) bool { return row.Name == "later" }); at < 0 || apps[at].Change != "new" {
		t.Errorf("%+v", apps)
	}
}
