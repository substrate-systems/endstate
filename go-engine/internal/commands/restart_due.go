// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"
)

// DueRestart is an app whose new version works only after a restart of the computer.
type DueRestart struct {
	AppName
	Name   string `json:"name,omitempty"`
	Since  string `json:"since"`
	Reason string `json:"reason,omitempty"`
}

// startTimeUnknown says that the restart can have happened already.
const startTimeUnknown = "start_time_unknown"

func restartRecordPath() string { return fileBesideLock("restart-due.json") }

// restartRecord is on this computer and not in a save: it is about this computer, and it must
// survive a save that fails.
type restartRecord struct {
	SchemaVersion int               `json:"schemaVersion"`
	Apps          []recordedRestart `json:"apps"`
}

type recordedRestart struct {
	AppName
	Name  string    `json:"name,omitempty"`
	Since time.Time `json:"since"`
}

const restartRecordVersion = 1

func readRestartRecord() (restartRecord, error) {
	path := restartRecordPath()
	if path == "" {
		return restartRecord{}, nil // no run can have written one
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return restartRecord{}, nil
	}
	var record restartRecord
	if err == nil {
		err = json.Unmarshal(raw, &record)
	}
	if err == nil && (record.SchemaVersion != restartRecordVersion || slices.ContainsFunc(record.Apps, func(a recordedRestart) bool {
		return a.Source == "" || a.Ref == "" || a.Since.IsZero()
	})) {
		err = errors.New("the record of due restarts is damaged")
	}
	return record, err
}

// dueRestarts gives the apps whose restart did not come yet. The error says that nobody knows them.
func dueRestarts() ([]DueRestart, error) {
	record, err := readRestartRecord()
	if err != nil {
		return nil, err
	}
	due := []DueRestart{}
	for _, app := range record.Apps {
		if row, stillDue := app.due(); stillDue {
			due = append(due, row)
		}
	}
	return due, nil
}

func (a recordedRestart) due() (DueRestart, bool) {
	row := DueRestart{AppName: a.AppName, Name: a.Name, Since: inUTC(a.Since)}
	if a.Since.After(time.Now()) {
		return row, false // the clock was wrong, and would block the app until that day
	}
	started, err := computerStartedFn()
	if err != nil {
		row.Reason = startTimeUnknown
	}
	return row, err != nil || !started.After(a.Since)
}

// recordRestart remembers that app asks for a restart. A record that nobody can read is replaced:
// it helps nobody, and this app is certain.
func recordRestart(app UpdatedApp) error {
	record, _ := readRestartRecord()
	named := AppName{app.Source, app.Ref}
	apps := slices.DeleteFunc(record.Apps, func(a recordedRestart) bool {
		_, stillDue := a.due()
		return !stillDue || place{a.Source, a.Ref}.key() == place{named.Source, named.Ref}.key()
	})
	apps = append(apps, recordedRestart{AppName: named, Name: app.Name, Since: time.Now().UTC()})
	return writeBesideLock(restartRecordPath(), restartRecord{SchemaVersion: restartRecordVersion, Apps: apps})
}
