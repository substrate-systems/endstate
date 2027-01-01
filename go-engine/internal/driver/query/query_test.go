// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package query

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// TestHelperProcess stands in for a package manager when ES_QUERY_HELPER is set.
func TestHelperProcess(t *testing.T) {
	switch os.Getenv("ES_QUERY_HELPER") {
	case "":
		return
	case "answer":
		input, err := io.ReadAll(os.Stdin)
		fmt.Printf("%s input=%d err=%v", os.Getenv("ES_QUERY_VALUE"), len(input), err)
		fmt.Fprint(os.Stderr, "a warning")
		os.Exit(3)
	case "flood":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), maxOutput+1))
	case "parent":
		child := helper("child")
		child.Stdout = os.Stdout
		_ = child.Run()
	case "leaves a child":
		child := helper("child")
		child.Stdout = os.Stdout
		if err := child.Start(); err == nil {
			_ = os.WriteFile(os.Getenv("ES_QUERY_VALUE"), []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
	case "child":
		_ = os.WriteFile(os.Getenv("ES_QUERY_READY"), nil, 0o600)
		time.Sleep(2 * time.Minute)
	case "installer": // it writes only after its engine is gone
		for _, err := os.Stat(os.Getenv("ES_QUERY_VALUE")); err != nil; _, err = os.Stat(os.Getenv("ES_QUERY_VALUE")) {
			time.Sleep(10 * time.Millisecond)
		}
		for range 100 {
			if _, err := os.Stdout.Write(bytes.Repeat([]byte("x"), 10_000)); err != nil {
				os.Exit(1)
			}
		}
		_ = os.WriteFile(os.Getenv("ES_QUERY_READY"), nil, 0o600)
	case "engine":
		_, _, _ = Change(driver.UpdateWatch{Started: func(int) { fmt.Println("started") }}, helper("installer"))
	case "session":
		printSession()
	}
	os.Exit(0)
}

func helper(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "ES_QUERY_HELPER="+mode)
	return cmd
}

// The caller needs the exact answer: a variable that protects the person must win over the same one
// in the environment, and a question must find the end of the input, not wait for it.
func TestRun_ReturnsOutputAndExitCodeAndGivesNoInput(t *testing.T) {
	t.Setenv("ES_QUERY_VALUE", "of the person")
	out, code, err := Run(context.Background(), helper("answer"), "ES_QUERY_VALUE=of the engine")
	if want := "of the engine input=0 err=<nil>"; out != want || code != 3 || err != nil {
		t.Fatalf("Run = %q, %d, %v; want %q, 3", out, code, err, want)
	}
}

// An update has ended, whatever it wrote. Its warnings can say why it failed.
func TestChange_ReturnsTheWholeOutputAndNeverRefusesIt(t *testing.T) {
	if out, code, err := Change(driver.UpdateWatch{}, helper("answer"), "ES_QUERY_VALUE=v"); out != "v input=0 err=<nil>a warning" || code != 3 || err != nil {
		t.Errorf("Change = %q, %d, %v", out, code, err)
	}
	if _, code, err := Change(driver.UpdateWatch{}, helper("flood")); code != 0 || err != nil {
		t.Errorf("Change with a long output = %d, %v", code, err)
	}
	if _, _, err := Change(driver.UpdateWatch{}, exec.Command("endstate-test-no-such-program")); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("err = %v, want exec.ErrNotFound", err)
	}
}

// The caller names the process to other runs, and looks after the end for an installer that stays.
func TestChange_SaysWhenTheProgramRuns(t *testing.T) {
	var said []string
	answer := helper("answer")
	watch := driver.UpdateWatch{
		Starting: func() { said = append(said, fmt.Sprint("starting ", answer.Process == nil)) },
		Started:  func(process int) { said = append(said, fmt.Sprint("started ", process > 0)) },
		Ended:    func() { said = append(said, "ended") },
	}
	if _, _, err := Change(watch, answer); err != nil || !slices.Equal(said, []string{"starting true", "started true", "ended"}) {
		t.Errorf("Change said %q, %v", said, err)
	}
	said = nil
	if _, _, err := Change(watch, exec.Command("endstate-test-no-such-program")); err == nil || len(said) != 1 {
		t.Errorf("a program that is not there said %q", said)
	}
}

