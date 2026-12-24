// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package keep has the rules for what goes into a kept save. They hold what a person can expect:
// what they left out stays out until they take it in, what they undid does not come back by itself,
// and nothing that their file has is missing from the kept save without a word.
package keep

import (
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// App is one app as a source or a save names it.
type App struct {
	Source string `json:"source"` // winget, uninstall_list, dnf, other and so on
	Ref    string `json:"ref"`    // its name there; for uninstall_list the key
	// Key and Publisher name its entry in the uninstall list of Windows. An app of Winget has one
	// there too, and the entry stays visible while Winget does not answer.
	Key       string `json:"key,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Name      string `json:"name,omitempty"`
	Title     string `json:"title,omitempty"`   // its name without the version
	Install   string `json:"install,omitempty"` // where a setup gets it from, when that is known
	Version   string `json:"version,omitempty"`
	Held      bool   `json:"held,omitempty"` // the person keeps it on its version
	Listed    string `json:"-"`              // the version in its entry, which can be another text than Version

	identity string // what entry gives, when withEntries knows better
}

// Content is what a save says about apps.
type Content struct {
	Apps    []App `json:"apps,omitempty"`
	LeftOut []App `json:"leftOut,omitempty"`
	// Unread are the apps that their source could not read. Only Source, Ref and Key are known.
	Unread []App `json:"-"`
}

func anyOf(failed map[string]bool) bool {
	return slices.Contains(slices.Collect(maps.Values(failed)), true)
}

// unread says that a is one of the apps that c could not read.
func (c Content) unread(a App) bool {
	return has(c.Unread, func(u App) bool {
		return u.Key != "" && u.sameKey(a) || u.Source == a.Source && strings.EqualFold(u.Ref, a.Ref)
	})
}

func has[T any](list []T, fits func(T) bool) bool { return slices.ContainsFunc(list, fits) }

// weak says that no package manager knows the app.
func (a App) weak() bool { return a.Source == "uninstall_list" || a.Source == "other" }

// entry names the entry of a in the uninstall list, or is empty when that is not certain.
func (a App) entry() string {
	if a.identity != "" || a.Key == "" || a.Publisher == "" {
		return a.identity
	}
	return strings.ToLower(a.Key + "\x00" + a.Publisher)
}

// withEntries gives lists in which the key alone names the entry of an app without a publisher, as long
// as no two publishers use that key and no list has the key with and without one.
func withEntries(lists ...[]App) [][]App {
	publisher, unclear := map[string]string{}, map[string]bool{}
	for _, list := range lists {
		here := map[string]string{}
		for _, app := range list {
			key, by := strings.ToLower(app.Key), strings.ToLower(app.Publisher)
			if other, seen := here[key]; seen && other != by {
				unclear[key] = true
			}
			here[key] = by
			if by != "" {
				if other := publisher[key]; other != "" && other != by {
					unclear[key] = true
				}
				publisher[key] = by
			}
		}
	}
	full := make([][]App, len(lists))
	for n, list := range lists {
		full[n] = slices.Clone(list)
		for i, app := range list {
			if key := strings.ToLower(app.Key); key != "" && app.Publisher == "" && !unclear[key] {
				full[n][i].identity = key + "\x00" + publisher[key]
			}
		}
	}
	return full
}

// Is says that both are certainly one app.
func (a App) Is(b App) bool {
	switch {
	case a.entry() != "" && a.entry() == b.entry(), a.Install != "" && strings.EqualFold(a.Install, b.Install):
		return true
	case a.Source == "uninstall_list": // two publishers can use one key
		return b.Source == a.Source && a.entry() == "" && b.entry() == "" && a.Ref != "" && strings.EqualFold(a.Ref, b.Ref)
	}
	return a.Source == b.Source && a.Ref != "" && strings.EqualFold(a.Ref, b.Ref)
}

// couldBe says that b can be a under another key and another name. That is no proof: such an entry only
// waits until the person decides.
//
// An app that is still there is not the new one. So this only counts for an a that is gone.
func (a App) couldBe(b App) bool {
	if !a.weak() && a.Source == b.Source {
		return false // their source itself tells them apart
	}
	name := withoutNumbers(a.Title)
	return a.Publisher != "" && strings.EqualFold(a.Publisher, b.Publisher) ||
		name != "" && name == withoutNumbers(b.Title) ||
		a.sameKey(b)
}

// sameKey holds also for two publishers: a program can be sold.
func (a App) sameKey(b App) bool { return a.Key != "" && strings.EqualFold(a.Key, b.Key) }

// withoutNumbers is a name without each word that has a digit: some names have a date, or another text
// for the version than the version itself.
func withoutNumbers(title string) string {
	words := slices.DeleteFunc(strings.Fields(strings.ToLower(title)), func(word string) bool { return strings.ContainsAny(word, "0123456789") })
	return strings.Join(words, " ")
}

// renamed looks for apps that have another key now, because many installers write a new one with each
// version. arp.Match has the rule for that. apps are all that a save names and no entry has by its own
// name, and entries all that no such app has.
func renamed(apps, entries []App) []arp.Found {
	known, list, listed := make([]arp.Known, len(apps)), make([]arp.Entry, len(entries)), false
	for i, a := range apps {
		known[i], listed = arp.Known{Key: a.Key, Publisher: a.Publisher, Name: a.Title, Version: a.Version}, listed || a.Key != ""
	}
	for i, e := range entries {
		list[i], listed = arp.Entry{Key: e.Key, Publisher: e.Publisher, DisplayName: e.Title, DisplayVersion: e.Version}, listed || e.Key != ""
	}
	if !listed { // only Windows has an uninstall list
		return make([]arp.Found, len(apps))
	}
	found := arp.Match(known, list)
	for n, a := range apps {
		found[n].Entries = slices.DeleteFunc(found[n].Entries, func(i int) bool {
			return a.Source == entries[i].Source && a.Source != "uninstall_list" // it gives two apps two names
		})
	}
	return found
}

// gone gives the apps that no entry has by their own name.
func gone(apps, entries []App) []App {
	return slices.DeleteFunc(slices.Clone(apps), func(a App) bool { return has(entries, a.Is) })
}

// follower finds the entry that a certainly became. others are gone as well, and known says that an
// entry is another app.
func follower(a App, others, entries []App, known func(int) bool) (int, bool) {
	if has(entries, a.sameKey) {
		return -1, false
	}
	apps, free, at := []App{a}, []App{}, []int{}
	for _, o := range others {
		if !o.Is(a) {
			apps = append(apps, o)
		}
	}
	for i, e := range entries {
		if !known(i) {
			free, at = append(free, e), append(at, i)
		}
	}
	if match := renamed(apps, free)[0]; match.Sure && len(match.Entries) == 1 {
		return at[match.Entries[0]], true
	}
	return -1, false
}

// Title is a name without the versions, so that it also fits the next one.
func Title(name string, versions ...string) string {
	title, known := name, false
	for _, version := range versions {
		title, known = arp.NameWithoutVersion(title, version), known || strings.TrimSpace(version) != ""
	}
	if !known {
		return arp.Known{Name: name}.Title()
	}
	return title
}

// StillOut gives the apps that the person left out of their last save by hand and that save does not
// have. The person can have gone back to an older save since then.
func StillOut(save Content, last []App) []App {
	return slices.DeleteFunc(slices.Clone(last), func(app App) bool { return has(save.Apps, app.Is) })
}

// Kept is how the kept copy of a save by hand differs from the file of the person.
type Kept struct {
	Drop    []int // apps of the file that are one of Take or of LeftOut under another name
	Take    []int // apps of the save before that come along
	LeftOut []App // all of the kept copy
	NotKept []App // apps of the file that the kept copy lacks, for the answer
}

// ByHand gives the kept copy of a save by hand, while the sources in failed did not answer. last are
// the apps that the person left out of the save by hand before.
func ByHand(file, before Content, last []App, failed map[string]bool) (kept Kept) {
	lists := withEntries(file.Apps, file.LeftOut, before.Apps, before.LeftOut, last)
	file.Apps, file.LeftOut, before.Apps, before.LeftOut, last = lists[0], lists[1], lists[2], lists[3], lists[4]
	missed := func(app App) bool { return failed[app.Source] || file.unread(app) }
	kept.LeftOut = slices.Clone(file.LeftOut)
	defer func() {
		for _, apps := range [][]App{kept.LeftOut, kept.NotKept} {
			for i := range apps {
				apps[i].identity = ""
			}
		}
	}()
	outBefore := slices.Concat(StillOut(before, last), before.LeftOut) // last has the newer keys
	seen := slices.Concat(file.Apps, file.LeftOut)
	goneBefore, goneOut := gone(before.Apps, seen), gone(outBefore, seen)
	leave := func(app App) {
		if !has(kept.LeftOut, func(l App) bool { return l.Source == app.Source && l.Is(app) }) {
			kept.LeftOut = append(kept.LeftOut, app)
		}
	}
	// entry finds a in the file under the name that the uninstall list gives it. sure is false when
	// only the publisher and the name say so.
	entry := func(a App, others []App) (at int, sure bool) {
		for i, e := range seen {
			if (e.weak() || i >= len(file.Apps)) && e.Is(a) {
				return i, true
			}
		}
		at, ok := follower(a, others, seen, func(i int) bool {
			return i < len(file.Apps) && !file.Apps[i].weak() || slices.Contains(kept.Drop, i) || has(before.Apps, seen[i].Is) || has(before.LeftOut, seen[i].Is) || has(last, seen[i].Is)
		})
		if !ok {
			return -1, false
		}
		return at, false
	}
	drop := func(i int, named bool) {
		if i < 0 || i >= len(file.Apps) || slices.Contains(kept.Drop, i) {
			return
		}
		kept.Drop = append(kept.Drop, i)
		if named {
			kept.NotKept = append(kept.NotKept, file.Apps[i])
		}
	}

	for _, app := range outBefore {
		i, sure := entry(app, goneBefore) // which of the left-out ones it is does not matter
		if i >= 0 && i < len(file.Apps) && has(outBefore, func(l App) bool { return l.Source == file.Apps[i].Source && l.Is(file.Apps[i]) }) {
			continue // the person sees it under a name that they left out, and takes it in
		}
		switch {
		case missed(app):
			leave(app)
			drop(i, true)
		case anyOf(failed) && app.weak() && !sure && i >= 0 && i < len(file.Apps):
			// The person left it out under a name that it does not have any more.
			leave(file.Apps[i])
			drop(i, true)
		}
	}
	for n, app := range before.Apps {
		if !missed(app) || has(file.Apps, func(e App) bool { return !e.weak() && e.Is(app) }) {
			continue
		}
		i, sure := entry(app, slices.Concat(goneBefore, goneOut))
		if i >= len(file.Apps) { // the person left it out just now
			leave(app)
			continue
		}
		drop(i, !sure)
		kept.Take = append(kept.Take, n)
	}
	return kept
}

// Reasons for a change that waits.
const (
	Gone         = "gone"
	Held         = "held"
	Undone       = "undone"
	NeedFullLook = "needs_full_look"
	MayBeLeftOut = "may_be_left_out"
	Uncertain    = "uncertain_match" // it can be the same app under another key, and nothing proves it
)

// Difference is one app that is not the same in the save and on the computer.
type Difference struct {
	Saved int    // in the apps of the save, or -1 for a new app
	Found int    // in the reading, or -1 for one that is gone
	Wait  string // the reason why an automatic save leaves it alone, or empty
}

// Change is one difference that a save brought in. Source and Ref name the app.
type Change struct {
	Source    string `json:"source,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Name      string `json:"name,omitempty"`
	Key       string `json:"key,omitempty"` // of its entry in the uninstall list
	Publisher string `json:"publisher,omitempty"`
	Title     string `json:"title,omitempty"` // its name without the version
	Change    string `json:"change"`          // new, moved, gone or not_checked, and those of Compare
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

// SameVersion says that two texts name one version, as scan says it: 2.0 is 2.0.0.
func SameVersion(a, b string) bool {
	order, err := modules.CompareNumericVersions(a, b)
	return a == b || err == nil && order == 0
}

// newVersion says that now is known and another one than before.
func newVersion(before, now string) bool { return now != "" && !SameVersion(before, now) }

// Change says what d is. An app that only changes its source or its key has moved without versions.
// Nobody can say that an uncertain one is gone or new.
func (d Difference) Change(save Content, found []App) Change {
	gone, fresh := "gone", "new"
	if d.Wait == Uncertain {
		gone, fresh = "not_checked", "not_checked"
	}
	if d.Found < 0 {
		app := save.Apps[d.Saved]
		return Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, gone, app.Version, ""}
	}
	app := found[d.Found]
	change := Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, fresh, "", app.Version}
	if d.Saved >= 0 {
		change.Change, change.From = "moved", save.Apps[d.Saved].Version
		if !newVersion(change.From, change.To) {
			change.From, change.To = "", ""
		}
	}
	return change
}

