// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// A run installed a package. The person can have put another one of this name in its place since.
func TestARollbackRemovesOnlyThePackageThatTheRunInstalled(t *testing.T) {
	for _, prefix := range []string{"", "cask:"} {
		for name, test := range map[string]struct {
			gives, now string
			unread     bool
			forgets    bool // the record is of an engine that did not note the tap
			removed    bool
			says       string
		}{
			"Homebrew's own":                    {gives: "viewer", now: "viewer", removed: true},
			"Homebrew's own, then one of a tap": {gives: "viewer", now: "example/tools/viewer", says: "example/tools/viewer"},
			"Homebrew's own, now unreadable":    {gives: "viewer", now: "viewer", unread: true, says: "does not say which tap"},
			"one of a tap":                      {gives: "example/tools/viewer", now: "example/tools/viewer", removed: true},
			"one of a tap, then Homebrew's own": {gives: "example/tools/viewer", now: "viewer", says: "Homebrew's own tap"},
			"one of a tap in an older record":   {gives: "example/tools/viewer", now: "example/tools/viewer", forgets: true, says: "example/tools/viewer"},
			"Homebrew's own in an older record": {gives: "viewer", now: "viewer", forgets: true, removed: true},
			"nothing any more":                  {gives: "viewer", now: "", removed: true},
		} {
			for _, lanes := range []string{"realizer", "drivers"} {
				homebrew := &fakebrew.Homebrew{Gives: map[string]string{"viewer": test.gives}}
				has := func() string {
					names := ""
					for _, one := range homebrew.Has {
						names += one.Name
					}
					return names
				}
				macWithApps(t, driverOf(homebrew), nil)
				placeOnHostOS(t, "darwin")
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				ref := prefix + "viewer"
				path := writeSave(t, `{"version": 1, "name": "x", "apps": [{"id": "viewer", "driver": "brew", "refs": {"darwin": "`+ref+`"}}]}`)
				if _, failure := RunApply(ApplyFlags{Manifest: path}); failure != nil {
					t.Fatal(failure)
				}
				all, err := provision.List()
				if err != nil || len(all) != 1 || has() != test.gives {
					t.Fatalf("%s: the run has %d records, %v, and Homebrew has %q", name, len(all), err, has())
				}
				if test.forgets {
					all[0].Items[0].Tap = ""
					if err := provision.Write(all[0]); err != nil {
						t.Fatal(err)
					}
				}
				if homebrew.Has = nil; test.now != "" {
					homebrew.Has = []fakebrew.Package{{Name: test.now, Version: "3.4", Cask: prefix != "", Unreadable: test.unread}}
				}

				var raw any
				var failure *envelope.Error
				if lanes == "drivers" {
					origin := rollbackDriverFn
					rollbackDriverFn = func(string) (driver.Driver, error) { return driverOf(homebrew), nil }
					raw, failure = runDriverRollback(RollbackFlags{Confirm: true, reverting: all[0].RunID}, nil, nil)
					rollbackDriverFn = origin
				} else {
					raw, failure = RunRollback(RollbackFlags{Confirm: true})
				}
				if failure != nil {
					t.Fatalf("%s%s by %s: %+v", prefix, name, lanes, failure)
				}
				result := raw.(*RollbackResult)
				if (has() == "") != test.removed || slices.Equal(result.RemovedRefs, []string{ref}) != test.removed || len(result.FailedRefs) > 0 {
					t.Errorf("%s%s by %s: Homebrew has %q, and the answer is %+v", prefix, name, lanes, has(), result)
				}
				switch left := result.Warnings; {
				case test.removed && len(left) > 0:
					t.Errorf("%s%s by %s: %+v", prefix, name, lanes, left)
				case !test.removed && (len(left) != 1 || left[0].Code != "package_left" || left[0].Driver != "brew" || left[0].Ref != ref || !strings.Contains(left[0].Message, test.says)):
					t.Errorf("%s%s by %s: %+v, want %q", prefix, name, lanes, left, test.says)
				}
				if again := (&RollbackFlags{}); again.selectRollback() == nil {
					t.Errorf("%s%s by %s: the run is still open", prefix, name, lanes)
				}
			}
		}
	}
}

// Without an answer of Homebrew nobody knows whose package it is. The run stays open, so that a later rollback removes it.
func TestARollbackWaitsForAnAnswerOfHomebrew(t *testing.T) {
	for prefix, questions := range map[string][]string{
		"":      {"list --formula --versions", "list --formula --full-name"},
		"cask:": {"list --cask", "list --cask --full-name"},
	} {
		for _, down := range questions {
			homebrew := &fakebrew.Homebrew{}
			macWithApps(t, driverOf(homebrew), nil)
			placeOnHostOS(t, "darwin")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			ref := prefix + "viewer"
			path := writeSave(t, `{"version": 1, "name": "x", "apps": [{"id": "viewer", "driver": "brew", "refs": {"darwin": "`+ref+`"}}]}`)
			if _, failure := RunApply(ApplyFlags{Manifest: path}); failure != nil {
				t.Fatal(failure)
			}
			homebrew.Down = []string{down}
			raw, failure := RunRollback(RollbackFlags{Confirm: true})
			if result, _ := raw.(*RollbackResult); failure == nil && (result == nil || !slices.Equal(result.FailedRefs, []string{ref}) || len(result.Warnings) > 0) || len(homebrew.Has) != 1 {
				t.Errorf("%s while %q fails: %+v, %+v, and Homebrew has %+v", ref, down, raw, failure, homebrew.Has)
			}
			homebrew.Down = nil
			raw, failure = RunRollback(RollbackFlags{Confirm: true})
			if failure != nil || !slices.Equal(raw.(*RollbackResult).RemovedRefs, []string{ref}) || len(homebrew.Has) != 0 {
				t.Errorf("%s once Homebrew answers: %+v, %+v, and it has %+v", ref, raw, failure, homebrew.Has)
			}
		}
	}
}
