// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// planSummary returns the counts of the plan-phase summary event in a stream.
func planSummary(t *testing.T, buf *bytes.Buffer) (total, success, skipped, failed float64) {
	t.Helper()
	for _, event := range parseEvents(buf) {
		if event["event"] == "summary" && event["phase"] == "plan" {
			return event["total"].(float64), event["success"].(float64), event["skipped"].(float64), event["failed"].(float64)
		}
	}
	t.Fatal("the event stream has no plan summary")
	return 0, 0, 0, 0
}

// An item that the plan says will be installed has not failed. The plan summary
// that a client reads during an apply agrees with the final data: nothing failed
// in either, and the counts still add up to the total.
func TestApplyPlanSummaryDoesNotCountAPlannedInstallAsFailed(t *testing.T) {
	check := func(t *testing.T, buf *bytes.Buffer, final ApplySummary) {
		t.Helper()
		total, success, skipped, failed := planSummary(t, buf)
		if failed != float64(final.Failed) {
			t.Errorf("plan summary failed = %v, but the final data reports failed = %d", failed, final.Failed)
		}
		if total != success+skipped+failed {
			t.Errorf("plan summary total %v is not success %v + skipped %v + failed %v", total, success, skipped, failed)
		}
	}

	t.Run("package drivers", func(t *testing.T) {
		var buf bytes.Buffer
		original := newApplyEmitterFn
		newApplyEmitterFn = func(runID string, enabled bool) *events.Emitter {
			return events.NewEmitterWithWriter(runID, enabled, &buf)
		}
		t.Cleanup(func() { newApplyEmitterFn = original })
		// Git.Git is missing and the plan will install it; the editor is present.
		md := &mockDriver{installed: map[string]bool{"Microsoft.VisualStudioCode": true}}
		withMockDriver(md, func() {
			raw, env := RunApply(ApplyFlags{Manifest: fixtureManifest("two-apps.jsonc"), Events: "jsonl"})
			if env != nil {
				t.Fatalf("apply: %+v", env)
			}
			check(t, &buf, raw.(*ApplyResult).Summary)
		})
	})

	t.Run("native realizer", func(t *testing.T) {
		app := nixApp("ripgrep", "nixpkgs#ripgrep")
		fr := &fakeRealizer{
			planDiff:      realizer.Diff{ToAdd: []realizer.Installable{{ID: app.ID, Ref: hostRef(app)}}},
			realizeResult: realizer.Result{Advanced: true, ToGeneration: 2, After: nixSet("ripgrep")},
		}
		emitter, buf := captureEmitter("plan-summary")
		raw, env := runApplyRealizer(ApplyFlags{Manifest: "nix-test"}, nixManifest(app), fr, emitter, "plan-summary", nil, nil, nil, nil, nil)
		if env != nil {
			t.Fatalf("apply: %+v", env)
		}
		check(t, buf, raw.(*ApplyResult).Summary)
	})
}
