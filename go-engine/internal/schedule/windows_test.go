// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// windowsScheduler puts a schtasks in front that has at most one task, in the file that it returns. changes
// says what somebody changed.
func windowsScheduler(t *testing.T) (file string, changes func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("isolated POSIX executable boundary; native Windows acceptance is separate")
	}
	dir := t.TempDir()
	file = filepath.Join(dir, "task.xml")
	script := `#!/bin/sh
case "$1" in
/Query)
  if [ "$2" = /FO ]; then [ -e "$ENDSTATE_TEST_TASK" ] && printf '"\\Endstate\\DriftCheck","N/A","Ready"\n'; exit 0; fi
  cat "$ENDSTATE_TEST_TASK" ;;
/Create) echo "$1" >>"$ENDSTATE_TEST_TASK.log"; while [ $# -gt 1 ]; do [ "$1" = /XML ] && cp "$2" "$ENDSTATE_TEST_TASK"; shift; done ;;
/Delete) echo "$*" >>"$ENDSTATE_TEST_TASK.log"; rm "$ENDSTATE_TEST_TASK" ;;
*) exit 9 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "schtasks"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ENDSTATE_TEST_TASK", file)
	return file, func() []string {
		log, _ := os.ReadFile(file + ".log")
		return strings.FieldsFunc(string(log), func(c rune) bool { return c == '\n' })
	}
}

func ownAccount(t *testing.T, id string) {
	before := ownAccountFn
	ownAccountFn = func() string { return id }
	t.Cleanup(func() { ownAccountFn = before })
	byName := accountIDFn
	accountIDFn = func(name string) string {
		return map[string]string{`PC\me`: id, `PC\Zürich`: id, "other": "S-1-5-21-2"}[name]
	}
	t.Cleanup(func() { accountIDFn = byName })
}

// Windows gives the account of a task by its ID, or by the name that somebody made the task with.
func TestTheAccountOfTheTask(t *testing.T) {
	ownAccount(t, "S-1-5-21-1")
	for account, reason := range map[string]string{
		"S-1-5-21-1": "", " s-1-5-21-1 ": "", `PC\me`: "", "S-1-5-21-2": "OTHER_ACCOUNT", "other": "OTHER_ACCOUNT", " other ": "OTHER_ACCOUNT",
		"gone": "ACCOUNT_UNKNOWN", "": "",
	} {
		_, err := parseTask(strings.Replace(task, "<Settings>", "<Principals><Principal><UserId>"+account+"</UserId></Principal></Principals><Settings>", 1))
		var detail *RegistrationError
		if errors.As(err, &detail) != (reason != "") || detail != nil && detail.Reason != reason || detail == nil && err != nil {
			t.Errorf("%q: %v", account, err)
		}
	}
}

func TestTheDailyRunOnWindows(t *testing.T) {
	file, changes := windowsScheduler(t)
	ownAccount(t, "S-1-5-21-1")
	reg, cfg, saves := &SchtasksRegistrar{}, &Config{}, 0
	save := func() error { saves++; return nil }
	intent := Intent{Executable: `C:\R&D\endstate.exe`, Args: RunArgs(`C:\a folder\`, `D:\state`), Interval: "weekly", Time: "10:30"}
	if err := reg.Enable(context.Background(), intent, cfg, save); err != nil || !cfg.Enabled || saves != 1 || cfg.TaskName != TaskName {
		t.Fatalf("%v, %+v, %d", err, cfg, saves)
	}
	run, err := reg.Registered(context.Background())
	if want := append([]string{intent.Executable}, intent.Args...); err != nil || run == nil || !slices.Equal(run.Command, want) || run.Interval != "weekly" || run.Idle {
		t.Fatalf("%+v, %v", run, err)
	}
	if err := reg.Enable(context.Background(), intent, cfg, save); err != nil || saves != 2 || len(changes()) != 1 { // nothing changed
		t.Fatalf("%v, %d, %q", err, saves, changes())
	}
	intent.Time = "10:31"
	if err := reg.Enable(context.Background(), intent, cfg, save); err != nil { // its own task is not in the way
		t.Fatal(err)
	}
	if err := reg.Disable(context.Background(), cfg, save); err != nil || cfg.Enabled {
		t.Fatalf("%v, %+v", err, cfg)
	}
	if _, err := os.Stat(file); err == nil || !slices.Equal(changes(), []string{"/Create", "/Create", "/Delete /F /TN " + TaskName}) {
		t.Fatalf("%q", changes())
	}
	if err := reg.Disable(context.Background(), cfg, save); err != nil || len(changes()) != 3 { // there is none any more
		t.Fatalf("%v, %q", err, changes())
	}
	if err := reg.Enable(context.Background(), Intent{Executable: intent.Executable, Args: intent.Args, Interval: "daily", Time: "25:00"}, cfg, save); err == nil || cfg.Enabled || len(changes()) != 3 {
		t.Fatalf("%v, %q", err, changes())
	}
}

// The meaning of each element is at https://learn.microsoft.com/windows/win32/taskschd/task-scheduler-schema-elements
func TestTheTaskThatEndstateMakes(t *testing.T) {
	intent := Intent{Executable: `C:\R&D\endstate.exe`, Args: RunArgs(`C:\a folder\`, ""), Interval: "daily", Time: "09:00"}
	thursday := time.Date(2031, 5, 1, 8, 59, 0, 0, time.UTC)
	for name, test := range map[string]struct {
		account, interval string
		now               time.Time
		has               []string
	}{
		"before the time": {"S-1-5-21-1", "daily", thursday, []string{"<StartBoundary>2031-05-01T09:00:00<", "<UserId>S-1-5-21-1</UserId>", "<ScheduleByDay><DaysInterval>1<"}},
		"at the time":     {"S-1-5-21-1", "daily", thursday.Add(time.Minute), []string{"<StartBoundary>2031-05-02T09:00:00<"}},
		"each week":       {"S-1-5-21-1", "weekly", thursday.Add(time.Hour), []string{"<WeeksInterval>1<", "<Friday />"}},
		"account unknown": {"1000", "daily", thursday, []string{`<Principal id="Author"><LogonType>`}},
	} {
		ownAccount(t, test.account)
		intent.Interval = test.interval
		text, err := newTask(intent, test.now, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range append(test.has,
			"<DisallowStartIfOnBatteries>false<", "<StopIfGoingOnBatteries>false<", "<StartWhenAvailable>true<", "<MultipleInstancesPolicy>IgnoreNew<",
			"<LogonType>InteractiveToken<", "<RunLevel>LeastPrivilege<", `<Command>C:\R&amp;D\endstate.exe</Command>`) {
			if !strings.Contains(text, part) {
				t.Errorf("%s: no %s in\n%s", name, part, text)
			}
		}
		if run, err := parseTask(text); err != nil || run.Interval != test.interval || run.Command[0] != intent.Executable || !slices.Equal(run.Command[1:], intent.Args) {
			t.Errorf("%s: %+v, %v", name, run, err)
		}
	}
}

func TestTheTimeOfATaskWhenTheClocksChange(t *testing.T) {
	ownAccount(t, "")
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		now         time.Time
		clock, want string
	}{
		{time.Date(2031, 3, 30, 4, 30, 0, 0, zone), "02:15", "2031-03-31T02:15:00"}, // this day has no 02:15
		{time.Date(2031, 5, 1, 8, 0, 0, 0, zone), "9:00", "2031-05-01T09:00:00"},
	} {
		text, err := newTask(Intent{Interval: "daily", Time: tc.clock}, tc.now, nil)
		if err != nil || !strings.Contains(text, "<StartBoundary>"+tc.want+"<") {
			t.Errorf("at %s, want the start %s, got %s (%v)", tc.now, tc.want, text, err)
		}
	}
}

func TestATaskHasAnIntervalThatEndstateKnows(t *testing.T) {
	ownAccount(t, "")
	if text, err := newTask(Intent{Interval: "monthly", Time: "09:00"}, time.Now(), nil); err == nil {
		t.Errorf("a monthly run became %s", text)
	}
}

func TestTheProgramOfTheTask(t *testing.T) {
	own := `D:\tööls\mine.exe`
	for program, want := range map[string]bool{
		`C:\Endstate\endstate.exe`: true, `\\server\apps\ENDSTATE.exe`: true, `\\?\C:\apps\endstate.exe`: true, `E:\endstate.exe`: true, `d:\TÖÖLS\mine.exe`: true,
		`C:\Downloads\endstate (1).exe`: true, `C:\Downloads\endstate-windows-amd64.exe`: true, `C:\Users\????\endstate.exe`: true, `D:\t??ls\mine.exe`: true, `D:\t??lz\mine.exe`: false,
		`C:\tools\mine.exe`: false, `C:\tools\endstates.exe`: false, `C:\tools\my-endstate.exe`: false, `C:\tools\endstate.exe.bak`: false, `C:\tools\endstate.cmd`: false,
		`C:endstate.exe`: false, `tools\endstate.exe`: false, `C:\endstate.exe\mine.exe`: false, `C:\endstate \mine.exe`: false,
		`%LOCALAPPDATA%\endstate.exe`: false, `/bin/endstate.exe`: false, "endstate.exe": false, "": false,
	} {
		if isEngine(program, own) != want {
			t.Errorf("%s: %v", program, !want)
		}
	}
}

// notOurs are tasks with the name of the one of Endstate.
var notOurs = map[string]struct{ text, reason string }{
	"another program":     {strings.Replace(task, "endstate.exe", "mine.exe", 1), "OWNERSHIP_CONFLICT"},
	"almost the name":     {strings.Replace(task, "endstate.exe", "my-endstate.exe", 1), "OWNERSHIP_CONFLICT"},
	"no full path":        {strings.Replace(task, `C:\Users\Zürich\R&amp;D\endstate.exe`, "endstate.exe", 1), "OWNERSHIP_CONFLICT"},
	"around the engine":   {strings.NewReplacer(`C:\Users\Zürich\R&amp;D\endstate.exe`, `C:\Windows\System32\cmd.exe`, `"schedule"`, `/c endstate.exe "schedule"`).Replace(task), "OWNERSHIP_CONFLICT"},
	"another command":     {strings.Replace(task, `"run"`, `"status"`, 1), "OWNERSHIP_CONFLICT"},
	"one option more":     {strings.Replace(task, `"--json"`, `"--json" "--events"`, 1), "OWNERSHIP_CONFLICT"},
	"an option between":   {strings.Replace(task, `"--root"`, `"--quiet" "--root"`, 1), "OWNERSHIP_CONFLICT"},
	"one option less":     {strings.Replace(task, ` "--json"`, "", 1), "OWNERSHIP_CONFLICT"},
	"an option twice":     {strings.Replace(task, `"--json"`, `"--root" "D:\other" "--json"`, 1), "OWNERSHIP_CONFLICT"},
	"no arguments":        {strings.NewReplacer("<Arguments>", "<Note>", "</Arguments>", "</Note>").Replace(task), "OWNERSHIP_CONFLICT"},
	"no program":          {strings.NewReplacer("<Command>", "<Other>", "</Command>", "</Other>").Replace(task), "OWNERSHIP_CONFLICT"},
	"a second program":    {strings.Replace(task, "</Exec>", "</Exec><Exec><Command>a.exe</Command></Exec>", 1), "OWNERSHIP_CONFLICT"},
	"a second action":     {strings.Replace(task, "</Exec>", "</Exec><ShowMessage><Title>a</Title></ShowMessage>", 1), "OWNERSHIP_CONFLICT"},
	"another action":      {strings.NewReplacer("<Exec>", "<ComHandler>", "</Exec>", "</ComHandler>").Replace(task), "OWNERSHIP_CONFLICT"},
	"no action":           {strings.NewReplacer("<Actions", "<Other", "</Actions", "</Other").Replace(task), "OWNERSHIP_CONFLICT"},
	"the root last":       {strings.Replace(task, `"--root" "C:\a folder\\" "--json"`, `"--json" "--root" "C:\a folder\\"`, 1), "OWNERSHIP_CONFLICT"},
	"the state first":     {strings.Replace(task, `"--root"`, `"--state-root" "D:\state" "--root"`, 1), "OWNERSHIP_CONFLICT"},
	"another option name": {strings.Replace(task, `"--root"`, `"--roots"`, 1), "OWNERSHIP_CONFLICT"},
	"another word":        {strings.Replace(task, `"schedule"`, `"restore"`, 1), "OWNERSHIP_CONFLICT"},
	"lost, and not ours":  {strings.NewReplacer("Zürich", "Z?rich", "endstate.exe", "mine.exe").Replace(task), "OWNERSHIP_CONFLICT"},
	"lost in the command": {strings.Replace(task, `"schedule"`, `"sched?le"`, 1), "OWNERSHIP_CONFLICT"},
	"lost, other account": {strings.NewReplacer("Zürich", "Z?rich", "<Settings>", "<Principals><Principal><UserId>S-1-5-21-2</UserId></Principal></Principals><Settings>").Replace(task), "OTHER_ACCOUNT"},
	"all in one":          {strings.Replace(task, `endstate.exe"`, `endstate.exe" "schedule"`, 1), "OWNERSHIP_CONFLICT"},
	"another account":     {strings.Replace(task, "<Settings>", "<Principals><Principal><UserId>S-1-5-21-2</UserId></Principal></Principals><Settings>", 1), "OTHER_ACCOUNT"},
	"a cut text":          {task[:len(task)/2], "INSPECTION_FAILED"},
	"an error in the end": {strings.Replace(task, "</Actions>", "", 1), "INSPECTION_FAILED"},
	"no XML":              {"ERROR: Access is denied.", "INSPECTION_FAILED"},
}

// A task that Endstate did not make, or cannot read, stays as it is.
func TestATaskThatIsNotOurs(t *testing.T) {
	file, changes := windowsScheduler(t)
	ownAccount(t, "S-1-5-21-1")
	reg := &SchtasksRegistrar{}
	saved := func() error { t.Error("the config was written"); return nil }
	for name, test := range notOurs {
		if err := os.WriteFile(file, []byte(test.text), 0o600); err != nil {
			t.Fatal(err)
		}
		run, looked := reg.Registered(context.Background())
		cfg := &Config{Enabled: true}
		intent := Intent{Executable: `C:\endstate.exe`, Args: RunArgs(`C:\root`, ""), Interval: "daily", Time: "09:00"}
		for operation, err := range map[string]error{
			"registered": looked,
			"enable":     reg.Enable(context.Background(), intent, cfg, saved),
			"disable":    reg.Disable(context.Background(), cfg, saved),
		} {
			var detail *RegistrationError
			if run != nil || !errors.As(err, &detail) || detail.Reason != test.reason || (detail.Remedy == "") != (test.reason == "INSPECTION_FAILED") {
				t.Errorf("%s, %s: %+v, %v", name, operation, run, err)
			}
		}
		if text, err := os.ReadFile(file); err != nil || string(text) != test.text || len(changes()) != 0 || !cfg.Enabled {
			t.Errorf("%s: %v, %q, %+v", name, err, changes(), cfg)
		}
	}
}

// task is what Windows answers for the task of Endstate, with the parts that the engine does not know.
// https://learn.microsoft.com/windows/win32/taskschd/daily-trigger-example--xml-
const task = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Author>PC\Zürich</Author><URI>\Endstate\DriftCheck</URI></RegistrationInfo>
  <Triggers><CalendarTrigger><StartBoundary>2031-05-05T18:30:00</StartBoundary><Enabled>true</Enabled><ScheduleByWeek><WeeksInterval>1</WeeksInterval></ScheduleByWeek></CalendarTrigger></Triggers>
  <Settings><Enabled>true</Enabled><StartWhenAvailable>true</StartWhenAvailable></Settings>
  <Actions Context="Author"><Exec><Command>"C:\Users\Zürich\R&amp;D\endstate.exe"</Command><Arguments>"schedule" "run" "--root" "C:\a folder\\" "--json"</Arguments></Exec></Actions>
</Task>`

