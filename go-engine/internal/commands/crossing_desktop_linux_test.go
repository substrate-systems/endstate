// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

const (
	repeatDelayID  = "desktop.kde-key-repeat-delay"
	repeatRateID   = "desktop.kde-key-repeat-rate"
	savedKeyboard  = "configs/windows-settings.keyboard/registry-values.json"
	savedWaitPath  = `HKCU\Control Panel\Keyboard\KeyboardDelay`
	savedSpeedPath = `HKCU\Control Panel\Keyboard\KeyboardSpeed`
)

// repeatComputer is an invented Linux computer with the shipped keyboard modules and session as its
// Plasma.
func repeatComputer(t *testing.T, session *kconfigtest.Session) {
	t.Helper()
	linuxHost{}.use(t)
	for _, id := range []string{"desktop/kde-key-repeat-delay", "desktop/kde-key-repeat-rate", "windows-settings/keyboard"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", filepath.FromSlash(id), "module.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		putFile(t, filepath.Join(os.Getenv("ENDSTATE_ROOT"), "modules", filepath.FromSlash(id), "module.jsonc"), string(body))
	}
	loadPlacementCatalogFn = modules.GetCatalog // linuxHost puts it back
	backend, installed := desktopSettingsBackend, desktopShellInstalledFn
	t.Cleanup(func() { desktopSettingsBackend, desktopShellInstalledFn = backend, installed })
	desktopShellInstalledFn = func(string) bool { return false }
	for _, name := range []string{"WAYLAND_DISPLAY", "DISPLAY", "XDG_CURRENT_DESKTOP"} {
		t.Setenv(name, "")
	}
	session.KWin["XDG_SESSION_TYPE"] = "wayland"
	useKDE(session)
}

// registryValue is one saved value in the file of the save.
func registryValue(name, valueType, data string, existed bool) string {
	return fmt.Sprintf(`{"key":"HKCU\\Control Panel\\Keyboard","valueName":%q,"valueType":%q,"data":%q,"existed":%t}`, name, valueType, data, existed)
}

// keyboardSave is a save of Windows with these values in its file. An earlier engine writes the same.
func keyboardSave(t *testing.T, values ...string) string {
	t.Helper()
	var entries []string
	for _, name := range []string{"KeyboardDelay", "KeyboardSpeed"} {
		if slices.ContainsFunc(values, func(value string) bool {
			return strings.Contains(value, name) && strings.Contains(value, `"existed":true`)
		}) {
			entries = append(entries, fmt.Sprintf(`{"type":"registry-set","key":"HKCU\\Control Panel\\Keyboard","valueName":%q,"valueType":"REG_SZ","data":"0","fromModule":"windows-settings.keyboard"}`, name))
		}
	}
	file := saveFromWindows(t, toolApp, strings.Join(entries, ","), "", "")
	putFile(t, filepath.Join(filepath.Dir(file), filepath.FromSlash(savedKeyboard)), "["+strings.Join(values, ",")+"]")
	return file
}

func wait(data string) string  { return registryValue("KeyboardDelay", "REG_SZ", data, true) }
func speed(data string) string { return registryValue("KeyboardSpeed", "REG_SZ", data, true) }

// inputFile is the kcminputrc of the person, with neighbours that no run may touch.
func inputFile(lines string) string {
	return "[Keyboard]\nNumLock=0\n" + lines + "[Mouse]\nRepeatRate=9\n"
}

func stayingPaths(staying []manifest.Staying) (paths []string) {
	for _, item := range staying {
		paths = append(paths, item.Path)
	}
	slices.Sort(paths)
	return paths
}

// repeatRows gives the message of each row of a setting.
func repeatRows(rows []RestoreEntryRow) map[string]string {
	got := map[string]string{}
	for _, row := range rows {
		if row.Module == repeatDelayID || row.Module == repeatRateID {
			got[row.Module] = row.Message
		}
	}
	return got
}

func planOf(t *testing.T, flags PlanFlags) *PlanResult {
	t.Helper()
	raw, err := RunPlan(flags)
	if err != nil {
		t.Fatalf("plan: %+v", err)
	}
	return raw.(*PlanResult)
}

