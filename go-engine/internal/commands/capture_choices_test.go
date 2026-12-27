// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// choiceStep is a computer, a capture there, and what the save has then. The first step of a case is a new
// save, and each later one updates the save before it.
type choiceStep struct {
	here          []string // as windowsHas reads it
	only, exclude string
	drivers       []string // --driver
	refused       bool     // the command ends with an error; the next step takes the save before it
	anew          bool     // a new save
	from          int      // the step whose save it updates, when it is not the one before
	has           []string // the ID and the version of each app
	out           []string // each entry of leftOut with its earlier names
	by            []string // each entry of leftOut with who gave each name, when the step says it
	unread        []string
	warned        []string // codes, for some with the app
}

func choiceText(entry manifest.LeftOutApp) string {
	var refs []string
	for _, name := range entry.Names() {
		text := name.Source + ":" + name.Ref
		if name.Key != "" && name.Key != name.Ref {
			text += "/" + name.Key
		}
		refs = append(refs, text)
	}
	return strings.Join(refs, " + ")
}

// byText gives each name of entry with the word of the save for who gave it, as "source:ref=by".
func byText(entry manifest.LeftOutApp) string {
	var names []string
	for _, name := range entry.Names() {
		names = append(names, name.Source+":"+name.Ref+"="+name.By)
	}
	return strings.Join(names, " + ")
}

func isBase(text string) bool {
	return strings.Contains(strings.ToLower(text), "base") || strings.Contains(text, "49999")
}

func runChoices(t *testing.T, steps []choiceStep) {
	t.Helper()
	recordWindows(t, nil)
	emptyCatalog(func() {
		var paths []string
		for i, step := range steps {
			windowsHas(step.here...)
			flags := CaptureFlags{Only: step.only, Exclude: step.exclude, Drivers: step.drivers}
			if i > 0 && !step.anew {
				flags.Update, flags.Manifest = true, paths[i-1]
				if step.from > 0 {
					flags.Manifest = paths[step.from-1]
				}
			}
			path, answer, err := capturing(t, flags)
			if step.refused {
				if err == nil {
					t.Fatalf("step %d: the command was not refused", i+1)
				}
				paths = append(paths, flags.Manifest)
				continue
			}
			if err != nil {
				t.Fatalf("step %d: %+v", i+1, err)
			}
			paths = append(paths, path)
			saved := readChoices(t, path)
			// A list of choices needs the version that an engine without such lists refuses.
			if got, want := fmt.Sprint(saved.Version, saved.Form), map[bool]string{true: "3 1", false: "1 <nil>"}[len(saved.LeftOut)+len(saved.WaitingApps) > 0]; got != want {
				t.Errorf("step %d: version and form are %s, want %s with %d apps in leftOut", i+1, got, want, len(saved.LeftOut))
			}
			var has, out, unread, warned, by []string
			for _, app := range saved.Apps {
				if !isBase(app.ID) && app.ID != "chocolatey" {
					has = append(has, app.ID+" "+app.SeenVersion)
				}
			}
			for _, entry := range saved.LeftOut {
				if !isBase(entry.Ref) && entry.Ref != "chocolatey" {
					out, by = append(out, choiceText(entry)), append(by, byText(entry))
				}
			}
			for _, entry := range saved.UnreadApps {
				if !isBase(entry.Ref) {
					unread = append(unread, entry.Source+":"+entry.Ref)
				}
			}
			for _, w := range answer.Warnings {
				warned = append(warned, strings.TrimSpace(w.Code+" "+w.Ref))
			}
			for name, pair := range map[string][2][]string{"apps": {has, step.has}, "leftOut": {out, step.out}, "unreadApps": {unread, step.unread}, "warnings": {warned, step.warned}} {
				if !slices.Equal(pair[0], pair[1]) {
					t.Errorf("step %d: %s = %q, want %q", i+1, name, pair[0], pair[1])
				}
			}
			if step.by != nil && !slices.Equal(by, step.by) {
				t.Errorf("step %d: who gave each name of leftOut = %q, want %q", i+1, by, step.by)
			}
			for _, entry := range saved.LeftOut {
				for _, name := range entry.Names() {
					if !slices.Contains([]string{manifest.ByPerson, manifest.BySource}, name.By) {
						t.Errorf("step %d: leftOut has %s:%s with %q for who gave it", i+1, name.Source, name.Ref, name.By)
					}
				}
			}
		}
	})
}

func readChoices(t *testing.T, path string) *manifest.Manifest {
	t.Helper()
	save := &manifest.Manifest{}
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), save); err != nil {
		t.Fatal(err)
	}
	return save
}

