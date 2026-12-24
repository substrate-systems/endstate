// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The sequences of internal/saves test the rules and the store on lists of apps. Here the real commands
// do random things one after the other, with files, and the test knows what the person decided.
// SAVES_SEED repeats one sequence, or starts with it when SAVES_SEQUENCES says how many run.
func TestSavesInTheRealCommands(t *testing.T) {
	first, count := int64(1), 12
	if testing.Short() {
		count = 4
	}
	if seed, err := strconv.ParseInt(os.Getenv("SAVES_SEED"), 10, 64); err == nil {
		first, count = seed, 1
	}
	if n, err := strconv.Atoi(os.Getenv("SAVES_SEQUENCES")); err == nil {
		count = n
	}
	did := map[string]int{}
	for seed := first; seed < first+int64(count); seed++ {
		if !t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newSavedPC(t, rand.New(rand.NewSource(seed)))
			for step := range 30 {
				w.act()
				if t.Failed() {
					t.Fatalf("SAVES_SEED=%d, step %d, after:\n%s", seed, step+1, strings.Join(w.log, "\n"))
				}
			}
			for what, n := range w.did {
				did[what] += n
			}
		}) {
			return
		}
	}
	t.Log(did)
}

// savedPC is a computer with what its person decided. Each program keeps its name, so a source that
// answers always says which one it is. internal/saves has the names that change.
type savedPC struct {
	*pc
	rand *rand.Rand
	log  []string
	did  map[string]int
	keys int

	leaves, holds map[string]bool // what they want with their next save by hand
	out, held     map[string]bool // since the last one
	undone        map[string]bool
	back          bool // they went back to an older save, and have not saved by hand since
	unsure        bool // a save by hand while a source failed: one app can be there under two names
}

func newSavedPC(t *testing.T, random *rand.Rand) *savedPC {
	w := &savedPC{rand: random, did: map[string]int{}, leaves: map[string]bool{}, holds: map[string]bool{}, undone: map[string]bool{}}
	w.pc = newPC(t, winApp("msstore", "Player", "1.0"))
	for range 4 {
		w.installOne()
	}
	w.saveByHand()
	w.switchOn(true)
	return w
}

func (w *savedPC) note(format string, args ...any) {
	w.log = append(w.log, fmt.Sprintf(format, args...))
}

var programNames = []string{"Paint", "Notes", "Mixer", "Chess", "Tool", "Radio", "Viewer", "Maps"}

func (w *savedPC) installOne() {
	name := programNames[w.rand.Intn(len(programNames))]
	if !slices.ContainsFunc(w.apps, func(app *pcApp) bool { return app.name == "Example "+name }) {
		source := []string{"winget", "chocolatey", "uninstall_list"}[slices.Index(programNames, name)%3]
		w.apps = append(w.apps, winApp(source, name, "1.0"))
		w.note("install %s", name)
	}
}

// next gives a program a new version, and sometimes another key.
func (w *savedPC) next(app *pcApp) {
	major, _ := strconv.Atoi(strings.TrimSuffix(app.version, ".0"))
	app.version, app.listed = fmt.Sprintf("%d.0", major+1), ""
	if app.source == "winget" && w.rand.Intn(4) == 0 {
		app.listed = app.version + ".77"
	}
	if w.rand.Intn(3) == 0 {
		w.keys++
		app.key = fmt.Sprintf("%s-%d", app.key, w.keys)
		if app.source == "uninstall_list" {
			app.ref = app.key
		}
	}
}

// is finds the program of an app of a save.
func (w *savedPC) is(app keep.App) *pcApp {
	at := slices.IndexFunc(w.apps, func(a *pcApp) bool { return a.publisher == app.Publisher })
	if at < 0 {
		return nil
	}
	return w.apps[at]
}

func (w *savedPC) content() keep.Content { return keptContent(w.newest()) }

func (w *savedPC) saveByHand() {
	var leave []string
	for _, app := range w.apps {
		if w.leaves[app.name] {
			id := app.ref
			if w.fails[app.source] != nil {
				id = app.key // its entry of the uninstall list
			}
			leave = append(leave, wingetIDToManifestID(id))
		}
	}
	w.byHand(func(save *manifest.Manifest) {
		for i, app := range save.Apps {
			if now := w.is(keepApp(app)); now != nil && w.holds[now.name] && (app.SeenSource == "winget" || app.SeenSource == "chocolatey") {
				save.Apps[i].Version = now.version
			}
		}
	}, leave...)
	w.out, w.held, w.back = map[string]bool{}, map[string]bool{}, false
	w.unsure = w.unsure && w.anyFails() || w.anyFails()
	clear(w.undone)
	for _, app := range w.apps {
		w.out[app.name] = w.leaves[app.name]
	}
	w.note("a save by hand without %v", leave)
}

