// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
)

func runRevertInRoot(t *testing.T, repoRoot string, dryRun ...bool) (interface{}, *envelope.Error, *bytes.Buffer) {
	t.Helper()
	originalRoot, originalEmitter := resolveRepoRootFn, newRevertEmitterFn
	buffer := &bytes.Buffer{}
	resolveRepoRootFn = func() string { return repoRoot }
	newRevertEmitterFn = func(runID string, jsonl bool) *events.Emitter {
		return events.NewEmitterWithWriter(runID, jsonl, buffer)
	}
	t.Cleanup(func() { resolveRepoRootFn, newRevertEmitterFn = originalRoot, originalEmitter })
	data, envErr := RunRevert(RevertFlags{Events: "jsonl", DryRun: len(dryRun) > 0 && dryRun[0]})
	return data, envErr, buffer
}

// The desktop app asks revert whether there is anything to undo. A profile
// that never restored files has no journal, and that answer is not a failure.
func TestRunRevertWithNothingToRevertSucceedsEmpty(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, repoRoot string){
		"no logs directory": func(*testing.T, string) {},
		"logs directory without a journal": func(t *testing.T, repoRoot string) {
			if err := os.MkdirAll(filepath.Join(repoRoot, "logs"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, dryRun := range []bool{false, true} {
			t.Run(name+fmt.Sprintf(" dryRun=%v", dryRun), func(t *testing.T) {
				repoRoot := t.TempDir()
				prepare(t, repoRoot)
				data, envErr, buffer := runRevertInRoot(t, repoRoot, dryRun)
				if envErr != nil {
					t.Fatalf("RunRevert() error = %+v, want success", envErr)
				}
				wire, keys := decodeRevertWire(t, data)
				// Clients read a null run id as "nothing to undo".
				if wire.DryRun != dryRun || string(keys["revertedRestoreRunId"]) != "null" || string(keys["backupLocation"]) != "null" ||
					wire.RevertCount != 0 || wire.SkipCount != 0 || wire.FailCount != 0 || string(keys["results"]) != "[]" || string(keys["journalUsed"]) != `""` {
					t.Fatalf("data = %s", keys)
				}
				var summary map[string]any
				lines := bytes.Split(bytes.TrimSpace(buffer.Bytes()), []byte("\n"))
				if err := json.Unmarshal(lines[len(lines)-1], &summary); err != nil {
					t.Fatalf("events = %s: %v", buffer.String(), err)
				}
				if summary["event"] != "summary" || summary["total"] != float64(0) || summary["success"] != float64(0) || summary["skipped"] != float64(0) || summary["failed"] != float64(0) {
					t.Fatalf("summary = %v", summary)
				}
			})
		}
	}
}

// A journal that is there but cannot be used is not the same as no journal:
// reporting success would hide files the user still needs to recover. The
// undo preview must say so too, not claim there is nothing to undo.
func TestRunRevertStillFailsWhenJournalCannotBeRead(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("journal bytes are corrupt dryRun=%v", dryRun), func(t *testing.T) {
			repoRoot := t.TempDir()
			logsDir := filepath.Join(repoRoot, "logs")
			if err := os.MkdirAll(logsDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(logsDir, "restore-journal-corrupt.json"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, envErr, _ := runRevertInRoot(t, repoRoot, dryRun); envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
				t.Fatalf("envErr = %+v, want RESTORE_FAILED", envErr)
			}
		})
		t.Run(fmt.Sprintf("logs directory cannot be listed dryRun=%v", dryRun), func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("Windows reports a file in the logs directory's place as a missing path, so this injection cannot make it unlistable")
			}
			repoRoot := t.TempDir()
			if err := os.WriteFile(filepath.Join(repoRoot, "logs"), []byte("not a directory"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, envErr, _ := runRevertInRoot(t, repoRoot, dryRun); envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
				t.Fatalf("envErr = %+v, want RESTORE_FAILED", envErr)
			}
		})
	}
}
