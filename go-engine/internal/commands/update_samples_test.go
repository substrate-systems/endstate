// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// The samples of the change update-apps-and-keep-the-save-current are the data that the screens
// are built with. This test reads them strictly. Run it with -count=1: Go keeps an old result when
// only a file outside its module changed. A slice that adds the real type of an answer puts it in
// the place of the sample type here, so that both stay the same.

type sampleFile struct {
	About string       `json:"about"`
	OS    string       `json:"os"`
	Steps []sampleStep `json:"steps"`
}

type sampleStep struct {
	Command string            `json:"command"`
	Note    string            `json:"note"`
	From    *sampleFrom       `json:"from"` // what the file of --from holds
	Events  []json.RawMessage `json:"events"`
	Answer  struct {
		SchemaVersion string          `json:"schemaVersion"`
		CLIVersion    string          `json:"cliVersion"`
		Command       string          `json:"command"`
		RunID         string          `json:"runId"`
		TimestampUTC  string          `json:"timestampUtc"`
		Success       bool            `json:"success"`
		Data          json.RawMessage `json:"data"`
		Error         *struct {
			Code        string `json:"code"`
			Message     string `json:"message"`
			Remediation string `json:"remediation"`
			Detail      struct {
				sampleApp
				Name  string `json:"name"`
				Since string `json:"since"`
			} `json:"detail"`
		} `json:"error"`
	} `json:"answer"`
}

type sampleFrom struct {
	Updates []AvailableUpdate `json:"updates"`
}

type sampleApp struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
}

type sampleChange struct {
	sampleApp
	Name   string `json:"name"`
	Change string `json:"change"`
	From   string `json:"from"`
	To     string `json:"to"`
}

type sampleDaily struct {
	Registered bool   `json:"registered"`
	Interval   string `json:"interval"`
	Reason     string `json:"reason"`
	Remedy     string `json:"remedy"`
}

type sampleEvent struct {
	Version        int     `json:"version"`
	RunID          string  `json:"runId"`
	Timestamp      string  `json:"timestamp"`
	Event          string  `json:"event"`
	Phase          string  `json:"phase"`
	For            string  `json:"for"`
	Ask            int     `json:"ask"`
	Since          string  `json:"since"`
	ID             string  `json:"id"`
	Driver         string  `json:"driver"`
	Name           string  `json:"name"`
	Status         string  `json:"status"`
	Reason         *string `json:"reason"`
	Message        string  `json:"message"`
	RebootRequired bool    `json:"rebootRequired"`
	NewVersion     bool    `json:"newVersionPresent"`
	Total          int     `json:"total"`
	Success        int     `json:"success"`
	Skipped        int     `json:"skipped"`
	Failed         int     `json:"failed"`
	Items          []struct {
		ID     string `json:"id"`
		Driver string `json:"driver"`
	} `json:"items"`
}

func TestSamplesOfUpdatingAndSaving(t *testing.T) {
	changes := filepath.Join("..", "..", "..", "openspec", "changes")
	const change = "update-apps-and-keep-the-save-current"
	files, _ := filepath.Glob(filepath.Join(changes, change, "samples", "*.json"))
	archived, _ := filepath.Glob(filepath.Join(changes, "archive", "*"+change, "samples", "*.json"))
	if files = append(files, archived...); len(files) < 29 {
		t.Fatalf("found only %d samples", len(files))
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			sample := readSample[sampleFile](t, data)
			if sample.About == "" || sample.OS != "windows" && sample.OS != "linux" || len(sample.Steps) == 0 {
				t.Fatal("a sample needs about, os and steps")
			}
			for _, step := range sample.Steps {
				checkSampleStep(t, step)
			}
		})
	}
}

