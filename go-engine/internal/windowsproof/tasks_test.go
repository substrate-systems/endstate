// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// taskFile is the task as Windows itself keeps it. No console and no code page is between, so it shows
// what really is there.
func taskFile(t *testing.T) (text string, there bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "Tasks", schedule.TaskName))
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte{0xff, 0xfe}) {
		return string(raw), true
	}
	units := make([]uint16, len(raw)/2-1)
	if _, err := binary.Decode(raw[2:], binary.LittleEndian, units); err != nil {
		t.Fatal(err)
	}
	return string(utf16.Decode(units)), true
}

// taskWritten is when Windows wrote the task last. A task that is made again can have the same text.
func taskWritten(t *testing.T) time.Time {
	t.Helper()
	info, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "Tasks", schedule.TaskName))
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

// enableTwice registers the same check again, as the app does at each start.
func enableTwice(t *testing.T, engine string, flags ...string) {
	t.Helper()
	enable := append([]string{"schedule", "enable", "--manifest", smallManifest(t)}, flags...)
	good[json.RawMessage](t, engine, enable...)
	made, at := mustTask(t), taskWritten(t)
	good[json.RawMessage](t, engine, enable...)
	if now := mustTask(t); now != made || !taskWritten(t).Equal(at) {
		t.Errorf("the same check again made a new task:\n%s\nafter\n%s", now, made)
	}
}

func mustTask(t *testing.T) string {
	t.Helper()
	text, there := taskFile(t)
	if !there {
		t.Fatal("Windows has no daily run")
	}
	return text
}

func accountID(t *testing.T) string {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return me.Uid
}

var forXML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func program(path string, args ...string) string {
	return "<Exec><Command>" + forXML.Replace(path) + "</Command><Arguments>" + forXML.Replace(quoted(args)) + "</Arguments></Exec>"
}

// quoted writes a command line for arguments without quotes and without a slash at their end.
func quoted(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return `"` + strings.Join(args, `" "`) + `"`
}

// putTask makes a task with the name of the daily run. No code of Endstate writes it.
func putTask(t *testing.T, account, actions string, more ...string) string {
	t.Helper()
	text := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><CalendarTrigger><StartBoundary>2099-01-01T09:00:00</StartBoundary><ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>` + account + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Actions Context="Author">` + actions + `</Actions>
</Task>`
	return putXML(t, text, more...)
}

func putXML(t *testing.T, text string, more ...string) string {
	t.Helper()
	raw := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		raw = binary.LittleEndian.AppendUint16(raw, unit)
	}
	file := write(t, filepath.Join(t.TempDir(), "task.xml"), raw)
	tool(t, "schtasks", append([]string{"/Create", "/F", "/TN", schedule.TaskName, "/XML", file}, more...)...)
	return mustTask(t)
}

type daily struct {
	Registered *bool  `json:"registered"`
	Interval   string `json:"interval"`
	Reason     string `json:"reason"`
}

func (d daily) on() bool { return d.Registered != nil && *d.Registered }

type switched struct {
	SaveChanges *bool `json:"saveChanges"`
	Daily       daily `json:"daily"`
}

func status(t *testing.T, engine string) switched {
	return good[switched](t, engine, "schedule", "status")
}
func turn(t *testing.T, engine, way string) switched {
	return good[switched](t, engine, "schedule", "set", "--save-changes", way)
}

// staysUntouched calls every command that could change the daily run, and compares the task after each.
func staysUntouched(t *testing.T, was, reason string) {
	t.Helper()
	engine := installedEngine(t)
	for _, step := range []struct {
		args []string
		says string
	}{
		{[]string{"set", "--save-changes", "on"}, reason},
		{[]string{"status"}, reason},
		{[]string{"enable", "--manifest", smallManifest(t)}, reason},
		{[]string{"set", "--save-changes", "off"}, reason},
		{[]string{"disable"}, reason},
		{[]string{"status"}, ""}, // nobody wants a daily run now, so there is nothing to say
	} {
		name := "schedule " + strings.Join(step.args, " ")
		a := run(t, engine, append([]string{"schedule"}, step.args...)...)
		says := a.reason()
		if a.Success {
			var data switched
			if err := json.Unmarshal(a.Data, &data); err != nil {
				t.Fatal(err)
			}
			says = data.Daily.Reason
		}
		if says != step.says {
			t.Errorf("%s says %q, not %q: %s", name, says, step.says, a.Data)
		}
		if now, there := taskFile(t); !there || now != was {
			t.Fatalf("%s changed the task\nbefore: %s\nafter: %s", name, was, now)
		}
	}
}

