// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package keep has the rules for what goes into a kept save. They hold what a person can expect:
// what they left out stays out until they take it in, what they undid does not come back by itself,
// and nothing that their file has is missing from the kept save without a word.
package keep

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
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
	Unsure    bool   `json:"-"`              // no source says which app it is
	Closed    bool   `json:"-"`              // an app of a save: its entry is on the computer and could not be read
	Elsewhere bool   `json:"-"`              // no source of this system can have it, so nobody can say that it is gone
	// Also are the other names of an app that is left out: from an earlier reading, or its other entries in
	// the uninstall list.
	Also []App `json:"also,omitempty"`
	// By is the word of a save for who gave a left-out app this name. The rules carry it, and one of them
	// reads it: a name that the person gave is their choice and no likeness.
	By string `json:"by,omitempty"`

	identity string // what entry gives, when withEntries knows better
}

// Content is what a save says about apps.
type Content struct {
	Apps    []App `json:"apps,omitempty"`
	LeftOut []App `json:"leftOut,omitempty"`
	// Unread are the apps that their source could not read. Only Source, Ref and Key are known.
	Unread []App `json:"-"`
	// Waiting are the apps that the save has in no list, and that it still knows.
	Waiting []Waiting `json:"-"`
}

// Waiting is an app of a save that waits outside its lists. The person left out an entry of the uninstall
// list that can be this app, while the source of the app gave no answer. Nobody took the app itself out, so
// it is not left out; and it can be the entry, so it is not saved. The save keeps what it knew of the app.
type Waiting struct {
	App   App // as the save had it
	MayBe App // the entry that the person left out
}

// Change names w for an answer and for the history, with the key, the publisher and the title of the
// entry that the app can be. Its word is the one of this doubt alone: nobody can say that such an app is
// left out or gone, and the person did not choose it.
func (w Waiting) Change() Change {
	change := Change{w.App.Source, w.App.Ref, w.App.Name, w.MayBe.Key, w.MayBe.Publisher, w.MayBe.Title, MayBeLeftOut, w.App.Version, "", ""}
	if newVersion(w.App.Version, w.MayBe.Version) {
		change.To = w.MayBe.Version
	}
	return change
}

// Is says that e is the app of w: its package, or its own entry of the uninstall list when no package
// manager knows it.
func (w Waiting) Is(e App) bool {
	return w.App.isPackage(e) || w.App.weak() && e.weak() && w.App.Is(e)
}

// isEntry says that name is the entry that the app of w can be.
func (w Waiting) isEntry(name App) bool {
	return name.Source == w.MayBe.Source && strings.EqualFold(name.Ref, w.MayBe.Ref) || w.MayBe.is(name)
}

func appsOf(waiting []Waiting) (apps []App) {
	for _, w := range waiting {
		apps = append(apps, w.App)
	}
	return apps
}

func entriesOf(waiting []Waiting) (entries []App) {
	for _, w := range waiting {
		entries = append(entries, w.MayBe)
	}
	return entries
}

// withWaiting gives the waiting apps of apps and entries, which withEntries made from them.
func withWaiting(apps, entries []App) (waiting []Waiting) {
	for i := range apps {
		waiting = append(waiting, Waiting{apps[i], entries[i]})
	}
	return waiting
}

// silent says that no answer tells whether a is on the computer. An app of which no source of this system
// can know is no sign that a source failed, so it says nothing about any other app.
func (a App) silent(failed map[string]bool) bool {
	return a.Elsewhere || has(a.names(), func(a App) bool { return failed[a.Source] })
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

// names gives a under each of its names, the one of now first.
func (a App) names() []App {
	names := append([]App{a}, a.Also...)
	names[0].Also = nil
	return names
}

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
			for _, name := range app.names() {
				key, by := strings.ToLower(name.Key), strings.ToLower(name.Publisher)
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
	}
	identify := func(app *App) {
		if key := strings.ToLower(app.Key); key != "" && app.Publisher == "" && !unclear[key] {
			app.identity = key + "\x00" + publisher[key]
		}
	}
	full := make([][]App, len(lists))
	for n, list := range lists {
		full[n] = slices.Clone(list)
		for i := range full[n] {
			app := &full[n][i]
			identify(app)
			app.Also = slices.Clone(app.Also)
			for k := range app.Also {
				identify(&app.Also[k])
			}
		}
	}
	return full
}