// Half an installation can break the app, so an installer goes on when somebody ends the engine.
func TestChange_TheEndOfTheEngineEndsNoInstaller(t *testing.T) {
	folder := t.TempDir()
	goOn, done := filepath.Join(folder, "go on"), filepath.Join(folder, "done")
	engine := helper("engine")
	engine.Env = append(engine.Env, "ES_QUERY_VALUE="+goOn, "ES_QUERY_READY="+done, "TMPDIR="+folder, "TMP="+folder)
	out, err := engine.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "started\n" {
		t.Fatalf("the engine said %q, %v", line, err)
	}
	_ = engine.Process.Kill()
	_ = engine.Wait()
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(done); err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the installer did not end its work")
		}
	}
}

// Homebrew updates itself before it answers. Ended in the middle of that, it can stay broken.
func TestRunToEnd_TheEndOfTheTimeEndsNoProgram(t *testing.T) {
	folder := t.TempDir()
	goOn, done := filepath.Join(folder, "go on"), filepath.Join(folder, "done")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := RunToEnd(ctx, helper("installer"), "ES_QUERY_VALUE="+goOn, "ES_QUERY_READY="+done); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the end of the time", err)
	}
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(done); err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the program did not end its work")
		}
	}
}

func TestRunToEnd_AnswersLikeRun(t *testing.T) {
	if out, code, err := RunToEnd(context.Background(), helper("answer"), "ES_QUERY_VALUE=yes"); out != "yes input=0 err=<nil>" || code != 3 || err != nil {
		t.Errorf("answer = %q, %d, %v", out, code, err)
	}
	if _, _, err := RunToEnd(context.Background(), helper("flood")); !errors.Is(err, driver.ErrUpdatesUnreadable) {
		t.Errorf("an endless answer gave %v", err)
	}
	if _, _, err := RunToEnd(context.Background(), exec.Command("endstate-test-no-such-program")); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("a program that is not there gave %v", err)
	}
}

func TestRun_AProgramThatIsNotInstalledStaysRecognizable(t *testing.T) {
	if _, _, err := Run(context.Background(), exec.Command("endstate-test-no-such-program")); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want exec.ErrNotFound", err)
	}
}

// The first part of a long answer looks like a complete short one.
func TestRun_AnEndlessAnswerIsUnreadable(t *testing.T) {
	if out, _, err := Run(context.Background(), helper("flood")); out != "" || !errors.Is(err, driver.ErrUpdatesUnreadable) {
		t.Fatalf("Run = %d bytes, %v; want no output and an unreadable list", len(out), err)
	}
}

// choco.exe and brew start other programs. When only the first one ends, the others keep the pipe
// and the package manager busy, and the next command finds it locked.
func TestRun_EndsEverythingThatTheProgramStarted(t *testing.T) {
	drainTime = 40 * time.Second // so that only the end of the child lets Run return early
	t.Cleanup(func() { drainTime = 5 * time.Second })
	for name, run := range map[string]func(context.Context, string) error{
		"Run": func(ctx context.Context, ready string) error {
			_, _, err := Run(ctx, helper("parent"), "ES_QUERY_READY="+ready)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}
			return err
		},
		"Within": func(ctx context.Context, ready string) error {
			cmd := Within(ctx, func(string, ...string) *exec.Cmd {
				made := helper("parent")
				made.Env = append(made.Env, "ES_QUERY_READY="+ready)
				return made
			})("any program")
			cmd.Stdout = &bytes.Buffer{} // the child holds it open too
			return cmd.Run()
		},
	} {
		t.Run(name, func(t *testing.T) {
			ready := filepath.Join(t.TempDir(), "ready")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stopped := make(chan time.Time, 1)
			go func() {
				for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
					if _, err := os.Stat(ready); err == nil {
						break
					}
				}
				stopped <- time.Now()
				cancel()
			}()
			if err := run(ctx, ready); err == nil {
				t.Fatal("a program that was ended gave no error")
			}
			if _, statErr := os.Stat(ready); statErr != nil {
				t.Fatal("the child never started, so this test proves nothing")
			}
			if took := time.Since(<-stopped); took > 30*time.Second {
				t.Fatalf("it returned %v after the stop, so the child still ran", took)
			}
		})
	}
}