func TestATaskOfSomebodyElseStays(t *testing.T) {
	proves(t, "a task that Endstate did not make stays exactly as it is, whatever the person switches in Endstate")
	engine := installedEngine(t)
	other := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	theirs := program(other, "/d", "/c", "exit 0")
	ours := program(engine, schedule.RunArgs(rootOf(engine), "")...)
	for name, actions := range map[string]string{
		"another program":                        theirs,
		"Endstate with another command":          program(engine, "schedule", "status", "--json"),
		"the daily run with something behind it": ours + theirs,
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			staysUntouched(t, putTask(t, accountID(t), actions), "OWNERSHIP_CONFLICT")
		})
	}
}

func TestTheOwnTaskIsKnownAgain(t *testing.T) {
	proves(t, "Endstate knows its own task again, also one that an older version made, and takes it away when nobody wants it")
	engine := installedEngine(t)
	fresh(t)

	if set := turn(t, engine, "on"); !set.Daily.on() || set.Daily.Interval != "daily" {
		t.Fatalf("on: %+v", set)
	}
	made := mustTask(t)
	for _, part := range []string{
		"<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>", "<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>",
		"<StartWhenAvailable>true</StartWhenAvailable>", accountID(t),
	} {
		if !strings.Contains(made, part) {
			t.Errorf("Windows did not keep %s:\n%s", part, made)
		}
	}
	if set := turn(t, engine, "on"); !set.Daily.on() || mustTask(t) != made {
		t.Errorf("the second time changed something: %+v\n%s", set, mustTask(t))
	}
	if is := status(t, engine); !is.Daily.on() || is.Daily.Reason != "" {
		t.Errorf("status: %+v", is)
	}
	enableTwice(t, engine, "--interval", "weekly", "--time", "09:00")
	good[json.RawMessage](t, engine, "schedule", "disable")
	if set := turn(t, engine, "off"); set.Daily.on() || set.Daily.Reason != "" {
		t.Errorf("off: %+v", set)
	}
	if text, there := taskFile(t); there {
		t.Errorf("the task stays:\n%s", text)
	}
}

// Endstate compares the conditions word for word with the answer of schtasks. When Windows writes one another
// way or leaves it out, each start of the app makes a new task, and a missed run is not made up for.
func TestWindowsGivesTheConditionsBackWordForWord(t *testing.T) {
	proves(t, "schtasks /Query /XML has the three conditions of the task word for word as Endstate wrote them")
	engine := installedEngine(t)
	fresh(t)
	if set := turn(t, engine, "on"); !set.Daily.on() {
		t.Fatalf("on: %+v", set)
	}
	answer := strings.NewReplacer("\x00", "", "\xff\xfe", "").Replace(tool(t, "schtasks", "/Query", "/TN", schedule.TaskName, "/XML"))
	for _, want := range []string{
		"<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>", "<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>",
		"<StartWhenAvailable>true</StartWhenAvailable>",
	} {
		if strings.Contains(answer, want) {
			continue
		}
		name, _, _ := strings.Cut(want[1:], ">")
		shown := "nothing"
		if _, rest, there := strings.Cut(answer, "<"+name); there {
			line, _, _ := strings.Cut(rest, "\n")
			shown = "<" + name + strings.TrimSpace(line)
		}
		say(t, "Windows shows `"+shown+"` for `"+want+"`.")
		t.Errorf("%s is not in the answer:\n%s", want, answer)
	}
}

