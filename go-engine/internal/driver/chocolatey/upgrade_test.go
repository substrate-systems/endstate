// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// NEVER COMPARED WITH A REAL RUN: the folders follow the source of Chocolatey 2.x
// (ChocolateyPackagePathResolver.cs, ChocolateyPackageInformationService.cs).

// writePackage puts one package into the folder of Chocolatey, with version instead of an older one.
func writePackage(t *testing.T, folder, id, version string) {
	t.Helper()
	lib := filepath.Join(folder, "lib", id)
	write(t, filepath.Join(lib, id+".nupkg"), "archive")
	write(t, filepath.Join(lib, id+".nuspec"), "\ufeff"+`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2015/06/nuspec.xsd">
  <metadata>
    <id>`+id+`</id>
    <version>`+version+`</version>
    <title>Example Tool (Install)</title>
    <dependencies><dependency id="example-core" version="[9.9]" /></dependencies>
  </metadata>
</package>`)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeRights is the permission window. during is what happens while the program runs.
type fakeRights struct {
	administrator bool
	code          int
	err           error
	during        func()
	calls         [][]string
}

func (f *fakeRights) have() bool { return f.administrator }

func (f *fakeRights) run(watch driver.UpdateWatch, program string, args []string) (int, error) {
	if f.err == nil {
		watch.Start(4711)
		defer watch.End()
	}
	f.calls = append(f.calls, append([]string{program}, args...))
	if f.during != nil {
		f.during()
	}
	return f.code, f.err
}

var toolUpdate = driver.UpdateRequest{Ref: "example-tool", Version: "1.5.0", Installed: []string{"1.4.0"}}

const upgradeCall = "upgrade example-tool --version 1.5.0 --skip-if-not-installed --yes --no-progress --limit-output"

func TestUpdate_AsksOnceAndReadsTheRecords(t *testing.T) {
	const same = "1.4.0"
	for name, tc := range map[string]struct {
		code int
		err  error
		now  string // the version afterwards, "" for a package that is gone
		want driver.UpdateResult
		fail bool
	}{
		"updated":              {0, nil, "1.5.0", driver.UpdateResult{Status: "updated", Version: "1.5.0"}, false},
		"written another way":  {0, nil, "1.5.0.0", driver.UpdateResult{Status: "updated", Version: "1.5.0.0"}, false},
		"restart":              {3010, nil, "1.5.0", driver.UpdateResult{Status: "updated", Version: "1.5.0", RebootRequired: true}, false},
		"restart started":      {1641, nil, "1.5.0", driver.UpdateResult{Status: "updated", Version: "1.5.0", RebootRequired: true}, false},
		"restart to go on":     {1604, nil, "1.5.0", driver.UpdateResult{Status: "updated", Version: "1.5.0", RebootRequired: true}, false},
		"only claims success":  {0, nil, same, driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: same}, true},
		"only another text":    {0, nil, "1.4", driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: "1.4"}, true},
		"restart, no new one":  {3010, nil, same, driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: same}, true},
		"nothing to do":        {2, nil, same, driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: same}, true},
		"gone":                 {0, nil, "", driver.UpdateResult{Status: "skipped", Reason: "not_installed"}, false},
		"the person says no":   {0, errRefused, same, driver.UpdateResult{Status: "skipped", Reason: "cancelled_by_user", Version: same}, false},
		"no in the installer":  {1602, nil, same, driver.UpdateResult{Status: "skipped", Reason: "installer_closed", Version: same}, false},
		"no to the installer":  {1223, nil, same, driver.UpdateResult{Status: "skipped", Reason: "installer_closed", Version: same}, false},
		"a rule":               {0, errBlocked, same, driver.UpdateResult{Status: "failed", Reason: "blocked_by_policy", Version: same}, true},
		"does not start":       {0, errors.New("no"), same, driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: same}, true},
		"restart before it":    {350, nil, same, driver.UpdateResult{Status: "failed", Reason: "reboot_required", Version: same}, true},
		"another installation": {1618, nil, same, driver.UpdateResult{Status: "failed", Reason: "installer_busy", Version: same}, true},
		"failed":               {1, nil, same, driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: same}, true},
		"failed at the end":    {-1, nil, "1.5.0", driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "1.5.0"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			writePackage(t, folder, "example-tool", same)
			rights := &fakeRights{code: tc.code, err: tc.err, during: func() {
				if tc.now == "" {
					_ = os.RemoveAll(filepath.Join(folder, "lib", "example-tool"))
				} else {
					writePackage(t, folder, "example-tool", tc.now)
				}
			}}
			d := &ChocolateyDriver{Executable: `C:\choco\bin\choco.exe`, Folder: folder, rights: rights, ExecCommand: scriptedCommand(nil, nil)}
			got, err := d.Update(context.Background(), toolUpdate)
			if got != tc.want || (err != nil) != tc.fail {
				t.Errorf("Update = %+v, %v; want %+v", got, err, tc.want)
			}
			want := [][]string{append([]string{`C:\choco\bin\choco.exe`}, strings.Fields(upgradeCall)...)}
			if !reflect.DeepEqual(rights.calls, want) {
				t.Errorf("calls = %q, want one request with %q", rights.calls, want)
			}
		})
	}
}

