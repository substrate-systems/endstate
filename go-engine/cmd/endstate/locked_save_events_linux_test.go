// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/ptytest"
	"golang.org/x/sys/unix"
)

// Two settings that only a test changes: the work on a password, and a disk that removes nothing by itself.
//
//go:linkname writeCost github.com/Artexis10/endstate/go-engine/internal/lockedsave.writeCost
var writeCost int

//go:linkname vanishing github.com/Artexis10/endstate/go-engine/internal/lockedsave.vanishing
var vanishing bool

const eventPassword = "Zwölf blue ladders 88"

// holdAtSteps makes this process a slow program: it stops at each step of ENDSTATE_TEST_HOLD, says so
// with a file, and goes on when the test makes another file.
func holdAtSteps() {
	side := os.Getenv("ENDSTATE_TEST_SIDE")
	if side == "" {
		return
	}
	must(os.WriteFile(filepath.Join(side, "number"), []byte(strconv.Itoa(os.Getpid())), 0o600))
	must(os.Rename(filepath.Join(side, "number"), filepath.Join(side, "process")))
	writeCost, vanishing = 10, os.Getenv("ENDSTATE_TEST_NAMES") == ""
	steps := strings.Split(os.Getenv("ENDSTATE_TEST_HOLD"), ",")
	seen := map[string]bool{}
	var lock sync.Mutex
	checkpoint.Observe(func(step, _ string) {
		lock.Lock()
		hold := slices.Contains(steps, step) && !seen[step]
		seen[step] = true
		lock.Unlock()
		must(os.WriteFile(filepath.Join(side, "saw-"+step), nil, 0o600))
		if step == "written" {
			if taken := os.Getenv("ENDSTATE_TEST_TAKEN"); taken != "" {
				must(os.WriteFile(taken, []byte("of another program"), 0o600))
			}
		}
		if !hold {
			return
		}
		must(os.WriteFile(filepath.Join(side, "at-"+step), nil, 0o600))
		until(func() bool { _, err := os.Stat(filepath.Join(side, "go-"+step)); return err == nil })
	})
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func until(done func() bool) bool { return within(time.Minute, done) }

func within(limit time.Duration, done func() bool) bool {
	for end := time.Now().Add(limit); !done(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// eventStep is a moment of a run at which something happens.
type eventStep struct {
	row    string
	name   string // what the run holds at. "question" is the wait for the password.
	before bool   // the first byte is not written yet
	ends   string // why the run ends here: "taken", or "stopped" by an earlier Ctrl-C
}

// eventSteps are the rows of the table "What a signal does at each step" in the design of the change
// lock-a-save.
var eventSteps = []eventStep{
	{row: "before the question", name: "asking", before: true},
	{row: "at the question", name: "question", before: true},
	{row: "after the password", name: "asked", before: true},
	{row: "password work", name: "work", before: true},
	{row: "writing", name: "opened"},
	{row: "writing", name: "written"},
	{row: "closing", name: "closing", ends: "taken"},
	{row: "closing", name: "closing", ends: "stopped"},
	{row: "removing", name: "removing", ends: "taken"},
	{row: "removing", name: "removing", ends: "stopped"},
	{row: "answering", name: "answering"},
	{row: "ending", name: "ending"},
}

var eventSignals = map[string]unix.Signal{
	"INT": unix.SIGINT, "TERM": unix.SIGTERM, "HUP": unix.SIGHUP, "QUIT": unix.SIGQUIT, "ABRT": unix.SIGABRT,
}

// signalled is how the system and a shell see the end by each.
var signalled = map[string]string{
	"INT": "signal: interrupt", "TERM": "signal: terminated", "HUP": "signal: hangup",
	"QUIT": "exit status 131", "ABRT": "exit status 134",
}

// eventNames are the columns of that table.
var eventNames = []string{
	"INT", "TERM", "HUP", "QUIT", "ABRT", "TSTP",
	"INT twice", "TERM twice", "HUP twice", "QUIT twice", "ABRT twice", "TSTP twice",
	"output closed", "terminal closed", "input at its end",
}

// eventKinds are the commands, and unlock also on a disk where the unfinished file has a name.
var eventKinds = []string{"lock", "unlock", "unlock with names"}

type eventFiles struct{ plain, locked string }

// TestWhatHappensAtEachStep lets each event happen at each step of the program at a real terminal. After
// each run no readable content stays, the password stood nowhere, the terminal is as before, and the end
// tells a script the truth.
func TestWhatHappensAtEachStep(t *testing.T) {
	files := eventFiles{plain: inventedSave(t), locked: filepath.Join(t.TempDir(), "locked.endstate")}
	usual := writeCost
	writeCost = 10
	err := lockedsave.Lock(files.plain, files.locked, eventPassword, func(io.ReaderAt, int64) error { return nil })
	writeCost = usual
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range eventSteps {
		for _, event := range eventNames {
			for _, kind := range eventKinds {
				variants := []string{""}
				if step.name == "question" {
					switch name, _, _ := strings.Cut(event, " "); {
					case name == "TSTP": // the key, and another program, also for a whole script
						variants = []string{"by key", "from outside", "in a script"}
					case eventSignals[name] != 0: // a shell shows what was typed and not read
						variants = []string{"", "in a shell"}
					}
				}
				for _, variant := range variants {
					name := strings.Join([]string{step.row, event, step.name + " " + step.ends, kind, variant}, "/")
					t.Run(strings.ReplaceAll(name, " ", "_"), func(t *testing.T) {
						t.Parallel()
						r := &eventRun{t: t, files: files, step: step, event: event, kind: kind, variant: variant}
						r.shell = strings.HasPrefix(event, "TSTP") || variant == "in a shell"
						r.start()
						r.reach()
						r.happen()
						r.goOn()
						r.check()
					})
				}
			}
		}
	}
}

// eventRun is one run of the program, at a terminal of its own or in an interactive shell there.
type eventRun struct {
	t       *testing.T
	files   eventFiles
	step    eventStep
	event   string
	kind    string
	variant string
	shell   bool

	side, folder, out string
	window            *ptytest.Terminal
	process           *os.Process
	end               string // how it ended
	printed           func() string
	closeOutput       func()
	input             *os.File // standard input, where it is no terminal
}

func (r *eventRun) piped() bool { return r.event == "input at its end" && r.step.name != "question" }

func (r *eventRun) start() {
	r.side, r.folder = r.t.TempDir(), r.t.TempDir()
	r.out = filepath.Join(r.folder, "out.endstate")
	args, held := []string{"unlock", "--from", r.files.locked}, r.step.name
	if r.kind == "lock" {
		args = []string{"lock", "--from", r.files.plain}
	}
	if r.step.ends == "stopped" {
		held = "written," + held
	}
	program := theProgram(r.t, append(args, "--out", r.out, "--json")...)
	program.Env = append(program.Env, "ENDSTATE_TEST_SIDE="+r.side, "ENDSTATE_TEST_HOLD="+held)
	if r.kind == "unlock with names" {
		program.Env = append(program.Env, "ENDSTATE_TEST_NAMES=1")
	}
	if r.step.ends == "taken" {
		program.Env = append(program.Env, "ENDSTATE_TEST_TAKEN="+r.out)
	}
	if r.shell {
		command := exec.Command("bash", "--norc", "--noprofile", "-i")
		command.Env = append(program.Env, "PS1=> ", "HISTFILE=", "INPUTRC=/dev/null", "SIDE="+r.side, "PROGRAM="+program.Path)
		r.window = ptytest.Start(r.t, command)
		r.window.WaitFor("> ", 1)
		r.window.Type("stty -g >$SIDE/before\n")
		r.exists("before")
		r.window.WaitFor("> ", 2)
		line := "$PROGRAM -test.run='^TestTheProgramItself$' >$SIDE/stdout"
		if r.variant == "in a script" {
			line = `bash -c "` + line + `; exit \$?"`
		}
		r.window.Type(line + "\n")
		r.printed = func() string { content, _ := os.ReadFile(filepath.Join(r.side, "stdout")); return string(content) }
		r.exists("process")
		number, err := strconv.Atoi(r.sideFile("process"))
		if err != nil {
			r.t.Fatal(err)
		}
		r.process, _ = os.FindProcess(number)
		return
	}
	out, inside, err := os.Pipe()
	if err != nil {
		r.t.Fatal(err)
	}
	program.Stdout = inside
	if r.event == "output closed" {
		program.Stderr = inside
	}
	if r.piped() {
		in, input, err := os.Pipe()
		if err != nil {
			r.t.Fatal(err)
		}
		defer in.Close()
		program.Stdin, r.input = in, input
		r.t.Cleanup(func() { _ = input.Close() })
	}
	r.window = ptytest.Start(r.t, program)
	_ = inside.Close()
	r.process = program.Process
	var lock sync.Mutex
	var printed bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		part := make([]byte, 4096)
		for {
			n, err := out.Read(part)
			lock.Lock()
			printed.Write(part[:n])
			lock.Unlock()
			if err != nil {
				return
			}
		}
	}()
	r.closeOutput = func() { _ = out.Close(); <-done }
	r.t.Cleanup(r.closeOutput)
	r.printed = func() string {
		if r.end != "" {
			<-done
		}
		lock.Lock()
		defer lock.Unlock()
		return printed.String()
	}
}

func (r *eventRun) exists(name string) {
	r.t.Helper()
	if !until(func() bool { _, err := os.Stat(filepath.Join(r.side, name)); return err == nil }) {
		r.t.Fatalf("no file %s: %s", name, r.window.Screen())
	}
}

func (r *eventRun) release(step string) {
	if err := os.WriteFile(filepath.Join(r.side, "go-"+step), nil, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *eventRun) questions() []string {
	if r.kind == "lock" {
		return []string{"New password", "The same password again"}
	}
	return []string{"Password (it stays"}
}

// asked waits for a question, as often as it was asked until now and once more.
func (r *eventRun) asked(question string, times int) {
	r.t.Helper()
	if !until(func() bool { return strings.Count(r.window.Screen()+r.printed(), question) >= times }) {
		r.t.Fatalf("%q does not come: %s", question, r.window.Screen())
	}
	r.window.WaitUntilHidden()
}

func (r *eventRun) answer() {
	r.t.Helper()
	if r.piped() {
		if _, err := r.input.WriteString(eventPassword + "\n"); err != nil {
			r.t.Fatal(err)
		}
		return
	}
	for _, question := range r.questions() {
		r.asked(question, 1)
		r.window.Type(eventPassword + "\n")
	}
}

// reach brings the run to its step. At the question that is the last one, with half a password.
func (r *eventRun) reach() {
	r.t.Helper()
	switch r.step.name {
	case "asking":
		r.exists("at-asking")
		return
	case "question":
		questions := r.questions()
		for _, question := range questions[:len(questions)-1] {
			r.asked(question, 1)
			r.window.Type(eventPassword + "\n")
		}
		r.asked(questions[len(questions)-1], 1)
		if r.event != "input at its end" { // at a terminal that is a key at the start of a line
			r.halfPassword()
		}
		return
	}
	r.answer()
	if r.step.ends == "stopped" {
		r.exists("at-written")
		if err := r.process.Signal(unix.SIGINT); err != nil {
			r.t.Fatal(err)
		}
	}
	r.exists("at-" + r.step.name)
}

// ended reports whether the program is gone.
func (r *eventRun) ended() bool {
	if r.shell {
		return errors.Is(r.process.Signal(unix.Signal(0)), os.ErrProcessDone) || unix.Kill(r.process.Pid, 0) == unix.ESRCH
	}
	return r.window.Ended()
}

func (r *eventRun) paused() bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", r.process.Pid))
	return err == nil && bytes.Contains(stat, []byte(") T "))
}

func (r *eventRun) happen() {
	r.t.Helper()
	name, twice := strings.CutSuffix(r.event, " twice")
	times := 1
	if twice {
		times = 2
	}
	switch name {
	case "TSTP":
		for range times {
			r.pause()
		}
	case "output closed":
		if r.step.name == "ending" && !until(func() bool { return strings.HasSuffix(r.printed(), "}\n") }) {
			r.t.Fatalf("no answer: %s", r.printed())
		}
		r.closeOutput()
	case "terminal closed":
		r.window.Close()
	case "input at its end":
		if r.piped() {
			_ = r.input.Close()
		} else {
			r.window.Type("\x04")
		}
	default:
		for range times {
			_ = r.process.Signal(eventSignals[name]) // the first one can have ended it
			if r.step.name == "opened" || r.step.name == "written" {
				r.exists("saw-closing")
			}
			time.Sleep(30 * time.Millisecond) // nothing shows that a signal waits
		}
	}
}

// pause is Ctrl-Z or a signal, and then fg.
func (r *eventRun) pause() {
	r.t.Helper()
	switch r.variant {
	case "from outside":
		must(r.process.Signal(unix.SIGTSTP))
	case "in a script":
		group, err := unix.Getpgid(r.process.Pid)
		must(err)
		must(unix.Kill(-group, unix.SIGTSTP))
	default:
		r.window.Type("\x1a")
	}
	if !within(time.Second, r.paused) {
		if r.step.name != "question" || r.variant != "by key" {
			r.t.Fatalf("the program does not pause: %s", r.window.Screen())
		}
		return // the key does nothing at the question
	}
	questions := r.questions()
	last := questions[len(questions)-1]
	times := strings.Count(r.window.Screen(), last)
	r.window.Type("fg\n")
	if !until(func() bool { return !r.paused() }) {
		r.t.Fatalf("the program does not go on: %s", r.window.Screen())
	}
	if r.step.name == "question" {
		r.asked(last, times+1)
		r.halfPassword()
	}
}

func (r *eventRun) halfPassword() {
	r.window.Type("Zwölf blue")
	time.Sleep(50 * time.Millisecond) // the terminal takes keys a moment later
}

// goOn releases the run, answers a question that is still open, and waits for the end.
func (r *eventRun) goOn() {
	r.t.Helper()
	if r.signal() != "" && (r.step.before || r.step.name == "answering" || r.step.name == "ending") {
		until(r.ended)
	} else {
		within(100*time.Millisecond, r.ended)
	}
	if r.step.name != "question" {
		if r.step.ends == "stopped" {
			r.release("written")
		}
		r.release(r.step.name)
	}
	switch {
	case r.ended() || r.event == "terminal closed" || r.event == "input at its end" && (r.piped() || r.step.name == "question"):
	case r.step.name == "asking":
		if r.event != "output closed" {
			r.answer()
		}
	case r.step.name == "question":
		time.Sleep(50 * time.Millisecond)
		if r.event != "output closed" {
			r.window.WaitUntilHiddenOr(r.ended)
		}
		if !r.ended() {
			if r.event == "output closed" { // nobody sees a question, and the half password still stands
				r.window.Type(" ladders 88\n")
			} else {
				if r.variant != "by key" {
					r.window.Type("\x15") // clears the line, as a person does who starts again
				}
				r.window.Type(eventPassword + "\n")
			}
		}
	}
	if !until(r.ended) {
		r.t.Fatalf("the program does not end: %s", r.window.Screen())
	}
	if !r.shell {
		if err := r.window.Wait(); err != nil {
			r.end = err.Error()
		} else {
			r.end = "exit status 0"
		}
		return
	}
	r.window.Type("echo \"the code is $?\"\n")
	code := regexp.MustCompile(`the code is (\d+)`)
	if !until(func() bool { return code.MatchString(r.window.Screen()) }) {
		r.t.Fatalf("the shell does not answer: %s", r.window.Screen())
	}
	r.end = "exit status " + code.FindStringSubmatch(r.window.Screen())[1]
	for name, text := range signalled { // the shell has its own number for each
		if r.end == fmt.Sprintf("exit status %d", 128+int(eventSignals[name])) {
			r.end = text
		}
	}
	r.window.Type("stty -g >$SIDE/after.part; mv $SIDE/after.part $SIDE/after\n")
	r.exists("after")
}

// answered is the code of the error, "done", or "" without an answer.
func (r *eventRun) answered() string {
	r.t.Helper()
	text := r.printed()
	if r.event == "output closed" { // messages come the same way
		_, text, _ = strings.Cut(text, "\n{")
		if text != "" {
			text = "{" + text
		}
	}
	if text == "" {
		return ""
	}
	var answer struct {
		Success bool
		Error   struct{ Code string }
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		r.t.Errorf("a part of an answer: %v: %q", err, text)
	}
	if answer.Success {
		return "done"
	}
	return answer.Error.Code
}

func (r *eventRun) check() {
	r.t.Helper()
	r.checkFiles()
	screen := r.window.Screen() + r.printed()
	if strings.Contains(screen, "blue") || strings.Contains(screen, "ladders") {
		r.t.Errorf("the password stands on the screen: %q", screen)
	}
	if r.shell {
		if before, after := r.sideFile("before"), r.sideFile("after"); before != after {
			r.t.Errorf("the terminal was %s and is %s", before, after)
		}
	} else if r.event != "terminal closed" && r.window.State() != r.window.Before() {
		r.t.Errorf("the terminal was %s and is %s", r.window.Before(), r.window.State())
	}

	end, answers := r.truth()
	if r.end != end || !slices.Contains(answers, r.answered()) {
		r.t.Errorf("ends with %q and answers %q, want %q and one of %q: %s", r.end, r.answered(), end, answers, screen)
	}
}

func (r *eventRun) sideFile(name string) string {
	r.t.Helper()
	content, err := os.ReadFile(filepath.Join(r.side, name))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(content)
}

// checkFiles wants the complete new file or none, and nothing else.
func (r *eventRun) checkFiles() {
	r.t.Helper()
	entries, err := os.ReadDir(r.folder)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "out.endstate" {
			r.t.Errorf("left %s", entry.Name())
		}
	}
	complete := false
	if content, err := os.ReadFile(r.out); err == nil {
		same := r.files.plain
		if r.kind == "lock" {
			same = r.files.locked // each has its own salt, and all have the same length
		}
		want, err := os.ReadFile(same)
		if err != nil {
			r.t.Fatal(err)
		}
		switch {
		case r.step.ends == "taken":
			complete = string(content) == "of another program"
		case r.kind == "lock":
			complete = len(content) == len(want) && bytes.HasPrefix(content, []byte("age-encryption.org/v1\n"))
		default:
			complete = bytes.Equal(content, want)
		}
		if !complete {
			r.t.Errorf("the new file has %d bytes and is not complete", len(content))
		}
	}
	if want := r.makesFile(); complete != want {
		r.t.Errorf("the new file is there: %v, want %v", complete, want)
	}
}

func (r *eventRun) signal() string {
	name, _, _ := strings.Cut(r.event, " ")
	if r.event == "terminal closed" {
		name = "HUP"
	}
	return signalled[name]
}

func (r *eventRun) makesFile() bool {
	first := r.step.name == "asking" || r.step.name == "question"
	switch {
	case r.step.ends != "":
		return r.step.ends == "taken"
	case r.step.name == "answering" || r.step.name == "ending":
		return true
	case r.signal() != "":
		return false
	case r.event == "output closed":
		// A question that nobody sees ends the run, and so does a place that nobody hears of.
		return r.step.name != "asking" && !(r.step.before && r.kind == "unlock with names")
	case r.event == "input at its end":
		return !first
	}
	return true
}

// truth is the end that a script must see, and the answers that go with it.
func (r *eventRun) truth() (end string, answers []string) {
	twice := strings.HasSuffix(r.event, " twice")
	signal := r.signal()
	switch {
	case r.step.ends == "stopped":
		if r.event == "output closed" {
			return signalled["INT"], []string{""}
		}
		return signalled["INT"], []string{"SAVE_STOPPED"}
	case r.step.name == "ending" && signal != "":
		return signal, []string{"done"}
	case signal != "" && (r.step.before || r.step.name == "answering"):
		return signal, []string{""}
	case signal != "" && r.step.ends == "taken":
		return signal, []string{"", "SAVE_OUTPUT_EXISTS"}
	case signal != "" && twice:
		return signal, []string{"", "SAVE_STOPPED"}
	case signal != "":
		return signal, []string{"SAVE_STOPPED"}
	case r.event == "output closed" && r.step.name != "ending":
		return "signal: broken pipe", []string{""}
	case r.event == "input at its end" && (r.step.name == "asking" || r.step.name == "question"):
		return "exit status 1", []string{"SAVE_PASSWORD_MISSING"}
	case r.step.ends == "taken":
		return "exit status 1", []string{"SAVE_OUTPUT_EXISTS"}
	}
	return "exit status 0", []string{"done"}
}
