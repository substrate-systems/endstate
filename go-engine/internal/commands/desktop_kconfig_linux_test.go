// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const kdeModuleID = "desktop.kde-electric-border-maximize"

// kdeSystemFile is a system-wide kwinrc that sets the key, so the default is true.
const kdeSystemFile = "[Windows]\nElectricBorderMaximize=true\n"

// kdeRepo installs the reviewed KDE allowlist fixture into a fresh repository root.
func kdeRepo(t *testing.T) string {
	return allowlistRepo(t, "kde-allowlist", "kde-electric-border-maximize", kdeModuleID, "KDE maximizes a window dragged to the top edge")
}

func useKDE(session *kconfigtest.Session) {
	desktopSettingsBackend = kconfig.New(session.Host())
}

// kdeUserFile is the user's kwinrc with the key in one state ("absent", "false" or
// "true") between neighbours that no operation may touch: another key in the
// group, and the same key name in another group.
func kdeUserFile(state string) string {
	entry := ""
	if state != "absent" {
		entry = "ElectricBorderMaximize=" + state + "\n"
	}
	return "[Windows]\nBorderSnapZone=10\n" + entry + "[Other]\nElectricBorderMaximize=true\n"
}

// Capture, apply, verify, drift, reconcile and revert over the KConfig backend.
// It catches a system default captured as the user's value, a revert that pins
// instead of removing the entry, and any write that touches a neighbouring line.
func TestKdeBorderWorkflowOverKConfig(t *testing.T) {
	for _, test := range []struct {
		name     string
		system   bool   // a system-wide file sets the key to true on both machines
		captured string // what the source machine stores: "absent", "false" or "true"
		prior    string // the target machine before apply
		drift    string // another owner's later value
	}{
		{"inherited system default", true, "absent", "true", "true"},
		{"explicit false over a system default", true, "false", "absent", "true"},
		{"explicit true", false, "true", "false", "absent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := kdeRepo(t)
			machine := func(state string) *kconfigtest.Session {
				session := kconfigtest.New(t)
				session.Write("kwinrc", kdeUserFile(state))
				if test.system {
					session.WriteSystem("kwinrc", kdeSystemFile)
				}
				return session
			}

			source := machine(test.captured)
			useKDE(source)
			raw, err := RunCapture(CaptureFlags{Out: filepath.Join(root, "border.endstate"), Only: kdeModuleID})
			if err != nil {
				t.Fatalf("RunCapture: %+v", err)
			}
			result := raw.(*CaptureResult)
			if result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 1 || result.ConfigCapture.ConfigSets[0].Status != "captured" {
				t.Fatalf("capture: %+v", result.ConfigCapture)
			}
			if len(source.Execs) != 0 || source.Content("kwinrc") != kdeUserFile(test.captured) {
				t.Fatalf("capture changed the source machine: runs=%d file=%q", len(source.Execs), source.Content("kwinrc"))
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
			payload, readErr := os.ReadFile(filepath.Join(filepath.Dir(extracted), mf.ConfigCaptures[0].PayloadRoot, "electric-border-maximize.json"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			portable, decodeErr := desktopsettings.Decode(payload)
			if decodeErr != nil || portable.Present != (test.captured != "absent") {
				t.Fatalf("portable state %q: %v", payload, decodeErr)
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
			if len(target.Execs) != 0 || target.Content("kwinrc") != kdeUserFile(test.prior) {
				t.Fatalf("preview or restore without consent changed the machine: runs=%d file=%q", len(target.Execs), target.Content("kwinrc"))
			}

			apply := func() {
				t.Helper()
				raw, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: kdeModuleID, NoBootstrap: true})
				if err != nil {
					t.Fatalf("RunApply: %+v", err)
				}
				got := raw.(*ApplyResult)
				if len(got.ConfigResolutions) != 1 || got.ConfigResolutions[0].Status != planner.StatusRestored {
					t.Fatalf("apply: %+v", got.ConfigResolutions)
				}
				// The file is changed but KWin has not read it, and the result must say so.
				if len(got.RestoreItems) != 1 || len(got.RestoreItems[0].Warnings) != 1 || !strings.Contains(got.RestoreItems[0].Warnings[0], "KWin next reloads") {
					t.Fatalf("restore items: %+v", got.RestoreItems)
				}
				if got := target.Content("kwinrc"); got != kdeUserFile(test.captured) {
					t.Fatalf("apply left %q, want %q", got, kdeUserFile(test.captured))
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
				if got := target.Content("kwinrc"); got != kdeUserFile(want) {
					t.Fatalf("revert left %q, want %q", got, kdeUserFile(want))
				}
			}
			apply()
			verify("pass")
			revert(test.prior)
			apply()
			target.Write("kwinrc", kdeUserFile(test.drift))
			verify("fail")
			apply()
			verify("pass")
			revert(test.drift)
			if len(target.Execs) != 5 || len(source.Rejected)+len(target.Rejected) != 0 {
				t.Fatalf("tool runs=%d (want one per apply and revert), rejected=%q %q", len(target.Execs), source.Rejected, target.Rejected)
			}
			if test.system {
				if data, err := os.ReadFile(filepath.Join(target.SystemDir, "kwinrc")); err != nil || string(data) != kdeSystemFile {
					t.Fatalf("the system file changed: %q %v", data, err)
				}
			}
		})
	}
}

// A machine with no Plasma session must stop only the KDE lane: package capture
// still succeeds, the failure names its fix, and apply and verify never write.
func TestDesktopSessionUnavailableIsScopedKDE(t *testing.T) {
	root := kdeRepo(t)
	source := kconfigtest.New(t)
	source.Write("kwinrc", kdeUserFile("false"))
	useKDE(source)
	extracted := capturedBundle(t, root, kdeModuleID)

	t.Run("capture", func(t *testing.T) {
		oldDiscovery := discoverLinuxFn
		t.Cleanup(func() { discoverLinuxFn = oldDiscovery })
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := oldDiscovery(ctx, request, r)
			result.SchemaVersion = discovery.SchemaVersion
			result.Resolved = []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}
			return result, err
		}
		offline := kconfigtest.New(t)
		offline.NoBus = true
		useKDE(offline)
		raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "offline.jsonc")}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
		if err != nil {
			t.Fatalf("a missing Plasma session failed the whole capture: %+v", err)
		}
		result := raw.(*CaptureResult)
		if len(result.AppsIncluded) != 1 || result.ConfigCapture == nil || len(result.ConfigCapture.ConfigSets) != 0 {
			t.Fatalf("package capture was affected: %+v", result)
		}
		diagnostics := result.ConfigCapture.Diagnostics
		if len(diagnostics) != 1 || diagnostics[0].Status != bundle.CaptureBundleStatusFailed || diagnostics[0].Code != CapturePlanningDiscoveryFailed ||
			!strings.Contains(diagnostics[0].Detail, "desktop_runtime_unavailable") || !strings.Contains(diagnostics[0].Detail, "logged-in Plasma session") {
			t.Fatalf("desktop failure is not scoped, named and actionable: %+v", diagnostics)
		}
	})

	// Both refusals skip the lane; the output must also say which one it was.
	for _, test := range []struct {
		name   string
		change func(*kconfigtest.Session)
		cause  string
		other  string
	}{
		{"no session bus", func(s *kconfigtest.Session) { s.NoBus = true }, "desktop_runtime_unavailable", "desktop_value_unsupported"},
		{"stored value KDE would not read as a boolean", func(s *kconfigtest.Session) {
			s.Write("kwinrc", "[Windows]\nElectricBorderMaximize=\n")
		}, "desktop_value_unsupported", "desktop_runtime_unavailable"},
	} {
		t.Run("apply and verify with "+test.name, func(t *testing.T) {
			desktop := kconfigtest.New(t)
			test.change(desktop)
			useKDE(desktop)
			applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: kdeModuleID, NoBootstrap: true})
			if err != nil {
				t.Fatalf("RunApply: %+v", err)
			}
			resolutions := applied.(*ApplyResult).ConfigResolutions
			if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Remediation == nil {
				t.Fatalf("apply did not skip with remediation: %+v", resolutions)
			}
			if message := resolutions[0].Message; !strings.Contains(message, test.cause) || strings.Contains(message, test.other) {
				t.Fatalf("apply message does not name the cause %s: %q", test.cause, message)
			}
			verified, err := RunVerify(VerifyFlags{Manifest: extracted})
			if err != nil {
				t.Fatalf("RunVerify: %+v", err)
			}
			items := verified.(*VerifyResult).Results
			if len(items) != 1 || items[0].Status != "skipped" || items[0].Reason != "target_detection_failed" {
				t.Fatalf("verify did not skip: %+v", items)
			}
			if !strings.Contains(items[0].Message, test.cause) || strings.Contains(items[0].Message, test.other) {
				t.Fatalf("verify message does not name the cause %s: %q", test.cause, items[0].Message)
			}
			if len(desktop.Execs) != 0 {
				t.Fatalf("wrote %d times without a usable session", len(desktop.Execs))
			}
		})
	}
}

// The execution-time check sees concrete targets after variable expansion. A file
// restore over kwinrc, or over the directory above it, must collide with the KDE
// value that lives there; one over another file in that directory must not.
func TestConcreteRestoreClaimsConflictKdeValueWithItsFile(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Setenv("XDG_CONFIG_HOME", "/home/me/.config")
	border := kconfigTestDesktopTarget()
	desktop := concreteConfigRestoreClaim(configrestore.Action{Kind: configrestore.ActionDesktopValue, DesktopTarget: &border})
	for _, test := range []struct {
		file     string
		conflict bool
	}{
		{"/home/me/.config/kwinrc", true},
		{"/home/me/.config", true},
		{"/home/me/.config/kdeglobals", false},
		{"/home/me/.config/dconf/user", false},
	} {
		if got := concreteConfigRestoreClaimsOverlap(desktop, "file\x00"+test.file); got != test.conflict {
			t.Fatalf("%s: conflict=%v, want %v", test.file, got, test.conflict)
		}
	}
}

func kconfigTestDesktopTarget() desktopsettings.Target {
	return desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}
}
