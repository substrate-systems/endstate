// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package commands

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// A place is protected by what it is. Windows takes many spellings of one path, also of a place where
// nothing is yet.
func TestEachSpellingOfAnAppFromALinkIsProtected(t *testing.T) {
	b := newLinkBox(t, "windows")
	place := b.install("there", sumOf("there"))
	entry := filepath.Join(b.menu, "The there.lnk")
	if err := os.MkdirAll(b.menu, 0o755); err != nil {
		t.Fatal(err)
	}
	b.record.Installations[0].Entry = applinks.Entry{Path: entry, State: applinks.EntryMade}
	b.save()
	for what, path := range map[string]string{
		"a new file in an app": filepath.Join(place, "version.dll"), "the program": filepath.Join(place, "Tool.exe"), "the folder of an app": place,
		"the folder of the next app": applinks.Place(b.links, "The tool", sumOf("tool")), "the folder of all apps": b.links, "the folder above": filepath.Dir(b.links),
		"the record": applinks.RecordPath(state.StateDir()), "the folder of the record": state.StateDir(), "a new entry": entry, "the start menu": b.menu,
	} {
		for how, target := range spellingsOf(t, path) {
			for owner, reason := range reasonsOf(target, nil) {
				if reason == "" {
					t.Errorf("%s, %s (%s): the %s writes it", what, how, target, owner)
				}
			}
		}
	}
	// A place beside them stays open in each spelling that a restore can write.
	refused := 0
	for how, target := range spellingsOf(t, filepath.Join(filepath.Dir(b.links), "Other")) {
		for owner, reason := range reasonsOf(target, nil) {
			if reason == planner.ReasonLinkedAppProtected {
				t.Errorf("another place, %s (%s): the %s is stopped for the apps from links", how, target, owner)
			} else if reason != "" {
				refused++
			}
		}
		if slices.Contains([]string{"as it is", "extended", "share", "upper case", "short"}, how) {
			for owner, reason := range reasonsOf(target, nil) {
				if reason != "" {
					t.Errorf("another place, %s (%s): the %s is stopped: %s", how, target, owner, reason)
				}
			}
		}
	}
	t.Logf("%d spellings of another place are refused for a reason of their own", refused)
}

