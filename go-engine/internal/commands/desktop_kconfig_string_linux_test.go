// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

const terminalModuleID = "desktop.kde-terminal"

func terminalRepo(t *testing.T) string {
	return allowlistRepo(t, "kde-string-allowlist", "kde-terminal", terminalModuleID, "KDE opens the preferred terminal")
}

// terminalFile is the user's kdeglobals with the two keys each in one state
// ("absent" or the stored text), between neighbours that no operation may touch:
// another key in the group, and the same key name in another group.
func terminalFile(state []string) string {
	entry := func(key, value string) string {
		if value == "absent" {
			return ""
		}
		return key + "=" + value + "\n"
	}
	return "[General]\nBrowserApplication=firefox.desktop\n" + entry("TerminalApplication", state[0]) + entry("TerminalService", state[1]) +
		"[KDE]\nTerminalApplication=other\n"
}

// A string follows the integer workflow, and a prior outside the reviewed format
// (a path, a space) still reverts exactly because only the stored grammar binds it.
func TestTerminalWorkflowOverKdeglobals(t *testing.T) {
	for _, test := range []struct {
		name                   string
		captured, prior, drift []string
	}{
		{"revert to absence", []string{"konsole", "org.kde.konsole.desktop"}, []string{"absent", "absent"}, []string{"xterm", "xterm.desktop"}},
		{"revert to a prior string, absence captured", []string{"konsole", "absent"}, []string{"foot", "alacritty.desktop"}, []string{"kitty", "xterm.desktop"}},
		{"prior and drift outside the format", []string{"konsole", "org.kde.konsole.desktop"}, []string{"/opt/my term/bin", "My Term"}, []string{"a;b", "c d"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			kconfigWorkflow{
				moduleID: terminalModuleID, file: "kdeglobals", reader: "KWin",
				kinds: []string{"string", "string"}, dests: []string{"terminal-application.json", "terminal-service.json"},
				render: terminalFile, captured: test.captured, prior: test.prior, drift: test.drift,
			}.run(t, terminalRepo(t))
		})
	}
}

