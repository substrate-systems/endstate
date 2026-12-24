// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// TestUpdateHelper stands in for flatpak when a test needs its standard error.
func TestUpdateHelper(t *testing.T) {
	if os.Getenv("GO_WANT_UPDATE_HELPER") != "1" {
		return
	}
	if os.Getenv("LC_ALL") == "C.UTF-8" && os.Getenv("LANGUAGE") == "" {
		fmt.Fprint(os.Stderr, os.Getenv("FAKE_STDERR"))
	}
	fmt.Fprint(os.Stdout, os.Getenv("FAKE_STDOUT"))
	code, _ := strconv.Atoi(os.Getenv("FAKE_EXIT_CODE"))
	os.Exit(code)
}

// fakeCopy is one installed copy of an app, with what its remote offers.
type fakeCopy struct {
	installation, app, origin string
	build, version            string
	offered, offeredVersion   string // the build of the remote; empty without an update
	options                   string // of the offered build
}

// computer answers the calls of Update from its copies, and an update changes them.
type computer struct {
	t       *testing.T
	copies  []fakeCopy
	remotes map[string]string // by scope option
	masks   map[string]string // by scope option
	offline string            // a remote that does not answer
	fails   string            // the standard error of a failing update
	late    bool              // the failure comes after the work was done
	after   func()            // what happens during an update
	lies    bool              // an update ends well and changes nothing
	open    string            // the answer of flatpak ps
	updates []string          // the calls that change something
}

func (c *computer) driver() *Driver { return &Driver{ExecCommand: c.command} }

func (c *computer) command(_ string, args ...string) *exec.Cmd {
	out, stderr, code := c.answer(args)
	cmd := exec.Command(os.Args[0], "-test.run=TestUpdateHelper")
	cmd.Env = append(os.Environ(), "GO_WANT_UPDATE_HELPER=1", "LANGUAGE=et",
		"FAKE_EXIT_CODE="+strconv.Itoa(code), "FAKE_STDOUT="+out, "FAKE_STDERR="+stderr)
	return cmd
}

func (c *computer) answer(args []string) (stdout, stderr string, code int) {
	scope := ""
	for _, arg := range args {
		if arg == "--user" || arg == "--system" || strings.HasPrefix(arg, "--installation=") {
			scope = arg
		}
	}
	var out strings.Builder
	switch args[0] {
	case "list":
		for _, copy := range c.copies {
			line := strings.Join([]string{copy.installation, copy.app, "x86_64", "stable", copy.origin, "Name of " + copy.app, copy.build}, "\t")
			if copy.version != "" {
				line += "\t" + copy.version
			}
			out.WriteString(line + "\n")
		}
	case "remotes":
		return c.remotes[scope], "", 0
	case "mask":
		return c.masks[scope], "", 0
	case "ps":
		return c.open, "", 0
	case "remote-ls":
		remote := args[len(args)-1]
		if remote == c.offline {
			return "", "error: Unable to load summary from remote\n", 1
		}
		for _, copy := range c.copies {
			if s, _ := scopeOption(copy.installation); s == scope && copy.origin == remote && copy.offered != "" {
				line := strings.Join([]string{copy.app, "x86_64", "stable", copy.options, copy.offered}, "\t")
				if copy.offeredVersion != "" {
					line += "\t" + copy.offeredVersion
				}
				out.WriteString(line + "\n")
			}
		}
	case "update":
		c.updates = append(c.updates, strings.Join(args, " "))
		if c.after != nil {
			c.after()
		}
		if c.fails != "" && !c.late {
			return "", c.fails, 1
		}
		app, _, _ := strings.Cut(args[len(args)-1], "/")
		for i := range c.copies {
			copy := &c.copies[i]
			if s, _ := scopeOption(copy.installation); s == scope && copy.app == app && !c.lies {
				copy.build, copy.version, copy.offered = copy.offered, copy.offeredVersion, ""
			}
		}
		if c.fails != "" {
			return "", c.fails, 1
		}
	default:
		c.t.Errorf("unexpected call %q", args)
	}
	return out.String(), "", 0
}

const notes = "org.example.Notes"

func userCopy() fakeCopy {
	return fakeCopy{installation: "user", app: notes, origin: "example-hub", build: "aaaaaaaaaaaa", version: "2.5.0", offered: "bbbbbbbbbbbb", offeredVersion: "2.6.0"}
}

func everywhere(text string) map[string]string {
	return map[string]string{"--user": text, "--system": text, "--installation=extra": text}
}

