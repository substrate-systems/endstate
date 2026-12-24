// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// The fixtures have the form that Flatpak 1.18.6 wrote in a real run without a terminal: tabs, no
// header, and no last column when it is empty. Only the lines of `flatpak mask` and of another system
// installation follow its source (app/flatpak-builtins-mask.c, common/flatpak-dir.c). All names are
// invented.

const (
	listInstalled = "list --app --columns=installation,application,arch,branch,origin,name,version"
	userRemotes   = "remotes --user --columns=name"
	systemRemotes = "remotes --system --columns=name"
	extraRemotes  = "remotes --installation=extra --columns=name"
	userUpdates   = "remote-ls --updates --app --all --user --columns=application,arch,branch,origin,version example-hub"
	systemUpdates = "remote-ls --updates --app --all --system --columns=application,arch,branch,origin,version example-hub"
	extraUpdates  = "remote-ls --updates --app --all --installation=extra --columns=application,arch,branch,origin,version example-beta"
)

func listUpdates(t *testing.T, script map[string]response) (driver.UpdateList, []string, error) {
	var calls []string
	d := &Driver{ExecCommand: scripted(script, &calls)}
	list, err := d.ListUpdates(context.Background())
	for _, call := range calls {
		if _, ok := script[call]; !ok {
			t.Errorf("unexpected call %q", call)
		}
	}
	return list, calls, err
}

// Flatpak names the offered version only from its AppStream data, which a computer can lack. Each
// installation has its own copy of an app and its own masks.
func TestListUpdates_ReadsEachInstallationWithItsMasks(t *testing.T) {
	script := map[string]response{
		listInstalled: {stdout: "user\torg.example.Mixer\tx86_64\tstable\texample-hub\tExample Mixer\t1.1\n" +
			"user\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n" +
			"user\torg.example.Paint\tx86_64\tstable\texample-hub\tExample Paint\n" +
			"system\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.4.0\n" +
			"system\torg.example.Reader\tx86_64\tstable\texample-hub\tExample Reader\t3.0\n" +
			"system (extra)\torg.example.Chat\tx86_64\tbeta\texample-beta\tExample Chat\t7.1\n"},
		// A remote without an installed app is not asked.
		userRemotes:   {stdout: "example-beta\nexample-hub\n"},
		systemRemotes: {stdout: "example-hub\n"},
		extraRemotes:  {stdout: "example-beta\n"},
		userUpdates: {stdout: "org.example.Mixer\tx86_64\tstable\texample-hub\t1.2\n" +
			"org.example.Paint\tx86_64\tstable\texample-hub\t0.9\n" +
			"org.example.Just.Installed\tx86_64\tstable\texample-hub\t1.0\n"},
		"mask --user":   {stdout: "  org.example.Mi*\n  org.example.Notes\n  runtime/org.example.Paint\n"},
		systemUpdates:   {stdout: "org.example.Notes\tx86_64\tstable\texample-hub\n"},
		"mask --system": {}, "mask --installation=extra": {},
		extraUpdates: {},
	}
	got, calls, err := listUpdates(t, script)
	want := driver.UpdateList{
		Updates: []driver.Update{
			{Ref: "org.example.Mixer", Name: "Example Mixer", Version: "1.1", Available: "1.2", Held: true},
			{Ref: "org.example.Notes", Name: "Example Notes", Version: "2.4.0"},
		},
		NotChecked: []driver.NotChecked{{Ref: "org.example.Paint", Name: "Example Paint", Reason: driver.UpdateNoVersion}, {Ref: "org.example.Just.Installed", Reason: driver.UpdateNoVersion}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("list = %+v, %v\nwant   %+v", got, err, want)
	}
	if want := []string{listInstalled, userRemotes, "mask --user", systemRemotes, "mask --system", extraRemotes, "mask --installation=extra", userUpdates, systemUpdates, extraUpdates}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q\nwant    %q", calls, want)
	}
}

