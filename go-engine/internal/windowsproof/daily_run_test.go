// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/gofrs/flock"
	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// holdPackageManagers is another run of Endstate that uses the package managers. A daily run waits for
// it, so a test can look at its processes for as long as it wants.
func holdPackageManagers(t *testing.T) (free func()) {
	t.Helper()
	if err := os.MkdirAll(config.UserDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(filepath.Join(config.UserDir(), "package-managers.lock"))
	if locked, err := lock.TryLock(); err != nil || !locked {
		t.Fatalf("the lock of the package managers is not free: %v", err)
	}
	t.Cleanup(func() { _ = lock.Unlock() })
	return func() { _ = lock.Unlock() }
}

func processesOf(t *testing.T, path string) (list []proclist.Process) {
	t.Helper()
	all, err := proclist.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, process := range all {
		if strings.EqualFold(process.Name, filepath.Base(path)) && strings.EqualFold(proclist.Path(process.ID), path) {
			list = append(list, process)
		}
	}
	slices.SortFunc(list, func(a, b proclist.Process) int { return int(int64(a.Born) - int64(b.Born)) })
	return list
}

// twoProcesses waits for the process that somebody started and for the one without a window.
func twoProcesses(t *testing.T, engine string) (list []proclist.Process) {
	t.Helper()
	if !waitFor(time.Minute, func() bool { list = processesOf(t, engine); return len(list) >= 2 }) {
		return list
	}
	time.Sleep(time.Second) // a third one would come now
	if list = processesOf(t, engine); len(list) != 2 || list[1].Parent != list[0].ID {
		t.Fatalf("not one process and its child: %+v", list)
	}
	return list
}

// finished waits for the result of a daily run and for the end of its processes.
func finished(t *testing.T, engine string) {
	t.Helper()
	var last *schedule.LastRun
	if !waitFor(5*time.Minute, func() bool {
		last, _ = schedule.ReadLastRun(lastRunPath(engine))
		return last != nil && last.Status != "running"
	}) {
		t.Fatalf("the daily run left no result: %+v", last)
	}
	if last.Status != "completed" || last.Error != nil || last.Save == nil || last.Save.Status != "no_save" {
		text, _ := json.Marshal(last)
		t.Errorf("the result of the daily run: %s", text)
	}
	if !waitFor(time.Minute, func() bool { return len(processesOf(t, engine)) == 0 }) {
		t.Errorf("a process of the daily run stays: %+v", processesOf(t, engine))
	}
}

// startTask lets Windows start the daily run now, and says whether it did. Windows starts it only while
// the person is signed in, and a computer of GitHub may have nobody signed in. The same task then runs
// for the account without a session, which needs no other change of it.
func startTask(t *testing.T, engine string) []proclist.Process {
	t.Helper()
	tool(t, "schtasks", "/Run", "/TN", schedule.TaskName)
	list := twoProcesses(t, engine)
	if len(list) == 2 {
		say(t, "Windows started the daily run in the session of the person who is signed in.")
		return list
	}
	say(t, "NOT proven here: the start in the session of the person. Windows did not start it there within a minute, and it knows these sessions: "+sessions())
	putXML(t, strings.Replace(mustTask(t), "<LogonType>InteractiveToken</LogonType>", "<LogonType>S4U</LogonType>", 1))
	tool(t, "schtasks", "/Run", "/TN", schedule.TaskName)
	if list = twoProcesses(t, engine); len(list) != 2 {
		t.Fatalf("Windows does not start the daily run: %+v\n%s", list, tool(t, "schtasks", "/Query", "/TN", schedule.TaskName, "/V", "/FO", "LIST"))
	}
	say(t, "Windows started the same daily run for the account without a session.")
	return list
}

func sessions() string {
	var first *windows.WTS_SESSION_INFO
	var count uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &first, &count); err != nil {
		return err.Error()
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(first)))
	var own uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own)
	text := fmt.Sprintf("this test runs in session %d", own)
	for _, session := range unsafe.Slice(first, count) {
		text += fmt.Sprintf("; %d %s, state %d", session.SessionID, windows.UTF16PtrToString(session.WindowStationName), session.State)
	}
	return text
}

func TestWindowsStartsTheDailyRun(t *testing.T) {
	proves(t, "Windows starts the task that Endstate made, one second process does the work, and the result is written")
	engine := installedEngine(t)
	fresh(t)
	if set := turn(t, engine, "on"); !set.Daily.on() {
		t.Fatalf("on: %+v", set)
	}
	free := holdPackageManagers(t)
	startTask(t, engine)
	free()
	finished(t, engine)
}

// inOwnConsole starts a program as the Task Scheduler does: with a console that no other program has.
func inOwnConsole(t *testing.T, path string, args ...string) {
	t.Helper()
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{path}, args...)))
	if err != nil {
		t.Fatal(err)
	}
	var started windows.ProcessInformation
	info := windows.StartupInfo{}
	info.Cb = uint32(unsafe.Sizeof(info))
	if err := windows.CreateProcess(nil, line, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &info, &started); err != nil {
		t.Fatal(err)
	}
	_ = windows.CloseHandle(started.Thread)
	t.Cleanup(func() {
		_ = windows.TerminateProcess(started.Process, 1) // it has ended already when all went well
		_ = windows.CloseHandle(started.Process)
	})
}

// openWindows gives the windows that a person could see, with their class.
func openWindows() map[windows.HWND]string {
	list := map[windows.HWND]string{}
	_ = windows.EnumWindows(windows.NewCallback(func(window windows.HWND, _ uintptr) uintptr {
		if windows.IsWindowVisible(window) {
			name := make([]uint16, 256)
			_, _ = windows.GetClassName(window, &name[0], int32(len(name)))
			list[window] = windows.UTF16ToString(name)
		}
		return 1
	}), nil)
	return list
}