// Is says that both are certainly one app, under any of their names.
func (a App) Is(b App) bool {
	return has(a.names(), func(a App) bool { return has(b.names(), a.is) })
}

func (a App) is(b App) bool {
	switch {
	case a.entry() != "" && a.entry() == b.entry(), a.Install != "" && strings.EqualFold(a.Install, b.Install):
		return true
	case a.Source == "uninstall_list": // two publishers can use one key
		return b.Source == a.Source && a.entry() == "" && b.entry() == "" && a.Ref != "" && strings.EqualFold(a.Ref, b.Ref)
	}
	return a.Source == b.Source && a.Ref != "" && strings.EqualFold(a.Ref, b.Ref)
}

// isPackage says that a package manager gives a and b one name.
func (a App) isPackage(b App) bool {
	return has(a.names(), func(a App) bool {
		return !a.weak() && has(b.names(), func(b App) bool {
			return !b.weak() && (a.Install != "" && strings.EqualFold(a.Install, b.Install) || a.Source == b.Source && a.Ref != "" && strings.EqualFold(a.Ref, b.Ref))
		})
	})
}

// IsHere says that b, which is in a save or on the computer, is a. Two package managers can have one
// entry in the uninstall list, and those are two apps: the person can keep one and leave out the other.
func (a App) IsHere(b App) bool {
	packaged := func(a App) bool { return has(a.names(), func(a App) bool { return !a.weak() }) }
	return a.isPackage(b) || a.Is(b) && !(packaged(a) && packaged(b))
}

// couldBe says that b can be a under another key and another name. That is no proof: such an entry only
// waits until the person decides.
//
// An app that is still there is not the new one. So this only counts for an a that is gone.
func (a App) couldBe(b App) bool {
	return has(a.names(), func(a App) bool { return a.canBe(b) })
}

func (a App) canBe(b App) bool {
	if !a.weak() && a.Source == b.Source {
		return false // their source itself tells them apart
	}
	name := withoutNumbers(a.Title)
	return a.Publisher != "" && strings.EqualFold(a.Publisher, b.Publisher) ||
		name != "" && name == withoutNumbers(b.Title) || a.MayBeNamed(b) ||
		a.sameKey(b)
}