func checkSampleStep(t *testing.T, step sampleStep) {
	t.Helper()
	answer := step.Answer
	if !strings.HasPrefix(step.Command, "endstate "+answer.Command) || !strings.HasPrefix(answer.RunID, answer.Command+"-") {
		t.Errorf("%q has the answer of %q with the run %q", step.Command, answer.Command, answer.RunID)
	}
	if answer.Success != (answer.Error == nil) {
		t.Errorf("%q: success and error do not fit", step.Command)
	}
	if !answer.Success {
		for _, line := range step.Events {
			readSample[sampleEvent](t, line)
		}
		if (answer.Error.Code == "INSTALLER_RUNNING") != (answer.Error.Detail.Ref != "" && answer.Error.Detail.Since != "") {
			t.Errorf("%q: the error does not name what is in the way", step.Command)
		}
		if detail := answer.Error.Detail; answer.Error.Code == "INSTALLER_RUNNING" {
			engine := (&installerFile{Source: detail.Source, Ref: detail.Ref, Name: detail.Name}).failure()
			if answer.Error.Message != engine.Message || answer.Error.Remediation != engine.Remediation {
				t.Errorf("%q says %+v, and the engine %+v", step.Command, answer.Error, engine)
			}
		}
		return
	}
	words := strings.Fields(step.Command)
	switch answer.Command + " " + words[min(2, len(words)-1)] {
	case "install-updates --from":
		checkSampleRun(t, step)
		return
	case "saves list":
		checkSampleSaves(t, readSample[SavesList](t, answer.Data))
	case "saves keep":
		if kept := readSample[SavesKeep](t, answer.Data).Kept; kept.Status != "saved" || kept.ID == "" {
			t.Errorf("%q: %+v", step.Command, kept)
		}
	case "saves refresh":
		checkSampleLook(t, readSample[SavesRefresh](t, answer.Data))
	case "saves undo":
		if undo := readSample[SavesUndo](t, answer.Data); undo.DryRun != slices.Contains(words, "--dry-run") || undo.Undone.ID == undo.Newest.ID {
			t.Errorf("%q: %+v", step.Command, undo)
		}
	case "scan --json": // the answer of another change, which has its own test
		scan := readSample[ScanResult](t, answer.Data)
		if cut := scan.Interrupted; cut != nil && (cut.Source == "" || cut.Ref == "" || cut.Since == "") {
			t.Errorf("%q: interrupted has %+v", step.Command, cut)
		}
		for _, due := range scan.RestartDue {
			if due.Source == "" || due.Ref == "" || due.Since == "" || due.Reason != "" && due.Reason != startTimeUnknown {
				t.Errorf("%q: restartDue has %+v", step.Command, due)
			}
		}
	case "schedule set":
		readSample[struct {
			SaveChanges bool        `json:"saveChanges"`
			Daily       sampleDaily `json:"daily"`
		}](t, answer.Data)
	case "schedule run":
		readSample[struct {
			ScheduleRunData
			Save RunSave `json:"save"`
		}](t, answer.Data)
	case "schedule status":
		readSample[struct {
			ScheduleStatusData
			SaveChanges bool        `json:"saveChanges"`
			Daily       sampleDaily `json:"daily"`
			LastRun     struct {
				schedule.LastRun
				Save RunSave `json:"save"`
			} `json:"lastRun"`
		}](t, answer.Data)
	case "capture --out":
		readSample[CaptureResult](t, answer.Data)
	case "updates --json":
		result := readSample[UpdatesResult](t, answer.Data)
		notHeld := slices.DeleteFunc(slices.Clone(result.Updates), func(u AvailableUpdate) bool { return u.Held })
		if result.Count != len(notHeld) {
			t.Errorf("%q: count is %d, and %d updates are not held", step.Command, result.Count, len(notHeld))
		}
	case "capabilities --json":
		result := readSample[CapabilitiesData](t, answer.Data)
		if _, there := result.Commands["install-updates"]; there {
			t.Error("the older engine has the new command")
		}
	default:
		t.Errorf("no type for the answer of %q", step.Command)
	}
	if step.Events != nil {
		t.Errorf("%q sends no events", step.Command)
	}
}

