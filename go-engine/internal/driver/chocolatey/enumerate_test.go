// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

func TestEnumerateInstalledUsesCurrentLocalListSyntax(t *testing.T) {
	var calls [][]string
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":           {stdout: "2.4.1\n"},
		"list --limit-output": {stdout: "git|2.46.0\n"},
	}, &calls)}

	_, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled returned error: %v", err)
	}
	want := [][]string{{"choco", "--version"}, {"choco", "list", "--limit-output"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

// The package of Chocolatey itself says its version, so a current one is started once. The list of an older
// one without --local-only would be what its sources offer.
func TestAFreshChocolateyIsNotAskedForItsVersion(t *testing.T) {
	for name, tc := range map[string]struct{ version, answer, want string }{
		"current": {"2.4.1", "", "list --limit-output, list --limit-output"},
		// It is remembered only from 2 on, for an update can come in between.
		"older": {"1.4.0", "1.4.0", "--version, list --local-only --limit-output, --version, list --local-only --limit-output"},
		// The program answers once for the run.
		"unclear": {"", "2.4.1", "--version, list --limit-output, list --limit-output"},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			own := filepath.Join(folder, "lib", "chocolatey")
			if err := os.MkdirAll(own, 0o755); err != nil {
				t.Fatal(err)
			}
			var pkg bytes.Buffer
			archive := zip.NewWriter(&pkg)
			w, err := archive.Create("chocolatey.nuspec")
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(w, "\ufeff<?xml version=\"1.0\" encoding=\"utf-8\"?><package><metadata><version>%s</version></metadata></package>", tc.version)
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(own, "chocolatey.nupkg"), pkg.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			var calls [][]string
			var major atomic.Int32
			list := scriptedResponse{stdout: "git|2.46.0\n"}
			for range 2 { // one run makes more than one driver
				d := &ChocolateyDriver{major: &major, Folder: folder, Executable: filepath.Join(folder, "bin", "choco.exe"), ExecCommand: scriptedCommand(map[string]scriptedResponse{
					"--version": {stdout: tc.answer + "\n"}, "list --limit-output": list, "list --local-only --limit-output": list,
				}, &calls)}
				if _, err := d.EnumerateInstalled(); err != nil {
					t.Fatal(err)
				}
			}
			var got []string
			for _, call := range calls {
				got = append(got, strings.Join(call[1:], " "))
			}
			if strings.Join(got, ", ") != tc.want {
				t.Errorf("asked %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnumerateInstalledAsksForTheVersionOnlyWithoutItsRecord(t *testing.T) {
	for name, tc := range map[string]struct {
		record    string
		elsewhere bool // the program is not the one of the folder
		answer    string
		want      string
	}{
		"current":               {record: "2.4.1", want: "list --limit-output"},
		"older":                 {record: "1.4.0", answer: "1.4.0", want: "--version, list --local-only --limit-output"},
		"no record":             {answer: "2.4.1", want: "--version, list --limit-output"},
		"no version":            {record: "next", answer: "2.4.1", want: "--version, list --limit-output"},
		"of another Chocolatey": {record: "2.4.1", elsewhere: true, answer: "1.4.0", want: "--version, list --local-only --limit-output"},
	} {
		t.Run(name, func(t *testing.T) {
			folder, program := t.TempDir(), t.TempDir()
			if !tc.elsewhere {
				program = folder
			}
			if tc.record != "" {
				writePackage(t, folder, "chocolatey", tc.record)
			}
			var calls [][]string
			list := scriptedResponse{stdout: "git|2.46.0\n"}
			d := &ChocolateyDriver{Folder: folder, Executable: filepath.Join(program, "bin", "choco.exe"), ExecCommand: scriptedCommand(map[string]scriptedResponse{
				"--version": {stdout: tc.answer + "\n"}, "list --limit-output": list, "list --local-only --limit-output": list,
			}, &calls)}
			if _, err := d.EnumerateInstalled(); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, call := range calls {
				got = append(got, strings.Join(call[1:], " "))
			}
			if strings.Join(got, ", ") != tc.want {
				t.Errorf("asked %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnumerateInstalledUsesLegacyLocalOnlySyntax(t *testing.T) {
	var calls [][]string
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":                        {stdout: "1.4.0\n"},
		"list --local-only --limit-output": {stdout: "git|2.46.0\n"},
	}, &calls)}

	_, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled returned error: %v", err)
	}
	want := [][]string{{"choco", "--version"}, {"choco", "list", "--local-only", "--limit-output"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestEnumerateInstalledParsesLedgerDeterministically(t *testing.T) {
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":           {stdout: "2.4.1\n"},
		"list --limit-output": {stdout: "Id|Version\nZulu|3.0\nalpha|2.0\nChocolatey v2.4.1\n|1.0\nalpha|1.0\nempty-version|\nmalformed\n"},
	}, nil)}

	got, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled returned error: %v", err)
	}
	want := []driver.InstalledPackage{
		{Ref: "alpha", DisplayName: "alpha", Version: "1.0"},
		{Ref: "alpha", DisplayName: "alpha", Version: "2.0"},
		{Ref: "empty-version", DisplayName: "empty-version", Version: ""},
		{Ref: "Zulu", DisplayName: "Zulu", Version: "3.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("packages = %+v, want %+v", got, want)
	}
}

// Chocolatey leaves out a package with a damaged description, and still succeeds.
func TestEnumerateInstalledNamesAPackageThatTheListLacks(t *testing.T) {
	folder := t.TempDir()
	for _, id := range []string{"Git", "damaged"} {
		writePackage(t, folder, id, "1.0")
	}
	write(t, filepath.Join(folder, "lib", "leftover", "tools.txt"), "no package")
	for list, want := range map[string][]driver.InstalledPackage{
		"git|1.0\n":              {{Ref: "damaged", DisplayName: "damaged", Unreadable: true}},
		"git|1.0\ndamaged|1.0\n": nil,
		"":                       nil, // an empty list is a failure of its own
	} {
		d := &ChocolateyDriver{Folder: folder, ExecCommand: scriptedCommand(map[string]scriptedResponse{"--version": {stdout: "2.4.1\n"}, "list --limit-output": {stdout: list}}, nil)}
		got, err := d.EnumerateInstalled()
		if err != nil {
			t.Fatal(err)
		}
		if got = slices.DeleteFunc(got, func(pkg driver.InstalledPackage) bool { return !pkg.Unreadable }); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("list %q: %+v could not be read, want %+v", list, got, want)
		}
	}
}

func TestEnumerateInstalledExitTwoMeansNoLocalPackages(t *testing.T) {
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":           {stdout: "2.4.1\n"},
		"list --limit-output": {exitCode: 2},
	}, nil)}

	got, err := d.EnumerateInstalled()
	if err != nil {
		t.Fatalf("EnumerateInstalled returned error: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("packages = %#v, want non-nil empty slice", got)
	}
}

func TestEnumerateInstalledReportsListFailure(t *testing.T) {
	d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":           {stdout: "2.4.1\n"},
		"list --limit-output": {exitCode: 7},
	}, nil)}

	if _, err := d.EnumerateInstalled(); err == nil {
		t.Fatal("EnumerateInstalled succeeded after failed local list")
	}
}

