// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// presentBootstrapFn is the default backend-bootstrap pre-step fake: it reports
// every needed backend as present/available, so the real detect/install/verify
// path never runs under `go test` and the factory gate (newRealizerFn /
// newBrewDriverFn) still decides resolution exactly as before this change. Tests
// that exercise decline/skip/install wiring override bootstrapBackendsFn locally.
func presentBootstrapFn(needed []bootstrap.Backend, _ bool, _ Consent, _ *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
	avail := make(map[bootstrap.Backend]bool, len(needed))
	for _, b := range needed {
		avail[b] = true
	}
	return avail, nil
}

func TestHostedAuthorityEnvironmentIsClearedForTests(t *testing.T) {
	for _, name := range []string{"GITHUB_WORKSPACE", "RUNNER_WORKSPACE"} {
		if value, set := os.LookupEnv(name); set {
			t.Fatalf("%s remained in the test process: %q", name, value)
		}
	}
}

func TestTheHomeFolderOfThePersonIsNotPartOfATest(t *testing.T) {
	home, _ := os.UserHomeDir()
	settings, _ := os.UserConfigDir()
	for _, dir := range []string{home, settings, config.UserDir()} {
		if !strings.Contains(dir, "endstate-commands-home-") {
			t.Errorf("a test can write to %s", dir)
		}
	}
}

// TestMain keeps the commands package tests hermetic. Several tests drive a
// successful apply, which records a Provisioning Generation under the resolved
// state directory. Without an explicit ENDSTATE_ROOT those writes would land in
// ./state under the package directory; routing them to a throwaway directory
// keeps the working tree clean. Tests that set their own ENDSTATE_ROOT via
// t.Setenv still override this per-test.
// unavailableHostPackages is the hermetic default host check: no supported
// distribution.
type unavailableHostPackages struct{}

func (unavailableHostPackages) Manager() (distro.Manager, error) { return "", distro.ErrUnavailable }
func (unavailableHostPackages) Installed(distro.Manager, []string) (map[string]string, error) {
	return nil, distro.ErrUnavailable
}
func (unavailableHostPackages) ManualInstalls(distro.Manager) ([]string, error) {
	return nil, distro.ErrUnavailable
}
func (unavailableHostPackages) Owners(distro.Manager, []string) map[string][]string { return nil }

// noShop is the hermetic default shop: it answers nothing.
type noShop struct{}

func (noShop) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("a test asks no shop")
}

// noDesktop is the hermetic default desktop: none runs.
type noDesktop struct{}

func (noDesktop) refusal() error {
	return desktopsettings.Refuse(desktopsettings.ReasonRuntimeUnavailable, "tests have no desktop").NoSession(nil)
}
func (d noDesktop) Read(context.Context, desktopsettings.Target) (desktopsettings.Observation, error) {
	return desktopsettings.Observation{}, d.refusal()
}
func (d noDesktop) Write(context.Context, desktopsettings.Target, string, desktopsettings.Value) error {
	return d.refusal()
}

// ownHome keeps every test away from the home folder of the person: a login or a save
// would leave its files there.
func ownHome() string {
	home, err := os.MkdirTemp("", "endstate-commands-home-*")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA"} {
		_ = os.Setenv(name, home)
	}
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		_ = os.Unsetenv(name)
	}
	return home
}

// What a test could not read of the uninstall list that it gives with readARPInventoryFn.
var (
	uninstallListErrorFn = func() error { return nil }
	closedUninstallKeys  []string
)