// checkSampleRun checks that a run names only apps of its file, that its numbers add up, and that
// the events end with the results of the answer.
func checkSampleRun(t *testing.T, step sampleStep) {
	t.Helper()
	result := readSample[InstallUpdatesResult](t, step.Answer.Data)
	if step.From == nil || result.DryRun != strings.Contains(step.Command, "--dry-run") {
		t.Fatalf("%q: from or dryRun does not fit", step.Command)
	}
	for _, app := range result.Apps {
		same, goos := app, map[bool]string{true: "linux", false: "windows"}[app.Source == "flatpak"]
		same.finish(driver.UpdateResult{Status: app.Status, Reason: app.Reason, Version: app.InstalledVersion, RebootRequired: app.RebootRequired}, []string{app.Version}, goos)
		if app.Status != updateToDo && app.Message != same.Message {
			t.Errorf("%q: %s says %q, and the engine %q", step.Command, app.Ref, app.Message, same.Message)
		}
	}
	order := []string{"needed", "unknown", "not_needed"}
	if !slices.IsSortedFunc(result.Apps, func(a, b UpdatedApp) int {
		return slices.Index(order, a.Permission) - slices.Index(order, b.Permission)
	}) {
		t.Errorf("%q: the rows are not in the order of the run", step.Command)
	}
	withSave := !result.DryRun && result.Save.Status != "no_save"
	if (result.AlsoChanged != nil) != withSave {
		t.Errorf("%q: alsoChanged is %v", step.Command, result.AlsoChanged)
	}
	for _, other := range result.AlsoChanged {
		if other.Name == "" || other.From == other.To || slices.ContainsFunc(result.Apps, func(a UpdatedApp) bool { return a.Source == other.Source && a.Ref == other.Ref }) {
			t.Errorf("%q: alsoChanged has %+v", step.Command, other)
		}
	}
	count := map[string]int{}
	ended := map[sampleApp]string{}
	for _, app := range result.Apps {
		if !slices.ContainsFunc(step.From.Updates, func(u AvailableUpdate) bool {
			return u.Source == app.Source && u.Ref == app.Ref && u.Version == app.Version && u.Available == app.Available
		}) {
			t.Errorf("%s was not in the file", app.Ref)
		}
		if app.Permission == "" {
			t.Errorf("%s has no permission", app.Ref)
		}
		if (app.InSave != nil) != (withSave && app.InstalledVersion != "") {
			t.Errorf("%s has inSave %v", app.Ref, app.InSave)
		}
		if app.Status == updateToDo && app.Open == nil && !strings.Contains(app.Message, "Save your work") {
			t.Errorf("%s can be open, and nobody says so", app.Ref)
		}
		if app.Status == "failed" && app.NewVersionPresent && app.CanRetry {
			t.Errorf("%s has a new version and canRetry", app.Ref)
		}
		if there := app.InstalledVersion != "" && (app.Status == "failed" && app.InstalledVersion != app.Version || app.Status != "updated" && app.InstalledVersion == app.Available); app.NewVersionPresent != there {
			t.Errorf("%s has newVersionPresent %v", app.Ref, app.NewVersionPresent)
		}
		if app.Reason == "installer_closed" && app.Ask > 0 && result.Permission.Asks[app.Ask-1].Answer != "given" ||
			app.Reason == "version_not_read" && app.InstalledVersion != "" ||
			app.Reason == "closed_or_not_allowed" && (app.Ask == 0 || result.Permission.Asks[app.Ask-1].Answer != "unknown") {
			t.Errorf("%s: its row does not fit the reason %s", app.Ref, app.Reason)
		}
		if app.Ask > len(result.Permission.Asks) || app.Ask > 0 && !slices.Contains(result.Permission.Asks[app.Ask-1].Apps, AppName{app.Source, app.Ref}) {
			t.Errorf("%s is not in its ask", app.Ref)
		}
		count[app.Status]++
		ended[sampleApp{app.Source, app.Ref}] = fmt.Sprint(app.Status, " ", app.Reason, " restart ", app.RebootRequired, " new ", app.NewVersionPresent, " ", app.Message)
	}
	s := result.Summary
	want := []int{len(result.Apps), count["to_update"], count["updated"], count["present"], count["skipped"], count["failed"], count["not_started"]}
	if got := []int{s.Total, s.ToUpdate, s.Updated, s.Present, s.Skipped, s.Failed, s.NotStarted}; !slices.Equal(got, want) || s.Total != s.ToUpdate+s.Updated+s.Present+s.Skipped+s.Failed+s.NotStarted {
		t.Errorf("%q: the summary is %v, and the rows give %v", step.Command, got, want)
	}
	last := map[sampleApp]string{}
	runs := map[string]bool{}
	for i, line := range step.Events {
		event := readSample[sampleEvent](t, line)
		if event.Version != 1 || event.RunID == step.Answer.RunID || (i == 0) != (event.Event == "phase") || (i == len(step.Events)-1) != (event.Event == "summary") {
			t.Errorf("%q: event %d is out of place: %s", step.Command, i, line)
		}
		runs[event.RunID] = true
		if event.Event == "item" {
			reason := ""
			if event.Reason != nil {
				reason = *event.Reason
			}
			last[sampleApp{event.Driver, event.ID}] = fmt.Sprint(event.Status, " ", reason, " restart ", event.RebootRequired, " new ", event.NewVersion, " ", event.Message)
		}
		if event.Event == "summary" && (event.Total != s.Total || event.Success != s.ToUpdate+s.Updated+s.Present || event.Skipped != s.Skipped+s.NotStarted || event.Failed != s.Failed) {
			t.Errorf("%q: the summary of the events is another one: %s", step.Command, line)
		}
	}
	if len(runs) > 1 {
		t.Errorf("%q: the events have more than one run", step.Command)
	}
	for app, status := range ended {
		if last[app] != status {
			t.Errorf("%s ends as %q in the answer and as %q in the events", app.Ref, status, last[app])
		}
	}
}

