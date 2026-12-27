// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// lost lists what the answer says is missing: the sources that failed as "driver/source",
// and the modules.
func lost(answer *CaptureResult) (list []string) {
	for _, w := range answer.Warnings {
		switch w.Code {
		case "capture_source_unavailable":
			list = append(list, w.Driver+"/"+w.Source)
		case "winget_source_unavailable":
			list = append(list, "winget/")
		case "store_source_unavailable":
			list = append(list, "msstore/")
		case "settings_not_saved":
			list = append(list, w.ModuleID)
		}
		if w.Message == "" {
			list = append(list, "no message for "+w.Code)
		}
	}
	return list
}

func notInstalledHere(answer *CaptureResult) bool {
	return slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool { return w.Code == "optional_driver_unavailable" })
}

// A client reads only the warnings. A source that failed, whichever it is, leaves out apps.
func TestNoCaptureLooksCompleteWhenASourceFailed(t *testing.T) {
	broken := errors.New("exit status 1")
	check := func(t *testing.T, answer *CaptureResult, want ...string) {
		t.Helper()
		if got := lost(answer); !slices.Equal(got, want) {
			t.Errorf("the answer says that %q failed, want %q: %+v", got, want, answer.Warnings)
		}
	}
	t.Run("windows", func(t *testing.T) {
		for _, source := range []string{"", "winget", "msstore", "chocolatey"} {
			recordWindows(t, map[string]error{source: broken})
			_, answer := seenCapture(t, CaptureFlags{})
			if source == "" {
				check(t, answer)
				continue
			}
			check(t, answer, source+"/")
			if notInstalledHere(answer) {
				t.Errorf("a failing %s reads as not installed: %+v", source, answer.Warnings)
			}
		}
		recordWindows(t, map[string]error{"chocolatey": chocolatey.ErrChocolateyNotAvailable})
		_, answer := seenCapture(t, CaptureFlags{})
		if check(t, answer); !notInstalledHere(answer) {
			t.Errorf("nothing says that Chocolatey is not installed: %+v", answer.Warnings)
		}
		recordWindows(t, nil)
		readARPInventoryFn = func() []arp.Entry { return nil } // Windows always has entries
		_, answer = seenCapture(t, CaptureFlags{})
		check(t, answer, "uninstall_list/")
		recordWindows(t, map[string]error{"msstore": broken})
		_, answer = seenCapture(t, CaptureFlags{ExcludeStoreApps: true})
		check(t, answer) // nobody asked it
	})
	t.Run("darwin", func(t *testing.T) {
		for failure, want := range map[error][]string{nil: nil, broken: {"brew/"}, brew.ErrBrewNotAvailable: nil} {
			recordMac(t, &fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, failure)
			_, answer := seenCapture(t, CaptureFlags{})
			check(t, answer, want...)
		}
	})
	t.Run("linux", func(t *testing.T) {
		sources := slices.Sorted(maps.Keys(discoverySourceWords))
		for _, failed := range append(sources, discovery.HomeManagerSettingsSource, "") {
			if failed == (discovery.RealizerInventoryAdapter{}).ID() {
				continue // without its own profile Endstate saves nothing
			}
			recordLinux(t)
			answered := discoverLinuxFn
			discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
				result, err := answered(ctx, request, r)
				result.Sources = nil
				for _, id := range append(sources, discovery.HomeManagerSettingsSource) {
					status := discovery.SourceStatus{ID: id, State: discovery.SourceSucceeded}
					if id == failed {
						status.State = discovery.SourceFailed
					}
					if id == (discovery.SnapAdapter{}).ID() && id != failed {
						status.State = discovery.SourceNotAvailable
					}
					result.Sources = append(result.Sources, status)
				}
				return result, err
			}
			_, answer := linuxSeenCapture(t, CaptureFlags{})
			if failed == "" {
				check(t, answer)
			} else {
				check(t, answer, discoverySourceWords[failed]+"/"+failed)
			}
		}
	})
	t.Run("linux/what the engine itself could not read", func(t *testing.T) {
		recordLinux(t)
		answered, own := discoverLinuxFn, []string{"package_catalog_unavailable", "home_manager_registry_unavailable", "ordinary_discovery_failed"}
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := answered(ctx, request, r)
			for _, code := range append(own, "settings_linux_variant_missing") {
				result.Warnings = append(result.Warnings, discovery.Warning{Code: code, Message: "about " + code})
			}
			return result, err
		}
		_, answer := linuxSeenCapture(t, CaptureFlags{})
		var got []string
		for _, w := range answer.Warnings {
			if w.Message == "about "+w.Code { // the others are about this test's Home Manager
				got = append(got, w.Code)
			}
		}
		if !slices.Equal(got, own) {
			t.Errorf("the answer warns about %q, want %q", got, own)
		}
	})
	t.Run("linux/a list of Flatpak that fails after the first look", func(t *testing.T) {
		recordLinux(t)
		newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewEnumerator{err: broken}, nil }
		_, answer := linuxSeenCapture(t, CaptureFlags{})
		check(t, answer, "flatpak/")
	})
	t.Run("linux/no Nix", func(t *testing.T) {
		recordLinux(t)
		answered := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := answered(ctx, request, r)
			result.Resolved = nil // so the profile is read once more, which finds no Nix
			return result, err
		}
		newRealizerFn = func() (realizer.Realizer, error) {
			return &fakeRealizer{currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "spawn"}}, nil
		}
		_, answer := linuxSeenCapture(t, CaptureFlags{})
		check(t, answer)
	})
	t.Run("a validation run", func(t *testing.T) { // it expects its exact warnings
		original := currentValidationMode
		t.Cleanup(func() { currentValidationMode = original })
		reading := &installedReading{discovery: &discovery.Result{Sources: []discovery.SourceStatus{{ID: (discovery.SnapAdapter{}).ID(), State: discovery.SourceFailed}}}}
		for _, mode := range []*validationmode.Context{nil, {}} {
			currentValidationMode = mode
			got := withLosses(nil, reading, CaptureFlags{}, &captureConfigFinalization{})
			if (len(got) == 0) != (mode != nil) {
				t.Errorf("in validation mode %v the warnings are %+v", mode != nil, got)
			}
		}
	})
}

