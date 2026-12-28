// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// made is a file that a person makes now with flags, and what its answer warns about, each as
// "code source:ref".
func (c *pc) made(flags CaptureFlags) (string, []string) {
	c.Helper()
	path, result := seenCapture(c.T, flags)
	path = captureOutputPathForTest(path)
	at := bundle.AppChanges{Record: map[string]json.RawMessage{"captured": json.RawMessage(fmt.Sprintf("%q", c.now.Format(time.RFC3339)))}}
	if err := bundle.ReplaceApps(path, path, at); err != nil {
		c.Fatal(err)
	}
	var warnings []string
	for _, warning := range result.Warnings {
		warnings = append(warnings, warning.Code+" "+warning.Source+":"+warning.Ref)
	}
	slices.Sort(warnings)
	return path, warnings
}

// madeNow is a file that a person makes now: a new one, or their own file mine brought up to date.
func (c *pc) madeNow(mine string, leaveOut ...string) string {
	c.Helper()
	flags := CaptureFlags{Exclude: strings.Join(leaveOut, ",")}
	if mine != "" {
		flags.Update, flags.Manifest = true, mine
	}
	path, _ := c.made(flags)
	return path
}

// saveByHand is a person who makes such a file and keeps it. It gives the file and the answer.
func (c *pc) saveByHand(mine string, leaveOut ...string) (string, KeptFile) {
	c.Helper()
	path := c.madeNow(mine, leaveOut...)
	kept := c.keep(path)
	c.later()
	return path, kept
}

// updateNow updates the save that counts, as the person would do it now. It gives the file that the
// person can keep, the save and what the answer warns about.
func (c *pc) updateNow(leaveOut ...string) (string, *manifest.Manifest, []string) {
	c.Helper()
	path, warnings := c.made(CaptureFlags{Update: true, Manifest: c.list().CompareWith.File, Exclude: strings.Join(leaveOut, ",")})
	save, err := manifest.LoadManifestOrBundle(path)
	if err != nil {
		c.Fatal(err)
	}
	return path, save, warnings
}

// leftOutLines gives each entry that a save leaves out, with its earlier names.
func leftOutLines(save *manifest.Manifest) (lines []string) {
	for _, entry := range save.LeftOut {
		lines = append(lines, choiceText(entry))
	}
	slices.Sort(lines)
	return lines
}

// notSavedLines gives the apps that the answer of a save by hand names as waiting, each as
// "reason: change source ref from > to".
func notSavedLines(kept KeptFile) (lines []string) {
	for _, row := range kept.NotSaved {
		lines = append(lines, row.Reason+": "+changeLines([]saves.Change{row.Change})[0])
	}
	slices.Sort(lines)
	return lines
}

// waitingRecord gives the apps that a save has waiting, each with the left-out entry that it can be.
func waitingRecord(save *manifest.Manifest) (lines []string) {
	for _, w := range waitingOf(save) {
		app := w.asWaiting().App
		lines = append(lines, app.Source+":"+app.Ref+" can be "+choiceText(w.MayBe))
	}
	slices.Sort(lines)
	return lines
}

// idOf gives the ID that save has for the app with the Windows reference ref.
func idOf(save *manifest.Manifest, ref string) string {
	for _, app := range save.Apps {
		if app.Refs["windows"] == ref {
			return app.ID
		}
	}
	return ""
}

func hasWord(lines []string, word string) bool {
	return slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(strings.ToLower(line), strings.ToLower(word)) })
}

// changed says that a look changed an app of the save. A look that reads a source for the first time makes a
// save too, which only loses the mark of that source.
func changed(result SavesRefresh) bool { return result.Save != nil && len(result.Save.Changes) > 0 }

// warnedOf says that one of warnings has code and names ref.
func warnedOf(warnings []string, code, ref string) bool {
	return slices.ContainsFunc(warnings, func(line string) bool { return strings.HasPrefix(line, code+" ") && strings.Contains(line, ref) })
}

// versionOf gives the members version and form of the text of a save, which an engine reads first.
func versionOf(t *testing.T, path string) string {
	t.Helper()
	text, err := manifest.ReadBundleManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	var written map[string]any
	if err := json.Unmarshal(manifest.StripJsoncComments(text), &written); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(written["version"], written["form"])
}

// toolVersion is one version of a program whose versions install side by side, each with a package and an
// uninstall entry of its own.
func toolVersion(version, key string) *pcApp {
	app := winApp("winget", "Tool", version+".0")
	app.ref, app.name, app.key = "Example.Tool."+version, "Example Tool "+version+".0", key
	return app
}

func storeApp() *pcApp {
	app := winApp("msstore", "Player", "5")
	app.key, app.publisher = "", ""
	return app
}

// withoutChocolateyRecords gives each Chocolatey package a record that nobody can read: no capture knows
// which uninstall entries it has. It counts from the computer that the test has by then.
func withoutChocolateyRecords(t *testing.T) {
	t.Helper()
	packages := enumerateCapturePackagesFn
	enumerateCapturePackagesFn = func(flags CaptureFlags) ([]enumeratedCapturePackage, []CommandWarning, *envelope.Error) {
		found, warnings, err := packages(flags)
		for i := range found {
			if found[i].Driver == "chocolatey" {
				found[i].Package.InventoryRelationshipKnown, found[i].Package.InventoryLocalIdentifiers = false, nil
			}
		}
		return found, warnings, err
	}
	t.Cleanup(func() { enumerateCapturePackagesFn = packages })
}

