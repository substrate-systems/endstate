// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// The fixtures in testdata/real are outputs of real runs. The others follow the source of winget-cli.

const (
	upgradeArgs = "winget upgrade --id Example.Notes --exact --source winget --version 2.6.0 --silent --disable-interactivity --accept-package-agreements --accept-source-agreements"
	oneAppArgs  = "winget list --id Example.Notes --exact --source winget --disable-interactivity --details"
)

func details(versions ...string) string {
	var out strings.Builder
	for i, version := range versions {
		if len(versions) > 1 {
			out.WriteString("(" + string(rune('1'+i)) + "/" + string(rune('0'+len(versions))) + ") ")
		}
		out.WriteString("Example Notes (x64) [Example.Notes]\nVersion: " + version + "\nPublisher: Example [Group]\nLocal Identifier: ARP\\User\\X64\\ExampleNotes\nOrigin Source: winget\n")
	}
	return out.String()
}

func TestInstalled_ReadsEachCopyInEveryLanguage(t *testing.T) {
	for name, tc := range map[string]struct {
		out  string
		want []string
	}{
		"one copy":    {details("2.5.0"), []string{"2.5.0"}},
		"two copies":  {details("2.5.0", "2.4"), []string{"2.5.0", "2.4"}},
		"no version":  {details("Unknown"), []string{""}},
		"not certain": {details("< 2.0"), []string{""}},
		"Japanese":    {"メモ [Example.Notes]\nバージョン: 2.5.0\n公開元: Example Corp\n", []string{"2.5.0"}},
		"nothing":     {nothingFound, nil},
		"another app": {strings.ReplaceAll(details("2.5.0"), "Example.Notes", "Example.NotesPlus"), nil},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			got, err := scripted(t, map[string]answer{oneAppArgs: {stdout: tc.out}}, &calls).Installed(context.Background(), "Example.Notes")
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Installed = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	var calls []string
	if _, err := scripted(t, map[string]answer{oneAppArgs: {exitCode: 1}}, &calls).Installed(context.Background(), "Example.Notes"); err == nil {
		t.Error("a failed call reads as an app that is gone")
	}
}

func realOutput(t *testing.T, name string) string {
	t.Helper()
	return testOutput(t, filepath.Join("real", name))
}

func testOutput(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// Winget 1.11 does not know --details. A process on Linux cannot end with its exit code.
func TestInstalled_WithAnOlderWinget(t *testing.T) {
	const ref = "ImageMagick.ImageMagick"
	var calls []string
	run := func(table string, code int) func(args ...string) (string, int, error) {
		return func(args ...string) (string, int, error) {
			calls = append(calls, strings.Join(args, " "))
			if slices.Contains(args, "--details") {
				return realOutput(t, "details-winget-1.11.txt"), int(int32(-1978335230)), nil
			}
			return table, code, nil
		}
	}
	got, err := installedVersions(ref, run(realOutput(t, "table-winget-1.11.txt"), 0))
	if err != nil || !reflect.DeepEqual(got, []string{"7.1.2.25"}) {
		t.Errorf("versions = %q, %v", got, err)
	}
	plain := "list --id " + ref + " --exact --source winget --disable-interactivity"
	if want := []string{plain + " --details", plain}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	if got, err := installedVersions(ref, run(nothingFound, 0x8A150014)); err != nil || got != nil {
		t.Errorf("an app that is gone = %q, %v", got, err)
	}
	if _, err := installedVersions(ref, run("", 1)); err == nil {
		t.Error("a failed call reads as an app that is gone")
	}
}

func TestVersionsInTable(t *testing.T) {
	for name, tc := range map[string]struct {
		out  string
		want []string
	}{
		"two copies":  {"Name Id Version\n----\nNotes Example.Notes 2.5.0 2.6.0\nNotes Example.Notes 2.4\n", []string{"2.5.0", "2.4"}},
		"no version":  {"Notes Example.Notes Unknown 2.6.0\n", []string{""}},
		"not certain": {"Notes Example.Notes < 2.0  2.6.0\n", []string{""}},
		"shortened":   {"Notes Example.No… 2.5.0\n", nil},
		"with spaces": {wingetTable(headings[6], []string{"例 Notes", "Example.Notes", "2.5 SP1 (x64)", "2.6 SP1", ""}, []string{"Notes", "Example.Notes", "2.4", "", ""}), []string{"2.5 SP1 (x64)", "2.4"}},
		"no update":   {wingetTable(english, []string{"Notes", "Example.Notes", "2.5 SP1", "", ""}), []string{"2.5 SP1"}},
	} {
		got, err := versionsInTable(tc.out, "Example.Notes")
		if !reflect.DeepEqual(got, tc.want) || (err != nil) != (tc.want == nil) {
			t.Errorf("%s: versions = %q, %v", name, got, err)
		}
	}
}

// Winget can end with 0 and change nothing, so only the version that is there afterwards counts.
func TestUpdate_ReadsTheVersionAfterwards(t *testing.T) {
	for name, tc := range map[string]struct {
		before []string
		after  string
		want   driver.UpdateResult
	}{
		"the offered one":        {[]string{"2.5.0"}, details("2.6.0"), driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"written in another way": {[]string{"2.5.0"}, details("2.6.0.118"), driver.UpdateResult{Status: "updated", Version: "2.6.0.118"}},
		"one of two copies":      {[]string{"2.5.0", "2.6.0"}, details("2.6.0", "2.6.0"), driver.UpdateResult{Status: "updated", Version: "2.6.0"}},
		"still the old one":      {[]string{"2.5.0"}, details("2.5.0"), driver.UpdateResult{Status: "failed", Reason: "version_unchanged", Version: "2.5.0"}},
		"no version any more":    {[]string{"2.5.0"}, details("Unknown"), driver.UpdateResult{Status: "failed", Reason: "version_unchanged"}},
		"gone":                   {[]string{"2.5.0"}, nothingFound, driver.UpdateResult{Status: "failed", Reason: "version_unchanged"}},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			d := scripted(t, map[string]answer{upgradeArgs: {}, oneAppArgs: {stdout: tc.after}}, &calls)
			got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Version: "2.6.0", Installed: tc.before})
			if got != tc.want || (err != nil) != (tc.want.Status == "failed") {
				t.Errorf("Update = %+v, %v; want %+v", got, err, tc.want)
			}
			if want := []string{upgradeArgs, oneAppArgs}; !reflect.DeepEqual(calls, want) {
				t.Errorf("calls = %q\nwant    %q", calls, want)
			}
		})
	}
}

