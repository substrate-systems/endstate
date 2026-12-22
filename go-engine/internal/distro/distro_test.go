// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package distro

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"testing"
)

// TestMain also plays the package tool: a query runs this test binary again
// with the text that the tool prints.
func TestMain(m *testing.M) {
	if output, ok := os.LookupEnv("ENDSTATE_TEST_TOOL_OUTPUT"); ok {
		fmt.Print(output)
		os.Exit(1) // rpm, dpkg-query and pacman do so when one package is absent
	}
	os.Exit(m.Run())
}

// A preference can depend on the version of the installed app, so each manager
// gives the version beside the name. A package that is only half there counts
// as absent.
func TestInstalledGivesTheVersionOfEachPackage(t *testing.T) {
	for manager, tool := range map[Manager]struct {
		name, format, output string
		want                 map[string]string
	}{
		APT:    {"dpkg-query", "${Package}\t${Version}\t${db:Status-Status}\n", "obs-studio\t30.2.3+dfsg-2\tinstalled\ncode\t1.90\tconfig-files\ncodium\t\tnot-installed\n", map[string]string{"obs-studio": "30.2.3+dfsg-2"}},
		DNF:    {"rpm", "%{NAME}\t%{VERSION}\n", "obs-studio\t31.0.3\npackage code is not installed\n", map[string]string{"obs-studio": "31.0.3"}},
		Pacman: {"pacman", "-Q", "obs-studio 31.0.3-1\n", map[string]string{"obs-studio": "31.0.3-1"}},
	} {
		t.Run(string(manager), func(t *testing.T) {
			var asked []string
			host := Host{ExecCommand: func(name string, args ...string) *exec.Cmd {
				asked = append([]string{name}, args...)
				cmd := exec.Command(os.Args[0])
				cmd.Env = append(os.Environ(), "ENDSTATE_TEST_TOOL_OUTPUT="+tool.output)
				return cmd
			}}
			got, err := host.Installed(manager, []string{"obs-studio", "code", "codium"})
			if err != nil || !maps.Equal(got, tool.want) {
				t.Errorf("installed %v (%v), want %v", got, err, tool.want)
			}
			if asked[0] != tool.name || !slices.Equal(asked[len(asked)-5:], []string{tool.format, "--", "obs-studio", "code", "codium"}) {
				t.Errorf("asked %q", asked)
			}
		})
	}
}