// Nobody can name the process before the answer to the permission window, so the caller hears of the window first.
func TestUpdate_SaysWhenItAsksAndWhenTheProgramRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		rights fakeRights
		want   string
	}{
		"yes":        {fakeRights{}, "asks, started, ended"},
		"no":         {fakeRights{err: errRefused}, "asks"},
		"has rights": {fakeRights{administrator: true}, "started, ended"},
	} {
		folder := t.TempDir()
		writePackage(t, folder, "example-tool", "1.4.0")
		var said []string
		say := func(word string) func() { return func() { said = append(said, word) } }
		request := toolUpdate
		request.Watch = driver.UpdateWatch{Asking: say("asks"), Started: func(int) { say("started")() }, Ended: say("ended")}
		d := &ChocolateyDriver{Folder: folder, rights: &tc.rights, ExecCommand: scriptedCommand(map[string]scriptedResponse{upgradeCall: {}}, nil)}
		_, _ = d.Update(context.Background(), request)
		if got := strings.Join(said, ", "); got != tc.want {
			t.Errorf("%s: the driver says %q, want %q", name, got, tc.want)
		}
	}
}

func TestUpdate_AlreadyThere(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "example-tool", "1.5")
	d := &ChocolateyDriver{Folder: folder, rights: &fakeRights{code: 2}}
	got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: "example-tool", Version: "1.5.0", Installed: []string{"1.5"}})
	if want := (driver.UpdateResult{Status: "present", Reason: "already_current", Version: "1.5"}); got != want || err != nil {
		t.Errorf("Update = %+v, %v; want %+v", got, err, want)
	}
}

func TestUpdate_AsksNobodyWithTheRights(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "example-tool", "1.5.0")
	var calls [][]string
	rights := &fakeRights{administrator: true}
	d := &ChocolateyDriver{Folder: folder, rights: rights, ExecCommand: scriptedCommand(map[string]scriptedResponse{upgradeCall: {stdout: "text"}}, &calls)}
	got, err := d.Update(context.Background(), toolUpdate)
	if want := (driver.UpdateResult{Status: "updated", Version: "1.5.0"}); got != want || err != nil {
		t.Errorf("Update = %+v, %v; want %+v", got, err, want)
	}
	if len(rights.calls) != 0 || len(calls) != 1 {
		t.Errorf("asked %q and ran %q", rights.calls, calls)
	}
}

// Nothing of these may open a window.
func TestUpdate_StartsNothing(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "example-tool", "1.4.0")
	write(t, filepath.Join(folder, ".chocolatey", "example-tool.1.4.0", ".pin"), "")
	noVersion := toolUpdate
	noVersion.Version = ""
	for name, tc := range map[string]struct {
		driver  ChocolateyDriver
		request driver.UpdateRequest
		want    driver.UpdateResult
	}{
		"pinned":      {ChocolateyDriver{Folder: folder}, toolUpdate, driver.UpdateResult{Status: "skipped", Reason: "held_by_package_manager", Version: "1.4.0"}},
		"no version":  {ChocolateyDriver{Folder: folder}, noVersion, driver.UpdateResult{Status: "skipped", Reason: "new_version_unknown", Version: "1.4.0"}},
		"no program":  {ChocolateyDriver{resolveErr: ErrChocolateyNotAvailable}, toolUpdate, driver.UpdateResult{Status: "failed", Reason: "not_available", Version: "1.4.0"}},
		"not running": {ChocolateyDriver{resolveErr: ErrChocolateyNotAvailable, Folder: folder}, toolUpdate, driver.UpdateResult{Status: "failed", Reason: "not_available", Version: "1.4.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			rights := &fakeRights{}
			tc.driver.rights = rights
			got, err := tc.driver.Update(context.Background(), tc.request)
			if got != tc.want || (err != nil) != (tc.want.Status == "failed") {
				t.Errorf("Update = %+v, %v; want %+v", got, err, tc.want)
			}
			if len(rights.calls) != 0 {
				t.Errorf("started %q", rights.calls)
			}
		})
	}
}

