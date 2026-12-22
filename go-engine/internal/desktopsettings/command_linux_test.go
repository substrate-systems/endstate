// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The tool must see exactly the environment the engine proved, never this
// process's own variables. A non-zero exit is data, and a chatty command must
// end in an error, because a cut-short reply would read as a different value.
func TestRunCommandPassesOnlyTheGivenEnvironmentAndBoundsOutput(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/not/for/the/tool")
	out, err := RunCommand(context.Background(), time.Minute, 1<<20, []string{"/usr/bin/env"}, []string{"HOME=/home/proven", "LC_ALL=C"})
	if err != nil || out.ExitCode != 0 || strings.Join(strings.Fields(string(out.Stdout)), " ") != "HOME=/home/proven LC_ALL=C" {
		t.Fatalf("environment seen by the command: %+v %v", out, err)
	}
	out, err = RunCommand(context.Background(), time.Minute, 1<<20, []string{"/bin/sh", "-c", "printf out; printf err >&2; exit 3"}, nil)
	if err != nil || out.ExitCode != 3 || string(out.Stdout) != "out" || out.Stderr != "err" {
		t.Fatalf("exit result: %+v %v", out, err)
	}
	if _, err := RunCommand(context.Background(), time.Minute, 1000, []string{"/bin/sh", "-c", "head -c 5000 /dev/zero"}, nil); err == nil {
		t.Fatal("output beyond the bound was accepted")
	}
}

// The desktop's programs use the distribution's build. Another build that comes
// first in PATH may read other system files, so it must not answer for them. A
// system that installs its tools elsewhere still resolves them through PATH.
func TestLookToolPrefersTheDistributionsBuild(t *testing.T) {
	system, other := t.TempDir(), t.TempDir()
	old := systemToolDir
	systemToolDir = system
	t.Cleanup(func() { systemToolDir = old })
	t.Setenv("PATH", other)
	tool := func(dir string) string {
		name := filepath.Join(dir, "tool")
		if err := os.WriteFile(name, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return name
	}
	if got, err := LookTool("tool"); err == nil {
		t.Fatalf("found a missing tool at %q", got)
	}
	want := tool(other)
	if got, err := LookTool("tool"); err != nil || got != want {
		t.Fatalf("without a system build: %q %v, want %q", got, err, want)
	}
	want = tool(system)
	if got, err := LookTool("tool"); err != nil || got != want {
		t.Fatalf("with both builds: %q %v, want %q", got, err, want)
	}
}

// A failed write shows the command's error in a result, so the error names no
// directory. The tool can lie under the home directory when PATH says so.
func TestRunCommandStartFailureNamesNoDirectory(t *testing.T) {
	dir := t.TempDir()
	_, err := RunCommand(context.Background(), time.Minute, 1000, []string{filepath.Join(dir, "tool")}, nil)
	if !errors.Is(err, fs.ErrNotExist) || strings.Contains(err.Error(), dir) {
		t.Fatalf("start failure = %v", err)
	}
}