func TestEnumerateInstalledReportsVersionProbeFailures(t *testing.T) {
	tests := []struct {
		name     string
		response scriptedResponse
	}{
		{name: "nonzero", response: scriptedResponse{exitCode: 7}},
		{name: "malformed", response: scriptedResponse{stdout: "not-a-version\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &ChocolateyDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
				"--version": tt.response,
			}, nil)}
			if _, err := d.EnumerateInstalled(); err == nil {
				t.Fatal("EnumerateInstalled succeeded with unusable Chocolatey version response")
			}
		})
	}
}

func TestHangingProgram(t *testing.T) {
	if os.Getenv("ES_HANGING_PROGRAM") == "1" {
		time.Sleep(time.Minute)
	}
}

// A command that only looks holds the lock of the package managers, so one that never answers must end.
func TestEnumerateInstalledWithin_EndsAPackageManagerThatDoesNotAnswer(t *testing.T) {
	hanging := func(string, ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHangingProgram$")
		cmd.Env = append(os.Environ(), "ES_HANGING_PROGRAM=1")
		return cmd
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	installed, err := driver.EnumerateInstalled(ctx, &ChocolateyDriver{ExecCommand: hanging})
	if !errors.Is(err, context.DeadlineExceeded) || installed != nil {
		t.Errorf("installed = %v, error = %v; want no list and context.DeadlineExceeded", installed, err)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("it took %v", took)
	}
}
