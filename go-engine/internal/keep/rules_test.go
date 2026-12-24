// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package keep

import (
	"reflect"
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

func nixTool(version string) App { return App{Source: "nix_user", Ref: "tool", Version: version} }

func by(publisher string, app App) App {
	app.Publisher = publisher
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
		{
			"left out under a name that is gone", Content{Apps: []App{newPaint}}, Content{LeftOut: []App{paintEntry}}, nil, fails,
			Kept{Drop: []int{0}, LeftOut: []App{newPaint}, NotKept: []App{newPaint}},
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
			"left out just now", Content{LeftOut: []App{paintEntry}}, Content{Apps: []App{paint}}, nil, fails,
			Kept{LeftOut: []App{paintEntry, paint}},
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
		{"another source knows it", Content{Apps: []App{winget("Example.Paint", "paint", "paint1", "2")}}, Content{Apps: []App{paint}}, nil, fails, Kept{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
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
		{"new, moved and gone", Content{Apps: []App{paint, chess}}, []App{entry("chess", "chess1", "2"), tool11}, works, Content{}, nil, []Difference{{0, -1, Gone}, {1, 0, ""}, {-1, 1, ""}}},
		{"held", Content{Apps: []App{held}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, Held}}},
		{"a new key", Content{Apps: []App{chess}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, ""}}},
		{"another version beside it", Content{Apps: []App{tool11}}, []App{tool11, tool12}, works, Content{}, nil, []Difference{{-1, 1, ""}}},
		{"two entries fit", Content{Apps: []App{tool11}}, []App{entry("tool", "a", "3.11"), entry("tool", "b", "3.12")}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, Uncertain}, {-1, 1, Uncertain}}},
		{"one entry for two that are gone", Content{Apps: []App{tool11, tool12}}, []App{entry("tool", "a", "3.13")}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {1, -1, Uncertain}, {-1, 0, Uncertain}}},
		{"its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "paint1", "2"), tool11}, fails, Content{}, nil, []Difference{{-1, 1, NeedFullLook}}},
		{"it changes its source", Content{Apps: []App{entry("paint", "paint1", "1")}}, []App{paint}, works, Content{}, nil, []Difference{{0, 0, ""}}},
		{"it is there under both sources", Content{Apps: []App{entry("paint", "paint1", "1"), paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone}}},
		{"its entry belongs to another one", Content{Apps: []App{tool11, winget("Example.Tool.11", "tool", "t11", "3.11")}}, []App{winget("Example.Tool.11", "tool", "t11", "3.11"), tool12}, works, Content{}, nil, []Difference{{0, -1, Gone}, {-1, 1, ""}}},
		{"its entry is not known now", Content{Apps: []App{paint}}, []App{{Source: "winget", Ref: "Example.Paint", Version: "1"}}, works, Content{}, nil, nil},
		{"its entry was not known", Content{Apps: []App{{Source: "winget", Ref: "Example.Paint", Version: "1"}}}, []App{paint}, works, Content{}, nil, []Difference{{0, 0, ""}}},
		{"left out", Content{LeftOut: []App{paint}}, []App{entry("paint", "paint1", "2")}, works, Content{}, nil, nil},
		{"left out, and a new key", Content{LeftOut: []App{chess}}, []App{newChess}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"left out after the save that they went back to", Content{}, []App{chess}, works, Content{LeftOut: []App{chess}}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"in the save that they went back to", Content{Apps: []App{chess}}, []App{entry("chess", "chess1", "2")}, works, Content{LeftOut: []App{chess}}, nil, []Difference{{0, 0, ""}}},
		{"undone", Content{}, []App{chess}, works, Content{}, []App{chess}, []Difference{{-1, 0, Undone}}},
		{"undone, and a new key", Content{}, []App{newChess}, works, Content{}, []App{chess}, []Difference{{-1, 0, Undone}}},
		{"undone, and another version beside it", Content{}, []App{tool11, tool12}, works, Content{}, []App{tool11}, []Difference{{-1, 0, Undone}, {-1, 1, ""}}},
		{"left out, and a new name with a new key", Content{LeftOut: []App{magic}}, []App{newMagic}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"undone, and a new name with a new key", Content{}, []App{newMagic}, works, Content{}, []App{magic}, []Difference{{-1, 0, Undone}}},
		{"a new name with a new key takes no place", Content{Apps: []App{magic}}, []App{newMagic}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, Uncertain}}},
		{"a new app of the publisher of a left-out one", Content{LeftOut: []App{chess}}, []App{tool11}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"the same while the left-out one is there", Content{LeftOut: []App{chess}}, []App{chess, tool11}, works, Content{}, nil, []Difference{{-1, 1, ""}}},
		{"left out, and another publisher with its key", Content{LeftOut: []App{chess}}, []App{by("Other", entry("go", "chess1", "2"))}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"left out, and another publisher with its name", Content{LeftOut: []App{chess}}, []App{by("Other", newChess)}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"left out, and Winget has another one", Content{LeftOut: []App{paint}}, []App{winget("Example.Go", "go", "go1", "1")}, works, Content{}, nil, []Difference{{-1, 0, ""}}},
		{"left out in the save that they went back to, and taken in later", Content{LeftOut: []App{chess}}, []App{chess}, works, Content{Apps: []App{chess}}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
		{"left out in both", Content{LeftOut: []App{chess}}, []App{chess}, works, Content{LeftOut: []App{chess}}, nil, nil},
		{"left out later under its own key", Content{Apps: []App{tool11}}, []App{tool12}, works, Content{LeftOut: []App{tool12}}, nil, []Difference{{0, -1, Gone}, {-1, 0, MayBeLeftOut}}},
		{"a new key while a left-out app of the publisher is gone", Content{Apps: []App{chess}, LeftOut: []App{tool11}}, []App{newChess}, works, Content{}, nil, []Difference{{0, 0, MayBeLeftOut}}},
		{"another version in the same moment", Content{Apps: []App{chess}, LeftOut: []App{tool11}}, []App{entry("chess", "chess1", "2")}, works, Content{}, []App{tool12}, []Difference{{0, 0, ""}}},
		{"undone as an entry of the publisher that bought it", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint2", "3")}, works, Content{}, []App{by("Other", entry("paint", "paint1", "2"))}, []Difference{{0, 0, Undone}}},
		{"its key belongs to another publisher now", Content{Apps: []App{chess}}, []App{by("Other", entry("go", "chess1", "2")), newChess}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, Uncertain}, {-1, 1, Uncertain}}},
		{"no publisher", Content{Apps: []App{by("", chess)}}, []App{by("", entry("go", "chess1", "2"))}, works, Content{}, nil, []Difference{{0, 0, ""}}},
		{"no publisher in the save", Content{Apps: []App{by("", chess)}}, []App{chess}, works, Content{}, nil, nil},
		{"no publisher, and two that use the key", Content{Apps: []App{by("", chess)}}, []App{chess, by("Other", chess)}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, Uncertain}, {-1, 1, Uncertain}}},
		{"no publisher takes no place under a new key", Content{Apps: []App{by("", chess)}}, []App{by("", newChess)}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, Uncertain}}},
		{"two entries fit while its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "a", "2"), entry("paint", "b", "2")}, fails, Content{}, nil, []Difference{{-1, 0, Uncertain}, {-1, 1, Uncertain}}},
		{"a new key that Winget does not know", Content{Apps: []App{paint}}, []App{entry("paint", "paint2", "2")}, works, Content{}, nil, nil},
		{"a new key while its source fails", Content{Apps: []App{paint}}, []App{entry("paint", "paint2", "2")}, fails, Content{}, nil, nil},
		{"two apps of Winget with one name", Content{Apps: []App{paint}}, []App{winget("Example.Paint.Beta", "paint", "paint2", "2")}, works, Content{}, nil, []Difference{{0, -1, Gone}, {-1, 0, ""}}},
		{"two apps of one name without an uninstall list", Content{Apps: []App{{Source: "dnf", Ref: "paint", Title: "paint"}}}, []App{{Source: "flatpak", Ref: "org.example.Paint", Title: "paint"}}, works, Content{}, nil, []Difference{{0, -1, Gone}, {-1, 0, ""}}},
		{"a left-out one of the same name is gone too", Content{Apps: []App{tool11}, LeftOut: []App{tool12}}, []App{entry("tool", "t13", "3.13")}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, MayBeLeftOut}}},
		{"a left-out one has another key and the publisher that bought it", Content{Apps: []App{chess}}, []App{by("Other", chess), newChess}, works, Content{LeftOut: []App{by("Other", chess)}}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, MayBeLeftOut}, {-1, 1, Uncertain}}},
		{"a left-out one of another source has a new key", Content{Apps: []App{entry("paint", "paint1", "1")}}, []App{winget("Example.Paint", "paint", "paint3", "3")}, works, Content{LeftOut: []App{winget("Example.Paint", "paint", "paint2", "2")}}, nil, []Difference{{0, -1, Uncertain}, {-1, 0, MayBeLeftOut}}},
		{"one of two with one name is gone", Content{Apps: []App{entry("paint", "paint0", "1"), paint}}, []App{paint}, works, Content{}, nil, []Difference{{0, -1, Gone}}},
		{"a saved one of another source has a new key", Content{Apps: []App{entry("paint", "paint0", "1"), paint}}, []App{winget("Example.Paint", "paint", "paint2", "1")}, works, Content{}, nil, []Difference{{0, -1, Uncertain}, {1, 0, ""}}},
		{"the same version in another text", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint1", "1.0")}, works, Content{}, nil, nil},
		{"nobody can say the version of now", Content{Apps: []App{paint}}, []App{winget("Example.Paint", "paint", "paint1", "")}, works, Content{}, nil, nil},
		{"twice in the save and once here", Content{Apps: []App{nixTool("1"), nixTool("2")}}, []App{nixTool("2")}, works, Content{}, nil, []Difference{{0, -1, Gone}}},
		{"twice here and once in the save", Content{Apps: []App{nixTool("2")}}, []App{nixTool("1"), nixTool("2")}, works, Content{}, nil, nil},
		{"twice here and new", Content{}, []App{nixTool("1"), nixTool("2")}, works, Content{}, nil, []Difference{{-1, 0, ""}}},
		{"left out by an older save, and a part of it", Content{LeftOut: []App{{Source: "winget", Ref: "Example.Paint", Title: "paint"}}}, []App{by("Other", entry("paint helper", "paint3", "1"))}, works, Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}},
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
		{"another version", of(paint), listed("paint1", "2"), Content{}, nil, []Difference{{0, 0, ""}}, []App{now("paint1", "2")}},
		{"another key", of(paint), listed("paint2", "1"), Content{}, nil, []Difference{{0, 0, ""}}, []App{now("paint2", "1")}},
		{"both", of(paint), listed("paint2", "2"), Content{}, nil, []Difference{{0, 0, ""}}, []App{now("paint2", "2")}},
		{"two texts for one version", of(at("1.0.0.77", paint)), listed("paint1", "2.0.0.12"), Content{}, nil, nil, same},
		{"1 and 1.0", of(at("1.0", paint)), listed("paint1", "2.0"), Content{}, nil, []Difference{{0, 0, ""}}, []App{now("paint1", "2.0")}},
		{"the save has no version of the entry", of(at("", winget("Example.Paint", "paint", "paint1", ""))), listed("paint1", "2"), Content{}, nil, nil, same},
		{"the entry has none now", of(paint), listed("paint2", ""), Content{}, nil, nil, same},
		{"held", of(held), listed("paint1", "2"), Content{}, nil, []Difference{{0, 0, Held}}, []App{now("paint1", "2")}},
		{"undone", of(paint), listed("paint1", "2"), Content{}, []App{paint}, []Difference{{0, 0, Undone}}, []App{now("paint1", "2")}},
		{"it can be one that they left out", Content{Apps: []App{paint}, LeftOut: []App{entry("tool", "t11", "1")}}, listed("paint2", "2"), Content{}, nil, []Difference{{0, 0, MayBeLeftOut}}, []App{now("paint2", "2")}},
		{"a package of Chocolatey with the same entry", of(paint), choco, Content{}, nil, []Difference{{0, 0, ""}}, []App{now("paint1", "2")}},
		{"a new entry", Content{}, listed("paint1", "1"), Content{}, nil, []Difference{{-1, 0, NeedFullLook}}, same},
		{"a new package", Content{}, choco, Content{}, nil, []Difference{{-1, 0, ""}}, same},
		{"an entry that can be one that they left out", Content{LeftOut: []App{chess}}, listed("paint1", "1"), Content{}, nil, []Difference{{-1, 0, MayBeLeftOut}}, same},
		{"an app without a package", of(chess), entry("chess", "chess1", "2"), Content{}, nil, []Difference{{0, 0, ""}}, same},
		{"the app has gone", of(paint, chess), entry("tool", "t1", "1"), Content{}, nil, []Difference{{1, -1, Gone}, {-1, 0, NeedFullLook}}, same},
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
	if got := (Difference{0, 0, ""}).Change(save, []App{paint}); got != want {
		t.Errorf("another source = %+v", got)
	}
	want.From, want.To = "0", "1"
	if got := (Difference{1, 0, ""}).Change(save, []App{paint}); got != want {
		t.Errorf("another version = %+v", got)
	}
	want.Change, want.From = "new", ""
	if got := (Difference{-1, 0, ""}).Change(save, []App{paint}); got != want {
		t.Errorf("new = %+v", got)
	}
	want.Change = "not_checked"
	if got := (Difference{-1, 0, Uncertain}).Change(save, []App{paint}); got != want {
		t.Errorf("perhaps new = %+v", got)
	}
	if got := (Difference{1, -1, Uncertain}).Change(save, nil).Change; got != "not_checked" {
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
		return Change{app.Source, app.Ref, app.Name, app.Key, app.Publisher, app.Title, change, from, to}
	}
	from, to := Content{Apps: []App{paint, chess, music}}, Content{Apps: []App{held, entry("chess", "chess2", "2")}, LeftOut: []App{music}}
	for _, tt := range []struct {
		name     string
		from, to Content
		want     []Change
	}{
		{"the same", from, from, nil},
		{"there", from, to, []Change{word(held, "moved", "1", "2"), word(held, "held", "", ""), word(to.Apps[1], "moved", "1", "2"), word(music, "left_out", "1", "")}},
		{"and back", to, from, []Change{word(paint, "moved", "2", "1"), word(paint, "not_held", "", ""), word(chess, "moved", "2", "1"), word(music, "new", "", "1")}},
		{"a save that does not know them", from, Content{}, []Change{word(paint, "gone", "1", ""), word(chess, "gone", "1", ""), word(music, "gone", "1", "")}},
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
		{"the updated app, and one that updated itself", of(paint1, chess1), of(paint1, chess1), []App{paint2, chess2}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, ""}, {1, 1, ""}}, []Difference{{0, 0, ""}, {1, 1, ""}}},
		{"a new one stays out, and a gone one stays", of(paint1, chess1), of(paint1), []App{paint2, music1}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, ""}}, []Difference{{0, 0, ""}}},
		{"a new one that only the newest save has", of(paint1, music1), of(paint1), []App{paint2, music2}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, ""}, {1, 1, ""}}, []Difference{{0, 0, ""}}},
		{"held", of(held), of(held), []App{paint2}, works, Content{}, nil, []App{paint2}, nil, nil},
		{"undone", of(music1, chess1), of(music1, chess1), []App{music2, chess2}, works, Content{}, []App{chess1}, []App{music2}, []Difference{{0, 0, ""}}, []Difference{{0, 0, ""}}},
		{"undone, and updated by the run", of(paint1), of(paint1), []App{paint2}, works, Content{}, []App{paint1}, []App{paint2}, []Difference{{0, 0, ""}}, []Difference{{0, 0, ""}}},
		{"it can be one that they left out", Content{Apps: []App{chess1}, LeftOut: []App{entry("tool", "tool1", "1")}}, of(chess1), []App{chess2}, works, Content{}, nil, nil, nil, nil},
		{"its source fails", of(paint1, chess1), of(paint1, chess1), []App{entry("paint", "paint2", "2"), entry("chess", "chess1", "2")}, fails, Content{}, nil, nil, []Difference{{1, 1, ""}}, []Difference{{1, 1, ""}}},
		{"another source", of(listed), of(listed), []App{paint2}, works, Content{}, nil, nil, nil, nil},
		{"another source, and updated by the run", of(listed), of(listed), []App{winget("Example.Paint", "paint", "paint1", "2")}, works, Content{}, nil, []App{paint2}, []Difference{{0, 0, ""}}, []Difference{{0, 0, ""}}},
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
