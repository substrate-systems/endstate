// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// While an interrupted restore waits, a preview knows a place on a network share by its text. A look
// would find that this one leads on to another folder of this computer, and the run does look.
func TestAPreviewKnowsAHeldPlaceOnAShareByItsText(t *testing.T) {
	file := filepath.Join(t.TempDir(), "folder", "settings.ini")
	putFile(t, file, "x")
	path := throughLink(t, file)
	text := "file\x00" + filepath.ToSlash(path)
	for what, claims := range map[string]func(preview bool) []string{
		"target":     func(preview bool) []string { return homeTargetClaims(path, preview) },
		"spellings":  func(preview bool) []string { return slices.Compact(claimSpellings(text, preview)) },
		"preference": func(preview bool) []string { return destinationClaims(portable.Destination{File: path}, preview) },
		"held": func(preview bool) (claims []string) {
			for _, held := range heldActionClaims(configrestore.Action{Kind: configrestore.ActionCopy, Target: path}, preview) {
				claims = append(claims, held.claim)
			}
			return claims
		},
		"Home Manager": func(preview bool) []string {
			claims, err := homeManagerFileClaims(nil, configRestoreExecutionOptions{DryRun: preview, HomeManagerTargets: []string{path}})
			if err != nil {
				t.Fatal(err)
			}
			return claims
		},
		"module": func(preview bool) []string {
			return homeModulePlaces(map[int]bool{0: true}, []preparedConfigRestoreExecution{{homeFiles: []configrestore.HomeFile{{Target: path}}}}, preview)
		},
	} {
		if got := claims(true); !slices.Equal(got, []string{text}) {
			t.Errorf("%s: a preview gives %q, want the text alone", what, got)
		}
		if got := claims(false); !slices.ContainsFunc(got, func(claim string) bool { return strings.HasSuffix(claim, "/folder/settings.ini") }) {
			t.Errorf("%s: a run gives %q, without the place behind the link", what, got)
		}
	}
	if options := (configRestoreExecutionOptions{DryRun: true, ValidationContext: &validationmode.Context{}}); options.preview() {
		t.Error("the sandbox of a validation counts as a preview")
	}
}

// A link that leads in a circle has no place, so a preview keeps the text there too.
func TestAPreviewKnowsAPlaceThatNobodyCanFollowByItsText(t *testing.T) {
	folder := t.TempDir()
	if err := os.Symlink("loop", filepath.Join(folder, "loop")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	path := filepath.Join(folder, "loop", "settings.ini")
	if got := fileClaims(path, true); len(got) != 1 {
		t.Errorf("claims = %q", got)
	}
}

// A held file on a share stays held in a preview when the entry writes it under the same text, and
// its neighbour is free. A file of this computer is held as in the run.
func TestAPreviewHoldsWhatAnInterruptedRestoreHolds(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	share := `\\server.invalid\share\Settings.ini`
	if runtime.GOOS != "windows" {
		share = "//server.invalid/share/Settings.ini"
	}
	local := filepath.Join(t.TempDir(), "Settings.ini")
	putFile(t, local, "x")
	for _, held := range []string{share, local} {
		kept := []configrestore.Action{{Kind: configrestore.ActionCopy, Target: held}}
		for target, want := range map[string]planner.ResolutionReason{held: planner.ReasonSettingConflict, held + "2": ""} {
			inputs := configRestoreInputs{ordinaryRestores: []manifest.RestoreEntry{{Type: "copy", Source: "./payload", Target: target}}}
			got := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, inputs, configRestoreExecutionOptions{DryRun: true}, nil, kept)
			if reason := got.ordinaryActions[0].reason; reason != want {
				t.Errorf("%s with %s held: %q, want %q", target, held, reason, want)
			}
		}
	}
}

// A preview of an export leaves a target alone when nobody can tell where it leads, and goes on.
func TestThePreviewOfAnExportGoesOnAfterALinkThatNobodyCanFollow(t *testing.T) {
	folder := t.TempDir()
	if err := os.Symlink("loop", filepath.Join(folder, "loop")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	putFile(t, filepath.Join(folder, "there"), "x")
	path := writeTempManifest(t, `{"version":1,"name":"demo","apps":[],"restore":[
		{"type":"copy","source":"./a","target":"`+filepath.ToSlash(folder)+`/loop/a"},
		{"type":"copy","source":"./b","target":"/net/files.example/b"},
		{"type":"copy","source":"./c","target":"`+filepath.ToSlash(folder)+`/there"}]}`)
	raw, e := RunExport(ExportFlags{Manifest: path, DryRun: true})
	if e != nil {
		t.Fatal(e)
	}
	if data := raw.(*ExportData); data.ExportCount != 2 || data.SkipCount != 1 || len(data.Warnings) != 1 || !strings.Contains(data.Warnings[0], "loop") {
		t.Errorf("the preview says %+v", data)
	}
}

// The lanes of a preview that ask for a share get the same answer for a place below /net.
func TestAPreviewDoesNotLookBelowNet(t *testing.T) {
	const path = "/net/files.example/share/tool"
	app := manifest.App{ID: "tool", Manual: &manifest.ManualApp{VerifyPath: path}}
	if expanded, _, unchecked, err := lookForManualApp(app, true, macLook{}); err != nil || !unchecked {
		t.Errorf("a manual app at %s: %v, %v", expanded, unchecked, err)
	}
	if got := verifySharePath(manifest.VerifyEntry{Type: "file-exists", Path: path}); got == "" {
		t.Error("the check of a file is not left out")
	}
	entry := restore.RestoreAction{Type: "copy", Source: "./a", Target: path}
	if !restore.DescribeAction(entry, restore.RestoreOptions{DryRun: true}).TargetUnchecked {
		t.Error("the target of an entry is looked at")
	}
}
