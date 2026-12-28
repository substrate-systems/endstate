// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
)

// fakeLister is a package manager that answers with its function.
type fakeLister struct {
	driver.Driver
	list func(context.Context) (driver.UpdateList, error)
}

func (f fakeLister) ListUpdates(ctx context.Context) (driver.UpdateList, error) { return f.list(ctx) }

func lists(list driver.UpdateList) fakeLister {
	return fakeLister{list: func(context.Context) (driver.UpdateList, error) { return list, nil }}
}

func refuses(err error) fakeLister {
	return fakeLister{list: func(context.Context) (driver.UpdateList, error) { return driver.UpdateList{}, err }}
}

// runUpdates looks for updates on an invented computer. A package manager without a fake fails the
// test, so no test can reach a real one.
func runUpdates(t *testing.T, goos string, host distro.Manager, managers map[string]fakeLister) UpdatesResult {
	t.Helper()
	origGOOS, origHost, origDriver := hostOSFn, newHostPackagesFn, updateDriverFn
	t.Cleanup(func() { hostOSFn, newHostPackagesFn, updateDriverFn = origGOOS, origHost, origDriver })
	hostOSFn = func() string { return goos }
	newHostPackagesFn = func() hostPackages {
		if host == "" {
			return fakeHostPackages{managerErr: distro.ErrUnavailable}
		}
		return fakeHostPackages{manager: host}
	}
	updateDriverFn = func(_, name string) (driver.Driver, error) {
		fake, ok := managers[name]
		if !ok {
			t.Errorf("%s was asked", name)
		}
		return fake, nil
	}
	data, cmdErr := RunUpdates(UpdatesFlags{Events: "jsonl"})
	if cmdErr != nil {
		t.Fatalf("RunUpdates failed: %+v", cmdErr)
	}
	return data.(UpdatesResult)
}

