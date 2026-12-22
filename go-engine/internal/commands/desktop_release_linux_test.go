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
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf/dconftest"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

// useBothDesktops routes through the production router, over fake sessions.
func useBothDesktops(gnome *dconftest.Session, plasma *kconfigtest.Session) {
	desktopSettingsBackend = desktopBackends{gsettings: dconf.New(gnome.Host()), kconfig: kconfig.New(plasma.Host())}
}

// ordinaryCapture captures one package and whatever the desktop adds to it.
func ordinaryCapture(t *testing.T, root string) *CaptureResult {
	t.Helper()
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "ripgrep", Installable: "github:example/packages#ripgrep"}}}, nil
	}
	return linuxCapture(t, root, "")
}

func linuxCapture(t *testing.T, root, only string) *CaptureResult {
	t.Helper()
	raw, err := runCaptureLinux(CaptureFlags{Out: filepath.Join(root, "ordinary.jsonc"), Only: only}, &fakeRealizer{currentSet: nixSet("ripgrep")}, noopEmitter())
	if err != nil {
		t.Fatalf("capture: %+v", err)
	}
	return raw.(*CaptureResult)
}

// An unsupported release is a desktop that the module does not serve. Whatever else it
// lacks, an ordinary capture passes over it, and every command that names its settings
// skips them with the release, the supported ones and a next step.
func TestAnUnsupportedReleaseIsSkippedBeforeAnyOtherCheck(t *testing.T) {
	gnome, plasma := dconftest.New(t), kconfigtest.New(t)
	source := map[string]string{}
	for module, repo := range map[string]func(*testing.T) string{gnomeModuleID: gnomeRepo, kdeModuleID: kdeRepo} {
		root := repo(t)
		useBothDesktops(gnome, plasma)
		source[module] = capturedBundle(t, root, module)
	}
	for _, test := range []struct {
		name, module, cause, remedy string
		repo                        func(*testing.T) string
		change                      func(*dconftest.Session, *kconfigtest.Session)
	}{
		{"GNOME without its commands", gnomeModuleID, "This computer runs GNOME 46.10, and Endstate supports this setting on GNOME 51 or later.", "update Endstate", gnomeRepo,
			func(s *dconftest.Session, _ *kconfigtest.Session) {
				s.ShellVersion = "46.10"
				s.MissingCommand["dconf"], s.MissingCommand["gsettings"], s.NoService = true, true, true
			}},
		{"Plasma 5 with processes that cannot be read", kdeModuleID, "This computer runs KDE Plasma 5.27.11, and Endstate supports this setting on KDE Plasma 6.8 or later, before 7.", "update Endstate", kdeRepo,
			func(_ *dconftest.Session, s *kconfigtest.Session) {
				s.KWinSupport, s.ProcessErr = "KWin version: 5.27.11\n", os.ErrPermission
				s.MissingTool["kwriteconfig5"] = true
			}},
		{"Plasma with a locked file", kdeModuleID, "This computer runs KDE Plasma 6.7.5, ", "update Endstate", kdeRepo,
			func(_ *dconftest.Session, s *kconfigtest.Session) {
				s.KWinSupport = "KWin version: 6.7.5\n"
				s.WriteSystem("kwinrc", "[Windows][$i]\n")
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := test.repo(t)
			gnome, plasma := dconftest.New(t), kconfigtest.New(t)
			test.change(gnome, plasma)
			useBothDesktops(gnome, plasma)

			if config := ordinaryCapture(t, root).ConfigCapture; config != nil && config.Counts.Captured+len(config.Diagnostics) != 0 {
				t.Fatalf("ordinary capture: %+v", config)
			}
			config := linuxCapture(t, root, "ripgrep,"+test.module).ConfigCapture
			if config == nil || config.Counts.Captured != 0 || len(config.Diagnostics) != 1 {
				t.Fatalf("capture: %+v", config)
			}
			if diagnostic := config.Diagnostics[0]; diagnostic.Status != bundle.CaptureBundleStatusSkipped || diagnostic.Code != "unknown_generation" ||
				!strings.Contains(diagnostic.Detail, test.cause) || !strings.Contains(diagnostic.Detail, test.remedy) {
				t.Fatalf("capture diagnostic: %+v", diagnostic)
			}

			skipped := func(command string, resolutions []planner.ConfigResolution) {
				t.Helper()
				if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Reason == nil || *resolutions[0].Reason != planner.ReasonUnknownGeneration ||
					!strings.Contains(resolutions[0].Message, test.cause) || resolutions[0].Remediation == nil || !strings.Contains(*resolutions[0].Remediation, test.remedy) {
					t.Fatalf("%s: %+v", command, resolutions)
				}
			}
			preview, err := RunRestore(RestoreFlags{Manifest: source[test.module], EnableRestore: true, DryRun: true})
			if err != nil {
				t.Fatalf("preview: %+v", err)
			}
			skipped("preview", preview.(*RestoreData).ConfigResolutions)
			applied, err := RunApply(ApplyFlags{Manifest: source[test.module], EnableRestore: true, RestoreFilter: test.module, NoBootstrap: true})
			if err != nil {
				t.Fatalf("apply: %+v", err)
			}
			skipped("apply", applied.(*ApplyResult).ConfigResolutions)
			verified, err := RunVerify(VerifyFlags{Manifest: source[test.module]})
			if err != nil {
				t.Fatalf("verify: %+v", err)
			}
			if items := verified.(*VerifyResult).Results; len(items) != 1 || items[0].Status != "skipped" || items[0].Reason != "unknown_generation" ||
				!strings.Contains(items[0].Message, test.cause) || !strings.Contains(items[0].Message, test.remedy) {
				t.Fatalf("verify: %+v", items)
			}
			if gnome.Starts+gnome.Writes+len(gnome.Rejected)+len(plasma.Execs)+len(plasma.Rejected) != 0 {
				t.Fatal("an unsupported desktop was started, asked or written")
			}
		})
	}
}