// Without a version, Winget would take the newest one, which the person did not see.
func TestUpdate_NeedsAVersion(t *testing.T) {
	var calls []string
	got, err := scripted(t, nil, &calls).Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Installed: []string{"2.5.0"}})
	if err != nil || got != (driver.UpdateResult{Status: "skipped", Reason: "new_version_unknown", Version: "2.5.0"}) || len(calls) != 0 {
		t.Errorf("Update = %+v, %v after %q", got, err, calls)
	}
}

// The manifests of Winget allow a space in a version. It stays one argument.
func TestUpdate_AVersionWithASpace(t *testing.T) {
	var args []string
	d := &WingetDriver{ExecCommand: func(_ string, all ...string) *exec.Cmd {
		args = append(args, all...)
		return exec.Command("no-such-program-here")
	}}
	_, _ = d.Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Version: "2.0 beta 1"})
	if i := slices.Index(args, "--version"); i < 0 || args[i+1] != "2.0 beta 1" {
		t.Errorf("arguments = %q", args)
	}
}

func TestUpdate_WithoutWinget(t *testing.T) {
	d := &WingetDriver{ExecCommand: func(string, ...string) *exec.Cmd { return exec.Command("no-such-program-here") }}
	got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Version: "2.6.0", Installed: []string{"2.5.0"}})
	if err == nil || got != (driver.UpdateResult{Status: "failed", Reason: "not_available", Version: "2.5.0"}) {
		t.Errorf("Update = %+v, %v; want not_available", got, err)
	}
}

