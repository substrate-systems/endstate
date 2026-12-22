// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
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

const lockGraceModuleID = "desktop.kde-lock-grace"

func lockGraceRepo(t *testing.T) string {
	return allowlistRepo(t, "kde-integer-allowlist", "kde-lock-grace", lockGraceModuleID)
}

// lockGraceFile is the user's kscreenlockerrc with the key in one state ("absent"
// or the stored text) between neighbours that no operation may touch: another key
// in the group, and the same key name in another group.
func lockGraceFile(state string) string {
	entry := ""
	if state != "absent" {
		entry = "LockGrace=" + state + "\n"
	}
	return "[Daemon]\nAutolock=true\n" + entry + "[Other]\nLockGrace=9\n"
}

// Capture, apply, verify, drift, reconcile and revert for an integer. It catches
// a zero dropped as "no value", a revert that pins instead of removing the entry,
// a stored number outside the reviewed range that revert fails to restore, and any
// write that touches a neighbouring line.
func TestLockGraceWorkflowOverKConfig(t *testing.T) {
	for _, test := range []struct {
		name     string
		captured string // what the source machine stores: "absent" or a number
		prior    string // the target machine before apply
		drift    string // another owner's later value
	}{
		{"revert to absence", "300", "absent", "60"},
		{"revert to a prior integer, and zero captured", "0", "15", "absent"},
		{"prior and drift outside the range", "3600", "7200", "-3"},
		{"absence captured over a stored integer", "absent", "30", "45"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := lockGraceRepo(t)
			machine := func(state string) *kconfigtest.Session {
				session := kconfigtest.New(t)
				session.Write("kscreenlockerrc", lockGraceFile(state))
				return session
			}

			source := machine(test.captured)
			useKDE(source)
			raw, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "lock-grace.endstate"), Only: lockGraceModuleID})
			if err != nil {
				t.Fatalf("RunCapture: %+v", err)
			}
			result := raw.(*CaptureResult)
			if result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 1 || result.ConfigCapture.ConfigSets[0].Status != "captured" {
				t.Fatalf("capture: %+v", result.ConfigCapture)
			}
			if len(source.Execs) != 0 || source.Content("kscreenlockerrc") != lockGraceFile(test.captured) {
				t.Fatalf("capture changed the source machine: runs=%d file=%q", len(source.Execs), source.Content("kscreenlockerrc"))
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
			payload, readErr := os.ReadFile(filepath.Join(filepath.Dir(extracted), mf.ConfigCaptures[0].PayloadRoot, "lock-grace.json"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			want := `{"type":"integer","present":false}` + "\n"
			if test.captured != "absent" {
				want = fmt.Sprintf(`{"type":"integer","present":true,"value":%s}`, test.captured) + "\n"
			}
			if string(payload) != want {
				t.Fatalf("payload %q, want %q", payload, want)
			}
			if portable, err := desktopsettings.Decode(payload); err != nil || portable.Present != (test.captured != "absent") {
				t.Fatalf("portable state %q: %v", payload, err)
			}

			target := machine(test.prior)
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
			if len(target.Execs) != 0 || target.Content("kscreenlockerrc") != lockGraceFile(test.prior) {
				t.Fatalf("preview or restore without consent changed the machine: runs=%d file=%q", len(target.Execs), target.Content("kscreenlockerrc"))
			}

			apply := func() {
				t.Helper()
				raw, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: lockGraceModuleID, NoBootstrap: true})
				if err != nil {
					t.Fatalf("RunApply: %+v", err)
				}
				got := raw.(*ApplyResult)
				if len(got.ConfigResolutions) != 1 || got.ConfigResolutions[0].Status != planner.StatusRestored {
					t.Fatalf("apply: %+v", got.ConfigResolutions)
				}
				// The file is changed but its reader has not read it, and the result must name that reader.
				if len(got.RestoreItems) != 1 || len(got.RestoreItems[0].Warnings) == 0 || !strings.Contains(got.RestoreItems[0].Warnings[0], "KWin next reloads") {
					t.Fatalf("restore items: %+v", got.RestoreItems)
				}
				wantRemovalWarning(t, got.RestoreItems, test.captured == "absent")
				if got := target.Content("kscreenlockerrc"); got != lockGraceFile(test.captured) {
					t.Fatalf("apply left %q, want %q", got, lockGraceFile(test.captured))
				}
			}
			verify := func(want string) {
				t.Helper()
				raw, err := RunVerify(VerifyFlags{Manifest: extracted})
				if err != nil {
					t.Fatalf("RunVerify: %+v", err)
				}
				if items := raw.(*VerifyResult).Results; len(items) != 1 || items[0].Type != "config" || items[0].Status != want {
					t.Fatalf("verify want %s: %+v", want, items)
				}
			}
			revert := func(want string) {
				t.Helper()
				if _, err := RunRevert(RevertFlags{}); err != nil {
					t.Fatalf("RunRevert: %+v", err)
				}
				if got := target.Content("kscreenlockerrc"); got != lockGraceFile(want) {
					t.Fatalf("revert left %q, want %q", got, lockGraceFile(want))
				}
			}
			apply()
			verify("pass")
			revert(test.prior)
			apply()
			target.Write("kscreenlockerrc", lockGraceFile(test.drift))
			verify("fail")
			apply()
			verify("pass")
			revert(test.drift)
			if len(target.Execs) != 5 || len(source.Rejected)+len(target.Rejected) != 0 {
				t.Fatalf("tool runs=%d (want one per apply and revert), rejected=%q %q", len(target.Execs), source.Rejected, target.Rejected)
			}
		})
	}
}

