// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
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