func TestMain(m *testing.M) {
	checkpoint.WithoutFlush() // the tests of cmd/endstate flush

	// Validation mode deliberately guards ambient hosted workspaces. Unit tests
	// create their own disposable authority, so inherited runner workspaces are
	// foreign host state rather than part of the fixture contract.
	_ = os.Unsetenv("GITHUB_WORKSPACE")
	_ = os.Unsetenv("RUNNER_WORKSPACE")
	// A test gives each run its own ENDSTATE_ROOT and HOME. The folders that the caller
	// names here come before both, so the tests would share one state folder.
	for _, name := range []string{"ENDSTATE_STATE_ROOT", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		_ = os.Unsetenv(name)
	}

	// The Winget of this computer is not part of a test. Its list takes seconds each time.
	snapshot.ExecCommand = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "source" {
			return []byte(ownWingetSources), nil
		}
		return nil, &exec.Error{Name: "winget", Err: exec.ErrNotFound}
	}
	snapshot.ExecCommandWithFile = func(context.Context, string, string, ...string) (string, error) {
		return "", &exec.Error{Name: "winget", Err: exec.ErrNotFound}
	}
	// Winget says nothing more about the packages that a test gives.
	takeSnapshotSourceFn = func(snapshot.Reader, string) ([]snapshot.SnapshotApp, error) { return nil, snapshot.ErrNoSource }
	wingetDetailsSourceFn = func(snapshot.Reader, string) (map[string]snapshot.SnapshotApp, error) {
		return nil, snapshot.ErrNoSource
	}

	// What the person added to the apps of this computer is not part of a test, and no test asks a shop.
	additionsHostFn = func() additions.Host {
		return additions.Host{GOOS: runtime.GOOS, Root: filepath.Join(os.TempDir(), "endstate-no-such-folder"), Getenv: func(string) string { return "" }}
	}
	additionsShopsFn = func() additions.Shops {
		return additions.Shops{Client: &http.Client{Transport: noShop{}}, NPM: "https://npm.invalid", PyPI: "https://pypi.invalid"}
	}

	cleanup := func() {}
	if os.Getenv("ENDSTATE_ROOT") == "" {
		if dir, err := os.MkdirTemp("", "endstate-commands-test-*"); err == nil {
			_ = os.Setenv("ENDSTATE_ROOT", dir)
			cleanup = func() { _ = os.RemoveAll(dir) }
		}
	}
	if os.Getenv(otherRunKind) == "" { // another run has the home of the test that starts it
		home := ownHome()
		removeRoot := cleanup
		cleanup = func() { removeRoot(); _ = os.RemoveAll(home) }
	}
	// The desktop of this computer is not part of a test.
	desktopShellInstalledFn = func(string) bool { return false }
	// The brew driver lane (apply/capture/verify/plan) is darwin-only and resolves
	// the REAL Homebrew driver via newBrewDriverFn when the host is darwin. On a
	// macOS CI runner that would shell out to real `brew` — e.g. capture's
	// EnumerateInstalled returns the runner's ~47 preinstalled formulae/casks,
	// breaking every realizer-capture count assertion. Pin the default to the
	// fail-if-resolved fake so the brew lane is inert by default; tests that
	// actually exercise brew override it locally (withCaptureRealizerAndBrew /
	// withRealizerAndBrew / the brew apply fakes). This keeps every other test
	// host-independent WITHOUT touching captureGOOSFn, which also keys the emitted
	// host ref (a.Refs[runtime.GOOS]) and must stay the real host OS.
	newBrewDriverFn = failBrewDriverFn
	// Each save reads icons. A test that wants some replaces this with withIcons.
	noIcon := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	displayIconFn, flatpakIconFn = noIcon, noIcon
	storeIconFn, desktopIconFn, catalogueIconFn = noIcon, noIcon, noIcon
	entryIconFn = func(arp.Entry) ([]byte, error) { return nil, os.ErrNotExist }
	nixIconFn = func([]string) ([]byte, error) { return nil, os.ErrNotExist }
	flatpakMakerFn = func(string) (string, error) { return "", os.ErrNotExist }
	macIconFn = func(string, string) ([]byte, error) { return nil, os.ErrNotExist }
	macAppFoldersFn = func() []macAppFolder { return nil } // a Mac that runs the tests has apps of its own

	// Default the backend-bootstrap pre-step to a present/available no-op so the
	// real installer is never shelled in tests and existing command tests stay
	// byte-identical (the factory gate still decides resolution). Tests that
	// exercise the bootstrap wiring override bootstrapBackendsFn locally.
	bootstrapBackendsFn = presentBootstrapFn

	// Capture always publishes a bundle now, even when no config module matches.
	// Keep the default catalog empty so package-capture tests never depend on the
	// checkout's live module catalog; tests that exercise matching replace this
	// seam explicitly.
	loadCaptureModuleCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return map[string]*modules.Module{}, []modules.CatalogDiagnostic{}, nil
	}
	readARPInventoryFn = func() []arp.Entry { return nil }
	readUninstallListFn = func() arp.List {
		return arp.List{Entries: readARPInventoryFn(), Closed: closedUninstallKeys, Err: uninstallListErrorFn()}
	}

	// The Linux side lanes never reach a real flatpak, os-release or package
	// query tool in tests: the Flatpak driver is absent and the host check
	// reports an unsupported distribution. Tests that exercise them override
	// these seams locally.
	newFlatpakDriverFn = func() (driver.Driver, error) { return nil, errNoFlatpakDriver }
	flatpakUserAppBirthTime = func(string) (time.Time, bool) { return time.Time{}, false }
	newHostPackagesFn = func() hostPackages { return unavailableHostPackages{} }
	// A snap or a system-wide Nix program of the test machine is not part of a test.
	hostRoot = filepath.Join(os.Getenv("ENDSTATE_ROOT"), "no-host-root")

	// No app runs unless a test says so. The real list would make an apply
	// depend on the programs that are open on this machine.
	settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return nil, nil })

	// A test must never read or write the desktop of the person who runs it. Tests of
	// the desktop lane set a fake backend, or an adapter with a closed environment.
	desktopSettingsBackend = noDesktop{}

	// No test registers a daily run on the computer of the person who runs it.
	scheduleRegistrarFn = func() schedule.Registrar { return noScheduler{} }
	leftFilesFolderFn = func() string { return "" } // the invented lists of programs lack the real ones

	// Placing a manifest on the host OS is off by default: most fixtures give
	// apps only a Windows ref and run the driver lanes on any host. Tests of
	// cross-OS placement turn it on with placeOnHostOS.
	hostPlacementOff = true

	// The lock of the person who runs the tests is not part of a test either.
	ownLock := filepath.Join(os.Getenv("ENDSTATE_ROOT"), "package-managers.lock")
	packageManagerLockPathFn = func() string { return ownLock }

	code := 0
	if kind := os.Getenv(otherRunKind); kind != "" {
		otherRun(kind) // this process plays another run of Endstate for a test
	} else {
		code = m.Run()
	}
	cleanup()
	os.Exit(code)
}

// noScheduler is a system without one.
type noScheduler struct{ schedule.Registrar }

func (noScheduler) Availability(context.Context, *schedule.Config) schedule.Availability {
	return schedule.Availability{Reason: "SCHEDULER_UNAVAILABLE"}
}

func (noScheduler) Registered(context.Context) (*schedule.DailyRun, error) {
	return nil, &schedule.RegistrationError{Phase: "inspect", Reason: "SCHEDULER_UNAVAILABLE"}
}

func (s noScheduler) Inspect(ctx context.Context, cfg *schedule.Config) schedule.Observation {
	return schedule.Observation{Availability: s.Availability(ctx, cfg)}
}
