// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// A command that would ignore a misspelt option gives another result than the person asked for.
func TestEveryCommandButTheHandshakeRefusesAnUnknownOption(t *testing.T) {
	keepRealRunsOut(t)
	for command := range knownCommands {
		if slices.Contains([]string{"rollback", "native", "lock", "unlock"}, command) { // these check their own form
			continue
		}
		line := []string{command, "status", "--exampel=hidden-value"}
		refused := unusableFlag(parseArgs(line))
		if command == "capabilities" {
			if refused != "" {
				t.Errorf("%s refuses %s", command, refused)
			}
			continue
		}
		// Ask first without the command: were the refusal missing, it would run.
		if refused != "--exampel" {
			t.Errorf("%v: refused %q, want --exampel", line, refused)
			continue
		}
		_, eerr := dispatch(parseArgs(line))
		if eerr == nil || eerr.Code != envelope.ErrManifestValidationError || !strings.Contains(eerr.Message, `has no option "--exampel"`) || strings.Contains(eerr.Message, "hidden-value") {
			t.Errorf("%v: error = %+v, want a refusal that names only the option", line, eerr)
		}
	}
}

// Every form that a released desktop app sends to these commands, and every command line that a
// released engine wrote into a scheduled task or timer.
func TestWhatReleasedAppsAndSavedTasksSendIsKnown(t *testing.T) {
	const events = " --events jsonl"
	lines := []string{
		"schedule run --root C:\\Example --json",
		"schedule run --root /srv/example --state-root /srv/state --json",
		"schedule --json enable --manifest example.jsonc --interval weekly --time 09:00 --auto-push --backup-id b1",
		"schedule --json disable",
		"schedule --json status",
		"schedule --json discard-upload --artifact-sha256 abc --confirm",
		"backup --json signup --email a@example.com --save-recovery-to phrase.txt",
		"backup --json claim --token t1 --save-recovery-to phrase.txt",
		"backup --json login --email a@example.com",
		"backup --json logout",
		"backup --json status",
		"backup --json estimate --profile example.endstate --backup-id b1",
		"backup --json subscribe",
		"backup --json browser-session",
		"backup --json recover --email a@example.com",
		"backup --json list",
		"backup --json versions --backup-id b1",
		"backup --json delete --backup-id b1 --confirm",
		"backup --json rename --backup-id b1 --name Example",
		"backup --json delete-version --backup-id b1 --version-id v1 --confirm",
		"backup --json" + events + " push --profile example.endstate --backup-id b1 --name Example --if-changed",
		"backup --json" + events + " pull --backup-id b1 --to example.endstate --version-id v1 --overwrite",
		"account --json delete --confirm",
		"bootstrap --json",
		"import --json --from unigetui --path example.ubundle --out example.jsonc --pin",
		"capabilities --json",
		"report --json --run-id r1",
		"report --json --latest",
		"report --json --last 5",
		"verify --json" + events + " --profile example.jsonc --only a --no-restore --restore-filter apps.a",
		"plan --json" + events + " --manifest example.jsonc --choices example.choices.json",
		"doctor --json",
		"profile --json list",
	}
	args := make([][]string, 0, len(lines)+2)
	for _, line := range lines {
		args = append(args, strings.Fields(line))
	}
	args = append(args, schedule.RunArgs("/srv/example", "/srv/state"), []string{"schedule", "run", "--root", "C:\\Example folder", "--json"})
	for _, line := range args {
		parsed := parseArgs(line)
		if flag := unusableFlag(parsed); flag != "" || parsed.unknownFlag != "" {
			t.Errorf("%v: refuses %q, does not know %q", line, flag, parsed.unknownFlag)
		}
		// A value that is read as a subcommand would mean that its option does not take it.
		if slices.Contains([]string{"schedule", "backup", "account"}, line[0]) && len(parsed.positionalArgs) != 1 {
			t.Errorf("%v: positional arguments %v, want only the subcommand", line, parsed.positionalArgs)
		}
	}
}

// A saved task can carry an option of a newer engine. The check that it starts goes on.
func TestAScheduledRunGoesOnWithoutAnUnknownOption(t *testing.T) {
	orig := dispatchFn
	defer func() { dispatchFn = orig }()
	ran := 0
	dispatchFn = func(p parsedArgs) (interface{}, *envelope.Error) {
		if flag := unusableFlag(p); flag != "" {
			t.Errorf("the run is refused for %s", flag)
		}
		ran++
		return struct{}{}, nil
	}
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"schedule", "run", "--root", root, "--newer-option=hidden-value", "--json"}, &stdout, &stderr); code != 0 || ran != 1 {
		t.Fatalf("code = %d, runs = %d", code, ran)
	}
	if text := stderr.String(); !strings.Contains(text, `"--newer-option"`) || strings.Contains(text, "hidden-value") {
		t.Errorf("stderr = %q, want a warning that names only the option", text)
	}
	if lines := strings.Split(strings.TrimSpace(stdout.String()), "\n"); len(lines) != 1 || !strings.HasPrefix(lines[0], "{") {
		t.Errorf("stdout = %q, want only the envelope", stdout.String())
	}
	stderr.Reset()
	if runCLI([]string{"schedule", "run", "--root", root, "--json"}, io.Discard, &stderr); stderr.Len() != 0 {
		t.Errorf("a run with known options warns: %q", stderr.String())
	}
}
