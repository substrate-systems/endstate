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

func packaged(rank int, name, ref string) aProgram {
	return aProgram{rank, manifest.App{DisplayName: name, Driver: "winget", Refs: map[string]string{"windows": ref}}}
}

const noOwner = 9

func lookalikes() (m *Module, programs []aProgram) {
	m = &Module{ID: "apps.tuner", DisplayName: "Example Tuner", makers: []string{"example"},
		Matches: MatchCriteria{Winget: []string{"Vendor.Tuner"}, UninstallDisplayName: []string{"^Example Tuner"}}}
	m.packages = PackagesOf(map[string]*Module{m.ID: m, "apps.other": {ID: "apps.other", Matches: MatchCriteria{Winget: []string{"Vendor.Other"}}}})
	return m, []aProgram{
		packaged(1, "Example Tuner", "Vendor.Tuner"),
		listed(2, "Example Tuner 4.6", "A", "Example Ltd."),
		listed(2, "Example Tuner 4.7 Beta 5 (x64)", "B", "Example"),
		packaged(2, "Example Tuner", "9NEXAMPLE"), // a package that no module names
		packaged(3, "Example Tuner Beta", "Vendor.Tuner.Beta"),
		listed(4, "Example Tuner Pro 4.8", "C", "Example"),
		listed(5, "Example Tuner Beta Tools 4.9", "D", "Example"),
		listed(6, "Example Tuner 5.2", "E", "Renamed"),
		listed(7, "Example Tuner 5.1", "F", "Somebody"),
		listed(noOwner, "Example Tuner", "Steam App 7", "Example"),
		packaged(noOwner, "Example Tuner", "Vendor.Other"),
		packaged(noOwner, "Example Tuner Pro", "9NPRO"),
	}
}

// Every set of programs has one owner, in the order of their keys and in the other one. Of its copies, an installed one
// comes first.
func TestTheOwnerOfTheSettingsDoesNotDependOnTheOrder(t *testing.T) {
	m, programs := lookalikes()
	for set := range 1 << len(programs) {
		rank := noOwner
		for i, p := range programs {
			if set&(1<<i) != 0 {
				rank = min(rank, p.rank)
			}
		}
		for _, gone := range []int{0, 1 << 1, 1 << 2} { // one of several copies is only in the save
			var rows []manifest.App
			var want []string // the copies of the owner
			for i, p := range programs {
				if set&(1<<i) == 0 {
					continue
				}
				p.app.Installed = gone != 1<<i
				if rows = append(rows, p.app); p.rank == rank && rank != noOwner {
					want = append(want, p.app.DisplayName+p.app.Refs["windows"])
				}
			}
			slices.Sort(want)
			var last string
			for order := range 2 {
				owner, found := m.OwnerAmong(rows)
				var got []string
				for i, app := range owner.Copies {
					if got = append(got, app.DisplayName+app.Refs["windows"]); i > 0 && app.Installed && !owner.Copies[i-1].Installed {
						t.Fatalf("programs %012b: %q is behind a copy that is gone", set, app.DisplayName)
					}
				}
				all := fmt.Sprint(got)
				if slices.Sort(got); found != (rank != noOwner) || !slices.Equal(got, want) || order > 0 && all != last {
					t.Fatalf("programs %012b, order %d: found %v with %s after %s, want %q", set, order, found, all, last, want)
				}
				if found && m.IsApp(owner.Copies[0]) != !slices.Contains([]int{4, 5}, rank) {
					t.Fatalf("programs %012b: %q is the app itself: %v", set, owner.Copies[0].DisplayName, m.IsApp(owner.Copies[0]))
				}
				if found && (m.Closeness(owner.Copies[0]) == 1) != slices.Contains([]int{3, 6, 7}, rank) { // a channel or another maker
					t.Fatalf("programs %012b: %q can be another program: %v", set, owner.Copies[0].DisplayName, m.Closeness(owner.Copies[0]) == 1)
				}
				last = all
				slices.Reverse(rows)
			}
		}
	}
}
