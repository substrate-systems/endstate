// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// NEVER COMPARED WITH A REAL RUN: no fixture in this file. They follow the source of Chocolatey
// 2.8.0 (nuget/NugetService.cs: GetOutdated, nuget/NugetList.cs, commands/ChocolateyOutdatedCommand.cs)
// and its tests in outdated.Tests.ps1. scripts/record-update-lists.ps1 prints the real output on
// Windows. All names are invented.

const outdatedArgs = "outdated --limit-output"

func listUpdates(exitCode int, stdout string) (driver.UpdateList, [][]string, error) {
	var calls [][]string
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		outdatedArgs: {exitCode: exitCode, stdout: strings.ReplaceAll(stdout, "\n", "\r\n")},
	}, &calls)}
	list, err := d.ListUpdates(context.Background())
	return list, calls, err
}

// A package that no source has comes with its installed version twice, like an app that is up to
// date. Nobody knows whether it has an update.
func TestListUpdates_SeparatesHeldAndUnknownPackages(t *testing.T) {
	want := driver.UpdateList{
		Updates: []driver.Update{
			{Ref: "example-tool", Version: "1.4.0", Available: "1.5.0"},
			{Ref: "example-held", Version: "2.0", Available: "2.1-beta", Held: true},
		},
		NotChecked: []driver.NotChecked{{Ref: "example-own", Reason: driver.UpdateNotOffered}},
	}
	rows := "example-tool|1.4.0|1.5.0|false\nexample-held|2.0|2.1-beta|true\nexample-own|3.0.0|3.0.0|false\n"
	for name, tc := range map[string]struct {
		exitCode int
		stdout   string
	}{
		"plain":                {0, rows},
		"enhanced exit codes":  {2, rows},
		"with headers":         {0, "Id|Version|AvailableVersion|Pinned\n" + rows},
		"with another message": {0, "[NuGet] An invented warning of the library.\n" + rows},
	} {
		t.Run(name, func(t *testing.T) {
			got, calls, err := listUpdates(tc.exitCode, tc.stdout)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("list = %+v, %v\nwant   %+v", got, err, want)
			}
			// Without --yes: with it, a password question waits for its time limit, not for nothing.
			if want := [][]string{{"choco", "outdated", "--limit-output"}}; !reflect.DeepEqual(calls, want) {
				t.Errorf("calls = %q, want %q", calls, want)
			}
		})
	}
}

func TestListUpdates_NoUpdatesIsAnAnswer(t *testing.T) {
	got, _, err := listUpdates(0, "")
	if err != nil || len(got.Updates)+len(got.NotChecked) != 0 {
		t.Fatalf("list = %+v, %v; want an empty list", got, err)
	}
}

// A message beside a row that names an update, or beside no row, does not make the list doubtful.
func TestListUpdates_AMessageBesideAnAnswer(t *testing.T) {
	const message = "A message of another program.\n"
	for name, tc := range map[string]struct {
		rows             string
		updates, skipped int
	}{
		"an update":  {"example-tool|1.4.0|1.5.0|false\nexample-kit|2.0|2.0|false\n", 1, 1},
		"no package": {"", 0, 0},
	} {
		got, _, err := listUpdates(0, message+tc.rows)
		if err != nil || len(got.Updates) != tc.updates || len(got.NotChecked) != tc.skipped {
			t.Errorf("%s: list = %+v, %v", name, got, err)
		}
	}
	// Without a message, a package that no source has is an answer.
	if got, _, err := listUpdates(0, "Id|Version|Version|Pinned\n\nexample-kit|2.0|2.0|false\n"); err != nil || len(got.NotChecked) != 1 {
		t.Errorf("no source has the package: %+v, %v", got, err)
	}
}

// Chocolatey ends with 0 when a source does not answer. Each package then looks like one that no
// source has.
func TestListUpdates_ADoubtfulListIsNoAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		exitCode int
		stdout   string
		want     error
	}{
		"source offline":      {0, "Unable to connect to source 'https://packages.example.org/api/v2/':\n The remote name could not be resolved.\nexample-tool|1.4.0|1.4.0|false\n", driver.ErrUpdatesUnreachable},
		"source offline, 1.x": {0, "Error retrieving packages from source 'https://packages.example.org/api/v2/':\n Could not connect to the feed.\nexample-tool|1.4.0|1.4.0|true\n", driver.ErrUpdatesUnreachable},
		"an unknown warning":  {0, "Something else went wrong with the source.\nexample-tool|1.4.0|1.4.0|false\nexample-kit|2.0|2.0|true\n", driver.ErrUpdatesUnreadable},
		"a column missing":    {0, "example-tool|1.4.0|1.5.0\n", driver.ErrUpdatesUnreadable},
		"another last word":   {0, "example-tool|1.4.0|1.5.0|maybe\n", driver.ErrUpdatesUnreadable},
		"a broken ID":         {0, "example-t\xc3|1.4.0|1.5.0|false\n", driver.ErrUpdatesUnreadable},
		"exit code of error":  {1, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			got, _, err := listUpdates(tc.exitCode, tc.stdout)
			if err == nil || !errors.Is(err, tc.want) && tc.want != nil || len(got.Updates)+len(got.NotChecked) != 0 {
				t.Fatalf("list = %+v, %v; want no list and %v", got, err, tc.want)
			}
		})
	}
}

// Without Chocolatey its apps are not "not answered": there is no such source on the computer.
func TestListUpdates_NotInstalled(t *testing.T) {
	d := newWithExecutableResolver(exec.Command, func() (string, error) { return "", ErrChocolateyNotAvailable })
	if _, err := d.ListUpdates(context.Background()); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want exec.ErrNotFound", err)
	}
}
