// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

func dueNames(t *testing.T) (names []string) {
	t.Helper()
	due, err := dueRestarts()
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range due {
		names = append(names, strings.TrimSpace(app.Source+" "+app.Ref+" "+app.Reason))
	}
	return names
}

// restarting makes the update of an app end with a wish for a restart.
func restarting(u *updater) func(driver.UpdateRequest) (driver.UpdateResult, error) {
	return func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		result, err := u.works(request, nil)
		result.RebootRequired = true
		return result, err
	}
}

func TestRestartDue_FromTheUpdateToTheRestart(t *testing.T) {
	c := live(t, nil)
	c.winget.update["Example.Notes"] = restarting(c.winget)
	c.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
		if got := dueNames(t); !slices.Equal(got, []string{"winget Example.Notes"}) {
			t.Errorf("before the next app, the record has %q", got)
		}
		// Winget wants a restart first. Nothing was installed, so nothing waits for it.
		return c.winget.answers(driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonRebootRequired, Version: "3.1"})(request)
	}
	notesFirst := notes(func(u *AvailableUpdate) { u.Listed.ID = "" })
	result, _, _ := liveRun(t, InstallUpdatesFlags{}, notesFirst, paint)
	if !result.Apps[0].RebootRequired || result.Apps[0].Status != "updated" || result.Apps[1].Reason != "reboot_required" || result.Apps[1].RebootRequired {
		t.Fatalf("rows = %+v", result.Apps)
	}
	due, err := dueRestarts()
	if err != nil || len(due) != 1 || due[0].Ref != "Example.Notes" || due[0].Name != "Example Notes" || due[0].Reason != "" {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if since, err := time.Parse(time.RFC3339, due[0].Since); err != nil || time.Since(since) > time.Minute || since.After(time.Now()) {
		t.Errorf("since = %q", due[0].Since)
	}

	// Another update of this app must wait, and one of another app not.
	newer := notes(func(u *AvailableUpdate) { u.Version, u.Available = "2.6.0", "2.7.0" })
	for _, dry := range []bool{true, false} {
		c.winget.started = nil
		result, _, _ = liveRun(t, InstallUpdatesFlags{DryRun: dry}, newer, mixer)
		at := slices.IndexFunc(result.Apps, func(app UpdatedApp) bool { return app.Ref == "Example.Notes" })
		row := result.Apps[at]
		if row.Status != "failed" || row.Reason != "reboot_required" || !row.CanRetry || row.Message != "Example Notes waits for a restart. Choose Restart in Windows; switching off and on is not enough." || row.RebootRequired {
			t.Errorf("dry run %v: %+v", dry, row)
		}
		if slices.ContainsFunc(c.winget.started, func(line string) bool { return strings.HasPrefix(line, "Example.Notes") }) || !dry && len(c.winget.started) != 1 {
			t.Errorf("dry run %v started %q", dry, c.winget.started)
		}
	}
	// The same file as before finds the offered version, and there is nothing to do.
	result, _, _ = liveRun(t, InstallUpdatesFlags{}, notes(nil))
	if got := showRows(result); !slices.Equal(got, []string{"Example.Notes present already_current 2.6.0 false"}) {
		t.Errorf("the same file says %q", got)
	}

	c.programs.started = time.Now().Add(time.Second)
	if got := dueNames(t); len(got) != 0 {
		t.Errorf("after the restart: %q", got)
	}
	c.winget.update["Example.Notes"] = nil
	result, _, _ = liveRun(t, InstallUpdatesFlags{}, newer)
	if got := showRows(result); !slices.Equal(got, []string{"Example.Notes updated 2.7.0 false"}) {
		t.Errorf("after the restart the row is %q", got)
	}
}

func TestRestartDue_AChocolateyApp(t *testing.T) {
	c := live(t, nil)
	c.choco.update["example-tool"] = restarting(c.choco)
	if _, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, tool(nil)); cmdErr != nil {
		t.Fatal(cmdErr)
	}
	result := dryRun(t, tool(nil), app("chocolatey", "example-other", "1", "2"))
	if got := showRows(result)[0]; got != "example-tool present already_current false" {
		t.Errorf("the same file: %q", got)
	}
	result = dryRun(t, tool(func(u *AvailableUpdate) { u.Version, u.Available = "1.5.0", "1.6.0" }))
	if got := showRows(result)[0]; got != "example-tool failed reboot_required true" {
		t.Errorf("a newer version: %q", got)
	}
}

