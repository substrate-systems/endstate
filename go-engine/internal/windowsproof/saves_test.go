// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/config"
)

// reader is another program that reads a file of Endstate again and again, and keeps it open for a
// moment each time. Windows lets nobody replace the file meanwhile.
type reader struct {
	path     string
	stop     chan struct{}
	done     chan struct{}
	read     int      // how often it had the file
	damaged  int      // how often it was no whole JSON
	contents []string // the different ones
}

func readAgain(path string) *reader {
	r := &reader{path: path, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for {
			r.look()
			select {
			case <-r.stop:
				return
			case <-time.After(40 * time.Millisecond):
			}
		}
	}()
	return r
}

func (r *reader) look() {
	name, _ := windows.UTF16PtrFromString(r.path)
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return // it is not there, or somebody writes it now
	}
	file := os.NewFile(uintptr(handle), r.path)
	defer file.Close()
	var text bytes.Buffer
	if _, err := text.ReadFrom(file); err != nil {
		return
	}
	r.read++
	if !json.Valid(text.Bytes()) {
		r.damaged++
	}
	if len(r.contents) == 0 || r.contents[len(r.contents)-1] != text.String() {
		r.contents = append(r.contents, text.String())
	}
	time.Sleep(200 * time.Millisecond)
}

func (r *reader) end() { close(r.stop); <-r.done }

// A file in use must really be in the way, or the other tests with a reader prove nothing.
func TestAReaderIsInTheWay(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "file.json"), []byte("{}"))
	r := readAgain(path)
	defer r.end()
	next := path + ".next"
	refused := waitFor(5*time.Second, func() bool {
		write(t, next, []byte("{}"))
		return os.Rename(next, path) != nil
	})
	if !refused {
		t.Fatal("Windows replaces a file that another program reads")
	}
}

type look struct {
	Status   string           `json:"status"`
	NotSaved []map[string]any `json:"notSaved"`
	Sources  json.RawMessage  `json:"sources"`
}

func TestTheListOfSavesIsReplacedWhileSomebodyReadsIt(t *testing.T) {
	proves(t, "the list of saves is replaced while another program reads it, and that program never sees a half file")
	engine, save := installedEngine(t), captured(t)
	fresh(t)
	good[json.RawMessage](t, engine, "saves", "keep", "--from", save)
	turn(t, engine, "on")

	index := readAgain(filepath.Join(config.UserDir(), "saves", "index.json"))
	switches := readAgain(filepath.Join(config.UserDir(), "saves", "switches.json"))
	for range 5 {
		good[look](t, engine, "saves", "refresh", "--local-only") // it writes when it looked
		turn(t, engine, "off")
		turn(t, engine, "on")
	}
	index.end()
	switches.end()
	for _, r := range []*reader{index, switches} {
		if r.read < 5 || r.damaged > 0 || len(r.contents) < 2 {
			t.Errorf("%s was read %d times, %d times damaged, with %d different contents", filepath.Base(r.path), r.read, r.damaged, len(r.contents))
		}
	}
}

// programsOf runs a command and counts all programs that it and its children started. Windows counts
// them, so also one that lived for a moment.
func programsOf(t *testing.T, cmd *exec.Cmd) (out []byte, count uint32) {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	var text bytes.Buffer
	cmd.Stdout = &text
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	process, err := windows.OpenProcess(windows.PROCESS_ALL_ACCESS, false, uint32(cmd.Process.Pid))
	if err == nil {
		defer windows.CloseHandle(process)
		err = windows.AssignProcessToJobObject(job, process)
	}
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	if status, _, _ := windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess").Call(uintptr(process)); status != 0 {
		_ = cmd.Process.Kill()
		t.Fatalf("the program does not go on: %x", status)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, text.Bytes())
	}
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION of winnt.h
	var sums struct {
		userTime, kernelTime, periodUserTime, periodKernelTime int64
		pageFaults, total, active, ended                       uint32
	}
	if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&sums)), uint32(unsafe.Sizeof(sums)), nil); err != nil {
		t.Fatal(err)
	}
	return text.Bytes(), sums.total
}

func TestTwoLocalLooksAgree(t *testing.T) {
	proves(t, "two looks without Winget give the same answer and start no other program")
	engine, save := installedEngine(t), captured(t)
	fresh(t)
	console(t, 65001) // with a console of their own, Windows would start one more program for each

	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if _, count := programsOf(t, exec.Command(shell, "/d", "/c", shell, "/d", "/c", "exit 0")); count != 2 {
		t.Fatalf("a program with one child counts as %d", count)
	}

	good[json.RawMessage](t, engine, "saves", "keep", "--from", save)
	turn(t, engine, "on")
	var looks []look
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		defer cancel()
		out, count := programsOf(t, engineCommand(ctx, engine, "saves", "refresh", "--local-only"))
		a := parsed(t, "saves refresh", out)
		var result look
		if err := json.Unmarshal(a.Data, &result); err != nil || !a.Success {
			t.Fatalf("saves refresh: %v %s", err, out)
		}
		if looks = append(looks, result); count != 1 {
			t.Errorf("the look started %d other programs", count-1)
		}
	}
	first, second := asText(t, looks[0].NotSaved), asText(t, looks[1].NotSaved)
	if looks[1].Status != "unchanged" || first != second || !bytes.Equal(looks[0].Sources, looks[1].Sources) {
		t.Errorf("the looks do not agree\nfirst: %s %s %s\nsecond: %s %s %s", looks[0].Status, first, looks[0].Sources, looks[1].Status, second, looks[1].Sources)
	}
	say(t, "The first look said "+looks[0].Status+", the second one "+looks[1].Status+", "+strings.TrimSpace(asText(t, len(looks[1].NotSaved)))+" changes wait for the person.")
}

func asText(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