// A remote that fails says nothing about the apps of the others. Its own apps have no answer, and the
// list names each of them.
func TestListUpdates_ARemoteThatFailsKeepsTheOthers(t *testing.T) {
	const columns = " --columns=application,arch,branch,origin,version "
	const beta, team = "remote-ls --updates --app --all --user" + columns + "example-beta", "remote-ls --updates --app --all --user" + columns + "example-team"
	const offered = "org.example.Notes\tx86_64\tstable\texample-hub\t2.6.0\n"
	for name, tc := range map[string]struct {
		beta, team response
		failed     []string
		unanswered []string // the apps of these remotes
		reason     error    // nil for any error
	}{
		"one is offline":            {beta: response{exitCode: 1}, failed: []string{"example-beta"}, unanswered: []string{"Chat"}},
		"one has a list of no form": {team: response{stdout: "org.example.Chat\n"}, failed: []string{"example-team"}, unanswered: []string{"Desk"}, reason: driver.ErrUpdatesUnreadable},
		"two fail":                  {beta: response{exitCode: 1}, team: response{exitCode: 1}, failed: []string{"example-beta", "example-team"}, unanswered: []string{"Chat", "Desk"}},
		"all answer":                {},
	} {
		t.Run(name, func(t *testing.T) {
			list, _, err := listUpdates(t, map[string]response{
				listInstalled: {stdout: "user\torg.example.Chat\tx86_64\tstable\texample-beta\tExample Chat\t7.1\n" +
					"user\torg.example.Desk\tx86_64\tstable\texample-team\tExample Desk\t1.0\n" +
					"user\torg.example.Local\tx86_64\tstable\tlocal-origin\tExample Local\t1.0\n" +
					"user\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"},
				userRemotes: {stdout: "example-beta\nexample-hub\nexample-team\n"},
				userUpdates: {stdout: offered}, beta: tc.beta, team: tc.team, "mask --user": {},
			})
			want := driver.UpdateList{
				Updates:    []driver.Update{{Ref: "org.example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"}},
				NotChecked: []driver.NotChecked{{Ref: "org.example.Local", Name: "Example Local", Reason: driver.UpdateNotOffered}},
			}
			for _, app := range tc.unanswered {
				want.NotChecked = append(want.NotChecked, driver.NotChecked{Ref: "org.example." + app, Name: "Example " + app, Reason: driver.UpdateRemoteFailed})
			}
			if !reflect.DeepEqual(list, want) {
				t.Errorf("list = %+v\nwant   %+v", list, want)
			}
			var incomplete *driver.IncompleteUpdates
			if errors.As(err, &incomplete) != (tc.failed != nil) || (err == nil) != (tc.failed == nil) {
				t.Fatalf("error = %v, want one that names %q", err, tc.failed)
			}
			if tc.failed != nil && (!slices.Equal(incomplete.Remotes, tc.failed) || tc.reason != nil && !errors.Is(err, tc.reason)) {
				t.Errorf("error = %+v, want the remotes %q and %v", incomplete, tc.failed, tc.reason)
			}
		})
	}
}

// Two installations can have a remote with one name.
func TestListUpdates_ARemoteThatFailsInOneInstallation(t *testing.T) {
	list, _, err := listUpdates(t, map[string]response{
		listInstalled: {stdout: "user\torg.example.Chat\tx86_64\tstable\texample-hub\tExample Chat\t7.1\n" +
			"system\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"},
		userRemotes: {stdout: "example-hub\n"}, systemRemotes: {stdout: "example-hub\n"},
		userUpdates: {exitCode: 1}, systemUpdates: {}, "mask --user": {}, "mask --system": {},
	})
	want := []driver.NotChecked{{Ref: "org.example.Chat", Name: "Example Chat", Reason: driver.UpdateRemoteFailed}}
	if err == nil || !reflect.DeepEqual(list.NotChecked, want) {
		t.Errorf("not checked = %+v, %v; want %+v", list.NotChecked, err, want)
	}
}

// A remote that never answers must leave time for the others, also when it is the last one.
func TestListUpdates_ASlowRemoteLeavesTimeForTheOthers(t *testing.T) {
	const slowApp = "user\torg.example.Chat\tx86_64\tstable\ta-slow-one\tExample Chat\t7.1\n"
	const app = "user\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"
	t.Run("the first remote", func(t *testing.T) { aSlowRemote(t, slowApp+app) })
	t.Run("the last remote", func(t *testing.T) { aSlowRemote(t, app+slowApp) })
}