// Each name of leftOut says who gave it: the person who took the app out, or a source that named the same
// installation. No update writes a name for an app that only looks like a left-out one: the entry keeps
// the name that the person gave, the like app is in neither list, and the answer asks about it. When the
// person leaves that app out too, it has an entry of its own, with their word.
func TestALeftOutNameSaysWhoGaveIt(t *testing.T) {
	notes := "winget|Ex.Notes|Notes|1.0|notes"
	tool, forgotten := "winget|Ex.Tool|Tool|1.0|tool", "uninstall_list|tool|Tool|1.0"
	timer := func(n string) []string {
		return []string{notes, "uninstall_list|timer_" + n + "|Timer " + n + ".0|" + n + ".0"}
	}
	drawing := "winget|Ex.Tool|Tool|1.0|tool,tool-help=Drawing Helper"
	editor, noRecord := "chocolatey|editor.install|editor.install|1.90|{EA}_is1=Flat Code Studio", "chocolatey|editor.install|editor.install|1.91"
	code := "uninstall_list|{EA}_is1=Flat Code Studio|x|1.91"
	for name, steps := range map[string][]choiceStep{
		"the person, and no name by a likeness with a new key": {
			{here: timer("1"), exclude: "timer_1", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}, by: []string{"uninstall_list:timer_1=person"}},
			{here: timer("2"), has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}, by: []string{"uninstall_list:timer_1=person"},
				warned: []string{"uncertain_match_left_out timer_2"}},
			{here: timer("2"), has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}, by: []string{"uninstall_list:timer_1=person"},
				warned: []string{"uncertain_match_left_out timer_2"}},
			{here: timer("3"), exclude: "timer_3", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1", "uninstall_list:timer_3"},
				by: []string{"uninstall_list:timer_1=person", "uninstall_list:timer_3=person"}},
			// Its own key finds it again: the name stays the one that the person gave.
			{here: timer("3"), has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1", "uninstall_list:timer_3"},
				by: []string{"uninstall_list:timer_1=person", "uninstall_list:timer_3=person"}},
		},
		"the entries that its package manager names": {
			{here: []string{notes, drawing}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"},
				by: []string{"winget:Ex.Tool=person + uninstall_list:tool=source + uninstall_list:tool-help=source"}},
			{here: []string{notes, drawing}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"},
				by: []string{"winget:Ex.Tool=person + uninstall_list:tool=source + uninstall_list:tool-help=source"}},
		},
		"the uninstall list names it when its package manager forgets it": {
			{here: []string{notes, tool}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}, by: []string{"winget:Ex.Tool=person"}},
			{here: []string{notes, tool, "blind|winget"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}, by: []string{"winget:Ex.Tool=person"}, warned: []string{"winget_details_unavailable"}},
			{here: []string{notes, forgotten}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool + winget:Ex.Tool/tool"}, by: []string{"uninstall_list:tool=source + winget:Ex.Tool=person"}},
		},
		"a package that leaves with the entry that the person names": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"},
				by: []string{"chocolatey:editor.install=person + uninstall_list:{EA}_is1=person"}, warned: []string{"excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"},
				by: []string{"chocolatey:editor.install=person + uninstall_list:{EA}_is1=person"}},
		},
		"an entry that leaves with the package that the person names": {
			{here: []string{notes, "uninstall_list|k1|Paint|1.0", "uninstall_list|k2|Paint Help|1.0"}, has: []string{"ex-notes 1.0", "k1 1.0", "k2 1.0"}},
			{here: []string{notes, "winget|Ex.Paint|Paint|1.0|k1=Paint,k2=Paint Help"}, exclude: "k2", has: []string{"ex-notes 1.0"},
				out: []string{"winget:Ex.Paint + uninstall_list:k1 + uninstall_list:k2"}, by: []string{"winget:Ex.Paint=person + uninstall_list:k1=person + uninstall_list:k2=person"},
				warned: []string{"excluded_same_app_left_out k1"}},
		},
		"an app of the save that the person takes out": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, tool}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}, by: []string{"winget:Ex.Tool=person"}},
			{here: []string{notes}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}, by: []string{"winget:Ex.Tool=person"}},
		},
	} {
		t.Run(name, func(t *testing.T) { runChoices(t, steps) })
	}
}