// paired says which app of a save each entry is.
type paired struct {
	at, owner []int // for each app its entry, and for each entry its app, or -1
	// What can be one app and is not certain: the apps, the entries, and the entries that can be an app
	// that is left out.
	apps, entries, leftOut []bool
}

func pair(apps, leftOut, entries []App) paired {
	p := paired{
		slices.Repeat([]int{-1}, len(apps)), slices.Repeat([]int{-1}, len(entries)),
		make([]bool, len(apps)), make([]bool, len(entries)), make([]bool, len(entries)),
	}
	// An entry that another source reported gives way to the app of the source itself. A profile of Nix
	// can have one package twice, and then each version finds its own.
	sameSource := func(app, e App) bool { return e.Source == app.Source }
	for _, fits := range []func(app, e App) bool{
		func(app, e App) bool { return sameSource(app, e) && e.Version == app.Version }, sameSource, func(App, App) bool { return true },
	} {
		for n, app := range apps {
			for i, e := range entries {
				if p.at[n] < 0 && p.owner[i] < 0 && e.Is(app) && fits(app, e) {
					p.at[n], p.owner[i] = i, n
				}
			}
		}
	}

	var lost, free []App
	var lostAt, freeAt []int
	for n, app := range slices.Concat(apps, leftOut) {
		if !has(entries, app.Is) {
			lost, lostAt = append(lost, app), append(lostAt, n)
		}
	}
	names := func(e App) func(App) bool {
		return func(a App) bool { return a.entry() != "" && a.entry() == e.entry() }
	}
	for i, e := range entries {
		if !has(apps, names(e)) && !has(leftOut, names(e)) {
			free, freeAt = append(free, e), append(freeAt, i)
		}
	}
	for k, match := range renamed(lost, free) {
		for _, i := range match.Entries {
			switch n, i := lostAt[k], freeAt[i]; {
			case n >= len(apps):
				p.leftOut[i] = true
			case match.Sure && p.owner[i] < 0 && !has(leftOut, entries[i].Is) && !has(entries, apps[n].sameKey):
				p.at[n], p.owner[i] = i, n
			default:
				p.apps[n], p.entries[i] = true, true
			}
		}
	}
	return p
}