func (w *savedPC) anyFails() bool { return w.fails["winget"] != nil || w.fails["chocolatey"] != nil }

func (w *savedPC) act() {
	var app *pcApp
	if len(w.apps) > 1 {
		app = w.apps[1+w.rand.Intn(len(w.apps)-1)]
	}
	switch n := w.rand.Intn(100); {
	case n < 12:
		w.installOne()
	case n < 17 && app != nil:
		w.apps = slices.DeleteFunc(w.apps, func(a *pcApp) bool { return a == app })
		w.leaves[app.name] = false // whoever installs it again wants it with their next save by hand
		w.note("remove %s", app.name)
	case n < 37 && app != nil:
		w.next(app)
		w.note("%s updates itself to %s, key %s", app.name, app.version, app.key)
	case n < 41:
		source := []string{"winget", "chocolatey"}[w.rand.Intn(2)]
		if w.fails[source] == nil {
			w.fails[source] = errors.New("no answer")
		} else {
			delete(w.fails, source)
		}
		w.note("%s fails: %v", source, w.fails[source])
	case n < 45 && app != nil:
		w.leaves[app.name] = !w.leaves[app.name]
	case n < 48 && app != nil:
		w.holds[app.name] = !w.holds[app.name]
	case n < 53:
		w.saveByHand()
	case n < 63:
		w.localLook()
	case n < 73:
		w.look(false)
	case n < 80:
		w.look(true)
	case n < 90 && app != nil && app.source != "uninstall_list":
		w.update(app)
	case n < 96:
		w.undoNewest()
	default:
		w.goBack()
	}
}

func (w *savedPC) look(byHand bool) {
	before, compared := w.content(), w.compared()
	if byHand {
		clear(w.undone)
	}
	result := w.refresh(SavesFlags{ByHand: byHand})
	w.did["look "+result.Status]++
	w.note("look, by hand %v: %s, %q; %q", byHand, result.Status, waitingLines(result), w.has())
	after := w.content()
	w.kept(before, after)
	if !byHand && !slices.Equal(compared, w.compared()) {
		w.Errorf("a look answered for the person")
	}
	waits := map[string]string{}
	for _, change := range result.NotSaved {
		if app := w.is(keep.App{Publisher: change.Publisher}); app != nil && change.Reason != keep.Gone {
			waits[app.name] = change.Reason
			w.did["waits "+change.Reason]++
		}
	}
	if w.unsure || w.anyFails() {
		return
	}
	for _, app := range w.apps {
		at := slices.IndexFunc(after.Apps, func(a keep.App) bool { return a.Publisher == app.publisher })
		switch why := waits[app.name]; {
		case why != "" || at >= 0 && after.Apps[at].Version == app.version:
		case at < 0 && (w.out[app.name] || w.back):
		default:
			w.Errorf("%s is on version %s, and neither the save nor the answer says it", app.name, app.version)
		}
	}
	if byHand {
		for _, row := range w.scanChanges() {
			if !slices.ContainsFunc(result.NotSaved, func(c WaitingChange) bool { return strings.HasSuffix(row, " "+c.Source+" "+c.Ref) }) {
				w.Errorf("%q is still a change after Save them", row)
			}
		}
	}
}

// localLook is the daily run. It knows Chocolatey and the uninstall list, and of an app of Winget only
// its entry. When an installer begins to write its version in two ways, the save has the text of the
// entry until a look with Winget.
func (w *savedPC) localLook() {
	before, compared := w.content(), w.compared()
	result := w.refresh(SavesFlags{LocalOnly: true})
	w.did["local look "+result.Status]++
	w.note("local look: %s, %q; %q", result.Status, waitingLines(result), w.has())
	after := w.content()
	w.kept(before, after)
	if !slices.Equal(compared, w.compared()) {
		w.Errorf("a local look answered for the person")
	}
	for i, app := range after.Apps {
		now := w.is(app)
		switch {
		case i < len(before.Apps) && before.Apps[i] == app:
			continue
		case i >= len(before.Apps) && app.Source != "chocolatey":
			w.Errorf("nobody can say what the new entry %s is, and the save has it", app.Key)
		case i < len(before.Apps) && before.Apps[i].Source == "uninstall_list" && app.Source == "chocolatey": // now it names the app
		case i < len(before.Apps) && (before.Apps[i].Source != app.Source || before.Apps[i].Ref != app.Ref && app.Source != "uninstall_list"):
			w.Errorf("%+v became %+v", before.Apps[i], app)
		case now == nil:
			w.Errorf("%+v changed, and no program is there", app)
		case app.Version != now.inTheList() && (now.source != "chocolatey" || app.Version != now.version) && !w.unsure:
			w.Errorf("%s has %s, and the save says %s", now.name, now.version, app.Version)
		}
	}
	waits := map[string]bool{}
	for _, change := range result.NotSaved {
		if app := w.is(keep.App{Publisher: change.Publisher}); app != nil && change.Reason != keep.Gone {
			waits[app.name] = true
			w.did["local, waits "+change.Reason]++
		}
	}
	if w.unsure || w.fails["chocolatey"] != nil {
		return
	}
	list, err := keptSavesFn().Read()
	if err != nil {
		w.Fatal(err)
	}
	for _, app := range w.apps {
		at := slices.IndexFunc(after.Apps, func(a keep.App) bool { return a.Publisher == app.publisher })
		twoTexts := at >= 0 && app.source == "winget" && after.Apps[at].Version != after.Apps[at].Listed
		seen := app.source == "msstore" || w.out[app.name] || w.back || slices.ContainsFunc(list.Notes.Seen, seenAs(keep.App{Key: app.key, Publisher: app.publisher}))
		if !waits[app.name] && !twoTexts && !seen && (at < 0 || after.Apps[at].Version != app.version && after.Apps[at].Version != app.inTheList()) {
			w.Errorf("%s is on version %s, and neither the save nor the answer says it", app.name, app.version)
		}
	}
}