// Other desktops own the bus names of GNOME Shell and KWin to offer a part of their
// interfaces. An ordinary capture there says nothing about GNOME or Plasma.
func TestAnOrdinaryCaptureIsSilentOnAnotherDesktop(t *testing.T) {
	for module, repo := range map[string]func(*testing.T) string{gnomeModuleID: gnomeRepo, kdeModuleID: kdeRepo} {
		t.Run(module, func(t *testing.T) {
			root := repo(t)
			gnome, plasma := dconftest.New(t), kconfigtest.New(t)
			gnome.ShellErr, plasma.KWinErr = sessionbus.ErrNotProvided, sessionbus.ErrNotProvided
			useBothDesktops(gnome, plasma)
			result := ordinaryCapture(t, root)
			if len(result.CaptureWarnings) != 0 || result.ConfigCapture != nil && len(result.ConfigCapture.Diagnostics) != 0 || gnome.Starts != 0 {
				t.Fatalf("reported a desktop that does not run: %+v %+v", result.CaptureWarnings, result.ConfigCapture)
			}
		})
	}
}

// A revert after the session ended undoes the setting, because the journal and the
// person's own settings store say all that it needs.
func TestRevertUndoesADesktopSettingAtRest(t *testing.T) {
	for module, repo := range map[string]func(*testing.T) string{gnomeModuleID: gnomeRepo, kdeModuleID: kdeRepo} {
		t.Run(module, func(t *testing.T) {
			root := repo(t)
			gnome, plasma := dconftest.New(t), kconfigtest.New(t)
			gnome.Values[gnomeClockKey] = "false"
			plasma.Write("kwinrc", kdeUserFile("false"))
			useBothDesktops(gnome, plasma)
			extracted := capturedBundle(t, root, module)

			gnome, plasma = dconftest.New(t), kconfigtest.New(t)
			plasma.Write("kwinrc", kdeUserFile("absent"))
			useBothDesktops(gnome, plasma)
			if _, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: module, NoBootstrap: true}); err != nil {
				t.Fatalf("RunApply: %+v", err)
			}
			gnome.ShellVersion, plasma.NoBus = "", true
			if data := revertData(t, RevertFlags{}); data.Outcome != "complete" || data.RevertCount != 1 {
				t.Fatalf("revert at rest: %+v", data)
			}
			if _, set := gnome.Values[gnomeClockKey]; set || plasma.Content("kwinrc") != kdeUserFile("absent") {
				t.Fatalf("revert left %v and %q", gnome.Values, plasma.Content("kwinrc"))
			}
		})
	}
}