func aSlowRemote(t *testing.T, installed string) {
	const slow = "remote-ls --updates --app --all --user --columns=application,arch,branch,origin,version a-slow-one"
	var calls []string
	answers := scripted(map[string]response{
		listInstalled: {stdout: installed},
		"mask --user": {stdout: "org.example.Notes\n"},
		userRemotes:   {stdout: "a-slow-one\nexample-hub\n"},
		userUpdates:   {stdout: "org.example.Notes\tx86_64\tstable\texample-hub\t2.6.0\n"},
	}, &calls)
	d := &Driver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		cmd := answers(name, args...)
		if strings.Join(args, " ") == slow {
			cmd.Env = append(cmd.Env, "FAKE_SLEEP=1m")
		}
		return cmd
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	list, err := d.ListUpdates(ctx)
	var incomplete *driver.IncompleteUpdates
	if !errors.As(err, &incomplete) || !slices.Equal(incomplete.Remotes, []string{"a-slow-one"}) || !errors.Is(err, context.DeadlineExceeded) || len(list.Updates) != 1 || !list.Updates[0].Held || len(list.NotChecked) != 1 {
		t.Errorf("list = %+v, %v; want the held update of the other remote, and the app of the slow one", list, err)
	}
}

// The patterns are those of flatpak-mask(1). A wrong reading shows an update that Flatpak never
// installs, or hides one that it does.
func TestMasked_FollowsThePatternsOfFlatpak(t *testing.T) {
	const app = "org.example.Mixer/x86_64/stable"
	for pattern, want := range map[string]bool{
		"org.example.Mixer":                true,
		"app/org.example.Mixer":            true,
		"org.example.Mixer//stable":        true,
		"org.example.*/x86_64":             true,
		"*":                                true,
		"org.example.Mix":                  false,
		"org.example.Mixer//beta":          false,
		"orgXexample.Mixer":                false,
		"runtime/org.example.Mixer":        false,
		"org.example.Mixer/aarch64/stable": false,
	} {
		if got := masked("  "+pattern+"\n", app); got != want {
			t.Errorf("masked(%q, %q) = %v, want %v", pattern, app, got, want)
		}
	}
}

func TestListUpdates_NoAppsAndNoUpdatesAreAnswers(t *testing.T) {
	for name, script := range map[string]map[string]response{
		"no apps":    {listInstalled: {}},
		"no updates": {listInstalled: {stdout: "user\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"}, userRemotes: {stdout: "example-hub\n"}, userUpdates: {}, "mask --user": {exitCode: 1}},
	} {
		if got, _, err := listUpdates(t, script); err != nil || len(got.Updates)+len(got.NotChecked) != 0 {
			t.Errorf("%s: list = %+v, %v; want an empty list", name, got, err)
		}
	}
}

func TestListUpdates_ADoubtfulListIsNoAnswer(t *testing.T) {
	const notes = "user\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"
	const update = "org.example.Notes\tx86_64\tstable\texample-hub\t2.6.0\n"
	hub := response{stdout: "example-hub\n"}
	for name, tc := range map[string]struct {
		list, updates, mask, remotes response
		want                         error // nil for any error
		unanswered                   int   // the remote failed, and not Flatpak
	}{
		"list fails":              {response{exitCode: 1}, response{}, response{}, hub, nil, 0},
		"a remote is offline":     {response{stdout: notes}, response{exitCode: 1, stdout: update}, response{}, hub, nil, 1},
		"masks fail":              {response{stdout: notes}, response{stdout: update}, response{exitCode: 1}, hub, nil, 0},
		"remotes fail":            {response{stdout: notes}, response{stdout: update}, response{}, response{exitCode: 1}, nil, 0},
		"an unknown installation": {response{stdout: "somewhere\torg.example.Notes\tx86_64\tstable\texample-hub\tExample Notes\t2.5.0\n"}, response{}, response{}, hub, driver.ErrUpdatesUnreadable, 0},
		"a column missing":        {response{stdout: notes}, response{stdout: "org.example.Notes\tx86_64\n"}, response{}, hub, driver.ErrUpdatesUnreadable, 1},
		"a cut ID":                {response{stdout: notes}, response{stdout: "org.example.No\xe2\x80\tx86_64\tstable\texample-hub\t2.6.0\n"}, response{}, hub, driver.ErrUpdatesUnreadable, 0},
	} {
		got, _, err := listUpdates(t, map[string]response{listInstalled: tc.list, userRemotes: tc.remotes, userUpdates: tc.updates, "mask --user": tc.mask})
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) || len(got.Updates) != 0 || len(got.NotChecked) != tc.unanswered {
			t.Errorf("%s: list = %+v, %v; want no update, %d apps without an answer and %v", name, got, err, tc.unanswered, tc.want)
		}
	}
}