func TestTheTaskOfAnOlderVersionIsKnownAgain(t *testing.T) {
	proves(t, "a task that an older version made with /Create /TR goes on, and the daily check and its end work on it")
	engine := installedEngine(t)
	command := quoted(append([]string{engine}, schedule.RunArgs(rootOf(engine), "")...))
	for _, interval := range []string{"daily", "weekly"} {
		t.Run(interval, func(t *testing.T) {
			fresh(t)
			tool(t, "schtasks", "/Create", "/F", "/SC", strings.ToUpper(interval), "/ST", "09:00", "/TN", schedule.TaskName, "/TR", command, "/RL", "LIMITED", "/IT")
			made := mustTask(t)
			if is := status(t, engine); !is.Daily.on() || is.Daily.Interval != interval {
				t.Fatalf("status: %+v\n%s", is, made)
			}
			set, now := turn(t, engine, "on"), mustTask(t)
			if !set.Daily.on() || set.Daily.Interval != interval || !strings.Contains(now, "T09:00:00") || now == made {
				t.Errorf("on: %+v\n%s", set, now)
			}
			// A task of today starts on battery and after a missed time, so the next turn leaves it as it is.
			if turn(t, engine, "on"); mustTask(t) != now {
				t.Errorf("the task was made again:\n%s", mustTask(t))
			}
			good[json.RawMessage](t, engine, "schedule", "enable", "--manifest", smallManifest(t), "--interval", interval, "--time", "08:15")
			if now = mustTask(t); !strings.Contains(now, "T08:15:00") {
				t.Errorf("the daily check did not get its time:\n%s", now)
			}
			if set := turn(t, engine, "off"); !set.Daily.on() {
				t.Errorf("the check lost its daily run: %+v", set)
			}
			good[json.RawMessage](t, engine, "schedule", "disable")
			if text, there := taskFile(t); there {
				t.Errorf("the task stays:\n%s", text)
			}
		})
	}
}

// Each release wrote the task with /Create /TR, and the older ones put quotes around the root alone. The root
// decides nothing: the engine alone has none, and one on a drive ends with a slash.
func TestEachFormOfAnOlderTaskIsRemoved(t *testing.T) {
	proves(t, "a task of /Create /TR is recognised and removed by each command, with whatever root an older version wrote")
	engine := installedEngine(t)
	for name, command := range map[string]string{
		"before 2.35":                  `"` + engine + `" schedule run --root "` + rootOf(engine) + `" --json`,
		"before 2.35, a whole drive":   `"` + engine + `" schedule run --root "C:\" --json`,
		"since 2.35":                   quoted(append([]string{engine}, schedule.RunArgs(rootOf(engine), "")...)),
		"since 2.35, a whole drive":    quoted([]string{engine, "schedule", "run", "--root", `C:\\`, "--json"}),
		"since 2.35, no root":          quoted(append([]string{engine}, schedule.RunArgs("", "")...)),
		"since 2.35, a relative root":  quoted(append([]string{engine}, schedule.RunArgs(".", "")...)),
		"since 2.35, a folder is gone": quoted(append([]string{engine}, schedule.RunArgs(`C:\it is gone`, "")...)),
	} {
		for _, end := range [][]string{{"set", "--save-changes", "off"}, {"disable"}} {
			t.Run(name+", "+end[0], func(t *testing.T) {
				fresh(t)
				tool(t, "schtasks", "/Create", "/F", "/SC", "DAILY", "/ST", "09:00", "/TN", schedule.TaskName, "/TR", command, "/RL", "LIMITED", "/IT")
				made := mustTask(t)
				if is := status(t, engine); !is.Daily.on() || is.Daily.Reason != "" {
					t.Errorf("status: %+v\n%s", is, made)
				}
				good[json.RawMessage](t, engine, append([]string{"schedule"}, end...)...)
				if text, there := taskFile(t); there {
					t.Errorf("the task stays:\n%s", text)
				}
				if is := status(t, engine); is.Daily.on() || is.Daily.Reason != "" {
					t.Errorf("afterwards, the status is %+v", is)
				}
			})
		}
	}
}