// The desktop app reads this JSON. A missing `available` says "not known", an empty array says
// "asked, and nothing found", and null would be neither.
func TestRunUpdates_AnswerForWindows(t *testing.T) {
	result := runUpdates(t, "windows", "", map[string]fakeLister{
		"winget": lists(driver.UpdateList{
			Updates: []driver.Update{
				{Ref: "Example.Notes", Version: "2.5.0", Available: "2.6.0"},
				{Ref: "Example.Mixer", Name: "Example Mixer", Version: "1.1", Available: "1.2", Held: true},
				{Ref: "Example.Chat", Version: "7.1"},
				{Ref: "substratesystems.endstate", Version: "3.0.0", Available: "3.1.0"},
				{Ref: "Microsoft.AppInstaller", Version: "1.27", Available: "1.28"}, // it has Winget
				{Ref: "Microsoft.VCRedist.2015+.x64", Version: "14.1", Available: "14.2"},
			},
			NotChecked: []driver.NotChecked{
				{Ref: "Example.Paint", Name: "Example Paint", Reason: driver.UpdateNoVersion},
				{Ref: "Microsoft.DotNet.Runtime.8", Reason: driver.UpdateNoVersion},
			},
		}),
		"chocolatey": lists(driver.UpdateList{Updates: []driver.Update{{Ref: "chocolatey", Version: "2.3.0", Available: "2.4.1"}}}),
	})
	if at, err := time.Parse(time.RFC3339, result.CheckedAt); err != nil || time.Since(at) > time.Minute || !strings.HasSuffix(result.CheckedAt, "Z") {
		t.Errorf("checkedAt = %q (%v), want the time of the answer in UTC", result.CheckedAt, err)
	}
	result.CheckedAt = "2031-05-04T09:00:00Z"
	got, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"checkedAt":"2031-05-04T09:00:00Z","count":1,` +
		`"updates":[{"source":"winget","ref":"Example.Chat","version":"7.1","reason":"new_version_unknown"},` +
		`{"source":"winget","ref":"Example.Mixer","name":"Example Mixer","version":"1.1","available":"1.2","held":true},` +
		`{"source":"winget","ref":"Example.Notes","version":"2.5.0","available":"2.6.0"},` +
		`{"source":"winget","ref":"Microsoft.AppInstaller","version":"1.27","available":"1.28","neededByEndstate":true},` +
		`{"source":"chocolatey","ref":"chocolatey","version":"2.3.0","available":"2.4.1","neededByEndstate":true}],` +
		`"notChecked":[{"source":"winget","ref":"Example.Paint","name":"Example Paint","reason":"no_version"}],` +
		`"sources":[{"source":"winget","status":"succeeded"},{"source":"msstore","status":"not_checked"},{"source":"chocolatey","status":"succeeded"}]}`
	if string(got) != want {
		t.Errorf("answer = %s\nwant     %s", got, want)
	}
}

// The desktop app hands these fields back to install-updates, which can then say without Winget
// whether the app changed and whether Windows asks. An entry that the uninstall list does not have
// says nothing, so it is left out.
func TestRunUpdates_NamesTheUninstallEntry(t *testing.T) {
	orig := readARPInventoryFn
	t.Cleanup(func() { readARPInventoryFn = orig })
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{
			{LocalIdentifier: `ARP\User\X64\ExampleNotes`, DisplayVersion: "2.5.0.1234"},
			{LocalIdentifier: `ARP\Machine\X86\Example Paint`, DisplayVersion: "3.1"},
			{LocalIdentifier: `ARP\Machine\X64\Example Reader`},
		}
	}
	result := runUpdates(t, "windows", "", map[string]fakeLister{
		"winget": lists(driver.UpdateList{Updates: []driver.Update{
			{Ref: "Example.Chat", Name: "Example Chat", Version: "7.1", Available: "7.2"},
			{Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0", Listed: `ARP\User\X64\ExampleNotes`},
			{Ref: "Example.Paint", Version: "3.1", Available: "3.2", Listed: `arp\machine\x86\example paint`},
			{Ref: "Example.Player", Version: "4.0", Available: "5.0", Listed: `ARP\User\X64\Gone`},
			{Ref: "Example.Reader", Version: "1.0", Available: "1.1", Listed: `ARP\Machine\X64\Example Reader`},
		}}),
		"chocolatey": lists(driver.UpdateList{}),
	})
	want := []AvailableUpdate{
		{Source: "winget", Ref: "Example.Chat", Name: "Example Chat", Version: "7.1", Available: "7.2"},
		{Source: "winget", Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0", Listed: &ListedApp{ID: `ARP\User\X64\ExampleNotes`, Version: "2.5.0.1234"}},
		{Source: "winget", Ref: "Example.Paint", Version: "3.1", Available: "3.2", Listed: &ListedApp{ID: `ARP\Machine\X86\Example Paint`, Version: "3.1"}},
		{Source: "winget", Ref: "Example.Player", Version: "4.0", Available: "5.0"},
		{Source: "winget", Ref: "Example.Reader", Version: "1.0", Available: "1.1", Listed: &ListedApp{ID: `ARP\Machine\X64\Example Reader`}},
	}
	if !reflect.DeepEqual(result.Updates, want) {
		t.Errorf("updates = %+v\nwant      %+v", result.Updates, want)
	}
}

// A person who updates apps of the distribution or of Nix elsewhere must not read here that they
// are up to date.
func TestRunUpdates_NamesTheSourcesThatNobodyAsks(t *testing.T) {
	nix := []UpdateSource{{Source: "nix", Status: "with_endstate"}, {Source: "nix_user", Status: "not_checked"}}
	for name, tc := range map[string]struct {
		goos string
		host distro.Manager
		want []UpdateSource
	}{
		"Fedora":               {"linux", distro.DNF, append([]UpdateSource{{Source: "flatpak", Status: "succeeded"}, {Source: "dnf", Status: "not_checked"}}, nix...)},
		"Debian":               {"linux", distro.APT, append([]UpdateSource{{Source: "flatpak", Status: "succeeded"}, {Source: "apt", Status: "not_checked"}}, nix...)},
		"another distribution": {"linux", "", append([]UpdateSource{{Source: "flatpak", Status: "succeeded"}, {Source: "distribution", Status: "not_checked"}}, nix...)},
		"macOS":                {"darwin", "", append([]UpdateSource{{Source: "brew", Status: "succeeded"}}, nix...)},
	} {
		t.Run(name, func(t *testing.T) {
			got := runUpdates(t, tc.goos, tc.host, map[string]fakeLister{"flatpak": lists(driver.UpdateList{}), "brew": lists(driver.UpdateList{})})
			if !reflect.DeepEqual(got.Sources, tc.want) {
				t.Errorf("sources = %+v, want %+v", got.Sources, tc.want)
			}
		})
	}
}

// "No answer" must never read as "no update", and one manager must not hide the answer of another.
func TestRunUpdates_AFailedManagerIsNamedAndTheOthersAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want UpdateSource
	}{
		"not installed":     {&exec.Error{Name: "winget", Err: exec.ErrNotFound}, UpdateSource{Source: "winget", Status: "not_available"}},
		"unreadable":        {fmt.Errorf("%w: a detail", driver.ErrUpdatesUnreadable), UpdateSource{Source: "winget", Status: "failed", Reason: "unreadable"}},
		"offline":           {driver.ErrUpdatesUnreachable, UpdateSource{Source: "winget", Status: "failed", Reason: "unreachable"}},
		"administrator":     {driver.ErrUpdatesNeedAdministrator, UpdateSource{Source: "winget", Status: "failed", Reason: "needs_administrator"}},
		"asks a question":   {driver.ErrUpdatesNeedPersonalAnswer, UpdateSource{Source: "winget", Status: "failed", Reason: "needs_answer"}},
		"any other failure": {errors.New("winget ended with exit code 0x1"), UpdateSource{Source: "winget", Status: "failed", Reason: "command_failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := runUpdates(t, "windows", "", map[string]fakeLister{
				"winget":     refuses(tc.err),
				"chocolatey": lists(driver.UpdateList{Updates: []driver.Update{{Ref: "example-tool", Version: "1.4.0", Available: "1.5.0"}}}),
			})
			if !reflect.DeepEqual(got.Sources[0], tc.want) {
				t.Errorf("winget = %+v, want %+v", got.Sources[0], tc.want)
			}
			if got.Count != 1 || len(got.Updates) != 1 || got.Updates[0].Source != "chocolatey" {
				t.Errorf("count %d, updates %+v; want the one of Chocolatey", got.Count, got.Updates)
			}
		})
	}
}

// One remote of Flatpak that fails must not hide the updates of the others. The source is then
// "failed", because the number of updates is not the whole number.
func TestRunUpdates_KeepsTheRestOfAnIncompleteList(t *testing.T) {
	list := driver.UpdateList{Updates: []driver.Update{{Ref: "org.example.Notes", Version: "2.5.0", Available: "2.6.0"}}}
	incomplete := &driver.IncompleteUpdates{Remotes: []string{"example-beta"}, Err: errors.New("flatpak remote-ls ended with exit code 1")}
	got := runUpdates(t, "linux", "", map[string]fakeLister{"flatpak": {list: func(context.Context) (driver.UpdateList, error) { return list, incomplete }}})
	if got.Count != 1 || len(got.Updates) != 1 || got.Updates[0].Ref != "org.example.Notes" {
		t.Errorf("count %d, updates %+v; want the update of the other remote", got.Count, got.Updates)
	}
	want := UpdateSource{Source: "flatpak", Status: "failed", Reason: "command_failed", Remotes: []string{"example-beta"}}
	if !reflect.DeepEqual(got.Sources[0], want) {
		t.Errorf("source = %+v, want %+v", got.Sources[0], want)
	}
}

func TestRunUpdates_SucceedsWhenEveryManagerFails(t *testing.T) {
	got := runUpdates(t, "darwin", "", map[string]fakeLister{"brew": refuses(driver.ErrUpdatesUnreachable)})
	if got.Updates == nil || got.NotChecked == nil || got.Count != 0 || got.Sources[0].Status != "failed" {
		t.Fatalf("answer = %+v, want empty arrays and a failed source", got)
	}
}

// Winget here answers only after Chocolatey was asked, and never when the two wait for each other.
// Chocolatey then never answers at all, and the limit must end it alone.
func TestRunUpdates_AsksSideBySideAndEndsASlowManager(t *testing.T) {
	if sourceTimeout != 2*time.Minute {
		t.Errorf("limit = %v, want two minutes", sourceTimeout)
	}
	defer func(limit time.Duration) { sourceTimeout = limit }(sourceTimeout)
	sourceTimeout = time.Second
	asked := make(chan struct{})
	got := runUpdates(t, "windows", "", map[string]fakeLister{
		"winget": {list: func(ctx context.Context) (driver.UpdateList, error) {
			select {
			case <-asked:
				return driver.UpdateList{Updates: []driver.Update{{Ref: "Example.Notes", Version: "1", Available: "2"}}}, nil
			case <-ctx.Done():
				return driver.UpdateList{}, ctx.Err()
			}
		}},
		"chocolatey": {list: func(ctx context.Context) (driver.UpdateList, error) {
			close(asked)
			<-ctx.Done()
			return driver.UpdateList{}, fmt.Errorf("choco: %w", ctx.Err())
		}},
	})
	want := []UpdateSource{{Source: "winget", Status: "succeeded"}, {Source: "msstore", Status: "not_checked"}, {Source: "chocolatey", Status: "failed", Reason: "timed_out"}}
	if !reflect.DeepEqual(got.Sources, want) || got.Count != 1 {
		t.Fatalf("sources = %+v, count %d; want %+v and 1", got.Sources, got.Count, want)
	}
}

// The app shows the updates of a package manager at once, also while another one still asks its
// servers, and gives the rows back to install-updates. So they are those of the answer.
func TestRunUpdates_SendsWhatEachManagerAnswers(t *testing.T) {
	sent, stream := make(chan struct{}), &lineLog{}
	stream.wrote = func(line string) {
		if strings.Contains(line, `"event":"updates"`) && strings.Contains(line, `"remaining":["chocolatey"]`) {
			close(sent)
		}
	}
	defer events.ActivateDefaultWriter(stream)()
	answer := runUpdates(t, "windows", "", map[string]fakeLister{
		"winget": lists(driver.UpdateList{
			Updates: []driver.Update{
				{Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.6.0"},
				{Ref: "Example.Mixer", Version: "1.1", Available: "1.2", Held: true},
			},
			NotChecked: []driver.NotChecked{{Ref: "Example.Paint", Reason: driver.UpdateNoVersion}},
		}),
		"chocolatey": {list: func(ctx context.Context) (driver.UpdateList, error) {
			select {
			case <-sent:
				return driver.UpdateList{}, driver.ErrUpdatesUnreachable
			case <-time.After(longEnough):
				return driver.UpdateList{}, errors.New("nothing came before Chocolatey answered")
			}
		}},
	})
	type said struct {
		Event, Phase        string
		Sources             []UpdateSource
		Updates, NotChecked json.RawMessage
		Remaining           []string
	}
	var got []said
	for _, line := range stream.lines {
		var event said
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		got = append(got, event)
	}
	updates, _ := json.Marshal(answer.Updates)
	notChecked, _ := json.Marshal(answer.NotChecked)
	none := json.RawMessage("[]")
	want := []said{
		{Event: "phase", Phase: "updates"},
		{Event: "updates", Sources: answer.Sources[:1], Updates: updates, NotChecked: notChecked, Remaining: []string{"chocolatey"}},
		{Event: "updates", Sources: []UpdateSource{{Source: "chocolatey", Status: "failed", Reason: "unreachable"}}, Updates: none, NotChecked: none, Remaining: []string{}},
	}
	if len(answer.Updates) != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("events %s\nwant   %+v", stream.lines, want)
	}
}

// lineLog keeps the events of a run, one write for each.
type lineLog struct {
	lines []string
	wrote func(line string)
}

func (l *lineLog) Write(line []byte) (int, error) {
	l.lines = append(l.lines, string(line))
	l.wrote(string(line))
	return len(line), nil
}

// Source and reference are the key of a row in the app. An app can be installed twice, for the
// person and for the system, and Flatpak then lists both.
func TestRunUpdates_OneRowForEachApp(t *testing.T) {
	got := runUpdates(t, "linux", "", map[string]fakeLister{"flatpak": lists(driver.UpdateList{
		Updates: []driver.Update{
			{Ref: "org.example.Notes", Version: "2.5.0", Available: "2.6.0", Held: true},
			{Ref: "org.example.Notes", Version: "2.4.0", Available: "2.6.0"},
			{Ref: "org.example.Mixer", Version: "1.1", Held: true},
		},
		NotChecked: []driver.NotChecked{{Ref: "org.example.Mixer", Reason: driver.UpdateNoVersion}},
	})})
	want := []AvailableUpdate{
		{Source: "flatpak", Ref: "org.example.Mixer", Version: "1.1", Held: true},
		{Source: "flatpak", Ref: "org.example.Notes", Version: "2.4.0", Available: "2.6.0"},
	}
	if !reflect.DeepEqual(got.Updates, want) || len(got.NotChecked) != 0 || got.Count != 1 {
		t.Fatalf("answer = %+v, want the rows %+v and count 1", got, want)
	}
}

// Endstate updates itself, so none of its own packages is an app of the list.
func TestRunUpdates_LeavesOutEndstateItself(t *testing.T) {
	for _, ref := range []string{"SubstrateSystems.Endstate", "SubstrateSystems.EndstateCLI", "substratesystems.endstatecli"} {
		got := runUpdates(t, "windows", "", map[string]fakeLister{"chocolatey": lists(driver.UpdateList{}), "winget": lists(driver.UpdateList{
			Updates: []driver.Update{{Ref: ref, Version: "1.0", Available: "2.0"}, {Ref: "Example.Notes", Version: "1.0", Available: "2.0"}},
		})})
		if len(got.Updates) != 1 || got.Updates[0].Ref != "Example.Notes" || got.Count != 1 {
			t.Errorf("%s: updates = %+v, count %d; want only Example.Notes", ref, got.Updates, got.Count)
		}
		got = runUpdates(t, "windows", "", map[string]fakeLister{"chocolatey": lists(driver.UpdateList{}), "winget": lists(driver.UpdateList{
			NotChecked: []driver.NotChecked{{Ref: ref, Reason: driver.UpdateNoVersion}},
		})})
		if len(got.NotChecked) != 0 {
			t.Errorf("%s is not checked: %+v", ref, got.NotChecked)
		}
	}
}

func TestEveryPackageDriverListsUpdates(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		for _, name := range platformBackendsFor(goos).DriverNames() {
			d, err := platformBackendsFor(goos).ResolveDriver(name)
			if _, ok := d.(driver.UpdateLister); err != nil || !ok {
				t.Errorf("%s: %T, %v; want a driver that lists updates", name, d, err)
			}
		}
	}
}

// Only a person looks for updates. The daily check runs without one, and each look asks the servers
// of the package managers.
func TestNoOtherCommandLooksForUpdates(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files: %v", err)
	}
	for _, file := range files {
		if file == "updates.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range []string{"RunUpdates(", "ListUpdates("} {
			if strings.Contains(string(source), call) {
				t.Errorf("%s calls %s", file, call)
			}
		}
	}
}
