// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/personalfiles"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// filesWorld puts a computer and a disk of the test in the place of the real ones.
type filesWorld struct {
	t          *testing.T
	home, disk string
	free       int64 // of the disk
}

func newFilesWorld(t *testing.T) *filesWorld {
	t.Helper()
	t.Cleanup(checkpoint.WithoutFlush())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", filepath.Join(root, "repo"))
	t.Setenv("ENDSTATE_STATE_ROOT", filepath.Join(root, "pc", "state"))
	w := &filesWorld{t: t, home: filepath.Join(root, "pc", "home"), disk: filepath.Join(root, "Backup"), free: 1 << 40}
	for _, folder := range []string{w.home, w.disk} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	previous := thisComputerFn
	t.Cleanup(func() { thisComputerFn = previous })
	thisComputerFn = func(stateDir string) (*personalfiles.Computer, error) {
		if !strings.HasPrefix(stateDir, root) {
			t.Fatalf("the state folder %s is not the one of the test", stateDir)
		}
		c := &personalfiles.Computer{System: runtime.GOOS, Name: "Old laptop", Account: "Anna", Home: w.home, StateDir: stateDir, SystemFolder: filepath.Join(root, "pc"), SystemOwn: []string{"home", "state"},
			Disks: func() ([]personalfiles.Disk, error) {
				return []personalfiles.Disk{
					{Name: "pc", Path: filepath.Join(root, "pc"), Connection: personalfiles.ConnectionInternal, FreeBytes: 1 << 40, TotalBytes: 1 << 41, Writable: true},
					{Name: "Backup", Path: w.disk, Connection: personalfiles.ConnectionExternal, FileSystem: "exfat", FreeBytes: w.free, TotalBytes: 1 << 41, Writable: true, ReadableBy: []string{"windows", "linux", "darwin"}},
				}, nil
			}}
		for _, place := range []string{"Documents", "Pictures"} {
			c.Places = append(c.Places, personalfiles.Place{ID: strings.ToLower(place), Folder: place, Path: filepath.Join(w.home, place)})
		}
		return c, nil
	}
	return w
}

