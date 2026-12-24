// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// NEVER COMPARED WITH A REAL RUN: no text in this file was. They follow the source of winget-cli
// v1.30.320 (Workflows/WorkflowBase.cpp: ReportListResult and OutputInstalledPackagesDetails) and its
// texts in Shared/Strings/<language>/winget.resw. scripts/record-update-lists.ps1 prints the real
// output on Windows. All names here are invented. The files in testdata/real are real.

const (
	tableArgs    = "winget list --upgrade-available --include-unknown --source winget --disable-interactivity"
	listArgs     = tableArgs + " --details"
	withPinsArgs = tableArgs + " --include-pinned --details"

	nothingFound = "No installed package found matching input criteria.\n"
	pinsHidden   = "2 package(s) have pins that prevent upgrade. Use the 'winget pin' command to view and edit pins. Using the '--include-pinned' argument may show more results.\n"

	paintAndReader = `(2/3) Example Paint [Example.Paint]
Version: Unknown
Local Identifier: ARP\Machine\X64\Example Paint
Product Code:
  Example Paint
Origin Source: winget
Available Upgrades:
  winget [2.0]
(3/3) Example Reader [Example.Reader]
Version: < 2.0
Available Upgrades:
  winget [2.1]
`
	explicitOnly = `
The following packages have an upgrade available, but require explicit targeting for upgrade:
Example Chat [Example.Chat]
Version: 7.1
Publisher: Example [Group]
Available Upgrades:
  winget [7.2]
`
	listWithPins = `(1/4) Example Mixer [Example.Mixer]
Version: 1.1
Available Upgrades:
  winget [1.2]
(2/4) Example Notes (x64) [Example.Notes]
Version: 2.5.0
Publisher: Example Corp
Installer Category: exe
Available Upgrades:
  winget [2.6.0]
(3/4) Example Paint [Example.Paint]
Version: Unknown
Available Upgrades:
  winget [2.0]
(4/4) Example Reader [Example.Reader]
Version: < 2.0
Available Upgrades:
  winget [2.1]
5 upgrades available.
` + explicitOnly + `
1 package(s) have a pin that needs to be removed before upgrade
Example Player [Example.Player]
Version: 4.0
Available Upgrades:
  winget [5.0]
`
	listWithoutPins = `(1/3) Example Notes (x64) [Example.Notes]
Version: 2.5.0
Publisher: Example Corp
Installer Category: exe
Available Upgrades:
  winget [2.6.0]
` + paintAndReader + "4 upgrades available.\n" + explicitOnly + pinsHidden

	// A pin lets Example Notes update to 2.5.9 only. The list with details does not say so.
	tableWithoutPins = `Name                Id             Version Available
----------------------------------------------------
Example Notes (x64) Example.Notes  2.5.0   2.5.9
Example Paint       Example.Paint  Unknown 2.0
Example Reader      Example.Reader < 2.0   2.1
4 upgrades available.

The following packages have an upgrade available, but require explicit targeting for upgrade:
Name         Id           Version Available
-------------------------------------------
Example Chat Example.Chat 7.1     7.2
` + pinsHidden
)

type answer struct {
	exitCode int
	stdout   string
}

// scripted answers each call by its whole command line, with the line ends of Windows. A call that
// no answer exists for fails the test.
func scripted(t *testing.T, answers map[string]answer, calls *[]string) *WingetDriver {
	return &WingetDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		line := strings.Join(append([]string{name}, args...), " ")
		*calls = append(*calls, line)
		a, ok := answers[line]
		if !ok {
			t.Errorf("unexpected call %q", line)
		}
		return fakeCommand(a.exitCode, strings.ReplaceAll(a.stdout, "\n", "\r\n"), "")(name, args...)
	}}
}