// The cases are the ones that broke an earlier rule: an update asked the answers of the day which choices
// of the person still count.
func TestWhatThePersonLeftOutStaysOut(t *testing.T) {
	notes := "winget|Ex.Notes|Notes|1.0|notes"
	tool, forgotten := "winget|Ex.Tool|Tool|1.0|tool", "uninstall_list|tool|Tool|1.0"
	timer := func(n string) []string {
		return []string{notes, "uninstall_list|timer_" + n + "|Timer " + n + ".0|" + n + ".0"}
	}
	noDetails, noRecord := []string{"winget_details_unavailable", "inventory_union_skipped"}, []string{"inventory_union_skipped"}
	jre := func(names ...string) (lines []string) {
		for _, name := range names {
			number := map[string]string{"a": "381", "b": "391", "c": "401"}[name]
			lines = append(lines, "uninstall_list|jre_"+name+"|Run 8 Update "+number+"|8.0."+number)
		}
		return append(lines, notes)
	}
	both := []string{notes, "winget|Snake.3.11|Snake 3.11|3.11.1|snake11", "winget|Snake.3.12|Snake 3.12|3.12.1|snake12"}
	drawing := "winget|Ex.Tool|Tool|1.0|tool,tool-help=Drawing Helper"
	for name, steps := range map[string][]choiceStep{
		"it is not installed when it is left out": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
		},
		"its new source fails when it is left out": {
			{here: []string{notes, forgotten}, has: []string{"ex-notes 1.0", "tool 1.0"}},
			{here: []string{notes, "msstore!"}, exclude: "tool", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool"}, warned: []string{"store_source_unavailable"}},
			{here: []string{notes, "msstore|9NBLGGH40001|Tool|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool"}, warned: []string{"uncertain_match_left_out 9NBLGGH40001"}},
		},
		// Only a likeness says that the entry with the new key is the app that was left out. It moves no
		// choice: the update asks, the entry is in neither list, and the name that the person gave stays.
		"each version has a new key, and then it is taken in": {
			{here: timer("1"), exclude: "timer_1", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}},
			{here: timer("2"), has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}, warned: []string{"uncertain_match_left_out timer_2"}},
			{here: timer("3"), has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}, warned: []string{"uncertain_match_left_out timer_3"}},
			{here: timer("3"), only: "timer_3", has: []string{"ex-notes 1.0", "timer_3 3.0"}, out: []string{"uninstall_list:timer_1"}},
			// The entry that the person left out stays. The next key of the saved app can be either of the
			// two, so the update asks again, and the save keeps the app as it was.
			{here: timer("4"), has: []string{"ex-notes 1.0", "timer_3 3.0"}, out: []string{"uninstall_list:timer_1"}, warned: []string{"uncertain_match timer_4"}},
			{here: timer("5"), has: []string{"ex-notes 1.0", "timer_3 3.0"}, out: []string{"uninstall_list:timer_1"}, warned: []string{"uncertain_match timer_5"}},
			{here: timer("4"), from: 3, exclude: "timer_4", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1", "uninstall_list:timer_4"}},
		},
		// The person ends the question: the old entry leaves the list by its own name, and from then on the
		// saved app follows to each next key, and the update says that only a likeness led it there.
		"each version has a new key, and the old entry is taken out of the list": {
			{here: timer("1"), exclude: "timer_1", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:timer_1"}},
			{here: timer("2"), only: "timer_2", has: []string{"ex-notes 1.0", "timer_2 2.0"}, out: []string{"uninstall_list:timer_1"}},
			{here: timer("3"), has: []string{"ex-notes 1.0", "timer_2 2.0"}, out: []string{"uninstall_list:timer_1"}, warned: []string{"uncertain_match timer_3"}},
			{here: timer("3"), only: "uninstall_list:timer_1,timer_3", has: []string{"ex-notes 1.0", "timer_2 3.0"}},
			{here: timer("4"), has: []string{"ex-notes 1.0", "timer_2 4.0"}, warned: []string{"matched_by_likeness timer_4"}},
		},
		"one of three like it is taken in": {
			{here: jre("a", "b"), exclude: "jre_a,jre_b", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:jre_a", "uninstall_list:jre_b"}},
			{here: jre("c"), only: "jre_c", has: []string{"ex-notes 1.0", "jre_c 8.0.401"}, out: []string{"uninstall_list:jre_a", "uninstall_list:jre_b"}},
			{here: jre("a", "b", "c"), has: []string{"ex-notes 1.0", "jre_c 8.0.401"}, out: []string{"uninstall_list:jre_a", "uninstall_list:jre_b"}},
		},
		"it is not installed when it is taken in": {
			{here: []string{notes, tool}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
			{here: []string{notes}, only: "winget:Ex.Tool,ex-notes", has: []string{"ex-notes 1.0"}},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
		},
		"Winget forgets it and gave no details": {
			{here: []string{notes, tool}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
			{here: []string{notes, tool, "blind|winget"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool"}, warned: noDetails[:1]},
			{here: []string{notes, forgotten}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool + winget:Ex.Tool/tool"}},
		},
		"Winget forgets its two entries": {
			{here: []string{notes, drawing}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"}},
			{here: []string{notes, drawing, "blind|winget"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"}, warned: noDetails[:1]},
			{here: []string{notes, forgotten, "uninstall_list|tool-help|Drawing Helper|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool", "uninstall_list:tool-help + uninstall_list:tool + winget:Ex.Tool"}},
			{here: []string{notes, drawing}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"}},
		},
		"the copies of two managers": {
			{here: []string{notes, "chocolatey|notes|notes|1.0|notes2=Notes"}, exclude: "notes", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:notes/notes2"}},
			{here: []string{"chocolatey|notes|notes|1.0|notes2=Notes"}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:notes/notes2"}},
			{here: []string{"uninstall_list|notes2|Notes|1.0", "chocolatey!"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:notes2 + chocolatey:notes/notes2"}, warned: []string{"capture_source_unavailable"}},
			{here: []string{notes, "chocolatey|notes|notes|1.0|notes2=Notes"}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:notes/notes2 + uninstall_list:notes2"}},
		},
		// Another package with a like name comes while the one that was left out is gone: only a likeness
		// says that it is that app, so the update asks. With both installed they are two programs.
		"a second installation of a left-out app": {
			{here: []string{notes, "winget|Snake.3.11|Snake 3.11|3.11.1|snake11"}, exclude: "snake-3-11", has: []string{"ex-notes 1.0"}, out: []string{"winget:Snake.3.11/snake11"}},
			{here: []string{notes, "winget|Snake.3.12|Snake 3.12|3.12.1|snake12"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Snake.3.11/snake11"},
				warned: []string{"uncertain_match_left_out Snake.3.12"}},
			{here: both, has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}, out: []string{"winget:Snake.3.11/snake11"}},
			{here: both, from: 2, only: "snake-3-12", has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}, out: []string{"winget:Snake.3.11/snake11"}},
			{here: both, from: 2, exclude: "snake-3-12", has: []string{"ex-notes 1.0"}, out: []string{"winget:Snake.3.11/snake11", "winget:Snake.3.12/snake12"}},
		},
		"it was left out without details": {
			{here: []string{notes, tool, "blind|winget"}, exclude: "ex-tool", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool"}, unread: []string{"uninstall_list:notes", "uninstall_list:tool"}, warned: noDetails},
			{here: []string{notes, forgotten}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool"}, warned: []string{"uncertain_match_left_out tool"}},
		},
		"a new save without details": {
			{here: []string{notes, tool, "uninstall_list|studio|Studio|1.0", "blind|winget"}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "studio 1.0"}, warned: noDetails[:1]},
			{here: []string{notes, tool, "uninstall_list|studio|Studio|1.0"}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "studio 1.0"}},
		},
		"a new save without names": {
			{here: []string{notes, tool, "unnamed|winget"}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "notes 1.0", "tool 1.0"}, warned: noDetails[:1]},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
		},
		"an update without names": {
			{here: []string{notes, tool, "uninstall_list|studio|Studio|1.0"}, exclude: "ex-tool", has: []string{"ex-notes 1.0", "studio 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
			{here: []string{notes, tool, "winget|Ex.New|New|1.0|new", "uninstall_list|studio|Studio|2.0", "uninstall_list|fresh|Fresh|1.0", "chocolatey|grep|grep|1.0", "unnamed|winget"},
				has: []string{"ex-notes 1.0", "grep 1.0", "studio 2.0"}, out: []string{"winget:Ex.Tool/tool"}, unread: []string{"uninstall_list:new", "uninstall_list:fresh", "winget:Ex.New"}, warned: noDetails},
		},
		"Winget knows a saved entry now, and gives no details": {
			{here: []string{notes, "uninstall_list|studio|Studio|1.0"}, has: []string{"ex-notes 1.0", "studio 1.0"}},
			{here: []string{notes, "winget|Ex.Studio|Studio|1.0|studio", "uninstall_list|fresh|Fresh|1.0", "blind|winget"}, has: []string{"ex-notes 1.0", "studio 1.0"}, unread: []string{"uninstall_list:fresh"}, warned: append(slices.Clone(noDetails), "uncertain_match Ex.Studio")},
			{here: []string{notes, "winget|Ex.Studio|Studio|1.0|studio", "uninstall_list|fresh|Fresh|1.0"}, has: []string{"ex-notes 1.0", "fresh 1.0", "studio 1.0"}},
		},
		"a package of Chocolatey without a record": {
			{here: []string{notes, "chocolatey|vscode|vscode|1.0|code=Visual Studio Code"}, exclude: "vscode", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:vscode/code + uninstall_list:code"}},
			{here: []string{notes, "chocolatey|vscode|vscode|1.0|code=Visual Studio Code", "blind|chocolatey"}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:vscode/code + uninstall_list:code"}},
			{here: []string{notes}, anew: true, has: []string{"ex-notes 1.0"}},
			{here: []string{notes, "chocolatey|vscode|vscode|1.0|code=Visual Studio Code", "blind|chocolatey"}, has: []string{"ex-notes 1.0", "vscode 1.0"}, unread: []string{"uninstall_list:code"}, warned: noRecord},
			{here: []string{notes, "chocolatey|vscode|vscode|1.0|code=Visual Studio Code"}, has: []string{"ex-notes 1.0", "vscode 1.0"}},
		},
		// Nobody can say which package has the entry, so the save does not get it, and the choice stays.
		"an entry that a package can own is left out": {
			{here: []string{notes, "uninstall_list|fresh|Fresh|1.0", "blind|winget"}, exclude: "fresh", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:fresh"}, unread: []string{"uninstall_list:notes"}, warned: noDetails},
			{here: []string{notes, "uninstall_list|fresh|Fresh|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:fresh"}},
		},
		// The entry can be the new form of an app of the save, and nothing proves it.
		"an entry that a saved app could have is left out": {
			{here: []string{notes, "uninstall_list|studio1|Studio|1.0"}, has: []string{"ex-notes 1.0", "studio1 1.0"}},
			{here: []string{notes, "uninstall_list|studio2|Studio|2.0", "blind|winget"}, exclude: "studio2", has: []string{"ex-notes 1.0", "studio1 1.0"}, out: []string{"uninstall_list:studio2"}, warned: []string{warningNoDetails, "uncertain_match studio2"}},
			{here: []string{notes, "uninstall_list|studio2|Studio|2.0"}, has: []string{"ex-notes 1.0", "studio1 1.0"}, out: []string{"uninstall_list:studio2"}},
		},
		"one app is chosen without names": {
			{here: []string{notes, drawing, "uninstall_list|studio|Studio|1.0", "unnamed|winget"}, only: "ex-notes", has: []string{"ex-notes 1.0"},
				out: []string{"uninstall_list:notes", "uninstall_list:studio", "uninstall_list:tool", "uninstall_list:tool-help", "winget:Ex.Tool"}, warned: noDetails[:1]},
			{here: []string{"winget|Ex.Notes|Notes|2.0|notes", drawing, "uninstall_list|studio|Studio|1.0"}, has: []string{"ex-notes 2.0"},
				out: []string{"uninstall_list:studio", "winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"}, warned: []string{"left_out_joined Ex.Notes"}},
			{here: []string{"winget|Ex.Notes|Notes|2.0|notes", drawing, "uninstall_list|studio|Studio|1.0"}, has: []string{"ex-notes 2.0"}, // it says so once
				out: []string{"uninstall_list:studio", "winget:Ex.Tool + uninstall_list:tool + uninstall_list:tool-help"}},
		},
		// The contract names this limit: nothing links the two.
		"a new name with a new key": {
			{here: []string{notes, "uninstall_list|meet|Meet|1.0"}, exclude: "meet", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:meet"}},
			{here: []string{notes, "uninstall_list|meetwork|Meet Workplace|2.0"}, has: []string{"ex-notes 1.0", "meetwork 2.0"}, out: []string{"uninstall_list:meet"}},
		},
	} {
		t.Run(name, func(t *testing.T) { runChoices(t, steps) })
	}
}

// An app leaves the save when the command names it, and comes in when the command names that app. An
// uninstall entry that two packages share does neither.
func TestAnotherPackageDecidesNothing(t *testing.T) {
	notes, tool := "winget|Ex.Notes|Notes|1.0|notes", "winget|Ex.Tool|Tool|1.0|tool"
	second := "chocolatey|tool|tool|1.0|tool=Tool"
	noDetails := []string{warningNoDetails}
	both := choiceStep{here: []string{notes, tool, second}, exclude: "ex-tool,tool", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool", "winget:Ex.Tool/tool"}}
	for name, steps := range map[string][]choiceStep{
		"the uninstall entry was chosen without its package": {
			{here: []string{notes, tool, "unnamed|winget"}, only: "ex-notes,tool", has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"uninstall_list:notes", "winget:Ex.Tool"}, warned: noDetails},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "tool 1.0"}, warned: []string{"left_out_joined Ex.Notes", "left_out_joined Ex.Tool"}},
		},
		"the package left without its uninstall entry": {
			{here: []string{notes, tool, "unnamed|winget"}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "notes 1.0", "tool 1.0"}, warned: noDetails},
			{here: []string{notes, tool, "unnamed|winget"}, exclude: "ex-tool", has: []string{"ex-notes 1.0", "notes 1.0", "tool 1.0"}, out: []string{"winget:Ex.Tool"}, warned: noDetails},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "tool 1.0"}, warned: []string{"left_out_joined Ex.Tool"}},
		},
		"one of two packages comes in while the other fails": {
			both,
			{here: []string{notes, tool, second, "winget!"}, only: "chocolatey:tool", has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"winget:Ex.Tool/tool"}, warned: []string{"winget_source_unavailable", warningUnowned}},
			{here: []string{notes, tool, second}, has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
		},
		"one of two packages comes in while the other is not asked": {
			both,
			{here: []string{notes, tool, second}, drivers: []string{"chocolatey"}, only: "chocolatey:tool", has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"winget:Ex.Tool/tool"}, warned: []string{warningUnowned}},
			{here: []string{notes, tool, second}, has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"winget:Ex.Tool/tool"}},
		},
		"the source of the named package fails": {
			both,
			{here: []string{notes, tool, second, "winget!"}, only: "winget:Ex.Tool", refused: true},
			{here: []string{notes, tool, second}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool", "winget:Ex.Tool/tool"}},
		},
	} {
		t.Run(name, func(t *testing.T) { runChoices(t, steps) })
	}
}

// The person left out one of two entries that nobody could join then. The app stays, so the choice is gone,
// and a warning has to say it. Every other way out of the list is one that the person took.
func TestAChoiceThatTheSaveCannotKeepIsNamed(t *testing.T) {
	recordWindows(t, nil)
	left := manifest.LeftOutApp{Source: "uninstall_list", Ref: "tool", Key: "tool", Name: "Tool of Drawings"}
	saved := capturedApp{ID: "ex-tool", Name: "Tool", SeenSource: "winget", Driver: "winget", Refs: map[string]string{"windows": "Ex.Tool"}, Fingerprint: &manifest.InstallFingerprint{Key: "tool"}}
	other := capturedApp{ID: "ex-notes", Name: "Notes", SeenSource: "winget", Driver: "winget", Refs: map[string]string{"windows": "Ex.Notes"}, Fingerprint: &manifest.InstallFingerprint{Key: "notes"}}
	for name, test := range map[string]struct {
		saved []capturedApp
		stay  []manifest.LeftOutApp
		taken bool
		flags CaptureFlags
		warns bool
	}{
		"the save holds the app":         {saved: []capturedApp{other, saved}, warns: true},
		"--only took it in":              {saved: []capturedApp{other, saved}, taken: true},
		"the entry is still there":       {saved: []capturedApp{other, saved}, stay: []manifest.LeftOutApp{left}},
		"it is a name of another entry":  {saved: []capturedApp{other}, stay: []manifest.LeftOutApp{{Source: "winget", Ref: "Ex.Tool", Also: []manifest.LeftOutApp{left}}}},
		"the save holds only other apps": {saved: []capturedApp{other}},
		"a file for others":              {saved: []capturedApp{saved}, flags: CaptureFlags{Portable: true}},
	} {
		t.Run(name, func(t *testing.T) {
			u := &saveUpdate{flags: &test.flags, takenIn: map[int]bool{0: test.taken}}
			u.c.leftOut = []leftOutApp{{LeftOutApp: left}}
			got := u.joined(test.saved, test.stay)
			if len(got) > 0 != test.warns {
				t.Fatalf("the warnings are %+v", got)
			}
			if test.warns && (got[0].Code != "left_out_joined" || got[0].Ref != "Ex.Tool" || !strings.Contains(got[0].Message, "Tool of Drawings, which the save left out") || strings.Contains(got[0].Message, "--") || !strings.Contains(got[0].TerminalHint, "--exclude ex-tool")) {
				t.Errorf("the warning is %+v", got[0])
			}
		})
	}
}

// A file for others takes nothing from an earlier save, so nothing is read for it.
func TestAFileForOthersIsNoUpdate(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		windowsHas("winget|Ex.Notes|Notes|1.0|notes")
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatal(err)
		}
		before := readCaptureManifestBytes(t, path)
		wingetExportSourceFn = func(snapshot.Reader, string) ([]snapshot.SnapshotApp, error) {
			t.Error("a package manager was asked")
			return nil, errors.New("exit status 1")
		}
		for want, flags := range map[string]CaptureFlags{
			"capture --share --only <ids> without --update": {Share: true, Only: "ex-notes"},
			"capture --sanitize without --update":           {Sanitize: true},
		} {
			flags.Update, flags.Manifest = true, path
			if _, _, err := capturing(t, flags); err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Remediation, want) {
				t.Errorf("%s: the error is %+v", want, err)
			}
		}
		// The save itself need not be there for that.
		if _, _, err := capturing(t, CaptureFlags{Update: true, Share: true, Manifest: path + ".missing"}); err == nil || !strings.Contains(err.Message, "--share") {
			t.Errorf("without a save the error is %+v", err)
		}
		if !slices.Equal(before, readCaptureManifestBytes(t, path)) {
			t.Error("the save has changed")
		}
	})
}

// Winget gives its list and no details. What nobody can assign is neither new nor gone, and the answer
// says why.
func TestAScanWithoutDetailsOfWinget(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		first := []string{"winget|Ex.Notes|Notes|1.0|notes", "winget|Ex.Draw|Draw|1.0|draw", "uninstall_list|chess|Chess|1.0"}
		windowsHas(first...)
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatal(err)
		}
		later := []string{"winget|Ex.Notes|Notes|2.0|notes", "uninstall_list|chess|Chess|1.0", "uninstall_list|draw_2|Draw|2.0", "uninstall_list|fresh|Fresh|1.0"}
		for name, tc := range map[string]struct {
			more           string
			rows, warnings []string
		}{
			"all answers": {"", []string{"moved winget Ex.Notes", "new uninstall_list fresh", "not_checked uninstall_list draw_2"}, nil},
			"no details":  {"blind|winget", []string{"moved winget Ex.Notes", "not_checked winget Ex.Draw"}, []string{warningNoDetails, warningUnowned}},
			"no names":    {"unnamed|winget", []string{"moved winget Ex.Notes", "not_checked winget Ex.Draw"}, []string{warningNoDetails, warningUnowned}},
		} {
			t.Run(name, func(t *testing.T) {
				windowsHas(append(slices.Clone(later), tc.more)...)
				answer := scan(t, ScanFlags{Manifest: path})
				var rows, warnings []string
				for _, row := range answer.Apps {
					if row.Change != "same" {
						rows = append(rows, row.Change+" "+row.Source+" "+row.Ref)
					}
				}
				slices.Sort(rows)
				if !slices.Equal(rows, tc.rows) {
					t.Errorf("rows = %q, want %q", rows, tc.rows)
				}
				for _, w := range answer.Warnings {
					warnings = append(warnings, w.Code)
					if w.Code == warningUnowned && !strings.HasPrefix(w.Message, "2 entries") {
						t.Errorf("the message is %q", w.Message)
					}
				}
				if !slices.Equal(warnings, tc.warnings) {
					t.Errorf("warnings = %q, want %q", warnings, tc.warnings)
				}
				for _, source := range []string{"winget", "uninstall_list"} {
					if answer.status(source) != "succeeded" {
						t.Errorf("%s is %s", source, answer.status(source))
					}
				}
			})
		}
	})
}

// A client asks inNewestSave and compares no version texts.
func TestAScanSaysWhatTheNewestSaveHas(t *testing.T) {
	rows := func(c *pc, file string) (lines []string) {
		c.Helper()
		answer, err := RunScan(ScanFlags{Manifest: file})
		if err != nil {
			c.Fatalf("%+v", err)
		}
		for _, row := range answer.(ScanResult).Apps {
			text := "-"
			if row.InNewestSave != nil {
				text = map[bool]string{true: "yes", false: "no"}[*row.InNewestSave]
			}
			lines = append(lines, row.Change+" "+row.Name+" "+text)
		}
		slices.Sort(lines)
		return lines
	}
	c := newPC(t, winApp("winget", "Paint", "1.0"), winApp("winget", "Radio", "1.0"), winApp("winget", "Draw", "1.0"), winApp("chocolatey", "Tool", "1.0"))
	c.byHand(nil)
	first := c.list().CompareWith.File
	c.switchOn(true)
	c.apps[0].version = "2.0"
	c.apps = append(c.apps, winApp("winget", "New", "1.0"))
	c.refresh(SavesFlags{})
	c.apps[1].version = "3.0"
	c.apps = append(slices.Delete(c.apps, 2, 3), winApp("winget", "Later", "1.0"))
	c.wantLines("rows", rows(c, first), "moved Example Paint yes", "new Example New yes", "moved Example Radio no", "new Example Later no", "gone Example Draw no", "same Example Tool -")
	c.fails["chocolatey"] = errors.New("no answer")
	c.wantLines("rows while Chocolatey fails", rows(c, first), "moved Example Paint yes", "new Example New yes", "moved Example Radio no", "new Example Later no", "gone Example Draw no", "not_checked Example Tool -")
	delete(c.fails, "chocolatey")
	c.byHand(nil)
	c.wantLines("rows after a save by hand", rows(c, first), "moved Example Paint yes", "new Example New yes", "moved Example Radio yes", "new Example Later yes", "gone Example Draw yes", "same Example Tool -")
	// Winget knew no version of Radio at that save, so nothing compares the two.
	c.apps[1].version = ""
	c.byHand(nil)
	c.apps[1].version = "4.0"
	c.wantLines("rows after a save without a version", rows(c, first), "moved Example Paint yes", "new Example New yes", "moved Example Radio -", "new Example Later yes", "gone Example Draw yes", "same Example Tool -")
}

// A daily save can have taken over the new key of an app. When the app is removed after that, nobody can
// say from the old key whether the newest save still has it.
func TestWhetherTheNewestSaveHasAnAppThatIsGone(t *testing.T) {
	app := func(key, name, version string) manifest.App {
		return manifest.App{ID: key, DisplayName: name, SeenVersion: version, SeenSource: "uninstall_list",
			Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: "Example", Version: version}}
	}
	save := &manifest.Manifest{Apps: []manifest.App{app("timer_1", "Timer 1.0", "1.0"), app("notes", "Notes", "1.0")}}
	yes, no := true, false
	for name, test := range map[string]struct {
		newest []manifest.App
		want   *bool
	}{
		"it is still there":            {save.Apps, &no},
		"it left the save":             {save.Apps[1:], &yes},
		"another app came":             {[]manifest.App{save.Apps[1], app("draw", "Draw", "1.0")}, &yes},
		"it can have another key":      {[]manifest.App{save.Apps[1], app("timer_2", "Timer 2.0", "2.0")}, nil},
		"that app was there before it": {[]manifest.App{save.Apps[1], app("notes_2", "Notes", "1.0")}, &yes},
	} {
		got := isGoneFrom(&manifest.Manifest{Apps: test.newest}, save, 0)
		if (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}

	// Two packages with one uninstall entry are two apps, and one of them can leave.
	packaged := func(source, ref string) manifest.App {
		return manifest.App{ID: ref, SeenVersion: "1.0", SeenSource: source, Driver: source, Refs: map[string]string{"windows": ref},
			Fingerprint: &manifest.InstallFingerprint{Key: "timer", Publisher: "Example"}}
	}
	both := &manifest.Manifest{Apps: []manifest.App{packaged("chocolatey", "timer"), packaged("winget", "Ex.Timer")}}
	if got := isGoneFrom(&manifest.Manifest{Apps: both.Apps[1:]}, both, 0); got == nil || !*got {
		t.Errorf("one of two packages left the save: got %v", got)
	}
}

// The same comparison without a kept save says nothing about it.
func TestAScanWithoutAKeptSave(t *testing.T) {
	c := newPC(t, winApp("winget", "Paint", "1.0"))
	path, _ := seenCapture(t, CaptureFlags{})
	c.apps[0].version = "2.0"
	answer, err := RunScan(ScanFlags{Manifest: captureOutputPathForTest(path)})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if row := answer.(ScanResult).Apps[0]; row.Change != "moved" || row.InNewestSave != nil {
		t.Errorf("the row is %+v", row)
	}
}

// Nobody can say whether such an entry is an app of its own, so it cannot be chosen, and the answer says why.
func TestAnEntryThatAPackageCanOwnCannotBeChosen(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		windowsHas("winget|Ex.Notes|Notes|1.0|notes")
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatal(err)
		}
		windowsHas("winget|Ex.Notes|Notes|1.0|notes", "uninstall_list|fresh|Fresh|1.0", "blind|winget")
		_, _, err = capturing(t, CaptureFlags{Only: "fresh", Update: true, Manifest: path})
		if err == nil || !strings.Contains(err.Remediation, "entries of the installed-software list cannot be named now") {
			t.Errorf("the error is %+v", err)
		}
	})
}

// An entry of leftOut that --only names must bring its app in, or say that it cannot. Otherwise the choice
// is lost and the save has no app.
func TestALeftOutAppThatNobodyCanReadIsNotTakenIn(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		notes, tool := "winget|Ex.Notes|Notes|1.0|notes", "winget|Ex.Tool|Tool|1.0|tool"
		windowsHas(notes, tool, "chocolatey|grep|grep|1.0")
		path, _, err := capturing(t, CaptureFlags{Exclude: "ex-tool,grep"})
		if err != nil {
			t.Fatal(err)
		}
		before := readCaptureManifestBytes(t, path)
		for only, here := range map[string][]string{
			"winget:Ex.Tool":  {"winget!", "chocolatey|grep|grep|1.0"},
			"chocolatey:grep": {notes, tool, "chocolatey!"},
		} {
			windowsHas(here...)
			if _, _, err := capturing(t, CaptureFlags{Only: only, Update: true, Manifest: path}); err == nil || err.Code != envelope.ErrManifestValidationError {
				t.Errorf("%s: the error is %+v", only, err)
			}
		}
		if !slices.Equal(before, readCaptureManifestBytes(t, path)) {
			t.Error("the save has changed")
		}
	})
}