// Deleting a key that a lower file defines would leave a deletion marker that the
// engine cannot read back, so no change whose prior or desired state is absence
// is made while a lower layer defines the key. The refusal comes before any write
// and in a preview, and names the lower file without disclosing the home directory.
func TestTerminalRefusedWhileALowerLayerDefinesTheKey(t *testing.T) {
	root := terminalRepo(t)
	source := kconfigtest.New(t)
	source.Write("kdeglobals", terminalFile([]string{"konsole", "org.kde.konsole.desktop"}))
	useKDE(source)
	extracted := capturedBundle(t, root, terminalModuleID)

	// The refusal is the set's own outcome: a skipped set whose reason says the
	// change was refused and whose message names the file to act on. It is neither a
	// failed backup nor a failed detection, and nothing was written.
	refused := func(t *testing.T, desktop *kconfigtest.Session, before, lowerFile string) {
		t.Helper()
		for _, preview := range []bool{true, false} {
			var resolutions []planner.ConfigResolution
			var items []restore.RestoreResult
			if preview {
				raw, err := RunRestore(RestoreFlags{Manifest: extracted, EnableRestore: true, DryRun: true})
				if err != nil {
					t.Fatalf("RunRestore preview: %+v", err)
				}
				data := raw.(*RestoreData)
				resolutions, items = data.ConfigResolutions, data.RestoreItems
			} else {
				raw, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: terminalModuleID, NoBootstrap: true})
				if err != nil {
					t.Fatalf("RunApply: %+v", err)
				}
				data := raw.(*ApplyResult)
				resolutions, items = data.ConfigResolutions, data.RestoreItems
			}
			if len(resolutions) != 1 {
				t.Fatalf("preview=%v: want one resolution, got %+v", preview, resolutions)
			}
			resolution := resolutions[0]
			if resolution.Status != planner.StatusSkipped || resolution.Reason == nil || *resolution.Reason != planner.ReasonDesktopChangeRefused {
				t.Fatalf("preview=%v: the refusal reports status %q reason %v, want skipped and desktop_change_refused", preview, resolution.Status, resolution.Reason)
			}
			// The message says the change was refused, never that detection or a backup
			// failed, and names the key and the lower file that defines it. The home
			// directory shows as "~", and a system path shows as it is.
			if !strings.Contains(resolution.Message, "did not change this desktop setting") || !strings.Contains(resolution.Message, "desktop_profile_unsupported") ||
				!strings.Contains(resolution.Message, "TerminalApplication") || !strings.Contains(resolution.Message, lowerFile) ||
				strings.Contains(resolution.Message, "detection") || strings.Contains(resolution.Message, "compatibility") || strings.Contains(resolution.Message, "backups") ||
				strings.Contains(resolution.Message, desktop.Home) {
				t.Fatalf("preview=%v: the resolution message is false or does not name the file to act on: %s", preview, resolution.Message)
			}
			if resolution.Remediation == nil || strings.Contains(*resolution.Remediation, "detection") || strings.Contains(*resolution.Remediation, "backup") {
				t.Fatalf("preview=%v: the remediation does not fit a refused change: %v", preview, resolution.Remediation)
			}
			// Each item says why it was not restored and never claims to be up to date,
			// which is what any skipped set otherwise reports.
			if len(items) == 0 {
				t.Fatalf("preview=%v: a refused set reports no restore item", preview)
			}
			for _, item := range items {
				if item.Status != "failed" || !strings.Contains(item.Error, "desktop_profile_unsupported") || !strings.Contains(item.Error, lowerFile) || strings.Contains(item.Error, "backup_failed") || strings.Contains(item.Error, desktop.Home) {
					t.Fatalf("preview=%v: the item does not report the refusal as its own error: %+v", preview, item)
				}
			}
			if len(desktop.Execs) != 0 || desktop.Content("kdeglobals") != before {
				t.Fatalf("preview=%v: a refused change wrote: runs=%d file=%q", preview, len(desktop.Execs), desktop.Content("kdeglobals"))
			}
		}
	}

	t.Run("lower layer defines the key and the user copy holds no entry", func(t *testing.T) {
		lower := "[General]\nTerminalApplication=xterm\n"
		before := terminalFile([]string{"absent", "absent"})
		for _, layer := range []string{"kdeglobals", "system.kdeglobals"} {
			desktop := kconfigtest.New(t)
			desktop.WriteSystem(layer, lower)
			desktop.Write("kdeglobals", before)
			useKDE(desktop)
			refused(t, desktop, before, filepath.Join(desktop.SystemDir, layer))
		}
		// A lower layer inside the home directory is named relative to it.
		desktop := kconfigtest.New(t)
		desktop.Write("system.kdeglobals", lower)
		desktop.Write("kdeglobals", before)
		useKDE(desktop)
		refused(t, desktop, before, "~/.config/system.kdeglobals")
	})

	t.Run("lower layer defines the key and the user copy holds an entry", func(t *testing.T) {
		desktop := kconfigtest.New(t)
		desktop.WriteSystem("kdeglobals", "[General]\nTerminalApplication=xterm\n")
		before := terminalFile([]string{"xterm", "absent"})
		desktop.Write("kdeglobals", before)
		useKDE(desktop)
		if _, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: terminalModuleID, NoBootstrap: true}); err != nil {
			t.Fatalf("RunApply: %+v", err)
		}
		if got, want := desktop.Content("kdeglobals"), terminalFile([]string{"konsole", "org.kde.konsole.desktop"}); got != want {
			t.Fatalf("apply left %q, want %q", got, want)
		}
		// The second key has no lower definition, so its absence is safe to restore.
		if _, err := RunRevert(RevertFlags{}); err != nil {
			t.Fatalf("RunRevert: %+v", err)
		}
		if got := desktop.Content("kdeglobals"); got != before {
			t.Fatalf("revert left %q, want %q", got, before)
		}
	})

	t.Run("a lower layer that appears after apply stops the revert to absence", func(t *testing.T) {
		desktop := kconfigtest.New(t)
		// Only the first key changes, so a refused revert has no other key to leave half done.
		start := terminalFile([]string{"absent", "org.kde.konsole.desktop"})
		desktop.Write("kdeglobals", start)
		useKDE(desktop)
		if _, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: terminalModuleID, NoBootstrap: true}); err != nil {
			t.Fatalf("RunApply: %+v", err)
		}
		applied := desktop.Content("kdeglobals")
		runs := len(desktop.Execs)
		lower := filepath.Join(desktop.SystemDir, "kdeglobals")
		if err := os.WriteFile(lower, []byte("[General]\nTerminalApplication=xterm\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := RunRevert(RevertFlags{})
		if err == nil || err.Code != envelope.ErrRestoreFailed || !strings.Contains(fmt.Sprint(err.Detail), "kdeglobals") {
			t.Fatalf("revert over a new lower layer: %+v", err)
		}
		if desktop.Content("kdeglobals") != applied || len(desktop.Execs) != runs {
			t.Fatalf("a refused revert wrote: runs=%d file=%q", len(desktop.Execs)-runs, desktop.Content("kdeglobals"))
		}
		if err := os.Remove(lower); err != nil {
			t.Fatal(err)
		}
		if _, err := RunRevert(RevertFlags{}); err != nil {
			t.Fatalf("RunRevert once the lower layer is gone: %+v", err)
		}
		if got := desktop.Content("kdeglobals"); got != start {
			t.Fatalf("revert left %q, want %q", got, start)
		}
	})
}