// Winget offers an app with an unknown version each time. Counting it, or an app that the person
// pinned, would show an update that never goes away.
func TestListUpdates_SeparatesHeldAndUncertainApps(t *testing.T) {
	var calls []string
	d := scripted(t, map[string]answer{withPinsArgs: {stdout: listWithPins}, listArgs: {stdout: listWithoutPins}, tableArgs: {stdout: tableWithoutPins}}, &calls)
	got, err := d.ListUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := driver.UpdateList{
		Updates: []driver.Update{
			{Ref: "Example.Mixer", Name: "Example Mixer", Version: "1.1", Available: "1.2", Held: true},
			{Ref: "Example.Notes", Name: "Example Notes (x64)", Version: "2.5.0", Available: "2.5.9"},
			{Ref: "Example.Chat", Name: "Example Chat", Version: "7.1", Available: "7.2"},
			{Ref: "Example.Player", Name: "Example Player", Version: "4.0", Available: "5.0", Held: true},
		},
		NotChecked: []driver.NotChecked{
			{Ref: "Example.Paint", Name: "Example Paint", Reason: driver.UpdateNoVersion},
			{Ref: "Example.Reader", Name: "Example Reader", Reason: driver.UpdateNoVersion},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("list = %+v\nwant   %+v", got, want)
	}
	if want := []string{withPinsArgs, listArgs, tableArgs}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

// Winget writes its labels in the language of the computer.
func TestListUpdates_ReadsOtherLanguages(t *testing.T) {
	for language, tc := range map[string]struct{ name, list, table string }{
		"French": {"Exemple Notes", "Exemple Notes [Example.Notes]\nVersion\u00a0: 2.5.0\nPublisher\u00a0: Example Corp\nMises à niveau disponibles\u00a0:\n  winget [2.6.0]\n1 mises à niveau disponibles.\n",
			"Nom           ID            Version Disponible\n----------------------------------------------\nExemple Notes Example.Notes 2.5.0   2.6.0\n1 mises à niveau disponibles.\n"},
		"Japanese": {"メモ", "メモ [Example.Notes]\nバージョン: 2.5.0\n公開元: Example Corp\n利用可能なアップグレード:\n  winget [2.6.0]\n1 アップグレードを利用できます。\n",
			"名前 ID            バージョン 利用可能\n--------------------------------------\nメモ Example.Notes 2.5.0      2.6.0\n1 アップグレードを利用できます。\n"},
	} {
		t.Run(language, func(t *testing.T) {
			var calls []string
			got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: tc.list}, listArgs: {stdout: tc.list}, tableArgs: {stdout: tc.table}}, &calls).ListUpdates(context.Background())
			want := driver.UpdateList{Updates: []driver.Update{{Ref: "Example.Notes", Name: tc.name, Version: "2.5.0", Available: "2.6.0"}}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("list = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

// All updates can be held. The second list is then empty, and that must not read as a failure. After
// version 1.30.320, Winget no longer says that it found nothing: only the line about the pins is left.
func TestListUpdates_EveryUpdateIsHeld(t *testing.T) {
	pinned := "\n1 package(s) have a pin that needs to be removed before upgrade\nExample Player [Example.Player]\nVersion: 4.0\nAvailable Upgrades:\n  winget [5.0]\n"
	want := driver.UpdateList{Updates: []driver.Update{{Ref: "Example.Player", Name: "Example Player", Version: "4.0", Available: "5.0", Held: true}}}
	for winget, message := range map[string]string{"until 1.30.320": nothingFound, "after it": ""} {
		t.Run(winget, func(t *testing.T) {
			var calls []string
			got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: message + pinned}, listArgs: {stdout: message + pinsHidden}}, &calls).ListUpdates(context.Background())
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("list = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

// The columns are as wide as the window. In a narrow one, Winget cuts the widest columns.
func TestOffered_ReadsOnlyACertainVersion(t *testing.T) {
	notes := driver.Update{Ref: "Example.Notes", Version: "2.5.0"}
	spaced := driver.Update{Ref: "Example.Notes", Version: "2.5 SP1"}
	for name, tc := range map[string]struct {
		app   driver.Update
		table string
		want  string
	}{
		"with the source":              {notes, "Example Notes Example.Notes 2.5.0 2.6.0 winget\n", "2.6.0"},
		"behind a progress bar":        {notes, "   - \r   \\ \rExample Notes Example.Notes 2.5.0 2.6.0\r\n", "2.6.0"},
		"the version is in the name":   {notes, "Example Notes 2.5.0 Example.Notes 2.5.0 2.6.0\n", "2.6.0"},
		"versions of two words":        {spaced, "Example Notes Example.Notes 2.5 SP1 2.5 SP2 winget\n", "2.5 SP2"},
		"a longer ID":                  {notes, "Example Notes Beta Example.Notes.Beta 2.5.0 2.6.0\n", ""},
		"another installed version":    {notes, "Example Notes Example.Notes 2.5.1 2.6.0\n", ""},
		"a cut name and a cut ID":      {notes, "Example… Example.No… 2.5.0 2.6.0\n", "2.6.0"},
		"the cut ID of another app":    {notes, "Example Paint Example.Pa… 2.5.0 2.6.0\n", ""},
		"cut IDs of apps that differ":  {notes, "Notes Example.No… 2.5.0 2.6.0\nNotes Beta Example.No… 2.5.0 2.7.0\n", ""},
		"a cut version":                {notes, "Notes Example.Notes 2.5.0 2026.1234…\n", ""},
		"a cut version and a source":   {notes, "Notes Example.Notes 2.5.0 2026.1234… winget\n", ""},
		"cut IDs with the same update": {notes, "Notes Example.No… 2.5.0 2.6.0\nNotes Beta Example.No… 2.5.0 2.6.0\n", "2.6.0"},
		"no version but the source":    {notes, "Example Notes Example.Notes 2.5.0 winget\n", ""},
		"no row":                       {notes, nothingFound, ""},
	} {
		if got := offered(tc.table, tc.app); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// Lists in the form that Winget 1.30.320 writes on a Korean and on a Japanese computer, with invented
// apps. The Korean label of the entry has no colon, an ARM computer writes "Arm64", and a Store app has
// no publisher.
func TestParseUpgrades_ListsInOtherLanguages(t *testing.T) {
	for name, want := range map[string]struct {
		apps, listed int
		entry        string
	}{
		"updates-korean.txt":       {4, 3, `ARP\Machine\X64\{11111111-1111-4222-8333-111111111111}`},
		"updates-japanese-arm.txt": {3, 2, `ARP\Machine\Arm64\Example Notes++`},
	} {
		apps, _, err := parseUpgrades(testOutput(t, name))
		if err != nil {
			t.Fatal(err)
		}
		listed, found := 0, false
		for _, app := range apps {
			if app.Listed != "" {
				listed++
			}
			found = found || app.Listed == want.entry
			if app.Ref == "" || app.Version == "" || app.Available == "" {
				t.Errorf("%s: %+v", name, app)
			}
		}
		if len(apps) != want.apps || listed != want.listed || !found {
			t.Errorf("%s: %d apps, %d entries, %s: %v", name, len(apps), listed, want.entry, found)
		}
	}
}

func TestListUpdates_NoUpdatesIsAnAnswer(t *testing.T) {
	var calls []string
	got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: "   - \r   \\ \r" + nothingFound}}, &calls).ListUpdates(context.Background())
	if err != nil || len(got.Updates)+len(got.NotChecked) != 0 || len(calls) != 1 {
		t.Fatalf("list = %+v, %v after %d calls; want an empty list after one", got, err, len(calls))
	}
}

// Winget ends with 0 when it is offline or prints something that the engine does not know. None of
// these may read as "no updates", and a part of a list may not read as the whole.
func TestListUpdates_ADoubtfulListIsNoAnswer(t *testing.T) {
	oneApp := "Example Notes [Example.Notes]\nVersion: 2.5.0\nAvailable Upgrades:\n  winget [2.6.0]\n1 upgrades available.\n"
	for name, tc := range map[string]struct {
		withPins, withoutPins string
		want                  error
	}{
		"offline, nothing found": {"Failed in attempting to update the source: winget\n" + nothingFound, "", driver.ErrUpdatesUnreachable},
		"offline, old list":      {"Failed in attempting to update the source: winget\n" + oneApp, "", driver.ErrUpdatesUnreachable},
		"offline, second call":   {oneApp, "Failed when searching source; results will not be included: winget\n" + nothingFound, driver.ErrUpdatesUnreachable},
		"no output":              {"", "", driver.ErrUpdatesUnreadable},
		"a table":                {"Name          Id            Version Available\n---------------------------------------------\nExample Notes Example.Notes 2.5.0   2.6.0\n", "", driver.ErrUpdatesUnreadable},
		"cut inside an app":      {"Example Notes [Example.Notes]", "", driver.ErrUpdatesUnreadable},
		"no version line":        {"Example Notes [Example.Notes]\n  winget [2.6.0]\n", "", driver.ErrUpdatesUnreadable},
		"a broken ID":            {strings.ReplaceAll(oneApp, "[Example.Notes]", "[Example.No…]"), strings.ReplaceAll(oneApp, "[Example.Notes]", "[Example.No…]"), driver.ErrUpdatesUnreadable},
		"an app gone, no pins":   {oneApp, nothingFound, driver.ErrUpdatesUnreadable},
		"no app and no message":  {"\n1 upgrades available.\n\nSomething else.\n", "", driver.ErrUpdatesUnreadable},
		"a message too many":     {pinsHidden + nothingFound + nothingFound, "", driver.ErrUpdatesUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: tc.withPins}, listArgs: {stdout: tc.withoutPins}, tableArgs: {stdout: tableWithoutPins}}, &calls).ListUpdates(context.Background())
			if !errors.Is(err, tc.want) || len(got.Updates)+len(got.NotChecked) != 0 {
				t.Fatalf("list = %+v, %v; want no list and %v", got, err, tc.want)
			}
		})
	}
}

// Without the plain table, the list would name the newest version for an app that a pin holds below it.
func TestListUpdates_AFailedThirdCallIsNoAnswer(t *testing.T) {
	list := "Example Notes [Example.Notes]\nVersion: 2.5.0\nAvailable Upgrades:\n  winget [2.6.0]\n1 upgrades available.\n"
	var calls []string
	got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: list}, listArgs: {stdout: list}, tableArgs: {exitCode: 1}}, &calls).ListUpdates(context.Background())
	if err == nil || len(got.Updates)+len(got.NotChecked) != 0 || len(calls) != 3 {
		t.Fatalf("list = %+v, %v after %d calls; want an error after three", got, err, len(calls))
	}
}