// One entry of leftOut can have the names of two package managers. The person takes in the package that is
// named now, and the other one can still be here.
func TestTakingInOnePackageLeavesTheUnreadOneOut(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		notes := "winget|Ex.Notes|Notes|1.0|notes"
		windowsHas(notes)
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatal(err)
		}
		save := readChoices(t, path)
		save.LeftOut = []manifest.LeftOutApp{{Source: "winget", Ref: "Ex.Tool", Name: "Tool", Key: "tool", Publisher: "Example",
			Also: []manifest.LeftOutApp{{Source: "chocolatey", Ref: "tool", Name: "tool", Key: "tool2", Publisher: "Example"}}}}
		text, encodeErr := json.Marshal(save)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		path += ".jsonc" // the text alone, and no archive
		if err := os.WriteFile(path, text, 0o600); err != nil {
			t.Fatal(err)
		}
		windowsHas(notes, "winget|Ex.Tool|Tool|1.0|tool", "chocolatey!")
		path, _, err = capturing(t, CaptureFlags{Only: "winget:Ex.Tool", Update: true, Manifest: path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		var out []string
		for _, entry := range readChoices(t, path).LeftOut {
			out = append(out, choiceText(entry))
		}
		if !slices.Equal(out, []string{"chocolatey:tool/tool2"}) {
			t.Errorf("leftOut = %q", out)
		}
	})
}