// The text of Winget stays out of the error, because it can name the apps and folders of the person.
// A failure keeps its reason also when the version cannot be read afterwards, and then names none.
func TestUpdate_AFailureKeepsItsReason(t *testing.T) {
	for name, after := range map[string]answer{"2.5.0": {stdout: details("2.5.0")}, "2.6.0": {stdout: details("2.6.0")}, "": {exitCode: 1}} {
		t.Run("version "+name, func(t *testing.T) {
			var calls []string
			d := scripted(t, map[string]answer{upgradeArgs: {exitCode: 1, stdout: "C:\\Users\\user\\log.txt"}, oneAppArgs: after}, &calls)
			got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Version: "2.6.0", Installed: []string{"2.5.0"}})
			if got != (driver.UpdateResult{Status: "failed", Reason: "update_failed", Version: name}) {
				t.Errorf("Update = %+v", got)
			}
			if err == nil || strings.Contains(err.Error(), "log.txt") {
				t.Errorf("error = %v, want one without the text of Winget", err)
			}
		})
	}
}

// Success is what somebody saw. When nobody can look, the row is not updated.
func TestUpdate_ASuccessThatNobodyCanSee(t *testing.T) {
	var calls []string
	d := scripted(t, map[string]answer{upgradeArgs: {}, oneAppArgs: {exitCode: 1}}, &calls)
	got, err := d.Update(context.Background(), driver.UpdateRequest{Ref: "Example.Notes", Version: "2.6.0", Installed: []string{"2.5.0"}})
	if err == nil || got != (driver.UpdateResult{Status: "failed", Reason: "update_failed"}) {
		t.Errorf("Update = %+v, %v", got, err)
	}
}

// The numbers are those of returnCodes.md of winget-cli. Linux keeps only eight bits of an exit code,
// so the test asks the function and not a process. Go can give a code with a sign.
func TestUpgradeOutcome_NamesTheReason(t *testing.T) {
	old, now := []string{"2.5.0"}, []string{"2.6.0"}
	failed := func(reason string) driver.UpdateResult { return driver.UpdateResult{Status: "failed", Reason: reason} }
	skipped := func(reason string) driver.UpdateResult { return driver.UpdateResult{Status: "skipped", Reason: reason} }
	present := driver.UpdateResult{Status: "present", Reason: "already_current"}
	restart := driver.UpdateResult{Status: "updated", RebootRequired: true}
	for name, tc := range map[string]struct {
		code  uint32
		out   string
		after []string
		want  driver.UpdateResult
	}{
		"restart to finish":        {0x8A150109, "", old, restart},
		"restart has begun":        {0x8A15010B, "", old, restart},
		"restart first":            {0x8A15010A, "", old, failed("reboot_required")},
		"open":                     {0x8A150101, "", old, skipped("app_open")},
		"a file is in use":         {0x8A150103, "", old, skipped("app_open")},
		"in use by another app":    {0x8A150111, "", old, skipped("app_open")},
		"another installation":     {0x8A150102, "", old, failed("installer_busy")},
		"disk":                     {0x8A150105, "", old, failed("disk_full")},
		"no network, installer":    {0x8A150107, "", old, failed("unreachable")},
		"no network, download":     {0x8A150008, "", old, failed("unreachable")},
		"no network, empty file":   {0x8A150086, "", old, failed("unreachable")},
		"no network, no data":      {0x8A15000F, "", old, failed("unreachable")},
		"no network, source":       {0x8A150045, "", old, failed("unreachable")},
		"no network, all sources":  {0x8A15004B, "", old, failed("unreachable")},
		"no to Winget":             {0x8A15010C, "", old, skipped("closed_or_not_allowed")},
		"no to Windows, an MSI":    {0x8A15010C, "You cancelled the installation.\r\nInstaller failed with exit code: 1602\r\n", old, skipped("closed_or_not_allowed")},
		"no to Windows":            {0x800704C7, "", old, skipped("cancelled_by_user")},
		"no, from the installer":   {0x8A150006, "L’installateur a échoué avec le code de sortie : 1602\r\n", old, skipped("closed_or_not_allowed")},
		"another installer code":   {0x8A150006, "Installer failed with exit code: 1603\r\n", old, failed("update_failed")},
		"1602 somewhere else":      {0x8A150006, "Downloading https://example.com/notes-1602 now\r\n", old, failed("update_failed")},
		"administrator":            {0x8A150019, "", old, failed("needs_administrator")},
		"policy":                   {0x8A15003A, "", old, failed("blocked_by_policy")},
		"policy of the installer":  {0x8A15010F, "", old, failed("blocked_by_policy")},
		"pinned":                   {0x8A150068, "", old, skipped("held_by_package_manager")},
		"version is gone":          {0x8A150017, "", old, failed("not_offered")},
		"app is gone":              {0x8A150014, "", nil, skipped("not_installed")},
		"package is gone":          {0x8A150014, "", old, failed("not_offered")},
		"nothing to do, done":      {0x8A15002B, "", now, present},
		"nothing to do, not done":  {0x8A15002B, "", old, failed("not_offered")},
		"not newer, done":          {0x8A15004F, "", now, present},
		"open portable program":    {0x8A150052, realOutput(t, "upgrade-0x8a150052.txt"), old, skipped("app_open")},
		"installer error":          {0x8A150049, realOutput(t, "upgrade-0x8a150049.txt"), old, failed("update_failed")},
		"no, from an MSI":          {0x8A150049, "Installer failed with exit code: 1602\r\n", old, skipped("closed_or_not_allowed")},
		"cannot be removed":        {0x8A150030, realOutput(t, "upgrade-0x8a150030.txt"), old, failed("update_by_hand")},
		"no, from its uninstaller": {0x8A150030, "Starting package uninstall...\r\nUninstall failed with exit code: 1602\r\n", old, skipped("closed_or_not_allowed")},
		"no network, no name":      {0x80072EE7, realOutput(t, "upgrade-0x80072ee7.txt"), old, failed("unreachable")},
		"no network, no copy":      {0x8A15000F, realOutput(t, "upgrade-0x8a15000f.txt"), old, failed("unreachable")},
		"a code nobody knows":      {0x8A15FFFF, "", now, failed("update_failed")},
	} {
		for _, code := range []int{int(tc.code), int(int32(tc.code))} {
			if got := upgradeOutcome(code, tc.out, "2.6.0", old, tc.after); got != tc.want {
				t.Errorf("%s: outcome of %#x = %+v, want %+v", name, tc.code, got, tc.want)
			}
		}
	}
}

