// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// ---------------------------------------------------------------------------
// Helper-process shim
//
// Tests replace WingetDriver.ExecCommand with fakeCommand, which spawns THIS
// test binary with GO_WANT_HELPER_PROCESS=1 and encodes the desired exit code
// (and optional stdout text) via environment variables. TestHelperProcess runs
// inside that re-invocation and emulates what winget would do.
// ---------------------------------------------------------------------------

// TestHelperProcess is the entry point for the fake-winget subprocess.
// It must be a Test* function so the test binary includes it; the guard at the
// top ensures it is a no-op during a normal test run.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}

	// Read configuration written by fakeCommand.
	exitCodeStr := os.Getenv("FAKE_EXIT_CODE")
	stdout := os.Getenv("FAKE_STDOUT")
	stderr := os.Getenv("FAKE_STDERR")

	if stdout != "" {
		fmt.Fprint(os.Stdout, stdout)
	}
	if stderr != "" {
		fmt.Fprint(os.Stderr, stderr)
	}

	code := 0
	if exitCodeStr != "" {
		parsed, err := strconv.Atoi(exitCodeStr)
		if err == nil {
			code = parsed
		}
	}
	os.Exit(code)
}

// fakeCommand returns an *exec.Cmd that re-invokes the test binary as a
// helper process. The helper process exits with exitCode and writes the
// supplied stdout/stderr strings.
func fakeCommand(exitCode int, stdout, stderr string) func(string, ...string) *exec.Cmd {
	return func(name string, args ...string) *exec.Cmd {
		// Build the command that re-runs the current test binary.
		cs := []string{"-test.run=TestHelperProcess", "--"}
		cs = append(cs, args...)
		cmd := exec.Command(os.Args[0], cs...)
		cmd.Env = append(os.Environ(),
			"GO_WANT_HELPER_PROCESS=1",
			fmt.Sprintf("FAKE_EXIT_CODE=%d", exitCode),
			fmt.Sprintf("FAKE_STDOUT=%s", stdout),
			fmt.Sprintf("FAKE_STDERR=%s", stderr),
		)
		return cmd
	}
}

// ---------------------------------------------------------------------------
// Detect tests
// ---------------------------------------------------------------------------

// Detect reads the list of all apps too. Asked about one app alone, Winget answers the same for a missing app
// and for apps that it cannot read.
func TestDetect(t *testing.T) {
	list, delay := takeSnapshotSourceFn, retryDelay
	t.Cleanup(func() { takeSnapshotSourceFn, retryDelay = list, delay })
	retryDelay = time.Nanosecond
	for name, tc := range map[string]struct {
		apps []snapshot.SnapshotApp
		err  error
		want string
		fail error
	}{
		"installed":           {apps: []snapshot.SnapshotApp{{Name: "Example Notes", ID: "example.notes", Version: "2.5"}}, want: "Example Notes"},
		"not installed":       {apps: []snapshot.SnapshotApp{{Name: "Example Paint", ID: "Example.Paint", Version: "3.1"}}},
		"no readable app":     {err: snapshot.ErrNoInstalledApp, fail: snapshot.ErrNoInstalledApp},
		"a source is silent":  {err: driver.ErrUpdatesUnreachable, fail: driver.ErrUpdatesUnreachable},
		"there is no Winget":  {err: &exec.Error{Name: "winget", Err: exec.ErrNotFound}, fail: ErrWingetNotAvailable},
		"a row has no answer": {err: &snapshot.Unsure{IDs: []string{"Example.No…"}}, fail: driver.ErrUpdatesUnreachable},
	} {
		takeSnapshotSourceFn = func(string) ([]snapshot.SnapshotApp, error) { return tc.apps, tc.err }
		d := &WingetDriver{ExecCommand: fakeCommand(0, sourceFailed+nothingFound, "")}
		got, app, err := d.Detect("Example.Notes")
		if got != (tc.want != "") || app != tc.want || (err != nil) != (tc.fail != nil) || !errors.Is(err, tc.fail) {
			t.Errorf("%s: %v, %q, %v", name, got, app, err)
		}
	}
}

// ---------------------------------------------------------------------------
// Install tests
// ---------------------------------------------------------------------------

func TestInstall_Success(t *testing.T) {
	d := &WingetDriver{ExecCommand: fakeCommand(0, "Successfully installed", "")}
	result, err := d.Install("Git.Git")
	if err != nil {
		t.Fatalf("Install returned unexpected error: %v", err)
	}
	if result.Status != driver.StatusInstalled {
		t.Errorf("expected status %q, got %q", driver.StatusInstalled, result.Status)
	}
	if result.Reason != "" {
		t.Errorf("expected empty reason, got %q", result.Reason)
	}
}