// Winget numbers the apps of each part of its list. Both calls can lose the same app, so the second list
// does not help.
func TestListUpdates_AListWithAGapIsNoAnswer(t *testing.T) {
	for _, tc := range []struct {
		numbers string
		whole   bool
	}{
		{"1/3 2/3 3/3", true}, {"1/3 2/3 3/3 1/2 2/2", true},
		{"2/3 3/3", false}, {"1/3 3/3", false}, {"1/3 2/3", false}, {"1/3", false},
		{"1/3 2/2", false}, {"1/3 1/2 2/2", false}, {"1/3 2/3 1/2 2/2", false}, {"1/3 2/3 3/3 2/2", false}, {"1/3 2/3 3/4 4/4", false},
	} {
		var calls []string
		list := numbered(strings.Fields(tc.numbers)...)
		got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: list}, listArgs: {stdout: list}, tableArgs: {stdout: tableWithoutPins}}, &calls).ListUpdates(context.Background())
		if tc.whole && (err != nil || len(got.Updates) != len(strings.Fields(tc.numbers))) || !tc.whole && !errors.Is(err, driver.ErrUpdatesUnreadable) {
			t.Errorf("%s: %d updates, %v", tc.numbers, len(got.Updates), err)
		}
	}
}

// The numbers of a list can be right although its last app is cut.
func TestListUpdates_AListThatEndsInAnAppIsNoAnswer(t *testing.T) {
	cut := numbered("1/2") + "\n(2/2) Example Paint [Example.Paint]"
	_, err := scripted(t, map[string]answer{withPinsArgs: {stdout: cut}}, new([]string)).ListUpdates(context.Background())
	if !errors.Is(err, driver.ErrUpdatesUnreadable) {
		t.Errorf("error = %v", err)
	}
}

