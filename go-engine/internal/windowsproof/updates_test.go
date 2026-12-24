// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/config"
)

type app struct {
	Source           string `json:"source"`
	Ref              string `json:"ref"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	Available        string `json:"available"`
	InstalledVersion string `json:"installedVersion"`
	Status           string `json:"status"`
	Reason           string `json:"reason"`
	Permission       string `json:"permission"`
	RebootRequired   bool   `json:"rebootRequired"`
	InSave           *bool  `json:"inSave"`
	Change           string `json:"change"`
	Direction        string `json:"direction"`
	Held             bool   `json:"held"`
	To               string `json:"to"`
}

// find gives the row of an app, or an empty one.
func find(apps []app, source, ref string) app {
	at := slices.IndexFunc(apps, func(a app) bool { return a.Source == source && strings.EqualFold(a.Ref, ref) })
	if at < 0 {
		return app{}
	}
	return apps[at]
}

type updated struct {
	Apps        []app `json:"apps"`
	AlsoChanged []any `json:"alsoChanged"`
	Save        struct {
		Status, Reason, ID string
	} `json:"save"`
	Interrupted any `json:"interrupted"`
}

type scanned struct {
	Apps       []app `json:"apps"`
	RestartDue []app `json:"restartDue"`
	Sources    []any `json:"sources"`
}

// chocolateySays is the version that Chocolatey itself names.
func chocolateySays(t *testing.T, id string) string {
	t.Helper()
	for line := range strings.Lines(tool(t, "choco", "list", "--exact", id, "--limit-output")) {
		if name, version, there := strings.Cut(strings.TrimSpace(line), "|"); there && strings.EqualFold(name, id) {
			return version
		}
	}
	return ""
}

// package.nuspec of a small package that belongs to this test. Its second version starts a program that
// ends with one exit code, as an installer does.
const nuspec = `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2015/06/nuspec.xsd">
  <metadata>
    <id>%s</id><version>%s</version><title>%s</title><authors>Example</authors>
    <description>A package of the tests of Endstate. It installs nothing.</description>
  </metadata>
  <files><file src="tools\**" target="tools" /></files>
</package>`

func TestTheExitCodesOfChocolatey(t *testing.T) {
	proves(t, "an installer that ends with 1602, 1223 or 3010 gives the right result, and the file about the running installer is replaced while another program reads it")
	engine := installedEngine(t)
	fresh(t)
	source := t.TempDir()
	codes := []int{1602, 1223, 3010}
	id := func(code int) string { return fmt.Sprintf("endstate-proof-%d", code) }
	var rows []map[string]string
	for _, code := range codes {
		for version, script := range map[string]string{
			"1.0.0": "Write-Output 'Nothing to install.'",
			"2.0.0": fmt.Sprintf(`Start-Sleep -Seconds 4
Install-ChocolateyInstallPackage -PackageName $env:ChocolateyPackageName -FileType exe -File $env:ComSpec -SilentArgs '/d /c exit %d' -ValidExitCodes @(0, 3010)`, code),
		} {
			folder := t.TempDir()
			write(t, filepath.Join(folder, "tools", "chocolateyInstall.ps1"), []byte(script))
			description := write(t, filepath.Join(folder, id(code)+".nuspec"), []byte(fmt.Sprintf(nuspec, id(code), version, "Example "+fmt.Sprint(code))))
			tool(t, "choco", "pack", description, "--outputdirectory", source, "--limit-output")
		}
		tool(t, "choco", "install", id(code), "--version", "1.0.0", "--source", source, "--yes", "--no-progress", "--limit-output")
		rows = append(rows, map[string]string{"source": "chocolatey", "ref": id(code), "version": "1.0.0", "available": "2.0.0"})
	}
	tool(t, "choco", "source", "add", "--name", "endstate-proof", "--source", source)
	t.Cleanup(func() {
		tool(t, "choco", "source", "remove", "--name", "endstate-proof")
		for _, code := range codes {
			tool(t, "choco", "uninstall", id(code), "--yes", "--limit-output")
		}
	})
	seen := write(t, filepath.Join(t.TempDir(), "seen.json"), []byte(asText(t, map[string]any{"updates": rows})))

	installer := filepath.Join(config.UserDir(), "installer-running.json")
	r := readAgain(installer)
	result := good[updated](t, engine, "install-updates", "--from", seen)
	r.end()

	for _, want := range []struct {
		code            int
		status, reason  string
		version         string
		restartRequired bool
	}{
		{1602, "skipped", "installer_closed", "1.0.0", false},
		{1223, "skipped", "installer_closed", "1.0.0", false},
		{3010, "updated", "", "2.0.0", true},
	} {
		row := find(result.Apps, "chocolatey", id(want.code))
		if row.Status != want.status || row.Reason != want.reason || row.RebootRequired != want.restartRequired || row.Permission != "not_needed" {
			t.Errorf("exit code %d: %+v", want.code, row)
		}
		if real := chocolateySays(t, id(want.code)); real != want.version || row.InstalledVersion != "" && row.InstalledVersion != real {
			t.Errorf("exit code %d: Chocolatey has %s, not %s, and Endstate says %q", want.code, real, want.version, row.InstalledVersion)
		}
	}
	if len(result.AlsoChanged) > 0 {
		t.Errorf("something else changed: %v", result.AlsoChanged)
	}

	for _, code := range codes {
		if !slices.ContainsFunc(r.contents, func(text string) bool { return strings.Contains(text, id(code)) }) {
			t.Errorf("the other program never saw that %s is being updated: %q", id(code), r.contents)
		}
	}
	if r.damaged > 0 {
		t.Errorf("the other program saw a half file %d times", r.damaged)
	}
	if _, err := os.Stat(installer); !os.IsNotExist(err) {
		t.Errorf("the file about the running installer stays: %v", err)
	}
	if due := good[scanned](t, engine, "scan").RestartDue; find(due, "chocolatey", id(3010)).Ref == "" {
		t.Errorf("scan does not say that a restart is due: %+v", due)
	}
}

// Two small command line programs in one file each. They need no administrator and no other package.
// Winget: https://github.com/microsoft/winget-pkgs/tree/master/manifests/a/ajeetdsouza/zoxide
// Chocolatey: https://community.chocolatey.org/packages/fd
const (
	wingetApp, wingetOld         = "ajeetdsouza.zoxide", "0.9.8"
	chocolateyApp, chocolateyOld = "fd", "10.3.0"
)

// realVersions asks the two installed programs themselves.
func realVersions(t *testing.T) (winget, chocolatey string) {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Packages", wingetApp+"_*", "zoxide.exe"))
	if len(found) != 1 {
		t.Fatalf("Winget did not put one program into its folder: %v", found)
	}
	version := func(path string) string {
		words := strings.Fields(tool(t, path, "--version"))
		if len(words) < 2 {
			t.Fatalf("%s does not say its version: %v", path, words)
		}
		return strings.TrimPrefix(words[1], "v")
	}
	return version(found[0]), version(filepath.Join(os.Getenv("ChocolateyInstall"), "bin", chocolateyApp+".exe"))
}

// wingetSays writes what Winget answers to each call of the engine into the log of the job, with the signs
// that nobody sees. The calls are those of listUpdates in internal/driver/winget.
func wingetSays(t *testing.T, when string) {
	t.Helper()
	list := []string{"list", "--upgrade-available", "--include-unknown", "--source", "winget", "--disable-interactivity"}
	for _, args := range [][]string{
		append(slices.Clone(list), "--include-pinned", "--details"), append(slices.Clone(list), "--details"),
		append(slices.Clone(list), "--include-pinned"), list, {"pin", "list", "--source", "winget", "--disable-interactivity"},
	} {
		out, err := exec.Command("winget", args...).Output()
		t.Logf("%s, winget %s: %v", when, strings.Join(args, " "), err)
		for line := range strings.Lines(string(out)) {
			t.Logf("%q", line)
		}
	}
}

func TestOneRealUpdate(t *testing.T) {
	proves(t, "one app of Winget and one of Chocolatey are found, updated and saved, and each version that Endstate names is the real one")
	engine := installedEngine(t)
	fresh(t)
	tool(t, "winget", "install", "--id", wingetApp, "--exact", "--source", "winget", "--version", wingetOld,
		"--silent", "--disable-interactivity", "--accept-package-agreements", "--accept-source-agreements")
	tool(t, "choco", "install", chocolateyApp, "--version", chocolateyOld, "--yes", "--no-progress", "--limit-output")
	if a, b := realVersions(t); a != wingetOld || b != chocolateyOld {
		t.Fatalf("the old versions are not there: %s and %s", a, b)
	}

	folder := t.TempDir()
	before := filepath.Join(folder, "before.endstate")
	good[json.RawMessage](t, engine, "capture", "--out", before)
	good[json.RawMessage](t, engine, "saves", "keep", "--from", before)
	compare := func(save, change, direction string) {
		t.Helper()
		winget, chocolatey := realVersions(t)
		apps := good[scanned](t, engine, "scan", "--manifest", save).Apps
		for _, row := range []struct {
			app
			real string
		}{{find(apps, "winget", wingetApp), winget}, {find(apps, "chocolatey", chocolateyApp), chocolatey}} {
			if row.Version != row.real || row.Change != change || row.Direction != direction {
				t.Errorf("scan with %s: really %s, and Endstate says %+v", filepath.Base(save), row.real, row.app)
			}
		}
	}
	compare(before, "same", "")

	type offers struct {
		Updates []app `json:"updates"`
		Sources []struct{ Source, Status, Reason string }
	}
	tool(t, "winget", "pin", "add", "--id", wingetApp, "--exact", "--source", "winget", "--blocking", "--disable-interactivity")
	wingetSays(t, "with a pin")
	pinned := good[offers](t, engine, "updates")
	if row := find(pinned.Updates, "winget", wingetApp); !row.Held || row.Version != wingetOld {
		t.Errorf("the pin does not hold the app: %+v, %+v", row, pinned.Sources)
	}
	tool(t, "winget", "pin", "remove", "--id", wingetApp, "--exact", "--source", "winget", "--disable-interactivity")
	wingetSays(t, "without a pin")

	offer := run(t, engine, "updates")
	var offered offers
	if err := json.Unmarshal(offer.Data, &offered); err != nil || !offer.Success {
		t.Fatalf("updates: %v %+v", err, offer.Error)
	}
	winget, chocolatey := find(offered.Updates, "winget", wingetApp), find(offered.Updates, "chocolatey", chocolateyApp)
	if winget.Version != wingetOld || winget.Available == "" || chocolatey.Version != chocolateyOld || chocolatey.Available == "" {
		t.Fatalf("the updates are not offered: %+v and %+v, %+v", winget, chocolatey, offered.Sources)
	}
	seen := write(t, filepath.Join(folder, "seen.json"), []byte(asText(t, map[string]any{"data": offer.Data})))
	only := []string{"install-updates", "--from", seen, "--only", "winget:" + wingetApp + ",chocolatey:" + chocolateyApp}

	plan := good[updated](t, engine, append(only, "--dry-run")...)
	if len(plan.Apps) != 2 || plan.Apps[0].Status != "to_update" || plan.Apps[1].Status != "to_update" {
		t.Errorf("the plan: %+v", plan)
	}
	if a, b := realVersions(t); a != wingetOld || b != chocolateyOld {
		t.Fatalf("the plan changed something: %s and %s", a, b)
	}

	result := good[updated](t, engine, only...)
	realWinget, realChocolatey := realVersions(t)
	for _, row := range []struct {
		app
		offered, real string
	}{
		{find(result.Apps, "winget", wingetApp), winget.Available, realWinget},
		{find(result.Apps, "chocolatey", chocolateyApp), chocolatey.Available, realChocolatey},
	} {
		if row.Status != "updated" || row.InstalledVersion != row.real || row.real != row.offered || row.InSave == nil || !*row.InSave {
			t.Errorf("offered %s, really %s, and Endstate says %+v", row.offered, row.real, row.app)
		}
	}
	if result.Save.Status != "saved" {
		t.Fatalf("the save after the updates: %+v", result.Save)
	}

	saves := good[struct {
		Newest  struct{ ID, File string } `json:"newest"`
		History []struct {
			ID, Kind string
			Changes  []app `json:"changes"`
		} `json:"history"`
	}](t, engine, "saves", "list")
	if saves.Newest.ID != result.Save.ID {
		t.Errorf("the newest save is %s, not %s", saves.Newest.ID, result.Save.ID)
	}
	for _, save := range saves.History {
		if save.ID != result.Save.ID {
			continue
		}
		if a, b := find(save.Changes, "winget", wingetApp), find(save.Changes, "chocolatey", chocolateyApp); a.To != realWinget || b.To != realChocolatey {
			t.Errorf("the save names other versions: %+v", save)
		}
	}
	compare(saves.Newest.File, "same", "")
	compare(before, "moved", "newer")

	left := good[struct {
		Updates []app `json:"updates"`
	}](t, engine, "updates").Updates
	if a, b := find(left, "winget", wingetApp), find(left, "chocolatey", chocolateyApp); a.Ref != "" || b.Ref != "" {
		t.Errorf("the updates are still offered: %+v and %+v", a, b)
	}
	say(t, fmt.Sprintf("Winget: %s from %s to %s. Chocolatey: %s from %s to %s.", wingetApp, wingetOld, realWinget, chocolateyApp, chocolateyOld, realChocolatey))
}