func applyOf(t *testing.T, flags ApplyFlags) *ApplyResult {
	t.Helper()
	flags.NoBootstrap = true
	raw, err := RunApply(flags)
	if err != nil {
		t.Fatalf("apply: %+v", err)
	}
	return raw.(*ApplyResult)
}

func configChecks(t *testing.T, file string) (statuses []string) {
	t.Helper()
	raw, err := RunVerify(VerifyFlags{Manifest: file})
	if err != nil {
		t.Fatalf("verify: %+v", err)
	}
	for _, item := range raw.(*VerifyResult).Results {
		if item.Type == "config" {
			statuses = append(statuses, item.Status)
		}
	}
	return statuses
}

// A save from Windows brings both values: preview, set, check, repeat and undo. The rest of the
// file stays byte for byte.
func TestTheRepeatOfKeysComesFromWindows(t *testing.T) {
	session := kconfigtest.New(t)
	repeatComputer(t, session)
	before := inputFile("RepeatRate=40\n")
	session.Write("kcminputrc", before)
	file := keyboardSave(t, wait("0"), speed("16"))

	plan := planOf(t, PlanFlags{Manifest: file})
	want := map[string]string{
		repeatDelayID: "The setting from Windows is 250 in KDE Plasma.",
		repeatRateID:  "The setting from Windows is 17 in KDE Plasma. It replaces your own value 40.",
	}
	if got := repeatRows(plan.RestoreEntries); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("rows %v, want %v", got, want)
	}
	if len(plan.Staying) != 0 {
		t.Errorf("plan: staying %+v", plan.Staying)
	}
	if preview := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true, DryRun: true}); len(preview.Staying) != 0 || resolutionOf(preview, repeatRateID) != string(planner.StatusPlanned) {
		t.Errorf("preview: %+v, staying %+v", preview.ConfigResolutions, preview.Staying)
	}
	if off := applyOf(t, ApplyFlags{Manifest: file}); !slices.Equal(stayingPaths(off.Staying), []string{savedWaitPath, savedSpeedPath}) {
		t.Errorf("without restore: staying %+v", off.Staying)
	}
	if len(session.Execs) != 0 || session.Content("kcminputrc") != before {
		t.Fatalf("a preview wrote: %+v", session.Execs)
	}
	if got := configChecks(t, file); !slices.Equal(got, []string{"fail", "fail"}) {
		t.Errorf("checks before: %v", got)
	}

	applied := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true})
	if resolutionOf(applied, repeatDelayID) != string(planner.StatusRestored) || resolutionOf(applied, repeatRateID) != string(planner.StatusRestored) || len(applied.Staying) != 0 {
		t.Fatalf("apply: %+v, staying %+v", applied.ConfigResolutions, applied.Staying)
	}
	for _, item := range applied.RestoreItems {
		if slices.ContainsFunc(item.Warnings, func(text string) bool { return strings.Contains(text, "next") }) {
			t.Errorf("a change that comes at once has %q", item.Warnings)
		}
	}
	if got := session.Content("kcminputrc"); !strings.Contains(got, "RepeatDelay=250\n") || !strings.Contains(got, "RepeatRate=17\n") || !strings.Contains(got, "NumLock=0\n") || !strings.Contains(got, "[Mouse]\nRepeatRate=9\n") {
		t.Fatalf("file %q", got)
	}
	if got := configChecks(t, file); slices.Contains(got, "fail") {
		t.Errorf("checks after: %v", got)
	}
	runs := len(session.Execs)
	if again := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true}); len(session.Execs) != runs || len(again.Staying) != 0 {
		t.Errorf("a second run wrote: %+v, staying %+v", session.Execs[runs:], again.Staying)
	}
	if rows := repeatRows(planOf(t, PlanFlags{Manifest: file}).RestoreEntries); len(rows) != 0 {
		t.Errorf("rows after the setup: %v", rows)
	}
	if _, err := RunRevert(RevertFlags{}); err != nil {
		t.Fatalf("revert: %+v", err)
	}
	if got := session.Content("kcminputrc"); got != before {
		t.Errorf("revert left %q, want %q", got, before)
	}
	if len(session.Rejected) != 0 {
		t.Errorf("unknown tool runs %q", session.Rejected)
	}
}