// An app can be installed twice, and the copy that a person starts can be either. Every copy with
// an update gets it, and each update names one copy, so that nothing else changes.
func TestUpdate_UpdatesEachCopyThatHasAnUpdate(t *testing.T) {
	in := func(installation string) fakeCopy {
		c := userCopy()
		c.installation = installation
		return c
	}
	current := userCopy()
	current.offered = ""
	current.version = "2.6.0"
	other := userCopy()
	other.app = "org.example.Paint"
	call := func(scope string) string {
		return "update " + scope + " --app --noninteractive -- " + notes + "/x86_64/stable"
	}
	for name, tc := range map[string]struct {
		copies []fakeCopy
		calls  []string
		want   driver.UpdateResult
	}{
		"of the user":         {[]fakeCopy{in("user"), other}, []string{call("--user")}, driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"of the computer":     {[]fakeCopy{in("system")}, []string{call("--system")}, driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"another folder":      {[]fakeCopy{in("system (extra)")}, []string{call("--installation=extra")}, driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"two copies":          {[]fakeCopy{in("user"), in("system")}, []string{call("--user"), call("--system")}, driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"one is current":      {[]fakeCopy{current, in("system")}, []string{call("--system")}, driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"all are current":     {[]fakeCopy{current}, nil, driver.UpdateResult{Status: "present", Reason: "already_current", Version: "2.6.0"}},
		"the app is not here": {[]fakeCopy{other}, nil, driver.UpdateResult{Status: "skipped", Reason: "not_installed"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &computer{t: t, copies: tc.copies, remotes: everywhere("example-hub\n")}
			got, err := c.driver().Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: "2.6.0"})
			if err != nil || got != tc.want {
				t.Errorf("Update = %+v, %v; want %+v", got, err, tc.want)
			}
			if !slices.Equal(c.updates, tc.calls) {
				t.Errorf("updates = %q\nwant      %q", c.updates, tc.calls)
			}
		})
	}
}

// Many apps publish a new build under the same version, or with no version at all.
func TestUpdate_ANewBuildIsAnUpdate(t *testing.T) {
	for _, version := range []string{"2.5.0", ""} {
		app := userCopy()
		app.version, app.offeredVersion = version, version
		c := &computer{t: t, copies: []fakeCopy{app}, remotes: everywhere("example-hub\n")}
		if got, err := c.driver().Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: ""}); err != nil || got != (driver.UpdateResult{Status: "updated", Version: version}) {
			t.Errorf("version %q: Update = %+v, %v", version, got, err)
		}
	}
}

// The two texts come from system-helper/flatpak-system-helper.c and, for --noninteractive, from
// app/flatpak-quiet-transaction.c of Flatpak.
func TestUpdate_SaysWhyAnAppStays(t *testing.T) {
	replaced := userCopy()
	replaced.options = "eol=Moved,eol-rebase=org.example.NewNotes"
	ended := userCopy()
	ended.options = "eol=No longer maintained"
	for name, tc := range map[string]struct {
		change  func(*computer)
		want    driver.UpdateResult
		started bool
	}{
		"masked":            {func(c *computer) { c.masks = everywhere("  org.example.No*\n") }, driver.UpdateResult{Status: "skipped", Reason: "held_by_package_manager", Version: "2.5.0"}, false},
		"another app":       {func(c *computer) { c.copies[0] = replaced }, driver.UpdateResult{Status: "skipped", Reason: "not_supported", Version: "2.5.0"}, false},
		"support has ended": {func(c *computer) { c.copies[0] = ended }, driver.UpdateResult{Status: "updated", Version: "2.6.0"}, true},
		"no network":        {func(c *computer) { c.offline = "example-hub" }, driver.UpdateResult{Status: "failed", Reason: "unreachable", Version: "2.5.0"}, false},
		"remote is off":     {func(c *computer) { c.remotes = everywhere("") }, driver.UpdateResult{Status: "failed", Reason: "not_offered", Version: "2.5.0"}, false},
		"may not":           {func(c *computer) { c.fails = "error: Flatpak system operation Deploy not allowed for user\n" }, driver.UpdateResult{Status: "failed", Reason: "needs_administrator", Version: "2.5.0"}, true},
		"disk is full":      {func(c *computer) { c.fails = "error: Not enough disk space to complete this operation\n" }, driver.UpdateResult{Status: "failed", Reason: "disk_full", Version: "2.5.0"}, true},
		"anything else":     {func(c *computer) { c.fails = "error: org.example.Notes: broken\n" }, driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.5.0"}, true},
		"after the work":    {func(c *computer) { c.fails, c.late = "error: broken\n", true }, driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: "2.6.0"}, true},
		"gone meanwhile":    {func(c *computer) { c.fails, c.after = "error: broken\n", func() { c.copies = nil } }, driver.UpdateResult{Status: "failed", Reason: "update_failed"}, true},
		"only a claim":      {func(c *computer) { c.lies = true }, driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: "2.5.0"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			c := &computer{t: t, copies: []fakeCopy{userCopy()}, remotes: everywhere("example-hub\n")}
			tc.change(c)
			got, err := c.driver().Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: "2.6.0"})
			if got != tc.want || (len(c.updates) > 0) != tc.started {
				t.Errorf("Update = %+v, %v after %q; want %+v", got, err, c.updates, tc.want)
			}
			if (got.Status == "failed") != (err != nil) {
				t.Errorf("error = %v for the status %q", err, got.Status)
			}
			if err != nil && strings.Contains(err.Error(), "broken") {
				t.Errorf("the error has text of Flatpak: %v", err)
			}
		})
	}
}