func TestTheTaskOfWindows(t *testing.T) {
	ownAccount(t, "S-1-5-21-1")
	want := []string{`C:\Users\Zürich\R&D\endstate.exe`, "schedule", "run", "--root", `C:\a folder\`, "--json"}
	daily := strings.NewReplacer("ScheduleByWeek", "ScheduleByDay", "WeeksInterval", "DaysInterval").Replace(task)
	for name, test := range map[string]struct {
		out      []byte
		interval string
		idle     bool
	}{
		"UTF-16":      {utf16Text(task), "weekly", false},
		"without BOM": {utf16Text(task)[2:], "weekly", false},
		"UTF-8":       {[]byte(task), "weekly", false},
		"no quotes":   {[]byte(strings.NewReplacer(`"C:\Users`, `C:\Users`, `.exe"`, `.exe`).Replace(daily)), "daily", false},
		"other case":  {[]byte(strings.Replace(daily, "endstate.exe", "Endstate.EXE", 1)), "daily", false},
		"own account": {[]byte(strings.Replace(daily, "<Settings>", "<Principals><Principal><UserId>S-1-5-21-1</UserId></Principal></Principals><Settings>", 1)), "daily", false},
		"a name":      {[]byte(strings.Replace(daily, "<Settings>", "<Principals><Principal><UserId>PC\\Zürich</UserId></Principal></Principals><Settings>", 1)), "daily", false},
		"turned off":  {[]byte(strings.Replace(daily, "<Settings><Enabled>true", "<Settings><Enabled>false", 1)), "daily", true},
	} {
		run, err := parseTask(consoleText(test.out))
		if run != nil && name == "other case" {
			run.Command[0] = strings.Replace(run.Command[0], "Endstate.EXE", "endstate.exe", 1)
		}
		if err != nil || !slices.Equal(run.Command, want) || run.Interval != test.interval || run.Idle != test.idle {
			t.Errorf("%s: %+v, %v", name, run, err)
		}
	}
}

// The rules are at https://learn.microsoft.com/windows/win32/api/shellapi/nf-shellapi-commandlinetoargvw
func TestArgumentsOfWindows(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		args := make([]string, random.IntN(5))
		encoded := make([]string, len(args))
		for i := range args {
			for range random.IntN(8) {
				args[i] += string([]rune(`\\" aä`)[random.IntN(6)])
			}
			encoded[i] = windowsArgument(args[i])
		}
		line := strings.Join(encoded, " ")
		if got := windowsArguments(line); !slices.Equal(got, args) {
			t.Fatalf("%s: %q, want %q", line, got, args)
		}
	}
}