// numbered is a list in which the apps have these numbers.
func numbered(numbers ...string) string {
	var list strings.Builder
	for i, number := range numbers {
		fmt.Fprintf(&list, "(%s) Example %d [Example.App%d]\nVersion: 1.0\nAvailable Upgrades:\n  winget [1.1]\n", number, i, i)
	}
	return list.String() + "3 upgrades available.\n"
}

// Winget finds an installed app on every computer. When it finds none, another program keeps its data
// busy, or the data cannot be read. That is not the same as no updates.
func TestAskAgain_NoInstalledAppIsNoAnswer(t *testing.T) {
	defer func(was time.Duration) { retryDelay = was }(retryDelay)
	retryDelay = 0
	type reply struct {
		out string
		err error
	}
	busy, unreachable, broken := reply{nothingFound, exitError(0x8A150014)}, reply{"", exitError(0x8A150045)}, errors.New("no such program")
	for name, tc := range map[string]struct {
		replies []reply
		want    string
		err     error
	}{
		"the second try helps": {[]reply{busy, {"a list", nil}}, "a list", nil},
		"never":                {[]reply{busy, busy}, "", driver.ErrUpdatesUnreadable},
		"then another failure": {[]reply{busy, unreachable}, "", driver.ErrUpdatesUnreachable},
		"an answer":            {[]reply{{"a list", nil}}, "a list", nil},
		"another failure":      {[]reply{unreachable}, "", driver.ErrUpdatesUnreachable},
		"no program":           {[]reply{{"", broken}}, "", broken},
	} {
		asked := 0
		out, err := askAgain(context.Background(), func() (string, error) {
			r := tc.replies[asked]
			asked++
			return r.out, r.err
		})
		if out != tc.want || !errors.Is(err, tc.err) || asked != len(tc.replies) {
			t.Errorf("%s: %q, %v after %d calls; want %q, %v after %d", name, out, err, asked, tc.want, tc.err, len(tc.replies))
		}
	}

	retryDelay = time.Hour
	ctx, stop := context.WithCancel(context.Background())
	if _, err := askAgain(ctx, func() (string, error) { stop(); return "", errNoInstalledApp }); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped before the second try: %v", err)
	}
}

