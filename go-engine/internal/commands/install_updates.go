// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
)

// InstallUpdatesFlags holds the parsed flags of the install-updates command.
type InstallUpdatesFlags struct {
	From   string // the file with the updates that the person saw
	Only   string // source:ref, with commas
	DryRun bool
	// StopFile ends the run before its next app when somebody creates it.
	StopFile string
	Events   string
}

// InstallUpdatesResult is the data of `install-updates`.
type InstallUpdatesResult struct {
	DryRun     bool                  `json:"dryRun"`
	Stopped    bool                  `json:"stopped"`
	Permission PermissionQuestions   `json:"permission"`
	Summary    InstallUpdatesSummary `json:"summary"`
	Apps       []UpdatedApp          `json:"apps"`
	// Absent in a dry run and without a save. Empty when the run brought no other app up to date.
	AlsoChanged []ChangedVersion `json:"alsoChanged,omitzero"`
	Save        *RunSave         `json:"save,omitempty"`
}

// ChangedVersion is an app outside the file whose recorded version a run brought up to date.
type ChangedVersion struct {
	AppName
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// PermissionQuestions has one entry for each window that the system can open.
type PermissionQuestions struct {
	Asks []PermissionAsk `json:"asks"`
}

// PermissionAsk is one window of the system that asks the person for permission.
type PermissionAsk struct {
	Number  int       `json:"number"`
	Certain bool      `json:"certain"` // false: the window can also stay away
	Apps    []AppName `json:"apps"`
	Answer  string    `json:"answer,omitempty"` // only after a run
}

// AppName names an app in the words of `scan` and `updates`.
type AppName struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
}

// InstallUpdatesSummary counts the apps. All numbers after Total add up to it.
type InstallUpdatesSummary struct {
	Total      int `json:"total"`
	ToUpdate   int `json:"toUpdate"`
	Updated    int `json:"updated"`
	Present    int `json:"present"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
	NotStarted int `json:"notStarted"`
}

// UpdatedApp is what a run did with one app, or in a dry run what it would do.
type UpdatedApp struct {
	Source           string `json:"source"`
	Ref              string `json:"ref"`
	Name             string `json:"name,omitempty"`
	Version          string `json:"version"`
	Available        string `json:"available,omitempty"`
	Newest           bool   `json:"newest,omitempty"` // the run takes the newest version of the source
	InstalledVersion string `json:"installedVersion,omitempty"`
	Status           string `json:"status"`
	Reason           string `json:"reason,omitempty"`
	Message          string `json:"message,omitempty"`
	Permission       string `json:"permission"`
	Ask              int    `json:"ask,omitempty"`  // the number of the window that covers the app
	Open             *bool  `json:"open,omitempty"` // absent when nobody knows the program of the app
	RebootRequired   bool   `json:"rebootRequired,omitempty"`
	// NewVersionPresent says of a row that is not updated that a new version is there now.
	NewVersionPresent bool  `json:"newVersionPresent,omitempty"`
	InSave            *bool `json:"inSave,omitempty"` // whether the newest save has this app with InstalledVersion
	// CheckApp says of a row that is not updated that the package manager had begun to change the app, so the app can
	// be missing or not whole.
	CheckApp bool `json:"checkApp,omitempty"`
	CanRetry bool `json:"canRetry"`
}

// RunSave says what a run did with the save of this computer.
type RunSave struct {
	Status     string   `json:"status"`
	ID         string   `json:"id,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Likenesses []string `json:"likenesses,omitempty"`
}

const updateToDo = "to_update"

// RunInstallUpdates installs the updates that the person saw, or says with DryRun what a run would do.
func RunInstallUpdates(flags InstallUpdatesFlags) (interface{}, *envelope.Error) {
	rows, err := readSeenUpdates(flags.From, flags.Only)
	if err != nil {
		return nil, err
	}
	if !flags.DryRun {
		return installSeenUpdates(rows, flags)
	}
	if busy := installerInTheWay(); busy != nil {
		return nil, busy // as the run would
	}
	facts, err := readUpdateFacts(context.Background(), rows)
	if err != nil {
		return nil, err
	}
	result := InstallUpdatesResult{DryRun: true}
	result.Apps, result.Permission.Asks = facts.planUpdates(rows)
	for i := range result.Apps {
		result.Apps[i].seeNewVersion(false)
	}
	if !facts.hasSave {
		result.Save = &RunSave{Status: "no_save"}
	}
	result.Summary = countUpdatedApps(result.Apps)

	emitter := events.NewEmitter(buildRunID("install-updates"), flags.Events == "jsonl")
	emitter.EmitPhase("install-updates")
	for _, app := range result.Apps {
		emitUpdatedApp(emitter, app)
	}
	emitUpdateSummary(emitter, result.Summary)
	return result, nil
}

func emitUpdateSummary(emitter *events.Emitter, s InstallUpdatesSummary) {
	emitter.EmitSummary("install-updates", s.Total, s.ToUpdate+s.Updated+s.Present, s.Skipped+s.NotStarted, s.Failed)
}

// emitUpdatedApp says of an app what its row in the answer says, also that a restart is needed.
func emitUpdatedApp(emitter *events.Emitter, app UpdatedApp) {
	emitter.EmitUpdate(app.Ref, app.Source, app.Status, app.Reason, app.Message, app.Name, app.RebootRequired, app.NewVersionPresent, app.CheckApp)
}

func countUpdatedApps(apps []UpdatedApp) InstallUpdatesSummary {
	summary := InstallUpdatesSummary{Total: len(apps)}
	for _, app := range apps {
		switch app.Status {
		case updateToDo:
			summary.ToUpdate++
		case driver.StatusUpdated:
			summary.Updated++
		case driver.StatusPresent:
			summary.Present++
		case driver.StatusSkipped:
			summary.Skipped++
		case driver.StatusFailed:
			summary.Failed++
		default:
			summary.NotStarted++
		}
	}
	return summary
}
