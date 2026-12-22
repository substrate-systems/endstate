// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain also serves as the child process that produces a real exit status.
func TestMain(m *testing.M) {
	if code := os.Getenv("BOOTSTRAP_TEST_EXIT"); code != "" {
		n, _ := strconv.Atoi(code)
		os.Exit(n)
	}
	os.Exit(m.Run())
}

func exitError(t *testing.T, code int) error {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), fmt.Sprintf("BOOTSTRAP_TEST_EXIT=%d", code))
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != code {
		t.Fatalf("helper exit = %v, want status %d", err, code)
	}
	return err
}

// fakeNixHost is a Fedora desktop without Nix, whose repositories offer it and
// whose engine has no terminal. Every process it is asked to run is recorded.
type fakeNixHost struct {
	*linuxNixHost
	paths     map[string]bool
	calls     []string
	offered   string
	sourceErr error
	stepErr   error
}

func newFakeNixHost() *fakeNixHost {
	f := &fakeNixHost{paths: map[string]bool{nixStateDir: true}, offered: "nix\nnix-daemon\n"}
	f.linuxNixHost = &linuxNixHost{
		isRoot:      func() bool { return false },
		hasTerminal: func() bool { return false },
		distroID:    func() string { return "fedora" },
		exists:      func(path string) bool { return f.paths[path] },
		dirHasFiles: func(path string) bool { return f.paths[path] },
		lookPath:    func(name string) (string, error) { return "/usr/bin/" + name, nil },
		nixBin:      func() string { return "" },
		sleep:       func(time.Duration) {},
		run: func(cmd *exec.Cmd) error {
			f.calls = append(f.calls, strings.Join(cmd.Args, " "))
			if cmd.Path == dnfPath {
				_, _ = io.WriteString(cmd.Stdout, f.offered)
				return f.sourceErr
			}
			return f.stepErr
		},
	}
	return f
}

func (f *fakeNixHost) runInstall() error { return f.install(nil, io.Discard, io.Discard) }

// privileged returns the calls other than the unprivileged repository check.
func (f *fakeNixHost) privileged() []string {
	var out []string
	for _, call := range f.calls {
		if !strings.HasPrefix(call, dnfPath) {
			out = append(out, call)
		}
	}
	return out
}

func failureOf(t *testing.T, err error) SetupFailure {
	t.Helper()
	var setupErr *SetupError
	if !errors.As(err, &setupErr) {
		t.Fatalf("error = %v, want a SetupError", err)
	}
	return setupErr.Failure
}

func TestFedoraSetup_OnePrivilegedCallPerWayToRoot(t *testing.T) {
	for _, test := range []struct {
		name           string
		root, terminal bool
		wantProgram    string
	}{
		{"root", true, false, shPath},
		{"terminal", false, true, sudoPath},
		{"desktop", false, false, pkexecPath},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeNixHost()
			f.isRoot = func() bool { return test.root }
			f.hasTerminal = func() bool { return test.terminal }
			setup := f.setup()
			if setup.NeedsTerminal {
				t.Fatal("Fedora's own packages need no terminal")
			}
			if err := f.runInstall(); err != nil {
				t.Fatal(err)
			}
			calls := f.privileged()
			if len(calls) != 1 || !strings.HasPrefix(calls[0], test.wantProgram+" ") {
				t.Fatalf("privileged calls = %q, want one through %s", calls, test.wantProgram)
			}
			if calls[0] != strings.ReplaceAll(setup.Command, "'", "") {
				t.Errorf("shown command %q differs from the call %q", setup.Command, calls[0])
			}
			if !strings.Contains(calls[0], "nix-daemon.service") || strings.Contains(calls[0], ".socket") {
				t.Errorf("the step must enable the service, never the socket: %q", calls[0])
			}
			if strings.Contains(calls[0], "http") {
				t.Errorf("the step must not download an installer: %q", calls[0])
			}
		})
	}
}

// The packages can be installed while the daemon is stopped. The same step runs
// again and starts it.
func TestFedoraSetup_RepeatsOverInstalledPackages(t *testing.T) {
	f := newFakeNixHost()
	fresh := f.setup().Command
	f.nixBin = func() string { return distroNixPath }
	f.paths[distroNixPath] = true
	if got := f.setup().Command; got != fresh {
		t.Errorf("repeated step = %q, want the first one %q", got, fresh)
	}
}

// Fedora's packages over a Nix from the official installer would mix two
// installations in one store.
func TestFedoraSetup_LeavesAnotherInstallationInPlace(t *testing.T) {
	f := newFakeNixHost()
	f.nixBin = func() string { return "/nix/var/nix/profiles/default/bin/nix" }
	if err := f.runInstall(); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || strings.Contains(f.calls[0], "dnf") || !strings.Contains(f.calls[0], "nix-daemon.service") {
		t.Errorf("calls = %q, want only the start of the daemon", f.calls)
	}
}