func (w *filesWorld) write(path, content string) {
	w.t.Helper()
	path = filepath.Join(w.home, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *filesWorld) files() map[string]string {
	w.t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(w.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		name, _ := filepath.Rel(w.home, path)
		found[filepath.ToSlash(name)] = string(data)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return found
}

func (w *filesWorld) run(f FilesFlags) (interface{}, *envelope.Error) {
	return runFiles(context.Background(), f)
}

func mustFiles[T any](w *filesWorld, f FilesFlags) *T {
	w.t.Helper()
	data, err := w.run(f)
	if err != nil {
		w.t.Fatalf("files %s: %+v", f.Subcommand, err)
	}
	result, ok := data.(*T)
	if !ok {
		w.t.Fatalf("files %s answers %T", f.Subcommand, data)
	}
	return result
}

func TestFilesFromTheOldToTheNewComputer(t *testing.T) {
	w := newFilesWorld(t)
	w.write("Documents/a.txt", "a")
	w.write("Pictures/b.jpg", "bb")
	if places := mustFiles[personalfiles.PlacesResult](w, FilesFlags{Subcommand: "places"}); places.Proposed != w.disk {
		t.Errorf("places = %+v", places)
	}
	if scan := mustFiles[personalfiles.ScanResult](w, FilesFlags{Subcommand: "scan"}); scan.Selected.Files != 2 {
		t.Errorf("scan = %+v", scan)
	}
	if plan := mustFiles[personalfiles.CopyResult](w, FilesFlags{Subcommand: "copy", Disk: w.disk, DryRun: true}); plan.State != personalfiles.StatePlanned || !plan.Space.Fits {
		t.Errorf("plan = %+v", plan)
	}
	if entries, _ := os.ReadDir(w.disk); len(entries) != 0 {
		t.Error("the plan wrote to the disk")
	}
	var stream bytes.Buffer
	restore := events.ActivateDefaultWriter(&stream)
	copied := mustFiles[personalfiles.CopyResult](w, FilesFlags{Subcommand: "copy", Disk: w.disk, Events: "jsonl", EnvelopeID: "files-1"})
	restore()
	want := []string{"files-scan", "files-copy", "files-check"}
	// No program can read past the memory of macOS, or on a file system that lives in memory.
	// The check still reads everything, but proves nothing.
	if runtime.GOOS != "windows" && slices.Equal(copied.Warnings, []string{"check_not_possible"}) {
		if copied.State != personalfiles.StateIncomplete || copied.Copied.Files != 2 || copied.Checked.Files != 0 {
			t.Fatalf("copy = %+v", copied)
		}
	} else if copied.State != personalfiles.StateComplete || copied.Checked.Files != 2 {
		t.Fatalf("copy = %+v", copied)
	}
	var phases []string
	for i, line := range strings.Split(strings.TrimSpace(stream.String()), "\n") {
		var event struct {
			Event, Phase         string
			RunID                string `json:"runId"`
			FilesDone, BytesDone int64
			FilesTotal           *int64
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil || event.RunID != "files-1" {
			t.Fatalf("event %q: %v", line, err)
		}
		if i == 0 && event.Event != "phase" {
			t.Errorf("the first event is %q", event.Event)
		}
		if event.Event == "phase" {
			phases = append(phases, event.Phase)
		}
		if strings.Contains(line, "a.txt") {
			t.Errorf("an event names a file: %s", line)
		}
	}
	if !slices.Equal(phases, want) {
		t.Errorf("phases = %v", phases)
	}

	// The same folders play the new computer.
	if err := os.RemoveAll(filepath.Join(w.home, "Documents")); err != nil {
		t.Fatal(err)
	}
	w.write("Pictures/b.jpg", "other")
	brought := mustFiles[personalfiles.RestoreResult](w, FilesFlags{Subcommand: "restore", From: copied.Path})
	if got := w.files(); brought.Brought.Files != 2 || len(got) != 3 || got["Documents/a.txt"] != "a" || got["Pictures/b.jpg"] != "other" || got["Pictures/b (old computer).jpg"] != "bb" {
		t.Errorf("restore = %+v: %v", brought, got)
	}
	// revert is for settings. It leaves documents alone.
	_, _ = RunRevert(RevertFlags{})
	if got := w.files(); len(got) != 3 || got["Documents/a.txt"] != "a" {
		t.Errorf("after revert: %v", got)
	}
	if back := mustFiles[personalfiles.UndoResult](w, FilesFlags{Subcommand: "undo"}); back.Taken.Files != 2 || back.State != personalfiles.StateComplete {
		t.Errorf("undo = %+v", back)
	}
	if got := w.files(); got["Pictures/b.jpg"] != "other" || got["Documents/a.txt"] != "" || len(got) != 3 {
		t.Errorf("after undo: %v", got)
	}
}

func TestFilesErrors(t *testing.T) {
	w := newFilesWorld(t)
	w.write("Documents/a.txt", "a")
	w.write("Documents/b.txt", "b")
	code := func(what string, want envelope.ErrorCode, data interface{}, err *envelope.Error) {
		t.Helper()
		if err == nil || err.Code != want {
			t.Errorf("%s: %+v, want %s", what, err, want)
		}
	}
	data, err := w.run(FilesFlags{Subcommand: "copy", Disk: w.disk + "2"})
	code("no disk", envelope.ErrDiskUnavailable, data, err)
	if data != nil {
		t.Errorf("no disk: %v", data)
	}
	data, err = w.run(FilesFlags{Subcommand: "copy", Disk: filepath.Dir(w.home)})
	code("the disk of the computer", envelope.ErrDiskUnavailable, data, err)
	data, err = w.run(FilesFlags{Subcommand: "restore", From: w.disk})
	code("no copy", envelope.ErrCopyNotFound, data, err)
	data, err = w.run(FilesFlags{Subcommand: "undo"})
	code("nothing to take back", envelope.ErrNotFound, data, err)
	data, err = w.run(FilesFlags{Subcommand: "copy", Disk: w.disk, Added: []string{filepath.Dir(w.home)}})
	code("a folder above", envelope.ErrManifestValidationError, data, err)
	w.free = 1
	data, err = w.run(FilesFlags{Subcommand: "copy", Disk: w.disk})
	code("no room", envelope.ErrNotEnoughSpace, data, err)
	if result, ok := data.(*personalfiles.CopyResult); !ok || result.Space.MissingBytes <= 0 || !strings.Contains(err.Message, "missing") {
		t.Errorf("no room: %+v, %+v", data, err)
	}
	w.free = 1 << 40

	unlock, failed := lockStateDir(state.StateDir())
	if failed != nil {
		t.Fatal(failed)
	}
	data, err = w.run(FilesFlags{Subcommand: "copy", Disk: w.disk})
	code("a second run", envelope.ErrInternalError, data, err)
	if _, err := w.run(FilesFlags{Subcommand: "copy", Disk: w.disk, DryRun: true}); err != nil {
		t.Errorf("a look beside a run: %+v", err)
	}
	unlock()

	ctx, cancel := context.WithCancel(context.Background())
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "named" {
			cancel()
		}
	})
	data, err = runFiles(ctx, FilesFlags{Subcommand: "copy", Disk: w.disk})
	stop()
	code("a stop", envelope.ErrCancelled, data, err)
	if result, ok := data.(*personalfiles.CopyResult); !ok || result.State != personalfiles.StateStopped || result.Copied.Files != 1 {
		t.Errorf("a stop: %+v", data)
	}
	cancel()
	data, err = runFiles(ctx, FilesFlags{Subcommand: "scan"})
	code("a stop before the start", envelope.ErrCancelled, data, err)
}

// The message names the computer or the disk, and never a file: people send it to others.
func TestFilesMessages(t *testing.T) {
	full := error(syscall.ENOSPC)
	if runtime.GOOS == "windows" {
		full = syscall.Errno(112) // ERROR_DISK_FULL
	}
	for _, test := range []struct {
		name, path string
		cause      error
		code       envelope.ErrorCode
		message    string
	}{
		{"the computer is full", "state", full, envelope.ErrNotEnoughSpace, "this computer is full"},
		{"the disk is full", "a.txt", full, envelope.ErrNotEnoughSpace, "The disk became full"},
		{"the disk is gone", "Documents", errors.New("no such device"), envelope.ErrDiskUnavailable, "no such device"},
	} {
		w := newFilesWorld(t)
		w.write("Documents/a.txt", "a")
		stop := checkpoint.FlushInstead(func(path string, _ bool) error {
			onDisk := strings.HasPrefix(path, w.disk+string(filepath.Separator))
			if (test.path == "state") == onDisk || onDisk && !strings.Contains(path, "Documents") {
				return nil
			}
			return &os.PathError{Op: "sync", Path: path, Err: test.cause}
		})
		_, err := w.run(FilesFlags{Subcommand: "copy", Disk: w.disk})
		stop()
		if err == nil || err.Code != test.code || !strings.Contains(err.Message, test.message) {
			t.Errorf("%s: %+v", test.name, err)
			continue
		}
		if text := err.Message + err.Remediation; strings.Contains(text, "Documents") || strings.Contains(text, filepath.Dir(w.disk)) {
			t.Errorf("%s: the message names a path: %s", test.name, text)
		}
	}
}

// An undo that did not end says how to go on with the same restore. The next one without an ID could
// take back an older one.
func TestAnUndoThatStoppedNamesItsRun(t *testing.T) {
	undo := &personalfiles.UndoResult{RunID: "0123"}
	for name, cause := range map[string]error{
		"cancelled": context.Canceled,
		"full":      fmt.Errorf("%w: %w", personalfiles.ErrHomeFull, errors.New("no room")),
	} {
		data, err := filesAnswer(undo, cause)
		if data != interface{}(undo) || err == nil || !strings.Contains(err.Remediation, "run endstate files undo --run-id 0123") || strings.Contains(err.Remediation, "same command") {
			t.Errorf("%s: %+v, %+v", name, data, err)
		}
	}
	if _, err := filesAnswer(&personalfiles.RestoreResult{RunID: "0123"}, context.Canceled); err == nil || !strings.Contains(err.Remediation, "run the same command again") {
		t.Errorf("a restore: %+v", err)
	}

	w := newFilesWorld(t)
	w.write("Documents/a.txt", "a")
	copied, _ := w.run(FilesFlags{Subcommand: "copy", Disk: w.disk})
	if err := os.RemoveAll(filepath.Join(w.home, "Documents")); err != nil {
		t.Fatal(err)
	}
	brought := mustFiles[personalfiles.RestoreResult](w, FilesFlags{Subcommand: "restore", From: copied.(*personalfiles.CopyResult).Path})
	stop := checkpoint.FlushInstead(func(path string, _ bool) error {
		return &os.PathError{Op: "sync", Path: path, Err: errors.New("no such device")}
	})
	data, err := w.run(FilesFlags{Subcommand: "undo"})
	stop()
	result, _ := data.(*personalfiles.UndoResult)
	hint := "endstate files undo --run-id " + brought.RunID
	if result == nil || !slices.Contains(result.Warnings, "disk_not_flushed") || !strings.Contains(result.TerminalHint, hint) || err != nil && !strings.Contains(err.Remediation, hint) {
		t.Errorf("%+v, %+v", result, err)
	}
	if done := mustFiles[personalfiles.UndoResult](w, FilesFlags{Subcommand: "undo", RunID: brought.RunID}); done.State != personalfiles.StateComplete || done.TerminalHint != "" {
		t.Errorf("the next one: %+v", done)
	}
}

func TestTheRecordOfTheDiskInProfileInspect(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "manifest.jsonc")
	for name, content := range map[string]string{"manifest.jsonc": `{"version": 1, "name": "example", "apps": []}`,
		"metadata.json": `{"schemaVersion": "1.0", "personalFiles": {"disk": "Backup", "folder": "Old laptop", "runId": "r", "files": 4812, "bytes": 9, "date": "2026-03-04"}}`} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := runProfileInspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if record := data.(*ProfileInspectResult).PersonalFiles; record == nil || record.Disk != "Backup" || record.Files != 4812 {
		t.Errorf("record = %+v", record)
	}
}