// The numbers are those of AppInstallerErrors.h. Go gives them without a sign. Linux keeps only
// eight bits of an exit code, so the test asks the function and not a process.
func TestExitError_NamesTheReason(t *testing.T) {
	for code, want := range map[int]error{
		0:          nil,
		0x8A150014: driver.ErrUpdatesUnreadable, // no installed app at all, so Winget did not read them
		0x8A150019: driver.ErrUpdatesNeedAdministrator,
		0x8A150045: driver.ErrUpdatesUnreachable,
		0x8A15004B: driver.ErrUpdatesUnreachable,
		0x8A15000F: driver.ErrUpdatesUnreachable, // real, without a network and without a copy of the source
		0x80072EE7: driver.ErrUpdatesUnreachable, // real, the name of the server is not found
		0x8A150046: driver.ErrUpdatesNeedPersonalAnswer,
	} {
		if err := exitError(code); !errors.Is(err, want) {
			t.Errorf("exitError(%#x) = %v, want %v", code, err, want)
		}
	}
	// A Winget before 1.28 does not know --details and ends with this code.
	if err := exitError(0x8A150002); err == nil {
		t.Error("an unknown option reads as an answer")
	}
	var calls []string
	if _, err := scripted(t, map[string]answer{withPinsArgs: {exitCode: 2, stdout: nothingFound}}, &calls).ListUpdates(context.Background()); err == nil {
		t.Error("a failed call reads as no updates")
	}
}