func TestFedoraSetup_AsksNobodyWhenItCannotSucceed(t *testing.T) {
	for _, test := range []struct {
		name    string
		arrange func(*fakeNixHost)
		want    SetupFailure
	}{
		{"repositories unreachable", func(f *fakeNixHost) { f.sourceErr = errors.New("offline") }, SetupSourcesUnavailable},
		{"package not offered", func(f *fakeNixHost) { f.offered = "nix\n" }, SetupSourcesUnavailable},
		{"update triggered", func(f *fakeNixHost) { f.paths["/system-update"] = true }, SetupBlocked},
		{"update stored by dnf", func(f *fakeNixHost) { f.paths["/usr/lib/sysimage/libdnf5/offline"] = true }, SetupUpdateStored},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeNixHost()
			test.arrange(f)
			if got := failureOf(t, f.runInstall()); got != test.want {
				t.Errorf("failure = %s, want %s", got, test.want)
			}
			if calls := f.privileged(); len(calls) != 0 {
				t.Errorf("authorization was requested: %q", calls)
			}
		})
	}
}

func TestFedoraSetup_TellsOutcomesApart(t *testing.T) {
	missing := &exec.Error{Name: "missing", Err: exec.ErrNotFound}
	for _, test := range []struct {
		name           string
		root, terminal bool
		err            error
		want           SetupFailure
	}{
		{"window closed", false, false, exitError(t, 126), SetupCancelled},
		{"pkexec not authorized", false, false, exitError(t, 127), SetupNotAuthorized},
		{"pkexec missing", false, false, missing, SetupNotAuthorized},
		{"step failed under pkexec", false, false, exitError(t, stepFailedExit), SetupFailed},
		{"sudo refused", false, true, exitError(t, 1), SetupNotAuthorized},
		{"sudo missing", false, true, missing, SetupNotAuthorized},
		{"step failed under sudo", false, true, exitError(t, stepFailedExit), SetupFailed},
		{"step failed as root", true, false, exitError(t, stepFailedExit), SetupFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeNixHost()
			f.isRoot = func() bool { return test.root }
			f.hasTerminal = func() bool { return test.terminal }
			f.stepErr = test.err
			if got := failureOf(t, f.runInstall()); got != test.want {
				t.Errorf("failure = %s, want %s", got, test.want)
			}
		})
	}
}

// The statuses 126 and 127 belong to pkexec, so a missing or broken program in
// the step must not produce them.
func TestPrivilegedStep_NeverReturnsAnAuthorizationStatus(t *testing.T) {
	if _, err := os.Stat(shPath); err != nil {
		t.Skip("needs a POSIX shell")
	}
	f := newFakeNixHost()
	f.isRoot = func() bool { return true }
	args := f.privilegedArgs([]string{"true", "/nonexistent/program", "true"})
	var exit *exec.ExitError
	if err := exec.Command(args[0], args[1:]...).Run(); !errors.As(err, &exit) || exit.ExitCode() != stepFailedExit {
		t.Errorf("missing program ends with %v, want status %d", err, stepFailedExit)
	}
}

func TestOtherLinux_NeedsATerminalOrRoot(t *testing.T) {
	for _, test := range []struct {
		name    string
		arrange func(*fakeNixHost)
	}{
		{"other distribution", func(f *fakeNixHost) { f.distroID = func() string { return "ubuntu" } }},
		{"image-based Fedora", func(f *fakeNixHost) { f.paths[ostreeMarker] = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeNixHost()
			test.arrange(f)
			if !f.setup().NeedsTerminal {
				t.Error("without root and a terminal the setup must be left to the person")
			}
			if err := f.runInstall(); err == nil || len(f.calls) != 0 {
				t.Errorf("install = %v after calls %q, want a refusal without a process", err, f.calls)
			}
			f.hasTerminal = func() bool { return true }
			if err := f.runInstall(); err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 1 || !strings.Contains(f.calls[0], InstallerCommand(BackendNix)) {
				t.Errorf("calls with a terminal = %q, want the official installer", f.calls)
			}
		})
	}
}

func TestOtherLinux_InstallerUsesADownloaderTheHostHas(t *testing.T) {
	f := newFakeNixHost()
	f.distroID = func() string { return "ubuntu" }
	f.lookPath = func(name string) (string, error) {
		if name == "wget" {
			return "/usr/bin/wget", nil
		}
		return "", exec.ErrNotFound
	}
	if got := f.setup().TerminalCommand; !strings.HasPrefix(got, "wget ") {
		t.Errorf("command = %q, want wget on a host without curl", got)
	}
}

