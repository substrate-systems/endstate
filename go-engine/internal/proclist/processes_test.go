// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows || linux

package proclist

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("ES_PROCESS_CHILD") != "" {
		_, _ = os.Stdin.Read(make([]byte, 1)) // until the test ends it
		return
	}
	os.Exit(m.Run())
}

func find(t *testing.T, id int) (Process, bool) {
	t.Helper()
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(list, func(p Process) bool { return p.ID == id })
	if at < 0 {
		return Process{}, false
	}
	return list[at], true
}

func TestList_NamesAProgramWhileItRuns(t *testing.T) {
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "ES_PROCESS_CHILD=1")
	hold, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	id := child.Process.Pid
	first, there := find(t, id)
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if !there || first.Parent != os.Getpid() || first.Born == 0 || !strings.HasPrefix(name, strings.TrimSuffix(first.Name, ".exe")) {
		t.Errorf("the child is %+v, %v, want one of %d with the name %s", first, there, os.Getpid(), name)
	}
	if path := Path(id); filepath.Base(path) != filepath.Base(os.Args[0]) || !filepath.IsAbs(path) {
		t.Errorf("Path = %q, want that of %q", path, os.Args[0])
	}
	if again, _ := find(t, id); again.Born != first.Born {
		t.Errorf("the child was born at %d and at %d", first.Born, again.Born)
	}
	if self, _ := find(t, os.Getpid()); self.Born > first.Born {
		t.Errorf("the child was born at %d, before its parent at %d", first.Born, self.Born)
	}
	_ = child.Process.Kill()
	_ = hold.Close()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		// Nobody has asked for its exit code yet, and it has ended all the same.
		if _, there := find(t, id); !there {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a program that has ended is still in the list")
		}
	}
	_ = child.Wait()
	if Path(id) != "" {
		t.Error("a program that has ended still has a file")
	}
}

func TestComputerStarted(t *testing.T) {
	started, err := ComputerStarted()
	if err != nil || started.After(time.Now()) || started.Year() < 2020 {
		t.Errorf("ComputerStarted = %v, %v", started, err)
	}
	again, _ := ComputerStarted()
	if off := again.Sub(started).Abs(); off > 2*time.Second {
		t.Errorf("two answers are %v apart", off)
	}
	if first, second := Boot(), Boot(); first != second {
		t.Error("Boot changes")
	}
}