// Each state of the save and of Plasma, with what the preview says, what the run writes and what
// stays.
func TestWhichSavedKeyboardValueComes(t *testing.T) {
	const windows = "windows-settings.keyboard"
	for name, state := range map[string]struct {
		values  []string
		own     string // lines of the person's file
		prepare func(*kconfigtest.Session)
		rows    []string // the modules with a row
		lines   string   // those of the file afterwards
		stays   []string
		reason  string // of the one config set that was not set
		says    string // in the message of the row or of the staying value
	}{
		"one was never there":     {values: []string{registryValue("KeyboardDelay", "", "", false), speed("0")}, rows: []string{repeatRateID}, lines: "RepeatRate=3\n"},
		"the start, untouched":    {values: []string{wait("1"), speed("31")}, rows: []string{repeatDelayID, repeatRateID}, lines: "RepeatDelay=500\nRepeatRate=30\n"},
		"the start, own values":   {values: []string{wait("1"), speed("31")}, own: "RepeatDelay=300\nRepeatRate=12.5\n", lines: "RepeatDelay=300\nRepeatRate=12.5\n", stays: []string{savedWaitPath, savedSpeedPath}, says: staysOwnChoice},
		"the start is there":      {values: []string{wait("1")}, own: "RepeatDelay=500\n", lines: "RepeatDelay=500\n"},
		"nobody set the usual":    {values: []string{speed("25")}},
		"a wrong type":            {values: []string{registryValue("KeyboardDelay", "REG_DWORD", "0", true), speed("0")}, rows: []string{repeatRateID}, lines: "RepeatRate=3\n", stays: []string{savedWaitPath}, says: "cannot use the saved value"},
		"no whole number":         {values: []string{wait("1.5")}, stays: []string{savedWaitPath}},
		"out of range":            {values: []string{wait("4")}, stays: []string{savedWaitPath}},
		"twice":                   {values: []string{wait("0"), wait("2")}, stays: []string{savedWaitPath}},
		"a fraction on the place": {values: []string{wait("0"), speed("0")}, own: "RepeatRate=12.5\n", rows: []string{repeatDelayID, repeatRateID}, lines: "RepeatRate=12.5\nRepeatDelay=250\n", stays: []string{savedSpeedPath}, reason: "desktop_change_refused", says: "RepeatRate"},
		"a system file, no own":   {values: []string{speed("25")}, prepare: func(s *kconfigtest.Session) { s.WriteSystem("kcminputrc", "[Keyboard]\nRepeatRate=50\n") }, rows: []string{repeatRateID}, stays: []string{savedSpeedPath}, reason: "desktop_change_refused", says: "kcminputrc"},
		"a system file, an own":   {values: []string{speed("0")}, own: "RepeatRate=40\n", prepare: func(s *kconfigtest.Session) { s.WriteSystem("kcminputrc", "[Keyboard]\nRepeatRate=50\n") }, rows: []string{repeatRateID}, lines: "RepeatRate=3\n"},
		"locked by an admin":      {values: []string{wait("0")}, prepare: func(s *kconfigtest.Session) { s.WriteSystem("kcminputrc", "[Keyboard][$i]\n") }, rows: []string{repeatDelayID}, stays: []string{savedWaitPath}, reason: "desktop_change_refused"},
		"Plasma 6.5":              {values: []string{wait("0")}, prepare: func(s *kconfigtest.Session) { s.KWinSupport = "KWin version: 6.5.4\n" }, rows: []string{repeatDelayID}, stays: []string{savedWaitPath}, reason: "unknown_generation", says: "KDE Plasma 6.5.4"},
		"X11":                     {values: []string{wait("0")}, prepare: func(s *kconfigtest.Session) { s.KWin["XDG_SESSION_TYPE"] = "x11" }, rows: []string{repeatDelayID}, lines: "RepeatDelay=250\n", says: nextSignInWarning},
		"another desktop":         {values: []string{wait("1"), speed("0")}, prepare: func(s *kconfigtest.Session) { s.NoBus = true }, stays: []string{savedWaitPath, savedSpeedPath, savedKeyboard}, says: "only in a running KDE Plasma session"},
		"Plasma without a session": {values: []string{wait("0")}, prepare: func(s *kconfigtest.Session) {
			s.NoBus = true
			desktopShellInstalledFn = func(string) bool { return true }
		}, rows: []string{repeatDelayID}, stays: []string{savedWaitPath}, reason: "target_detection_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			session := kconfigtest.New(t)
			repeatComputer(t, session)
			if state.prepare != nil {
				state.prepare(session)
			}
			session.Write("kcminputrc", inputFile(state.own))
			file := keyboardSave(t, state.values...)

			plan := planOf(t, PlanFlags{Manifest: file})
			rows := repeatRows(plan.RestoreEntries)
			if got := slices.Sorted(keysOf(rows)); !slices.Equal(got, state.rows) {
				t.Errorf("rows %v, want %v", got, state.rows)
			}
			if !slices.Equal(stayingPaths(plan.Staying), state.stays) {
				t.Errorf("plan: staying %+v, want %v", plan.Staying, state.stays)
			}
			said := fmt.Sprint(rows)
			for _, item := range plan.Staying {
				said += item.Message
				if item.ModuleID != windows {
					t.Errorf("staying names %q", item.ModuleID)
				}
			}
			if !strings.Contains(said, state.says) {
				t.Errorf("plan says %q, want %q in it", said, state.says)
			}

			applied := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true})
			if !slices.Equal(stayingPaths(applied.Staying), state.stays) {
				t.Errorf("apply: staying %+v, want %v", applied.Staying, state.stays)
			}
			var refused []string
			if applied.ConfigResultFields != nil { // a run that no desktop setting is for has none
				for _, set := range applied.ConfigResolutions {
					if set.Status != planner.StatusRestored && set.Reason != nil {
						refused = append(refused, string(*set.Reason))
					}
				}
			}
			if strings.Join(refused, " ") != state.reason {
				t.Errorf("refused %v, want %q", refused, state.reason)
			}
			// The tool can put a new line anywhere in its group.
			got, want := strings.Split(session.Content("kcminputrc"), "\n"), strings.Split(inputFile(state.lines), "\n")
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("file %q, want the lines of %q", session.Content("kcminputrc"), inputFile(state.lines))
			}
			if state.says == staysOwnChoice {
				if checks := configChecks(t, file); len(checks) != 0 {
					t.Errorf("verify counts a kept choice: %v", checks)
				}
			}
		})
	}
}

