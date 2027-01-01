// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

func aMac(t *testing.T) *fakebrew.Homebrew {
	t.Helper()
	homebrew := &fakebrew.Homebrew{Programs: []string{}, Has: []fakebrew.Package{
		{Name: "tool", Version: "1.0", Newer: "1.1"},
		{Name: "notes", Version: "2.5", Newer: "2.6", Cask: true, Title: "Example Notes", App: "Notes.app"},
		{Name: "calls", Version: "5", Cask: true, Title: "Example Calls", Installer: "org.example.calls"},
		{Name: "example/tap/font", Version: "1", Cask: true, Title: "Font"},
		{Name: "maps", Version: "4.0", Newer: "4.1", Cask: true, Title: "Example Maps", App: "Maps-4.1.app", OldApp: "Maps-4.0.app"},
		{Name: "odd", Version: "1", Newer: "2", Cask: true, Title: "Example Odd", App: "Odd.app", Strange: []map[string]any{{"uninstall_preflight": nil}}},
		{Name: "noteless", Version: "1", Newer: "2", Cask: true, Title: "Example Noteless", App: "Noteless.app"},
	}}
	if err := homebrew.MakeCaskroom(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(homebrew.Caskroom, "noteless", ".metadata", "INSTALL_RECEIPT.json")); err != nil {
		t.Fatal(err)
	}
	return homebrew
}

// Homebrew's list has the newest definition of a cask, and its app can have the version in its name.
func TestTheInstalledAppHasAnotherName(t *testing.T) {
	homebrew := aMac(t)
	homebrew.Open = []string{"/Applications/Maps-4.0.app"}
	mac := &brew.BrewDriver{ExecCommand: homebrew.Command}
	if states, err := mac.States(context.Background()); err != nil || !states["cask:maps"].Open || states["cask:notes"].Open {
		t.Errorf("%+v, %v", states["cask:maps"], err)
	}
	homebrew.Open = nil
	homebrew.Fetched = func() { homebrew.Open = []string{"/Applications/Maps-4.0.app"} }
	got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "cask:maps", Version: "4.1", Installed: []string{"4.0"}})
	if err != nil || got != (driver.UpdateResult{Status: "skipped", Reason: "app_open", Version: "4.0"}) {
		t.Errorf("%+v, %v", got, err)
	}
}

// Homebrew keeps the older versions of a formula when the person wants that, and names them in the order of their folders.
func TestAFormulaWithAnOlderVersionBesideIt(t *testing.T) {
	for _, versions := range [][3]string{{"1.9", "1.10", "1.11"}, {"3.5", "3.5a", "3.5b"}, {"2.0", "2.0_1", "2.1"}} {
		older, now, newer := versions[0], versions[1], versions[2]
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "example-tool", Older: older, Version: now, Newer: newer}}}
		mac := &brew.BrewDriver{ExecCommand: homebrew.Command}
		if states, err := mac.States(context.Background()); err != nil || !slices.Equal(states["example-tool"].Versions, []string{now}) {
			t.Errorf("%+v, %v", states, err)
		}
		got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "example-tool", Version: newer, Installed: []string{now}})
		if err != nil || got != (driver.UpdateResult{Status: "updated", Version: newer}) {
			t.Errorf("%+v, %v", got, err)
		}
	}
}

// The plan can miss an answer, so the driver asks again who gives the password, before the download and after it.
func TestAnUpdateThatNobodyCanAllow(t *testing.T) {
	t.Setenv("SUDO_ASKPASS", "")
	for name, needs := range map[string]func(*fakebrew.Homebrew){
		"before the download": func(homebrew *fakebrew.Homebrew) { homebrew.Has[1].Installer = "org.example.notes" },
		"after the download": func(homebrew *fakebrew.Homebrew) {
			homebrew.Fetched = func() { homebrew.Has[1].Installer = "org.example.notes" }
		},
	} {
		homebrew := aMac(t)
		needs(homebrew)
		got, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).Update(context.Background(), driver.UpdateRequest{Ref: "cask:notes", Version: "2.6", Installed: []string{"2.5"}})
		if calls := homebrew.Calls(); err == nil || got != (driver.UpdateResult{Status: "failed", Reason: "needs_administrator", Version: "2.5"}) || slices.Contains(calls, "upgrade --cask notes") {
			t.Errorf("%s: %+v, %v after %q", name, got, err, calls)
		}
	}
}

