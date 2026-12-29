// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// aProgram is a program that fits the module of lookalikes. Those with the same rank are copies of one program, and
// the lowest rank has the settings. A program without a rank never has them.
type aProgram struct {
	rank int
	app  manifest.App
}

func listed(rank int, name, key, publisher string) aProgram {
	return aProgram{rank, manifest.App{DisplayName: name, Refs: map[string]string{}, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: publisher}}}
}

const noOwner = 9

func lookalikes() (m *Module, programs []aProgram) {
	m = &Module{ID: "apps.tuner", DisplayName: "Example Tuner", makers: []string{"Example"},
		Matches: MatchCriteria{Winget: []string{"Vendor.Tuner"}, UninstallDisplayName: []string{"^Example Tuner"}}}
	return m, []aProgram{
		{1, manifest.App{DisplayName: "Example Tuner", Driver: "winget", Refs: map[string]string{"windows": "Vendor.Tuner"}}},
		listed(2, "Example Tuner 4.6", "A", "Example Ltd."),
		listed(2, "Example Tuner 4.7 Beta 5 (x64)", "B", "Example"),
		listed(3, "Example Tuner Pro 4.8", "C", "Example"),
		listed(4, "Example Tuner Beta Tools 4.9", "D", "Example"),
		listed(2, "Example Tuner 5.0", "E", ""),
		listed(6, "Example Tuner 5.1", "F", "Somebody"),
		listed(5, "Example Tuner 5.2", "A", "Renamed"),
		listed(noOwner, "Example Tuner", "Steam App 7", "Example"),
	}
}

// Every set of programs in a save meets every set on this computer, in the order of their keys and in the other one.
func TestTheOwnerOfTheSettingsDoesNotDependOnTheOrder(t *testing.T) {
	m, programs := lookalikes()
	const wholeName, noMaker, newMaker = 1 << 1, 1 << 5, 1 << 7 // newMaker has the key of wholeName
	sets := 1 << len(programs)
	check := func(t *testing.T, before, now int, held bool) {
		best := func(set int) int {
			rank := noOwner
			for i, p := range programs {
				if set&(1<<i) != 0 {
					rank = min(rank, p.rank)
				}
			}
			return rank
		}
		rank, inSave := best(before), held
		if !held || rank == noOwner { // the save has no program for its settings
			rank, inSave = best(before|now), false
		}
		var rows []manifest.App
		var want []string // the installed copies of the owner
		for i, p := range programs {
			p.app.InSave, p.app.Installed = before&(1<<i) != 0, now&(1<<i) != 0
			if p.app.InSave || p.app.Installed {
				rows = append(rows, p.app)
			}
			again := p.rank == 2 && rank > 4 || 1<<i == newMaker && rank == 2 && before&wholeName != 0
			if p.app.Installed && rank != noOwner && (p.rank == rank || inSave && again) {
				want = append(want, p.app.DisplayName)
			}
		}
		slices.Sort(want)
		var last string
		for order := range 2 {
			owner, found := m.OwnerAmong(rows, held)
			var got []string
			all := ""
			if found {
				for _, app := range owner.Here(rows) {
					got = append(got, app.DisplayName)
				}
				all = fmt.Sprint(got)
			}
			slices.Sort(got)
			if found != (rank != noOwner) || !slices.Equal(got, want) || order > 0 && all != last {
				t.Fatalf("save %09b, computer %09b, held %v, order %d: found %v with %s after %s, want %q", before, now, held, order, found, all, last, want)
			}
			last = all
			slices.Reverse(rows)
		}
	}
	twice := func(set int) bool { return set&wholeName != 0 && set&newMaker != 0 } // one key is there once
	for before := range sets {
		if before&noMaker != 0 || twice(before) {
			continue // a program without a maker has no row in a save
		}
		t.Run(fmt.Sprintf("%09b", before), func(t *testing.T) {
			t.Parallel()
			for now := range sets {
				if !twice(now) {
					check(t, before, now, true)
				}
			}
			check(t, 0, before, false)
			check(t, 0, before|noMaker, false)
		})
	}
}
