// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dnf5

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

// fakeDNF runs body as DNF5. $stored is the folder of the transaction when DNF5 stores one.
func fakeDNF(t *testing.T, body string) runCommand {
	t.Helper()
	program := filepath.Join(t.TempDir(), "dnf5")
	script := "#!/bin/bash\nfor word; do case $word in --store=*) stored=${word#--store=};; esac; done\n" + body + "\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context, dir string, args ...string) error { return runDNF(ctx, program, dir, args) }
}

func TestAFailedPreviewSaysWhatDNFSaid(t *testing.T) {
	_, err := prepare(context.Background(), []string{"editor"}, false, fakeDNF(t,
		`echo "Updating and loading repositories:"; echo "No match for argument: editor" >&2; exit 1`))
	if err == nil || !strings.Contains(err.Error(), "DNF5 says:\n") || !strings.Contains(err.Error(), "No match for argument: editor") {
		t.Fatalf("error: %v", err)
	}
	if errors.Is(err, ErrUncertain) {
		t.Errorf("a preview changes nothing: %v", err)
	}
}

// Some failures are on the standard output only.
func TestAFailureOnTheStandardOutputIsNotLost(t *testing.T) {
	_, err := prepare(context.Background(), []string{"editor"}, false, fakeDNF(t, `echo "Curl error (28): Timeout was reached"; exit 1`))
	if err == nil || !strings.Contains(err.Error(), "Curl error (28)") {
		t.Fatalf("error: %v", err)
	}
}

func TestAFailedReplaySaysWhatDNFSaidAndStaysUncertain(t *testing.T) {
	stored := storedInstall
	fixture := &fixtureRunner{store: stored}
	replay := fakeDNF(t, `echo "Rpm transaction failed: the disk is full" >&2; exit 1`)
	tx, err := prepare(context.Background(), []string{"editor"}, false, func(ctx context.Context, dir string, args ...string) error {
		if slices.Contains(args, "replay") {
			return replay(ctx, dir, args...)
		}
		return fixture.command(ctx, dir, args...)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Close()
	err = tx.Commit(context.Background(), tx.Digest)
	if !errors.Is(err, ErrUncertain) || !strings.Contains(err.Error(), "the disk is full") {
		t.Fatalf("error: %v", err)
	}
}

// DNF5 updates a package that the new one needs in a newer version. Native refuses that, and
// only an update of the system helps. No update helps against another effect.
func TestAnInstallationThatNeedsAnUpdateSaysSo(t *testing.T) {
	effect := func(action, nevra string) string {
		return `{"nevra":"` + nevra + `","action":"` + action + `","reason":"Dependency","repo_id":"@System"}`
	}
	for name, tc := range map[string]struct {
		effects []string
		want    []string // nil means that an update does not help
	}{
		"update":             {[]string{effect("Upgrade", "editor-lib-2-1.x86_64"), effect("Replaced", "editor-lib-1-1.x86_64")}, []string{"editor-lib"}},
		"downgrade":          {[]string{effect("Downgrade", "editor-lib-1-1.x86_64"), effect("Replaced", "editor-lib-2-1.x86_64")}, nil},
		"removal":            {[]string{effect("Remove", "editor-lib-1-1.x86_64")}, nil},
		"update and removal": {[]string{effect("Upgrade", "editor-lib-2-1.x86_64"), effect("Remove", "other-1-1.x86_64")}, nil},
		"replaced only":      {[]string{effect("Replaced", "other-1-1.x86_64")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := &fixtureRunner{store: `{"version":"1.0","rpms":[` + strings.Join(tc.effects, ",") + `]}`}
			_, err := prepare(context.Background(), []string{"editor"}, false, fixture.command)
			if err == nil {
				t.Fatal("native accepted an effect other than a new installation")
			}
			var update *native.UpdateFirst
			if errors.As(err, &update) != (tc.want != nil) || update != nil && !slices.Equal(update.Packages, tc.want) {
				t.Errorf("error: %v", err)
			}
		})
	}
}