func TestRestartDue_WhatTheRecordSays(t *testing.T) {
	record := func(since time.Time) string {
		return fmt.Sprintf(`{"schemaVersion":1,"apps":[{"source":"winget","ref":"Example.Notes","name":"Example Notes","since":%q}]}`, since.UTC().Format(time.RFC3339))
	}
	hourAgo := time.Now().Add(-time.Hour)
	for name, test := range map[string]struct {
		file    string
		change  func(*programs)
		want    string // of restartDue in scan
		blocked bool
	}{
		"no record":                 {"", nil, `[]`, false},
		"no restart since":          {record(hourAgo), func(p *programs) { p.started = hourAgo.Add(-time.Hour) }, "one", true},
		"a restart since":           {record(hourAgo), func(p *programs) { p.started = hourAgo.Add(time.Minute) }, `[]`, false},
		"the start time is unknown": {record(hourAgo), func(p *programs) { p.noStart = true }, "start_time_unknown", false},
		"a time in the future":      {record(time.Now().Add(time.Hour)), nil, `[]`, false},
		"damaged":                   {`{"schemaVersion":1,"apps":[`, nil, "absent", false},
		"an app without a name":     {`{"schemaVersion":1,"apps":[{"source":"winget","since":"2021-05-04T15:00:03Z"}]}`, nil, "absent", false},
		"of a newer engine":         {`{"schemaVersion":2,"apps":[]}`, nil, "absent", false},
	} {
		t.Run(name, func(t *testing.T) {
			c := live(t, nil)
			recordWindows(t, nil)
			if test.file != "" {
				if err := os.MkdirAll(filepath.Dir(restartRecordPath()), 0o755); err != nil {
					t.Fatal(err)
				}
				write(t, restartRecordPath(), test.file)
			}
			if test.change != nil {
				test.change(c.programs)
			}
			var answer map[string]json.RawMessage
			emptyCatalog(func() { _ = json.Unmarshal([]byte(scan(t, ScanFlags{}).raw), &answer) })
			got, there := answer["restartDue"]
			switch {
			case test.want == "absent":
				if there {
					t.Errorf("restartDue = %s, and nobody can read the record", got)
				}
			case test.want == "one":
				if !strings.Contains(string(got), `"ref":"Example.Notes"`) || strings.Contains(string(got), "reason") {
					t.Errorf("restartDue = %s", got)
				}
			case !strings.Contains(string(got), test.want):
				t.Errorf("restartDue = %s, want %s", got, test.want)
			}
			result := dryRun(t, notes(nil))
			if blocked := result.Apps[0].Reason == "reboot_required"; blocked != test.blocked {
				t.Errorf("the row is %+v", result.Apps[0])
			}
			// A record that nobody can read is replaced, and an old entry goes.
			c.winget.update["Example.Paint"] = restarting(c.winget)
			if _, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, paint); cmdErr != nil {
				t.Fatal(cmdErr)
			}
			record, err := readRestartRecord()
			want := 1
			if test.blocked || c.programs.noStart {
				want = 2
			}
			if err != nil || len(record.Apps) != want || record.Apps[want-1].Ref != "Example.Paint" {
				t.Errorf("the record has %+v, %v; want %d apps", record, err, want)
			}
		})
	}
}

// The update is done, whatever happens to the record.
func TestRestartDue_ARecordThatCannotBeWritten(t *testing.T) {
	c := live(t, nil)
	c.winget.update["Example.Notes"] = restarting(c.winget)
	if err := os.MkdirAll(filepath.Join(restartRecordPath(), "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, _, cmdErr := liveRun(t, InstallUpdatesFlags{}, notes(nil), paint)
	if cmdErr != (*envelope.Error)(nil) || result.Summary.Updated != 2 || !result.Apps[slices.IndexFunc(result.Apps, func(a UpdatedApp) bool { return a.Ref == "Example.Notes" })].RebootRequired {
		t.Errorf("result = %+v, %+v", result, cmdErr)
	}
}