// A stored number that KDE would read differently from the engine is never
// guessed at: no apply, no write, and no bundle that captures it.
func TestLockGraceStoredValueOutsideTheGrammarIsUnsupported(t *testing.T) {
	root := lockGraceRepo(t)
	source := kconfigtest.New(t)
	source.Write("kscreenlockerrc", lockGraceFile("300"))
	useKDE(source)
	extracted := capturedBundle(t, root, lockGraceModuleID)

	for _, stored := range []string{"1.5", "0300", "+5", "3e2", "99999999999", ""} {
		t.Run(fmt.Sprintf("stored %q", stored), func(t *testing.T) {
			desktop := kconfigtest.New(t)
			desktop.Write("kscreenlockerrc", lockGraceFile(stored))
			useKDE(desktop)
			applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: lockGraceModuleID, NoBootstrap: true})
			if err != nil {
				t.Fatalf("RunApply: %+v", err)
			}
			resolutions := applied.(*ApplyResult).ConfigResolutions
			if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Remediation == nil || !strings.Contains(resolutions[0].Message, "desktop_value_unsupported") {
				t.Fatalf("apply did not skip as unsupported: %+v", resolutions)
			}
			if len(desktop.Execs) != 0 || desktop.Content("kscreenlockerrc") != lockGraceFile(stored) {
				t.Fatalf("a value KDE reads differently was written over: runs=%d file=%q", len(desktop.Execs), desktop.Content("kscreenlockerrc"))
			}
			out := filepath.Join(root, "refused.endstate")
			if _, err := RunCapture(CaptureFlags{Out: out, Only: lockGraceModuleID}); err == nil {
				t.Fatal("capture bundled a value KDE reads differently")
			}
			if _, statErr := os.Stat(out); statErr == nil {
				t.Fatal("capture left a bundle behind")
			}
		})
	}
}

// The source machine holds a number the reviewed range refuses. Capture would put
// a payload into the bundle that no restore accepts, so the set is reported with
// its key and range, and the package capture around it stays whole.
func TestLockGraceCaptureRefusesAValueOutsideTheRange(t *testing.T) {
	for _, stored := range []string{"7200", "-1"} {
		t.Run(stored, func(t *testing.T) {
			root := lockGraceRepo(t)
			source := kconfigtest.New(t)
			source.Write("kscreenlockerrc", lockGraceFile(stored))
			useKDE(source)
			oldDiscovery := discoverLinuxFn
			discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
				result, err := oldDiscovery(ctx, request, r)
				result.SchemaVersion = discovery.SchemaVersion
				result.Resolved = []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}
				return result, err
			}
			raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "range.jsonc")}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
			if err != nil {
				t.Fatalf("an out-of-range value failed the whole capture: %+v", err)
			}
			result := raw.(*CaptureResult)
			if len(result.AppsIncluded) != 1 || len(result.ConfigsIncluded) != 0 || len(result.ConfigsCaptureErrors) != 1 {
				t.Fatalf("package capture was affected or the value was bundled: %+v", result)
			}
			if detail := result.ConfigsCaptureErrors[0]; !strings.Contains(detail, "LockGrace") || !strings.Contains(detail, "outside its declared range 0 to 3600") {
				t.Fatalf("capture did not name the key and the range: %q", detail)
			}
		})
	}
}