// Nothing starts when nobody can say what Homebrew does.
func TestAnUpdateWithAStepThatNobodyKnows(t *testing.T) {
	for _, name := range []string{"odd", "noteless"} {
		homebrew := aMac(t)
		mac := &brew.BrewDriver{ExecCommand: homebrew.Command}
		states, err := mac.States(context.Background())
		if err != nil || !states["cask:"+name].ByHand || states["cask:notes"].ByHand || states["cask:example/tap/font"].ByHand {
			t.Errorf("%s: %+v, %v", name, states, err)
		}
		got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "cask:" + name, Version: "2", Installed: []string{"1"}})
		if calls := homebrew.Calls(); err == nil || got != (driver.UpdateResult{Status: "failed", Reason: "update_by_hand", Version: "1"}) || slices.Contains(calls, "fetch --cask "+name) {
			t.Errorf("%s: %+v, %v after %q", name, got, err, calls)
		}
	}
	// The definition that Homebrew kept counts too, when it has no receipt.
	homebrew := aMac(t)
	kept := filepath.Join(homebrew.Caskroom, "noteless", ".metadata", "1", "20260101", "Casks")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "noteless.json"), []byte(`{"artifacts": [{"app": ["Noteless.app"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if states, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).States(context.Background()); err != nil || states["cask:noteless"].ByHand {
		t.Errorf("%+v, %v", states["cask:noteless"], err)
	}
}

func TestStates(t *testing.T) {
	t.Setenv("SUDO_ASKPASS", "")
	homebrew := aMac(t)
	homebrew.Programs = []string{"/sbin/launchd", "java", "-zsh"}
	homebrew.Open = []string{"/Applications/Notes.app", "/Applications/Other.app"} // also when a launcher became "java"
	states, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).States(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]driver.AppState{
		"tool":                  {OpenKnown: true},
		"cask:notes":            {Name: "Example Notes", Open: true, OpenKnown: true},
		"cask:calls":            {Name: "Example Calls", NeedsPermission: true, NoPermission: true}, // nobody knows which app its installer brings
		"cask:example/tap/font": {Name: "Font", OpenKnown: true},
	} {
		got := states[ref]
		if len(got.Versions) != 1 || got.Name != want.Name || got.Open != want.Open || got.OpenKnown != want.OpenKnown || got.NeedsPermission != want.NeedsPermission || got.NoPermission != want.NoPermission {
			t.Errorf("%s: %+v, want %+v", ref, got, want)
		}
	}
}

func TestWhoCanAllowAnInstaller(t *testing.T) {
	for _, test := range []struct {
		own        string
		noPassword bool
		want       bool
	}{{"", false, false}, {"/own/program", false, true}, {"", true, true}} {
		t.Setenv("SUDO_ASKPASS", test.own)
		homebrew := aMac(t)
		homebrew.NoPassword = test.noPassword
		states, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).States(context.Background())
		if state := states["cask:calls"]; err != nil || state.NoPermission == test.want {
			t.Errorf("%+v: %+v, %v", test, state, err)
		}
	}
}

// macOS keeps parts of a closed app running, and has some of them in its list. They must not hold back its update for
// ever.
func TestAPartOfAClosedAppIsNotTheApp(t *testing.T) {
	homebrew := aMac(t)
	homebrew.Programs = []string{
		"/Applications/Notes.app/Contents/PlugIns/Widget.appex/Contents/MacOS/Widget",
		"/Applications/Notes.app/Contents/Library/LoginItems/Start.app/Contents/MacOS/Start",
	}
	homebrew.Open = []string{
		"/Applications/Notes.app/Contents/Library/LoginItems/Start.app",
		"/Applications/Notes.app/Contents/PlugIns/Widget.appex",
		"/Applications/Notes.app/Contents/Frameworks/Look.framework/Versions/A/XPCServices/Look.xpc",
	}
	states, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).States(context.Background())
	if state := states["cask:notes"]; err != nil || state.Open || !state.OpenKnown {
		t.Errorf("%+v, %v", state, err)
	}
}

// macOS does not count every program among its open apps. What runs of an app then says whether the app can be open.
func TestAProgramOfAnApp(t *testing.T) {
	for program, want := range map[string]driver.AppState{
		"/Applications/Notes.app/Contents/MacOS/Notes":                                          {Open: true, OpenKnown: true},
		"/Applications/Notes.app/Contents/Resources/bin/notes":                                  {},
		"/Applications/Notes.app/Contents/PlugIns/runtime/bin/java":                             {},
		"/Applications/Notes.app/Contents/MacOS/engine/notes":                                   {},
		"/Applications/Notes.app/Contents/Frameworks/Engine.app/Contents/MacOS/Engine":          {},
		"/Applications/Notes.app/Contents/Resources/Helper.app/Contents/MacOS/Helper":           {},
		"/Applications/Notes.app/Contents/XPCServices/Look.xpc/Contents/MacOS/Look":             {OpenKnown: true},
		"/Applications/Notes.app/Contents/Library/LaunchServices/org.example.notes.installer":   {OpenKnown: true},
		"/Applications/Not installed by Homebrew.app/Contents/Resources/bin/notes -with /a.app": {OpenKnown: true},
	} {
		homebrew := aMac(t)
		homebrew.Programs = []string{program}
		states, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).States(context.Background())
		if state := states["cask:notes"]; err != nil || state.Open != want.Open || state.OpenKnown != want.OpenKnown {
			t.Errorf("%s: %+v, %v", program, state, err)
		}
	}
}

func TestStatesWithoutTheProgramsThatRun(t *testing.T) {
	for name, blind := range map[string]func(*fakebrew.Homebrew){
		"ps":    func(homebrew *fakebrew.Homebrew) { homebrew.Programs = nil },
		"macOS": func(homebrew *fakebrew.Homebrew) { homebrew.Blind = true },
	} {
		homebrew := aMac(t)
		blind(homebrew)
		mac := &brew.BrewDriver{ExecCommand: homebrew.Command}
		states, err := mac.States(context.Background())
		if state := states["cask:notes"]; err != nil || state.OpenKnown || len(state.Versions) != 1 {
			t.Errorf("%s: nobody knows whether it is open, and the state is %+v, %v", name, state, err)
		}
		got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "cask:notes", Version: "2.6"})
		if calls := homebrew.Calls(); err == nil || got.Status != "failed" || slices.Contains(calls, "fetch --cask notes") {
			t.Errorf("%s: %+v, %v after %q", name, got, err, calls)
		}
	}
}

func TestUpdate(t *testing.T) {
	for name, tc := range map[string]struct {
		ref, version string
		change       func(*fakebrew.Homebrew)
		want         driver.UpdateResult
		runs         string
	}{
		"a formula": {"tool", "1.1", nil, driver.UpdateResult{Status: "updated", Version: "1.1"}, "upgrade --formula tool"},
		"a cask":    {"cask:notes", "2.6", nil, driver.UpdateResult{Status: "updated", Version: "2.6"}, "upgrade --cask notes"},
		"another version than the person saw": {"cask:notes", "2.5.9", nil,
			driver.UpdateResult{Status: "failed", Reason: "not_offered", Version: "2.5"}, ""},
		"it has no update any more": {"cask:calls", "6", nil, driver.UpdateResult{Status: "failed", Reason: "not_offered", Version: "2.5"}, ""},
		"Homebrew does nothing": {"cask:notes", "2.6", func(h *fakebrew.Homebrew) { h.Idle = true },
			driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: "2.5", Begun: true}, "upgrade --cask notes"},
		"Homebrew fails": {"cask:notes", "2.6", func(h *fakebrew.Homebrew) { h.Down = []string{"upgrade --cask notes"} },
			driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.5", Begun: true}, "upgrade --cask notes"},
		"no Homebrew": {"cask:notes", "2.6", func(h *fakebrew.Homebrew) { h.Off = true },
			driver.UpdateResult{Status: "failed", Reason: "not_available", Version: "2.5"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			homebrew := aMac(t)
			if tc.change != nil {
				tc.change(homebrew)
			}
			mac := &brew.BrewDriver{ExecCommand: homebrew.Command}
			got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: tc.ref, Version: tc.version, Installed: []string{"2.5"}})
			if got != tc.want || (err == nil) != (got.Status == "updated") {
				t.Errorf("%+v, %v; want %+v", got, err, tc.want)
			}
			runs := slices.DeleteFunc(homebrew.Calls(), func(call string) bool { return !strings.HasPrefix(call, "upgrade") })
			if strings.Join(runs, "; ") != tc.runs {
				t.Errorf("it ran %q, want %q", runs, tc.runs)
			}
		})
	}
}

// Homebrew would end an app that the person opened meanwhile, with its unsaved work, and would fetch another list.
func TestAnUpdateEndsNoApp(t *testing.T) {
	homebrew := aMac(t)
	var upgrade *exec.Cmd
	mac := &brew.BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		cmd := homebrew.Command(name, args...)
		if args[0] == "upgrade" {
			upgrade = cmd
		}
		return cmd
	}}
	if _, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "cask:notes", Version: "2.6"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HOMEBREW_NO_UPGRADE_QUIT_CASKS=1", "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ASK=1"} {
		if !slices.Contains(upgrade.Env, want) {
			t.Errorf("the update runs without %s", want)
		}
	}
}

// The download takes the longest, and the person goes on working.
func TestAnAppThatOpensDuringTheDownload(t *testing.T) {
	part := "/Applications/Notes.app/Contents/Frameworks/Engine.app/Contents/MacOS/Engine"
	for name, test := range map[string]struct {
		before  []string
		during  func(*fakebrew.Homebrew)
		updates bool
		reason  string
	}{
		"the app":          {[]string{}, func(mac *fakebrew.Homebrew) { mac.Open = []string{"/Applications/Notes.app"} }, false, "app_open"},
		"its main program": {[]string{}, func(mac *fakebrew.Homebrew) { mac.Programs = []string{"/Applications/Notes.app/Contents/MacOS/Notes"} }, false, "app_open"},
		"a part of it":     {[]string{}, func(mac *fakebrew.Homebrew) { mac.Programs = []string{part} }, false, "app_open"},
		"a part that ran already, as the message before the update said": {[]string{part}, func(*fakebrew.Homebrew) {}, true, ""},
		"nobody can look any more":                                       {[]string{}, func(mac *fakebrew.Homebrew) { mac.Blind = true }, false, "update_failed"},
	} {
		homebrew := aMac(t)
		homebrew.Programs = test.before
		ctx, end := context.WithCancel(context.Background())
		homebrew.Fetched = func() {
			test.during(homebrew)
			end() // the download took longer than the time for the questions of the run
		}
		got, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).Update(ctx, driver.UpdateRequest{Ref: "cask:notes", Version: "2.6", Installed: []string{"2.5"}})
		want := driver.UpdateResult{Status: "skipped", Reason: test.reason, Version: "2.5"}
		if test.updates {
			want = driver.UpdateResult{Status: "updated", Version: "2.6"}
		} else if test.reason == "update_failed" {
			want.Status = "failed"
		}
		if got != want || (err != nil) != (want.Status == "failed") {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		if ran := slices.Contains(homebrew.Calls(), "upgrade --cask notes"); ran != test.updates {
			t.Errorf("%s: it ran %q", name, homebrew.Calls())
		}
	}
}

func TestWhyAnUpdateFailed(t *testing.T) {
	for says, want := range map[string]string{
		"Error: Cannot remove '/Applications/Notes.app' because your terminal does not have App Management permissions.": "needs_app_permission",
		"sudo: no password was provided\nsudo: a password is required":                                                   "needs_administrator",
		"curl: (6) Could not resolve host: example.org":                                                                  "unreachable",
		"Error: something else": "update_failed",
	} {
		homebrew := aMac(t)
		mac := &brew.BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
			if args[0] == "upgrade" {
				homebrew.Down, homebrew.Says = []string{strings.Join(args, " ")}, says
			}
			return homebrew.Command(name, args...)
		}}
		got, err := mac.Update(context.Background(), driver.UpdateRequest{Ref: "cask:notes", Version: "2.6"})
		if got.Reason != want || got.Version != "2.5" || err == nil {
			t.Errorf("%q: %+v, %v", says, got, err)
		}
	}
}

// Nobody fetched the list of another tap, so nobody can say that its packages are up to date.
func TestAnOldListSaysNothing(t *testing.T) {
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{
		{Name: "tool", Version: "1.0"},
		{Name: "example/tap/other", Version: "1.0"},
		{Name: "example/tap/font", Version: "1", Cask: true},
		{Name: "example/tap/paint", Version: "1", Newer: "2", Cask: true},
	}}
	// Homebrew fetches them about once a day, except for a person who switched that off.
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "")
	if list, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).ListUpdates(context.Background()); err != nil || len(list.NotChecked) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "1")
	list, err := (&brew.BrewDriver{ExecCommand: homebrew.Command}).ListUpdates(context.Background())
	want := []driver.NotChecked{{Ref: "example/tap/other", Reason: "list_not_refreshed"}, {Ref: "cask:example/tap/font", Reason: "list_not_refreshed"}}
	if err != nil || !slices.Equal(list.NotChecked, want) || len(list.Updates) != 1 {
		t.Errorf("%+v, %v", list, err)
	}
}