// toolWorld is a computer with the older version of the tool in its first save by hand. first runs on
// the computer before that save.
func toolWorld(t *testing.T, first ...func()) (c *pc, older, newer *pcApp, rest []*pcApp) {
	t.Helper()
	older, newer = toolVersion("3.11", "T311"), toolVersion("3.12", "T312")
	rest = []*pcApp{winApp("chocolatey", "Paint", "3.1"), storeApp()}
	c = newPC(t, append(slices.Clone(rest), older)...)
	for _, set := range first {
		set()
	}
	c.saveByHand("")
	c.wantApps("the first save", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5", "winget Example.Tool.3.11 3.11.0")
	return c, older, newer, rest
}

// toolWaits is the record of a save in which the older version waits.
const toolWaits = "winget:Example.Tool.3.11 can be uninstall_list:T312"

// notLeftOut says that save leaves out the newer version alone: nobody took the older one out.
func notLeftOut(t *testing.T, what string, save *manifest.Manifest) {
	t.Helper()
	if out := leftOutLines(save); !hasWord(out, "T312") && !hasWord(out, "3.12") || hasWord(out, "3.11") || hasWord(out, "T311") {
		t.Errorf("%s leaves out %q, want the newer one alone", what, out)
	}
}

// holdOf gives the version that save holds the app with the Windows reference ref at.
func holdOf(save *manifest.Manifest, ref string) string {
	for _, app := range save.Apps {
		if app.Refs["windows"] == ref {
			return app.Version
		}
	}
	return ""
}

// toolRow is the row that names the older version of the tool while it waits.
func toolRow() saves.Change {
	return saves.Change{Source: "winget", Ref: "Example.Tool.3.11", Name: "Example Tool 3.11.0", Key: "T312", Publisher: "Tool Ltd", Title: "example tool", Change: "may_be_left_out", From: "3.11.0"}
}

// A program can lose its uninstall entry and have one under another key: it updated itself, as far as a
// name can say. The person leaves that entry out while the source of the saved app gives no answer. Nobody
// can say that the app is that entry, and the person did not name the app. So it waits: it is in neither
// list, the answer and the history name it, and the save still knows it.
func TestAnAppWaitsWithTheEntryThatThePersonLeftOut(t *testing.T) {
	mixer := winApp("chocolatey", "Mixer", "1")
	c := newPC(t, mixer, winApp("winget", "Notes", "1"))
	c.saveByHand("")
	mixer.key, mixer.version = "NewMixer", "2"
	c.fails["chocolatey"] = errors.New("no answer")
	path, kept := c.saveByHand("", "uninstall_list:NewMixer")

	row := saves.Change{Source: "chocolatey", Ref: "example-mixer", Name: "Example Mixer", Key: "NewMixer", Publisher: "Mixer Ltd", Title: "example mixer", Change: "may_be_left_out", From: "1"}
	want := []NotSavedApp{{row, "may_be_left_out"}}
	if !reflect.DeepEqual(kept.NotSaved, want) {
		t.Errorf("notSaved = %+v\nwant       %+v", kept.NotSaved, want)
	}
	if n := kept.NotChecked; n == nil || len(n.Apps)+len(n.NotKept) > 0 || !reflect.DeepEqual(n.Sources, []NotCheckedSource{{"chocolatey"}}) {
		t.Errorf("notChecked = %+v, want only the source", n)
	}
	const waits = "chocolatey:example-mixer can be uninstall_list:NewMixer"
	c.wantApps("the kept save", c.has(), "winget Example.Notes 1")
	c.wantLines("leftOut", leftOutLines(c.newest()), "uninstall_list:NewMixer")
	c.wantLines("waiting", waitingRecord(c.newest()), waits)
	if newest := c.list().History[0]; !reflect.DeepEqual(newest.Changes, []saves.Change{row}) || newest.CanUndo {
		t.Errorf("the history has %+v, to undo: %v", newest.Changes, newest.CanUndo)
	}
	if again := c.keep(path); !reflect.DeepEqual(again.NotSaved, want) {
		t.Errorf("the same file again names %+v", again.NotSaved)
	}

	// A look while Chocolatey is silent, and one after it answers: its package has the entry that the
	// person left out, so it is that one. A look takes nothing from the save for that.
	c.switchOn(true)
	for _, silent := range []bool{true, false} {
		if !silent {
			clear(c.fails)
		}
		result := c.refresh(SavesFlags{})
		// A silent source loses no mark, so there is not even a save without a change.
		if changed(result) || silent && result.Save != nil || len(result.NotSaved) > 0 {
			t.Errorf("Chocolatey silent %v: a look saved %+v and leaves %q waiting", silent, result.Save, waitingLines(result))
		}
		c.wantApps("the save after a look", c.has(), "winget Example.Notes 1")
		c.wantLines("leftOut after a look", leftOutLines(c.newest()), "uninstall_list:NewMixer")
	}
	// An update finds the package under the key that the person left out. It is left out then, with its
	// own name, and waits no longer.
	file, next, warnings := c.updateNow()
	c.wantApps("an update of the save", appLines(next), "winget Example.Notes 1")
	if out := leftOutLines(next); len(out) != 1 || !hasWord(out, "NewMixer") || !hasWord(out, "chocolatey:example-mixer") {
		t.Errorf("an update of the save leaves out %q; warnings %q", out, warnings)
	}
	c.wantLines("waiting in the update", waitingRecord(next))
	if kept := c.keep(file); len(kept.NotSaved) > 0 {
		t.Errorf("the update names %q as waiting", notSavedLines(kept))
	}
	c.wantApps("the save with the update", c.has(), "winget Example.Notes 1")
	c.wantLines("waiting with the update", waitingRecord(c.newest()))
}

// Nobody took the older version out. The person left out the entry of the newer one alone, while Winget
// gave no answer and no entry had the key of the older one. The older one then waits: nobody can say that
// it is not that entry. It is in the save again, with the ID that it had, once every source answers.
func TestAnAppThatNobodyTookOutWaitsAndComesBack(t *testing.T) {
	for name, world := range map[string]struct {
		blind bool // Chocolatey has a package without a readable record
		renew bool // the older one has a new key, and stands beside the newer one
		part  bool // Windows gives a part of the uninstall list, and both stand side by side
		gone  bool // the newer one replaced it, and the person installs it again later
	}{
		"a package without a readable record": {blind: true, renew: true},
		"a part of the uninstall list":        {part: true},
		"installed again after an update":     {gone: true},
	} {
		for _, by := range []string{"an update", "a look"} {
			t.Run(name+", back by "+by, func(t *testing.T) {
				var first []func()
				if world.blind {
					first = append(first, func() { withoutChocolateyRecords(t) })
				}
				c, older, newer, rest := toolWorld(t, first...)
				id := idOf(c.newest(), "Example.Tool.3.11")

				c.apps, c.fails["winget"] = append(slices.Clone(rest), older, newer), errors.New("no answer")
				whole, back := readARPInventoryFn, "winget Example.Tool.3.11 3.11.0"
				t.Cleanup(func() { readARPInventoryFn = whole })
				switch {
				case world.renew:
					older.key, older.name, older.version = "T311b", "Example Tool 3.11.1", "3.11.1"
					back = "winget Example.Tool.3.11 3.11.1"
				case world.part:
					c.fails["uninstall_list"] = errors.New("a part")
					readARPInventoryFn = func() []arp.Entry {
						return slices.DeleteFunc(whole(), func(e arp.Entry) bool { return e.Key == "T311" })
					}
				case world.gone:
					c.apps = append(slices.Clone(rest), newer)
				}
				_, kept := c.saveByHand("", "uninstall_list:T312")
				if want := []NotSavedApp{{toolRow(), "may_be_left_out"}}; !reflect.DeepEqual(kept.NotSaved, want) {
					t.Errorf("notSaved = %+v\nwant       %+v", kept.NotSaved, want)
				}
				if n := kept.NotChecked; n == nil || len(n.Apps) > 0 {
					t.Errorf("notChecked = %+v, want no app from the save before", n)
				}
				c.wantApps("the kept save", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5")
				c.wantLines("leftOut", leftOutLines(c.newest()), "uninstall_list:T312")
				c.wantLines("waiting", waitingRecord(c.newest()), toolWaits)
				if got := versionOf(t, c.list().Newest.File); got != "3 1" {
					t.Errorf("the save with the app that waits has version and form %s, want 3 1: an engine before this one must refuse it", got)
				}

				clear(c.fails)
				readARPInventoryFn = whole
				if world.gone {
					c.apps = append(slices.Clone(rest), newer, older)
				}
				if by == "an update" {
					file, next, warnings := c.updateNow()
					if got := appLines(next); !slices.Contains(got, back) || hasWord(got, "3.12") {
						t.Errorf("an update of the save has %q, want %s and not the newer one; warnings %q", got, back, warnings)
					}
					notLeftOut(t, "an update of the save", next)
					c.wantLines("waiting in the update", waitingRecord(next))
					if got := idOf(next, "Example.Tool.3.11"); got != id {
						t.Errorf("the app is back as %q, and it was %q", got, id)
					}
					if kept := c.keep(file); len(kept.NotSaved) > 0 {
						t.Errorf("the update names %q as waiting", notSavedLines(kept))
					}
				} else {
					c.switchOn(true)
					result := c.refresh(SavesFlags{})
					if result.Save == nil {
						t.Fatalf("the look saved nothing: %q waits", waitingLines(result))
					}
					c.wantLines("the changes of the look", changeLines(result.Save.Changes), "new winget Example.Tool.3.11 > "+strings.TrimPrefix(back, "winget Example.Tool.3.11 "))
				}
				if got := c.has(); !slices.Contains(got, back) || hasWord(got, "3.12") {
					t.Errorf("the save has %q, want %s and not the newer one", got, back)
				}
				notLeftOut(t, "the save", c.newest())
				c.wantLines("waiting at the end", waitingRecord(c.newest()))
				if got := idOf(c.newest(), "Example.Tool.3.11"); got != id {
					t.Errorf("the app is back as %q, and it was %q", got, id)
				}
				if got := versionOf(t, c.list().Newest.File); got != "3 1" {
					t.Errorf("no app waits any more, the newer one is still left out, and the save has version and form %s, want 3 1", got)
				}
			})
		}
	}
}

// The older version waits, and then the entry that the person left out is no longer there: the newer
// version went, or has another key. Only a likeness is left between the older one and that entry. A
// likeness never puts an app into leftOut, so the older one goes on waiting and each answer names it, until
// the person makes a new save by hand.
func TestAWaitingAppIsNeverLeftOutByALikeness(t *testing.T) {
	for name, change := range map[string]func(c *pc, older, newer *pcApp, rest []*pcApp){
		"the entry is gone": func(c *pc, older, newer *pcApp, rest []*pcApp) {
			c.apps = append(slices.Clone(rest), older)
		},
		"the entry has a new key": func(c *pc, older, newer *pcApp, rest []*pcApp) {
			newer.key = "T312b"
			c.apps = append(slices.Clone(rest), older, newer)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, older, newer, rest := toolWorld(t)
			c.apps, c.fails["winget"] = append(slices.Clone(rest), newer), errors.New("no answer")
			mine, _ := c.saveByHand("", "uninstall_list:T312")
			c.wantLines("waiting", waitingRecord(c.newest()), toolWaits)
			clear(c.fails)
			change(c, older, newer, rest)

			without := func(what string, save *manifest.Manifest) {
				t.Helper()
				if got, out := appLines(save), leftOutLines(save); hasWord(got, "3.11") || hasWord(out, "3.11") || hasWord(out, "T311") {
					t.Errorf("%s has %q and leaves out %q, want the older one in neither", what, got, out)
				}
				c.wantLines("waiting in "+what, waitingRecord(save), toolWaits)
			}
			file, next, warnings := c.updateNow()
			without("an update of the save", next)
			if !warnedOf(warnings, "uncertain_match_left_out", "Example.Tool.3.11") {
				t.Errorf("the update warns %q, want a word about the older one", warnings)
			}
			c.switchOn(true)
			result := c.refresh(SavesFlags{})
			if lines := waitingLines(result); changed(result) || !hasWord(lines, "may_be_left_out: new winget Example.Tool.3.11") {
				t.Errorf("a look saved %+v and leaves %q waiting, want the older one as may_be_left_out", result.Save, lines)
			}
			without("the save after a look", c.newest())
			kept := c.keep(file)
			c.later()
			if !reflect.DeepEqual(kept.NotSaved, []NotSavedApp{{toolRow(), "may_be_left_out"}}) {
				t.Errorf("the kept update names %+v, want the older one", kept.NotSaved)
			}
			without("the save with the update", c.newest())

			// Their own file does not say that the app waits. Its update can give the older one the entry that
			// went, as the only app like it. Kept, it leaves the older one where it is all the same.
			own, _ := c.made(CaptureFlags{Update: true, Manifest: mine})
			if theirs, err := manifest.LoadManifestOrBundle(own); err != nil {
				t.Fatal(err)
			} else {
				t.Logf("their own file leaves out %q and has %q", leftOutLines(theirs), appLines(theirs))
			}
			kept = c.keep(own)
			c.later()
			if !reflect.DeepEqual(kept.NotSaved, []NotSavedApp{{toolRow(), "may_be_left_out"}}) {
				t.Errorf("their own file, kept, names %+v, want the older one", kept.NotSaved)
			}
			without("the save from their own file", c.newest())
			if out := leftOutLines(c.newest()); !reflect.DeepEqual(out, []string{"uninstall_list:T312"}) {
				t.Errorf("the save from their own file leaves out %q, want the entry of the person alone", out)
			}

			// The person decides with a new save by hand: what it has is saved.
			_, kept = c.saveByHand("")
			if got := c.has(); !slices.Contains(got, "winget Example.Tool.3.11 3.11.0") || len(kept.NotSaved) > 0 {
				t.Errorf("a new save by hand has %q and names %q as waiting", got, notSavedLines(kept))
			}
			c.wantLines("waiting after the new save", waitingRecord(c.newest()))
			if out := leftOutLines(c.newest()); hasWord(out, "3.11") || hasWord(out, "T311") {
				t.Errorf("the new save leaves out %q", out)
			}
		})
	}
}

// The person names an app that waits with --exclude: it is left out, and waits no longer. Their own file
// does not say that the app waits, and an update of it leaves the app out in an entry of its own.
func TestThePersonLeavesOutAnAppThatWaits(t *testing.T) {
	for _, tt := range []struct {
		name      string
		own, gone bool
	}{
		{"in an update of the save", false, false},
		{"in an update of the save, after the entry went", false, true},
		{"in their own file", true, false},
		{"in their own file, after the entry went", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, older, newer, rest := toolWorld(t)
			c.apps, c.fails["winget"] = append(slices.Clone(rest), newer), errors.New("no answer")
			mine, _ := c.saveByHand("", "uninstall_list:T312")
			c.wantLines("waiting", waitingRecord(c.newest()), toolWaits)
			clear(c.fails)
			c.apps = append(slices.Clone(rest), older)
			if !tt.gone {
				c.apps = append(c.apps, newer)
			}

			var file string
			var warnings []string
			if tt.own {
				file, warnings = c.made(CaptureFlags{Update: true, Manifest: mine, Exclude: "winget:Example.Tool.3.11"})
			} else {
				file, _, warnings = c.updateNow("winget:Example.Tool.3.11")
			}
			kept := c.keep(file)
			c.later()
			save := c.newest()
			out, waiting := leftOutLines(save), waitingRecord(save)
			t.Logf("EXCLUDED | %s | leftOut %q | waiting %q | apps %q | warnings %q | notSaved %q", tt.name, out, waiting, appLines(save), warnings, notSavedLines(kept))
			if hasWord(appLines(save), "Example.Tool.3.11") {
				t.Errorf("the save has %q, and the person left the older one out", appLines(save))
			}
			if !hasWord(out, "T312") {
				t.Errorf("leftOut = %q, want the entry that the person left out first", out)
			}
			if !hasWord(out, "winget:Example.Tool.3.11") || len(waiting) > 0 {
				t.Errorf("leftOut = %q and waiting = %q, want the older one left out, and nothing that waits", out, waiting)
			}
		})
	}
}

