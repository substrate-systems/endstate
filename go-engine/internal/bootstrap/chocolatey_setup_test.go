// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

const wingetCall = "winget install --id Chocolatey.Chocolatey --exact --source winget --accept-source-agreements --accept-package-agreements"

// withoutPrograms gives an empty PATH and an empty folder for the programs of the computer.
func withoutPrograms(t *testing.T) (path, programData string) {
	t.Helper()
	path, programData = t.TempDir(), t.TempDir()
	t.Setenv("PATH", path)
	pathOfToday(t, "")
	t.Setenv("PATHEXT", ".exe")
	t.Setenv("ProgramData", programData)
	return path, programData
}

// pathOfToday stands for the PATH that the registry has now.
func pathOfToday(t *testing.T, path string) {
	t.Helper()
	original := commandpath.ReadValue
	t.Cleanup(func() { commandpath.ReadValue = original })
	commandpath.ReadValue = func(_, name string) (registryvalue.Value, bool, bool, error) {
		return registryvalue.Value{Type: "REG_SZ", Data: path}, name == "Path" && path != "", true, nil
	}
}

// Chocolatey can have another folder than its own. This process does not have it on its PATH after the setup.
func TestChocolateyIsFoundInAFolderOfThePerson(t *testing.T) {
	withoutPrograms(t)
	folder := t.TempDir()
	pathOfToday(t, folder)
	if got := resolveBin(BackendChocolatey); got != "" {
		t.Errorf("found %q in an empty folder", got)
	}
	putProgram(t, filepath.Join(folder, "choco.exe"))
	if got, want := resolveBin(BackendChocolatey), filepath.Join(folder, "choco.exe"); got != want {
		t.Errorf("found %q, want %q", got, want)
	}
}

func putProgram(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test program"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// wingetEndsWith stands for WinGet. It writes output and ends with an error unless ok.
func wingetEndsWith(t *testing.T, ok bool, output string, during func()) *[][]string {
	t.Helper()
	var calls [][]string
	orig := runInstallerCommandFn
	runInstallerCommandFn = func(cmd *exec.Cmd) error {
		calls = append(calls, cmd.Args)
		_, _ = fmt.Fprint(cmd.Stdout, output)
		if during != nil {
			during()
		}
		if ok {
			return nil
		}
		return errors.New("exit status 1")
	}
	t.Cleanup(func() { runInstallerCommandFn = orig })
	return &calls
}

func chocolateyAnswers(t *testing.T, err error) {
	t.Helper()
	orig := runVersionCommandFn
	runVersionCommandFn = func(string) error { return err }
	t.Cleanup(func() { runVersionCommandFn = orig })
}

func wingetProgram() string {
	if os.PathSeparator == '\\' {
		return "winget.exe"
	}
	return "winget"
}

// WinGet checks the installer against the hash in its catalogue. Nothing here loads a script and runs it.
func TestChocolateySetup_GoesThroughWinget(t *testing.T) {
	path, programData := withoutPrograms(t)
	putProgram(t, filepath.Join(path, wingetProgram()))
	chocolateyAnswers(t, nil)
	calls := wingetEndsWith(t, true, "", func() {
		putProgram(t, filepath.Join(programData, "chocolatey", "bin", "choco.exe"))
	})

	bs := New()
	if got, want := bs.Setup(BackendChocolatey), (Setup{Command: wingetCall, TerminalCommand: wingetCall}); !reflect.DeepEqual(got, want) {
		t.Errorf("Setup = %+v, want %+v", got, want)
	}
	if got := InstallerCommand(BackendChocolatey); got != wingetCall {
		t.Errorf("InstallerCommand = %q", got)
	}
	// PATH of this process is as old as the process, and the new program is not in it.
	if got := bs.Provision([]Backend{BackendChocolatey})[BackendChocolatey]; got != OutcomeInstalled {
		t.Errorf("Provision = %v, %v", got, bs.ProvisionError(BackendChocolatey))
	}
	if len(*calls) != 1 || strings.Join((*calls)[0], " ") != wingetCall {
		t.Errorf("ran %q, want %q once", *calls, wingetCall)
	}
	// With this option Windows shows no permission window, and the setup fails.
	if strings.Contains(wingetCall, "--silent") {
		t.Error("the installer runs without its window")
	}
}

func TestChocolateySetup_SaysWhatComesFirst(t *testing.T) {
	_, programData := withoutPrograms(t)
	if got := New().Setup(BackendChocolatey).Failure; got != SetupNoWinget {
		t.Errorf("without WinGet: %q", got)
	}
	// This one is broken. It belongs to the person, so nothing is installed over it.
	putProgram(t, filepath.Join(programData, "chocolatey", "bin", "choco.exe"))
	if got := New().Setup(BackendChocolatey).Failure; got != SetupFoundBroken {
		t.Errorf("with a Chocolatey that does not answer: %q", got)
	}
}

func TestChocolateySetup_SaysHowItEnded(t *testing.T) {
	for name, tc := range map[string]struct {
		output string
		there  bool
		want   SetupFailure
	}{
		"the person says no":  {"Installer failed with exit code: 1602", false, SetupCancelled},
		"no in the window":    {"Installer failed with exit code: 1223", false, SetupCancelled},
		"a rule":              {"Installer failed with exit code: 1625", false, SetupNotAuthorized},
		"something else":      {"Installer failed with exit code: 1603", false, SetupFailed},
		"it waits for reboot": {"Restart your PC to finish installation.", true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, programData := withoutPrograms(t)
			chocolateyAnswers(t, nil)
			wingetEndsWith(t, false, tc.output, func() {
				if tc.there {
					putProgram(t, filepath.Join(programData, "chocolatey", "bin", "choco.exe"))
				}
			})
			bs := New()
			var out bytes.Buffer
			bs.ConfigureInstallerIO(nil, &out, &out)
			err := bs.Install(BackendChocolatey)
			var setupErr *SetupError
			if got := errors.As(err, &setupErr); got != (tc.want != "") || got && setupErr.Failure != tc.want {
				t.Errorf("Install = %v, want %q", err, tc.want)
			}
			if out.String() != tc.output {
				t.Errorf("the person reads %q", out.String())
			}
		})
	}
}

// WinGet can say that all went well, and that a program is there already when its installer failed.
func TestChocolateySetup_OnlyChocolateyItselfDecides(t *testing.T) {
	withoutPrograms(t)
	wingetEndsWith(t, true, "Successfully installed", nil)
	bs := New()
	if got := bs.Provision([]Backend{BackendChocolatey})[BackendChocolatey]; got != OutcomeVerifyFailed {
		t.Errorf("Provision = %v", got)
	}
}

func TestConsentMessage_IsTrueForChocolatey(t *testing.T) {
	message := ConsentMessage([]Backend{BackendChocolatey})
	if strings.Contains(message, "background helper") || strings.Contains(message, "password") || !strings.Contains(message, "Windows asks") {
		t.Errorf("message = %q", message)
	}
}
