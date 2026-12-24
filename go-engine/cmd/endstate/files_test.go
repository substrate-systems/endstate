// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

func runFilesCLI(t *testing.T, args ...string) (commands.FilesFlags, int, string) {
	t.Helper()
	var got commands.FilesFlags
	previous := runFilesFn
	runFilesFn = func(f commands.FilesFlags) (interface{}, *envelope.Error) {
		got = f
		return map[string]string{}, nil
	}
	defer func() { runFilesFn = previous }()
	var out, errs bytes.Buffer
	code := runCLI(append([]string{"files"}, args...), &out, &errs)
	return got, code, out.String() + errs.String()
}

func TestFilesOptions(t *testing.T) {
	disk, one, two := t.TempDir(), t.TempDir(), t.TempDir()
	got, code, out := runFilesCLI(t, "copy", "--disk="+disk, "--only", "documents, pictures", "--add", one, "--add", two, "--dry-run", "--json", "--events", "jsonl")
	if code != 0 || got.Subcommand != "copy" || got.Disk != filepath.Clean(disk) || !slices.Equal(got.Only, []string{"documents", "pictures"}) ||
		!slices.Equal(got.Added, []string{one, two}) || !got.DryRun || got.Events != "jsonl" || got.EnvelopeID == "" {
		t.Errorf("%d: %+v: %s", code, got, out)
	}
	got, code, _ = runFilesCLI(t, "restore", "--from", "copy", "--to", "own-folder")
	if code != 0 || !filepath.IsAbs(got.From) || got.To != "own-folder" || got.DryRun || got.Only != nil {
		t.Errorf("%d: %+v", code, got)
	}
}

// An option that the command does not follow must never give a run that does more than asked.
func TestFilesRefusesWhatItDoesNotKnow(t *testing.T) {
	for _, args := range [][]string{
		{}, {"move"}, {"--json"}, {"copy"}, {"copy", "--disk"}, {"copy", "--disk", ""}, {"copy", "--disk", "/d", "--dryrun"}, {"copy", "--disk", "/d", "--dry-run=false"},
		{"copy", "--disk", "/d", "--only", ""}, {"copy", "--disk", "/d", "--only", ","}, {"copy", "--disk", "/d", "--only", "all"}, {"copy", "--disk", "/d", "--only", "--dry-run"},
		{"copy", "--disk", "/d", "--disk", "/e"}, {"copy", "--disk", "/d", "more"}, {"copy", "--disk", "/d", "--from", "/x"},
		{"restore"}, {"restore", "--from", "/x", "--to", "elsewhere"}, {"restore", "--from", "/x", "--add", "/y"},
		{"undo", "--only", "pictures"}, {"undo", "--run-id", ""}, {"places", "--path="}, {"copy", "--disk", "/d", "--setup", " "}, {"scan", "--add", ""}, {"scan", "--dry-run"}, {"places", "--events", "text"},
	} {
		got, code, out := runFilesCLI(t, args...)
		if code == 0 || got.Subcommand != "" {
			t.Errorf("%q ran: %+v: %s", args, got, out)
		}
	}
	if _, code, out := runFilesCLI(t, "copy", "--help"); code != 0 || !strings.Contains(out, "files <subcommand>") {
		t.Errorf("help: %d, %s", code, out)
	}
}