// A network path can come back to this computer. This table has every way that is known, with its answer.
//
//   - caught, because Windows gives the files the same identity: a drive that subst made, a drive connected
//     to a share of this computer, and such a share under localhost, an address or the name of the computer.
//   - caught by the text: a drive in a Linux of WSL, below /mnt or another folder, also through a drive that
//     is connected to that Linux. A hosted Windows has no such Linux, so TestAPlaceInWSLIsAlsoTheOneOnTheDrive
//     tests the text.
//   - refused before: a junction, a link, and a name of a device (see spellingsOf).
//   - accepted: \\tsclient\C is the computer from which a person connects, so it is this one only for a
//     connection to itself. A folder of a Linux with a name of more letters that a person mounted from a
//     drive, and a file server that a person runs here for these folders, have names that a setup cannot know.
func TestEachWayBackToThisComputerIsProtected(t *testing.T) {
	b := newLinkBox(t, "windows")
	place := b.install("there", sumOf("there"))
	drive, below := filepath.VolumeName(place), strings.TrimPrefix(place, filepath.VolumeName(place))
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	run := func(words ...string) {
		t.Helper()
		if out, err := exec.Command(words[0], words[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", words, err, out)
		}
	}
	share := strings.TrimSuffix(drive, ":") + "$"
	run("subst", "S:", filepath.Dir(place))
	t.Cleanup(func() { run("subst", "S:", "/D") })
	run("net", "use", "W:", `\\localhost\`+share, "/persistent:no")
	t.Cleanup(func() { run("net", "use", "W:", "/delete", "/y") })
	linux := `\mnt\` + strings.ToLower(strings.TrimSuffix(drive, ":")) + below
	for how, there := range map[string]string{
		"a drive of subst": `S:\` + filepath.Base(place), "a connected drive": `W:` + below, "its own name": `\\` + name + `\` + share + below,
		"WSL": `\\wsl.localhost\Ubuntu` + linux, "WSL, older": `\\wsl$\Ubuntu` + linux, "WSL, long": `\\?\UNC\wsl.localhost\Ubuntu` + linux,
	} {
		for _, target := range []string{there, filepath.Join(there, "version.dll")} {
			assertProtected(t, how, target)
		}
	}
	// A preview asks no server, and the text tells it.
	claims := claimSpellings("file\x00"+`\\wsl.localhost\Ubuntu`+linux, true)
	if want := "file\x00" + strings.ToLower(filepath.ToSlash(place)); !slices.Contains(claims, want) {
		t.Errorf("the preview has %q, want %q", claims, want)
	}
}

// assertProtected checks that each kind of owner leaves target out for the apps from links. Where Windows
// does not even let target be looked at, an entry and an older save end before that, with the reason for it.
func assertProtected(t *testing.T, how, target string) {
	t.Helper()
	_, unreadable := restore.NewTargetNames().Concrete(target)
	for owner, reason := range reasonsOf(target, nil) {
		want := planner.ReasonLinkedAppProtected
		if unreadable != nil && owner != "config set" {
			want = planner.ReasonStagingValidationFailed
		}
		if reason != want {
			t.Errorf("%s (%s): the %s has the reason %q, want %q (looking at it: %v)", how, target, owner, reason, want, unreadable)
		}
	}
}

// A delete-glob names only the folder at which it begins, so a target above an app is the app too, however
// it is spelled.
func TestATargetAboveAnAppIsProtected(t *testing.T) {
	b := newLinkBox(t, "windows")
	drive := filepath.VolumeName(b.install("there", sumOf("there")))
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	root, err := windows.UTF16PtrFromString(drive + `\`)
	if err != nil {
		t.Fatal(err)
	}
	volume, device := make([]uint16, windows.MAX_PATH), make([]uint16, windows.MAX_PATH)
	if err := windows.GetVolumeNameForVolumeMountPoint(root, &volume[0], uint32(len(volume))); err != nil {
		t.Fatal(err)
	}
	driveName, _ := windows.UTF16PtrFromString(drive)
	if _, err := windows.QueryDosDevice(driveName, &device[0], uint32(len(device))); err != nil {
		t.Fatal(err)
	}
	share := strings.TrimSuffix(drive, ":") + "$"
	above := map[string]string{
		"the drive": drive + `\`, "slashes": strings.ToLower(drive) + "/", "extended": `\\?\` + drive + `\`, "device": `\\.\` + drive + `\`, "object": `\??\` + drive + `\`,
		"share": `\\localhost\` + share, "share with its end": `\\localhost\` + share + `\`, "extended share": `\\?\UNC\localhost\` + share,
		"address": `\\127.0.0.1\` + share, "its own name": `\\` + name + `\` + share, "volume": windows.UTF16ToString(volume),
		"global root": `\\?\GLOBALROOT` + windows.UTF16ToString(device) + `\`, "all devices": `\\?\GLOBALROOT`, "all shares": `\\localhost`, "all shares, extended": `\\?\UNC\localhost`,
	}
	linux := map[string]string{"the Linux": `\\wsl.localhost\Ubuntu`, "its drives": `\\wsl.localhost\Ubuntu\mnt`, "its drives, older": `\\wsl$\Ubuntu\mnt`,
		"its drives, long": `\\?\UNC\wsl.localhost\Ubuntu\mnt`, "the drives of Docker": `\\wsl.localhost\docker-desktop\mnt\host`}
	for how, target := range above {
		assertProtected(t, how, target)
	}
	previewOf := func(target string) planner.ResolutionReason {
		glob := manifest.RestoreEntry{Type: "delete-glob", Target: target, Pattern: "c/Users/*/AppData/Local/Programs/Endstate Apps/*/*"}
		return applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{glob}},
			configRestoreExecutionOptions{DryRun: true}, nil, nil).ordinaryActions[0].reason
	}
	for how, target := range linux {
		assertProtected(t, how, target)
		if reason := previewOf(target); reason != planner.ReasonLinkedAppProtected {
			t.Errorf("%s (%s): the preview of a delete-glob has the reason %q", how, target, reason)
		}
	}
	if reason := previewOf(`\\wsl.localhost\Ubuntu\home\me\.config\tool`); reason != "" {
		t.Errorf("a folder below /home: the preview of a delete-glob has the reason %q", reason)
	}
}

// The first app of this kind comes later, so its folder is not there yet.
func TestTheFolderOfTheAppsIsProtectedBeforeItIsThere(t *testing.T) {
	b := newLinkBox(t, "windows")
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(b.links)), 0o755); err != nil {
		t.Fatal(err)
	}
	for how, target := range spellingsOf(t, filepath.Dir(b.links)) {
		target = filepath.Join(target, filepath.Base(b.links), "Tool-01234567", "version.dll")
		for owner, reason := range reasonsOf(target, nil) {
			if reason == "" {
				t.Errorf("%s (%s): the %s writes it", how, target, owner)
			}
		}
	}
}

// A whole run takes the same check for an entry of a setup.
func TestARunWritesNoOtherSpellingOfAnApp(t *testing.T) {
	b := newLinkBox(t, "windows")
	place := b.install("there", sumOf("there"))
	b.write("payload/version.dll", "another program")
	for how, target := range spellingsOf(t, place) {
		written, _ := json.Marshal(target)
		setup := b.write("setup.jsonc", `{"version": 1, "apps": [`+linkRow("there")+`], "restore": [{"type": "copy", "source": "./payload", "target": `+string(written)+`}]}`)
		_, _ = RunApply(ApplyFlags{Manifest: setup, EnableRestore: true}) // some spellings end the run
		if _, err := os.Stat(filepath.Join(place, "version.dll")); err == nil {
			t.Fatalf("%s (%s) is written", how, target)
		}
	}
}
