// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package keep

import (
	"reflect"
	"slices"
	"testing"
)

// entry is an app that only the uninstall list knows. winget gives the same app as Winget reports it.
func entry(title, key, version string) App {
	return App{Source: "uninstall_list", Ref: key, Key: key, Publisher: "Example", Name: title + " " + version, Title: title, Version: version}
}

func winget(ref, title, key, version string) App {
	app := entry(title, key, version)
	app.Source, app.Ref, app.Install = "winget", ref, "winget/"+ref
	return app
}

// chocoPaint is the package of Chocolatey with the uninstall entry of Example.Paint in Winget.
func chocoPaint() App {
	app := entry("paint", "paint1", "1")
	app.Source, app.Ref, app.Install = "chocolatey", "paint", "chocolatey/paint"
	return app
}

func nixTool(version string) App { return App{Source: "nix_user", Ref: "tool", Version: version} }

func by(publisher string, app App) App {
	app.Publisher = publisher
	return app
}

// byPerson is app under a name that the save says the person gave.
func byPerson(app App) App {
	app.By = "person"
	return app
}

// noKey is app in a save that did not know its uninstall entry.
func noKey(app App) App {
	app.Key, app.Publisher = "", ""
	return app
}

func noAlso(app App) App {
	app.Also = nil
	return app
}

// also is app with one more name.
func also(app App, name App) App {
	app.Also = append(append([]App(nil), app.Also...), name)
	return app
}

var (
	fails = map[string]bool{"winget": true, "chocolatey": false}
	works = map[string]bool{"winget": false}
)

