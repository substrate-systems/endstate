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

	"github.com/Artexis10/endstate/go-engine/internal/ptytest"
)

// TestTheProgramItself is the program, for a test that needs it at a terminal.
func TestTheProgramItself(t *testing.T) {
	if line := os.Getenv("ENDSTATE_TEST_LINE"); line != "" {
		os.Exit(runCLI(strings.Split(line, "\n"), os.Stdout, os.Stderr))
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
	if err := window.Wait(); err == nil || err.(*exec.ExitError).ExitCode() != 130 {
		t.Errorf("%v: %s", err, window.Screen())
	}
	if !window.Shows() {
		t.Error("the terminal hides what the person types next")
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}