// Without details an entry can be the new form of a saved app: its new key, or its new source.
func TestAScanWithoutDetailsCallsNothingGoneThatCanBeHere(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		windowsHas("winget|Ex.Notes|Notes|1.0|notes", "uninstall_list|chess1|Chess|1", "uninstall_list|draw|Draw|1")
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatal(err)
		}
		for _, without := range []string{"blind|winget", "unnamed|winget"} {
			windowsHas("winget|Ex.Notes|Notes|1.0|notes", "uninstall_list|chess2|Chess|2", "winget|Ex.Draw|Draw|1", without)
			for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
				if row.Change == "gone" || row.Change == "new" {
					t.Errorf("%s: the row is %+v", without, row)
				}
			}
		}
	})
}

// On Linux too, only the manager of an app can say that the app is not here.
func TestNobodyTakesInAnAppOfAManagerThatWasNotAsked(t *testing.T) {
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"editor": {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "editor"}},
		"hello":  {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "hello", Version: "2.12"}},
	})
	path, _, err := capturing(t, CaptureFlags{})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	save := readChoices(t, path)
	save.LeftOut = []manifest.LeftOutApp{{Source: "brew", Ref: "radio", Name: "Radio"}}
	text, encodeErr := json.Marshal(save)
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	path = writeTempManifest(t, string(text))
	if _, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path}); err != nil {
		t.Fatalf("%+v", err)
	}
	_, _, err = capturing(t, CaptureFlags{Only: "brew:radio", Update: true, Manifest: path})
	if err == nil || !strings.Contains(err.Message, "brew:radio") {
		t.Errorf("the entry of a manager that was not asked: %+v", err)
	}
}

// The contract names this limit too: the same program under another manager, name and reference.
func TestALeftOutProgramOfLinuxUnderAnotherReference(t *testing.T) {
	here := map[string][]discovery.Evidence{
		"editor": {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "editor"}},
		"hello":  {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "hello", Version: "2.12"}},
	}
	seenLinux(t, []string{"dnf"}, here)
	path, _, err := capturing(t, CaptureFlags{Exclude: "hello"})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	has := func(want string, there bool) {
		t.Helper()
		if got := slices.ContainsFunc(readChoices(t, path).Apps, func(app manifest.App) bool { return strings.Contains(strings.ToLower(app.ID+app.Refs["linux"]), want) }); got != there {
			t.Errorf("the save has %s: %v", want, got)
		}
	}
	for range 2 {
		has("hello", false)
		if path, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path}); err != nil {
			t.Fatalf("%+v", err)
		}
	}
	delete(here, "hello")
	here["org.example.Hello"] = []discovery.Evidence{{Source: "flatpak", Kind: discovery.EvidencePackage, Ref: "org.example.Hello", Version: "2.13"}}
	seenLinux(t, []string{"dnf"}, here)
	if path, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path}); err != nil {
		t.Fatalf("%+v", err)
	}
	has("org.example.hello", true)
}