// earlierTask is a task as the option /TR of an earlier release made it.
func earlierTask(command, days string) string {
	program, arguments, _ := strings.Cut(command, `.exe" `)
	return `<Task><Triggers><CalendarTrigger><StartBoundary>2031-05-05T18:30:00</StartBoundary>` + days + `</CalendarTrigger></Triggers><Actions><Exec><Command>` +
		escaped(program+`.exe"`) + `</Command><Arguments>` + escaped(arguments) + `</Arguments></Exec></Actions></Task>`
}

// Each release wrote its tasks in its own way, and each of them is still there on some computer. All of them
// can be read, changed and turned off, whatever is in the folders.
func TestEachTaskOfEachRelease(t *testing.T) {
	ownAccount(t, "S-1-5-21-1")
	const daily, weekly = "<ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay>", "<ScheduleByWeek><WeeksInterval>1</WeeksInterval></ScheduleByWeek>"
	lose := strings.NewReplacer("Ζ", "?", "ω", "?", "ή", "?", "Ж", "\ufffd")
	roots := []string{``, `.`, `C:/tools`, `E:\`, `E:`, `C:\a folder`, `C:\a folder\`, `\\?\C:\apps\engine`, `\\server\share\x`, `%ROOT%`, `C:\Ζωή`, `C:\Ж`, `C:\R&D`, `C:\it's; 50%`}
	programs := []string{`C:\Endstate\bin\lib\endstate.exe`, `C:\Users\Ζωή\endstate.exe`, `E:\endstate.exe`, `C:\Downloads\endstate (1).exe`, `\\?\C:\R&D\endstate.exe`}
	type form struct {
		text, interval, time string
		args                 []string
	}
	forms := map[string]form{}
	for _, program := range programs {
		for _, root := range roots {
			// v2.22.0 to v2.34: quotes and nothing else. A slash at the end of the root took the option after it in.
			forms["2.22 "+program+" "+root] = form{earlierTask(`"`+program+`" schedule run --root "`+root+`" --json`, daily), "daily", "18:30", RunArgs(root, "")}
			for _, state := range append(roots, `D:\state`) {
				args := RunArgs(root, state)
				encoded := make([]string, 0, 8)
				for _, arg := range append([]string{program}, args...) {
					encoded = append(encoded, windowsArgument(arg))
				}
				// v2.35: each argument with the quotes of Windows.
				forms["2.35 "+program+" "+root+" "+state] = form{earlierTask(strings.Join(encoded, " "), weekly), "weekly", "18:30", args}
				text, err := newTask(Intent{Executable: program, Args: args, Interval: "weekly", Time: "09:00"}, time.Now(), nil)
				if err != nil {
					t.Fatal(err)
				}
				forms["now "+program+" "+root+" "+state] = form{text, "weekly", "09:00", args}
			}
		}
	}
	file, _ := windowsScheduler(t)
	reg, save := &SchtasksRegistrar{}, func() error { return nil }
	checked := 0
	for name, form := range forms {
		for _, shown := range []string{form.text, lose.Replace(form.text)} {
			run, err := parseTask(shown)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			lost := shown != form.text
			if run.LostLetters != lost || run.Interval != form.interval || run.Time != form.time || !lost && !slices.Equal(run.Command[1:], form.args) {
				t.Errorf("%s: %+v, want %q", name, run, form.args)
			}
			if checked++; checked%97 != 0 { // the commands take a process each
				continue
			}
			for _, action := range []func() error{
				func() error {
					return reg.Enable(context.Background(), Intent{Executable: `C:\new\endstate.exe`, Args: RunArgs(`C:\new`, ""), Interval: "daily", Time: "08:15"}, &Config{}, save)
				},
				func() error { return reg.Disable(context.Background(), &Config{}, save) },
			} {
				if err := os.WriteFile(file, []byte(shown), 0o600); err != nil {
					t.Fatal(err)
				}
				err := action()
				now, _ := os.ReadFile(file)
				if text := consoleText(now); err != nil || text != "" && (strings.ContainsAny(text, "\ufffdΖЖ") || !strings.Contains(text, `C:\new\endstate.exe`)) {
					t.Errorf("%s: %v\n%s", name, err, text)
				}
			}
		}
	}
}

// The app registers the check at each start. A task that is as it should be stays, because a new one would
// not make up for a missed start, and a weekly one would move to another day.
func TestATaskThatIsAsItShouldBe(t *testing.T) {
	ownAccount(t, "S-1-5-21-1")
	file, changes := windowsScheduler(t)
	reg, save := &SchtasksRegistrar{}, func() error { return nil }
	good := Intent{Executable: `C:\Users\Ζωή\endstate.exe`, Args: RunArgs(`C:\Users\Ζωή`, `C:\state`), Interval: "weekly", Time: "10:30"}
	made, err := newTask(good, time.Date(2031, 5, 6, 12, 0, 0, 0, time.UTC), nil) // for a Wednesday
	if err != nil {
		t.Fatal(err)
	}
	lost := strings.ReplaceAll(made, "Ζωή", "???")
	recorded := good
	recorded.Recorded = true
	with := func(change func(*Intent)) Intent { other := recorded; change(&other); return other }
	for name, test := range map[string]struct {
		text   string
		intent Intent
		stays  bool
	}{
		"nothing changed":       {made, good, true},
		"lost, and recorded":    {lost, recorded, true},
		"lost":                  {lost, good, false},
		"alike":                 {strings.ReplaceAll(made, "Ζωή", "Zwh"), good, false},
		"alike, and recorded":   {strings.ReplaceAll(made, "Ζωή", "Zwh"), recorded, true},
		"lost, another folder":  {lost, with(func(i *Intent) { i.Executable = `C:\Users\Ζωή2\endstate.exe` }), false},
		"lost, a shorter one":   {lost, with(func(i *Intent) { i.Executable = `C:\Users\Ζω\endstate.exe` }), false},
		"another program":       {made, with(func(i *Intent) { i.Executable = `D:\endstate.exe` }), false},
		"another root":          {made, with(func(i *Intent) { i.Args = RunArgs(`D:\`, `C:\state`) }), false},
		"another state":         {made, with(func(i *Intent) { i.Args = RunArgs(`C:\Users\Ζωή`, "") }), false},
		"another time":          {made, with(func(i *Intent) { i.Time = "10:31" }), false},
		"another interval":      {made, with(func(i *Intent) { i.Interval = "daily" }), false},
		"turned off":            {strings.Replace(made, "<Enabled>true", "<Enabled>false", 1), good, false},
		"of an earlier version": {strings.Replace(made, taskConditions[0], "", 1), good, false},
		"not after a pause":     {strings.Replace(made, taskConditions[2], "", 1), good, false},
	} {
		if err := errors.Join(os.WriteFile(file, []byte(test.text), 0o600), os.RemoveAll(file+".log")); err != nil {
			t.Fatal(err)
		}
		cfg := &Config{}
		if err := reg.Enable(context.Background(), test.intent, cfg, save); err != nil || !cfg.Enabled {
			t.Errorf("%s: %v, %+v", name, err, cfg)
		}
		if stays := len(changes()) == 0; stays != test.stays {
			t.Errorf("%s: it stays: %v", name, stays)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if now := consoleText(raw); !test.stays && (strings.Contains(now, "???") || !strings.Contains(now, escaped(test.intent.Executable)) || test.intent.Interval == "weekly" && !strings.Contains(now, "<Wednesday />")) {
			t.Errorf("%s: the new task is\n%s", name, now)
		}
	}
}

// \\?\ starts a long path and is no lost letter.
func TestLostLetters(t *testing.T) {
	for shown, want := range map[string]bool{
		`C:\a folder`: false, `\\?\C:\a folder`: false, `\\?\C:\a f?lder`: true, "C:\\a f\ufffdlder": true, `C:\?`: true,
	} {
		run, err := parseTask(earlierTask(`"C:\Endstate\endstate.exe" "schedule" "run" "--root" "`+shown+`" "--json"`, ""))
		if err != nil || run.LostLetters != want {
			t.Errorf("%s: %+v, %v", shown, run, err)
		}
	}
	for shown, want := range map[string]bool{"Ζωή": true, "???": true, "Ζ?ή": true, "\ufffd??": true, "??": false, "????": false, "Zwh": true, "Ζωή!": false} {
		if couldShow(shown, "Ζωή") != want {
			t.Errorf("%s: %v", shown, !want)
		}
	}
	if !couldShow(`C:\Lukasz`, `C:\Łukasz`) || couldShow(`C:\Łukasz`, `C:\Lukasz`) || couldShow(`C:\?ukasz`, `C:\Lukasz`) {
		t.Error("only a letter that a console does not know can look like another one")
	}
	if !couldShow("a??", "a𐐀") || couldShow("a?", "a𐐀") { // it has two units
		t.Error("a letter with two units")
	}
}