// The uninstall entry says whether an app belongs to the user or to the computer.
func TestListUpdates_NamesTheUninstallEntry(t *testing.T) {
	const list = "(1/3) Exemple Notes [Example.Notes]\nVersion\u00a0: 2.5.0\nIdentificateur local\u00a0: ARP\\User\\X64\\{0000-1111}\nMises à niveau disponibles\u00a0:\n  winget [2.6.0]\n" +
		"(2/3) Example Paint [Example.Paint]\nVersion: 3.1\nLocal Identifier: ARP\\Machine\\X86\\Example Paint: Pro\nAvailable Upgrades:\n  winget [3.2]\n" +
		"(3/3) Example Reader [Example.Reader]\nVersion: 1.0\nLocal Identifier: MSIX\\Example.Reader_1.0\nAvailable Upgrades:\n  winget [1.1]\n3 upgrades available.\n"
	const table = "Exemple Notes Example.Notes 2.5.0 2.6.0\nExample Paint Example.Paint 3.1 3.2\nExample Reader Example.Reader 1.0 1.1\n"
	var calls []string
	got, err := scripted(t, map[string]answer{withPinsArgs: {stdout: list}, listArgs: {stdout: list}, tableArgs: {stdout: table}}, &calls).ListUpdates(context.Background())
	if err != nil || len(got.Updates) != 3 {
		t.Fatalf("list = %+v, %v", got, err)
	}
	for i, want := range []string{`ARP\User\X64\{0000-1111}`, `ARP\Machine\X86\Example Paint: Pro`, ""} {
		if got.Updates[i].Listed != want {
			t.Errorf("entry of %s = %q, want %q", got.Updates[i].Ref, got.Updates[i].Listed, want)
		}
	}
}