// One copy that cannot be updated is no reason to leave the other one, but the app is not done.
func TestUpdate_AFailedCopyDoesNotStopTheOther(t *testing.T) {
	first, second := userCopy(), userCopy()
	first.origin, second.installation = "example-beta", "system"
	c := &computer{t: t, copies: []fakeCopy{first, second}, remotes: everywhere("example-beta\nexample-hub\n"), offline: "example-beta"}
	got, err := c.driver().Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: "2.6.0"})
	if err == nil || got.Status != "failed" || got.Reason != "unreachable" || len(c.updates) != 1 {
		t.Errorf("Update = %+v, %v after %q; want a failure and one update", got, err, c.updates)
	}
}

// The person saw the update of the copy that is free.
func TestUpdate_AHeldCopyDoesNotHideTheUpdateOfTheOther(t *testing.T) {
	first, second := userCopy(), userCopy()
	first.installation = "system"
	c := &computer{t: t, copies: []fakeCopy{first, second}, remotes: everywhere("example-hub\n"), masks: map[string]string{"--system": notes + "\n"}}
	got, err := c.driver().Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: "2.6.0"})
	if err != nil || got != (driver.UpdateResult{Status: "updated", Version: "2.6.0"}) || len(c.updates) != 1 {
		t.Errorf("Update = %+v, %v after %q; want updated and one update", got, err, c.updates)
	}
}

func TestUpdate_WithoutFlatpak(t *testing.T) {
	d := &Driver{ExecCommand: func(string, ...string) *exec.Cmd { return exec.Command("no-such-program-here") }}
	got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: notes, Version: "2.6.0"})
	if err == nil || got != (driver.UpdateResult{Status: "failed", Reason: "not_available"}) {
		t.Errorf("Update = %+v, %v; want not_available", got, err)
	}
}

// Another command stops a look, but nothing stops an update halfway.
func TestUpdate_AnUpdateThatStartedRunsToItsEnd(t *testing.T) {
	c := &computer{t: t, copies: []fakeCopy{userCopy()}, remotes: everywhere("example-hub\n")}
	ctx, cancel := context.WithCancel(context.Background())
	d := &Driver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		if args[0] == "update" {
			cancel()
		}
		return c.command(name, args...)
	}}
	if got, err := d.Update(ctx, driver.UpdateRequest{Ref: notes, Version: "2.6.0"}); err != nil || got.Status != "updated" {
		t.Errorf("Update = %+v, %v; want updated", got, err)
	}
}

func TestStates_NamesEachCopyAndTheOpenApps(t *testing.T) {
	system := userCopy()
	system.installation, system.version = "system", "2.4.0"
	paint := userCopy()
	paint.app, paint.version = "org.example.Paint", ""
	c := &computer{t: t, copies: []fakeCopy{userCopy(), system, paint}, open: notes + "\n" + notes + "\n"}
	got, err := c.driver().States(context.Background())
	want := map[string]driver.AppState{
		"org.example.notes": {Name: "Name of org.example.Notes", Versions: []string{"2.5.0", "2.4.0"}, Open: true, OpenKnown: true},
		"org.example.paint": {Name: "Name of org.example.Paint", Versions: []string{""}, OpenKnown: true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("States = %+v, %v\nwant     %+v", got, err, want)
	}
}
