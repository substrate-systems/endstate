// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package fakelaunchd is a launchd for tests. It has one desktop session, and the jobs that somebody gave it.
package fakelaunchd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// Launchd is a launchd. A test can change it between two commands.
type Launchd struct {
	Folder string
	// Jobs are the loaded jobs, by their labels.
	Jobs map[string]bool
	// LoggedOut means that the person has no desktop session.
	LoggedOut bool
	// Off means that the person switched the job off in the settings of macOS, see Switch. launchctl starts it all the same.
	Off bool
	// Refuses means that macOS loads no job.
	Refuses bool
	// Ending is how many more starts fail because the job before has not ended yet.
	Ending int

	several sync.Mutex
	calls   []string
}

// New gives a launchd whose jobs are in folder.
func New(folder string) *Launchd { return &Launchd{Folder: folder, Jobs: map[string]bool{}} }

// Registrar is the one of Endstate on this launchd.
func (l *Launchd) Registrar() *schedule.LaunchdRegistrar {
	return &schedule.LaunchdRegistrar{Folder: l.Folder, User: 501, Launchctl: l.Launchctl,
		Allowed: func(context.Context, string) (bool, error) { return !l.Off, nil }}
}

// Switch is the one in the settings of macOS. Off ends the job, and on starts it when its file is there.
func (l *Launchd) Switch(on bool) {
	l.Off = !on
	delete(l.Jobs, schedule.LaunchdLabel)
	if _, err := os.Stat(l.Path()); on && err == nil {
		l.Jobs[schedule.LaunchdLabel] = true
	}
}

// Path is the file of the daily run.
func (l *Launchd) Path() string { return filepath.Join(l.Folder, schedule.LaunchdLabel+".plist") }

// Calls gives the commands since the last time that it was called.
func (l *Launchd) Calls() []string {
	l.several.Lock()
	defer l.several.Unlock()
	calls := l.calls
	l.calls = nil
	return calls
}

// Launchctl answers as launchctl does.
func (l *Launchd) Launchctl(_ context.Context, args ...string) (string, int, error) {
	l.several.Lock()
	defer l.several.Unlock()
	l.calls = append(l.calls, strings.Join(args, " "))
	const session = "gui/501"
	label := strings.TrimPrefix(strings.TrimPrefix(args[1], session), "/")
	switch {
	case l.LoggedOut && args[0] != "enable":
		return "Domain does not support specified action\n", 125, nil
	case args[0] == "print" && label != "" && !l.Jobs[label]:
		return "Could not find service\n", 113, nil
	case args[0] == "bootout" && !l.Jobs[label]:
		return "Boot-out failed: 3: No such process\n", 3, nil
	case args[0] == "bootout":
		delete(l.Jobs, label)
	case args[0] == "bootstrap" && (l.Refuses || l.Ending > 0):
		l.Ending--
		return "Bootstrap failed: 5: Input/output error\n", 5, nil
	case args[0] == "bootstrap":
		if _, err := os.Stat(args[2]); err != nil {
			return "Bootstrap failed: 2: No such file or directory\n", 2, nil
		}
		l.Jobs[strings.TrimSuffix(filepath.Base(args[2]), ".plist")] = true
	}
	return "", 0, nil
}