// keysOf is maps.Keys for a map of texts.
func keysOf(of map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range of {
			if !yield(key) {
				return
			}
		}
	}
}

// A filter that does not name the module of a setting leaves it, and the answer names its value.
func TestAFilterLeavesAKeyboardValueInTheSave(t *testing.T) {
	session := kconfigtest.New(t)
	repeatComputer(t, session)
	file := keyboardSave(t, wait("0"), speed("0"))
	if plan := planOf(t, PlanFlags{Manifest: file, RestoreFilter: repeatDelayID}); !slices.Equal(stayingPaths(plan.Staying), []string{savedSpeedPath}) {
		t.Errorf("plan: staying %+v", plan.Staying)
	}
	applied := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true, RestoreFilter: repeatDelayID})
	if !slices.Equal(stayingPaths(applied.Staying), []string{savedSpeedPath}) {
		t.Errorf("apply: staying %+v", applied.Staying)
	}
	if got := session.Content("kcminputrc"); got != "[Keyboard]\nRepeatDelay=250\n" {
		t.Errorf("file %q", got)
	}
}

// Plasma to Plasma: the same modules save what the person set, also over the value that Windows
// starts with.
func TestTheRepeatOfKeysGoesFromPlasmaToPlasma(t *testing.T) {
	source := kconfigtest.New(t)
	root := desktopRepo(t, filepath.Join("..", "..", "..", "modules", "desktop", "kde-key-repeat-rate"), "kde-key-repeat-rate", repeatRateID)
	copyWindowsKeyboard(t, root)
	source.Write("kcminputrc", "[Keyboard]\nRepeatRate=44\n")
	useKDE(source)
	file := capturedBundle(t, root, repeatRateID)
	target := kconfigtest.New(t)
	target.Write("kcminputrc", "[Keyboard]\nRepeatRate=12\n")
	useKDE(target)
	applied := applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true})
	if resolutionOf(applied, repeatRateID) != string(planner.StatusRestored) || target.Content("kcminputrc") != "[Keyboard]\nRepeatRate=44\n" {
		t.Fatalf("apply: %+v, file %q", applied.ConfigResolutions, target.Content("kcminputrc"))
	}
	if _, err := RunRevert(RevertFlags{}); err != nil {
		t.Fatalf("revert: %+v", err)
	}
	if got := target.Content("kcminputrc"); got != "[Keyboard]\nRepeatRate=12\n" {
		t.Errorf("revert left %q", got)
	}
}

