// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// personWithoutRights is a driver whose process has no administrator rights. brings and takes are what
// the program with the rights does to the packages.
func personWithoutRights(t *testing.T, there []string, rights *fakeRights, brings, takes []string) *ChocolateyDriver {
	t.Helper()
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ref := range there {
		writePackage(t, folder, ref, "1.0.0")
	}
	rights.during = func() {
		if rights.err != nil {
			return
		}
		for _, ref := range brings {
			writePackage(t, folder, ref, "1.0.0")
		}
		for _, ref := range takes {
			_ = os.RemoveAll(filepath.Join(folder, "lib", ref))
		}
	}
	d := &ChocolateyDriver{Executable: "choco.exe", Folder: folder, rights: rights}
	d.ExecCommand = func(name string, args ...string) *exec.Cmd {
		lists := map[string]scriptedResponse{"--version": {stdout: "2.4.1\n"}}
		if len(args) > 1 {
			listed := ""
			if now, _ := d.Installed(context.Background(), args[1]); len(now) > 0 {
				listed = args[1] + "|" + now[0] + "\n"
			}
			lists["list "+args[1]+" --exact --limit-output"] = scriptedResponse{stdout: listed}
		}
		return scriptedCommand(lists, nil)(name, args...)
	}
	return d
}

func installed(t *testing.T, d *ChocolateyDriver, refs ...string) (all []string) {
	t.Helper()
	for _, ref := range refs {
		result, err := d.Install(ref)
		if err != nil {
			t.Fatalf("Install(%s) = %v", ref, err)
		}
		all = append(all, fmt.Sprintf("%s %s/%s restart=%v", ref, result.Status, result.Reason, result.RebootRequired))
	}
	return all
}

func expect(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

const quiet = " --yes --no-progress --limit-output"

func calls(rights *fakeRights) (all []string) {
	for _, call := range rights.calls {
		all = append(all, strings.Join(call[1:], " "))
	}
	return all
}

func TestInstall_OneQuestionForAllApps(t *testing.T) {
	rights := &fakeRights{code: 3010}
	d := personWithoutRights(t, nil, rights, []string{"a", "b", "c"}, nil)
	d.Together([]string{"a", "b", "c", "A"})
	expect(t, "results", installed(t, d, "a", "b", "c"), []string{"a installed/ restart=true", "b installed/ restart=true", "c installed/ restart=true"})
	expect(t, "questions", calls(rights), []string{"install a b c" + quiet})
}

// One exit code stands for all of them, so the records of Chocolatey say which one is there.
func TestInstall_OneOfThemFails(t *testing.T) {
	rights := &fakeRights{code: 1}
	d := personWithoutRights(t, nil, rights, []string{"a", "c"}, nil)
	d.Together([]string{"a", "b", "c"})
	expect(t, "results", installed(t, d, "a", "b", "c"), []string{"a installed/ restart=false", "b failed/install_failed restart=false", "c installed/ restart=false"})
	expect(t, "questions", calls(rights), []string{"install a b c" + quiet})
}

func TestInstall_ANoCountsForTheRun(t *testing.T) {
	rights := &fakeRights{err: errRefused}
	d := personWithoutRights(t, nil, rights, nil, nil)
	d.Together([]string{"a", "b"})
	expect(t, "results", installed(t, d, "a", "b"), []string{"a failed/cancelled_by_user restart=false", "b failed/cancelled_by_user restart=false"})
	result, err := d.InstallVersion("c", "2.0")
	if err != nil || result.Reason != driver.ReasonCancelledByUser {
		t.Errorf("InstallVersion = %+v, %v", result, err)
	}
	expect(t, "questions", calls(rights), []string{"install a b" + quiet})
}

func TestInstall_ARuleOfTheOrganisation(t *testing.T) {
	rights := &fakeRights{err: errBlocked}
	d := personWithoutRights(t, nil, rights, nil, nil)
	expect(t, "results", installed(t, d, "a", "b"), []string{"a failed/install_failed restart=false", "b failed/install_failed restart=false"})
	expect(t, "questions", calls(rights), []string{"install a" + quiet})
}

func TestInstallVersion_ReadsTheVersionAfterwards(t *testing.T) {
	rights := &fakeRights{}
	d := personWithoutRights(t, nil, rights, []string{"a"}, nil)
	d.Together([]string{"a", "b"}) // a call with a version stands alone
	for version, want := range map[string]string{"1.0": driver.StatusInstalled, "2.0": driver.StatusFailed} {
		result, err := d.InstallVersion("a", version)
		if err != nil || result.Status != want {
			t.Errorf("version %s: %+v, %v", version, result, err)
		}
	}
	for _, call := range calls(rights) {
		if !strings.HasPrefix(call, "install a"+quiet+" --version ") {
			t.Errorf("call = %q", call)
		}
	}
}

func TestInstall_SaysNothingIsThereAfterASuccess(t *testing.T) {
	d := personWithoutRights(t, nil, &fakeRights{}, nil, nil)
	expect(t, "results", installed(t, d, "a"), []string{"a failed/install_failed restart=false"})
}

func TestUninstall_OneQuestionForAllApps(t *testing.T) {
	rights := &fakeRights{}
	d := personWithoutRights(t, []string{"a", "c"}, rights, nil, []string{"a"})
	d.Together([]string{"a", "b", "c"})
	var got []string
	for _, ref := range []string{"b", "a", "c"} {
		result, err := d.Uninstall(ref)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, ref+" "+result.Status)
	}
	expect(t, "results", got, []string{"b absent", "a uninstalled", "c failed"})
	expect(t, "questions", calls(rights), []string{"uninstall a b c" + quiet})
}