func newWindows(before map[windows.HWND]string) (classes []string) {
	now := openWindows()
	maps.DeleteFunc(now, func(window windows.HWND, _ string) bool { _, was := before[window]; return was })
	return slices.Collect(maps.Values(now))
}

func TestTheDailyRunHidesItsWindow(t *testing.T) {
	proves(t, "a daily run that got a window of its own goes on in one second process without it")
	engine := installedEngine(t)
	fresh(t)
	if set := turn(t, engine, "on"); !set.Daily.on() {
		t.Fatalf("on: %+v", set)
	}
	free := holdPackageManagers(t)

	before := openWindows()
	inOwnConsole(t, filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe"), "-n", "8", "127.0.0.1")
	canSee := waitFor(5*time.Second, func() bool { return len(newWindows(before)) > 0 })
	if !waitFor(time.Minute, func() bool { return len(newWindows(before)) == 0 }) {
		t.Fatal("the window of the other program stays")
	}

	inOwnConsole(t, engine, schedule.RunArgs(rootOf(engine), "")...)
	if list := twoProcesses(t, engine); len(list) != 2 {
		t.Fatalf("there is no second process: %+v", list)
	}
	switch left := newWindows(before); {
	case !canSee:
		say(t, "NOT proven here: that the window is gone. This session shows no window, not even that of another program.")
	case len(left) > 0:
		t.Errorf("a window stays open during the daily run: %v", left)
	default:
		say(t, "The window of another program is seen, and during the daily run there is none.")
	}
	free()
	finished(t, engine)
}

// shownNames says how schtasks writes the name of the test folder in the present code page, as the bytes of
// its pipe.
func shownNames(t *testing.T) (shown []string) {
	t.Helper()
	out := []byte(tool(t, "schtasks", "/Query", "/TN", schedule.TaskName, "/XML"))
	if len(out) > 1 && (out[1] == 0 || out[0] == 0xff && out[1] == 0xfe) {
		return []string{"UTF-16"}
	}
	for _, part := range regexp.MustCompile(`(?i)Example ([^\\]*)\\bin`).FindAllSubmatch(out, -1) {
		shown = append(shown, fmt.Sprintf("%q", part[1]))
	}
	slices.Sort(shown)
	return slices.Compact(shown)
}

// Each folder has letters that some of the code pages do not have. Whatever the console makes of them,
// Endstate knows its own task again, and never writes a damaged path into it.
func TestLettersOfOtherLanguagesInThePath(t *testing.T) {
	proves(t, "a folder with letters of other languages stays right in the task, and each command works on it, with the code pages 437, 850, 1252 and 65001")
	for _, name := range []string{"Zürich", "Łódź", "Ζωή", "Пример", "東京"} {
		engine := filepath.Join(os.Getenv("RUNNER_TEMP"), "Example "+name, "bin", "lib", "endstate.exe")
		raw, err := os.ReadFile(installedEngine(t))
		if err != nil {
			t.Fatal(err)
		}
		write(t, engine, raw)
		write(t, filepath.Join(rootOf(engine), "modules", "apps", "none.txt"), nil) // it makes this folder the root
		for _, page := range []uint32{437, 850, 1252, 65001} {
			t.Run(fmt.Sprintf("%s in %d", name, page), func(t *testing.T) {
				fresh(t)
				if err := os.RemoveAll(filepath.Join(rootOf(engine), "state")); err != nil {
					t.Fatal(err)
				}
				console(t, page)
				right := func(when string) {
					t.Helper()
					text := mustTask(t)
					for _, path := range []string{engine, rootOf(engine)} {
						if !strings.Contains(text, forXML.Replace(path)+"<") && !strings.Contains(text, path+`"`) && !strings.Contains(text, path+"&quot;") {
							t.Fatalf("%s: the task has not the path %s:\n%s", when, path, text)
						}
					}
					if is := status(t, engine); !is.Daily.on() || is.Daily.Reason != "" {
						t.Errorf("%s: the status is %+v", when, is)
					}
				}
				gone := func(when string) {
					t.Helper()
					if text, there := taskFile(t); there {
						t.Errorf("%s: the task stays:\n%s", when, text)
					}
					if is := status(t, engine); is.Daily.on() || is.Daily.Reason != "" {
						t.Errorf("%s: the status is %+v", when, is)
					}
				}
				if set := turn(t, engine, "on"); !set.Daily.on() || set.Daily.Reason != "" {
					t.Fatalf("on: %+v", set)
				}
				right("on")
				say(t, fmt.Sprintf("With code page %d, schtasks writes the folder name %s as %s.", page, name, strings.Join(shownNames(t), " and ")))
				if again := turn(t, engine, "on"); !again.Daily.on() || again.Daily.Reason != "" {
					t.Errorf("on again: %+v", again)
				}
				right("on again")

				free := holdPackageManagers(t)
				startTask(t, engine)
				free()
				finished(t, engine)

				enableTwice(t, engine, "--interval", "weekly", "--time", "08:15")
				right("the check")
				if set := turn(t, engine, "off"); !set.Daily.on() {
					t.Errorf("the check lost its daily run: %+v", set)
				}
				right("off, with the check")
				good[json.RawMessage](t, engine, "schedule", "disable")
				gone("disable")

				if set := turn(t, engine, "on"); !set.Daily.on() {
					t.Errorf("on after disable: %+v", set)
				}
				if set := turn(t, engine, "off"); set.Daily.on() || set.Daily.Reason != "" {
					t.Errorf("off: %+v", set)
				}
				gone("off")
			})
		}
	}
}
