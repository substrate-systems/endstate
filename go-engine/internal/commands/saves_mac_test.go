// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// A Mac has apps from Homebrew and apps in its folders. Both are in the kept save, and each change of them too.
func TestAMacKeepsItsSave(t *testing.T) {
	c := newSavesComputer(t, "darwin")
	withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
	homebrew := oneCask()
	folder := macWithApps(t, homebrew, map[string]string{"Notes.app": "org.example.notes 1.2", "Drawing.app": "org.example.drawing 5", "Player.app": "org.example.player 3.0"})
	c.keep(saveOf(t))
	on := true
	if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
		t.Fatal(err)
	}
	has := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, app := range c.newest().Apps {
			got = append(got, app.SeenSource+" "+app.DisplayName+" "+app.SeenVersion)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s the save has %q, want %q", when, got, want)
		}
	}
	refresh := func() SavesRefresh {
		t.Helper()
		answer, err := RunSaves(SavesFlags{Subcommand: "refresh", LocalOnly: true})
		if err != nil {
			t.Fatalf("refresh: %+v", err)
		}
		return *answer.(*SavesRefresh)
	}
	before := []string{"brew player 3.0", "other Drawing 5", "other Notes 1.2"}
	has("at first", before...)
	if result := refresh(); result.Status != refreshUnchanged || len(result.NotSaved) > 0 {
		t.Errorf("nothing changed, and the look says %+v", result)
	}

	homebrew.apps = append(homebrew.apps, driver.InstalledPackage{Ref: "tool", DisplayName: "tool", Version: "1"})
	homebrew.apps[0].Version = "3.1"
	putMacApp(t, folder, "Notes.app", "org.example.notes 1.3")
	putMacApp(t, folder, "Later.app", "org.example.later 1")
	if err := os.RemoveAll(filepath.Join(folder, "Drawing.app")); err != nil {
		t.Fatal(err)
	}
	result := refresh()
	has("after the changes", "brew player 3.1", "brew tool 1", "other Drawing 5", "other Later 1", "other Notes 1.3")
	if result.Status != refreshSaved || len(result.NotSaved) != 1 || result.NotSaved[0].Reason != "gone" || result.NotSaved[0].Name != "Drawing" {
		t.Errorf("the look says %+v", result)
	}

	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: c.list().Newest.ID}); err != nil {
		t.Fatalf("undo: %+v", err)
	}
	has("after the undo", before...)
	if result := refresh(); result.Status != refreshUnchanged {
		t.Errorf("a change that the person took back came again: %+v", result)
	}
	has("after another look", before...)
}