// Settings that are there and did not reach the save are named once for each module, by the
// module, and what Endstate leaves out on purpose is no loss.
func TestCaptureNamesTheModulesWithLostSettings(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		if all := everything(t, goos, capture); lost(all.Answer) != nil {
			t.Fatalf("nothing is lost, and the answer names %q", lost(all.Answer))
		}
		// Endstate does not follow a link.
		home := os.Getenv("HOME")
		for _, app := range []string{"example-editor", "example-folder"} {
			file := filepath.Join(home, "."+app, "settings.json")
			if err := os.Rename(file, file+".real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(file+".real", file); err != nil {
				t.Skipf("symbolic links are not available: %v", err)
			}
		}
		// The preferences of the third are damaged, which has a code of its own.
		folder := map[string]string{"windows": "AppData/Roaming/", "linux": ".config/", "darwin": "Library/Application Support/"}[goos]
		if err := os.WriteFile(filepath.Join(home, folder, "example-notes", "s.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		for exclude, want := range map[string]bool{"": true, "example-notes": false, "apps.example-notes": false} {
			saved, err := capture(CaptureFlags{Exclude: exclude})
			if err != nil {
				t.Fatalf("without %q: %+v", exclude, err)
			}
			if got := slices.ContainsFunc(saved.Answer.Warnings, func(w CommandWarning) bool { return w.ModuleID == "apps.example-notes" }); got != want {
				t.Errorf("without %q the answer warns about the damaged preferences: %v, want %v\n%+v", exclude, got, want, saved.Answer.Warnings)
			}
		}
		for exclude, want := range map[string][]string{
			"":                                   {"apps.example-editor", "apps.example-folder"},
			"example-editor":                     {"apps.example-folder"},
			"apps.example-folder,example-editor": nil,
		} {
			saved, err := capture(CaptureFlags{Exclude: exclude})
			if err != nil {
				t.Fatalf("without %q: %+v", exclude, err)
			}
			if got := lost(saved.Answer); !slices.Equal(got, want) {
				t.Errorf("without %q the answer says that %q lost settings, want %q\n%+v", exclude, got, want, saved.Answer.ConfigModules)
			}
		}
		for _, flags := range []CaptureFlags{{Portable: true}, {Sanitize: true}} {
			flags.Out = filepath.Join(t.TempDir(), map[bool]string{true: "plain.jsonc", false: "setup.endstate"}[flags.Sanitize])
			raw, err := RunCapture(flags)
			if err != nil {
				t.Fatalf("%+v: %+v", flags, err)
			}
			if got := lost(raw.(*CaptureResult)); got != nil {
				t.Errorf("a save without files says that %q lost settings", got)
			}
		}
	})
}