// Records that cannot be read after a success do not count as one.
func TestUpdate_TheVersionAfterwardsCannotBeRead(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "example-tool", "1.4.0")
	d := &ChocolateyDriver{Folder: folder, rights: &fakeRights{during: func() {
		write(t, filepath.Join(folder, "lib", "example-tool", "example-tool.nuspec"), "<package")
	}}}
	got, err := d.Update(context.Background(), toolUpdate)
	if want := (driver.UpdateResult{Status: "failed", Reason: "update_failed"}); got != want || err == nil {
		t.Errorf("Update = %+v, %v; want %+v", got, err, want)
	}
}

func TestStates_ReadTheFolderAndStartNothing(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "Example-Tool", "1.4.0.1-beta")
	writePackage(t, folder, "example-broken", "1")
	write(t, filepath.Join(folder, "lib", "example-broken", "example-broken.nuspec"), "<package/>")
	write(t, filepath.Join(folder, "lib", "example-rest", "tools", "left.exe"), "") // no archive
	write(t, filepath.Join(folder, "lib", "a-file"), "")
	var calls [][]string
	d := &ChocolateyDriver{Folder: folder, ExecCommand: scriptedCommand(nil, &calls)}
	got, err := d.States(context.Background())
	want := map[string]driver.AppState{
		"example-tool":   {Name: "Example Tool (Install)", Versions: []string{"1.4.0.1-beta"}},
		"example-broken": {Versions: []string{""}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("States = %+v, %v\nwant   %+v", got, err, want)
	}
	write(t, filepath.Join(folder, ".chocolatey", "Example-Tool.1.4.0.1-beta", ".registry"), snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example_is1"}))
	packages, err := d.Recorded()
	wantPackages := []driver.InstalledPackage{
		{Ref: "Example-Tool", DisplayName: "Example-Tool", Version: "1.4.0.1-beta", InventoryLocalIdentifiers: []string{arp.LocalIdentifier(false, false, "Example_is1")}, InventoryRelationshipKnown: true},
		{Ref: "example-broken", DisplayName: "example-broken"},
	}
	if err != nil || !reflect.DeepEqual(packages, wantPackages) {
		t.Errorf("Recorded = %+v, %v\nwant   %+v", packages, err, wantPackages)
	}
	for ref, want := range map[string][]string{"EXAMPLE-tool": {"1.4.0.1-beta"}, "example-rest": nil, "other": nil} {
		if got, err := d.Installed(context.Background(), ref); err != nil || !slices.Equal(got, want) {
			t.Errorf("Installed(%s) = %q, %v; want %q", ref, got, err, want)
		}
	}
	if _, err := d.Installed(context.Background(), "example-broken"); err == nil {
		t.Error("a description without a version reads as one")
	}
	for _, d := range []*ChocolateyDriver{{}, {Folder: t.TempDir()}} {
		if _, err := d.States(context.Background()); err == nil {
			t.Error("a computer without Chocolatey has an empty list")
		}
		if _, err := d.Recorded(); err == nil {
			t.Error("a computer without Chocolatey has no packages")
		}
		if _, err := d.Installed(context.Background(), "example-tool"); err == nil {
			t.Error("a package of a computer without Chocolatey reads as gone")
		}
	}
	if len(calls) != 0 {
		t.Errorf("started %q", calls)
	}
}

func TestSameVersion(t *testing.T) {
	for _, pair := range [][2]string{{"1.4", "1.4.0"}, {"1.4.0.0", "1.4"}, {"1.04", "1.4"}, {"1.4-Beta", "1.4.0-beta"}} {
		if !SameVersion(pair[0], pair[1]) {
			t.Errorf("%q", pair)
		}
	}
	if SameVersion("1.4", "1.4.1") || SameVersion("1.4", "1.4-beta") {
		t.Error("two versions are one")
	}
}

// Chocolatey would update every package for "all", and each part of a name with ";" as one of its own.
func TestUpdate_ANameThatStandsForMorePackages(t *testing.T) {
	for _, ref := range []string{"all", "ALL", "example-tool;all", "example-tool;other", ";"} {
		c := &ChocolateyDriver{
			ExecCommand: func(name string, args ...string) *exec.Cmd {
				t.Errorf("%s: %s %q was started", ref, name, args)
				return exec.Command("endstate-test-no-such-program")
			},
		}
		result, err := c.Update(context.Background(), driver.UpdateRequest{Ref: ref, Version: "1.5", Installed: []string{"1.4"}, Watch: driver.UpdateWatch{
			Asking: func() { t.Errorf("%s: a window opened", ref) },
		}})
		if err == nil || result.Status != driver.StatusFailed {
			t.Errorf("%s: %+v, %v", ref, result, err)
		}
	}
	if !OnePackage("example-tool") || !OnePackage("all-in-one") {
		t.Error("a name of one package is refused")
	}
}
