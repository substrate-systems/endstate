// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type applied struct {
	Outcome  string `json:"outcome"`
	Actions  []app  `json:"actions"`
	Warnings []struct {
		Code, Driver, Message string
	} `json:"warnings"`
}

// says is the row of the only app, and the codes of the warnings about the setup.
func (a applied) says() string {
	var parts []string
	for _, row := range a.Actions {
		parts = append(parts, strings.TrimSuffix(row.Status+"/"+row.Reason, "/"))
	}
	for _, warning := range a.Warnings {
		parts = append(parts, warning.Driver+":"+warning.Code)
	}
	return strings.Join(parts, " ")
}

// withoutChocolatey puts the Chocolatey of the runner aside until the end of the test, with the variable
// that names its folder and the place in PATH, as in a program that began before the setup. It gives the folder.
func withoutChocolatey(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(os.Getenv("ProgramData"), "chocolatey")
	aside := folder + "-of-the-runner"
	if err := os.Rename(folder, aside); err != nil {
		t.Fatalf("the Chocolatey of the runner stays: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(folder); err != nil {
			t.Errorf("the Chocolatey of the test stays: %v", err)
		} else if err := os.Rename(aside, folder); err != nil {
			t.Errorf("the Chocolatey of the runner does not come back: %v", err)
		}
	})
	const variable = "ChocolateyInstall"
	const machine = `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	t.Setenv(variable, "") // which gives the old value back after the test
	_ = os.Unsetenv(variable)
	if exec.Command("reg", "query", machine, "/v", variable).Run() == nil {
		tool(t, "reg", "delete", machine, "/v", variable, "/f")
		t.Cleanup(func() { tool(t, "reg", "add", machine, "/v", variable, "/t", "REG_EXPAND_SZ", "/d", folder, "/f") })
	}
	places := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(place string) bool {
		return strings.HasPrefix(strings.ToLower(place), strings.ToLower(folder))
	})
	t.Setenv("PATH", strings.Join(places, string(filepath.ListSeparator)))
	if path, err := exec.LookPath("choco.exe"); err == nil {
		t.Fatalf("another Chocolatey is here: %s", path)
	}
	return folder
}

func TestWingetSetsChocolateyUp(t *testing.T) {
	proves(t, "on a Windows without Chocolatey, only a yes sets it up through Winget, the same run installs an app with it, and an undo removes the app and leaves Chocolatey")
	engine := installedEngine(t)
	fresh(t)
	folder := withoutChocolatey(t)
	choco := filepath.Join(folder, "bin", "choco.exe")
	program := filepath.Join(folder, "bin", chocolateyApp+".exe")
	setup := write(t, filepath.Join(t.TempDir(), "setup.jsonc"), []byte(fmt.Sprintf(
		`{"version":1,"name":"proof","apps":[{"id":"example","driver":"chocolatey","refs":{"windows":%q}}]}`, chocolateyApp)))
	apply := func(want string, options ...string) {
		t.Helper()
		result := good[applied](t, engine, append([]string{"apply", "--manifest", setup}, options...)...)
		if result.says() != want {
			t.Errorf("apply %s says %q, not %q: %+v", strings.Join(options, " "), result.says(), want, result)
		}
	}
	isThere := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}

	const waits = "skipped/backend_unavailable"
	apply(waits+" chocolatey:backend_setup_required", "--dry-run")
	apply(waits + " chocolatey:backend_setup_required")
	apply(waits, "--no-bootstrap")
	if isThere(folder) {
		t.Fatal("Chocolatey is here without a yes")
	}

	broken := []byte("This is not a program.")
	write(t, choco, broken)
	apply(waits+" chocolatey:backend_setup_blocked", "--bootstrap-backends")
	if now, err := os.ReadFile(choco); err != nil || !slices.Equal(now, broken) {
		t.Fatalf("a Chocolatey that does not answer was changed: %v", err)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}

	apply("installed", "--bootstrap-backends")
	if !isThere(choco) || !isThere(program) {
		t.Fatalf("Chocolatey is here: %t, and its app: %t", isThere(choco), isThere(program))
	}
	say(t, "Chocolatey "+strings.TrimSpace(tool(t, choco, "--version"))+" came through Winget.")
	tool(t, program, "--version")
	apply("present/already_installed", "--bootstrap-backends")

	type undone struct {
		RemovedRefs, FailedRefs []string
		Warning                 string
		Warnings                []struct{ Code, Driver, Ref string }
	}
	for _, option := range []string{"--dry-run", "--confirm"} {
		result := good[undone](t, engine, "rollback", option)
		named := slices.ContainsFunc(result.Warnings, func(w struct{ Code, Driver, Ref string }) bool {
			return w.Code == "package_left" && w.Driver == "chocolatey" && w.Ref == chocolateyApp
		})
		if len(result.RemovedRefs)+len(result.FailedRefs) > 0 || !named || !isThere(program) {
			t.Errorf("rollback %s, and the app is here %t: %+v", option, isThere(program), result)
		}
	}
	const stays = "Chocolatey itself stays on this computer."
	for _, option := range []string{"--dry-run", "--confirm"} {
		result := good[undone](t, engine, "rollback", "--remove-apps", "chocolatey:"+chocolateyApp, option)
		said := option == "--confirm" || strings.Contains(result.Warning, stays)
		if !slices.Equal(result.RemovedRefs, []string{chocolateyApp}) || len(result.FailedRefs) > 0 || !said {
			t.Errorf("the removal with %s: %+v", option, result)
		}
		if isThere(program) != (option == "--dry-run") {
			t.Errorf("after the removal with %s the app is here: %t", option, isThere(program))
		}
	}
	tool(t, choco, "--version")
}
