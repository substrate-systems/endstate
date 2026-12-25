// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// Each command that acts on a setup names, in one warning, the files that an include
// brings from outside the folder of the setup.
func TestCommandsNameIncludesOutsideTheSetup(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup := filepath.Join(base, "setup", "setup.jsonc")
	outside := []string{filepath.Join(base, "one.jsonc"), filepath.Join(base, "two.jsonc")}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range outside {
		write(path, `{"version":1,"apps":[]}`)
	}
	write(filepath.Join(base, "setup", "part.jsonc"), `{"version":1,"apps":[]}`)

	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]func() (any, *envelope.Error){
		"plan":          func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: setup}) },
		"plan --target": func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: setup, Target: "windows"}) },
		"plan, all rows": func() (any, *envelope.Error) {
			return RunPlan(PlanFlags{Manifest: setup, ShowLeftOut: true, RestoreFilter: "_manifest"})
		},
		"apply":           func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: setup}) },
		"apply --dry-run": func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: setup, DryRun: true}) },
		"apply, all rows": func() (any, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: setup, DryRun: true, EnableRestore: true, ShowLeftOut: true, RestoreFilter: "_manifest"})
		},
		"restore": func() (any, *envelope.Error) { return RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true}) },
		"restore --dry-run": func() (any, *envelope.Error) {
			return RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true, DryRun: true})
		},
		"rebuild": func() (any, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: setup, Confirm: true, NoBootstrap: true})
		},
		"rebuild --dry-run": func() (any, *envelope.Error) { return RunRebuild(RebuildFlags{From: setup, DryRun: true}) },
		"verify":            func() (any, *envelope.Error) { return RunVerify(VerifyFlags{Manifest: setup}) },
	}
	for name, run := range commands {
		for _, brings := range []bool{true, false} {
			t.Run(name+map[bool]string{true: "/outside", false: "/inside"}[brings], func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
				t.Setenv("ENDSTATE_ROOT", repo)
				placeOnHostOS(t, "windows")
				includes := `"part.jsonc"`
				if brings {
					includes += `, "../one.jsonc", "../two.jsonc"`
				}
				write(setup, `{"version":1,"apps":[],"includes":[`+includes+`]}`)
				withMockDriver(&mockDriver{}, func() {
					data, envErr := run()
					if envErr != nil {
						t.Fatal(envErr)
					}
					text, err := json.Marshal(data)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := strings.Count(string(text), `"`+includeOutsideSetup+`"`), map[bool]int{true: 1}[brings]; got != want {
						t.Fatalf("%d warnings, want %d: %s", got, want, text)
					}
					for _, path := range outside {
						if brings && !strings.Contains(string(text), filepath.Base(path)) {
							t.Errorf("%s is not named: %s", path, text)
						}
					}
				})
			})
		}
	}
}
