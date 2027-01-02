// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// running lets the files run as programs, and no other one.
func (b *linkBox) running(files ...string) {
	processListFn = func() (list []proclist.Process, err error) {
		for at, file := range files {
			list = append(list, proclist.Process{ID: at + 1, Name: filepath.Base(file)})
		}
		return list, nil
	}
	processPathFn = func(id int) string {
		if file := files[id-1]; file != filepath.Base(file) {
			return file
		}
		return ""
	}
}

func (b *linkBox) run(args ...string) (*LinksResult, *envelope.Error) {
	b.t.Helper()
	flags := LinksFlags{}
	for _, arg := range args {
		if arg == "--confirm" {
			flags.Confirm = true
		} else {
			flags.Args = append(flags.Args, arg)
		}
	}
	data, err := RunLinks(flags)
	if err != nil {
		if data != nil {
			b.t.Fatalf("%v gives data beside its error: %+v", args, data)
		}
		return nil, err
	}
	return data.(*LinksResult), nil
}

func TestLinksListsTheAppsAndChangesNothing(t *testing.T) {
	b := newLinkBox(t, "windows")
	if list, err := b.run(); err != nil || list.Apps == nil || len(list.Apps) != 0 {
		t.Fatalf("without an app: %+v, %v", list, err)
	}
	place := b.install("here", sumOf("here"))
	b.stopped("begun")
	if err := os.WriteFile(filepath.Join(b.install("other", sumOf("other")), "Tool.exe"), []byte("another"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.install("away", sumOf("away"))
	if _, err := b.run("remove", "4"); err != nil {
		t.Fatal(err)
	}
	b.load()
	b.stopped("again") // the removal finished the first one

	before := b.content()
	list, err := b.run()
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, app := range list.Apps {
		found = append(found, app.ID+" "+app.Status)
	}
	if want := []string{"here installed", "begun not_finished", "other changed", "away removed", "again unfinished"}; !slices.Equal(found, want) {
		t.Errorf("the list has %q, want %q", found, want)
	}
	if list.Apps[0].Folder != place || !strings.Contains(list.Apps[2].Message, "endstate links remove 3") {
		t.Errorf("the list: %+v", list.Apps)
	}
	if text := Text(list, false); !strings.Contains(text, `1  "The here": installed`) || strings.Contains(text, "not_finished") {
		t.Errorf("a person reads %q", text)
	}
	if after := b.content(); !maps.Equal(before, after) {
		t.Errorf("the list changed something: %q, before %q", after, before)
	}
}

// A stop between the new folder and its identity in the record leaves a folder that no command may touch.
func TestLinksNamesAStrayWorkingFolder(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.stopped("begun")
	if list, err := b.run(); err != nil || len(list.Warnings) != 0 {
		t.Fatalf("without a stray folder: %+v, %v", list, err)
	}
	stray := filepath.Join(linkRoot(), ".new-ABCDEFGH")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	before := b.content()
	list, err := b.run()
	if err != nil || len(list.Warnings) != 1 || list.Warnings[0].Code != "linked_app_unfinished" || !strings.Contains(list.Warnings[0].Message, stray) {
		t.Fatalf("with one: %+v, %v", list, err)
	}
	if !strings.Contains(Text(list, false), stray) || !maps.Equal(before, b.content()) {
		t.Errorf("a person reads %q", Text(list, false))
	}
}

func TestLinksRemovesAndForgetsOneApp(t *testing.T) {
	b := newLinkBox(t, "windows")
	place := b.install("here", sumOf("here"))
	b.install("gone", sumOf("gone"))
	if err := os.RemoveAll(b.record.Installations[1].Place); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"remove"}, {"forget"}, {"remove", "0"}, {"remove", "here"}, {"remove", "1", "2"}, {"list"}, {"look", "1"}, {"answer", "1"}, {"answer", "1", "maybe"}, {"answer", "yes"}} {
		if _, err := b.run(args...); err == nil || err.Code != envelope.ErrManifestValidationError {
			t.Errorf("%q gives %+v", args, err)
		}
	}

	refused := func(code envelope.ErrorCode, reason string, args ...string) {
		t.Helper()
		_, err := b.run(args...)
		if err == nil || err.Code != code || err.Detail.(map[string]any)["reason"] != reason {
			t.Errorf("%q gives %+v, want %s with %s", args, err, code, reason)
		}
	}
	refused(envelope.ErrNotFound, applinks.ReasonNoSuchNumber, "remove", "9")
	refused(envelope.ErrRemovalFailed, applinks.ReasonFolderGone, "remove", "2")
	b.running(filepath.Join(place, "Tool.exe"))
	refused(envelope.ErrRemovalFailed, applinks.ReasonRuns, "remove", "1", "--confirm")
	b.running("Tool.exe") // of which Windows does not say the folder
	refused(envelope.ErrConfirmationRequired, applinks.ReasonCannotTell, "remove", "1")

	result, err := b.run("remove", "1", "--confirm")
	if err != nil || len(result.Apps) != 1 || result.Apps[0].Status != applinks.StepRemoved {
		t.Fatalf("%+v, %v", result, err)
	}
	if data, err := os.ReadFile(filepath.Join(result.Apps[0].Folder, "Tool.exe")); string(data) != "program" {
		t.Errorf("the program is not in the folder of the answer: %v", err)
	}
	refused(envelope.ErrRemovalFailed, applinks.ReasonNotInstalled, "remove", "1")
	if result, err = b.run("forget", "2"); err != nil || result.Apps[0].Status != applinks.StepForgotten {
		t.Errorf("%+v, %v", result, err)
	}
	if list, err := b.run(); err != nil || len(list.Apps) != 1 {
		t.Errorf("the list has %+v, %v", list, err)
	}
}