// Look compares a save with what the computer has now. failed are the sources that did not answer.
// last is the last save by hand. undone are the apps whose change the person undid.
//
// An entry takes the place of a saved app only when that is certain. It waits as soon as it could be
// something that the person left out or undid.
func Look(save Content, found []App, failed map[string]bool, last Content, undone []App) []Difference {
	differences, _ := look(save, found, failed, last, undone, nil)
	return differences
}

// LocalLook is Look while nobody asks the sources notAsked, so nothing says what a new entry is. It
// also gives found, in which an entry with another version is the app of the save that it belongs to.
// Both versions have to be the same text in the save: else only the source knows the new one.
func LocalLook(save Content, found []App, failed map[string]bool, last Content, undone []App, notAsked []string) ([]Difference, []App) {
	return look(save, found, failed, last, undone, notAsked)
}

func look(save Content, found []App, failed map[string]bool, last Content, undone []App, notAsked []string) (differences []Difference, known []App) {
	known = slices.Clone(found)
	lists := withEntries(save.Apps, save.LeftOut, found, last.Apps, last.LeftOut, undone)
	save.Apps, save.LeftOut, found, last.Apps, last.LeftOut, undone = lists[0], lists[1], lists[2], lists[3], lists[4], lists[5]
	left := StillOut(save, last.LeftOut)
	leftOut := slices.Concat(save.LeftOut, left)
	p := pair(save.Apps, leftOut, found)
	anyFailed := anyOf(failed)
	// isOneOf says that e is one of apps, or could be one of them that is gone.
	isOneOf := func(e App, apps []App) bool {
		return has(apps, func(a App) bool { return a.Is(e) || a.couldBe(e) && !has(found, a.Is) })
	}

	// A source that does not name the entry of an app now says nothing about it.
	sameEntry := func(app, now App) bool { return now.entry() == "" || now.entry() == app.entry() }
	for n, app := range save.Apps {
		if p.at[n] < 0 {
			wait := Gone
			if p.apps[n] {
				wait = Uncertain
			}
			if !failed[app.Source] {
				differences = append(differences, Difference{n, -1, wait})
			}
			continue
		}
		now := found[p.at[n]]
		if now.Source != app.Source && !app.weak() && (now.weak() || failed[app.Source]) {
			// Its package manager did not name it, and the entry shows that it is there.
			same := !newVersion(app.Listed, now.Listed) && sameEntry(app, now)
			if !slices.Contains(notAsked, app.Source) || same || app.Listed == "" || now.Listed == "" || !SameVersion(app.Version, app.Listed) {
				continue
			}
			known[p.at[n]] = App{
				Source: app.Source, Ref: app.Ref, Install: app.Install, Key: now.Key, Publisher: now.Publisher,
				Name: now.Name, Title: now.Title, Version: now.Listed, Listed: now.Listed,
			}
		} else if now.Source == app.Source && !newVersion(app.Version, now.Version) && sameEntry(app, now) {
			continue
		}
		wait := ""
		switch {
		case app.Held:
			wait = Held
		case has(undone, func(u App) bool { return u.Is(app) || u.Is(now) || u.sameKey(app) || u.sameKey(now) }):
			wait = Undone
		case now.Is(app): // nothing else can be this entry
		case isOneOf(now, undone):
			wait = Undone
		case isOneOf(now, leftOut):
			wait = MayBeLeftOut
		}
		differences = append(differences, Difference{n, p.at[n], wait})
	}
	for i, app := range found {
		if p.owner[i] >= 0 || has(save.Apps, app.Is) || has(found[:i], app.Is) {
			continue // the save has it, or gets it
		}
		wait := ""
		switch {
		case has(save.LeftOut, app.Is):
			if !isOneOf(app, last.Apps) {
				continue
			}
			wait = MayBeLeftOut // the person took it in later, and went back
		case p.leftOut[i], isOneOf(app, leftOut):
			wait = MayBeLeftOut
		case isOneOf(app, undone):
			wait = Undone
		case p.entries[i]:
			wait = Uncertain
		case app.weak() && (len(notAsked) > 0 || anyFailed):
			wait = NeedFullLook
		}
		differences = append(differences, Difference{-1, i, wait})
	}
	return differences, known
}