// The official installer repairs nothing over its own receipt, so a silent
// daemon is started, with the command that the person would be shown.
func TestOtherLinux_StartsASilentDaemonInsteadOfInstalling(t *testing.T) {
	f := newFakeNixHost()
	f.distroID = func() string { return "ubuntu" }
	f.nixBin = func() string { return "/nix/var/nix/profiles/default/bin/nix" }
	shown := f.setup()
	if !shown.NeedsTerminal || !strings.Contains(shown.TerminalCommand, "nix-daemon.service") || strings.Contains(shown.TerminalCommand, "http") {
		t.Fatalf("setup without a terminal = %+v, want the start of the daemon", shown)
	}
	start := strings.TrimPrefix(shown.TerminalCommand, "sudo ")
	for _, root := range []bool{true, false} {
		f.calls = nil
		f.isRoot = func() bool { return root }
		f.hasTerminal = func() bool { return !root }
		if err := f.runInstall(); err != nil {
			t.Fatal(err)
		}
		if len(f.calls) != 1 || !strings.Contains(f.calls[0], start) {
			t.Errorf("root=%v: calls = %q, want one that runs %q", root, f.calls, start)
		}
	}
}

// A single-user Nix has no daemon and works, so the probe asks the store that
// the engine uses and never names the daemon.
func TestNixPresence_AcceptsAStoreWithoutADaemon(t *testing.T) {
	f := newFakeNixHost()
	f.nixBin = func() string { return "/home/person/.nix-profile/bin/nix" }
	f.run = func(cmd *exec.Cmd) error {
		if strings.Contains(strings.Join(cmd.Args, " "), "daemon") {
			return errors.New("cannot connect to socket")
		}
		return nil
	}
	if ok, err := f.present(); !ok || err != nil {
		t.Errorf("present = %v, %v on a working single-user installation", ok, err)
	}
}

// Without the state directory Nix answers from a store in the home directory,
// whose programs do not start.
func TestNixPresence_RejectsTheHomeFallbackStore(t *testing.T) {
	f := newFakeNixHost()
	f.nixBin = func() string { return distroNixPath }
	delete(f.paths, nixStateDir)
	if ok, _ := f.present(); ok {
		t.Error("a host without a store counts as present")
	}
}

func TestNixBinary_HonoursTheOverride(t *testing.T) {
	t.Setenv("ENDSTATE_NIX_BIN", "/example/nix")
	if got := NixBinary(); got != "/example/nix" {
		t.Errorf("NixBinary() = %q, want the override", got)
	}
}

func TestNixPresence_NeedsAnAnswerFromTheStore(t *testing.T) {
	f := newFakeNixHost()
	f.nixBin = func() string { return distroNixPath }
	f.stepErr = errors.New("cannot connect to socket")
	if ok, _ := f.present(); ok {
		t.Error("an installed Nix with a silent daemon counts as present")
	}
	if len(f.calls) != 1 || !strings.Contains(f.calls[0], "store info") {
		t.Errorf("probe = %q, want a request to the store", f.calls)
	}
	f.stepErr = nil
	if ok, err := f.present(); !ok || err != nil {
		t.Errorf("present = %v, %v with an answering daemon", ok, err)
	}
}

func TestNixVerify_WaitsForAStartingDaemon(t *testing.T) {
	f := newFakeNixHost()
	f.nixBin = func() string { return distroNixPath }
	silent := errors.New("connection refused")
	f.stepErr = silent
	waits := 0
	f.sleep = func(time.Duration) {
		if waits++; waits == 3 {
			f.stepErr = nil
		}
	}
	if ok, err := f.verify(); !ok || err != nil {
		t.Errorf("verify = %v, %v, want success after the daemon started", ok, err)
	}

	f.stepErr, f.sleep, f.calls = silent, func(time.Duration) {}, nil
	if ok, err := f.verify(); ok || err == nil {
		t.Errorf("verify = %v, %v, want the daemon's failure", ok, err)
	}
	if len(f.calls) < 2 || len(f.calls) > 100 {
		t.Errorf("a silent daemon was asked %d times, want a bounded retry", len(f.calls))
	}

	f.nixBin, waits = func() string { return "" }, 0
	f.sleep = func(time.Duration) { waits++ }
	if ok, _ := f.verify(); ok || waits != 0 {
		t.Errorf("verify without Nix = %v after %d waits, want an immediate no", ok, waits)
	}
}

// Only Nix changes on Linux. Other backends keep their seams.
func TestUseLinuxNix_LeavesOtherBackendsAlone(t *testing.T) {
	var seen []Backend
	bs := &Bootstrapper{
		Detect:  func(b Backend) (bool, error) { seen = append(seen, b); return true, nil },
		Install: func(b Backend) error { seen = append(seen, b); return nil },
		Verify:  func(b Backend) (bool, error) { seen = append(seen, b); return true, nil },
	}
	f := newFakeNixHost()
	bs.useLinuxNix(f.linuxNixHost)
	for _, b := range []Backend{BackendNix, BackendBrew} {
		_, _ = bs.Detect(b)
		_ = bs.Install(b)
		_, _ = bs.Verify(b)
	}
	if len(seen) != 3 || seen[0] != BackendBrew {
		t.Errorf("original seams saw %v, want only brew", seen)
	}
	if got := bs.Setup(BackendBrew).Command; got != InstallerCommand(BackendBrew) {
		t.Errorf("brew setup = %q", got)
	}
}
