// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// savedBox is a new computer for a save that capture wrote on another one.
type savedBox struct {
	*box
	home, setup string
}

// newSavedBox captures the example computer from, with two entries of a person when entries
// is set, and gives a function that makes one new computer of the system to after the other. shape
// is how the save lies there: as the archive that capture writes, unpacked, or as a plain file
// beside its files.
func newSavedBox(t *testing.T, from, to, shape string, entries bool, change ...func(*CaptureFlags)) func() *savedBox {
	t.Helper()
	capture := exampleComputer(t, from)
	person := os.Getenv("HOME")
	keepBoxSeams(t)
	t.Setenv("HOME", person)
	if found := discoverLinuxFn; from == "linux" { // the example computer has none of the files
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := found(ctx, request, r)
			for _, id := range []string{"example-editor", "example-notes"} {
				result.Settings = append(result.Settings, discovery.SettingsCandidate{ID: "apps." + id, ModuleID: "apps." + id, PackageID: id, Actions: []discovery.SettingsAction{discovery.SettingsCapture}})
				result.SettingsFiles = append(result.SettingsFiles, discovery.SettingsFilePlan{Realization: modules.RealizationEndstateRestore, CandidateID: "apps." + id, Codec: "bounded-regular-file-v1",
					Target: "${home}/." + id + "/settings.json", Source: filepath.Join(person, "."+id, "settings.json")})
			}
			return result, err
		}
	}
	flags := CaptureFlags{Only: "example-editor,example-notes,apps.example-editor,apps.example-notes", Out: filepath.Join(t.TempDir(), "it's a save.endstate")}
	if entries {
		writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/example-own/module.jsonc", `{"id":"apps.example-own","displayName":"example-own","sensitivity":"low","matches":{"winget":["Example.Own"]},
  "restore":[{"type":"copy","source":"./payload/apps/example-own/settings.json","target":"~/.example-own/settings.json","backup":true}]}`)
		own := t.TempDir()
		writeTree(t, own, map[string]string{"own/one": "one of the person", "own/settings.json": "settings of the person", "setup.jsonc": `{"version":1,"name":"mine","captureOs":"` + from + `","apps":[],"restore":[
  {"type":"copy","source":"./own/one","target":"~/one","backup":true},
  {"type":"copy","source":"./own/settings.json","target":"~/.example-own/settings.json","backup":true,"fromModule":"apps.example-own"}]}`})
		flags.Manifest, flags.Update = filepath.Join(own, "setup.jsonc"), true
	}
	for _, change := range change {
		change(&flags)
	}
	saved, envErr := capture(flags)
	if envErr != nil {
		t.Fatalf("capture: %+v", envErr)
	}
	setup, root := saved.Path, os.Getenv("ENDSTATE_ROOT")
	if shape != "archive" {
		unpacked, err := bundle.ExtractBundle(setup)
		if err != nil {
			t.Fatal(err)
		}
		own := filepath.Join(t.TempDir(), "unpacked") // because each case starts with an empty state folder
		if err := os.Rename(filepath.Dir(unpacked), own); err != nil {
			t.Fatal(err)
		}
		unpacked = filepath.Join(own, filepath.Base(unpacked))
		if setup = unpacked; shape == "plain" {
			setup = filepath.Join(filepath.Dir(unpacked), "my setup.jsonc")
			if err := os.Rename(unpacked, setup); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(filepath.Join(filepath.Dir(unpacked), "metadata.json"))
		}
	}
	return func() *savedBox {
		for _, folder := range []string{"state", "logs"} {
			_ = os.RemoveAll(filepath.Join(root, folder))
		}
		b := &savedBox{box: &box{nix: to == "linux", ready: true, dir: t.TempDir(), apps: map[string]string{}, broken: map[string]bool{}}, home: t.TempDir(), setup: setup}
		b.earlier = []map[string]string{{}}
		writeTree(t, b.home, map[string]string{"one": "earlier"})
		t.Setenv("HOME", b.home)
		t.Setenv("USERPROFILE", b.home)
		b.connect(false)
		return b
	}
}

// has is what a person finds on the computer: the packages, and the files with what they say.
func (b *savedBox) has(t *testing.T) (found []string) {
	t.Helper()
	for name := range b.apps {
		found = append(found, "app "+name)
	}
	for name, text := range readTree(t, b.home) {
		found = append(found, name+": "+strings.Join(strings.Fields(text), ""))
	}
	slices.Sort(found)
	return found
}

func (b *savedBox) history(t *testing.T) (runs []string) {
	t.Helper()
	all, err := provision.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range all {
		runs = append(runs, fmt.Sprint(g.Backend, " ", g.AddedRefs, " ", g.Rollback))
	}
	return runs
}

// The command that a rebuild prints for an app that waits for its first start restores the files
// of this app from the save, and no other file.
func TestThePrintedRestoreOfOneAppWritesOnlyItsFiles(t *testing.T) {
	saved := t.TempDir()
	writeTree(t, saved, map[string]string{"settings": "saved"})
	editor := &modules.Module{ID: "apps.example-editor", DisplayName: "Example Editor", Sensitivity: "low",
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: filepath.Join(saved, "settings"), Dest: "apps/example-editor/settings"}}},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/example-editor/settings", Target: "~/editor", Backup: true}}}
	setup := savedLibreOffice(t, "my computer's.endstate", editor)
	user := freshProfileOfLibreOffice(t)
	home := os.Getenv("HOME")
	withMockDriver(&mockDriver{}, func() {
		result, envErr, err := typedRun("rebuild", "--from", setup, "--confirm")
		if err != nil || envErr != nil {
			t.Fatalf("rebuild: %+v %v", envErr, err)
		}
		var printed []string
		for _, command := range printedCommands(Text(result, false)) {
			if strings.HasSuffix(command.sentence, "alone") {
				printed = shellWords(t, command.line)
			}
		}
		if len(printed) == 0 {
			t.Fatalf("no command for the app that waits:\n%s", Text(result, false))
		}
		if got := readTree(t, home)["editor"]; got != "saved" {
			t.Fatalf("the rebuild gave the other app %q", got)
		}
		writeTree(t, home, map[string]string{"editor": "of the person"})
		writeTree(t, user, map[string]string{optionsOfLibreOffice: optionsAfterFirstStart, "autotext/mytexts.bau": "preset"})
		if _, envErr, err = typedRun(printed...); err != nil || envErr != nil {
			t.Fatalf("%q: %+v %v", printed, envErr, err)
		}
	})
	if got := readTree(t, user); got["autotext/mytexts.bau"] != "saved" || got["wordbook/own.dic"] != "saved" {
		t.Errorf("the files of the app: %v", got)
	}
	if got := readTree(t, home)["editor"]; got != "of the person" {
		t.Errorf("the command for one app gave the other one %q", got)
	}
}

// What a person finds after a run, one letter each: the apps A and B, their settings files E and
// N, their preferences e and n, and the entries of the setup itself, G with a module and O with none.
// This is what the save of the example computer holds, and no run of the engine is asked for it.
func (b *savedBox) finds(letters string, carries string) (want []string) {
	app, preferences := "", "AppData/Roaming/"
	if b.nix {
		app, preferences = "example-", ".config/"
	}
	one := "one: earlier"
	for _, letter := range letters {
		if !strings.ContainsRune(carries, letter) {
			continue
		}
		switch letter {
		case 'A':
			want = append(want, "app "+app+"editor")
		case 'B':
			want = append(want, "app "+app+"notes")
		case 'E':
			want = append(want, `.example-editor/settings.json: {"file":"ofexample-editor"}`)
		case 'N':
			want = append(want, `.example-notes/settings.json: {"file":"ofexample-notes"}`)
		case 'e':
			want = append(want, preferences+`example-editor/s.json: {"tabs":true}`)
		case 'n':
			want = append(want, preferences+`example-notes/s.json: {"tabs":true}`)
		case 'G':
			want = append(want, ".example-own/settings.json: settingsoftheperson")
		case 'O':
			one = "one: oneoftheperson"
		}
	}
	want = append(want, one)
	slices.Sort(want)
	return want
}

// runs is the history of a run that made after out of before, both in the letters of finds: one
// part for the preferences and one for the apps, each only when the run changed something.
func (b *savedBox) runs(before, after, carries string) (want []string) {
	backend, app := "winget", "Example."
	if b.nix {
		backend, app = "nix", "example-"
	}
	made := func(letter string) bool {
		return strings.Contains(carries, letter) && strings.Contains(after, letter) && !strings.Contains(before, letter)
	}
	if made("e") || made("n") {
		want = append(want, "settings [] false")
	}
	var refs []string
	for _, ref := range []struct{ letter, windows, nix string }{{"A", "Editor", "editor"}, {"B", "Notes", "notes"}} {
		if name := map[bool]string{false: ref.windows, true: ref.nix}[b.nix]; made(ref.letter) {
			refs = append(refs, app+name)
		}
	}
	if len(refs) > 0 {
		want = append(want, fmt.Sprint(backend, " ", refs, " false"))
	}
	return want
}

// The sentences of the texts, and what a person finds after the command of each.
type afterSentence map[string]string

const (
	toInstall    = "To install"
	toInstallAll = "To install, and to put back the settings too"
	toDo         = "To do it"
	toRestore    = "To put back the settings too"
	toCheck      = "To check the setup"
	toUndoFiles  = "To undo the files and desktop settings that it wrote"
	toRetry      = "To try again"
	toLook       = "To see what would change"
	toReadable   = "To get the settings that do not come, as ordinary files"
	onlyApply    = "Only an apply sets the preferences, and it installs the apps too"
)

var toUndoApps = undoTitle(runtime.GOOS)

// TestThePrintedCommandsOfASaveDoWhatTheySay types what the texts print for a save of a real
// capture: as the archive, unpacked, and as a plain file beside its files.
func TestThePrintedCommandsOfASaveDoWhatTheySay(t *testing.T) {
	const everything = "ABENenGO"
	cases := []struct {
		command string // SAVE stands for the path
		broken  bool   // one app cannot be installed at first
		first   string
		then    afterSentence
	}{
		{"plan --manifest SAVE", false, "", afterSentence{toInstall: "AB", toInstallAll: everything}},
		{"plan --manifest SAVE --restore-filter apps.example-editor", false, "", afterSentence{toInstall: "AB", toInstallAll: "ABEe"}},
		{"plan --manifest SAVE --restore-filter apps.example-own", false, "", afterSentence{toInstall: "AB", toInstallAll: "ABG"}},
		{"plan --manifest SAVE --restore-filter _manifest", false, "", afterSentence{toInstall: "AB", toInstallAll: "ABO"}},
		{"plan --manifest SAVE --only example-editor", false, "", afterSentence{toInstall: "A", toInstallAll: "AEe"}},
		{"apply --manifest SAVE", false, "AB", afterSentence{toRestore: everything, toCheck: "AB", toUndoApps: ""}},
		{"apply --manifest SAVE --enable-restore", false, everything, afterSentence{toCheck: everything, toUndoApps: "ENGO", toUndoFiles: "ABen"}},
		{"apply --manifest SAVE --restore-filter apps.example-editor", false, "AB", afterSentence{toRestore: "ABEe", toCheck: "AB", toUndoApps: ""}},
		{"apply --manifest SAVE --enable-restore --restore-filter apps.example-editor", false, "ABEe", afterSentence{toCheck: "ABEe", toUndoApps: "E", toUndoFiles: "ABe"}},
		{"apply --manifest SAVE --enable-restore --restore-filter apps.example-own", false, "ABG", afterSentence{toCheck: "ABG", toUndoApps: "G", toUndoFiles: "AB"}},
		{"apply --manifest SAVE --enable-restore --restore-filter _manifest", false, "ABO", afterSentence{toCheck: "ABO", toUndoApps: "O", toUndoFiles: "AB"}},
		{"apply --manifest SAVE --dry-run", false, "", afterSentence{toDo: "AB", toRestore: everything}},
		{"apply --manifest SAVE --dry-run --enable-restore", false, "", afterSentence{toDo: everything}},
		{"apply --manifest SAVE --enable-restore", true, "AENeGO", afterSentence{toRetry: everything, toCheck: "AENeGO", toUndoApps: "ENGO", toUndoFiles: "Ae"}},
		{"rebuild --from SAVE --confirm", false, everything, afterSentence{toUndoApps: "ENGO", toUndoFiles: "ABen"}},
		{"rebuild --from SAVE --no-restore", false, "AB", afterSentence{toRestore: everything, toUndoApps: ""}},
		{"rebuild --from SAVE --dry-run", false, "", afterSentence{toDo: everything}},
		{"rebuild --from SAVE --confirm --restore-filter apps.example-editor", true, "AEe", afterSentence{toRetry: "ABEe", toUndoApps: "E", toUndoFiles: "Ae"}},
		{"verify --manifest SAVE", false, "", afterSentence{toLook: ""}},
		{"verify --manifest SAVE --no-restore", false, "", afterSentence{toLook: ""}},
		{"restore --manifest SAVE --enable-restore", false, "ENGO", afterSentence{onlyApply: everything, toUndoFiles: ""}},
		{"restore --manifest SAVE --enable-restore --dry-run", false, "", afterSentence{toDo: "ENGO", onlyApply: everything}},
		{"restore --manifest SAVE --enable-restore --restore-filter apps.example-editor", false, "E", afterSentence{onlyApply: "ABEe", toUndoFiles: ""}},
		{"restore --manifest SAVE --enable-restore --restore-filter _manifest", false, "O", afterSentence{toUndoFiles: ""}},
	}
	for _, world := range []struct{ from, to, carries string }{
		{"windows", "windows", everything}, {"linux", "linux", everything},
		{"windows", "linux", "ABen"}, // files and entries of Windows stay in the save
	} {
		for _, shape := range []string{"archive", "unpacked", "plain"} {
			t.Run(world.from+" to "+world.to+" "+shape, func(t *testing.T) {
				fresh := newSavedBox(t, world.from, world.to, shape, true)
				for _, c := range cases {
					start := func() (*savedBox, string) {
						b := fresh()
						b.broken["notes"], b.broken["example-notes"] = c.broken, c.broken
						words := strings.Fields(c.command)
						words[2] = b.setup
						result, envErr, err := typedRun(words...)
						if err != nil || envErr != nil {
							t.Fatalf("%s: %+v %v", c.command, envErr, err)
						}
						b.broken = map[string]bool{}
						return b, Text(result, false)
					}
					b, text := start()
					if got, want := b.has(t), b.finds(c.first, world.carries); !slices.Equal(got, want) {
						t.Errorf("%s\nleaves %q\nand not %q\n%s", c.command, got, want, text)
					}
					if got, want := b.history(t), b.runs("", c.first, world.carries); !slices.Equal(got, want) {
						t.Errorf("%s\nleaves the history %q\nand not %q", c.command, got, want)
					}
					var sentences []string
					for i, printed := range printedCommands(text) {
						sentences = append(sentences, printed.sentence)
						letters, known := c.then[printed.sentence]
						if printed.sentence == toReadable { // it leaves the computer as the run left it
							letters, known = c.first, world.carries != everything || c.broken
						}
						if !known {
							t.Errorf("%s: the sentence %q is new in\n%s", c.command, printed.sentence, text)
							continue
						}
						if i > 0 {
							b, text = start()
							if again := printedCommands(text); i < len(again) {
								printed = again[i] // with the ID of this run
							}
						}
						result, envErr, err := typedRun(shellWords(t, strings.ReplaceAll(printed.line, "<setup>", "SAVE"))...)
						if err != nil || envErr != nil {
							t.Errorf("%s\nthen %s: %+v %v", c.command, printed.line, envErr, err)
							continue
						}
						if printed.sentence == toUndoApps && !b.nix { // the apps of Winget stay
							for _, app := range "AB" {
								if strings.ContainsRune(c.first, app) {
									letters += string(app)
								}
							}
						}
						if got, want := b.has(t), b.finds(letters, world.carries); !slices.Equal(got, want) {
							t.Errorf("%s\nthen %s\nleaves %q\nand not %q\n%s", c.command, printed.line, got, want, Text(result, false))
						}
						history := b.runs("", c.first, world.carries)
						if printed.sentence == toUndoApps {
							var undone []string
							for _, run := range history {
								undone = append(undone, strings.Fields(run)[0]+" [] true")
							}
							if !b.nix { // nothing of the apps is undone, so one record closes the run
								undone = undone[:1]
							}
							history = append(undone, history...)
						} else if printed.sentence != toReadable {
							history = append(b.runs(c.first, letters, world.carries), history...)
						}
						if got := b.history(t); !slices.Equal(got, history) {
							t.Errorf("%s\nthen %s\nleaves the history %q\nand not %q", c.command, printed.line, got, history)
						}
						if again := Text(result, false); strings.Contains(again, "does not include this required file") || strings.Contains(again, "does not have the file") {
							t.Errorf("%s\nthen %s: a file is missing in the save\n%s", c.command, printed.line, again)
						}
					}
					for sentence, letters := range c.then {
						// Without files of this system no sentence about files comes.
						carried := strings.Map(func(letter rune) rune {
							if strings.ContainsRune(world.carries, letter) {
								return letter
							}
							return -1
						}, letters)
						about := world.carries == everything || sentence != toUndoFiles && !(sentence == toDo && carried == "") && !(sentence == toInstallAll && carried == "AB")
						if sentence == toUndoApps && !b.nix && !strings.ContainsAny(c.first, "en") {
							about = false // the run added only apps, and an undo leaves them
							if !strings.Contains(text, "An undo leaves the apps") {
								t.Errorf("%s: nothing says that the apps stay, in\n%s", c.command, text)
							}
						}
						if slices.Contains(sentences, sentence) != about {
							t.Errorf("%s: the sentence %q comes: %v, in\n%s", c.command, sentence, !about, text)
						}
					}
				}
			})
		}
	}
}

// TestThePrintedChangeOfVersionsOfASave types what the check of an archive with versions prints, and
// the apply before it, for an app that has another version: this app changes and nothing else.
func TestThePrintedChangeOfVersionsOfASave(t *testing.T) {
	b := newSavedBox(t, "windows", "windows", "archive", true, func(flags *CaptureFlags) {
		flags.Pin = true
		resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
			if name != "winget" {
				return nil, chocolatey.ErrChocolateyNotAvailable
			}
			return fakeInstalledEnumerator{packages: []driver.InstalledPackage{
				{Ref: "Example.Editor", DisplayName: "Example Editor", Version: "2", InventoryRelationshipKnown: true},
				{Ref: "Example.Notes", DisplayName: "Example Notes", Version: "1", InventoryRelationshipKnown: true}}}, nil
		}
	})()
	b.apps["editor"], b.apps["notes"] = "1", "1"
	for _, command := range [][]string{{"apply", "--enable-restore", "--manifest", b.setup}, {"verify", "--manifest", b.setup}} {
		b.apps["editor"] = "1"
		result, envErr, err := typedRun(command...)
		if envErr != nil || err != nil {
			t.Fatalf("%q: %+v %v", command, envErr, err)
		}
		text, typed := Text(result, false), false
		for _, printed := range printedCommands(text) {
			if printed.sentence != "To change the versions that differ" {
				continue
			}
			typed = true
			if result, envErr, err = typedRun(shellWords(t, printed.line)...); envErr != nil || err != nil {
				t.Fatalf("%s: %+v %v", printed.line, envErr, err)
			}
		}
		if want := map[string]string{"editor": "2", "notes": "1"}; !typed || !maps.Equal(b.apps, want) {
			t.Errorf("%q: the apps are %v and not %v after\n%s\n%s", command, b.apps, want, text, Text(result, false))
		}
		if got, want := b.has(t), b.finds("ABENenGO", "ABENenGO"); !slices.Equal(got, want) {
			t.Errorf("%q: the computer has %q and not %q", command, got, want)
		}
	}
}