// Stored state the engine cannot restore exactly is never guessed at: no apply, no
// write, no bundle. A deletion marker or a locale variant in the user's kdeglobals is
// such state, and so is text outside the stored grammar.
func TestTerminalStoredValueOutsideTheGrammarIsUnsupported(t *testing.T) {
	root := terminalRepo(t)
	source := kconfigtest.New(t)
	source.Write("kdeglobals", terminalFile([]string{"konsole", "org.kde.konsole.desktop"}))
	useKDE(source)
	extracted := capturedBundle(t, root, terminalModuleID)

	for name, stored := range map[string]string{
		"deletion marker": "TerminalApplication[$d]\n",
		"locale variant":  "TerminalApplication[de]=konsole\n",
		"empty":           "TerminalApplication=\n",
		"escape":          "TerminalApplication=a\\sb\n",
		"non-ASCII":       "TerminalApplication=caf\u00e9\n",
		"too long":        "TerminalApplication=" + strings.Repeat("a", 256) + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			desktop := kconfigtest.New(t)
			before := "[General]\n" + stored
			desktop.Write("kdeglobals", before)
			useKDE(desktop)
			applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: terminalModuleID, NoBootstrap: true})
			if err != nil {
				t.Fatalf("RunApply: %+v", err)
			}
			resolutions := applied.(*ApplyResult).ConfigResolutions
			if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Reason == nil || *resolutions[0].Reason != planner.ReasonDesktopChangeRefused ||
				!strings.Contains(resolutions[0].Message, "desktop_value_unsupported") {
				t.Fatalf("apply did not skip as a refused change that names the unsupported value: %+v", resolutions)
			}
			if len(desktop.Execs) != 0 || desktop.Content("kdeglobals") != before {
				t.Fatalf("unsupported state was written over: runs=%d file=%q", len(desktop.Execs), desktop.Content("kdeglobals"))
			}
			out := filepath.Join(root, "refused.endstate")
			if _, err := RunCapture(CaptureFlags{Out: out, Only: terminalModuleID}); err == nil {
				t.Fatal("capture bundled state that cannot be restored exactly")
			}
			if _, statErr := os.Stat(out); statErr == nil {
				t.Fatal("capture left a bundle behind")
			}
		})
	}
}

// Every kdeglobals target needs Plasma 6, so a Plasma 5 session refuses the set before
// any command runs. It is the same refused change that a Plasma 6 lock is: the
// session was read and the engine will not change it, not a detection failure.
func TestTerminalIsRefusedOnPlasma5(t *testing.T) {
	root := terminalRepo(t)
	source := kconfigtest.New(t)
	source.Write("kdeglobals", terminalFile([]string{"konsole", "org.kde.konsole.desktop"}))
	useKDE(source)
	extracted := capturedBundle(t, root, terminalModuleID)

	desktop := kconfigtest.New(t)
	desktop.KWin["KDE_SESSION_VERSION"], desktop.Parent["KDE_SESSION_VERSION"] = "5", "5"
	before := terminalFile([]string{"absent", "absent"})
	desktop.Write("kdeglobals", before)
	useKDE(desktop)
	applied, err := RunApply(ApplyFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: terminalModuleID, NoBootstrap: true})
	if err != nil {
		t.Fatalf("RunApply: %+v", err)
	}
	resolutions := applied.(*ApplyResult).ConfigResolutions
	if len(resolutions) != 1 || resolutions[0].Status != planner.StatusSkipped || resolutions[0].Reason == nil || *resolutions[0].Reason != planner.ReasonDesktopChangeRefused ||
		!strings.Contains(resolutions[0].Message, "Plasma 5") || strings.Contains(resolutions[0].Message, "detection") {
		t.Fatalf("apply did not skip as a refused change and name the tier: %+v", resolutions)
	}
	if len(desktop.Execs) != 0 || desktop.Content("kdeglobals") != before {
		t.Fatalf("a Plasma 5 session was written: runs=%d file=%q", len(desktop.Execs), desktop.Content("kdeglobals"))
	}
}

// The format binds desired values: a stored path or a name that is no desktop file
// reads back exactly but is not bundled, and the capture names the key and format.
func TestTerminalCaptureRefusesAValueOutsideItsFormat(t *testing.T) {
	for name, test := range map[string]struct {
		state       []string
		key, format string
	}{
		"a path":                  {[]string{"/usr/bin/foot", "foot.desktop"}, "TerminalApplication", "program-name"},
		"a leading dash":          {[]string{"-e", "foot.desktop"}, "TerminalApplication", "program-name"},
		"a name with a space":     {[]string{"my term", "foot.desktop"}, "TerminalApplication", "program-name"},
		"a desktop id without it": {[]string{"foot", "foot"}, "TerminalService", "desktop-file-id"},
		"a bare extension":        {[]string{"foot", ".desktop"}, "TerminalService", "desktop-file-id"},
	} {
		t.Run(name, func(t *testing.T) {
			root := terminalRepo(t)
			source := kconfigtest.New(t)
			source.Write("kdeglobals", terminalFile(test.state))
			useKDE(source)
			errors := captureErrorsBesideAPackage(t, root)
			if len(errors) != 1 || !strings.Contains(errors[0], test.key) || !strings.Contains(errors[0], test.format) {
				t.Fatalf("capture did not refuse and name the key and format: %q", errors)
			}
		})
	}
}
