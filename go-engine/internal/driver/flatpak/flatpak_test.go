// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// TestHelperProcess stands in for flatpak when GO_WANT_HELPER_PROCESS is set.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	fmt.Fprint(os.Stdout, os.Getenv("FAKE_STDOUT"))
	code, _ := strconv.Atoi(os.Getenv("FAKE_EXIT_CODE"))
	os.Exit(code)
}

type response struct {
	exitCode int
	stdout   string
}

// scripted answers each flatpak call by its argv (joined with spaces) and
// records every call, so a test can assert what the driver ran.
func scripted(responses map[string]response, calls *[]string) func(string, ...string) *exec.Cmd {
	return func(name string, args ...string) *exec.Cmd {
		argv := strings.Join(args, " ")
		*calls = append(*calls, argv)
		r := responses[argv]
		cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1",
			"FAKE_EXIT_CODE="+strconv.Itoa(r.exitCode), "FAKE_STDOUT="+r.stdout)
		return cmd
	}
}

// Install must write only the user installation: a system-wide install or
// remote needs root, which Endstate never takes.
func TestInstall_AbsentAppInstallsPerUserFromFlathub(t *testing.T) {
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{}, &calls)}
	result, err := d.Install("org.example.App")
	if err != nil || result.Status != driver.StatusInstalled {
		t.Fatalf("Install = %+v, %v; want installed", result, err)
	}
	want := []string{
		"list --app --columns=application,name,version",
		"remote-add --user --if-not-exists flathub " + FlathubRepo,
		"install --user --noninteractive -- flathub org.example.App",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
}

func TestInstall_PresentInAnyInstallationIsNotReinstalled(t *testing.T) {
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{"list --app --columns=application,name,version": {stdout: "org.example.App\tExample\t1\n"}}, &calls)}
	result, err := d.Install("org.example.App")
	if err != nil || result.Status != driver.StatusPresent || len(calls) != 1 {
		t.Fatalf("Install = %+v, %v, calls %q; want present from inventory", result, err, calls)
	}
}

func TestFailedRuntimeCleanupStillIdentifiesTheNewUserAppForUndo(t *testing.T) {
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{
		"install --user --noninteractive -- flathub org.example.App": {exitCode: 1},
		"info --user --show-origin -- org.example.App":               {stdout: "flathub\n"},
	}, &calls)}
	got, err := d.Install("org.example.App")
	if err != nil || got.Status != driver.StatusFailed || !got.AddedOnFailure {
		t.Fatalf("failed deployment = %+v, %v", got, err)
	}
}

func TestUninstall_OnlyTouchesTheUserInstallation(t *testing.T) {
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{"info --user -- org.example.App": {exitCode: 1}}, &calls)}
	result, err := d.Uninstall("org.example.App")
	if err != nil || result.Status != driver.StatusAbsent || len(calls) != 1 {
		t.Fatalf("Uninstall = %+v, %v, calls %q; want absent without an uninstall call", result, err, calls)
	}
}

func TestMissingBinaryIsNotAvailable(t *testing.T) {
	d := &Driver{ExecCommand: func(string, ...string) *exec.Cmd { return exec.Command("endstate-test-no-such-flatpak") }}
	if _, err := d.Install("org.example.App"); err != ErrFlatpakNotAvailable {
		t.Fatalf("Install error = %v, want ErrFlatpakNotAvailable", err)
	}
}