// While Winget gave no answer, one version of a tool went and the next one came, and the daily look
// followed the saved app to the one entry with its name. That key is what a look concluded while a source
// was silent. The person then leaves that entry out, with Winget silent still: the saved app waits, and is
// not left out. It is back once the older version is installed again and Winget answers.
func TestAKeyThatASilentLookGaveLeavesNoAppOut(t *testing.T) {
	for _, by := range []string{"an update", "a look"} {
		t.Run("back by "+by, func(t *testing.T) {
			c, older, newer, rest := toolWorld(t)
			id := idOf(c.newest(), "Example.Tool.3.11")
			c.switchOn(true)
			c.apps = append(slices.Clone(rest), newer)
			c.local()
			c.wantApps("the save after the daily look", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5", "winget Example.Tool.3.11 3.12.0")

			c.fails["winget"] = errors.New("no answer")
			_, kept := c.saveByHand("", "uninstall_list:T312")
			if lines := notSavedLines(kept); len(lines) != 1 || !hasWord(lines, "may_be_left_out: may_be_left_out winget Example.Tool.3.11") {
				t.Errorf("notSaved = %q, want the saved app", lines)
			}
			c.wantApps("the kept save", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5")
			c.wantLines("leftOut", leftOutLines(c.newest()), "uninstall_list:T312")
			c.wantLines("waiting", waitingRecord(c.newest()), toolWaits)

			clear(c.fails)
			c.apps = append(slices.Clone(rest), newer, older)
			if by == "an update" {
				file, next, warnings := c.updateNow()
				if got := appLines(next); !slices.Contains(got, "winget Example.Tool.3.11 3.11.0") || hasWord(got, "3.12") {
					t.Errorf("an update of the save has %q; warnings %q", got, warnings)
				}
				c.keep(file)
			} else if result := c.refresh(SavesFlags{}); result.Save == nil {
				t.Fatalf("the look saved nothing: %q waits", waitingLines(result))
			}
			if got := c.has(); !slices.Contains(got, "winget Example.Tool.3.11 3.11.0") || hasWord(got, "3.12") {
				t.Errorf("the save has %q, want the older one and not the newer one", got)
			}
			notLeftOut(t, "the save", c.newest())
			c.wantLines("waiting at the end", waitingRecord(c.newest()))
			if got := idOf(c.newest(), "Example.Tool.3.11"); got != id {
				t.Errorf("the app is back as %q, and it was %q", got, id)
			}
		})
	}
}

// A save can name a package with the entry of another one: a look followed it there while its source was
// silent. The engine does not put that right by itself. When the person then leaves out the package that
// has the entry, the saved app leaves with it, and the answer names it.
func TestASavedAppThatLeavesWithAnExcludedPackageIsNamed(t *testing.T) {
	c, older, newer, rest := toolWorld(t)
	c.switchOn(true)
	c.apps = append(slices.Clone(rest), newer)
	c.local()
	c.wantApps("the save after the daily look", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5", "winget Example.Tool.3.11 3.12.0")

	// Winget answers. The save keeps the name of the older package: that is the limit.
	if result := c.refresh(SavesFlags{}); result.Save != nil {
		t.Errorf("a look saved %q, and %q waits", changeLines(result.Save.Changes), waitingLines(result))
	} else {
		t.Logf("after Winget answers the look leaves %q waiting", waitingLines(result))
	}
	c.wantApps("the save after Winget answers", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5", "winget Example.Tool.3.11 3.12.0")

	file, next, warnings := c.updateNow("winget:Example.Tool.3.12")
	t.Logf("the update has %q, leaves out %q and warns %q", appLines(next), leftOutLines(next), warnings)
	if got := appLines(next); hasWord(got, "Example.Tool") {
		t.Errorf("the update has %q, want no tool: the person left out the package that has its entry", got)
	}
	if !hasWord(leftOutLines(next), "winget:Example.Tool.3.12") {
		t.Errorf("the update leaves out %q, want the package that the person named", leftOutLines(next))
	}
	if hasWord(leftOutLines(next), "Example.Tool.3.11") && !hasWord(warnings, "Example.Tool.3.11") {
		t.Errorf("the update leaves out %q and warns %q: nothing names the saved app", leftOutLines(next), warnings)
	}
	c.keep(file)
	c.later()
	c.apps = append(slices.Clone(rest), newer, older)
	result := c.refresh(SavesFlags{})
	t.Logf("with the older one installed again: the save has %q, leaves out %q, the look saved %v and leaves %q waiting", c.has(), leftOutLines(c.newest()), result.Save != nil, waitingLines(result))
}

// An app that waits loses nothing. The answer names its settings with the save that has them, that save
// keeps its files for as long as the app waits, and the app is back with the version that it was held at.
func TestAWaitingAppKeepsItsSettingsAndItsHold(t *testing.T) {
	t.Run("settings", func(t *testing.T) {
		c := newSavesComputer(t, "windows")
		tool, chess := wingetApp("Tool", "tool1", "1"), listedApp("chess", "Example Chess 1.0", "chess", "1.0")
		first := c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{tool, chess}}, map[string]string{"apps.tool": "one"}))
		next := manifest.LeftOutApp{Source: "uninstall_list", Ref: "tool2", Name: "Example Tool", Publisher: "Example", Version: "2"}
		for hour := 1; hour < 8; hour++ {
			kept := c.keep(c.file(fmt.Sprint("later ", hour), hour, saveContent{ReadSources: []string{"chocolatey", "msstore", "uninstall_list"}, Apps: []manifest.App{chess}, LeftOut: []manifest.LeftOutApp{next}}, nil))
			if lines := notSavedLines(kept); len(lines) != 1 || !hasWord(lines, "may_be_left_out: may_be_left_out winget Example.Tool 1 > 2") {
				t.Errorf("save %d: notSaved = %q, want the tool", hour, lines)
			}
			var settings []string
			if kept.NotChecked != nil {
				for _, one := range kept.NotChecked.Settings {
					settings = append(settings, one.Module+" in "+one.SavedIn)
				}
			}
			if want := []string{"apps.tool in " + first.ID}; !slices.Equal(settings, want) {
				t.Errorf("save %d: the settings that nobody checked are %q, want %q", hour, settings, want)
			}
		}
		list, err := keptSavesFn().Read()
		if err != nil {
			t.Fatal(err)
		}
		var files []string
		for _, save := range list.Saves {
			if save.File == nil {
				continue
			}
			if kept, err := readKept(keptSavesFn(), save); err == nil && slices.Contains(kept.completeModules(), "apps.tool") {
				files = append(files, save.ID)
			}
		}
		if !slices.Contains(files, first.ID) {
			t.Errorf("the saves with the settings of the tool and their files are %q, want %s among them", files, first.ID)
		}
	})

	for _, by := range []string{"an update", "a look"} {
		t.Run("hold, back by "+by, func(t *testing.T) {
			older, newer := toolVersion("3.11", "T311"), toolVersion("3.12", "T312")
			paint, player := winApp("chocolatey", "Paint", "3.1"), storeApp()
			c := newPC(t, paint, player, older)
			c.byHand(func(save *manifest.Manifest) {
				for i := range save.Apps {
					if save.Apps[i].Refs["windows"] == older.ref {
						save.Apps[i].Version = "3.11.0"
					}
				}
			})
			if hold := holdOf(c.newest(), older.ref); hold != "3.11.0" {
				t.Fatalf("the first save holds the tool at %q", hold)
			}
			c.apps = []*pcApp{paint, player, older, newer}
			c.fails["winget"], c.fails["uninstall_list"] = errors.New("no answer"), errors.New("a part")
			whole := readARPInventoryFn
			t.Cleanup(func() { readARPInventoryFn = whole })
			readARPInventoryFn = func() []arp.Entry {
				return slices.DeleteFunc(whole(), func(e arp.Entry) bool { return e.Key == "T311" })
			}
			c.saveByHand("", "uninstall_list:T312")
			c.wantLines("waiting", waitingRecord(c.newest()), toolWaits)
			readARPInventoryFn = whole
			clear(c.fails)
			if by == "an update" {
				file, next, _ := c.updateNow()
				if hold := holdOf(next, older.ref); hold != "3.11.0" {
					t.Errorf("the update holds the tool at %q, want 3.11.0; it has %q", hold, appLines(next))
				}
				c.keep(file)
			} else {
				c.switchOn(true)
				if result := c.refresh(SavesFlags{}); result.Save == nil {
					t.Fatalf("the look saved nothing: %q waits", waitingLines(result))
				}
			}
			if hold := holdOf(c.newest(), older.ref); hold != "3.11.0" {
				t.Errorf("the save holds the tool at %q, want 3.11.0; it has %q", hold, c.has())
			}
		})
	}
}

// A look brings a waiting app back, and the person undoes that save. The answer of the undo names the app
// as one that waits again, and the next look says why it does not save it again.
func TestAnUndoNamesTheAppThatCameBack(t *testing.T) {
	c, older, newer, rest := toolWorld(t)
	c.apps, c.fails["winget"] = append(slices.Clone(rest), newer), errors.New("no answer")
	c.saveByHand("", "uninstall_list:T312")
	clear(c.fails)
	c.apps = append(slices.Clone(rest), newer, older)
	c.switchOn(true)
	look := c.refresh(SavesFlags{})
	if look.Save == nil || !look.Save.CanUndo {
		t.Fatalf("the look saved %+v: %q waits", look.Save, waitingLines(look))
	}
	answer, err := RunSaves(SavesFlags{Subcommand: "undo", ID: look.Save.ID})
	if err != nil {
		t.Fatalf("undo: %+v", err)
	}
	c.later()
	// The app is not gone and nobody left it out: it waits again, and the row says so.
	if rows := changeLines(answer.(*SavesUndo).Changes); len(rows) != 1 || !strings.HasPrefix(rows[0], "may_be_left_out winget Example.Tool.3.11 3.11.0 >") {
		t.Errorf("the undo names %q, want the tool as one that may be left out", rows)
	}
	c.wantApps("the save after the undo", c.has(), "chocolatey example-paint 3.1", "msstore Example.Player 5")
	c.wantLines("the waiting record after the undo", waitingRecord(c.newest()), toolWaits)
	notLeftOut(t, "the save after the undo", c.newest())
	result := c.refresh(SavesFlags{})
	if lines := waitingLines(result); changed(result) || !hasWord(lines, "undone: new winget Example.Tool.3.11") {
		t.Errorf("the next look saved %+v and leaves %q waiting, want the tool as undone", result.Save, lines)
	}
}

// A program got a new uninstall key after the save that the person brings up to date. They leave it out
// there while its source gives no answer, so the file names it under the older key only. The kept save
// does not have it under the newer one.
func TestALeftOutAppWithANewerKeyIsNotInTheSaveToo(t *testing.T) {
	for _, source := range []string{"chocolatey", "winget"} {
		for name, shape := range map[string]struct{ part, entry bool }{
			"by its package": {},
			"by its package, with a part of the list": {part: true},
			"by its entry": {entry: true},
		} {
			t.Run(source+" "+name, func(t *testing.T) {
				mixer := winApp(source, "Mixer", "1.0")
				c := newPC(t, winApp("uninstall_list", "Chess", "3.1"), storeApp(), mixer)
				if shape.entry { // the file of the person has it as an entry of the uninstall list
					c.fails[source] = errors.New("no answer")
				}
				mine, _ := c.saveByHand("")
				clear(c.fails)
				c.switchOn(true)
				if shape.entry {
					c.refresh(SavesFlags{})
				}
				mixer.key, mixer.version = "NewMixer", "2.0"
				c.refresh(SavesFlags{})
				if got := c.has(); !hasWord(got, "mixer") || !hasWord(got, "2.0") {
					t.Fatalf("the save has %q before the person leaves the mixer out", got)
				}

				c.fails[source] = errors.New("no answer")
				whole, leave := readARPInventoryFn, source+":"+mixer.ref
				t.Cleanup(func() { readARPInventoryFn = whole })
				if shape.part {
					c.fails["uninstall_list"] = errors.New("a part")
					readARPInventoryFn = func() []arp.Entry {
						return slices.DeleteFunc(whole(), func(e arp.Entry) bool { return e.Key == "NewMixer" })
					}
				}
				if shape.entry {
					leave = "uninstall_list:ExampleMixer"
				}
				_, kept := c.saveByHand(mine, leave)
				readARPInventoryFn = whole
				// A silent source leaves each entry of the list without an owner, so the file has the
				// older key alone. The person left out an entry, and only that source knows which package
				// has it now. The package waits then, and the answer names it.
				var waits []string
				if shape.entry {
					waits = []string{"may_be_left_out: may_be_left_out " + source + " " + mixer.ref + " 2.0 >"}
				}
				c.wantLines("notSaved", notSavedLines(kept), waits...)
				if got, out := c.has(), leftOutLines(c.newest()); hasWord(got, "mixer") || !hasWord(out, "mixer") {
					t.Errorf("the kept save has %q and leaves out %q; notSaved %q, notChecked %+v", got, out, notSavedLines(kept), kept.NotChecked)
				}
				clear(c.fails)
				_, next, warnings := c.updateNow()
				if got, out := appLines(next), leftOutLines(next); hasWord(got, "mixer") || !hasWord(out, "mixer") {
					t.Errorf("an update of the save has %q and leaves out %q; warnings %q", got, out, warnings)
				}
				result := c.refresh(SavesFlags{})
				if got := c.has(); hasWord(got, "mixer") {
					t.Errorf("the save has %q after a look; waiting: %q", got, waitingLines(result))
				}
				if len(waits) > 0 && source == "winget" && (!hasWord(warnings, "Example.Mixer") || !hasWord(waitingLines(result), "Example.Mixer")) {
					t.Errorf("the update warns %q and the look leaves %q waiting, want both to name the mixer", warnings, waitingLines(result))
				}
				if len(waits) > 0 {
					t.Logf("once %s answers: the update warns %q, the look leaves %q waiting, the save has waiting %q", source, warnings, waitingLines(result), waitingRecord(c.newest()))
				}
			})
		}
	}
}

// The person undoes two saves of one app, one after the other. A file that they made between the two undos
// answers the first one only.
func TestAFileFromBetweenTwoUndosDoesNotAnswerTheSecond(t *testing.T) {
	paint := winApp("winget", "Paint", "3.1")
	c := newPC(t, paint, winApp("winget", "Notes", "2.5"))
	c.saveByHand("")
	c.switchOn(true)
	undo := func(id string) time.Time {
		t.Helper()
		at := c.now
		if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: id}); err != nil {
			t.Fatalf("undo: %+v", err)
		}
		c.later()
		return at
	}
	paint.version = "3.2"
	first := c.refresh(SavesFlags{}).Save
	paint.version = "3.3"
	second := c.refresh(SavesFlags{}).Save
	if first == nil || second == nil {
		t.Fatalf("the looks saved %+v and %+v", first, second)
	}
	undo(second.ID)
	between := c.madeNow("")
	c.later()
	at := undo(first.ID)
	c.wantApps("the save after both undos", c.has(), "winget Example.Notes 2.5", "winget Example.Paint 3.1")
	c.keep(between)
	c.later()
	c.wantApps("the save with the file", c.has(), "winget Example.Notes 2.5", "winget Example.Paint 3.3")

	paint.version = "3.4"
	result := c.refresh(SavesFlags{})
	c.wantLines("notSaved", waitingLines(result), "undone: moved winget Example.Paint 3.3 > 3.4")
	if len(result.NotSaved) == 1 && !result.NotSaved[0].Since.Equal(at) {
		t.Errorf("it waits since %v, want %v", result.NotSaved[0].Since, at)
	}
	c.wantApps("the save after a look", c.has(), "winget Example.Notes 2.5", "winget Example.Paint 3.3")
}

