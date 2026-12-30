// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// taskOff is in the XML of a task that somebody turned off, for the task or for its trigger.
const taskOff = "<Enabled>false</Enabled>"

// taskConditions are the conditions that Endstate sets. Tasks of earlier versions do not have them.
var taskConditions = []string{
	"<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>",
	"<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>",
	"<StartWhenAvailable>true</StartWhenAvailable>",
}

// parseTask reads the daily run from the XML of a task. Another task can have the name of the one of
// Endstate, so it gives an error for each task that this engine may not touch. Endstate is what it always
// wrote: one action, a program with its name, and the arguments of the daily run. The values of the
// folders decide nothing, because each version wrote other ones.
func parseTask(text string) (*DailyRun, error) {
	var task struct {
		Triggers []struct {
			Start  string `xml:"StartBoundary"`
			Weekly *struct {
				Days struct {
					Each []struct{ XMLName xml.Name } `xml:",any"`
				} `xml:"DaysOfWeek"`
			} `xml:"ScheduleByWeek"`
		} `xml:"Triggers>CalendarTrigger"`
		Account []string `xml:"Principals>Principal>UserId"`
		Actions struct {
			Each []struct {
				XMLName   xml.Name
				Command   []string
				Arguments []string
			} `xml:",any"`
		}
	}
	decoder := xml.NewDecoder(strings.NewReader(text))
	// The declaration says UTF-16, and the text is decoded already.
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := decoder.Decode(&task); err != nil {
		return nil, registrationError("inspect", "INSPECTION_FAILED", err)
	}
	actions := task.Actions.Each
	if len(actions) != 1 || actions[0].XMLName.Local != "Exec" || len(actions[0].Command) != 1 || len(actions[0].Arguments) != 1 {
		return nil, foreignTask("it does not start exactly one program")
	}
	program := strings.TrimSpace(actions[0].Command[0])
	if len(program) > 1 && program[0] == '"' && program[len(program)-1] == '"' { // Windows keeps the quotes of /TR
		program = program[1 : len(program)-1]
	}
	command := append([]string{program}, taskArguments(actions[0].Arguments[0])...)
	own, _ := os.Executable()
	if !isEngine(program, own) || !isDailyRun(command[1:]) {
		return nil, foreignTask("it does not start the daily run of Endstate")
	}
	for _, account := range task.Account {
		if account = strings.TrimSpace(account); account == "" {
			continue
		}
		if !isAccountID(account) { // a task that somebody made with a name and a password has the name
			name := account
			if account = accountIDFn(name); !isAccountID(account) {
				return nil, &RegistrationError{Phase: "preflight", Reason: "ACCOUNT_UNKNOWN", Detail: "Windows does not say now which account " + TaskName + " belongs to",
					Remedy: "Try again when this computer reaches the network of its accounts. When the task is yours, you can also delete " + TaskName + " in the Task Scheduler and turn the daily run on again."}
			}
		}
		if me := ownAccountFn(); isAccountID(me) && isAccountID(account) && !strings.EqualFold(me, account) {
			return nil, &RegistrationError{Phase: "preflight", Reason: "OTHER_ACCOUNT", Detail: TaskName + " belongs to another account of this computer",
				Remedy: "Endstate can save by itself for one account of a computer. Turn the daily run off in the other account first."}
		}
	}
	run := &DailyRun{
		Command: command, console: true, Interval: "daily", Idle: strings.Contains(text, taskOff),
		LostLetters: slices.ContainsFunc(command, func(part string) bool {
			return strings.ContainsAny(strings.TrimPrefix(part, `\\?\`), lostLetter)
		}),
		complete: !slices.ContainsFunc(taskConditions, func(condition string) bool { return !strings.Contains(text, condition) }),
	}
	if len(task.Triggers) > 0 {
		first := task.Triggers[0]
		start, err := time.Parse("2006-01-02T15:04", first.Start[:min(len(first.Start), 16)])
		if err == nil {
			run.Time, run.day = start.Format("15:04"), start.Weekday().String()
		}
		if first.Weekly != nil {
			run.Interval = "weekly"
			if days := first.Weekly.Days.Each; len(days) > 0 {
				run.day = days[0].XMLName.Local
			}
		}
	}
	return run, nil
}

// lostLetter has what a console shows for a letter that it does not know. No path of Windows has these signs.
const lostLetter = "?\ufffd"

// couldShow says that a console can show a text so. For a letter that it does not know, it shows a sign or a
// letter that looks alike, as L for Ł. One letter can be two units, and each is lost alone.
func couldShow(shown, text string) bool {
	units := utf16.Encode([]rune(text))
	seen := utf16.Encode([]rune(shown))
	for i := range seen {
		if i >= len(units) || seen[i] != units[i] && units[i] < 0x80 {
			return false
		}
	}
	return len(seen) == len(units)
}

// isAs says that the task does already what the intent wants. When a letter can be another one, the notes of
// Endstate have to say so too.
func (d *DailyRun) isAs(intent Intent) bool {
	if d == nil || d.Idle || !d.complete || d.Interval != intent.Interval || d.Time != intent.Time {
		return false
	}
	return slices.EqualFunc(d.Command, append([]string{intent.Executable}, intent.Args...), func(shown, wanted string) bool {
		return shown == wanted || intent.Recorded && couldShow(shown, wanted)
	})
}

func foreignTask(why string) error {
	return &RegistrationError{Phase: "preflight", Reason: "OWNERSHIP_CONFLICT", Detail: TaskName + " is not a task of Endstate: " + why,
		Remedy: "The Task Scheduler has a task with the name " + TaskName + " that Endstate did not make. Rename or delete it there, then try again."}
}

// engineProgram is the full path of a file with the name of Endstate. A download can have more behind the
// name, as in "endstate (1).exe".
var engineProgram = regexp.MustCompile(`(?i)^([a-z]:\\|\\\\)([^"]*\\)?endstate([^a-z0-9\\"][^\\"]*)?\.exe$`)

// isEngine says by its path that a program is Endstate. Nobody starts it to find out. own is this engine,
// whatever the name of its file.
func isEngine(program, own string) bool {
	return engineProgram.MatchString(program) || strings.EqualFold(program, own) || couldShow(program, own)
}

// isDailyRun says that RunArgs wrote the arguments, for whatever folders, and that nobody added one.
func isDailyRun(args []string) bool {
	run := DailyRun{Command: args}
	return slices.Equal(args, RunArgs(run.Argument("--root"), run.Argument("--state-root")))
}

// taskArguments are the arguments of a task. Before version 2.35, Endstate wrote quotes around the root and
// nothing else, so a root with a slash at its end took the last option in.
func taskArguments(line string) []string {
	args := windowsArguments(line)
	if last := len(args) - 1; last >= 0 {
		if root, cut := strings.CutSuffix(args[last], `" --json`); cut {
			args = append(args[:last], root+`\`, "--json")
		}
	}
	return args
}

// ownAccountFn is a seam for tests.
var ownAccountFn = func() string {
	if account, err := user.Current(); err == nil {
		return account.Uid
	}
	return ""
}

// accountIDFn gives the ID of an account by its name, and nothing for a name that Windows does not know now,
// as without the network of a company. It is a seam for tests.
var accountIDFn = func(name string) string {
	if account, err := user.Lookup(name); err == nil {
		return account.Uid
	}
	return ""
}

// isAccountID says that Windows gave the ID of an account and not its name.
func isAccountID(account string) bool { return strings.HasPrefix(strings.ToUpper(account), "S-1-") }

// newTask is the XML of a daily run. The options of /Create would not start it on battery, and would let
// a day pass on which the computer was off at that time.
// A weekly one keeps the day of the task before it.
func newTask(intent Intent, now time.Time, before *DailyRun) (string, error) {
	if intent.Interval != "daily" && intent.Interval != "weekly" {
		return "", errors.New("interval must be daily or weekly")
	}
	at, err := time.Parse("15:04", intent.Time)
	if err != nil {
		return "", err
	}
	// Windows reads the start as a time on the clock. UTC has each of them, also the hour that is
	// skipped when summer time begins, so that hour does not move the daily run for good.
	start := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC)
	// Windows would make up for a start that is already over, and so run at once.
	if start.Format("15:04") <= now.Format("15:04") {
		start = start.AddDate(0, 0, 1)
	}
	if intent.Interval == "weekly" && before != nil && before.Interval == "weekly" {
		for i := range 7 {
			if day := start.AddDate(0, 0, i); day.Weekday().String() == before.day {
				start = day
				break
			}
		}
	}
	days := "<ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay>"
	if intent.Interval == "weekly" {
		days = "<ScheduleByWeek><WeeksInterval>1</WeeksInterval><DaysOfWeek><" + start.Weekday().String() + " /></DaysOfWeek></ScheduleByWeek>"
	}
	account := ""
	if own := ownAccountFn(); isAccountID(own) {
		account = "<UserId>" + escaped(own) + "</UserId>"
	}
	args := make([]string, len(intent.Args))
	for i, arg := range intent.Args {
		args[i] = windowsArgument(arg)
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><CalendarTrigger><StartBoundary>` + start.Format("2006-01-02T15:04:05") + `</StartBoundary>` + days + `</CalendarTrigger></Triggers>
  <Principals><Principal id="Author">` + account + `<LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    ` + strings.Join(taskConditions, "\n    ") + `
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author"><Exec><Command>` + escaped(intent.Executable) + `</Command><Arguments>` + escaped(strings.Join(args, " ")) + `</Arguments></Exec></Actions>
</Task>
`, nil
}

func escaped(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text)) // a strings.Builder takes everything
	return out.String()
}

// windowsArguments takes a command line apart by the rules of CommandLineToArgvW, as the program itself
// does. It is the reverse of windowsArgument.
func windowsArguments(line string) (args []string) {
	var arg strings.Builder
	quoted, started, slashes := false, false, 0
	flush := func() {
		arg.WriteString(strings.Repeat(`\`, slashes))
		slashes = 0
	}
	for _, c := range line {
		switch {
		case c == '\\':
			slashes++
			started = true
			continue
		case c == '"':
			arg.WriteString(strings.Repeat(`\`, slashes/2))
			if slashes%2 == 1 {
				arg.WriteByte('"')
			} else {
				quoted = !quoted
			}
			slashes, started = 0, true
			continue
		}
		flush()
		if (c == ' ' || c == '\t') && !quoted {
			if started {
				args = append(args, arg.String())
				arg.Reset()
				started = false
			}
			continue
		}
		arg.WriteRune(c)
		started = true
	}
	if flush(); started {
		args = append(args, arg.String())
	}
	return args
}

// consoleText is the output of a Windows program that writes UTF-16 to a console and the code page of
// the console to a pipe.
func consoleText(out []byte) string {
	if bytes.HasPrefix(out, []byte{0xff, 0xfe}) || len(out) > 1 && out[1] == 0 {
		units := make([]uint16, 0, len(out)/2)
		for ; len(out) > 1; out = out[2:] {
			units = append(units, binary.LittleEndian.Uint16(out))
		}
		return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
	}
	if utf8.Valid(out) {
		return strings.TrimPrefix(string(out), "\ufeff")
	}
	return fromConsolePage(out)
}

// utf16Text is text as the declaration of the XML of a task promises it.
func utf16Text(text string) []byte {
	out := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		out = binary.LittleEndian.AppendUint16(out, unit)
	}
	return out
}
