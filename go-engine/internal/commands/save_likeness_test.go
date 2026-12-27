// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

const likenessSentence = "The list of installed apps no longer has the entry of Example Sketch. It has one new entry with the same name apart from the version and the same publisher, so this save now holds that one."

func TestCaptureUpdateReportsLikenessOnce(t *testing.T) {
	sketch := winApp("uninstall_list", "Sketch", "1")
	newPC(t, sketch, winApp("winget", "Notes", "1"))
	_, first := seenCapture(t, CaptureFlags{Out: filepath.Join(t.TempDir(), "first.endstate")})
	sketch.key, sketch.ref = "ExampleSketchNext", "ExampleSketchNext"
	run := func(base string, want bool) *CaptureResult {
		t.Helper()
		_, result := seenCapture(t, CaptureFlags{Update: true, Manifest: base, Out: filepath.Join(t.TempDir(), "updated.endstate")})
		got := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool {
			return w.Code == "matched_by_likeness" && w.Message == likenessSentence
		})
		if got != want || strings.Contains(Text(result, false), likenessSentence) != want {
			t.Errorf("likeness warning present = %t, want %t: %+v", got, want, result.Warnings)
		}
		saved, err := manifest.LoadManifestOrBundle(result.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(saved.Apps, func(a manifest.App) bool { return a.SeenSource == "uninstall_list" })
		if len(saved.Apps) != 2 || at < 0 || saved.Apps[at].ID != "examplesketch" || saved.Apps[at].Fingerprint == nil || saved.Apps[at].Fingerprint.Key != sketch.key {
			t.Fatalf("saved apps = %+v, want the saved row with the new key", saved.Apps)
		}
		return result
	}
	run(run(first.OutputPath, true).OutputPath, false)
}

func TestKeptSaveWritersReportLikeness(t *testing.T) {
	for _, command := range []string{"saves keep", "saves refresh", "schedule run", "install-updates"} {
		t.Run(command, func(t *testing.T) {
			sketch := winApp("uninstall_list", "Sketch", "1")
			c := newPC(t, sketch, winApp("winget", "Notes", "1"))
			c.byHand(nil)
			c.switchOn(true)
			root := t.TempDir()
			if command == "schedule run" {
				withStateRoot(t, root)
				t.Setenv("ENDSTATE_STATE_ROOT", "")
				supported := scheduleRunSupportedFn
				t.Cleanup(func() { scheduleRunSupportedFn = supported })
				scheduleRunSupportedFn = func() bool { return true }
				if err := schedule.WriteConfig(schedule.ConfigPath(filepath.Join(root, "state")), &schedule.Config{SchemaVersion: "1.0"}); err != nil {
					t.Fatal(err)
				}
			}
			run := func(version string) any {
				switch command {
				case "saves keep":
					return c.byHand(nil)
				case "saves refresh":
					return c.refresh(SavesFlags{})
				case "schedule run":
					answer, err := RunSchedule(ScheduleFlags{Subcommand: "run"})
					if err != nil {
						t.Fatalf("schedule run: %+v", err)
					}
					c.later()
					return answer
				default:
					return c.install(app("winget", "Example.Notes", "1", version))
				}
			}

			sketch.key, sketch.ref = "ExampleSketchNext", "ExampleSketchNext"
			answer := run("2")
			checkLikenessAnswer(t, answer, true)
			c.checkLikenessHistory(true)
			if !slices.Contains(c.has(), "uninstall_list ExampleSketchNext 1") || slices.Contains(c.has(), "uninstall_list ExampleSketch 1") {
				t.Errorf("saved apps = %q, want the new entry in place of the old one", c.has())
			}

			checkLikenessAnswer(t, run("2"), false)
			if command != "saves keep" {
				sketch.version = "2"
				checkLikenessAnswer(t, run("3"), false)
				c.checkLikenessHistory(false)
			}
		})
	}
}

func checkLikenessAnswer(t *testing.T, answer any, want bool) {
	t.Helper()
	wire, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wire), likenessSentence) != want {
		t.Errorf("likeness sentence present, want %t: %s", want, wire)
	}
}

func (c *pc) checkLikenessHistory(want bool) {
	c.Helper()
	row := c.list().History[0]
	for _, change := range row.Changes {
		if change.Ref == "ExampleSketchNext" && change.Change == "moved" {
			checkLikenessAnswer(c.T, change, want)
			return
		}
	}
	c.Errorf("history lacks the moved row: %+v", row.Changes)
}

func TestKeptSaveLikenessAndOlderHistory(t *testing.T) {
	sketch := winApp("uninstall_list", "Sketch", "1")
	c := newPC(t, sketch, winApp("winget", "Notes", "1"))
	c.byHand(nil)
	c.switchOn(true)
	sketch.key, sketch.ref = "ExampleSketchNext", "ExampleSketchNext"
	c.refresh(SavesFlags{})
	c.checkLikenessHistory(true)

	// A move written by an older engine has the same row without the field.
	path := filepath.Join(filepath.Dir(keptSavesFn().Path(saves.File{Name: "unused"})), "index.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	older := strings.ReplaceAll(string(raw), `,"likeness":"`+likenessSentence+`"`, "")
	if string(raw) == older {
		t.Fatal("the index did not store the likeness")
	}
	write(t, path, older)
	c.checkLikenessHistory(false)
}

func TestKeepingTheSameFileReportsStoredLikeness(t *testing.T) {
	c := newSavesComputer(t, "windows")
	old := listedApp("sketch", "Example Sketch", "sketch", "1")
	next := listedApp("sketch-next", "Example Sketch 2", "sketch-next", "2")
	c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{old}}, nil))
	path := c.file("next", 1, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{next}}, nil)
	first, again := c.keep(path), c.keep(path)
	if len(first.Likenesses) != 1 {
		t.Errorf("first keep returned likenesses %q", first.Likenesses)
	}
	if again.ID != first.ID || !slices.Equal(again.Likenesses, first.Likenesses) || len(c.list().History) != 2 {
		t.Errorf("keeping the same file returned %+v, want the same save and likenesses", again)
	}
}

func TestKeptLikenessHidesLoginInAnOldAppName(t *testing.T) {
	c := newSavesComputer(t, "windows")
	old := listedApp("sketch", "Example Sketch", "sketch", "1")
	c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{old}}, nil))

	// Simulate a file an older engine kept. The version is removed from the title used for matching.
	const login = "https://example.invalid/?password=invented-login"
	old.DisplayName += " " + login
	old.Fingerprint.Version = login
	path := c.file("older", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{old}}, nil)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, c.list().Newest.File, string(raw))

	next := listedApp("sketch-next", "Example Sketch 2", "sketch-next", "2")
	kept := c.keep(c.file("next", 1, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{next}}, nil))
	changes := c.list().History[0].Changes
	if len(changes) != 1 || changes[0].Change != "moved" || changes[0].Ref != "sketch-next" {
		t.Fatal("history lacks the moved row")
	}
	if changes[0].Likeness != "" || len(kept.Likenesses) != 0 {
		t.Error("the likeness sentence should be blank when it holds a login")
	}
}