// A row that names a waiting app shows no address that holds a login, in whichever field it stands. An app
// whose own address holds one does not wait: the save would keep the login. It is named without it.
func TestAWaitingAppIsNamedWithoutAnAddressWithALogin(t *testing.T) {
	all := func(row saves.Change) string {
		return strings.Join([]string{row.Source, row.Ref, row.Name, row.Key, row.Publisher, row.Title, row.From, row.To}, " ")
	}
	for what, next := range map[string]manifest.LeftOutApp{
		"publisher": {Source: "uninstall_list", Ref: "tool2", Name: "Example Tool", Publisher: addressWithLogin, Version: "2"},
		"version":   {Source: "uninstall_list", Ref: "tool2", Name: "Example Tool", Publisher: "Example", Version: addressWithLogin},
		"name":      {Source: "uninstall_list", Ref: "tool2", Name: "Example Tool " + addressWithLogin, Publisher: "Example", Version: "2"},
	} {
		t.Run("the entry has it as its "+what, func(t *testing.T) {
			c := newSavesComputer(t, "windows")
			chess, tool := listedApp("chess", "Example Chess 1.0", "chess", "1.0"), wingetApp("Tool", "tool1", "1")
			if what == "publisher" {
				tool.Fingerprint.Publisher = addressWithLogin
			}
			c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{tool, chess}}, nil))
			answer, err := RunSaves(SavesFlags{Subcommand: "keep", From: c.file("second", 1, saveContent{ReadSources: []string{"chocolatey", "msstore", "uninstall_list"}, Apps: []manifest.App{chess}, LeftOut: []manifest.LeftOutApp{next}}, nil)})
			if err != nil {
				return // a file with a login is not kept at all
			}
			rows := answer.(SavesKeep).Kept.NotSaved
			for _, row := range append(slices.Clone(c.list().History[0].Changes), changesOf(rows)...) {
				if strings.Contains(all(row), "sample-word") {
					t.Errorf("a row shows the login: %+v", row)
				}
			}
			t.Logf("%d rows: %q", len(rows), notSavedLines(answer.(SavesKeep).Kept))
		})
	}

	c := newSavesComputer(t, "windows")
	chess, tool := listedApp("chess", "Example Chess 1.0", "chess", "1.0"), wingetApp("Tool", "tool1", "1")
	tool.Refs = map[string]string{"windows": addressWithLogin}
	c.keep(c.file("first", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{chess}}, nil))
	older, err := os.ReadFile(c.file("older", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{tool, chess}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	write(t, c.list().Newest.File, string(older)) // keep takes in no such file now
	next := manifest.LeftOutApp{Source: "uninstall_list", Ref: "tool2", Name: "Example Tool", Publisher: "Example", Version: "2"}
	kept := c.keep(c.file("second", 1, saveContent{ReadSources: []string{"chocolatey", "msstore", "uninstall_list"}, Apps: []manifest.App{chess}, LeftOut: []manifest.LeftOutApp{next}}, nil))
	if n, want := kept.NotChecked, []NotCheckedApp{{Source: "winget", Name: "Example Tool"}}; n == nil || !reflect.DeepEqual(n.NotKept, want) || len(kept.NotSaved) > 0 {
		t.Errorf("notChecked = %+v, notSaved = %q, want the tool as not kept, without its address", n, notSavedLines(kept))
	}
	if text, _ := os.ReadFile(c.list().Newest.File); strings.Contains(string(text), "sample-word") {
		t.Error("the kept save holds the login")
	}
	if waits := waitingRecord(c.newest()); len(waits) > 0 {
		t.Errorf("the save has %q waiting, want none: an address with a login is in no save", waits)
	}
}

func changesOf(rows []NotSavedApp) (changes []saves.Change) {
	for _, row := range rows {
		changes = append(changes, row.Change)
	}
	return changes
}

// The person left out an entry of the uninstall list while the package manager of its package gave no
// answer. Later that manager answers, and they make a new save that has the package. The package has the
// key of the entry: the person sees the app that they left out and takes it in, so the entry is not left
// out beside it. That holds while the uninstall list cannot be read too, because the record of the package
// manager names the key. The app is in one list in each save after that.
func TestALeftOutEntryIsNotLeftOutBesideItsPackage(t *testing.T) {
	for _, list := range []struct {
		name  string
		fails bool
	}{{"the uninstall list is read", false}, {"the uninstall list cannot be read", true}} {
		t.Run(list.name, func(t *testing.T) {
			firefly := winApp("chocolatey", "Firefly", "120.0")
			firefly.ref, firefly.name, firefly.key = "firefly", "Example Firefly 120.0", "Example Firefly 120.0"
			c := newPC(t, firefly, winApp("winget", "Notes", "1"), storeApp())
			c.fails["chocolatey"] = errors.New("no answer")
			c.saveByHand("", "uninstall_list:"+firefly.key)
			if got, out := c.has(), leftOutLines(c.newest()); hasWord(got, "firefly") || !hasWord(out, "uninstall_list:"+firefly.key) {
				t.Fatalf("the first save has %q and leaves out %q", got, out)
			}
			clear(c.fails)
			if list.fails {
				c.fails["uninstall_list"] = errors.New("unreadable")
			}
			file := c.madeNow("")
			mine, err := manifest.LoadManifestOrBundle(file)
			if err != nil {
				t.Fatal(err)
			}
			if got, out := appLines(mine), leftOutLines(mine); !hasWord(got, "chocolatey firefly") || hasWord(out, "firefly") {
				t.Fatalf("the file of the person has %q and leaves out %q", got, out)
			}
			c.keep(file)
			c.later()
			state := func(what string) (saved, out, waits bool) {
				save := c.newest()
				saved, out, waits = hasWord(appLines(save), "chocolatey firefly"), hasWord(leftOutLines(save), "firefly"), hasWord(waitingRecord(save), "firefly")
				t.Logf("TAKEN | %s | %s | apps %q | leftOut %q | waiting %q", list.name, what, appLines(save), leftOutLines(save), waitingRecord(save))
				return saved, out, waits
			}
			// one says that the app is in one list: saved, and in no other.
			one := func(what string, saved, out, waits bool) {
				t.Helper()
				if !saved || out || waits {
					t.Errorf("%s: saved %v, left out %v, waits %v, want the package saved and in no other list", what, saved, out, waits)
				}
			}
			saved, out, waits := state("the kept save")
			one("the kept save", saved, out, waits)
			clear(c.fails)
			c.switchOn(true)
			c.refresh(SavesFlags{})
			saved, out, waits = state("the save after a look with every source")
			one("after a look with every source", saved, out, waits)
			path, next, warnings := c.updateNow()
			t.Logf("TAKEN | %s | an update of the save | apps %q | leftOut %q | waiting %q | warnings %q", list.name, appLines(next), leftOutLines(next), waitingRecord(next), warnings)
			one("an update of the save", hasWord(appLines(next), "chocolatey firefly"), hasWord(leftOutLines(next), "firefly"), hasWord(waitingRecord(next), "firefly"))
			c.keep(path)
			c.later()
			saved, out, waits = state("the save that keeps the update")
			one("the save that keeps the update", saved, out, waits)
		})
	}
}

// The person left a package out, and takes it back in: with a new save that has it, or with an update of
// that one app. A source that gave no answer for another name of the app does not keep it left out: the
// file of the person has it, and its own source answered.
func TestAnAppThatThePersonTakesBackIsNotLeftOutToo(t *testing.T) {
	for name, back := range map[string]func(c *pc) string{
		"a new save while the uninstall list cannot be read": func(c *pc) string {
			c.fails["uninstall_list"] = errors.New("unreadable")
			return c.madeNow("")
		},
		"an update of that one app while Winget is silent": func(c *pc) string {
			c.fails["winget"] = errors.New("no answer")
			path, _ := c.made(CaptureFlags{Update: true, Manifest: c.list().CompareWith.File, Only: "chocolatey:firefly"})
			return path
		},
	} {
		t.Run(name, func(t *testing.T) {
			firefly := winApp("chocolatey", "Firefly", "120.0")
			firefly.ref, firefly.name, firefly.key = "firefly", "Example Firefly 120.0", "Example Firefly 120.0"
			c := newPC(t, firefly, winApp("winget", "Notes", "1"), storeApp())
			c.saveByHand("", "chocolatey:firefly")
			if got, out := c.has(), leftOutLines(c.newest()); hasWord(got, "firefly") || !hasWord(out, "chocolatey:firefly") {
				t.Fatalf("the first save has %q and leaves out %q", got, out)
			}
			file := back(c)
			mine, err := manifest.LoadManifestOrBundle(file)
			if err != nil {
				t.Fatal(err)
			}
			if got, out := appLines(mine), leftOutLines(mine); !hasWord(got, "firefly") || hasWord(out, "firefly") {
				t.Fatalf("the file of the person has %q and leaves out %q", got, out)
			}
			c.keep(file)
			c.later()
			oneList := func(what string) {
				t.Helper()
				if got, out := c.has(), leftOutLines(c.newest()); !hasWord(got, "chocolatey firefly") || hasWord(out, "firefly") {
					t.Errorf("%s has %q and leaves out %q, want the app saved and not left out", what, got, out)
				}
			}
			oneList("the kept save")
			c.switchOn(true)
			c.refresh(SavesFlags{})
			oneList("the save after a look")
			clear(c.fails)
			c.refresh(SavesFlags{})
			oneList("the save after a look with every source")
		})
	}
}

// The uninstall key of some programs has their version in it, so each undo of a change of such an app
// leaves a note of its own. The app waits since the last of them.
func TestAnUndoneAppWithANewKeyForEachVersionWaitsSinceTheLastUndo(t *testing.T) {
	tool := winApp("winget", "Tool", "1.0")
	tool.key = "Tool 1.0"
	c := newPC(t, tool, winApp("winget", "Notes", "2.5"))
	c.saveByHand("")
	c.switchOn(true)
	var ids []string
	for _, version := range []string{"1.1", "1.2"} {
		tool.version, tool.key = version, "Tool "+version
		save := c.refresh(SavesFlags{}).Save
		if save == nil {
			t.Fatalf("the look at %s saved nothing", version)
		}
		ids = append(ids, save.ID)
	}
	var last time.Time
	for _, id := range slices.Backward(ids) {
		last = c.now
		if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: id}); err != nil {
			t.Fatalf("undo: %+v", err)
		}
		c.later()
	}
	c.wantApps("the save after both undos", c.has(), "winget Example.Notes 2.5", "winget Example.Tool 1.0")

	result := c.refresh(SavesFlags{})
	c.wantLines("notSaved", waitingLines(result), "undone: moved winget Example.Tool 1.0 > 1.2")
	if len(result.NotSaved) == 1 && !result.NotSaved[0].Since.Equal(last) {
		t.Errorf("it waits since %v, want the last undo at %v", result.NotSaved[0].Since, last)
	}
}

// An update of one app saves what that run changed. A package of the save that has another ID by now is
// no change of this run, so a run that updated nothing saves nothing and names nothing.
func TestAnUpdateRunThatUpdatedNothingChangesNoOtherPackage(t *testing.T) {
	viewer := winApp("winget", "ViewerA", "2.50")
	viewer.key = "Viewer_1"
	c := newPC(t, viewer, winApp("winget", "Notes", "1"), winApp("msstore", "Player", "5"))
	c.saveByHand("")
	c.switchOn(true)
	before := c.has()
	viewer.ref = "Example.ViewerB"

	result := c.install(app("winget", "Example.Notes", "0", "2")) // another version than the row says: skipped
	if result.Summary.Updated != 0 || result.Save.Status != "nothing_to_save" || len(result.AlsoChanged) != 0 {
		t.Errorf("updated %d, save = %+v, alsoChanged = %+v", result.Summary.Updated, result.Save, result.AlsoChanged)
	}
	c.wantApps("the save", c.has(), before...)
	if n := len(c.list().History); n != 1 {
		t.Errorf("%d saves, want the one by hand", n)
	}
}