// The person must not believe that an app is still there, or that nothing happened, when the command did
// something before it was refused.
func TestLinksFinishesFirstWhatAStopLeft(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.stopped("begun")
	b.install("here", sumOf("here"))
	if _, err := b.run("remove", "9"); err == nil || !strings.Contains(err.Message, `The installation of "The begun" was stopped`) {
		t.Errorf("a refused command says %+v", err)
	}
	b.load()
	b.stopped("again")
	result, err := b.run("remove", "2")
	if err != nil || len(warningsOf(result.Warnings, "linked_app_unfinished")) != 1 || !strings.Contains(Text(result, false), "The again") {
		t.Errorf("%+v, %v", result, err)
	}
}

func TestLinksWaitsForNoOtherCommandAndNeedsWindows(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.install("here", sumOf("here"))
	unlock, err := lockMachineState()
	if err != nil {
		t.Fatal(err)
	}
	before := b.content()
	for _, what := range [][]string{{"remove", "1"}, {"forget", "1"}, {"answer", "1", "yes"}} {
		if _, err := b.run(what...); err == nil || !strings.Contains(err.Message, "Another command of Endstate is at work") {
			t.Errorf("%s beside another command: %+v", what, err)
		}
	}
	if after := b.content(); !maps.Equal(before, after) {
		t.Errorf("something changed: %q", after)
	}
	unlock()

	if err := os.WriteFile(applinks.RecordPath(state.StateDir()), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"remove", "1"}, {"forget", "1"}, {"answer", "1", "no"}} {
		if _, err := b.run(args...); err == nil || !strings.Contains(err.Message, "cannot be read") {
			t.Errorf("%q with a damaged record: %+v", args, err)
		}
	}
	processListFn = func() ([]proclist.Process, error) { return nil, errors.New("must not be asked") }
	newLinkBox(t, "linux")
	for _, args := range [][]string{nil, {"remove", "1"}, {"look", "https://downloads.example.com/tool.zip"}, {"add", "https://downloads.example.com/tool.zip"}, {"answer", "1", "yes"}} {
		if _, err := RunLinks(LinksFlags{Args: args}); err == nil || err.Code != envelope.ErrNotSupported {
			t.Errorf("%q on Linux: %+v", args, err)
		}
	}
}
