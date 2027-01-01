// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func driverOf(homebrew *fakebrew.Homebrew) *brew.BrewDriver {
	return &brew.BrewDriver{ExecCommand: homebrew.Command}
}

// viewerAndPlayer are two casks, and Homebrew cannot read the first one.
func viewerAndPlayer(viewer string) *fakebrew.Homebrew {
	return &fakebrew.Homebrew{Has: []fakebrew.Package{
		{Name: viewer, Version: "3.4", Cask: true, Title: "Viewer", Unreadable: true},
		{Name: "player", Version: "1.0", Cask: true, Title: "Player"},
	}}
}

// The token that Homebrew lists for a cask that it cannot read is no better name than the one in the save.
func TestAnUpdateKeepsTheNameOfACaskThatHomebrewCannotRead(t *testing.T) {
	withCaskNames(t)
	for _, full := range []string{"viewer", "example/tools/viewer"} {
		for _, title := range []string{"Viewer", "Picture Viewer"} {
			for name, harm := range map[string]func(*fakebrew.Package){
				"unreadable":                   func(cask *fakebrew.Package) { cask.Unreadable = true },
				"only its tap has no file":     func(cask *fakebrew.Package) { cask.Title = "" },
				"it says its token for a name": func(cask *fakebrew.Package) { cask.Title = "viewer" },
			} {
				for _, there := range []bool{false, true} {
					homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: full, Version: "3.4", Cask: true, Title: title}, {Name: "player", Version: "1.0", Cask: true, Title: "Player"}}}
					apps := map[string]string{}
					if there {
						apps["Viewer.app"] = "org.example.viewer 3.4"
					}
					macWithApps(t, driverOf(homebrew), apps)
					path, saved := seenCapture(t, CaptureFlags{})
					path = captureOutputPathForTest(path)
					wantName := func(when string, result *CaptureResult, want string) {
						t.Helper()
						for _, app := range result.AppsIncluded {
							if app.ID == full && app.Name != want {
								t.Errorf("%s %q, %s, with its app %v: the answer %s says %q", full, title, name, there, when, app.Name)
							}
						}
					}
					shown := saved.AppsIncluded[slices.IndexFunc(saved.AppsIncluded, func(app CaptureApp) bool { return app.ID == full })].Name
					before := savedApps(t, path)
					harm(&homebrew.Has[0])
					for range 2 {
						result := updateMac(t, path, CaptureFlags{})
						path = result.OutputPath
						wantName("of an update", result, shown)
						at := slices.IndexFunc(before, func(app manifest.App) bool { return app.ID == full })
						after := savedApps(t, path)
						now := slices.IndexFunc(after, func(app manifest.App) bool { return app.ID == full })
						if now < 0 || after[now].DisplayName != before[at].DisplayName || after[now].Refs["darwin"] != before[at].Refs["darwin"] {
							t.Errorf("%s %q, %s, with its app %v: the save had %+v and has %s", full, title, name, there, before[at], refsAndNames(after))
						}
					}
				}
			}
		}
	}
}

// One cask that Homebrew cannot read makes no other one look as if it is not there.
func TestACaskThatHomebrewCannotReadHidesNoOther(t *testing.T) {
	withCaskNames(t)
	for ref, want := range map[string]string{
		"cask:viewer":               "present present present pass not_checked",   // its version is not known
		"cask:example/tools/viewer": "missing to_install failed fail not_checked", // Homebrew does not name its tap
	} {
		homebrew := viewerAndPlayer("viewer")
		macWithApps(t, driverOf(homebrew), nil)
		placeOnHostOS(t, "darwin")
		path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "computerId": "`+computerID()+`", "readSources": ["brew"], "apps": [
			{"id": "player", "driver": "brew", "seenSource": "brew", "seenVersion": "1.0", "refs": {"darwin": "cask:player"}},
			{"id": "viewer", "driver": "brew", "seenSource": "brew", "seenVersion": "3.4", "refs": {"darwin": "`+ref+`"}}]}`)
		plan, failure := RunPlan(PlanFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		preview, failure := RunApply(ApplyFlags{Manifest: path, DryRun: true})
		if failure != nil {
			t.Fatal(failure)
		}
		apply, failure := RunApply(ApplyFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		verify, failure := RunVerify(VerifyFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		changes := map[string]string{}
		for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
			if row.Saved != nil {
				changes[strings.ToLower(row.Name)] += row.Change
			}
		}
		for at, id := range []string{"player", "viewer"} {
			got := plan.(*PlanResult).Actions[at].CurrentStatus + " " + preview.(*ApplyResult).Actions[at].Status + " " +
				apply.(*ApplyResult).Actions[at].Status + " " + verify.(*VerifyResult).Results[at].Status + " " + changes[id]
			expect := want
			if id == "player" {
				expect = "present present present pass same"
			}
			if got != expect {
				t.Errorf("%s with %s in the save: the commands say %s, want %s", id, ref, got, expect)
			}
		}
	}
}

// Without an answer of Homebrew nobody knows whether an app is there, so verify does not call it missing.
func TestAPackageManagerThatDoesNotAnswerMakesNoAppMissing(t *testing.T) {
	withCaskNames(t)
	for ref, down := range map[string]string{
		"cask:player":              "list --cask",
		"cask:example/tools/lamp":  "list --cask --full-name",
		"player":                   "list --formula --versions",
		"example/tools/lamp":       "list --formula --full-name",
		"cask:homebrew/cask/chair": "list --cask --full-name",
	} {
		full := strings.TrimPrefix(strings.TrimPrefix(ref, "cask:"), "homebrew/cask/")
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: full, Version: "1.0", Cask: isCaskRef(ref)}}, Down: []string{down}}
		macWithApps(t, driverOf(homebrew), nil)
		placeOnHostOS(t, "darwin")
		path := writeSave(t, `{"version": 1, "name": "x", "apps": [{"id": "one", "driver": "brew", "refs": {"darwin": "`+ref+`"}}]}`)
		answer, failure := RunVerify(VerifyFlags{Manifest: path})
		if failure != nil {
			t.Fatal(failure)
		}
		row := answer.(*VerifyResult).Results[0]
		if row.Status != "fail" || row.Reason != driver.ReasonInstallFailed || !strings.Contains(row.Message, "did not finish") {
			t.Errorf("%s while %q fails: %+v", ref, down, row)
		}
		if len(homebrew.Has) != 1 {
			t.Errorf("%s: Homebrew has %+v", ref, homebrew.Has)
		}
	}
}