// MayBeNamed says that a and b have one name, as far as the ID of a Chocolatey package can say it.
func (a App) MayBeNamed(b App) bool {
	if b.Source == "chocolatey" {
		a, b = b, a
	}
	return a.Title != "" && strings.EqualFold(a.Title, b.Title) ||
		a.Source == "chocolatey" && b.Source != "chocolatey" && arp.MayBeNamed(a.Title, b.Title, b.Version)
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
		known[i], listed = arp.Known{Key: a.Key, Publisher: a.Publisher, Name: a.Title, Version: a.Version, Package: a.Source == "chocolatey"}, listed || a.Key != ""
	}
	for i, e := range entries {
		list[i], listed = arp.Entry{Key: e.Key, Publisher: e.Publisher, DisplayName: e.Title, DisplayVersion: e.Version, Package: e.Source == "chocolatey"}, listed || e.Key != ""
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

// became says that entry has the publisher and the name of a under another key, whatever else is like it.
func (a App) became(entry App) bool {
	return has(a.names(), func(name App) bool {
		match := renamed([]App{name}, []App{entry})[0]
		return match.Sure && len(match.Entries) == 1 && !name.sameKey(entry)
	})
}

// gone gives the apps that no entry has by their own name.
func gone(apps, entries []App) []App {
	return slices.DeleteFunc(slices.Clone(apps), func(a App) bool { return has(entries, a.Is) })
}

// follower finds the entry that a certainly became. others are gone as well, and known says that an
// entry is another app.
func follower(a App, others, entries []App, known func(int) bool) (int, bool) {
	apps, free, at := []App{a}, []App{}, []int{}
	for _, o := range others {
		if !o.Is(a) {
			apps = append(apps, o.names()...)
		}
	}
	for i, e := range entries {
		if !known(i) {
			free, at = append(free, e), append(at, i)
		}
	}
	for _, name := range a.names() {
		if has(entries, name.sameKey) {
			return -1, false
		}
		apps[0] = name
		if match := renamed(apps, free)[0]; match.Sure && len(match.Entries) == 1 {
			return at[match.Entries[0]], true
		}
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
	return slices.DeleteFunc(slices.Clone(last), func(app App) bool { return has(save.Apps, app.IsHere) })
}

// In gives the indices of the apps of save that are one of apps.
func In(save Content, apps []App) (at []int) {
	lists := withEntries(save.Apps, save.LeftOut, apps)
	for i, app := range lists[0] {
		if has(lists[2], func(out App) bool { return out.IsHere(app) }) {
			at = append(at, i)
		}
	}
	return at
}

// Kept is how the kept copy of a save by hand differs from the file of the person.
type Kept struct {
	Drop []int // apps of the file that are one of Take or of LeftOut under another name
	// Take are the apps that come along. An index counts through the apps of the save before, then its
	// waiting apps, then the waiting apps of the file.
	Take    []int
	LeftOut []App // all of the kept copy
	NotKept []App // apps of the file that the kept copy lacks, for the answer
	// Wait are the apps that wait in the kept copy. No other app waits in it.
	Wait []Wait
	// OutChanged says that LeftOut is not the list of the file: it has an entry more, or one with other
	// names. The kept copy then gets its left-out apps from LeftOut.
	OutChanged bool
}

// Wait is an app that waits: its index as in Take, and the left-out entry that it can be.
type Wait struct {
	At    int
	MayBe App
}

// ByHand gives the kept copy of a save by hand, while the sources in failed did not answer. last are
// the apps that the person left out of the save by hand before.
func ByHand(file, before Content, last []App, failed map[string]bool) (kept Kept) {
	ofFile := file.LeftOut
	lists := withEntries(file.Apps, file.LeftOut, before.Apps, before.LeftOut, last,
		appsOf(before.Waiting), entriesOf(before.Waiting), appsOf(file.Waiting), entriesOf(file.Waiting))
	file.Apps, file.LeftOut, before.Apps, before.LeftOut, last = lists[0], lists[1], lists[2], lists[3], lists[4]
	before.Waiting, file.Waiting = withWaiting(lists[5], lists[6]), withWaiting(lists[7], lists[8])
	missed := func(app App) bool {
		return app.silent(failed) || has(app.names(), file.unread)
	}
	// A file can name an app that waits in the entry that it can be. No command of this engine writes that.
	// It reads as a likeness, and a likeness moves no choice. The entry is read without the names of the
	// app, as the save before has it. A name of the app with the key of the
	// entry is no likeness: its source says that the app has that entry. Neither is a name that the file
	// says the person gave: they took out the app itself.
	for _, w := range slices.Concat(before.Waiting, file.Waiting) {
		alike := func(name App) bool { return w.Is(name) && !w.MayBe.is(name) && name.By != manifest.ByPerson }
		for at, out := range file.LeftOut {
			names := out.names()
			if !has(names, w.isEntry) || !has(names, alike) {
				continue
			}
			if names = slices.DeleteFunc(names, alike); len(names) == 0 {
				continue
			}
			if was := slices.IndexFunc(before.LeftOut, names[0].Is); was >= 0 {
				names = append(before.LeftOut[was].names(), names...)
			}
			out, out.Also = names[0], nil
			for _, name := range names[1:] {
				if !has(out.names(), func(l App) bool { return l.Source == name.Source && l.is(name) }) {
					out.Also = append(out.Also, name)
				}
			}
			file.LeftOut[at] = out
		}
	}
	kept.LeftOut = slices.Clone(file.LeftOut)
	defer func() {
		for i := range kept.Wait {
			kept.Wait[i].MayBe.identity = ""
		}
		for _, apps := range [][]App{kept.LeftOut, kept.NotKept} {
			for i := range apps {
				apps[i].identity = ""
				for k := range apps[i].Also {
					apps[i].Also[k].identity = ""
				}
			}
		}
		kept.OutChanged = len(kept.LeftOut)+len(ofFile) > 0 && !reflect.DeepEqual(kept.LeftOut, ofFile)
	}()
	outBefore := slices.Concat(StillOut(before, last), before.LeftOut) // last has the newer keys
	seen := slices.Concat(file.Apps, file.LeftOut)
	goneBefore, goneOut := gone(before.Apps, seen), gone(outBefore, seen)
	leave := func(app App) {
		at := slices.IndexFunc(kept.LeftOut, func(l App) bool { return l.Source == app.Source && l.Is(app) })
		if at < 0 {
			kept.LeftOut = append(kept.LeftOut, app)
			return
		}
		out := &kept.LeftOut[at]
		out.Also = slices.Clone(out.Also)
		for _, name := range app.names() {
			if !has(out.names(), func(l App) bool { return l.Source == name.Source && l.is(name) }) {
				out.Also = append(out.Also, name)
				continue
			}
			if name.By == "" { // an app of a save, which has no word for it
				continue
			}
			named := func(l App) bool { return l.Source == name.Source && strings.EqualFold(l.Ref, name.Ref) }
			if named(*out) {
				out.By = manifest.JoinedBy(out.By, name.By)
			}
			for i := range out.Also {
				if named(out.Also[i]) {
					out.Also[i].By = manifest.JoinedBy(out.Also[i].By, name.By)
				}
			}
		}
	}
	// entry finds a in the file under the name that the uninstall list gives it. sure is false when
	// only the publisher and the name say so.
	entry := func(a App, others []App) (at int, sure bool) {
		for i, e := range seen {
			if (e.weak() || i >= len(file.Apps)) && e.IsHere(a) {
				return i, true
			}
		}
		if has(a.names(), func(a App) bool { return has(file.Unread, a.sameKey) }) {
			return -1, false // its own entry is still there, so another one is another app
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
		if has(file.Apps, app.isPackage) {
			continue // the file has the package itself, read by its own source: the person takes it in
		}
		if has(file.Apps, func(e App) bool { return !e.weak() && app.IsHere(e) }) {
			// The file has the package that has this very entry, by its key. That is no likeness: the person
			// sees the app that they left out, and takes it in, also while the source of the package is silent.
			continue
		}
		i, sure := entry(app, goneBefore) // which of the left-out ones it is does not matter
		if i >= 0 && i < len(file.Apps) && has(outBefore, func(l App) bool { return l.Source == file.Apps[i].Source && l.Is(file.Apps[i]) }) {
			continue // the person sees it under a name that they left out, and takes it in
		}
		// The second case is an app that the person left out under a name that it does not have any more.
		// Only a likeness says that the entry of the file is that app, and a likeness moves no choice: the
		// name that the person gave stays left out, the entry is in no list, and the answer names it.
		if missed(app) || anyOf(failed) && app.weak() && !sure && i >= 0 && i < len(file.Apps) {
			leave(app)
			drop(i, true)
		}
	}
	// wait keeps an app of the save before outside both lists: the person left out an entry that it can
	// be, and its source gave no answer, so nobody can say that it is that one. The person did not name the
	// app itself, so it is not left out.
	wait := func(n int, entry App) {
		entry.Also = nil
		kept.Wait = append(kept.Wait, Wait{n, entry})
	}
	// An app that the file itself has waiting is one that nobody could decide about, also when its source
	// answered: an update found it and could not say that it is not the left-out entry.
	earlier := slices.Concat(before.Apps, appsOf(before.Waiting), appsOf(file.Waiting))
	waiting := slices.Concat(before.Waiting, file.Waiting)
	for n, app := range earlier {
		same := func(a App) bool { return a.Source == app.Source && a.Is(app) }
		if n >= len(before.Apps) && has(earlier[:n], same) {
			continue // a list before this one has it: the app of a save comes first, then its waiting one
		}
		if k := n - len(before.Apps); k >= 0 && k < len(before.Waiting) && !missed(app) && !has(appsOf(file.Waiting), same) {
			// Its source answered, and the file has no word of it. An update adds no app that can be a
			// left-out entry, so a file without the app does not say that the app is gone: it waits on
			// while that entry is left out.
			w := before.Waiting[k]
			at := slices.IndexFunc(kept.LeftOut, func(l App) bool { return has(l.names(), w.isEntry) })
			if at >= 0 && !has(file.Apps, app.Is) && !has(kept.LeftOut, func(l App) bool { return has(l.names(), w.Is) }) {
				wait(n, kept.LeftOut[at])
				continue
			}
		}
		if !missed(app) && !has(appsOf(file.Waiting), same) || has(file.Apps, func(e App) bool { return !e.weak() && e.Is(app) }) {
			continue
		}
		if has(file.LeftOut, app.isPackage) { // the person left it out just now, also when its entry stayed
			leave(app)
			continue
		}
		itself := same
		if k := n - len(before.Apps); k >= 0 {
			// Its key can be the one of the entry that it can be, and another package can have that entry.
			itself = func(l App) bool { return l.Source == app.Source && has(l.names(), waiting[k].Is) }
		}
		if has(kept.LeftOut, itself) {
			// The person left out the app itself, in this file or in their save by hand before. Their word
			// decides: it is in that list, and it neither waits nor comes along.
			leave(app)
			continue
		}
		i, sure := entry(app, slices.Concat(goneBefore, goneOut))
		if i >= len(file.Apps) {
			if sure && app.weak() { // the person left it out just now, under its own name
				leave(app)
				continue
			}
			// The person left out an entry of the uninstall list: the one that this package had when a look
			// saw it last, or the one that it became, as far as a name can say that. Only its source knows
			// which package has that entry now.
			wait(n, seen[i])
			continue
		}
		if k := n - len(before.Apps); k >= 0 && (!sure || has(kept.LeftOut, func(l App) bool { return l.IsHere(seen[i]) })) {
			// Nothing certain is known of the app: that an entry among the apps of the file is like it says
			// nothing, and neither does an entry that is a left-out app. It waits on while its entry is left
			// out, as the file has it now, also under the next key of that entry: with two apps that can have
			// become one entry, nobody is sure of either.
			at := slices.IndexFunc(kept.LeftOut, waiting[k].MayBe.Is)
			if at < 0 && i < 0 {
				at = slices.IndexFunc(kept.LeftOut, func(l App) bool { return has(l.names(), app.became) })
			}
			if at >= 0 {
				wait(n, kept.LeftOut[at])
				continue
			}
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
	Saved    int    // in the apps of the save, or -1 for a new app
	Found    int    // in the reading, or -1 for one that is gone
	Wait     string // the reason why an automatic save leaves it alone, or empty
	likeness bool
}

// Change is one difference that a save brought in. Source and Ref name the app.
type Change struct {
	Source    string `json:"source,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Name      string `json:"name,omitempty"`
	Key       string `json:"key,omitempty"` // of its entry in the uninstall list
	Publisher string `json:"publisher,omitempty"`
	Title     string `json:"title,omitempty"` // its name without the version
	Change    string `json:"change"`          // new, moved, gone or not_checked, those of Compare, and the one of Waiting
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Likeness  string `json:"likeness,omitempty"` // the reason for a move by likeness, when recorded
}

// LikenessMessage says why a saved app follows a new uninstall entry.
func LikenessMessage(name string) string {
	return "The list of installed apps no longer has the entry of " + name + ". It has one new entry with the same name apart from the version and the same publisher, so this save now holds that one."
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
		return Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, gone, app.Version, "", ""}
	}
	app := found[d.Found]
	change := Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, fresh, "", app.Version, ""}
	if d.Saved >= 0 {
		before := save.Apps[d.Saved]
		change.Change, change.From = "moved", before.Version
		if d.likeness && d.Wait == "" {
			change.Likeness = LikenessMessage(before.Name)
		}
		if !newVersion(change.From, change.To) {
			change.From, change.To = "", ""
		}
	}
	return change
}

// paired says which app of a save each entry is.
type paired struct {
	at, owner []int  // for each app its entry, and for each entry its app, or -1
	likeness  []bool // for each saved app that follows a new entry by name and publisher
	// What can be one app and is not certain: the apps, the entries, and the entries that can be an app
	// that is left out.
	apps, entries, leftOut []bool
}

func pair(apps, leftOut, entries []App) paired {
	p := paired{
		slices.Repeat([]int{-1}, len(apps)), slices.Repeat([]int{-1}, len(entries)), make([]bool, len(apps)),
		make([]bool, len(apps)), make([]bool, len(entries)), make([]bool, len(entries)),
	}
	// An entry that another source reported gives way to the app of the source itself. A profile of Nix
	// can have one package twice, and then each version finds its own. A package that the person left out
	// is no other app of the save, also when both have one entry.
	sameSource := func(app, e App) bool { return e.Source == app.Source }
	for _, fits := range []func(app, e App) bool{
		func(app, e App) bool { return sameSource(app, e) && e.Version == app.Version }, sameSource,
		func(_, e App) bool { return !has(leftOut, e.isPackage) },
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
			for _, name := range app.names() {
				lost, lostAt = append(lost, name), append(lostAt, n)
			}
		}
	}
	names := func(e App) func(App) bool {
		return func(a App) bool {
			return has(a.names(), func(a App) bool { return a.entry() != "" && a.entry() == e.entry() })
		}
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
				oldKey, newKey := strings.TrimSpace(lost[k].Key), strings.TrimSpace(entries[i].Key)
				p.likeness[n] = oldKey != "" && newKey != "" && !strings.EqualFold(oldKey, newKey)
			default:
				p.apps[n], p.entries[i] = true, true
			}
		}
	}
	return p
}

// dropLikenesses takes back each pair in which the entry only has the publisher and the name of the app,
// unless the uninstall list shows that the app itself is gone.
func (p paired) dropLikenesses(apps, entries []App, listFailed bool) {
	for n, i := range p.at {
		if i >= 0 && (listFailed || apps[n].Closed) && !entries[i].Is(apps[n]) {
			p.at[n], p.owner[i] = -1, -1
			p.apps[n], p.entries[i] = true, true
		}
	}
}

// Look compares a save with what the computer has now. failed are the sources that did not answer.
// last is the last save by hand. undone are the apps whose change the person undid.
//
// An entry can take the place of a saved app by likeness. It waits as soon as it could be
// something that the person left out or undid. An app that waits in the save is nothing to a look: its
// package is a new app once its source names it, by the same rules as any other.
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
	p.dropLikenesses(save.Apps, found, failed["uninstall_list"])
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
			if !app.silent(failed) {
				differences = append(differences, Difference{Saved: n, Found: -1, Wait: wait})
			}
			continue
		}
		now := found[p.at[n]]
		if now.Source != app.Source && !app.weak() && (now.weak() || app.silent(failed)) {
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
		case getsLeftOut(app, now, leftOut):
			wait = MayBeLeftOut // its source now gives it an entry that the person left out
		case now.Is(app): // nothing else can be this entry
		case isOneOf(now, undone):
			wait = Undone
		case isOneOf(now, leftOut):
			wait = MayBeLeftOut
		}
		differences = append(differences, Difference{Saved: n, Found: p.at[n], Wait: wait, likeness: p.likeness[n]})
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
		case app.Unsure, app.weak() && (len(notAsked) > 0 || anyFailed):
			wait = NeedFullLook
		}
		differences = append(differences, Difference{Saved: -1, Found: i, Wait: wait})
	}
	return differences, known
}

// getsLeftOut says that app, which is now on the computer, has an entry that is left out, and that the
// save did not know that.
func getsLeftOut(app, now App, leftOut []App) bool {
	return has(leftOut, func(l App) bool { return l.IsHere(now) && !l.IsHere(app) })
}

// Renewal says which entries a run of updates writes into the newest save and into the one that the
// person answered. updated are the apps that the run updated. Another app gets only its new version:
// when it came from another source, a look decides. One that waits for the person in one of the saves
// waits in both, and no app comes or goes. An updated app waits too when it has an entry that is left out.
func Renewal(newest, answered Content, found []App, failed map[string]bool, last Content, undone, updated []App) (inNewest, inAnswered []Difference) {
	mine := func(e App) bool { return has(updated, e.Is) }
	waits := map[int]bool{}
	of := func(save Content) (now []Difference) {
		lists := withEntries(save.Apps, save.LeftOut, found, last.LeftOut)
		leftOut := slices.Concat(lists[1], StillOut(Content{Apps: lists[0]}, lists[3]))
		takes := func(saved, now int) bool { return getsLeftOut(lists[0][saved], lists[2][now], leftOut) }
		for _, d := range Look(save, found, failed, last, undone) {
			switch {
			case d.Found < 0:
			case d.Wait == Held, d.Wait != "" && !mine(found[d.Found]), d.Saved >= 0 && takes(d.Saved, d.Found):
				waits[d.Found] = waits[d.Found] || d.Wait != NeedFullLook && d.Wait != Uncertain
			case d.Saved >= 0 && (mine(found[d.Found]) || save.Apps[d.Saved].Source == found[d.Found].Source):
				d.Wait = ""
				now = append(now, d)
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
// app can be left_out, held or not_held, and it can wait in to as one that may be left out. An app that
// waited in from is named when to has it in another place, or does not know it.
func Compare(from, to Content) (changes []Change) {
	lists := withEntries(from.Apps, from.LeftOut, to.Apps, to.LeftOut)
	from.Apps, from.LeftOut, to.Apps, to.LeftOut = lists[0], lists[1], lists[2], lists[3]
	p := pair(from.Apps, from.LeftOut, to.Apps)
	was, is := p.at, p.owner
	for i, app := range to.Apps {
		d := Difference{Saved: is[i], Found: i}
		if n := is[i]; n >= 0 {
			d.likeness = p.likeness[n] && !to.unread(from.Apps[n]) && !has(to.LeftOut, from.Apps[n].Is)
		}
		change := d.Change(from, to.Apps)
		if is[i] < 0 || change.Likeness != "" || change.From != "" || change.To != "" || from.Apps[is[i]].Source != app.Source {
			changes = append(changes, change)
		}
		if held := is[i] >= 0 && from.Apps[is[i]].Held; held != app.Held {
			change.Change, change.From, change.To, change.Likeness = "held", "", "", ""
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
		change := Difference{Saved: n, Found: -1}.Change(from, nil)
		if w := slices.IndexFunc(to.Waiting, func(w Waiting) bool { return w.Is(app) }); has(to.LeftOut, app.IsHere) {
			change.Change = "left_out"
		} else if w >= 0 {
			change = to.Waiting[w].Change()
			change.From = app.Version
		}
		changes = append(changes, change)
	}
	for _, w := range from.Waiting {
		if has(to.Apps, w.Is) || has(to.Waiting, func(other Waiting) bool { return other.Is(w.App) }) {
			continue // it is back, which the row of that app says, or it waits on
		}
		change := Change{w.App.Source, w.App.Ref, w.App.Name, w.App.Key, w.App.Publisher, w.App.Title, "gone", w.App.Version, "", ""}
		if has(to.LeftOut, w.App.IsHere) {
			change.Change = "left_out"
		}
		changes = append(changes, change)
	}
	return changes
}