func TestOnlySettingsThatShouldBeInTheSaveAreLost(t *testing.T) {
	var rows []CaptureModuleResult
	want := map[string]bool{"apps.error": true, "apps.catalogue": true, "apps.part": true}
	rows = append(rows, CaptureModuleResult{ID: "apps.error", Status: "error", Reason: bundle.CaptureReasonNotSupported}, CaptureModuleResult{ID: "apps.saved", Status: "captured"})
	for reason, lost := range map[string]bool{
		bundle.CaptureReasonNotReadable: true, bundle.CaptureReasonRequiredFileMissing: true, bundle.CaptureReasonUnsafeLocation: true, bundle.CaptureReasonFailed: true,
		bundle.CaptureReasonTwoCopies: true, bundle.CaptureReasonBuildNotSupported: true,
		bundle.CaptureReasonNotFound: false, bundle.CaptureReasonVersionNotSupported: false, bundle.CaptureReasonNotSupported: false, bundle.CaptureReasonWithheld: false,
		bundle.CaptureReasonNoRestore: false, bundle.CaptureReasonAccountBound: false, bundle.CaptureReasonDuplicateSettings: false,
	} {
		for _, status := range []string{"captured", "skipped"} {
			id := "apps." + reason + "-" + status
			if rows = append(rows, CaptureModuleResult{ID: id, Status: status, Reason: reason}); lost {
				want[id] = true
			}
		}
	}
	got := lostSettings(rows, []bundle.CaptureBundleDiagnostic{
		{ModuleID: "apps.catalogue", Status: bundle.CaptureBundleStatusFailed},
		{ModuleID: "apps.saved", Status: bundle.CaptureBundleStatusFailed}, // another file has the ID too
		{ModuleID: "apps.part", CaptureID: "capture-1", Status: bundle.CaptureBundleStatusFailed},
		{ModuleID: "apps.absent", CaptureID: "capture-2", Status: bundle.CaptureBundleDiagnosticEmpty},
	})
	if !maps.Equal(got, want) {
		t.Errorf("lost: %v\nwant: %v", got, want)
	}
}

// Most computers have no settings of most modules. None of that may read as a loss.
func TestNoShippedModuleReadsAsLostWithoutItsSettings(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := modules.GetCatalog(repo)
	if err != nil || len(shipped) < 100 {
		t.Fatalf("%d modules: %v", len(shipped), err)
	}
	capture := exampleComputer(t, runtime.GOOS) // a path of another system reads as unsafe
	resolveRepoRootFn = func() string { return repo }
	saved, failure := capture(CaptureFlags{})
	if failure != nil {
		t.Fatalf("%+v", failure)
	}
	if got := lost(saved.Answer); got != nil {
		t.Errorf("without a settings file, the answer names %q", got)
	}
}

// The search for settings files on Linux can find a file that it may not take. It then has no
// row of its own, and only discovery.warnings told it.
func TestLinuxCaptureNamesTheModuleOfASettingsFileThatItCannotTake(t *testing.T) {
	const lostModule = "apps.example-editor"
	for exclude, want := range map[string][]string{"": {lostModule}, "example-notes": {lostModule}, "example-editor": nil, lostModule: nil} {
		capture := exampleComputer(t, "linux")
		answered := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := answered(ctx, request, r)
			result.UnreadSettings = []string{lostModule, lostModule}
			return result, err
		}
		saved, err := capture(CaptureFlags{Exclude: exclude})
		if err != nil {
			t.Fatalf("without %q: %+v", exclude, err)
		}
		if got := lost(saved.Answer); !slices.Equal(got, want) {
			t.Errorf("without %q the answer names %q, want %q", exclude, got, want)
		}
		for _, w := range saved.Answer.Warnings {
			if w.Code == "settings_not_saved" && !strings.Contains(w.Message, " example-editor ") {
				t.Errorf("the message does not name the app: %q", w.Message)
			}
		}
	}
}
