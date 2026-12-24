// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// proves names what a test shows, for the page of the run.
func proves(t *testing.T, what string) {
	t.Helper()
	t.Cleanup(func() {
		word := "Proven"
		if t.Failed() {
			word = "NOT proven"
		}
		say(t, word+": "+what)
	})
}

func say(t *testing.T, line string) {
	t.Helper()
	t.Log(line)
	if page, err := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(page, "-", line)
		_ = page.Close()
	}
}

// installedEngine is the file that `endstate bootstrap` installed, as a person has it.
func installedEngine(t *testing.T) string {
	t.Helper()
	program := filepath.Join(config.UserDir(), "bin", "lib", "endstate.exe")
	if _, err := os.Stat(program); err != nil {
		t.Fatalf("run `endstate bootstrap` first: %v", err)
	}
	return program
}

// rootOf is the folder with the modules of an installed engine.
func rootOf(program string) string { return filepath.Dir(filepath.Dir(program)) }

func lastRunPath(program string) string {
	return schedule.LastRunPath(filepath.Join(rootOf(program), "state"))
}

type answer struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	} `json:"error"`
}

// reason is the word in the detail of an error.
func (a answer) reason() string {
	var detail struct{ Reason string }
	if a.Error != nil {
		_ = json.Unmarshal(a.Error.Detail, &detail)
	}
	return detail.Reason
}

func engineCommand(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, append(args, "--json")...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(strings.ToUpper(variable), "ENDSTATE_")
	})
	return cmd
}

func parsed(t *testing.T, name string, out []byte) (a answer) {
	t.Helper()
	if err := json.Unmarshal(out, &a); err != nil {
		t.Fatalf("%s gave no answer: %v\n%s", name, err, out)
	}
	return a
}

// run starts the engine and gives its answer, also when it is an error.
func run(t *testing.T, program string, args ...string) answer {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	began := time.Now()
	cmd := engineCommand(ctx, program, args...)
	var complaint strings.Builder
	cmd.Stderr = &complaint
	out, _ := cmd.Output()
	name := strings.Join(args, " ")
	t.Logf("endstate %s: exit code %d after %s", name, cmd.ProcessState.ExitCode(), time.Since(began).Round(time.Millisecond))
	if complaint.Len() > 0 {
		t.Logf("it also wrote: %s", complaint.String())
	}
	return parsed(t, name, out)
}

// good is run for a command that has to succeed.
func good[T any](t *testing.T, program string, args ...string) (data T) {
	t.Helper()
	a := run(t, program, args...)
	if !a.Success {
		t.Fatalf("endstate %s failed: %+v", strings.Join(args, " "), a.Error)
	}
	if err := json.Unmarshal(a.Data, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// tool runs another program, which has to succeed.
func tool(t *testing.T, program string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute) // also after the test, to tidy up
	defer cancel()
	out, err := exec.CommandContext(ctx, program, args...).CombinedOutput()
	if err != nil {
		t.Fatal(strings.ReplaceAll(fmt.Sprintf("%s %s: %v\n%s", program, strings.Join(args, " "), err, out), otherPassword, "***"))
	}
	return string(out)
}

// fresh gives each test a Windows without a daily run and without saves, and leaves one.
func fresh(t *testing.T) {
	t.Helper()
	clean := func() {
		if _, there := taskFile(t); there {
			if out, err := exec.Command("schtasks", "/Delete", "/F", "/TN", schedule.TaskName).CombinedOutput(); err != nil {
				t.Errorf("the task stays: %v %s", err, out)
			}
		}
		for _, folder := range []string{filepath.Join(config.UserDir(), "saves"), filepath.Dir(lastRunPath(installedEngine(t)))} {
			if err := os.RemoveAll(folder); err != nil {
				t.Errorf("%s stays: %v", folder, err)
			}
		}
	}
	clean()
	t.Cleanup(clean)
}

func write(t *testing.T, path string, text []byte) string {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, text, 0o600)); err != nil {
		t.Fatal(err)
	}
	return path
}

// smallManifest is what the daily check looks at.
func smallManifest(t *testing.T) string {
	return write(t, filepath.Join(t.TempDir(), "check.jsonc"), []byte(`{"version":1,"name":"proof","apps":[]}`))
}

var captureOnce struct {
	sync.Once
	path string
}

// captured is one save of this computer. It takes minutes, so the tests share it.
func captured(t *testing.T) string {
	t.Helper()
	captureOnce.Do(func() {
		folder, err := os.MkdirTemp(os.Getenv("RUNNER_TEMP"), "proof-save-")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(folder, "computer.endstate")
		good[json.RawMessage](t, installedEngine(t), "capture", "--out", path)
		captureOnce.path = path
	})
	if captureOnce.path == "" {
		t.Fatal("this computer could not be saved")
	}
	return captureOnce.path
}

// waitFor asks until the answer is yes.
func waitFor(limit time.Duration, yes func() bool) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if yes() {
			return true
		}
	}
	return yes()
}

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// console gives this process a console with a code page. The engine and the programs that it starts
// share it.
func console(t *testing.T, page uint32) {
	t.Helper()
	if before, err := windows.GetConsoleOutputCP(); err != nil || before == 0 {
		if made, _, err := kernel32.NewProc("AllocConsole").Call(); made == 0 {
			t.Fatalf("Windows gives no console: %v", err)
		}
	}
	before, err := windows.GetConsoleOutputCP()
	if err == nil {
		err = windows.SetConsoleOutputCP(page)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.SetConsoleOutputCP(before) })
}