func TestByHand(t *testing.T) {
	paint, paintEntry := winget("Example.Paint", "paint", "paint1", "1"), entry("paint", "paint1", "1")
	newPaint, newer := entry("paint", "paint2", "2"), winget("Example.Paint", "paint", "paint2", "2")
	tool11, tool12 := winget("Example.Tool.11", "tool", "t11", "3.11"), entry("tool", "t12", "3.12")
	newer12 := winget("Example.Tool.12", "tool", "t12", "3.12")
	for _, tt := range []struct {
		name         string
		file, before Content
		last         []App
		failed       map[string]bool
		want         Kept
	}{
		{"nothing failed", Content{Apps: []App{newPaint}}, Content{Apps: []App{paint}}, nil, works, Kept{}},
		{"the same key", Content{Apps: []App{paintEntry}}, Content{Apps: []App{paint}}, nil, fails, Kept{Drop: []int{0}, Take: []int{0}}},
		{"a new key", Content{Apps: []App{newPaint}}, Content{Apps: []App{paint}}, nil, fails, Kept{Drop: []int{0}, Take: []int{0}, NotKept: []App{newPaint}}},
		{
			"another version beside it", Content{Apps: []App{entry("tool", "t11", "3.11"), tool12}}, Content{Apps: []App{tool11}}, nil, fails,
			Kept{Drop: []int{0}, Take: []int{0}},
		},
		{
			"two entries fit", Content{Apps: []App{entry("tool", "a", "3.11"), entry("tool", "b", "3.12")}}, Content{Apps: []App{tool11}}, nil, fails,
			Kept{Take: []int{0}},
		},
		{
			"left out, and taken in without knowing it", Content{Apps: []App{paintEntry}}, Content{LeftOut: []App{paint}}, nil, fails,
			Kept{Drop: []int{0}, LeftOut: []App{paint}, NotKept: []App{paintEntry}},
		},
		{
			"left out after the save that they went back to", Content{Apps: []App{paintEntry}}, Content{}, []App{paint}, fails,
			Kept{Drop: []int{0}, LeftOut: []App{paint}, NotKept: []App{paintEntry}},
		},
		{"taken in under the name that they left out", Content{Apps: []App{paintEntry}}, Content{LeftOut: []App{paintEntry}}, nil, fails, Kept{LeftOut: nil}},
		{ // a likeness moves no choice: the name that the person gave stays, and the entry is in no list
			"left out under a name that is gone", Content{Apps: []App{newPaint}}, Content{LeftOut: []App{paintEntry}}, nil, fails,
			Kept{Drop: []int{0}, LeftOut: []App{paintEntry}, NotKept: []App{newPaint}},
		},
		{ // the file has the package, read by its own source, while another name of it was not read
			"left out, and taken in again while its entry was not read", Content{Apps: []App{chocoPaint()}},
			Content{LeftOut: []App{also(noKey(chocoPaint()), paintEntry)}}, nil, map[string]bool{"uninstall_list": true},
			Kept{},
		},
		{
			"left out, and in a new file while its entry was not read", Content{Apps: []App{noKey(chocoPaint())}},
			Content{LeftOut: []App{also(noKey(chocoPaint()), paintEntry)}}, nil, map[string]bool{"uninstall_list": true},
			Kept{},
		},
		{ // the save has only the entry: its package manager was silent when the person left it out
			"an entry left out, and its package in the file while the list was not read whole", Content{Apps: []App{chocoPaint()}},
			Content{LeftOut: []App{paintEntry}}, nil, map[string]bool{"uninstall_list": true},
			Kept{},
		},
		{ // without the key, nothing says that the package has that entry: the entry stays left out
			"an entry left out, and a package without a key in the file", Content{Apps: []App{noKey(chocoPaint())}},
			Content{LeftOut: []App{paintEntry}}, nil, map[string]bool{"uninstall_list": true},
			Kept{LeftOut: []App{paintEntry}},
		},
		{
			"taken in under one of two names that they left out", Content{Apps: []App{paintEntry}}, Content{LeftOut: []App{paint, paintEntry}}, nil, fails,
			Kept{},
		},
		{
			"another version that they left out later", Content{Apps: []App{tool12}}, Content{Apps: []App{tool11}}, []App{tool12}, fails,
			Kept{Take: []int{0}},
		},
		{
			"left out under a newer key later", Content{Apps: []App{newPaint}}, Content{LeftOut: []App{paint}}, []App{newer}, fails,
			Kept{Drop: []int{0}, LeftOut: []App{newer}, NotKept: []App{newPaint}},
		},
		{
			"left out without a publisher", Content{Apps: []App{by("", paintEntry)}}, Content{LeftOut: []App{by("", paint)}}, nil, fails,
			Kept{Drop: []int{0}, LeftOut: []App{by("", paint)}, NotKept: []App{by("", paintEntry)}},
		},
		{
			"its entry is left out just now", Content{LeftOut: []App{paintEntry}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{paintEntry}, Wait: []Wait{{0, paintEntry}}},
		},
		{
			"the package itself is left out just now", Content{LeftOut: []App{noKey(paint)}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{noKey(paint)}},
		},
		{
			"an app of the uninstall list is left out just now", Content{LeftOut: []App{paintEntry}, Unread: []App{{Source: "uninstall_list", Ref: "paint1", Key: "paint1"}}}, Content{Apps: []App{paintEntry}}, nil, works,
			Kept{LeftOut: []App{paintEntry}},
		},
		{
			"one with the same name is left out just now", Content{LeftOut: []App{newPaint}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"a package of another source with the same name is left out just now", Content{LeftOut: []App{newer}}, Content{Apps: []App{chocoPaint()}}, nil, map[string]bool{"chocolatey": true},
			Kept{LeftOut: []App{newer}, Wait: []Wait{{0, noAlso(newer)}}},
		},
		{
			"one with the same name and version is left out just now", Content{LeftOut: []App{entry("paint", "paint2", "1")}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{entry("paint", "paint2", "1")}, Wait: []Wait{{0, entry("paint", "paint2", "1")}}},
		},
		// An app that waits already. Its index counts on from the apps of the save before, and then from its
		// waiting apps to those of the file.
		{
			"it waits, and the entry is left out again", Content{LeftOut: []App{newPaint}}, Content{Apps: []App{tool11}, LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{Take: []int{0}, LeftOut: []App{newPaint}, Wait: []Wait{{1, newPaint}}},
		},
		{
			"it waits, and nobody could read the entry", Content{Unread: []App{{Source: "uninstall_list", Ref: "paint2", Key: "paint2"}}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"it waits, and the person takes the entry in", Content{Apps: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{Take: []int{0}},
		},
		{
			"it waits, and its own entry is there again", Content{Apps: []App{paintEntry}, LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{Drop: []int{0}, Take: []int{0}, LeftOut: []App{newPaint}},
		},
		{
			"it waits, and the person leaves out the package itself", Content{LeftOut: []App{newPaint, noKey(paint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{newPaint, noKey(paint)}},
		},
		// The person left out the package itself in their save by hand before, and went back to a save in
		// which it waits. Their own word decides: it is left out, and waits no more.
		{
			"it waits, and the save by hand before left out the package itself", Content{LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, []App{paint}, fails,
			Kept{LeftOut: []App{newPaint, paint}},
		},
		{
			"it waits, and the save by hand before left out the package itself, and its source answers", Content{LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, []App{paint}, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		// The file says that the person gave the entry the name of the app: they took out the app itself.
		{
			"it waits, and the person names it in the entry that it can be",
			Content{LeftOut: []App{also(byPerson(paint), newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{also(byPerson(paint), newPaint)}},
		},
		{
			"it waits, and the person names it in that entry while its source gives no answer",
			Content{LeftOut: []App{also(byPerson(paint), newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{also(byPerson(paint), newPaint)}},
		},
		// The entry that it can be has another key now, and the person leaves that one out. Two apps can have
		// become it, so nobody is sure of either: the app waits on, with the entry of now.
		{
			"it waits, and the person leaves out the entry under its next key", Content{LeftOut: []App{entry("paint", "paint3", "3")}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{entry("paint", "paint3", "3")}, Wait: []Wait{{0, entry("paint", "paint3", "3")}}},
		},
		{ // the new entry is like the app too, and that says nothing of the one that is left out
			"it waits, and the file has another entry with its name", Content{Apps: []App{entry("paint", "paint3", "3")}, LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{ // a look followed the app to the key of the entry, and the source said then that another package has it
			"it waits with the key of a package that the person left out", Content{LeftOut: []App{newPaint}},
			Content{LeftOut: []App{winget("Example.Next", "paint", "paint2", "2")}, Waiting: []Waiting{{newer, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{newPaint, winget("Example.Next", "paint", "paint2", "2")}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"it waits with that key, and the file has the entry", Content{Apps: []App{newPaint}},
			Content{LeftOut: []App{winget("Example.Next", "paint", "paint2", "2")}, Waiting: []Waiting{{newer, newPaint}}}, nil, fails,
			Kept{Drop: []int{0}, NotKept: []App{newPaint}, LeftOut: []App{winget("Example.Next", "paint", "paint2", "2")}, Wait: []Wait{{0, winget("Example.Next", "paint", "paint2", "2")}}},
		},
		{
			"it waits, and the person leaves out another program", Content{LeftOut: []App{tool12}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{Take: []int{0}, LeftOut: []App{tool12}},
		},
		// Its source answers, and the file has no word of it. An update adds no app that can be a left-out
		// entry, so the file does not say that the app is gone.
		{
			"it waits, and its source answers a file that does not have it", Content{LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"it waits, and the entry has the package of another app now", Content{LeftOut: []App{also(newer12, tool12)}}, Content{LeftOut: []App{tool12}, Waiting: []Waiting{{tool11, tool12}}}, nil, works,
			Kept{LeftOut: []App{also(newer12, tool12)}, Wait: []Wait{{0, newer12}}},
		},
		{
			"it waits, and the entry is not left out any more while its source answers without it", Content{}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{},
		},
		{
			"it waits, and the person leaves out the package itself while its source answers", Content{LeftOut: []App{newPaint, noKey(paint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint, noKey(paint)}},
		},
		// An update found the left-out entry gone and the waiting app the only one like it, and gave the
		// entry the names of the app. That is a likeness: the entry stays as it was, and the app waits on.
		{
			"it waits, and the file names it in the entry that it can be", Content{LeftOut: []App{also(paint, newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"it waits, and the file names it in that entry while its source gives no answer", Content{LeftOut: []App{also(paint, newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, fails,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"no package manager knows it, it waits, and the file names it in the entry that it can be", Content{LeftOut: []App{also(paintEntry, newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paintEntry, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"no package manager knows it, it waits, and the file has its own entry", Content{Apps: []App{paintEntry}, LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paintEntry, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}},
		},
		{
			"the file says that it waits, and names it in the entry that it can be", Content{LeftOut: []App{also(paint, newPaint)}, Waiting: []Waiting{{paint, newPaint}}}, Content{}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"it waits, and its source says that its package has the entry", Content{LeftOut: []App{also(newer, newPaint)}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{also(newer, newPaint)}},
		},
		{
			"it waits, and its source names it", Content{Apps: []App{paint}, LeftOut: []App{newPaint}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}},
		},
		{
			"the file says itself that it waits", Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"the file says that it waits, and no save before knows it", Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, Content{}, nil, works,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"the file says that it waits, and the entry is gone with the choice", Content{Waiting: []Waiting{{paint, newPaint}}}, Content{Apps: []App{tool11}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{Take: []int{1}},
		},
		{
			"the file says so while its source gives no answer", Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{newPaint}, Wait: []Wait{{0, newPaint}}},
		},
		{
			"the file says that it waits, and has the entry among its apps", Content{Apps: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, Content{LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, nil, works,
			Kept{Take: []int{0}},
		},
		{
			"the file says that it waits, and has the app too", Content{Apps: []App{paint}, LeftOut: []App{newPaint}, Waiting: []Waiting{{paint, newPaint}}}, Content{}, nil, works,
			Kept{LeftOut: []App{newPaint}},
		},
		{
			"the file says that it waits, and leaves the package out", Content{LeftOut: []App{newPaint, noKey(paint)}, Waiting: []Waiting{{paint, newPaint}}}, Content{}, nil, works,
			Kept{LeftOut: []App{newPaint, noKey(paint)}},
		},
		{
			"one with the same name is left out, and its own entry is still there", Content{LeftOut: []App{newPaint}, Unread: []App{{Source: "uninstall_list", Ref: "paint1", Key: "paint1"}}},
			Content{Apps: []App{paintEntry}}, nil, works, Kept{Take: []int{0}, LeftOut: []App{newPaint}},
		},
		{
			"a new one beside an entry that nobody could read", Content{Apps: []App{newPaint}, Unread: []App{{Source: "uninstall_list", Ref: "paint1", Key: "paint1"}}},
			Content{Apps: []App{paintEntry}}, nil, works, Kept{Take: []int{0}},
		},
		{
			"another publisher has a new key", Content{Apps: []App{by("Other", newPaint)}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{Take: []int{0}},
		},
		{
			"a new key, and its old one belongs to another app", Content{Apps: []App{newPaint, by("Other", App{Source: "chocolatey", Ref: "go", Title: "go", Key: "paint1"})}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{Take: []int{0}},
		},
		{
			"a new key, and a left-out one of the same name is gone too", Content{Apps: []App{newPaint}}, Content{Apps: []App{paint}, LeftOut: []App{entry("paint", "paint0", "1")}}, nil, map[string]bool{"winget": true},
			Kept{Take: []int{0}},
		},
		{
			"another package with its entry is left out just now", Content{LeftOut: []App{paint}}, Content{Apps: []App{chocoPaint()}}, nil, map[string]bool{"chocolatey": true},
			Kept{Take: []int{0}, LeftOut: []App{paint}},
		},
		{
			"left out just now, and its entry stayed as an app of its own", Content{Apps: []App{paintEntry}, LeftOut: []App{noKey(paint)}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{noKey(paint)}},
		},
		{"another source knows it", Content{Apps: []App{winget("Example.Paint", "paint", "paint1", "2")}}, Content{Apps: []App{paint}}, nil, fails, Kept{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.OutChanged = !slices.EqualFunc(tt.want.LeftOut, tt.file.LeftOut, func(a, b App) bool { return reflect.DeepEqual(a, b) })
			if got := ByHand(tt.file, tt.before, tt.last, tt.failed); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("kept = %+v\nwant   %+v", got, tt.want)
			}
		})
	}
}

// The source of an app that it could not read answered all the same.
func TestByHandKeepsAnAppThatItsSourceCouldNotRead(t *testing.T) {
	paint := winget("Example.Paint", "paint", "paint1", "1")
	tool := App{Source: "flatpak", Ref: "org.example.Tool", Title: "tool"}
	base := Content{Apps: []App{paint, tool}}
	for name, tt := range map[string]struct {
		unread []App
		want   []int
	}{
		"all are read":         {nil, nil},
		"by its name":          {[]App{{Source: "flatpak", Ref: "Org.Example.Tool"}}, []int{1}},
		"in another source":    {[]App{{Source: "chocolatey", Ref: "org.example.tool"}}, nil},
		"by its uninstall key": {[]App{{Source: "uninstall_list", Ref: "Paint1", Key: "Paint1"}}, []int{0}},
	} {
		if got := ByHand(Content{Unread: tt.unread}, base, nil, nil); !reflect.DeepEqual(got.Take, tt.want) {
			t.Errorf("%s: the kept copy takes %v, want %v", name, got.Take, tt.want)
		}
	}
	out := ByHand(Content{Unread: []App{{Source: "flatpak", Ref: tool.Ref}}}, Content{LeftOut: []App{tool}}, nil, nil)
	if !reflect.DeepEqual(out.LeftOut, []App{tool}) {
		t.Errorf("the kept copy leaves out %v", out.LeftOut)
	}
}

func TestLook(t *testing.T) {
	paint, chess := winget("Example.Paint", "paint", "paint1", "1"), entry("chess", "chess1", "1")
	newChess := entry("chess", "chess2", "2")
	held := chess
	held.Held = true
	tool11, tool12 := entry("tool", "t11", "3.11"), entry("tool", "t12", "3.12")
	waitingTool := winget("Example.Tool.11", "tool", "t11", "3.11")
	unsure := func(app App) App {
		app.Unsure = true
		return app
	}
	// The version of such a name is written in another way than the version of the entry.
	magic, newMagic := entry("magic 7.1.2-25 q16 (64-bit) (2031-06-04)", "m25", "7.1.2.25"), entry("magic 7.1.2-26 q16 (64-bit) (2031-07-09)", "m26", "7.1.2.26")
	for _, tt := range []struct {
		name   string
		save   Content
		found  []App
		failed map[string]bool
		last   Content
		undone []App
		want   []Difference
	}{
		{"the same", Content{Apps: []App{paint, chess}}, []App{chess, paint}, works, Content{}, nil, nil},
		{"new, moved and gone", Content{Apps: []App{paint, chess}}, []App{entry("chess", "chess1", "2"), tool11}, works, Content{}, nil, []Difference{{0, -1, Gone, false}, {1, 0, "", false}, {-1, 1, "", false}}},
		{"held", Content{Apps: []App{held}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, Held, true}}},
		{"a new key", Content{Apps: []App{chess}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, "", true}}},
		{"another version beside it", Content{Apps: []App{tool11}}, []App{tool11, tool12}, works, Content{}, nil, []Difference{{-1, 1, "", false}}},
		{"two entries fit", Content{Apps: []App{tool11}}, []App{entry("tool", "a", "3.11"), entry("tool", "b", "3.12")}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, Uncertain, false}, {-1, 1, Uncertain, false}}},
		{"one entry for two that are gone", Content{Apps: []App{tool11, tool12}}, []App{entry("tool", "a", "3.13")}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {1, -1, Uncertain, false}, {-1, 0, Uncertain, false}}},
		{"its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "paint1", "2"), tool11}, fails, Content{}, nil, []Difference{{-1, 1, NeedFullLook, false}}},
		{"it changes its source", Content{Apps: []App{entry("paint", "paint1", "1")}}, []App{paint}, works, Content{}, nil, []Difference{{0, 0, "", false}}},
		{"it is there under both sources", Content{Apps: []App{entry("paint", "paint1", "1"), paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone, false}}},
		{"its entry belongs to another one", Content{Apps: []App{tool11, winget("Example.Tool.11", "tool", "t11", "3.11")}}, []App{winget("Example.Tool.11", "tool", "t11", "3.11"), tool12}, works, Content{}, nil, []Difference{{0, -1, Gone, false}, {-1, 1, "", false}}},
		{"its entry is not known now", Content{Apps: []App{paint}}, []App{{Source: "winget", Ref: "Example.Paint", Version: "1"}}, works, Content{}, nil, nil},
		{"its entry was not known", Content{Apps: []App{{Source: "winget", Ref: "Example.Paint", Version: "1"}}}, []App{paint}, works, Content{}, nil, []Difference{{0, 0, "", false}}},
		{"left out", Content{LeftOut: []App{paint}}, []App{entry("paint", "paint1", "2")}, works, Content{}, nil, nil},
		{"left out, and a new key", Content{LeftOut: []App{chess}}, []App{newChess}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"left out after the save that they went back to", Content{}, []App{chess}, works, Content{LeftOut: []App{chess}}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"in the save that they went back to", Content{Apps: []App{chess}}, []App{entry("chess", "chess1", "2")}, works, Content{LeftOut: []App{chess}}, nil, []Difference{{0, 0, "", false}}},
		{"left out, and another package has its entry", Content{Apps: []App{chocoPaint()}, LeftOut: []App{paint}}, []App{paint, chocoPaint()}, works, Content{}, nil, nil},
		{"left out, and the other package with its entry is gone", Content{Apps: []App{chocoPaint()}, LeftOut: []App{paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone, false}}},
		{"left out after the save that has the other package with its entry", Content{Apps: []App{chocoPaint()}}, []App{paint}, works, Content{LeftOut: []App{paint}}, nil, []Difference{{0, -1, Gone, false}}},
		{"left out, and the save has only its entry", Content{Apps: []App{entry("paint", "paint1", "1")}, LeftOut: []App{paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone, false}}},
		{"undone", Content{}, []App{chess}, works, Content{}, []App{chess}, []Difference{{-1, 0, Undone, false}}},
		{"undone, and a new key", Content{}, []App{newChess}, works, Content{}, []App{chess}, []Difference{{-1, 0, Undone, false}}},
		{"undone, and another version beside it", Content{}, []App{tool11, tool12}, works, Content{}, []App{tool11}, []Difference{{-1, 0, Undone, false}, {-1, 1, "", false}}},
		{"left out, and a new name with a new key", Content{LeftOut: []App{magic}}, []App{newMagic}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"undone, and a new name with a new key", Content{}, []App{newMagic}, works, Content{}, []App{magic}, []Difference{{-1, 0, Undone, false}}},
		{"a new name with a new key takes no place", Content{Apps: []App{magic}}, []App{newMagic}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, Uncertain, false}}},
		{"a new app of the publisher of a left-out one", Content{LeftOut: []App{chess}}, []App{tool11}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"the same while the left-out one is there", Content{LeftOut: []App{chess}}, []App{chess, tool11}, works, Content{}, nil, []Difference{{-1, 1, "", false}}},
		{"left out, and another publisher with its key", Content{LeftOut: []App{chess}}, []App{by("Other", entry("go", "chess1", "2"))}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"left out, and another publisher with its name", Content{LeftOut: []App{chess}}, []App{by("Other", newChess)}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"left out, and Winget has another one", Content{LeftOut: []App{paint}}, []App{winget("Example.Go", "go", "go1", "1")}, works, Content{}, nil, []Difference{{-1, 0, "", false}}},
		{"left out in the save that they went back to, and taken in later", Content{LeftOut: []App{chess}}, []App{chess}, works, Content{Apps: []App{chess}}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"left out in both", Content{LeftOut: []App{chess}}, []App{chess}, works, Content{LeftOut: []App{chess}}, nil, nil},
		{"left out later under its own key", Content{Apps: []App{tool11}}, []App{tool12}, works, Content{LeftOut: []App{tool12}}, nil, []Difference{{0, -1, Gone, false}, {-1, 0, MayBeLeftOut, false}}},
		{"a new key while a left-out app of the publisher is gone", Content{Apps: []App{chess}, LeftOut: []App{tool11}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, MayBeLeftOut, true}}},
		{"another version in the same moment", Content{Apps: []App{chess}, LeftOut: []App{tool11}}, []App{entry("chess", "chess1", "2")}, works, Content{}, []App{tool12}, []Difference{{0, 0, "", false}}},
		{"undone as an entry of the publisher that bought it", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint2", "3")}, works, Content{}, []App{by("Other", entry("paint", "paint1", "2"))}, []Difference{{0, 0, Undone, false}}},
		{"its key belongs to another publisher now", Content{Apps: []App{chess}}, []App{by("Other", entry("go", "chess1", "2")), newChess}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, Uncertain, false}, {-1, 1, Uncertain, false}}},
		{"no publisher", Content{Apps: []App{by("", chess)}}, []App{by("", entry("go", "chess1", "2"))}, works, Content{}, nil, []Difference{{0, 0, "", false}}},
		{"no publisher in the save", Content{Apps: []App{by("", chess)}}, []App{chess}, works, Content{}, nil, nil},
		{"no publisher, and two that use the key", Content{Apps: []App{by("", chess)}}, []App{chess, by("Other", chess)}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, Uncertain, false}, {-1, 1, Uncertain, false}}},
		{"no publisher takes no place under a new key", Content{Apps: []App{by("", chess)}}, []App{by("", newChess)}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, Uncertain, false}}},
		{"two entries fit while its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "a", "2"), entry("paint", "b", "2")}, fails, Content{}, nil, []Difference{{-1, 0, Uncertain, false}, {-1, 1, Uncertain, false}}},
		{"a new key that Winget does not know", Content{Apps: []App{paint}}, []App{entry("paint", "paint2", "2")}, works, Content{}, nil, nil},
		{"a new key while its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "paint2", "2")}, fails, Content{}, nil, nil},
		{"two apps of Winget with one name", Content{Apps: []App{paint}}, []App{winget("Example.Paint.Beta", "paint", "paint2", "2")}, works, Content{}, nil, []Difference{{0, -1, Gone, false}, {-1, 0, "", false}}},
		{"two apps of one name without an uninstall list", Content{Apps: []App{{Source: "dnf", Ref: "paint", Title: "paint"}}}, []App{{Source: "flatpak", Ref: "org.example.Paint", Title: "paint"}}, works, Content{}, nil, []Difference{{0, -1, Gone, false}, {-1, 0, "", false}}},
		{"a left-out one of the same name is gone too", Content{Apps: []App{tool11}, LeftOut: []App{tool12}}, []App{entry("tool", "t13", "3.13")}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, MayBeLeftOut, false}}},
		{"a left-out one has another key and the publisher that bought it", Content{Apps: []App{chess}}, []App{by("Other", chess), newChess}, works, Content{LeftOut: []App{by("Other", chess)}}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, MayBeLeftOut, false}, {-1, 1, Uncertain, false}}},
		{"a left-out one of another source has a new key", Content{Apps: []App{entry("paint", "paint1", "1")}}, []App{winget("Example.Paint", "paint", "paint3", "3")}, works, Content{LeftOut: []App{winget("Example.Paint", "paint", "paint2", "2")}}, nil, []Difference{{0, -1, Uncertain, false}, {-1, 0, MayBeLeftOut, false}}},
		{"one of two with one name is gone", Content{Apps: []App{entry("paint", "paint0", "1"), paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone, false}}},
		{"a saved one of another source has a new key", Content{Apps: []App{entry("paint", "paint0", "1"), paint}}, []App{winget("Example.Paint", "paint", "paint2", "1")}, works, Content{}, nil, []Difference{{0, -1, Uncertain, false}, {1, 0, "", false}}},
		{"the same version in another text", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint1", "1.0")}, works, Content{}, nil, nil},
		{"nobody can say the version of now", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint1", "")}, works, Content{}, nil, nil},
		{"twice in the save and once here", Content{Apps: []App{nixTool("1"), nixTool("2")}}, []App{nixTool("2")}, works, Content{}, nil, []Difference{{0, -1, Gone, false}}},
		{"twice here and once in the save", Content{Apps: []App{nixTool("2")}}, []App{nixTool("1"), nixTool("2")}, works, Content{}, nil, nil},
		{"twice here and new", Content{}, []App{nixTool("1"), nixTool("2")}, works, Content{}, nil, []Difference{{-1, 0, "", false}}},
		// A limit: the save keeps the name of the package that it had, also when its source gives the entry to
		// another package of its own.
		{"another package of its source has its entry now", Content{Apps: []App{winget("Example.Tool.11", "tool", "t12", "3.12")}}, []App{winget("Example.Tool.12", "tool", "t12", "3.12")}, works, Content{}, nil, nil},
		// The same limit with both packages in the save: no package is saved twice, and none becomes another.
		{"one of two packages is gone, and the other one has its entry now", Content{Apps: []App{winget("Example.Tool.11", "tool", "t12", "3.12"), winget("Example.Tool.12", "tool", "", "3.12")}}, []App{winget("Example.Tool.12", "tool", "t12", "3.12")}, works, Content{}, nil, []Difference{{1, -1, Gone, false}}},
		// An app that waits: the person left out the entry t12 while Winget gave no answer.
		// A limit: once the left-out entry is gone, only a likeness is left, and the app goes on waiting.
		{"it waits, and has its own entry again while the left-out one is gone", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{waitingTool}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"it waits, and has its own entry beside the left-out one", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{waitingTool, tool12}, works, Content{}, nil, []Difference{{-1, 0, "", false}}},
		{"it waits, and has the entry that the person left out", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{winget("Example.Tool.11", "tool", "t12", "3.12")}, works, Content{}, nil, nil},
		{"it waits, and has a third key beside the left-out one", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{winget("Example.Tool.11", "tool", "t13", "3.13"), tool12}, works, Content{}, nil, []Difference{{-1, 0, "", false}}},
		{"it waits, and has a third key while the left-out one is gone", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{winget("Example.Tool.11", "tool", "t13", "3.13")}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"it waits because of its own entry, which is gone", Content{LeftOut: []App{tool11}, Waiting: []Waiting{{waitingTool, tool11}}}, []App{winget("Example.Tool.11", "tool", "t13", "3.13")}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"it waits, and only the uninstall list shows its own entry", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{unsure(tool11)}, map[string]bool{"winget": true}, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"it waits, and its source answers without it", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{tool12}, works, Content{}, nil, nil},
		{"it waits, the left-out one is gone, and the person undid it: the doubt comes first", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{waitingTool}, works, Content{}, []App{waitingTool}, []Difference{{-1, 0, MayBeLeftOut, false}}},
		{"it waits, has its own entry beside the left-out one, and the person undid it", Content{LeftOut: []App{tool12}, Waiting: []Waiting{{waitingTool, tool12}}}, []App{waitingTool, tool12}, works, Content{}, []App{waitingTool}, []Difference{{-1, 0, Undone, false}}},
		{"it waits, and the entry that it could be is not left out any more", Content{Waiting: []Waiting{{waitingTool, tool12}}}, []App{winget("Example.Tool.11", "tool", "t13", "3.13")}, works, Content{}, nil, []Difference{{-1, 0, "", false}}},
		{"left out by an older save, and a part of it", Content{LeftOut: []App{{Source: "winget", Ref: "Example.Paint", Title: "paint"}}}, []App{by("Other", entry("paint helper", "paint3", "1"))}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Look(tt.save, tt.found, tt.failed, tt.last, tt.undone); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("differences = %+v\nwant          %+v", got, tt.want)
			}
		})
	}
}

// Nobody asks Winget: the entry of its app says the version when both had the same one.
func TestLocalLook(t *testing.T) {
	of := func(apps ...App) Content { return Content{Apps: apps} }
	at := func(listed string, app App) App {
		app.Listed = listed
		return app
	}
	paint := at("1", winget("Example.Paint", "paint", "paint1", "1"))
	held := paint
	held.Held = true
	listed := func(key, version string) App { return at(version, entry("paint", key, version)) }
	now := func(key, version string) App { return at(version, winget("Example.Paint", "paint", key, version)) }
	choco := at("2", App{Source: "chocolatey", Ref: "paint", Key: "paint1", Publisher: "Example", Title: "paint", Version: "2.0.7"})
	same, chess := []App(nil), entry("chess", "chess1", "1")
	for _, tt := range []struct {
		name   string
		save   Content
		found  App
		last   Content
		undone []App
		want   []Difference
		is     []App // what the entry is
	}{
		{"the same", of(paint), listed("paint1", "1"), Content{}, nil, nil, same},
		{"another version", of(paint), listed("paint1", "2"), Content{}, nil, []Difference{{0, 0, "", false}}, []App{now("paint1", "2")}},
		{"another key", of(paint), listed("paint2", "1"), Content{}, nil, []Difference{{0, 0, "", true}}, []App{now("paint2", "1")}},
		{"both", of(paint), listed("paint2", "2"), Content{}, nil, []Difference{{0, 0, "", true}}, []App{now("paint2", "2")}},
		{"two texts for one version", of(at("1.0.0.77", paint)), listed("paint1", "2.0.0.12"), Content{}, nil, nil, same},
		{"1 and 1.0", of(at("1.0", paint)), listed("paint1", "2.0"), Content{}, nil, []Difference{{0, 0, "", false}}, []App{now("paint1", "2.0")}},
		{"the save has no version of the entry", of(at("", winget("Example.Paint", "paint", "paint1", ""))), listed("paint1", "2"), Content{}, nil, nil, same},
		{"the entry has none now", of(paint), listed("paint2", ""), Content{}, nil, nil, same},
		{"held", of(held), listed("paint1", "2"), Content{}, nil, []Difference{{0, 0, Held, false}}, []App{now("paint1", "2")}},
		{"undone", of(paint), listed("paint1", "2"), Content{}, []App{paint}, []Difference{{0, 0, Undone, false}}, []App{now("paint1", "2")}},
		{"it can be one that they left out", Content{Apps: []App{paint}, LeftOut: []App{entry("tool", "t11", "1")}}, listed("paint2", "2"), Content{}, nil, []Difference{{0, 0, MayBeLeftOut, true}}, []App{now("paint2", "2")}},
		{"a package of Chocolatey with the same entry", of(paint), choco, Content{}, nil, []Difference{{0, 0, "", false}}, []App{now("paint1", "2")}},
		{"a new entry", Content{}, listed("paint1", "1"), Content{}, nil, []Difference{{-1, 0, NeedFullLook, false}}, same},
		{"a new package", Content{}, choco, Content{}, nil, []Difference{{-1, 0, "", false}}, same},
		{"an entry that can be one that they left out", Content{LeftOut: []App{chess}}, listed("paint1", "1"), Content{}, nil, []Difference{{-1, 0, MayBeLeftOut, false}}, same},
		{"an app without a package", of(chess), entry("chess", "chess1", "2"), Content{}, nil, []Difference{{0, 0, "", false}}, same},
		{"the app has gone", of(paint, chess), entry("tool", "t1", "1"), Content{}, nil, []Difference{{1, -1, Gone, false}, {-1, 0, NeedFullLook, false}}, same},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.is == nil {
				tt.is = []App{tt.found}
			}
			for i := range tt.is {
				tt.is[i].Name = tt.found.Name
			}
			failed := map[string]bool{"winget": len(tt.save.Apps) > 0}
			got, is := LocalLook(tt.save, []App{tt.found}, failed, tt.last, tt.undone, []string{"winget"})
			if !reflect.DeepEqual(got, tt.want) || !reflect.DeepEqual(is, tt.is) {
				t.Errorf("differences = %+v, of %+v\nwant          %+v, of %+v", got, is, tt.want, tt.is)
			}
		})
	}
	// While Winget fails, its app stays as it is, also under a package of Chocolatey.
	if got := Look(of(paint), []App{choco}, fails, Content{}, nil); got != nil {
		t.Errorf("differences = %+v", got)
	}
}

func TestChange(t *testing.T) {
	paint := winget("Example.Paint", "paint", "paint1", "1")
	save := Content{Apps: []App{entry("paint", "paint1", "1"), entry("paint", "paint1", "0")}}
	want := Change{Source: "winget", Ref: "Example.Paint", Name: "paint 1", Key: "paint1", Publisher: "Example", Title: "paint", Change: "moved"}
	if got := (Difference{0, 0, "", false}).Change(save, []App{paint}); got != want {
		t.Errorf("another source = %+v", got)
	}
	want.From, want.To = "0", "1"
	if got := (Difference{1, 0, "", false}).Change(save, []App{paint}); got != want {
		t.Errorf("another version = %+v", got)
	}
	want.Change, want.From = "new", ""
	if got := (Difference{-1, 0, "", false}).Change(save, []App{paint}); got != want {
		t.Errorf("new = %+v", got)
	}
	want.Change = "not_checked"
	if got := (Difference{-1, 0, Uncertain, false}).Change(save, []App{paint}); got != want {
		t.Errorf("perhaps new = %+v", got)
	}
	if got := (Difference{1, -1, Uncertain, false}).Change(save, nil).Change; got != "not_checked" {
		t.Errorf("perhaps gone = %q", got)
	}
}

func TestTitle(t *testing.T) {
	for name, want := range map[string]string{
		"Example Tool 3.11.4 (64-bit)": "example tool (64-bit)",
		"Example Tool v3.11":           "example tool",
		"Example Tool (3.11.4)":        "example tool",
		"Example Tool 3.11.4.0":        "example tool",
		"Example Tool 2024":            "example tool 2024",
		"  Example   Tool ":            "example tool",
	} {
		if got := Title(name, "3.11.4", ""); got != want {
			t.Errorf("Title(%q) = %q, want %q", name, got, want)
		}
	}
	if got := Title("Example Tool 3.11", ""); got != "example tool" {
		t.Errorf("without a version, Title = %q", got)
	}
}

func TestCompare(t *testing.T) {
	paint, chess, music := winget("Example.Paint", "paint", "paint1", "1"), entry("chess", "chess1", "1"), entry("music", "music1", "1")
	held := winget("Example.Paint", "paint", "paint1", "2")
	held.Held = true
	word := func(app App, change, from, to string) Change {
		return Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, change, from, to, ""}
	}
	byLikeness := func(now, before App) Change {
		change := word(now, "moved", before.Version, now.Version)
		change.Likeness = LikenessMessage(before.Name)
		return change
	}
	from, to := Content{Apps: []App{paint, chess, music}}, Content{Apps: []App{held, entry("chess", "chess2", "2")}, LeftOut: []App{music}}
	for _, tt := range []struct {
		name     string
		from, to Content
		want     []Change
	}{
		{"the same", from, from, nil},
		{"there", from, to, []Change{word(held, "moved", "1", "2"), word(held, "held", "", ""), byLikeness(to.Apps[1], chess), word(music, "left_out", "1", "")}},
		{"and back", to, from, []Change{word(paint, "moved", "2", "1"), word(paint, "not_held", "", ""), byLikeness(chess, to.Apps[1]), word(music, "new", "", "1")}},
		{"one of two packages with one entry is left out", Content{Apps: []App{chocoPaint(), paint}}, Content{LeftOut: []App{paint}}, []Change{word(chocoPaint(), "gone", "1", ""), word(paint, "left_out", "1", "")}},
		{"a save that does not know them", from, Content{}, []Change{word(paint, "gone", "1", ""), word(chess, "gone", "1", ""), word(music, "gone", "1", "")}},
		// An app that waits is in no list. The row for it has the key, the publisher and the title of the entry that it can be.
		{"an app waits in the other save", Content{Apps: []App{paint, chess}}, Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, []Change{{"winget", "Example.Paint", "paint 1", "paint2", "Example", "paint", MayBeLeftOut, "1", "2", ""}}},
		{"and it is back", Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, Content{Apps: []App{paint, chess}}, []Change{word(paint, "new", "", "1")}},
		{"it waits in both", Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, nil},
		{"it waited, and the other save does not know it", Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, Content{Apps: []App{chess}}, []Change{word(paint, "gone", "1", "")}},
		{"it waited, and the other save leaves it out", Content{Apps: []App{chess}, Waiting: []Waiting{{paint, entry("paint", "paint2", "2")}}}, Content{Apps: []App{chess}, LeftOut: []App{paint}}, []Change{word(paint, "left_out", "1", "")}},
	} {
		if got := Compare(tt.from, tt.to); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func TestRenewal(t *testing.T) {
	paint1, paint2 := winget("Example.Paint", "paint", "paint1", "1"), winget("Example.Paint", "paint", "paint2", "2")
	music1, music2 := winget("Example.Music", "music", "music1", "1"), winget("Example.Music", "music", "music1", "2")
	chess1, chess2 := entry("chess", "chess1", "1"), entry("chess", "chess2", "2")
	listed := entry("paint", "paint1", "1")
	held := paint1
	held.Held = true
	of := func(apps ...App) Content { return Content{Apps: apps} }
	for _, tt := range []struct {
		name             string
		newest, answered Content
		found            []App
		failed           map[string]bool
		last             Content
		undone, updated  []App
		want, wantBehind []Difference
	}{
		{"the updated app, and one that updated itself", of(paint1, chess1), of(paint1, chess1), []App{paint2, chess2}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, "", false}, {1, 1, "", true}}, []Difference{{0, 0, "", false}, {1, 1, "", true}}},
		{"a new one stays out, and a gone one stays", of(paint1, chess1), of(paint1), []App{paint2, music1}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, "", false}}, []Difference{{0, 0, "", false}}},
		{"a new one that only the newest save has", of(paint1, music1), of(paint1), []App{paint2, music2}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, "", false}, {1, 1, "", false}}, []Difference{{0, 0, "", false}}},
		{"held", of(held), of(held), []App{paint2}, works, Content{}, nil, []App{paint2}, nil, nil},
		{"undone", of(music1, chess1), of(music1, chess1), []App{music2, chess2}, works, Content{}, []App{chess1}, []App{music2}, []Difference{{0, 0, "", false}}, []Difference{{0, 0, "", false}}},
		{"undone, and updated by the run", of(paint1), of(paint1), []App{paint2}, works, Content{}, []App{paint1}, []App{paint2}, []Difference{{0, 0, "", false}}, []Difference{{0, 0, "", false}}},
		{"it can be one that they left out", Content{Apps: []App{chess1}, LeftOut: []App{entry("tool", "tool1", "1")}}, of(chess1), []App{chess2}, works, Content{}, nil, nil, nil, nil},
		{"its source fails", of(paint1, chess1), of(paint1, chess1), []App{entry("paint", "paint2", "2"), entry("chess", "chess1", "2")}, fails, Content{}, nil, nil, []Difference{{1, 1, "", false}}, []Difference{{1, 1, "", false}}},
		{"another source", of(listed), of(listed), []App{paint2}, works, Content{}, nil, nil, nil, nil},
		{"another source, and updated by the run", of(listed), of(listed), []App{winget("Example.Paint", "paint", "paint1", "2")}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, "", false}}, []Difference{{0, 0, "", false}}},
		{"left out", Content{LeftOut: []App{paint1}}, Content{LeftOut: []App{paint1}}, []App{paint2}, works, Content{}, nil, []App{paint2}, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newest, answered := Renewal(tt.newest, tt.answered, tt.found, tt.failed, tt.last, tt.undone, tt.updated)
			if len(newest)+len(tt.want) > 0 && !reflect.DeepEqual(newest, tt.want) || len(answered)+len(tt.wantBehind) > 0 && !reflect.DeepEqual(answered, tt.wantBehind) {
				t.Errorf("Renewal = %+v and %+v\nwant      %+v and %+v", newest, answered, tt.want, tt.wantBehind)
			}
		})
	}
}

func TestUnanswered(t *testing.T) {
	paint, chess, music := winget("Example.Paint", "paint", "paint1", "1"), entry("chess", "chess1", "1"), entry("music", "music1", "1")
	got := Unanswered(Content{Apps: []App{paint, chess}}, Content{Apps: []App{paint, entry("chess", "chess2", "2"), music}})
	if len(got) != 2 || got[0].Change != "moved" || got[0].From != "1" || got[0].To != "2" || got[1].Change != "new" || got[1].Ref != "music1" {
		t.Errorf("Unanswered = %+v", got)
	}
}

// A source says later which entry a saved package has. When the person left out that entry, the package
// waits for them: no key is in a save and in its left-out apps at the same time.
func TestLookGivesNoSavedAppTheEntryOfALeftOutOne(t *testing.T) {
	paint := winget("Example.Paint", "paint", "paint1", "1")
	for _, tt := range []struct {
		name    string
		saved   App
		leftOut []App
		want    []Difference
	}{
		{"its entry is left out", noKey(paint), []App{entry("paint", "paint1", "1")}, []Difference{{0, 0, MayBeLeftOut, false}}},
		{"nothing is left out", noKey(paint), nil, []Difference{{0, 0, "", false}}},
		{"another package with that entry is left out", noKey(paint), []App{chocoPaint()}, []Difference{{0, 0, "", false}}},
		{"the save knew the entry", paint, []App{entry("paint", "paint1", "1")}, nil},
	} {
		if got := Look(Content{Apps: []App{tt.saved}, LeftOut: tt.leftOut}, []App{paint}, works, Content{}, nil); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: Look = %+v, want %+v", tt.name, got, tt.want)
		}
		// So it is after a run that updated the package.
		save := Content{Apps: []App{tt.saved}, LeftOut: tt.leftOut}
		newest, _ := Renewal(save, save, []App{paint}, works, Content{}, nil, []App{paint})
		if want := slices.DeleteFunc(slices.Clone(tt.want), func(d Difference) bool { return d.Wait != "" }); !slices.Equal(newest, want) {
			t.Errorf("%s: Renewal = %+v, want %+v", tt.name, newest, want)
		}
	}
}