// Renewal says which entries a run of updates writes into the newest save and into the one that the
// person answered. updated are the apps that the run updated. Another app gets only its new version:
// when it came from another source, a look decides. One that waits for the person in one of the saves
// waits in both, and no app comes or goes.
func Renewal(newest, answered Content, found []App, failed map[string]bool, last Content, undone, updated []App) (inNewest, inAnswered []Difference) {
	mine := func(e App) bool { return has(updated, e.Is) }
	waits := map[int]bool{}
	of := func(save Content) (now []Difference) {
		for _, d := range Look(save, found, failed, last, undone) {
			switch {
			case d.Found < 0:
			case d.Wait == Held, d.Wait != "" && !mine(found[d.Found]):
				waits[d.Found] = waits[d.Found] || d.Wait != NeedFullLook && d.Wait != Uncertain
			case d.Saved >= 0 && (mine(found[d.Found]) || save.Apps[d.Saved].Source == found[d.Found].Source):
				now = append(now, Difference{Saved: d.Saved, Found: d.Found})
			}
		}
		return now
	}
	inNewest, inAnswered = of(newest), of(answered)
	wait := func(d Difference) bool { return waits[d.Found] }
	return slices.DeleteFunc(inNewest, wait), slices.DeleteFunc(inAnswered, wait)
}

