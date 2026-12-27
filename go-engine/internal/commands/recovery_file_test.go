// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// The earlier file can hold the only phrase of an account.
func TestWriteRecoveryFile_KeepsTheFileThatIsThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.txt")
	for _, want := range []string{"recovery.txt", "recovery (2).txt", "recovery (3).txt"} {
		got, err := writeRecoveryFile(path, "", "phrase of "+want)
		if err != nil || filepath.Base(got) != want {
			t.Fatalf("written to %q, %v; want %q", got, err, want)
		}
	}
	first, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(first), "phrase of recovery.txt") {
		t.Errorf("the first phrase is gone: %q, %v", first, err)
	}
}

func TestWriteRecoveryFile_RefusesAFolder(t *testing.T) {
	if got, err := writeRecoveryFile(t.TempDir(), "", "phrase"); err == nil {
		t.Errorf("written to %q beside the folder", got)
	}
}

func TestAfterFailedAccount(t *testing.T) {
	for name, tc := range map[string]struct{ refused, made, stays bool }{
		"the server refused":                     {refused: true},
		"the answer can be what was lost":        {stays: true},
		"the account is there, the store failed": {made: true, stays: true},
	} {
		path, err := writeRecoveryFile(filepath.Join(t.TempDir(), "recovery.txt"), "user@example.com", "phrase")
		if err != nil {
			t.Fatal(err)
		}
		before := envelope.NewError(envelope.ErrBackendError, "failed")
		before.Refused = tc.refused
		failed := afterFailedAccount(path, tc.made, before)
		if _, err := os.Stat(path); (err == nil) != tc.stays {
			t.Errorf("%s: the file stays = %v, want %v", name, err == nil, tc.stays)
		}
		if strings.Contains(failed.Remediation, path) != tc.stays || (failed.Detail != nil) != tc.stays {
			t.Errorf("%s: remediation = %q, detail = %v", name, failed.Remediation, failed.Detail)
		}
	}
}
