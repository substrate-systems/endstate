// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package saves

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/keep"
)

// This test does random things to a computer and its saves with the real store and the real rules of
// the package keep. After each step it checks what a person can expect, in the words of the person:
//
//   - My last save by hand is always there, and an automatic save never takes the file of one by hand.
//   - A save that I chose, made or went back to, survives my next saves.
//   - What I left out stays out until I take it in.
//   - What I took in, and what the save that I went back to leaves out, is named until I decide.
//   - What I undid does not come back by itself.
//   - Nothing that my file has is missing from the kept save without a word.
//   - Settings that could not be read are named, with the save that I would look for them in.
//   - A version that I hold stays.
//
// The test knows which program each entry really is. The rules know only what the sources say: a
// source can fail, an installer can bring a new key and a new name, a program can get another
// publisher, and two versions of one program share a name.
//
// SAVES_SEED repeats one sequence, or starts with it when SAVES_SEQUENCES says how many run.
// SAVES_STEPS sets their length.
func TestSequences(t *testing.T) {
	first, count := uint64(1), 40
	if seed, err := strconv.ParseUint(os.Getenv("SAVES_SEED"), 10, 64); err == nil {
		first, count = seed, 1
	}
	if n, err := strconv.Atoi(os.Getenv("SAVES_SEQUENCES")); err == nil {
		count = n
	}
	did := map[string]int{}
	for seed := first; seed < first+uint64(count); seed++ {
		steps := 60
		if seed%40 == 0 {
			steps = 400 // so many that saves leave the list
		}
		if n, err := strconv.Atoi(os.Getenv("SAVES_STEPS")); err == nil {
			steps = n
		}
		// Each sequence is a test of its own, so that its files go when it ends.
		if !t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t, seed)
			w.long = steps > 100
			for step := range steps {
				w.act()
				w.check()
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
	t.Logf("%d sequences: %v", count, did)
	if count >= 40 {
		for _, what := range []string{
			"by_hand", "by_hand, of a look before", "by_hand, older than the last one", "the same file again", "automatic", "update", "answer", "undo", "go back", "start over", "stopped, old", "stopped, new",
			"carried", "savedIn", "refused, damaged file", "out of the list", "taken in, not kept", "new key", "new name", "new publisher", "left out there, taken in later",
			"update, nothing to save",
			"waits, " + keep.Undone, "waits, " + keep.Held, "waits, " + keep.MayBeLeftOut, "waits, " + keep.NeedFullLook, "waits, " + keep.Uncertain,
		} {
			if did[what] == 0 {
				t.Errorf("no sequence had %q", what)
			}
		}
	}
}

// program is what is really on the computer.
type program struct {
	source, title string
	publisher     string
	key           int // a new installer can bring a new one
	version       int
	settings      int
	unreadable    bool
}

// everyProgram has two pairs of programs that differ only in the version in their name.
var everyProgram = map[string][2]string{
	"wa": {"winget", "paint"}, "wb": {"winget", "music"}, "w11": {"winget", "studio"}, "w12": {"winget", "studio"},
	"ca": {"chocolatey", "notes"}, "cb": {"chocolatey", "maps"},
	"ua": {"uninstall_list", "chess"}, "u11": {"uninstall_list", "camera"}, "u12": {"uninstall_list", "camera"},
}

// realName is the program behind an entry. The rules cannot ask this.
func realName(ref string) string {
	name, _, _ := strings.Cut(ref, "-")
	return name
}

func (p *program) app(name string, fails bool) keep.App {
	version := fmt.Sprintf("%d.0", p.version)
	app := keep.App{
		Source: p.source, Ref: name, Key: fmt.Sprintf("%s-%d", name, p.key), Publisher: p.publisher,
		Name: p.title + " " + version, Title: p.title, Install: p.source + "/" + name, Version: version,
	}
	if fails || p.source == "uninstall_list" {
		app.Source, app.Ref, app.Install = "uninstall_list", app.Key, ""
	}
	return app
}

// content is what the file of a save holds.
type content struct {
	Apps     []keep.App
	LeftOut  []keep.App
	Settings map[string]int // by the real name
}

func (c content) String() string {
	var out strings.Builder
	for _, app := range c.Apps {
		fmt.Fprintf(&out, "%s:%s(%s) ", app.Source[:2], app.Ref, app.Key)
	}
	out.WriteString("left out")
	for _, app := range c.LeftOut {
		fmt.Fprintf(&out, " %s:%s(%s)", app.Source[:2], app.Ref, app.Key)
	}
	return out.String()
}

func (c content) clone() content {
	return content{slices.Clone(c.Apps), slices.Clone(c.LeftOut), maps.Clone(c.Settings)}
}

func (c content) rules() keep.Content { return keep.Content{Apps: c.Apps, LeftOut: c.LeftOut} }

func in(apps []keep.App, name string) int {
	return slices.IndexFunc(apps, func(app keep.App) bool { return realName(app.Ref) == name })
}

type notChecked struct {
	Sources  []string
	Apps     []string
	NotKept  []string
	Settings map[string]string // the program, and savedIn
}

// made is what the test itself remembers of a save.
type made struct {
	id, before string
	kind       Kind
	at         time.Time
	hash       string // of the person's file
	content    content
	answered   content
	answeredAt time.Time
	missing    notChecked
	keeps      []string
	undone     bool
	lost       bool // its files went at a time when no rule named it
	unlisted   bool // the list of 50 is too short for it
}

// taken is a file of the person that a capture has just made, with what the computer was then.
type taken struct {
	at       time.Time
	file     content
	computer map[string]*program // the programs themselves: one that is installed again is another one
	then     map[string]program
	fails    map[string]bool
	path     string
}

type world struct {
	t   *testing.T
	r   *rand.Rand
	s   *Store
	now int
	log []string
	did map[string]int

	computer map[string]*program
	keys     int
	fails    map[string]bool

	// What the person wants with their next save by hand.
	leaves, holds map[string]bool
	// What the person can expect of the saves.
	out     map[string]bool      // left out, and not taken in since
	decided map[string]bool      // the same directly after the last save by hand
	last    content              // of that save
	waiting map[string]time.Time // undone, and not answered since
	chose   []string             // the saves that they made by hand or went back to, the last first

	looked  *taken  // a capture that only showed what is there
	saves   []*made // the newest first
	current string
	left    string
	bad     map[string]bool // names of files that the test damaged
	renewed map[string]bool // saves without files that a new save of the same file replaced
	aside   []string        // texts that must be in a folder for damage
	damaged bool
	long    bool // its list stays whole, so that it can get long
	trimmed bool // the last write was one that deletes files
}

func newWorld(t *testing.T, seed uint64) *world {
	w := &world{
		t: t, r: rand.New(rand.NewPCG(seed, 7)), s: newStore(t), did: map[string]int{}, computer: map[string]*program{},
		leaves: map[string]bool{}, holds: map[string]bool{}, fails: map[string]bool{}, out: map[string]bool{}, decided: map[string]bool{},
		waiting: map[string]time.Time{}, bad: map[string]bool{}, renewed: map[string]bool{},
	}
	for _, name := range []string{"wa", "ca", "u11", "w11"} {
		w.install(name)
	}
	return w
}

func (w *world) install(name string) {
	w.keys++
	title := everyProgram[name][1] // some publishers have more than one program
	w.computer[name] = &program{everyProgram[name][0], title, "Example " + title[:1], w.keys, 1 + w.r.IntN(3), w.r.IntN(3), false}
}

func (w *world) newVersion(name string) {
	there, title := w.computer[name], everyProgram[name][1]
	there.version++
	sold := strings.HasPrefix(there.publisher, "Other")
	switch n := w.r.IntN(30); {
	case n < 10:
		w.keys++
		there.key = w.keys
		w.did["new key"]++
		if n >= 4 {
			name, _, _ := strings.Cut(there.title, " q16")
			there.title = fmt.Sprintf("%s q16 (2031-06-%02d)", name, w.keys%30)
			w.did["new name"]++
		}
		// With another publisher as well, nothing would be left to know it by.
		if n >= 7 && !sold {
			there.title = title + " " + pick(w.r, []string{"pro", "lite", "plus"})
		}
	case n < 12 && strings.Trim(there.title, "0123456789-() q") == title:
		there.publisher = "Other " + title
		w.did["new publisher"]++
	}
}

// reading is what the sources say now.
func (w *world) reading() (apps []keep.App) {
	for _, name := range sorted(w.computer) {
		apps = append(apps, w.computer[name].app(name, w.fails[w.computer[name].source]))
	}
	return apps
}

func pick[T any](r *rand.Rand, from []T) T { return from[r.IntN(len(from))] }

func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func (w *world) note(format string, args ...any) { w.log = append(w.log, fmt.Sprintf(format, args...)) }

func (w *world) act() {
	w.trimmed = false
	w.now += w.r.IntN(3) // two saves can have the same time
	name := pick(w.r, sorted(everyProgram))
	there := w.computer[name]
	switch n := w.r.IntN(100); {
	case n < 10 && there == nil:
		w.install(name)
		w.note("install %s %+v", name, *w.computer[name])
	case n < 24 && there != nil:
		w.newVersion(name)
		w.note("%s updates itself: %+v", name, *there)
	case n < 27 && there != nil:
		delete(w.computer, name)
		delete(w.out, name) // whoever installs it again wants it
		delete(w.decided, name)
		delete(w.leaves, name)
		w.note("remove %s", name)
	case n < 29 && there != nil:
		there.settings++
		w.note("%s has the settings %d", name, there.settings)
	case n < 33 && there != nil:
		there.unreadable = !there.unreadable
		w.note("settings of %s unreadable: %v", name, there.unreadable)
	case n < 37:
		source := pick(w.r, []string{"winget", "chocolatey"})
		w.fails[source] = !w.fails[source]
		w.note("%s fails: %v", source, w.fails[source])
	case n < 41 && there != nil:
		w.leaves[name] = !w.leaves[name]
		w.note("the person wants to leave out %s: %v", name, w.leaves[name])
	case n < 43:
		w.holds[name] = !w.holds[name]
		w.note("the person wants to hold %s: %v", name, w.holds[name])
	case n < 44:
		w.damage()
	case n < 46:
		w.note("look")
		w.looked = w.capture()
	case n < 49 && w.looked != nil:
		w.note("save what the look found at %s", w.looked.at.Format(time.TimeOnly))
		w.byHand(w.looked)
	case n < 53:
		w.byHand(w.capture())
	case n < 75:
		w.look(false, w.now%3 == 0)
	case n < 79:
		w.look(true, false)
	case n < 85:
		w.update(name)
	case n < 91:
		w.undo()
	default:
		w.goBack()
	}
}

// write does one write of the store. One time in five it stops at a random step of it, like a
// power cut. It says whether the write counts.
func (w *world) write(what string, do func() (List, error)) (List, bool) {
	before, readErr := w.s.Read()
	stopAt, steps := w.r.IntN(12), 0
	stops := w.r.IntN(5) == 0
	type stop struct{}
	var list List
	var err error
	stoppedNow := func() (stopped bool) {
		defer func() {
			if reason := recover(); reason != nil {
				if _, mine := reason.(stop); !mine {
					panic(reason)
				}
				stopped = true
			}
		}()
		w.s.hook = func(string) {
			if steps++; stops && steps > stopAt {
				panic(stop{})
			}
		}
		list, err = do()
		return false
	}()
	w.s.hook = nil
	if !stoppedNow {
		if err != nil {
			w.t.Errorf("%s: %v", what, err)
			return List{}, false
		}
		w.did[what]++
		w.note("%s", what)
		return list, true
	}
	list, err = w.s.Read()
	switch {
	case errors.Is(err, ErrDamaged) && errors.Is(readErr, ErrDamaged):
		w.did["still damaged"]++
	case err != nil:
		w.t.Errorf("%s stopped at step %d: %v", what, steps, err)
	case readErr == nil && list.Revision == before.Revision:
		equal(w.t, "list after a stop", list, before)
		w.did["stopped, old"]++
	default:
		w.did["stopped, new"]++
		w.note("%s, stopped at step %d after the list", what, steps)
		return list, true
	}
	w.note("%s, stopped at step %d before the list", what, steps)
	return List{}, false
}

func (w *world) read() List {
	list, err := w.s.Read()
	if err != nil {
		w.t.Errorf("read: %v", err)
	}
	return list
}

func (w *world) find(id string) *made {
	for _, save := range w.saves {
		if save.id == id {
			return save
		}
	}
	return nil
}

// load reads the file of a save back, as a command does. It gives nil for one that is not whole.
func (w *world) load(list List, id string) *content {
	save, _ := list.find(id)
	if !save.hasFiles() || w.s.verify(save) != nil {
		return nil
	}
	raw, err := os.ReadFile(w.s.Path(*save.File))
	var c content
	if err != nil || json.Unmarshal(raw, &c) != nil {
		w.t.Errorf("the file of %s cannot be read", id)
		return nil
	}
	return &c
}

func (w *world) file(c content) string {
	raw, err := json.Marshal(c)
	ok(w.t, err)
	return source(w.t, string(raw))
}

func (w *world) at() time.Time { return minute(w.now) }

// capture makes the file of the person. That is no save by hand yet.
func (w *world) capture() *taken {
	var last, before []keep.App
	if !w.damaged {
		list := w.read()
		last = list.Last.LeftOut
		if c := w.load(list, w.current); c != nil {
			before = c.LeftOut
		}
	}
	c := &taken{at: w.at(), computer: maps.Clone(w.computer), then: map[string]program{}, fails: maps.Clone(w.fails)}
	for name, there := range w.computer {
		c.then[name] = *there
	}
	// While a source fails, a program can have another name in the file than the one that they left out,
	// and then they can miss that it is the same.
	c.file.Settings = map[string]int{}
	for _, app := range w.reading() {
		name := realName(app.Ref)
		known := slices.ContainsFunc(slices.Concat(before, last), func(l keep.App) bool { return l.Source == app.Source && l.Ref == app.Ref })
		misses := w.fails[w.computer[name].source] && !known && w.r.IntN(2) == 0
		if w.leaves[name] && !misses {
			c.file.LeftOut = append(c.file.LeftOut, app)
			continue
		}
		app.Held = w.holds[name]
		c.file.Apps = append(c.file.Apps, app)
		if !w.computer[name].unreadable {
			c.file.Settings[name] = w.computer[name].settings
		}
	}
	c.path = w.file(c.file)
	return c
}

// byHand puts a file of the person into the kept saves, as the command does that they press Save with.
func (w *world) byHand(from *taken) {
	raw, err := os.ReadFile(from.path)
	ok(w.t, err)
	hash := sha(string(raw) + from.at.String()) // a real file has its time in it
	list, base, older := List{}, content{}, false
	if !w.damaged {
		list = w.read()
		if save, there := list.OfFile(hash); there {
			equal(w.t, "the save of the same file", save.ID, w.ofFile(hash).id)
			w.did["the same file again"]++
			return
		}
		older = slices.ContainsFunc(w.saves, func(save *made) bool { return save.kind == ByHand && !save.unlisted && save.at.After(from.at) })
		equal(w.t, "Older", list.Older(from.at), older)
		before, _ := list.CurrentAt(from.at)
		equal(w.t, "CurrentAt", before.ID, w.currentAt(list, from.at))
		if c := w.load(list, before.ID); c != nil {
			base = *c
		}
	}
	file, last := from.file, list.Last.LeftOut
	if older {
		last = nil // they left that out later
	}
	missing := notChecked{Settings: map[string]string{}}
	for _, source := range sorted(from.fails) {
		if from.fails[source] {
			missing.Sources = append(missing.Sources, source)
		}
	}
	if !older {
		for _, app := range file.Apps {
			if slices.ContainsFunc(slices.Concat(base.LeftOut, last), func(l keep.App) bool { return l.Source == app.Source && l.Ref == app.Ref }) {
				delete(w.out, realName(app.Ref)) // it is there under the name that they left out before, so they take it in
			}
		}
		if len(base.Apps)+len(base.LeftOut) == 0 {
			// Without the save before, nobody knows more of it than the list does.
			maps.DeleteFunc(w.out, func(name string, _ bool) bool { return in(list.Last.LeftOut, name) < 0 })
		}
	}

	kept := keep.ByHand(file.rules(), base.rules(), last, from.fails)
	c := content{LeftOut: kept.LeftOut, Settings: map[string]int{}}
	for i, app := range file.Apps {
		if !slices.Contains(kept.Drop, i) {
			c.Apps = append(c.Apps, app)
		}
	}
	for _, app := range kept.NotKept {
		missing.NotKept = append(missing.NotKept, realName(app.Ref))
		w.did["taken in, not kept"]++
	}
	for _, i := range kept.Take {
		c.Apps = append(c.Apps, base.Apps[i])
		missing.Apps = append(missing.Apps, realName(base.Apps[i].Ref))
		w.did["carried"]++
	}

	var keeps []string
	for _, app := range c.Apps {
		name := realName(app.Ref)
		if settings, has := file.Settings[name]; has && !slices.Contains(missing.Apps, name) {
			c.Settings[name] = settings
			continue
		}
		missing.Settings[name] = ""
		for _, save := range list.ByChoice() {
			earlier := w.load(list, save.ID)
			if earlier == nil {
				continue
			}
			if settings, had := earlier.Settings[name]; had {
				missing.Settings[name] = save.ID
				keeps = append(keeps, save.ID)
				w.did["savedIn"]++
				if mine, had := base.Settings[name]; had && !older && settings != mine {
					w.t.Errorf("%s has the settings %d of %s, and the save that I chose had %d", save.ID, settings, name, mine)
				}
				break
			}
		}
	}
	slices.Sort(keeps)
	keeps = slices.Compact(keeps)
	raw, _ = json.Marshal(missing)
	save := NewSave{
		Kind: ByHand, At: from.at, File: w.file(c), Apps: len(c.Apps), NotChecked: raw, Keeps: keeps, Content: c.rules(),
		PersonFile: from.path, PersonHash: hash,
	}
	what, do := "by_hand", func() (List, error) { return w.s.Add(list, save, list.Notes) }
	switch {
	case w.damaged:
		what, do = "start over", func() (List, error) { return w.s.StartOver(save, Notes{}) }
	case older:
		what = "by_hand, older than the last one"
	case from == w.looked:
		what = "by_hand, of a look before"
	}
	done, counts := w.write(what, do)
	if !counts {
		return
	}
	if w.damaged {
		w.saves, w.chose, w.damaged, w.current = nil, nil, false, ""
		clear(w.waiting)
	}
	w.checkFile(from, base, c, missing, older)
	m := &made{kind: ByHand, at: from.at, hash: hash, content: c, answered: c, answeredAt: from.at, missing: missing, keeps: keeps}
	m.before = w.currentAt(list, from.at)
	if gone := w.ofFile(hash); gone != nil {
		w.did["the same file, and its save was gone"]++
		w.renewed[gone.id] = true
		w.saves = slices.DeleteFunc(w.saves, func(save *made) bool { return save == gone })
		w.chose = slices.DeleteFunc(w.chose, func(id string) bool { return id == gone.id })
	}
	saved, there := done.OfFile(hash)
	if !there {
		w.t.Errorf("the save of the person's file has no file")
	}
	m.id = saved.ID
	delete(w.renewed, m.id)
	w.added(done, m, older)
	if older {
		last := slices.IndexFunc(w.chose, func(id string) bool { return w.find(id).kind == ByHand })
		w.chose = slices.Insert(w.chose, last+1, m.id)
		return
	}
	w.chosen(m.id)
	clear(w.out) // a save by hand decides about everything
	for _, app := range c.LeftOut {
		if name := realName(app.Ref); w.computer[name] != nil && from.computer[name] == w.computer[name] {
			w.out[name] = true
		}
	}
	w.left, w.decided, w.last = "", maps.Clone(w.out), c
	maps.DeleteFunc(w.waiting, func(_ string, since time.Time) bool { return !since.After(from.at) })
}

func (w *world) ofFile(hash string) *made {
	for _, save := range w.saves {
		if save.hash == hash && !save.unlisted {
			return save
		}
	}
	return nil
}

// currentAt is the save that counted at a time, as far back as saves still have their files.
func (w *world) currentAt(list List, at time.Time) string {
	kept := w.keptNow(list)
	for save := w.find(w.current); save != nil && !save.unlisted; save = w.find(save.before) {
		if kept[save.id] && !save.at.After(at) {
			return save.id
		}
	}
	return ""
}

// checkFile compares the kept copy with the file of the person and with the save before.
func (w *world) checkFile(from *taken, base, c content, missing notChecked, older bool) {
	unclear := func(name string) bool { return w.unclear(name, base, from.then) }
	for _, app := range from.file.Apps {
		name := realName(app.Ref)
		// The name alone is not enough: the kept save can have the program under an older key, and nobody
		// can say that it is the same.
		if !slices.ContainsFunc(c.Apps, app.Is) && !slices.Contains(missing.NotKept, name) {
			w.t.Errorf("%s is in my file and missing from the kept save without a word", name)
		}
	}
	for _, app := range base.Apps {
		name := realName(app.Ref)
		if from.fails[app.Source] && in(c.Apps, name) < 0 && in(c.LeftOut, name) < 0 {
			w.t.Errorf("%s was in the save before, its source fails, and it is lost", name)
		}
	}
	for i, app := range c.Apps {
		name := realName(app.Ref)
		if in(c.Apps, name) != i && !unclear(name) {
			w.t.Errorf("%s is in the kept save twice", name)
		}
		if in(c.LeftOut, name) >= 0 && !unclear(name) {
			w.t.Errorf("%s is left out and in the kept save", name)
		}
		same := from.computer[name] != nil && from.computer[name] == w.computer[name]
		if w.out[name] && !older && same && from.fails[w.computer[name].source] && !unclear(name) {
			w.t.Errorf("%s was left out, its source fails, and it came in", name)
		}
	}
	for name := range from.then {
		if in(c.LeftOut, name) < 0 && in(c.Apps, name) < 0 && !slices.Contains(missing.NotKept, name) {
			w.t.Errorf("%s was there, and nothing names it", name)
		}
	}
}

// unclear says that a program has another name or publisher now and also another entry, that two
// versions of one program both have a key that the save before does not have, or that it has two of
// which none has its key any more. Then nobody can say which one is which. What came in twice that way
// stays until a source names it.
func (w *world) unclear(name string, base content, computer map[string]program) bool {
	fresh := 0
	before := slices.Concat(base.Apps, base.LeftOut)
	for _, app := range before {
		if realName(app.Ref) == name {
			fresh++
		}
	}
	all := append(slices.Clone(before), keep.StillOut(base.rules(), w.last.LeftOut)...)
	keys := map[string]bool{} // their last save by hand can have left it out under a third one
	for _, app := range all {
		if realName(app.Ref) == name {
			keys[app.Key] = true
		}
	}
	if fresh > 1 || len(keys) > 1 {
		return true
	}
	gone := map[string]bool{}
	for _, app := range all {
		of := realName(app.Ref)
		there, is := computer[of]
		now := there.app(of, false)
		if everyProgram[of][1] == everyProgram[name][1] && (!is || now.Key != app.Key || now.Publisher != app.Publisher) {
			gone[of] = true
		}
		// Their last save by hand left it out as it is now, and the save that they went back to has it as it was.
		if of == name && is && now.Key != app.Key && slices.ContainsFunc(w.last.LeftOut, func(l keep.App) bool { return l.Key == now.Key }) {
			return true
		}
		if of == name && is && (now.Publisher != app.Publisher || now.Key != app.Key && now.Title != app.Title) {
			return true
		}
	}
	if len(gone) > 1 {
		return true
	}
	fresh = 0
	for other, there := range computer {
		key := there.app(other, false).Key
		had := slices.ContainsFunc(before, func(app keep.App) bool { return app.Key == key })
		if everyProgram[other][1] == everyProgram[name][1] && !had {
			fresh++
		}
	}
	if fresh > 1 {
		w.did["unclear"]++
	}
	return fresh > 1
}

// nowThere is the computer as unclear takes it.
func (w *world) nowThere() map[string]program {
	there := map[string]program{}
	for name, program := range w.computer {
		there[name] = *program
	}
	return there
}

func (w *world) chosen(id string) {
	w.chose = append([]string{id}, slices.DeleteFunc(w.chose, func(other string) bool { return other == id })...)
}

func (w *world) added(list List, save *made, older bool) {
	if w.find(save.id) != nil {
		w.t.Errorf("the ID %s is used twice", save.id)
	}
	place := slices.IndexFunc(w.saves, func(s *made) bool { return !s.at.After(save.at) })
	if place < 0 {
		place = len(w.saves)
	}
	w.saves = slices.Insert(w.saves, place, save)
	w.trimmed = true
	if older {
		w.note("  it is %s, and %s stays: %s", save.id, w.current, save.content)
		return
	}
	w.current = save.id
	w.note("  it is %s: %s", save.id, save.content)
	if list.CanUndo() != (save.kind != ByHand) {
		w.t.Errorf("CanUndo is %v directly after a save of kind %s", list.CanUndo(), save.kind)
	}
}

// base gives the newest save for a write that builds on it. A damaged one is refused.
func (w *world) base() (List, content, bool) {
	if w.damaged || w.current == "" {
		return List{}, content{}, false
	}
	list := w.read()
	if c := w.load(list, w.current); c != nil {
		return list, *c, true
	}
	_, err := w.s.Add(list, NewSave{Kind: Automatic, At: w.at(), File: source(w.t, "x")}, list.Notes)
	is(w.t, err, ErrDamaged)
	w.did["refused, damaged file"]++
	return List{}, content{}, false
}

// localRules gives the differences of a look that does not ask Winget. The entry of each program has its
// version.
func (w *world) localRules(base content, last keep.Content, undone []keep.App) ([]keep.Difference, []keep.App) {
	fails := map[string]bool{"winget": true, "chocolatey": w.fails["chocolatey"]}
	var found []keep.App
	for _, name := range sorted(w.computer) {
		app := w.computer[name].app(name, fails[w.computer[name].source])
		app.Listed = app.Version
		found = append(found, app)
	}
	save := base.rules()
	save.Apps = slices.Clone(save.Apps)
	for i := range save.Apps {
		save.Apps[i].Listed = save.Apps[i].Version
	}
	differences, found := keep.LocalLook(save, found, fails, last, undone, []string{"winget"})
	for i := range found {
		found[i].Listed = ""
	}
	w.did["local looks"]++
	return differences, found
}

// look is an automatic save, or the answer to what waits.
func (w *world) look(answers, local bool) {
	list, base, there := w.base()
	if !there {
		return
	}
	var undone []keep.App
	for _, block := range list.Notes.Blocked {
		if !answers {
			undone = append(undone, block.App())
		}
	}
	found := w.reading()
	c := base.clone()
	var changes []Change
	asked := map[string]bool{}
	differences := keep.Look(base.rules(), found, w.fails, list.Last, undone)
	if local {
		differences, found = w.localRules(base, list.Last, undone)
	}
	for _, d := range differences {
		if d.Wait != "" {
			w.did["waits, "+d.Wait]++
			if d.Wait == keep.MayBeLeftOut || d.Wait == keep.NeedFullLook || d.Wait == keep.Uncertain && d.Found >= 0 { // the second one until its source answers
				asked[realName(found[d.Found].Ref)] = true
			}
			if d.Wait == keep.Gone {
				if name := realName(base.Apps[d.Saved].Ref); w.computer[name] != nil && !w.unclear(name, base, w.nowThere()) {
					w.t.Errorf("%s is there, and the look says that it is gone", name)
				}
			}
			continue
		}
		changes = append(changes, d.Change(base.rules(), found))
		app := found[d.Found]
		if d.Saved < 0 {
			c.Apps = append(c.Apps, app)
			continue
		}
		old, now := realName(base.Apps[d.Saved].Ref), realName(app.Ref)
		if old != now {
			delete(c.Settings, old) // the test knows settings by the program
		}
		if there := w.computer[old]; old != now && there != nil && !w.unclear(old, base, w.nowThere()) {
			w.t.Errorf("%s took the place of %s, which is still there", now, old)
		}
		c.Apps[d.Saved] = app
	}
	for _, app := range base.LeftOut {
		name := realName(app.Ref)
		if w.computer[name] == nil || in(w.last.Apps, name) < 0 || in(base.Apps, name) >= 0 || in(c.Apps, name) >= 0 && w.unclear(name, base, w.nowThere()) {
			continue
		}
		w.did["left out there, taken in later"]++
		if !asked[name] {
			w.t.Errorf("%s is left out in the save that I went back to, I took it in later, and nothing names it", name)
		}
	}
	current := w.find(w.current)
	kind, notes := Automatic, list.Notes
	save := NewSave{At: w.at(), File: w.file(c), Changes: changes, Apps: len(c.Apps)}
	if answers {
		kind, notes.Blocked = Answer, nil
		save.Answers = changes
	} else if len(changes) == 0 {
		return
	} else {
		save.Unanswered = keep.Unanswered(current.answered.rules(), c.rules())
	}
	save.Kind = kind
	done, counts := w.write(string(kind), func() (List, error) { return w.s.Add(list, save, notes) })
	if !counts {
		return
	}
	w.checkLook(base, c, answers)
	m := &made{id: done.Current, at: w.at(), kind: kind, before: w.current, content: c, answered: c, answeredAt: w.at(), keeps: current.keeps}
	if answers {
		clear(w.waiting)
	} else {
		m.answered, m.answeredAt = current.answered, current.answeredAt
	}
	w.added(done, m, false)
}

// checkLook says what a look must not do.
func (w *world) checkLook(base, c content, answers bool) {
	for i, app := range c.Apps {
		name := realName(app.Ref)
		before := in(base.Apps, name)
		if w.out[name] && before < 0 {
			w.t.Errorf("%s was left out and came in by itself", name)
		}
		if _, waits := w.waiting[name]; !answers && waits && (before < 0 || base.Apps[before] != c.Apps[before]) {
			w.t.Errorf("the undone change of %s came back by itself", name)
		}
		if before >= 0 && base.Apps[before].Held && base.Apps[before] != c.Apps[before] {
			w.t.Errorf("%s is held and moved", name)
		}
		if first := in(c.Apps, name); first != i && in(base.Apps, name) == first && !w.unclear(name, base, w.nowThere()) {
			w.t.Errorf("%s came in twice", name)
		}
	}
	for _, app := range base.Apps {
		name := realName(app.Ref)
		if in(c.Apps, name) < 0 && w.computer[name] != nil && !w.unclear(name, base, w.nowThere()) {
			w.t.Errorf("%s left the save by itself", name)
		}
	}
}

// update is one app through the command that installs updates.
func (w *world) update(name string) {
	list, base, there := w.base()
	program := w.computer[name]
	if !there || program == nil || program.source == "uninstall_list" || w.fails[program.source] {
		return
	}
	if at := slices.IndexFunc(base.Apps, program.app(name, false).Is); at >= 0 && base.Apps[at].Held {
		return
	}
	w.newVersion(name)
	w.note("the person updates %s to %d", name, program.version)
	mine := program.app(name, false)
	if w.r.IntN(4) == 0 {
		source := pick(w.r, []string{"winget", "chocolatey"})
		w.fails[source] = !w.fails[source]
		w.note("%s fails after the run: %v", source, w.fails[source])
	}
	current, found := w.find(w.current), w.reading()
	var undone []keep.App
	for _, block := range list.Notes.Blocked {
		undone = append(undone, block.App())
	}
	inNewest, inAnswered := keep.Renewal(base.rules(), current.answered.rules(), found, w.fails, list.Last, undone, []keep.App{mine})
	c, answered := base.clone(), current.answered.clone()
	var changes []Change
	for _, d := range inNewest {
		changes = append(changes, d.Change(base.rules(), found))
		c.Apps[d.Saved] = found[d.Found]
	}
	for _, d := range inAnswered {
		answered.Apps[d.Saved] = found[d.Found]
	}
	notes := list.Notes
	notes.Blocked = slices.DeleteFunc(slices.Clone(notes.Blocked), func(b Block) bool { return b.App().Is(mine) })
	if len(inNewest)+len(inAnswered) == 0 {
		if len(notes.Blocked) < len(list.Notes.Blocked) {
			if _, counts := w.write("update, nothing to save", func() (List, error) { return w.s.Note(list, notes) }); counts {
				delete(w.waiting, name)
			}
		}
		return
	}
	done, counts := w.write("update", func() (List, error) {
		return w.s.Add(list, NewSave{
			Kind: Update, At: w.at(), File: w.file(c), Answered: w.file(answered), Apps: len(c.Apps), Changes: changes, Unanswered: keep.Unanswered(answered.rules(), c.rules()),
		}, notes)
	})
	if counts {
		delete(w.waiting, name)
		w.checkRun(name, base, c)
		w.checkRun(name, current.answered, answered)
		w.added(done, &made{id: done.Current, at: w.at(), kind: Update, before: w.current, content: c, answered: answered, answeredAt: w.at(), keeps: current.keeps}, false)
	}
}

// checkRun says what a run of updates may do to a save.
func (w *world) checkRun(updated string, base, c content) {
	w.checkLook(base, c, false)
	if len(c.Apps) != len(base.Apps) || len(c.LeftOut) != len(base.LeftOut) || !maps.Equal(c.Settings, base.Settings) {
		w.t.Errorf("a run did more than write versions: %s", c)
	}
	now := w.computer[updated].app(updated, false)
	i := slices.IndexFunc(base.Apps, now.Is) // an entry of the uninstall list can have got another key
	if i >= 0 && !w.fails[now.Source] && !w.unclear(updated, base, w.nowThere()) && c.Apps[i].Version != now.Version {
		w.t.Errorf("the run updated %s, and the save has %s", updated, c.Apps[i].Version)
	}
}

func (w *world) undo() {
	if w.damaged || w.current == "" {
		return
	}
	list, current := w.read(), w.find(w.current)
	before := w.find(current.before)
	can := current.kind != ByHand && before != nil && w.keptNow(list)[before.id]
	equal(w.t, "CanUndo", list.CanUndo(), can)
	if !can {
		_, err := w.s.Undo(list, w.current, w.at())
		is(w.t, err, ErrNotNewest)
		return
	}
	if w.load(list, before.id) == nil {
		_, err := w.s.Undo(list, w.current, w.at())
		is(w.t, err, ErrDamaged)
		return
	}
	entry, _ := list.CurrentSave()
	if _, counts := w.write("undo", func() (List, error) { return w.s.Undo(list, w.current, w.at()) }); !counts {
		return
	}
	for _, change := range entry.Changes {
		w.waiting[realName(change.Ref)] = w.at()
	}
	current.undone, w.current = true, before.id
}

func (w *world) goBack() {
	if w.damaged || w.current == "" {
		return
	}
	list := w.read()
	kept := w.keptNow(list)
	var targets []string
	for _, save := range w.saves {
		can := save.id != w.current && kept[save.id] && (save.kind == ByHand || save.id == w.left || slices.Contains(w.lastChoices(), save.id))
		equal(w.t, "CanGoBack "+save.id, list.CanGoBack(save.id), can)
		if can {
			targets = append(targets, save.id)
		}
	}
	if len(targets) == 0 {
		return
	}
	to := pick(w.r, targets)
	if w.load(list, to) == nil {
		_, err := w.s.GoBack(list, w.current, to, w.at())
		is(w.t, err, ErrDamaged)
		return
	}
	blocked := list.Notes.Blocked
	done, counts := w.write("go back", func() (List, error) { return w.s.GoBack(list, w.current, to, w.at()) })
	if !counts {
		return
	}
	equal(w.t, "blocks", done.Notes.Blocked, blocked)
	w.find(w.current).undone, w.find(to).undone = true, false
	w.left, w.current = w.current, to
	w.chosen(to)
	// The person chose this save, so what it has is taken in. What it leaves out is left out, unless they
	// took it in later: then nobody knows, and each look has to ask. For the rest, their last save by hand
	// still says what they want.
	w.out = maps.Clone(w.decided)
	for _, app := range w.find(to).content.Apps {
		delete(w.out, realName(app.Ref))
	}
	for _, app := range w.find(to).content.LeftOut {
		if name := realName(app.Ref); w.computer[name] != nil && in(w.last.Apps, name) < 0 {
			w.out[name] = true
		}
	}
}

// lastChoices are the last three saves by hand that the person made or went back to, and the last
// other save that they went back to. It asks the whole history of the person, and not the list.
func (w *world) lastChoices() (ids []string) {
	byHand := 0
	other := slices.IndexFunc(w.chose, func(id string) bool { return w.find(id).kind != ByHand })
	for i, id := range w.chose {
		if w.find(id).kind == ByHand {
			byHand++
		}
		if i == other || byHand <= 3 && w.find(id).kind == ByHand {
			ids = append(ids, id)
		}
	}
	return ids
}

// lastMade is the last save that the person made by hand.
func (w *world) lastMade() *made {
	if i := slices.IndexFunc(w.saves, func(save *made) bool { return save.kind == ByHand }); i >= 0 {
		return w.saves[i]
	}
	return nil
}

func (w *world) damage() {
	if w.damaged || w.current == "" {
		return
	}
	list := w.read()
	what := w.r.IntN(3)
	if w.long {
		what = 0
	}
	switch what {
	case 0:
		var names []string
		for name := range list.fileNames() {
			names = append(names, name)
		}
		slices.Sort(names)
		name := pick(w.r, names)
		w.bad[name] = true
		put(w.t, filepath.Join(w.s.dir, name), "broken")
		w.note("damage %s", name)
		return
	case 1:
		put(w.t, filepath.Join(w.s.dir, indexName), "broken")
		w.note("damage the list")
	case 2:
		ok(w.t, os.Remove(filepath.Join(w.s.dir, indexName)))
		w.note("delete the list")
	}
	w.damaged = true
	for name := range list.fileNames() {
		raw, err := os.ReadFile(filepath.Join(w.s.dir, name))
		ok(w.t, err)
		w.aside = append(w.aside, string(raw))
	}
}

func (w *world) keptNow(list List) map[string]bool {
	kept := map[string]bool{}
	for _, save := range list.Saves {
		if save.hasFiles() {
			kept[save.ID] = true
		}
	}
	return kept
}

// mustKeep names the saves that a rule keeps.
func (w *world) mustKeep() map[string]bool {
	current := w.find(w.current)
	keep := map[string]bool{w.current: true}
	name := func(save *made) {
		if save != nil {
			keep[save.id] = true
			for _, id := range save.keeps {
				keep[id] = true
			}
		}
	}
	name(current)
	name(w.find(w.left))
	name(w.lastMade())
	if current.kind != ByHand && w.find(current.before) != nil {
		keep[current.before] = true
	}
	for _, id := range w.lastChoices() {
		name(w.find(id))
	}
	automatic, other := 0, 0
	for _, save := range w.saves {
		switch {
		case save.kind == ByHand, save.undone, save.unlisted:
		case save.kind == Automatic:
			if automatic++; automatic <= 5 {
				keep[save.id] = true
			}
		default:
			if other++; other <= 5 {
				keep[save.id] = true
			}
		}
	}
	return keep
}

func (w *world) check() {
	t := w.t
	t.Helper()
	all := func(folder string) (texts []string) {
		files, _ := filepath.Glob(filepath.Join(w.s.dir, folder, "*"))
		for _, file := range files {
			if raw, err := os.ReadFile(file); err == nil {
				texts = append(texts, string(raw))
			}
		}
		return texts
	}
	have := append(all("damaged-*"), all("")...)
	for _, text := range w.aside {
		if !slices.Contains(have, text) {
			t.Errorf("a file of a damaged list is lost: %s", text)
		}
	}
	if w.damaged {
		_, err := w.s.Read()
		is(t, err, ErrDamaged)
		return
	}
	list := w.read()
	equal(t, "current", list.Current, w.current)
	if w.current == "" {
		return
	}

	must, kept := w.mustKeep(), w.keptNow(list)
	for id := range must {
		if save := w.find(id); !kept[id] && !w.renewed[id] && (save == nil || !save.lost) {
			t.Errorf("%s is gone, and a rule names it", id)
		}
	}
	if last := w.lastMade(); !kept[last.id] {
		t.Errorf("my last save by hand %s is gone", last.id)
	}
	byHand, stillThere := 0, 0
	for _, save := range w.saves {
		if save.kind == ByHand {
			byHand++
			if kept[save.id] {
				stillThere++
			}
		}
	}
	if stillThere < min(byHand, 3) {
		t.Errorf("%d of my %d saves by hand are still there", stillThere, byHand)
	}
	if w.trimmed {
		for id := range kept {
			if !must[id] {
				t.Errorf("%s is kept, and no rule names it", id)
			}
		}
	}
	for _, save := range list.Saves {
		mine := w.find(save.ID)
		if mine == nil {
			t.Errorf("nobody made %s", save.ID)
			continue
		}
		equal(t, "unanswered of "+save.ID, save.Unanswered, append([]Change{}, keep.Unanswered(mine.answered.rules(), mine.content.rules())...))
		equal(t, "madeAt of "+save.ID, save.MadeAt, mine.at)
		equal(t, "answeredAt of "+save.ID, save.AnsweredAt, wholeSeconds(mine.answeredAt))
		if !save.hasFiles() {
			mine.lost = true
			continue
		}
		for file, want := range map[File]content{*save.File: mine.content, *save.Answered: mine.answered} {
			if save.File.Name == save.Answered.Name {
				want = mine.content
			}
			raw, err := os.ReadFile(w.s.Path(file))
			text, _ := json.Marshal(want)
			if err != nil || !w.bad[file.Name] && string(raw) != string(text) {
				t.Errorf("%s of %s has %s, %v; want %s", file.Name, save.ID, raw, err, text)
			}
		}
	}

	for _, save := range w.saves {
		if _, listed := list.find(save.id); !listed && !save.unlisted {
			save.lost, save.unlisted = true, true
			w.did["out of the list"]++
		}
	}

	for _, id := range append(slices.Clone(w.lastChoices()), w.current) {
		save := w.find(id)
		for name, in := range save.missing.Settings {
			if _, has := save.content.Settings[name]; has {
				t.Errorf("%s has the settings of %s and calls them missing", save.id, name)
			}
			if in == "" {
				continue
			}
			from := w.find(in)
			entry, _ := list.find(in)
			// The person can go back to a save that was there only because a newer one names it. What it
			// names itself can be gone by then, and the command leaves that savedIn out.
			if from != nil && from.lost || w.renewed[in] {
				w.did["savedIn of a save that was gone"]++
				continue
			}
			if from == nil || !entry.hasFiles() {
				t.Errorf("%s names %s for the settings of %s, and it is not kept", save.id, in, name)
			} else if _, has := from.content.Settings[name]; !has {
				t.Errorf("%s names %s, which has no settings of %s", save.id, in, name)
			}
		}
	}
}
