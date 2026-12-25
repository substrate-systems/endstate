// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/ptytest"
)

// TestTheProgramItself is the program, for a test that needs it at a terminal.
func TestTheProgramItself(t *testing.T) {
	if line := os.Getenv("ENDSTATE_TEST_LINE"); line != "" {
		holdAtSteps()
		if os.Getenv("ENDSTATE_TEST_UNTIL_GONE") != "" {
			checkpoint.Observe(func(step, path string) {
				if step != "written" {
					return
				}
				os.Stderr.WriteString("holding\n")
				for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(time.Millisecond) {
					if _, err := os.Stat(path); err != nil {
						return
					}
				}
			})
		}
		os.Args = append([]string{"endstate"}, strings.Split(line, "\n")...)
		main()
	}
}

func theProgram(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestTheProgramItself$")
	command.Env = append(os.Environ(), "ENDSTATE_TEST_LINE="+strings.Join(args, "\n"), "ENDSTATE_STATE_ROOT="+t.TempDir())
	return command
}

func TestAPersonAtATerminalLocksASave(t *testing.T) {
	const password = "Zwölf blue ladders 88"
	from, out := inventedSave(t), filepath.Join(t.TempDir(), "locked.endstate")
	command := theProgram(t, "lock", "--from", from, "--out", out, "--json")
	var stdout bytes.Buffer
	command.Stdout = &stdout
	window := ptytest.Start(t, command)
	// With a wrong first try, as a person does it.
	for i, typed := range []string{password, "Zwölf blue ladders 89", password, password} {
		question := []string{"New password", "The same password again"}[i%2]
		window.WaitFor(question, i/2+1)
		window.WaitUntilHidden()
		window.Type(typed + "\n")
	}
	if err := window.Wait(); err != nil {
		t.Fatalf("%v: %s", err, window.Screen())
	}
	screen := window.Screen()
	if strings.Contains(screen, "ladders") || !strings.Contains(screen, "cannot reset it") || strings.Contains(screen, "{") || !window.Shows() {
		t.Errorf("the screen, and shows %v: %s", window.Shows(), screen)
	}
	var answer struct{ Success bool }
	if err := json.Unmarshal(stdout.Bytes(), &answer); err != nil || !answer.Success {
		t.Errorf("standard output is not the answer alone: %v, %s", err, stdout.String())
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}
}

func TestAPersonLeavesTheQuestionForThePassword(t *testing.T) {
	from, folder := inventedSave(t), t.TempDir()
	window := ptytest.Start(t, theProgram(t, "lock", "--from", from, "--out", filepath.Join(folder, "locked.endstate")))
	window.WaitFor("New password", 1)
	window.WaitUntilHidden()
	window.Type("half a pass\x03")
	if err := window.Wait(); err == nil || err.Error() != "signal: interrupt" {
		t.Errorf("%v: %s", err, window.Screen())
	}
	if !window.Shows() {
		t.Error("the terminal hides what the person types next")
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

// A shell goes on after a program that ends with a code of its own, whatever the code is. In a pipe the
// other program ends by the same Ctrl-C, and nobody reads the answer.
func TestCtrlCEndsTheScriptToo(t *testing.T) {
	const password = "Zwölf blue ladders 88"
	from := inventedSave(t)
	for name, script := range map[string]string{
		"the next command": `"$@"; echo goes on`,
		"a loop":           `for each in 1 2 3; do "$@"; echo goes on; done`,
		"a pipe":           `for each in 1 2 3; do "$@" | cat; echo goes on; done`,
		"a log":            `for each in 1 2 3; do "$@" 2>&1 | tee "$0.log"; echo goes on; done`,
		"a pipe that ends": `set -o pipefail; for each in 1 2 3; do "$@" | cat || exit 7; echo goes on; done`,
	} {
		for _, at := range []string{"question", "writing"} {
			folder := t.TempDir()
			program := theProgram(t, "lock", "--from", from, "--out", filepath.Join(folder, "locked.endstate"), "--json")
			command := exec.Command("bash", append([]string{"-c", script, filepath.Join(t.TempDir(), "bash")}, program.Args...)...)
			command.Env = append(program.Env, "ENDSTATE_TEST_UNTIL_GONE=1")
			var stdout bytes.Buffer
			piped := strings.Contains(script, "|")
			if !piped {
				command.Stdout = &stdout
			}
			window := ptytest.Start(t, command)
			window.WaitFor("New password", 1)
			window.WaitUntilHidden()
			if at == "writing" {
				window.Type(password + "\n")
				window.WaitFor("The same password again", 1)
				window.WaitUntilHidden()
				window.Type(password + "\n")
				window.WaitFor("holding", 1)
			}
			window.Type("\x03")
			if err := window.Wait(); err == nil || err.Error() != "signal: interrupt" || strings.Contains(stdout.String()+window.Screen(), "goes on") {
				t.Errorf("%s, %s: the shell ends with %v and says %s%s", name, at, err, stdout.String(), window.Screen())
			}
			var answer struct{ Error struct{ Code string } }
			if at == "writing" && !piped && (json.Unmarshal(stdout.Bytes(), &answer) != nil || answer.Error.Code != "SAVE_STOPPED") {
				t.Errorf("%s: no answer before the end: %s", name, stdout.String())
			}
			if !window.Shows() {
				t.Errorf("%s, %s: the terminal hides what the person types next", name, at)
			}
			if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
				t.Errorf("%s, %s: left %v, %v", name, at, left, err)
			}
		}
	}
}
