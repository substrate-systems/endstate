// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

const displayOffModuleID = "desktop.kde-display-off"

func displayOffRepo(t *testing.T) string {
	return allowlistRepo(t, "kde-nested-allowlist", "kde-display-off", displayOffModuleID, "KDE turns the display off when idle")
}

// displayOffFile is the user's powerdevilrc with the key in [AC][Display] and
// [Battery][Display] each in one state, between neighbours that no operation may
// touch: the same key name in the parent group, in a sibling group, and beside it.
func displayOffFile(state []string) string {
	entry := func(value string) string {
		if value == "absent" {
			return ""
		}
		return "TurnOffDisplayIdleTimeoutSec=" + value + "\n"
	}
	return "[AC]\nTurnOffDisplayIdleTimeoutSec=11\n[AC][Brightness]\nTurnOffDisplayIdleTimeoutSec=12\n" +
		"[AC][Display]\nDimDisplayWhenIdle=true\n" + entry(state[0]) +
		"[Battery]\nTurnOffDisplayIdleTimeoutSec=13\n[Battery][Display]\nDimDisplayWhenIdle=false\n" + entry(state[1])
}

// A nested group is its own value: the key beside it in the parent or in a sibling
// group is never read, written or removed, and [AC] and [Battery] are separate keys.
func TestDisplayOffWorkflowOverNestedKConfig(t *testing.T) {
	for _, test := range []struct {
		name                   string
		captured, prior, drift []string
	}{
		{"revert to absence", []string{"600", "300"}, []string{"absent", "absent"}, []string{"45", "9"}},
		{"revert to a prior integer, zero captured, absence captured", []string{"0", "absent"}, []string{"120", "60"}, []string{"absent", "15"}},
		{"prior and drift outside the range", []string{"7200", "1"}, []string{"9000", "absent"}, []string{"-3", "7"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			kconfigWorkflow{
				moduleID: displayOffModuleID, file: "powerdevilrc", reader: "PowerDevil",
				kinds: []string{"integer", "integer"}, dests: []string{"display-off-ac.json", "display-off-battery.json"},
				render: displayOffFile, captured: test.captured, prior: test.prior, drift: test.drift,
			}.run(t, displayOffRepo(t))
		})
	}
}

// KDE ignores a value under a locked group, so a lock on the target's own nested
// group refuses the whole set before any write. A lock on an ancestor does not.
func TestDisplayOffNestedGroupLockRefusesBeforeAnyWrite(t *testing.T) {
	root := displayOffRepo(t)
	source := kconfigtest.New(t)
	source.Write("powerdevilrc", displayOffFile([]string{"600", "300"}))
	useKDE(source)
	extracted := capturedBundle(t, root, displayOffModuleID)

	for _, test := range []struct {
		name, edit string
		refused    bool
	}{
		{"own group of the first key", "[AC][Display][$i]\n", true},
		{"own group of the second key", "[Battery][Display][$i]\n", true},
		{"parent group", "[AC][$i]\n", false},
		{"sibling group", "[AC][Brightness][$i]\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			desktop := kconfigtest.New(t)
			before := test.edit + displayOffFile([]string{"absent", "absent"})
			desktop.Write("powerdevilrc", before)
			useKDE(desktop)
			applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: displayOffModuleID, NoBootstrap: true})
			if err != nil {
				t.Fatalf("RunApply: %+v", err)
			}
			got := applied.(*ApplyResult)
			if !test.refused {
				if len(got.ConfigResolutions) != 1 || got.ConfigResolutions[0].Status != planner.StatusRestored || len(desktop.Execs) != 2 {
					t.Fatalf("an ancestor lock refused the apply: %+v runs=%d", got.ConfigResolutions, len(desktop.Execs))
				}
				return
			}
			// The detector reads the first key and a lock on the second key's group is found
			// when the set prepares. The same cause reports the same stable reason at both
			// stages: skipped, desktop_change_refused, and the refusal in the message.
			if len(got.ConfigResolutions) != 1 {
				t.Fatalf("apply reported %d resolutions, want 1: %+v", len(got.ConfigResolutions), got.ConfigResolutions)
			}
			resolution := got.ConfigResolutions[0]
			if resolution.Status != planner.StatusSkipped || resolution.Reason == nil || *resolution.Reason != planner.ReasonDesktopChangeRefused ||
				!strings.Contains(resolution.Message, "desktop_profile_unsupported") || strings.Contains(resolution.Message, "detection") {
				t.Fatalf("apply did not skip the set as a refused change with the refusal as its message: %+v", got.ConfigResolutions)
			}
			if len(desktop.Execs) != 0 || desktop.Content("powerdevilrc") != before {
				t.Fatalf("a locked group was written: runs=%d file=%q", len(desktop.Execs), desktop.Content("powerdevilrc"))
			}
		})
	}
}

// Nested groups and integers need kwriteconfig6. A Plasma 5 session is refused
// before any command runs, for apply, capture and verify alike.
func TestDisplayOffIsRefusedOnPlasma5(t *testing.T) {
	root := displayOffRepo(t)
	source := kconfigtest.New(t)
	source.Write("powerdevilrc", displayOffFile([]string{"600", "300"}))
	useKDE(source)
	extracted := capturedBundle(t, root, displayOffModuleID)

	desktop := kconfigtest.New(t)
	desktop.KWin["KDE_SESSION_VERSION"], desktop.Parent["KDE_SESSION_VERSION"] = "5", "5"
	before := displayOffFile([]string{"absent", "absent"})
	desktop.Write("powerdevilrc", before)
	useKDE(desktop)
	applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: displayOffModuleID, NoBootstrap: true})
	if err != nil {
		t.Fatalf("RunApply: %+v", err)
	}
	resolutions := applied.(*ApplyResult).ConfigResolutions
	if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Reason == nil || *resolutions[0].Reason != planner.ReasonDesktopChangeRefused ||
		!strings.Contains(resolutions[0].Message, "Plasma 5") || strings.Contains(resolutions[0].Message, "detection") {
		t.Fatalf("apply did not skip as a refused change and name the tier: %+v", resolutions)
	}
	if len(desktop.Execs) != 0 || len(desktop.Rejected) != 0 || desktop.Content("powerdevilrc") != before {
		t.Fatalf("a Plasma 5 session was written: runs=%d file=%q", len(desktop.Execs), desktop.Content("powerdevilrc"))
	}
	if _, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "plasma5.endstate"), Only: displayOffModuleID}); err == nil {
		t.Fatal("capture bundled a target that Plasma 5 cannot restore")
	}
}
