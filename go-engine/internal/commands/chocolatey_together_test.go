// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// groupingDriver notes what a run announces.
type groupingDriver struct {
	laneTestDriver
	announced [][]string
}

func (d *groupingDriver) Together(refs []string) { d.announced = append(d.announced, refs) }

func TestApply_AnnouncesWhatItInstallsWithOneQuestion(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	choco := &groupingDriver{laneTestDriver: laneTestDriver{name: "chocolatey", installed: map[string]bool{"example-there": true}}}
	path := writeLaneManifest(t, `
		{"id":"a","driver":"chocolatey","refs":{"windows":"example-a"}},
		{"id":"there","driver":"chocolatey","refs":{"windows":"example-there"}},
		{"id":"fixed","driver":"chocolatey","version":"1.2","refs":{"windows":"example-fixed"}},
		{"id":"b","driver":"chocolatey","refs":{"windows":"example-b"}}`)
	withChocolateyAvailable(t, func() {
		withNamedDriverLanes(t, map[string]driver.Driver{"winget": &laneTestDriver{name: "winget"}, "chocolatey": choco}, nil, func() {
			for _, dryRun := range []bool{true, false} {
				if _, eerr := RunApply(ApplyFlags{Manifest: path, DryRun: dryRun}); eerr != nil {
					t.Fatal(eerr)
				}
			}
		})
	})
	if len(choco.announced) != 1 || !slices.Equal(choco.announced[0], []string{"example-a", "example-b"}) {
		t.Errorf("announced %q", choco.announced)
	}
}

// groupingUninstaller notes what an undo announces.
type groupingUninstaller struct {
	namedFakeUninstaller
	announced []string
}

func (d *groupingUninstaller) Together(refs []string) { d.announced = append(d.announced, refs...) }

func TestRollback_AnnouncesWhatItRemovesWithOneQuestion(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seedDriverGeneration(t, "winget", "old", "Example.Old")
	seedDriverGeneration(t, "chocolatey", "apply", "example-a", "example-b")
	choco := &groupingUninstaller{namedFakeUninstaller: namedFakeUninstaller{name: "chocolatey"}}
	withRollbackDrivers(t, &namedFakeUninstaller{name: "winget"}, map[string]driver.Driver{"chocolatey": choco}, func() {
		raw, eerr := RunRollback(RollbackFlags{To: "1", Confirm: true})
		if eerr != nil {
			t.Fatal(eerr)
		}
		if text := raw.(*RollbackResult).Warning; !strings.HasSuffix(text, " Chocolatey itself stays on this computer.") {
			t.Errorf("the undo does not say what stays: %s", text)
		}
	})
	if !slices.Equal(choco.announced, []string{"example-a", "example-b"}) || !slices.Equal(choco.calls, choco.announced) {
		t.Errorf("announced %q, removed %q", choco.announced, choco.calls)
	}
}

// A save can have Chocolatey as an app of its own, and then the undo removes it.
func TestRollback_DoesNotSayThatARemovedChocolateyStays(t *testing.T) {
	groups := []rollbackDriverGroup{
		{backend: "chocolatey", packages: []provision.PackageRecord{{Ref: "example-a"}}},
		{backend: "winget", packages: []provision.PackageRecord{{Ref: "Chocolatey.Chocolatey"}}},
	}
	if text := driverRollbackWarning(groups, false); strings.Contains(text, "stays on this computer") {
		t.Errorf("the undo says that Chocolatey stays: %s", text)
	}
}

// A no to Windows is another reason than a package that others need.
func TestRollback_SaysThatWindowsGotNoYes(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seedDriverGeneration(t, "chocolatey", "old", "example-old")
	seedDriverGeneration(t, "chocolatey", "apply", "example-a", "example-b")
	refused := &driver.UninstallResult{Status: driver.StatusFailed, Refused: true}
	for _, results := range []map[string]*driver.UninstallResult{
		{"example-a": refused, "example-b": refused},
		{"example-a": refused},
	} {
		choco := &namedFakeUninstaller{name: "chocolatey", results: results}
		withRollbackDrivers(t, &namedFakeUninstaller{name: "winget"}, map[string]driver.Driver{"chocolatey": choco}, func() {
			raw, eerr := RunRollback(RollbackFlags{To: "1", Confirm: true})
			says := raw.(*RollbackResult).Warning
			if len(results) == 2 {
				if eerr == nil {
					t.Fatal("nothing was removed, and the undo succeeded")
				}
				says = eerr.Remediation
			}
			if !strings.Contains(says, "Windows asked for an administrator's permission and did not get it") {
				t.Errorf("the undo says %q", says)
			}
		})
	}
}