// A program can end and leave a child that keeps the output. Without a limit the engine would wait for it.
func TestTheOutputOfAChildThatStaysIsNotAwaited(t *testing.T) {
	drainTime = 100 * time.Millisecond
	t.Cleanup(func() { drainTime = 5 * time.Second })
	for name, run := range map[string]func(*exec.Cmd) error{
		"Run": func(cmd *exec.Cmd) error {
			_, _, err := Run(context.Background(), cmd)
			return err
		},
		"Within": func(cmd *exec.Cmd) error {
			cmd = Within(context.Background(), func(string, ...string) *exec.Cmd { return cmd })("any program")
			cmd.Stdout = &bytes.Buffer{}
			return cmd.Run()
		},
		"Change": func(cmd *exec.Cmd) error {
			if _, _, err := Change(driver.UpdateWatch{}, cmd); err != nil {
				return err
			}
			return exec.ErrWaitDelay // a change that ended well stays one
		},
	} {
		started := filepath.Join(t.TempDir(), "started")
		cmd := helper("leaves a child")
		cmd.Env = append(cmd.Env, "ES_QUERY_VALUE="+started)
		start := time.Now()
		if err := run(cmd); !errors.Is(err, exec.ErrWaitDelay) || time.Since(start) > time.Minute {
			t.Errorf("%s: %v after %v", name, err, time.Since(start))
		}
		text, err := os.ReadFile(started)
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := strconv.Atoi(string(text))
		child, err := os.FindProcess(pid)
		if err != nil || child.Kill() != nil {
			t.Errorf("%s: the child %q did not stay, so this test proves nothing", name, text)
		} else {
			_, _ = child.Wait()
		}
	}
}

// The function that runs the program must still see a missing program, its arguments and its answer.
func TestWithin_KeepsTheCommand(t *testing.T) {
	t.Setenv("ES_QUERY_VALUE", "of the person")
	cmd := Within(context.Background(), func(string, ...string) *exec.Cmd { return helper("answer") })("any program")
	out, err := cmd.Output()
	exit := (*exec.ExitError)(nil)
	if want := "of the person input=0 err=<nil>"; string(out) != want || !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("output = %q, %v; want %q and exit code 3", out, err, want)
	}
	if err := Within(context.Background(), exec.Command)("endstate-test-no-such-program").Run(); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("err = %v, want exec.ErrNotFound", err)
	}
}

func TestBuffer_KeepsTheStartAndSaysThatThereWasMore(t *testing.T) {
	buffer := Buffer{Max: 4}
	for _, part := range []string{"ab", "cd"} {
		if n, err := buffer.Write([]byte(part)); n != len(part) || err != nil || buffer.Cut {
			t.Fatalf("Write(%q) = %d, %v, cut %v", part, n, err, buffer.Cut)
		}
	}
	if n, err := buffer.Write([]byte("ef")); n != 2 || err != nil || !buffer.Cut || string(buffer.Bytes()) != "abcd" {
		t.Errorf("Write = %d, %v, kept %q, cut %v; want 2, no error, abcd, cut", n, err, buffer.Bytes(), buffer.Cut)
	}
}
