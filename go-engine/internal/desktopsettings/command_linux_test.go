// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import (
	"context"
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
