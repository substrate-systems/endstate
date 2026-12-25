// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

// stops are all ends of a run that it can notice.
var stops = map[string]func(*os.Process) error{
	"SIGINT":  sends(unix.SIGINT),
	"SIGTERM": sends(unix.SIGTERM),
	"SIGHUP":  sends(unix.SIGHUP),
	"SIGQUIT": sends(unix.SIGQUIT),
	"SIGABRT": sends(unix.SIGABRT),
}

// endsAs is what a shell sees of each.
var endsAs = map[string]string{
	"SIGINT":  "signal: interrupt",
	"SIGTERM": "signal: terminated",
	"SIGHUP":  "signal: hangup",
	"SIGQUIT": "exit status 131",
	"SIGABRT": "exit status 134",
}

func sends(signal os.Signal) func(*os.Process) error {
	return func(process *os.Process) error { return process.Signal(signal) }
}

func prepare(*exec.Cmd) {}

// waitsForAWord is a run that waits at step, and also a removal of its file does not let it go on.
func waitsForAWord(from, folder, step string) *exec.Cmd {
	command := ended("unlock", from, filepath.Join(folder, "out.endstate"), step)
	command.Env = append(command.Env, "LOCKEDSAVE_WAIT_FOR=word")
	return command
}

// nohup starts a program so that it ignores SIGHUP. Its window can close.
func TestARunThatIgnoresTheClosedWindowGoesOn(t *testing.T) { onEachDisk(t, goesOnWithoutAWindow) }

func goesOnWithoutAWindow(t *testing.T) {
	locked, folder := lockedFile(t, pattern(2*part)), t.TempDir()
	run := waitsForAWord(locked, folder, "written")
	command := exec.Command("/bin/sh", append([]string{"-c", `trap "" HUP; exec "$0" "$@"`}, run.Args...)...)
	command.Env = run.Env
	said := endAt(t, command, "written", sends(unix.SIGHUP))
	if left := names(t, folder); !slices.Equal(left, []string{"out.endstate"}) || !strings.HasSuffix(said, "ended with <nil>\nexit status 0") {
		t.Errorf("left %v, said %s", left, said)
	}
}

// A run that hangs after the first signal ends with the next one, and leaves no file.
func TestASecondSignalEndsTheProgramAtOnce(t *testing.T) { onEachDisk(t, aSecondSignalEndsTheProgram) }

func aSecondSignalEndsTheProgram(t *testing.T) {
	locked, folder := lockedFile(t, pattern(2*part)), t.TempDir()
	said := endAt(t, waitsForAWord(locked, folder, "written"), "written", func(process *os.Process) error {
		for range 20 {
			if err := process.Signal(unix.SIGINT); err != nil {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	})
	if left := names(t, folder); len(left) != 0 || strings.Contains(said, "ended with") || !strings.HasSuffix(said, endsAs["SIGINT"]) {
		t.Errorf("left %v, said %s", left, said)
	}
}

// The signal comes when the file is there and the run does not hold it yet.
func TestAStopWhileTheFileIsMade(t *testing.T) { onEachDisk(t, aStopWhileTheFileIsMade) }

func aStopWhileTheFileIsMade(t *testing.T) {
	folder := t.TempDir()
	target, err := newOutput(filepath.Join(folder, "out.endstate"), "unlock", true, func(path string) error {
		t.Errorf("the run goes on and tells of %s", path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer checkpoint.Observe(func(step, _ string) {
		if step == "closing" || step == "removing" {
			return
		}
		if step != "created" {
			t.Errorf("the run goes on to %q", step)
		}
		target.stop(os.Interrupt)
	})()
	if _, err := target.Write([]byte("content")); !errors.Is(err, ErrStopped) {
		t.Errorf("the first byte: %v", err)
	}
	if err := target.end(nil); !errors.Is(err, ErrStopped) || len(names(t, folder)) != 0 {
		t.Errorf("%v, left %v", err, names(t, folder))
	}
}
