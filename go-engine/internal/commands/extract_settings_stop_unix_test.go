// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// Ctrl-C removes what the run made, and a folder that was there before stays with its rights.
func TestAStoppedExtractLeavesNothing(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	from := programsSave().at(t)
	for _, last := range []bool{false, true} {
		for _, made := range []bool{false, true} {
			out := filepath.Join(t.TempDir(), "settings")
			if made {
				if err := os.Mkdir(out, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			sent := false
			stop := checkpoint.Observe(func(step, name string) {
				if step == "put" && !sent && (name == extractGuideName) == last {
					sent = true
					if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
						t.Error(err)
					}
					time.Sleep(time.Second) // for the program to hear it
				}
			})
			refusedExtract(t, ExtractSettingsFlags{From: from, Out: out}, envelope.ErrSaveStopped)
			stop()
			content, err := os.ReadDir(out)
			if !sent || made != (err == nil) || len(content) != 0 {
				t.Errorf("signal %v: it leaves %v, %v", sent, content, err)
			}
			if info, err := os.Lstat(out); made && (err != nil || info.Mode().Perm() != 0o755) {
				t.Errorf("the folder is now %v, %v", info, err)
			}
		}
	}
}
