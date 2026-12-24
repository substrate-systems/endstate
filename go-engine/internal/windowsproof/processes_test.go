// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/proclist"
)

func TestTheListOfProcesses(t *testing.T) {
	proves(t, "the list of processes has the right start time, parent and path, and a process that ended is not in it")
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")
	child := exec.Command(path, "-n", "60", "127.0.0.1")
	before := time.Now()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	end := func() {
		if !ended {
			ended = true
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}
	defer end()
	find := func() (proclist.Process, bool) {
		list, err := proclist.List()
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(list, func(p proclist.Process) bool { return p.ID == child.Process.Pid })
		if at < 0 {
			return proclist.Process{}, false
		}
		return list[at], true
	}

	process, there := find()
	if !there || process.Parent != os.Getpid() || !strings.EqualFold(process.Name, "ping.exe") {
		t.Fatalf("the child is there %v: %+v, and this process has the ID %d", there, process, os.Getpid())
	}
	if got := proclist.Path(process.ID); !strings.EqualFold(got, path) {
		t.Errorf("its path is %q", got)
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(process.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	var born, other windows.Filetime
	if err := windows.GetProcessTimes(handle, &born, &other, &other, &other); err != nil {
		t.Fatal(err)
	}
	if exact := uint64(born.HighDateTime)<<32 | uint64(born.LowDateTime); process.Born != exact {
		t.Errorf("it started at %d, and Windows says %d", process.Born, exact)
	}
	if at := time.Unix(0, born.Nanoseconds()); at.Before(before.Add(-time.Second)) || at.After(time.Now().Add(time.Second)) {
		t.Errorf("it started at %s, and the test started it after %s", at, before)
	}

	end()
	if process, there := find(); there && process.Born == uint64(born.HighDateTime)<<32|uint64(born.LowDateTime) {
		t.Errorf("it has ended and is still in the list: %+v", process)
	}

	started, err := proclist.ComputerStarted()
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Now().Add(-windows.DurationSinceBoot()); started.Sub(want).Abs() > 5*time.Minute {
		t.Errorf("the computer started at %s, and its running time says %s", started, want)
	}
}