// A value that cannot travel does not stop the save, and the warning names the module.
func TestACaptureTellsOfARepeatThatCannotTravel(t *testing.T) {
	for _, stored := range []string{"12.5", "0", "201"} {
		t.Run(stored, func(t *testing.T) {
			root := desktopRepo(t, filepath.Join("..", "..", "..", "modules", "desktop", "kde-key-repeat-rate"), "kde-key-repeat-rate", repeatRateID)
			copyWindowsKeyboard(t, root)
			session := kconfigtest.New(t)
			session.Write("kcminputrc", "[Keyboard]\nRepeatRate="+stored+"\n")
			useKDE(session)
			result := ordinaryCapture(t, root)
			if len(result.AppsIncluded) != 1 || !slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == "settings_not_saved" && w.ModuleID == repeatRateID }) {
				t.Errorf("apps %v, warnings %+v", result.AppsIncluded, result.Warnings)
			}
		})
	}
}

func copyWindowsKeyboard(t *testing.T, root string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "windows-settings", "keyboard", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(root, "modules", "windows-settings", "keyboard", "module.jsonc"), string(body))
}

// A save that names no system, and one in its archive, bring the same values.
func TestEachFormOfASaveBringsTheRepeatOfKeys(t *testing.T) {
	for name, older := range map[string]bool{"an older save": true, "an archive": false} {
		t.Run(name, func(t *testing.T) {
			session := kconfigtest.New(t)
			repeatComputer(t, session)
			file := keyboardSave(t, wait("0"), speed("4"))
			if older {
				body, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				putFile(t, file, strings.Replace(string(body), `"captureOs":"windows",`, "", 1))
			} else {
				folder := t.TempDir()
				body, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				values, err := os.ReadFile(filepath.Join(filepath.Dir(file), filepath.FromSlash(savedKeyboard)))
				if err != nil {
					t.Fatal(err)
				}
				putFile(t, filepath.Join(folder, "manifest.jsonc"), string(body))
				putFile(t, filepath.Join(folder, filepath.FromSlash(savedKeyboard)), string(values))
				file = zipFolder(t, folder)
			}
			plan := planOf(t, PlanFlags{Manifest: file})
			if rows := repeatRows(plan.RestoreEntries); len(rows) != 2 || len(plan.Staying) != 0 {
				t.Errorf("rows %v, staying %+v", rows, plan.Staying)
			}
			if older {
				applyOf(t, ApplyFlags{Manifest: file, EnableRestore: true})
			} else if _, err := RunRebuild(RebuildFlags{From: file, Confirm: true, NoBootstrap: true}); err != nil {
				t.Fatalf("rebuild: %+v", err)
			}
			if got := session.Content("kcminputrc"); !strings.Contains(got, "RepeatDelay=250\n") || !strings.Contains(got, "RepeatRate=6\n") {
				t.Errorf("file %q", got)
			}
		})
	}
}
