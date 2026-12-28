// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/backup"
	"github.com/Artexis10/endstate/go-engine/internal/commands"
)

// A download can be complete and still not unpack, for example on a full disk. Half of a backup must not
// take the place of the folder that the person has. Here a path of the backup is too long for the new place.
func TestBackupPull_KeepsTheFolderWhenTheBackupDoesNotUnpack(t *testing.T) {
	pp := newPushPullBackend(t)
	st, _ := stackForPushPull(pp)
	defer commands.ReplaceBackupStackFactoryForTest(func() *backup.Stack { return st })()

	level := strings.Repeat("d", 200)
	profile, place := filepath.Join(t.TempDir(), "profile"), filepath.Join(t.TempDir(), level, level, level)
	target := filepath.Join(place, "target")
	ifcWriteProfile(t, profile, "from the backup")
	deep := level
	for os.MkdirAll(filepath.Join(place, "probe", deep), 0o700) == nil {
		deep = filepath.Join(deep, level)
	}
	if err := os.MkdirAll(filepath.Join(profile, deep), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := commands.RunBackup(commands.BackupFlags{Subcommand: "push", Profile: profile, BackupID: "b-1"}); err != nil {
		t.Fatalf("push: %+v", err)
	}
	ifcWriteProfile(t, target, "of the person")
	if _, err := commands.RunBackup(commands.BackupFlags{Subcommand: "pull", BackupID: "b-1", VersionID: "v-pushed", To: target, Overwrite: true}); err == nil {
		t.Error("the pull reports success")
	}
	if got, _ := os.ReadFile(filepath.Join(target, "manifest.jsonc")); string(got) != "of the person" {
		t.Errorf("the folder of the person now has %q", got)
	}
}