func TestUninstall_ANoLeavesTheApps(t *testing.T) {
	rights := &fakeRights{err: errRefused}
	d := personWithoutRights(t, []string{"a", "c"}, rights, nil, nil)
	for _, ref := range []string{"a", "c"} {
		if result, err := d.Uninstall(ref); err != nil || result.Status != driver.StatusFailed || !strings.Contains(result.Message, "did not get it") {
			t.Errorf("Uninstall(%s) = %+v, %v", ref, result, err)
		}
	}
	expect(t, "questions", calls(rights), []string{"uninstall a" + quiet})
}

// The names go to a program with the rights of an administrator, and they come from a save.
func TestChange_TakesOnlyTheNameOfAPackage(t *testing.T) {
	for _, ref := range []string{"all", "a;b", "--source=https://example.invalid", "/source:x", "-y", "a b", "packages.config", "a.nupkg", "a.nuspec", `C:\a`, "../a", ""} {
		rights := &fakeRights{}
		d := &ChocolateyDriver{Folder: t.TempDir(), rights: rights, ExecCommand: func(name string, args ...string) *exec.Cmd {
			t.Errorf("%q: started %q", ref, args)
			return exec.Command("endstate-test-no-such-program")
		}}
		if _, err := d.InstallVersion(ref, "1.0"); err == nil {
			t.Errorf("%q can be installed", ref)
		}
		if _, err := d.Uninstall(ref); err == nil {
			t.Errorf("%q can be removed", ref)
		}
		d.Together([]string{"a", ref})
		_, _ = d.changeAsAdministrator(driver.UpdateWatch{}, "install", "a")
		expect(t, "questions", calls(rights), []string{"install a" + quiet})
	}
	for _, ref := range []string{"example-tool", "Example.Tool", "7zip.install", "_a", "all-in-one"} {
		if !OnePackage(ref) {
			t.Errorf("%q is refused", ref)
		}
	}
}

// ShellExecuteEx takes only a short command line.
func TestTogether_ALongListIsCut(t *testing.T) {
	rights := &fakeRights{}
	d := &ChocolateyDriver{Folder: t.TempDir(), rights: rights}
	var refs []string
	for n := range 200 {
		refs = append(refs, fmt.Sprintf("example-package-%03d", n))
	}
	d.Together(refs)
	for _, ref := range refs {
		if _, err := d.changeAsAdministrator(driver.UpdateWatch{}, "install", ref); err != nil {
			t.Fatal(err)
		}
	}
	named := 0
	for _, call := range calls(rights) {
		named += strings.Count(call, "example-package-")
		if len(call) > 1800 {
			t.Errorf("a command line of %d characters", len(call))
		}
	}
	if named != len(refs) || len(rights.calls) > 4 {
		t.Errorf("%d names in %d questions", named, len(rights.calls))
	}
}

func TestUpdate_StillAsksForEachApp(t *testing.T) {
	folder := t.TempDir()
	writePackage(t, folder, "example-tool", "1.4.0")
	rights := &fakeRights{err: errRefused}
	d := &ChocolateyDriver{Folder: folder, rights: rights}
	for range 2 {
		_, _ = d.Update(context.Background(), toolUpdate)
	}
	if len(rights.calls) != 2 {
		t.Errorf("%d questions", len(rights.calls))
	}
}