func TestInstall_AlreadyInstalled(t *testing.T) {
	// alreadyInstalledExitCode = -1978335189 (0x8A15002B). On Windows,
	// os.Exit propagates the full 32-bit value and exec.ExitError.ExitCode()
	// recovers it correctly via GetExitCodeProcess. This test is therefore
	// Windows-only by design; the production target is Windows.
	if runtime.GOOS != "windows" {
		t.Skip("HRESULT exit code 0x8A15002B cannot survive POSIX 8-bit exit-code truncation; winget is Windows-only in production")
	}
	d := &WingetDriver{ExecCommand: fakeCommand(alreadyInstalledExitCodeSigned, "", "")}
	result, err := d.Install("Git.Git")
	if err != nil {
		t.Fatalf("Install returned unexpected error: %v", err)
	}
	if result.Status != driver.StatusPresent {
		t.Errorf("expected status %q, got %q", driver.StatusPresent, result.Status)
	}
	if result.Reason != driver.ReasonAlreadyInstalled {
		t.Errorf("expected reason %q, got %q", driver.ReasonAlreadyInstalled, result.Reason)
	}
}

func TestInstall_Failure(t *testing.T) {
	d := &WingetDriver{ExecCommand: fakeCommand(1, "", "error: package not found")}
	result, err := d.Install("No.Such.Package")
	if err != nil {
		t.Fatalf("Install returned unexpected error: %v", err)
	}
	if result.Status != driver.StatusFailed {
		t.Errorf("expected status %q, got %q", driver.StatusFailed, result.Status)
	}
	if result.Reason != driver.ReasonInstallFailed {
		t.Errorf("expected reason %q, got %q", driver.ReasonInstallFailed, result.Reason)
	}
}

// Winget gives this code when its source has no package with the ID. Another try ends in the same way, so
// the row says that, and no number. Windows gives the code as the one number or as the other.
func TestInstallFailed_AnAppThatWingetDoesNotKnow(t *testing.T) {
	code := uint32(0x8A150014)
	want := driver.InstallResult{Status: driver.StatusFailed, Reason: "not_found", Message: "Winget has no app with the ID Example.Gone in its source winget. It can be gone, or have another ID now."}
	for _, exit := range []int{int(code), int(int32(code))} {
		for _, version := range []string{"", "1.2"} {
			if got := installFailed(exit, "", "Example.Gone", version, "winget"); *got != want {
				t.Errorf("exit code %d, version %q: %+v, want %+v", exit, version, *got, want)
			}
		}
	}
	// No such version, and every other end, stay as they were.
	code = 0x8A150017
	if got := installFailed(int(code), "", "Example.Notes", "1.2", "winget"); got.Reason != driver.ReasonInstallFailed {
		t.Errorf("no such version: %+v", *got)
	}
	if runtime.GOOS != "windows" {
		return // an exit code has 8 bits there
	}
	code = 0x8A150014
	got, err := (&WingetDriver{ExecCommand: fakeCommand(int(code), "", "")}).Install("Example.Gone")
	if err != nil || *got != want {
		t.Errorf("Install: %+v, %v", got, err)
	}
}

func TestInstall_UserDenied_OutputHeuristic(t *testing.T) {
	// Simulate non-zero exit with cancellation language in stderr.
	d := &WingetDriver{ExecCommand: fakeCommand(1, "", "Installation cancelled by user")}
	result, err := d.Install("Some.App")
	if err != nil {
		t.Fatalf("Install returned unexpected error: %v", err)
	}
	if result.Status != driver.StatusFailed {
		t.Errorf("expected status %q, got %q", driver.StatusFailed, result.Status)
	}
	if result.Reason != driver.ReasonUserDenied {
		t.Errorf("expected reason %q, got %q", driver.ReasonUserDenied, result.Reason)
	}
}

func TestInstall_UserDenied_DeniedKeyword(t *testing.T) {
	d := &WingetDriver{ExecCommand: fakeCommand(1, "Operation denied", "")}
	result, err := d.Install("Some.App")
	if err != nil {
		t.Fatalf("Install returned unexpected error: %v", err)
	}
	if result.Reason != driver.ReasonUserDenied {
		t.Errorf("expected reason %q, got %q", driver.ReasonUserDenied, result.Reason)
	}
}

func TestName(t *testing.T) {
	d := New()
	if d.Name() != "winget" {
		t.Errorf("expected driver name %q, got %q", "winget", d.Name())
	}
}
