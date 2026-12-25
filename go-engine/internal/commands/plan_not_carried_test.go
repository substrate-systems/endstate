// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// A Windows save of an old version does not say on which system it was made. The plan on
// Linux names the settings that stay behind, as the dry run does.
func TestPlanNamesWindowsSettingsThatAreNotCarried(t *testing.T) {
	writeRowsCatalogue(t)
	path := writeTempManifest(t, `{"version":1,"name":"old","apps":[{"id":"direct","refs":{"linux":"shared"}}],`+
		`"restore":[{"type":"copy","source":"./configs/sample/a.json","target":"%APPDATA%\\Sample\\a.json"},{"type":"copy","source":"./configs/other/b","target":"~/.other"}],`+
		`"verify":[{"type":"file-exists","path":"%APPDATA%\\Sample\\a.json"}]}`)
	notCarried := func(warnings []CommandWarning) (out []CommandWarning) {
		for _, w := range warnings {
			if w.Code == WarningConfigNotCarried {
				out = append(out, w)
			}
		}
		return out
	}
	onFreshLinux(t, func() {
		for _, only := range []string{"", "direct"} {
			var plan, dry interface{}
			var planErr, dryErr *envelope.Error
			captureStderr(t, func() {
				plan, planErr = RunPlan(PlanFlags{Manifest: path, Only: only})
				dry, dryErr = RunApply(ApplyFlags{Manifest: path, Only: only, DryRun: true, EnableRestore: true})
			})
			if planErr != nil || dryErr != nil {
				t.Fatal(planErr, dryErr)
			}
			got, want := notCarried(plan.(*PlanResult).Warnings), notCarried(dry.(*ApplyResult).Warnings)
			if only == "" && len(want) == 0 {
				t.Fatal("the dry run names nothing")
			}
			if !slices.Equal(got, want) {
				t.Errorf("--only %q: plan = %+v, dry run = %+v", only, got, want)
			}
			if rows := plan.(*PlanResult).RestoreEntries; len(rows) != 1 {
				t.Errorf("--only %q: the plan lists %d entries, want 1", only, len(rows))
			}
		}
	})
}
