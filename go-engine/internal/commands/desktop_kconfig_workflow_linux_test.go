// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// kconfigWorkflow is one module whose every key changes at each step: states hold
// one entry per key, "absent" or the stored text. The expected tool runs follow, one
// per key for each of the five writes (apply, revert, apply, apply after drift, revert).
type kconfigWorkflow struct {
	moduleID, file, reader string
	// kinds and dests name each key's payload type and payload file in the bundle.
	kinds, dests []string
	// render is the user's file with each key in one state, between neighbours
	// that no operation may touch.
	render                 func(state []string) string
	captured, prior, drift []string
}

// payload is the portable state of one key in the bundle.
func payload(kind, state string) string {
	if state == "absent" {
		return fmt.Sprintf(`{"type":%q,"present":false}`, kind) + "\n"
	}
	if kind == "string" {
		text, _ := json.Marshal(state)
		return `{"type":"string","present":true,"value":` + string(text) + "}\n"
	}
	return fmt.Sprintf(`{"type":%q,"present":true,"value":%s}`, kind, state) + "\n"
}

// run captures, previews, applies, verifies, drifts, reconciles and reverts. It
// catches a zero or an absence dropped as "no value", a revert that pins instead
// of removing an entry, a stored value outside the reviewed range that revert
// fails to restore, and any write that touches a neighbouring line.
func (w kconfigWorkflow) run(t *testing.T, root string) {
	t.Helper()
	machine := func(state []string) *kconfigtest.Session {
		session := kconfigtest.New(t)
		session.Write(w.file, w.render(state))
		return session
	}
	source := machine(w.captured)
	useKDE(source)
	raw, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "workflow.endstate"), Only: w.moduleID})
	if err != nil {
		t.Fatalf("RunCapture: %+v", err)
	}
	result := raw.(*CaptureResult)
	if result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 1 || result.ConfigCapture.ConfigSets[0].Status != "captured" {
		t.Fatalf("capture: %+v", result.ConfigCapture)
	}
	if len(source.Execs) != 0 || source.Content(w.file) != w.render(w.captured) {
		t.Fatalf("capture changed the source machine: runs=%d file=%q", len(source.Execs), source.Content(w.file))
	}
	extracted, extractErr := bundle.ExtractBundle(result.OutputPath)
	if extractErr != nil {
		t.Fatal(extractErr)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(extracted)) })
	mf, loadErr := manifest.LoadManifest(extracted)
	if loadErr != nil || len(mf.Apps) != 0 || len(mf.ConfigCaptures) != 1 {
		t.Fatalf("manifest: %v %+v", loadErr, mf)
	}
	for index, dest := range w.dests {
		got, readErr := os.ReadFile(filepath.Join(filepath.Dir(extracted), mf.ConfigCaptures[0].PayloadRoot, dest))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if want := payload(w.kinds[index], w.captured[index]); string(got) != want {
			t.Fatalf("%s payload %q, want %q", dest, got, want)
		}
		if portable, err := desktopsettings.Decode(got); err != nil || portable.Present != (w.captured[index] != "absent") {
			t.Fatalf("portable state %q: %v", got, err)
		}
	}

	target := machine(w.prior)
	useKDE(target)
	preview, previewErr := RunRestore(RestoreFlags{Manifest: extracted, EnableRestore: true, DryRun: true})
	if previewErr != nil {
		t.Fatalf("RunRestore preview: %+v", previewErr)
	}
	if resolutions := preview.(*RestoreData).ConfigResolutions; len(resolutions) != 1 || resolutions[0].Status != planner.StatusPlanned {
		t.Fatalf("preview: %+v", resolutions)
	}
	if _, err := RunRestore(RestoreFlags{Manifest: extracted}); err != nil {
		t.Fatalf("RunRestore without consent: %+v", err)
	}
	if len(target.Execs) != 0 || target.Content(w.file) != w.render(w.prior) {
		t.Fatalf("preview or restore without consent changed the machine: runs=%d file=%q", len(target.Execs), target.Content(w.file))
	}

	apply := func() {
		t.Helper()
		raw, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: w.moduleID, NoBootstrap: true})
		if err != nil {
			t.Fatalf("RunApply: %+v", err)
		}
		got := raw.(*ApplyResult)
		if len(got.ConfigResolutions) != 1 || got.ConfigResolutions[0].Status != planner.StatusRestored {
			t.Fatalf("apply: %+v", got.ConfigResolutions)
		}
		// The file is changed but its reader has not read it, and each result must name that reader.
		if len(got.RestoreItems) != len(w.dests) {
			t.Fatalf("restore items: %+v", got.RestoreItems)
		}
		for _, item := range got.RestoreItems {
			if len(item.Warnings) == 0 || !strings.Contains(item.Warnings[0], w.reader+" next reloads") {
				t.Fatalf("restore item: %+v", item)
			}
		}
		if got := target.Content(w.file); got != w.render(w.captured) {
			t.Fatalf("apply left %q, want %q", got, w.render(w.captured))
		}
	}
	verify := func(want string) {
		t.Helper()
		raw, err := RunVerify(VerifyFlags{Manifest: extracted})
		if err != nil {
			t.Fatalf("RunVerify: %+v", err)
		}
		// One result covers the whole config set, however many keys it holds.
		if items := raw.(*VerifyResult).Results; len(items) != 1 || items[0].Type != "config" || items[0].Status != want {
			t.Fatalf("verify want %s: %+v", want, items)
		}
	}
	revert := func(want []string) {
		t.Helper()
		if _, err := RunRevert(RevertFlags{}); err != nil {
			t.Fatalf("RunRevert: %+v", err)
		}
		if got := target.Content(w.file); got != w.render(want) {
			t.Fatalf("revert left %q, want %q", got, w.render(want))
		}
	}
	apply()
	verify("pass")
	revert(w.prior)
	apply()
	target.Write(w.file, w.render(w.drift))
	verify("fail")
	apply()
	verify("pass")
	revert(w.drift)
	if want := 5 * len(w.dests); len(target.Execs) != want || len(source.Rejected)+len(target.Rejected) != 0 {
		t.Fatalf("tool runs=%d (want %d, one per key for each apply and revert), rejected=%q %q", len(target.Execs), want, source.Rejected, target.Rejected)
	}
}

// captureErrorsBesideAPackage runs a capture whose package half succeeds, so that
// a refused desktop value is reported on its own and the package capture stays whole.
func captureErrorsBesideAPackage(t *testing.T, root string) []string {
	t.Helper()
	oldDiscovery := discoverLinuxFn
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
		result, err := oldDiscovery(ctx, request, r)
		result.SchemaVersion = discovery.SchemaVersion
		result.Resolved = []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}
		return result, err
	}
	raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "beside.jsonc")}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
	if err != nil {
		t.Fatalf("a refused value failed the whole capture: %+v", err)
	}
	result := raw.(*CaptureResult)
	if len(result.AppsIncluded) != 1 || len(result.ConfigsIncluded) != 0 {
		t.Fatalf("package capture was affected or the value was bundled: %+v", result)
	}
	return result.ConfigsCaptureErrors
}