// kept says what no command but a save by hand and an undo may do.
func (w *savedPC) kept(before, after keep.Content) {
	for i, app := range after.Apps {
		now := w.is(app)
		if i >= len(before.Apps) {
			if now != nil && w.out[now.name] && !w.unsure {
				w.Errorf("%s was left out and came in", now.name)
			}
			if now != nil && w.undone[now.name] {
				w.Errorf("the undone %s came back by itself", now.name)
			}
			continue
		}
		was := before.Apps[i]
		if was.Held && was != app {
			w.Errorf("%s is held, and the save has %+v and had %+v", was.Name, app, was)
		}
		if now != nil && w.undone[now.name] && was.Version != app.Version && !w.unsure {
			w.Errorf("the undone version of %s came back by itself", now.name)
		}
	}
	if len(after.Apps) < len(before.Apps) || len(after.LeftOut) != len(before.LeftOut) {
		w.Errorf("the save had %+v and has %+v", before, after)
	}
}

func (w *savedPC) update(app *pcApp) {
	before, shown := w.content(), app.version
	number, _ := strconv.Atoi(strings.TrimSuffix(app.version, ".0"))
	row := AvailableUpdate{Source: app.source, Ref: app.ref, Name: app.name, Version: shown, Available: fmt.Sprintf("%d.0", number+1)}
	was := w.undone[app.name]
	delete(w.undone, app.name)
	result := w.install(row)
	status := result.Apps[0].Status
	w.did["update "+status+", save "+result.Save.Status]++
	w.note("update %s: %s %s, save %+v, also %q; %q", app.name, status, result.Apps[0].Reason, *result.Save, alsoLines(result), w.has())
	if status != "updated" {
		w.undone[app.name] = was
	}
	after := w.content()
	w.kept(before, after)
	if len(after.Apps) != len(before.Apps) {
		w.Errorf("a run added an app")
	}
	if w.unsure || w.anyFails() {
		return
	}
	at := slices.IndexFunc(after.Apps, func(a keep.App) bool { return a.Publisher == app.publisher })
	if status == "updated" && at >= 0 && after.Apps[at].Version != app.version {
		w.Errorf("%s is updated to %s, and the save has %s", app.name, app.version, after.Apps[at].Version)
	}
}

func (w *savedPC) undoNewest() {
	newest := w.list().History
	at := slices.IndexFunc(newest, func(s SavedState) bool { return s.Current })
	if !newest[at].CanUndo {
		return
	}
	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: newest[at].ID}); err != nil {
		w.Fatalf("undo: %+v", err)
	}
	for _, change := range newest[at].Changes {
		if app := w.is(keep.App{Publisher: change.Publisher}); app != nil {
			w.undone[app.name] = true
		}
	}
	w.did["undo"]++
	w.note("undo %s; %q", newest[at].ID, w.has())
	w.later()
}

func (w *savedPC) goBack() {
	list := w.list()
	at := slices.IndexFunc(list.History, func(s SavedState) bool { return s.CanGoBack })
	if at < 0 {
		return
	}
	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: list.Newest.ID, To: list.History[at].ID}); err != nil {
		w.Fatalf("go back: %+v", err)
	}
	w.back = true
	// What that save has is taken in again.
	for _, app := range w.content().Apps {
		if now := w.is(app); now != nil {
			w.out[now.name] = false
		}
	}
	w.did["go back to "+string(list.History[at].Kind)]++
	w.note("go back to %s; %q", list.History[at].ID, w.has())
	w.later()
}