// Unanswered says what a save has beyond the last state that the person answered. No save but one by
// hand loses an app.
func Unanswered(answered, now Content) []Change {
	return slices.DeleteFunc(Compare(answered, now), func(c Change) bool { return c.Change != "new" && c.Change != "moved" })
}

// Compare says what becomes another when to takes the place of from. Next to the words of a look, an
// app can be left_out, held or not_held.
func Compare(from, to Content) (changes []Change) {
	lists := withEntries(from.Apps, from.LeftOut, to.Apps, to.LeftOut)
	from.Apps, from.LeftOut, to.Apps, to.LeftOut = lists[0], lists[1], lists[2], lists[3]
	p := pair(from.Apps, from.LeftOut, to.Apps)
	was, is := p.at, p.owner
	for i, app := range to.Apps {
		change := Difference{is[i], i, ""}.Change(from, to.Apps)
		if is[i] < 0 || change.From != "" || change.To != "" || from.Apps[is[i]].Source != app.Source {
			changes = append(changes, change)
		}
		if held := is[i] >= 0 && from.Apps[is[i]].Held; held != app.Held {
			change.Change, change.From, change.To = "held", "", ""
			if held {
				change.Change = "not_held"
			}
			changes = append(changes, change)
		}
	}
	for n, app := range from.Apps {
		if was[n] >= 0 {
			continue
		}
		change := Difference{n, -1, ""}.Change(from, nil)
		if has(to.LeftOut, app.Is) {
			change.Change = "left_out"
		}
		changes = append(changes, change)
	}
	return changes
}
