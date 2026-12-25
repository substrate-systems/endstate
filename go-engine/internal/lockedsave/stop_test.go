// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// TestARunThatIsEnded is a run of its own for the tests below. It says when it reaches a step, waits
// there until its unfinished file is gone, says how it ended, and ends as the program does.
func TestARunThatIsEnded(t *testing.T) {
	step := os.Getenv("LOCKEDSAVE_WAIT_AT")
	if step == "" {
		return
	}
	vanishing = os.Getenv("LOCKEDSAVE_NAMES") == ""
	from, out := os.Getenv("LOCKEDSAVE_FROM"), os.Getenv("LOCKEDSAVE_OUT")
	checkpoint.Observe(func(reached, path string) {
		if reached != step {
			return
		}
		fmt.Println("\nat " + step)
		if step == "named" || os.Getenv("LOCKEDSAVE_WAIT_FOR") == "word" { // that the end was sent
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			return
		}
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, err := os.Stat(path); os.IsNotExist(err) { // Windows refuses a look at a file that it will remove
				return
			}
		}
	})
	var err error
	if os.Getenv("LOCKEDSAVE_KIND") == "lock" {
		err = lock(from, out, password, lowCost, anySave)
	} else {
		err = Unlock(from, out, password, anySave, func(path string) error {
			_, err := fmt.Println("\ncan stay at " + path)
			return err
		})
	}
	fmt.Printf("\nended with %v\n", err)
	EndAsStopped()
	os.Exit(0)
}

// ended starts such a run. The caller gives it a place to say something.
func ended(kind, from, out, step string) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestARunThatIsEnded$")
	command.Env = append(os.Environ(), "LOCKEDSAVE_WAIT_AT="+step, "LOCKEDSAVE_KIND="+kind, "LOCKEDSAVE_FROM="+from, "LOCKEDSAVE_OUT="+out)
	if !vanishing {
		command.Env = append(command.Env, "LOCKEDSAVE_NAMES=1")
	}
	return command
}

// endAt sends an end to a run at step, and returns all that it said and then how the system saw it end.
func endAt(t *testing.T, command *exec.Cmd, step string, send func(*os.Process) error) string {
	t.Helper()
	prepare(command)
	said, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	lines := bufio.NewReader(said)
	for !strings.HasSuffix(text.String(), "at "+step+"\n") {
		line, err := lines.ReadString('\n')
		text.WriteString(line)
		if err != nil {
			t.Fatalf("the run does not reach %q: %s", step, text.String())
		}
	}
	if err := send(command.Process); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the signal is there before the run goes on from "named"
	_, _ = io.WriteString(in, "\n")
	_ = in.Close()
	rest, err := io.ReadAll(lines)
	if err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	return text.String() + string(rest) + command.ProcessState.String()
}

func TestAStoppedRunLeavesNoFile(t *testing.T) { onEachDisk(t, aStoppedRunLeavesNoFile) }

func aStoppedRunLeavesNoFile(t *testing.T) {
	locked := lockedFile(t, pattern(2*part))
	plain := filepath.Join(filepath.Dir(locked), "a.endstate")
	for kind, from := range map[string]string{"lock": plain, "unlock": locked} {
		for name, send := range stops {
			for _, step := range []string{"opened", "written"} {
				folder := t.TempDir()
				said := endAt(t, ended(kind, from, filepath.Join(folder, "out.endstate"), step), step, send)
				if left := names(t, folder); len(left) != 0 || !strings.HasSuffix(said, "ended with "+ErrStopped.Error()+"\n"+endsAs[name]) {
					t.Errorf("%s, %s at %q: left %v, said %s", kind, name, step, left, said)
				}
			}
			folder := t.TempDir()
			said := endAt(t, ended(kind, from, filepath.Join(folder, "out.endstate"), "named"), "named", send)
			if left := names(t, folder); len(left) != 1 || left[0] != "out.endstate" || !strings.HasSuffix(said, "ended with <nil>\nexit status 0") {
				t.Errorf("%s, %s after the last step: left %v, said %s", kind, name, left, said)
			}
		}
	}
}

// Nothing in the program can act here. The system removes the file, or the person knows its place.
func TestAKilledRun(t *testing.T) { onEachDisk(t, aKilledRun) }

func aKilledRun(t *testing.T) {
	locked := lockedFile(t, pattern(2*part))
	for _, step := range []string{"opened", "written"} {
		folder := t.TempDir()
		said := endAt(t, ended("unlock", locked, filepath.Join(folder, "out.endstate"), step), step, (*os.Process).Kill)
		left := names(t, folder)
		_, place, told := strings.Cut(said, "can stay at ")
		place, _, _ = strings.Cut(place, "\n")
		if nameless := vanishing && runtime.GOOS == "linux"; told == nameless || strings.Contains(said, "ended with") {
			t.Errorf("%s: said %s", step, said)
		}
		if vanishing && runtime.GOOS != "darwin" {
			if len(left) != 0 {
				t.Errorf("%s: left %v", step, left)
			}
			continue
		}
		if size := len(read(t, strings.TrimSpace(place))); len(left) != 1 || step == "written" && size != 2*part {
			t.Errorf("%s: left %v, and told of %q with %d bytes", step, left, place, size)
		}
		if err := Unlock(locked, filepath.Join(folder, "next.endstate"), password, anySave, nil); err != nil {
			t.Fatal(err)
		}
		if left := names(t, folder); len(left) != 1 || left[0] != "next.endstate" {
			t.Errorf("%s: the next run left %v", step, left)
		}
	}
}

func TestAStoppedRunNamesAFileThatItCannotRemove(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, out, place := lockedFile(t, pattern(2*part)), filepath.Join(t.TempDir(), "out.endstate"), ""
	noRemoval(t)
	var target *output
	defer checkpoint.Observe(func(step, path string) {
		if step == "written" {
			place = path
			target.stop(os.Interrupt)
		}
	})()
	target, err := newOutput(out, "unlock", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Write(read(t, locked)); err != nil {
		t.Fatal(err)
	}
	err = target.end(target.publish())
	if !errors.Is(err, ErrStopped) {
		t.Errorf("the reason is lost: %v", err)
	}
	tellsWhatIsLeft(t, err, place)
}
