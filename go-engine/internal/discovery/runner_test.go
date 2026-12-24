// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandValidationRejectsShellAndUnboundedOutput(t *testing.T) {
	for name, command := range map[string]Command{
		"shell":     {Path: "sh", Args: []string{"-c", "whoami"}, MaxOutputBytes: 1024},
		"unbounded": {Path: "apt-mark", Args: []string{"showmanual"}},
		"too large": {Path: "apt-mark", Args: []string{"showmanual"}, MaxOutputBytes: MaxCommandOutputBytes + 1},
	} {
		t.Run(name, func(t *testing.T) {
			if err := command.Validate(); err == nil {
				t.Fatalf("command %+v was accepted", command)
			}
		})
	}
	if err := (Command{Path: "apt-mark", Args: []string{"showmanual"}, MaxOutputBytes: 1024}).Validate(); err != nil {
		t.Fatalf("fixed argv command rejected: %v", err)
	}
}

func TestExecRunnerBoundsRawOutput(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_DISCOVERY_RUNNER_HELPER", "1")
	_, err = (ExecRunner{}).Run(context.Background(), Command{
		Path: executable, Args: []string{"-test.run=^TestDiscoveryRunnerHelper$", "-test.v"}, MaxOutputBytes: 32,
	})
	var limitErr *OutputLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("Run error = %T %v, want OutputLimitError", err, err)
	}
}

// A scheduled run has no Nix on its PATH. The runner must start the Nix that the
// engine itself found, or the person's Nix apps vanish from the result.
func TestExecRunnerStartsTheNixThatTheEngineFinds(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ENDSTATE_NIX_BIN", executable)
	t.Setenv("ENDSTATE_DISCOVERY_RUNNER_HELPER", "1")
	output, err := (ExecRunner{}).Run(context.Background(), Command{
		Path: "nix", Args: []string{"-test.run=^TestDiscoveryRunnerHelper$"}, MaxOutputBytes: 1024,
	})
	if err != nil || string(output) != strings.Repeat("x", 128) {
		t.Fatalf("Run = %q, %v; want the output of the Nix that the engine finds", output, err)
	}
}

func TestExecRunnerReportsAMissingNixAsNotAvailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ENDSTATE_NIX_BIN", filepath.Join(t.TempDir(), "nix"))
	_, err := (ExecRunner{}).Run(context.Background(), Command{Path: "nix", Args: []string{"--version"}, MaxOutputBytes: 1024})
	if !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("Run error = %v, want ErrNotAvailable", err)
	}
}

func TestExecRunnerNoticesWhatAProgramSkips(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_DISCOVERY_RUNNER_HELPER", "1")
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	for text, want := range map[string]error{
		"warning: old lock\nerror: could not open file desc\n": ErrIncomplete,
		"warning: no error: all is well\n":                     nil,
	} {
		t.Setenv("ENDSTATE_DISCOVERY_RUNNER_STDERR", text)
		command := Command{Path: executable, Args: []string{"-test.run=^TestDiscoveryRunnerHelper$"}, MaxOutputBytes: 1024, NamesErrors: true}
		output, err := (ExecRunner{}).Run(context.Background(), command)
		if !errors.Is(err, want) || !strings.Contains(string(output), "a list in C.UTF-8") {
			t.Errorf("%q: output %q, error %v", text, output, err)
		}
		command.NamesErrors = false
		if output, err := (ExecRunner{}).Run(context.Background(), command); err != nil || !strings.Contains(string(output), "de_DE") {
			t.Errorf("%q for another program: output %q, error %v", text, output, err)
		}
	}
}

func TestDiscoveryRunnerHelper(t *testing.T) {
	if os.Getenv("ENDSTATE_DISCOVERY_RUNNER_HELPER") != "1" {
		return
	}
	if text := os.Getenv("ENDSTATE_DISCOVERY_RUNNER_STDERR"); text != "" {
		fmt.Println("a list in " + os.Getenv("LC_ALL"))
		fmt.Fprint(os.Stderr, text)
		os.Exit(0)
	}
	fmt.Print(strings.Repeat("x", 128))
	os.Exit(0)
}
