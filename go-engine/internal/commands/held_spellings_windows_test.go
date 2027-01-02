// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

func shortNameOf(t *testing.T, path string) string {
	t.Helper()
	long, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	name := make([]uint16, windows.MAX_LONG_PATH)
	size, err := windows.GetShortPathName(long, &name[0], uint32(len(name)))
	if err != nil {
		t.Fatal(err)
	}
	return windows.UTF16ToString(name[:size])
}

// spellingsOf gives path in the ways that Windows takes it. Its parent is there.
func spellingsOf(t *testing.T, path string) map[string]string {
	t.Helper()
	drive, below := filepath.VolumeName(path), strings.TrimPrefix(path, filepath.VolumeName(path))
	driveName, err := windows.UTF16PtrFromString(drive)
	if err != nil {
		t.Fatal(err)
	}
	device := make([]uint16, windows.MAX_PATH)
	if _, err := windows.QueryDosDevice(driveName, &device[0], uint32(len(device))); err != nil {
		t.Fatal(err)
	}
	root, _ := windows.UTF16PtrFromString(drive + `\`)
	volume := make([]uint16, windows.MAX_PATH)
	if err := windows.GetVolumeNameForVolumeMountPoint(root, &volume[0], uint32(len(volume))); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(t.TempDir(), "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, filepath.Dir(path)).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	short := filepath.Join(shortNameOf(t, filepath.Dir(path)), filepath.Base(path))
	if _, err := os.Lstat(path); err == nil {
		short = shortNameOf(t, path)
	}
	share := strings.TrimSuffix(drive, ":") + "$" + below
	return map[string]string{
		"as it is": path, "extended": `\\?\` + path, "device": `\\.\` + path, "slashes": filepath.ToSlash(path), "extended slashes": "//?/" + filepath.ToSlash(path), "object": `\??\` + path,
		"share": `\\localhost\` + share, "address": `\\127.0.0.1\` + share, "extended share": `\\?\UNC\localhost\` + share,
		"volume": windows.UTF16ToString(volume) + strings.TrimPrefix(below, `\`), "global root": `\\?\GLOBALROOT` + windows.UTF16ToString(device) + below,
		"upper case": strings.ToUpper(path), "dots": path + ".. .", "dot": path + ".", "space": path + " ", "extended dots": `\\?\` + path + ".", "way back": filepath.Dir(path) + `\x\..\` + filepath.Base(path),
		"short": short, "junction": filepath.Join(junction, filepath.Base(path)),
	}
}

// An interrupted restore still needs its files, and a restore of another owner does not write them, however
// its target is spelled.
func TestEachSpellingOfAHeldFileIsHeld(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	there := filepath.Join(t.TempDir(), "Settings of the app.ini")
	if err := os.WriteFile(there, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, held := range map[string]string{"a file": there, "a file that is not there": filepath.Join(t.TempDir(), "settings.ini")} {
		kept := []configrestore.Action{{Kind: configrestore.ActionCopy, Target: held}}
		for how, target := range spellingsOf(t, held) {
			for owner, reason := range reasonsOf(target, kept) {
				if reason == "" {
					t.Errorf("OPEN %s, %s (%s): the %s writes it", what, how, target, owner)
				} else if reason != planner.ReasonSettingConflict {
					t.Logf("%s, %s: the %s is refused before: %s", what, how, owner, reason)
				}
			}
		}
		for how, target := range spellingsOf(t, held+"2") {
			for owner, reason := range reasonsOf(target, kept) {
				if reason == planner.ReasonSettingConflict {
					t.Errorf("another file than %s, %s (%s): the %s does not write it", what, how, target, owner)
				}
			}
		}
	}
}

// A saved preference does not write a held file either, and a preview looks at no spelling on a share.
func TestEachSpellingOfAHeldFileIsHeldForAPreference(t *testing.T) {
	there := filepath.Join(t.TempDir(), "Settings of the app.ini")
	if err := os.WriteFile(there, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	action := configrestore.Action{Kind: configrestore.ActionCopy, Target: there}
	for how, file := range spellingsOf(t, there) {
		meets := func(file string, preview bool) bool {
			return slices.ContainsFunc(heldActionClaims(action, preview), func(held heldClaim) bool {
				return held.meets(destinationClaims(portable.Destination{File: file}, preview))
			})
		}
		if !meets(file, false) {
			t.Errorf("OPEN %s (%s)", how, file)
		}
		if meets(file+"2", false) {
			t.Errorf("another file, %s, is held", how)
		}
		onShare := safepath.NetworkShare(file) != ""
		if claims := destinationClaims(portable.Destination{File: file}, true); onShare && len(claims) != 1 {
			t.Errorf("a preview looked at %s (%s): %q", how, file, claims)
		}
		if !onShare && !meets(file, true) {
			t.Errorf("a preview does not hold %s (%s)", how, file)
		}
	}
}

// Two entries of a setup that write one file are both left out. One whose target is refused writes nothing,
// and then the other one stays.
func TestTwoSpellingsOfOneTargetCollide(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	target := filepath.Join(t.TempDir(), "settings.ini")
	for how, other := range spellingsOf(t, target) {
		if slices.Contains([]string{"share", "address", "volume"}, how) {
			continue // between two entries the text decides, and these are other places there
		}
		inputs := configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{{Type: "copy", Source: "./a", Target: target}, {Type: "copy", Source: "./b", Target: other}}}
		got := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, inputs, configRestoreExecutionOptions{}, nil, nil).ordinaryActions
		if got[1].reason == "" || got[1].reason == planner.ReasonTargetCollision && got[0].reason != planner.ReasonTargetCollision {
			t.Errorf("OPEN two entries write %s, one as %s (%s): %+v", target, how, other, got)
		}
	}
}

// reasonsOf gives the reason for which each kind of owner may not write target, or "".
func reasonsOf(target string, kept []configrestore.Action) map[string]planner.ResolutionReason {
	entry := manifest.RestoreEntry{Type: "copy", Source: "./payload", Target: target}
	plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
	applyUnifiedConcreteConfigRestoreCollisions(&plan, []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{
		Actions: []configrestore.Action{{Kind: configrestore.ActionCopy, Target: target}}}}}, configRestoreInputs{}, configRestoreExecutionOptions{}, nil, kept)
	reasons := map[string]planner.ResolutionReason{"config set": ""}
	if reason := plan.Sets[0].Resolution.Reason; reason != nil {
		reasons["config set"] = *reason
	}
	check := func(inputs configRestoreInputs) configRestoreCollisionState {
		return applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, inputs, configRestoreExecutionOptions{}, nil, kept)
	}
	reasons["entry"] = check(configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{entry}}).ordinaryActions[0].reason
	reasons["older save"] = check(configRestoreInputs{legacyLanes: []configRestoreLegacyLane{{captureID: "old", selected: true, restoreEntries: []manifest.RestoreEntry{entry}}}}).legacyCaptures["old"].reason
	return reasons
}
