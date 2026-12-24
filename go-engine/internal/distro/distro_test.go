// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package distro

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain also plays the package tool: a query runs this test binary again
// with the text that the tool prints and the way that it ends.
func TestMain(m *testing.M) {
	if output, ok := os.LookupEnv("ENDSTATE_TEST_TOOL_OUTPUT"); ok {
		if os.Getenv("LC_ALL") != "C" {
			output = "the tool answers in the person's language\n"
		}
		fmt.Print(output)
		fmt.Fprint(os.Stderr, os.Getenv("ENDSTATE_TEST_TOOL_ERRORS"))
		code, end := 0, os.Getenv("ENDSTATE_TEST_TOOL_END")
		switch end {
		case "hang":
			time.Sleep(10 * time.Second)
		case "killed":
			self, _ := os.FindProcess(os.Getpid())
			self.Kill()
			time.Sleep(10 * time.Second)
		default:
			code, _ = strconv.Atoi(end)
		}
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// tool gives a host whose package tool prints and ends as told.
func tool(output, errors, end string, asked *[]string) *Host {
	return &Host{ExecCommand: func(name string, args ...string) *exec.Cmd {
		*asked = append([]string{name}, args...)
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "ENDSTATE_TEST_TOOL_OUTPUT="+output, "ENDSTATE_TEST_TOOL_ERRORS="+errors, "ENDSTATE_TEST_TOOL_END="+end)
		return cmd
	}}
}

// A preference can depend on the version of the installed app, so each manager
// gives the version beside the name. A package that is only half there counts
// as absent.
func TestInstalledGivesTheVersionOfEachPackage(t *testing.T) {
	for manager, query := range map[Manager]struct {
		name, format, output, errors, exit string
		want                               map[string]string
	}{
		APT:    {"dpkg-query", "${Package}\t${Version}\t${db:Status-Status}\n", "obs-studio\t30.2.3+dfsg-2\tinstalled\ncode\t1.90\tconfig-files\ncodium\t\tnot-installed\n", "", "0", map[string]string{"obs-studio": "30.2.3+dfsg-2"}},
		DNF:    {"rpm", "%{NAME}\t%{VERSION}\n", "obs-studio\t31.0.3\npackage code is not installed\npackage codium is not installed\n", "", "2", map[string]string{"obs-studio": "31.0.3"}},
		Pacman: {"pacman", "-Q", "obs-studio 31.0.3-1\n", "error: package 'code' was not found\nerror: package 'codium' was not found\n", "1", map[string]string{"obs-studio": "31.0.3-1"}},
	} {
		t.Run(string(manager), func(t *testing.T) {
			var asked []string
			host := tool(query.output, query.errors, query.exit, &asked)
			got, err := host.Installed(manager, []string{"obs-studio", "code", "codium"})
			if err != nil || !maps.Equal(got, query.want) {
				t.Errorf("installed %v (%v), want %v", got, err, query.want)
			}
			if asked[0] != query.name || !slices.Equal(asked[len(asked)-5:], []string{query.format, "--", "obs-studio", "code", "codium"}) {
				t.Errorf("asked %q", asked)
			}
		})
	}
}

// A tool that fails says nothing about the packages that it did not list. That
// is another answer than "not installed", which the same exit code can carry.
func TestInstalledReportsAFailedQuery(t *testing.T) {
	limit := queryLimit
	t.Cleanup(func() { queryLimit = limit })
	for _, query := range []struct {
		label                     string
		manager                   Manager
		output, errors, end, says string
	}{
		{"rpm cannot open its database", DNF, "obs-studio\t31.0.3\n", "error: cannot open Packages database in /usr/lib/sysimage/rpm\n", "1", "rpm: error: cannot open Packages database"},
		{"rpm names an absent package and a fault", DNF, "obs-studio\t31.0.3\npackage code is not installed\n", "error: rpmdbNextIterator: skipping h#7\n", "2", "rpm: error: rpmdbNextIterator"},
		{"rpm says nothing", Zypper, "obs-studio\t31.0.3\n", "", "127", "rpm: exit status 127"},
		{"rpm is killed", DNF, "obs-studio\t31.0.3\npackage code is not installed\n", "", "killed", "rpm: "},
		{"rpm does not end", DNF, "obs-studio\t31.0.3\npackage code is not installed\n", "", "hang", "rpm: no answer in"},
		{"dpkg-query stops at its database", APT, "obs-studio\t31.0.3\tinstalled\n", "dpkg-query: error: failed to open package info file '/var/lib/dpkg/status' for reading: Permission denied\n", "2", "dpkg-query: error: failed to open"},
		{"pacman cannot start", Pacman, "obs-studio 31.0.3\n", "error: failed to initialize alpm library:\n(root: /, dbpath: /var/lib/pacman/)\n", "1", "pacman: error: failed to initialize"},
	} {
		t.Run(query.label, func(t *testing.T) {
			if query.end == "killed" && runtime.GOOS == "windows" {
				t.Skip("Windows gives a killed process an ordinary exit code, and no package tool runs there")
			}
			if queryLimit = limit; query.end == "hang" {
				queryLimit = 2 * time.Second
			}
			var asked []string
			got, err := tool(query.output, query.errors, query.end, &asked).Installed(query.manager, []string{"obs-studio", "code"})
			if err == nil || !strings.HasPrefix(err.Error(), query.says) || errors.Is(err, ErrUnavailable) {
				t.Errorf("error %v, want %q", err, query.says)
			}
			if query.end != "hang" && got["obs-studio"] != "31.0.3" {
				t.Errorf("the package that the tool listed is lost: %v", got)
			}
		})
	}
}

// Each tool names its packages beside the path, so an answer about one file is never taken for
// another. Files that nobody owns have no answer, and a failed query keeps what it did say.
func TestOwnersGivesThePackagesOfEachFile(t *testing.T) {
	const menu = "/usr/share/applications/"
	files := []string{menu + "example-notes.desktop", menu + "Example Two.desktop", menu + "nobody.desktop"}
	want := map[string][]string{files[0]: {"example-notes"}, files[1]: {"example-common", "example-two"}}
	for manager, query := range map[Manager]struct{ start, output, errors string }{
		APT: {"dpkg-query -S -- ",
			"diversion by example from: " + files[0] + "\n" + "example-notes:amd64: " + files[0] + "\n" + "example-two, example-common: " + files[1] + "\n" + "other: " + menu + "other.desktop\n",
			"dpkg-query: no path found matching pattern " + files[2] + "\n"},
		DNF: {"rpm -qf --qf [%{=NAME}\t%{FILENAMES}\n] -- ",
			"example-notes\t" + files[0] + "\n" + "example-notes\t/usr/bin/example-notes\n" + "example-two\t" + files[1] + "\n" + "example-common\t" + files[1] + "\n" + "example-two\t" + files[1] + "\n" + "file " + files[2] + " is not owned by any package\n", ""},
		Pacman: {"pacman -Qo -- ",
			files[0] + " is owned by example-notes 2.1-1\n" + files[1] + " is owned by example-two 1-1\n" + files[1] + " is owned by example-common 1-1\n",
			"error: No package owns " + files[2] + "\n"},
	} {
		managers := []Manager{manager}
		if manager == DNF {
			managers = append(managers, Zypper)
		}
		for _, manager := range managers {
			var asked []string
			got := tool(query.output, query.errors, "1", &asked).Owners(manager, files)
			if !maps.EqualFunc(got, want, slices.Equal) {
				t.Errorf("%s: %q, want %q", manager, got, want)
			}
			if command := query.start + strings.Join(files, " "); strings.Join(asked, " ") != command {
				t.Errorf("%s asked %q, want %q", manager, asked, command)
			}
		}
	}
	var asked []string
	if got := tool("", "", "0", &asked).Owners(APT, nil); len(got) != 0 || asked != nil {
		t.Errorf("no file: %q asked %q", got, asked)
	}
	if got := tool("", "", "0", &asked).Owners("unknown", files); len(got) != 0 || asked != nil {
		t.Errorf("an unknown manager: %q asked %q", got, asked)
	}
	if got := (&Host{ExecCommand: func(string, ...string) *exec.Cmd { return exec.Command("endstate-no-such-tool") }}).Owners(DNF, files); len(got) != 0 {
		t.Errorf("without the tool: %q", got)
	}
}