func checkSampleSaves(t *testing.T, list SavesList) {
	t.Helper()
	current := slices.DeleteFunc(slices.Clone(list.History), func(s SavedState) bool { return !s.Current })
	if (list.Newest == nil) != (len(list.History) == 0) || len(current) > 1 || list.Newest != nil && (len(current) == 0 || current[0].ID != list.Newest.ID) {
		t.Error("newest is not the one current save")
	}
	if list.Settings != "by_hand" {
		t.Error("the answer does not say how settings are saved")
	}
	if list.LastLook != nil {
		if look := readSample[SavesRefresh](t, list.LastLook); look.Save != nil {
			t.Error("lastLook repeats a save")
		} else {
			look.Save = &SavedState{}
			checkSampleLook(t, look)
		}
	}
	for i, save := range list.History {
		before := slices.IndexFunc(list.History, func(s SavedState) bool { return s.ID == save.BasedOn })
		if save.BasedOn != "" && before <= i {
			t.Errorf("%s is based on %q, which is not older", save.ID, save.BasedOn)
		}
		kept := before > i && slices.ContainsFunc(list.History[before].Places, func(p SavePlace) bool { return p.Place == "this_computer" })
		if save.CanUndo != (save.Current && kept && save.Kind != saves.ByHand) || save.CanGoBack != (!save.Current && save.Kind == saves.ByHand && len(save.Places) > 0 && save.Places[0].Place == "this_computer") {
			t.Errorf("%s has canUndo %v and canGoBack %v", save.ID, save.CanUndo, save.CanGoBack)
		}
	}
}

func checkSampleLook(t *testing.T, look SavesRefresh) {
	t.Helper()
	if look.At.IsZero() || look.Status == refreshSaved && look.Save == nil || look.Status == refreshUnknown && len(look.Sources) > 0 {
		t.Errorf("a look with %+v", look)
	}
	asked := !slices.ContainsFunc(look.Sources, func(s ScanSource) bool { return s.Source == "winget" && s.Status != "succeeded" })
	for _, waits := range look.NotSaved {
		switch {
		case waits.Ref == "" || waits.Since.IsZero() || waits.Since.After(look.At):
			t.Errorf("a change without its app or its time: %+v", waits)
		case waits.Reason == keep.Gone && waits.Source == "winget" && look.LocalOnly && !waits.Since.Before(look.At):
			t.Errorf("a look without Winget says that %s is gone", waits.Ref)
		case waits.Reason == keep.NeedFullLook && asked && !look.LocalOnly:
			t.Errorf("a full look asks for one: %+v", waits)
		}
	}
}

// readSample reads one value and refuses a field that the type does not have.
func readSample[T any](t *testing.T, data []byte) (value T) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("%v in %.200s", err, data)
	}
	if _, err := decoder.Token(); err != io.EOF {
		t.Fatal("text after the value")
	}
	return value
}
