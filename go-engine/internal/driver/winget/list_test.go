// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// wingetTable writes rows as Winget does: TableOutput.h of winget-cli, with the 120 columns that it takes
// when nobody looks at a console. A column without any value is not there.
func wingetTable(heading []string, rows ...[]string) string {
	wide := func(text string) (width int) {
		for _, letter := range text {
			width += columns(letter)
		}
		return width
	}
	widths := make([]int, len(heading))
	total, last := 0, 0
	for i := range heading {
		for _, row := range rows {
			widths[i] = max(widths[i], wide(row[i]))
		}
		if widths[i] > 0 {
			widths[i] = max(widths[i], wide(heading[i]))
			last, total = i, total+widths[i]+1
		}
	}
	total--
	for ; total >= 120; total-- {
		widths[slices.Index(widths, slices.Max(widths))]--
	}
	var out strings.Builder
	line := func(cells []string) {
		for i, cell := range cells {
			if widths[i] == 0 {
				continue
			}
			if wide(cell) > widths[i] {
				short := ""
				for _, letter := range cell {
					if wide(short)+columns(letter) > widths[i]-1 {
						break
					}
					short += string(letter)
				}
				cell = short + "…"
			}
			out.WriteString(cell)
			if i < last {
				out.WriteString(strings.Repeat(" ", widths[i]-wide(cell)+1))
			}
		}
		out.WriteString("\r\n")
	}
	line(heading)
	out.WriteString(strings.Repeat("-", total) + "\r\n")
	for _, row := range rows {
		line(row)
	}
	return out.String()
}

var english = []string{"Name", "Id", "Version", "Available", "Source"}

// headings are those of each language of Winget 1.11 (Localization/Resources of winget-cli).
var headings = [][]string{
	english, {"Name", "ID", "Version", "Verfügbar", "Quelle"}, {"Nombre", "Id", "Versión", "Disponible", "Origen"},
	{"Nom", "ID", "Version", "Disponible", "Source"}, {"Nome", "Id", "Versione", "Disponibile", "Origine"}, {"名前", "ID", "バージョン", "利用可能", "ソース"},
	{"이름", "장치 ID", "버전", "사용 가능", "원본"}, {"Nome", "ID", "Versão", "Disponível", "Origem"}, {"Имя", "ИД", "Версия", "Доступно", "Источник"},
	{"名称", "ID", "版本", "可用", "源"}, {"名稱", "識別碼", "版本", "可用", "來源"},
}

// offers writes the answer of `winget list --upgrade-available` with up to three tables, and with apps as
// name, ID, version, offered version and source.
func offers(heading []string, free, byName, pinned [][]string) string {
	out := nothingFound
	if len(free) > 0 {
		out = wingetTable(heading, free...) + fmt.Sprintf("%d upgrades available.\r\n", len(free)+len(byName)+len(pinned))
	}
	if len(byName) > 0 {
		out += "\r\nThe following packages have an upgrade available, but require explicit targeting for upgrade:\r\n" + wingetTable(heading, byName...)
	}
	if len(pinned) > 0 {
		out += "\r\n1 package(s) have a pin that needs to be removed before upgrade\r\n" + wingetTable(heading, pinned...)
	}
	return "\r   - \r   \\ \r" + strings.Repeat(" ", 119) + "\r" + out
}

func TestParseUpgradeTable(t *testing.T) {
	apps, _, _, err := parseUpgradeTable(realOutput(t, "table-winget-1.11.txt") + "1 upgrades available.\r\n")
	want := []driver.Update{{Ref: "ImageMagick.ImageMagick", Name: "ImageMagick 7.1.2-25 Q16-HDRI (64-bit) (2026-06…", Version: "7.1.2.25", Available: "7.1.2.38"}}
	if err != nil || !reflect.DeepEqual(apps, want) {
		t.Errorf("the real table = %+v, %v", apps, err)
	}

	row := func(name, ref, version, available string) []string {
		return []string{name, ref, version, available, ""}
	}
	const long = "Example.AVeryLongPublisherName.AVeryLongNameOfAnAppThatNeverEnds"
	notes := row("Example Notes 2", "Example.Notes", "2.5", "2.6")
	whole := offers(english, [][]string{notes, row("Example Paint", "Example.Paint", "3.1", "3.2")}, nil, nil)
	for name, tc := range map[string]struct {
		out     string
		want    string // each app as "name|ID|version|offer"
		cut     int
		hidden  bool
		problem error
	}{
		"one app":                  {out: offers(english, [][]string{notes}, nil, nil), want: "Example Notes 2|Example.Notes|2.5|2.6"},
		"three parts":              {out: offers(english, [][]string{notes}, [][]string{row("Chat", "7example.7example", "24.08", "25.01")}, [][]string{row("Player", "Example.Player", "4", "5")}), want: "Example Notes 2|Example.Notes|2.5|2.6, Chat|7example.7example|24.08|25.01, Player|Example.Player|4|5"},
		"only the later parts":     {out: offers(english, nil, [][]string{notes}, nil) + pinsHidden, want: "Example Notes 2|Example.Notes|2.5|2.6", hidden: true},
		"a source":                 {out: offers(english, [][]string{append(notes[:4:4], "winget")}, nil, nil), want: "Example Notes 2|Example.Notes|2.5|2.6"},
		"guessed and unknown":      {out: offers(english, [][]string{row("Notes", "Example.Notes", "< 2.5", "2.6"), row("Paint", "Example.Paint", "Unknown", "2.0")}, nil, nil), want: "Notes|Example.Notes||2.6, Paint|Example.Paint||2.0"},
		"versions with spaces":     {out: offers(english, [][]string{row("Notes", "Example.Notes", "2.5 SP1 (x64)", "2.6 SP1"), notes}, nil, nil), want: "Notes|Example.Notes|2.5 SP1 (x64)|2.6 SP1, Example Notes 2|Example.Notes|2.5|2.6"},
		"no name":                  {out: offers(english, [][]string{notes, row("", "Example.Paint", "3.1", "3.2")}, nil, nil), want: "Example Notes 2|Example.Notes|2.5|2.6, |Example.Paint|3.1|3.2"},
		"a long name":              {out: offers(english, [][]string{notes, row(strings.Repeat("Long name ", 12), "Example.Paint", "3.1", "3.2")}, nil, nil), want: "Example Notes 2|Example.Notes|2.5|2.6, " + strings.Repeat("Long name ", 12)[:86] + "…|Example.Paint|3.1|3.2"},
		"a long ID":                {out: offers(english, [][]string{notes, row(strings.Repeat("Long name ", 12), long, "3.1", "3.2")}, nil, nil), want: "Example Notes 2|Example.Notes|2.5|2.6", cut: 1},
		"no update":                {out: "\r-\r                \r" + nothingFound},
		"every update has a pin":   {out: nothingFound + pinsHidden, hidden: true},
		"only the line of pins":    {out: "\r\n" + pinsHidden, hidden: true},
		"no output":                {problem: driver.ErrUpdatesUnreadable},
		"other text":               {out: "Something else.\nAnd more.\n", problem: driver.ErrUpdatesUnreadable},
		"the end is missing":       {out: whole[:strings.Index(whole, "2 upgrades")], problem: driver.ErrUpdatesUnreadable},
		"a row is missing":         {out: strings.Replace(whole, "Example Paint   Example.Paint 3.1     3.2\r\n", "", 1), problem: driver.ErrUpdatesUnreadable},
		"a row is out of line":     {out: strings.Replace(whole, "Example Paint   ", "Example Paint  ", 1), problem: driver.ErrUpdatesUnreadable},
		"a row is only half":       {out: strings.Replace(whole, "3.1     3.2", "3.1", 1), problem: driver.ErrUpdatesUnreadable},
		"a source does not answer": {out: "Failed when searching source: winget\n" + nothingFound, problem: driver.ErrUpdatesUnreachable},
		"an old copy of a source":  {out: "Failed in attempting to update the source: winget\n" + whole[strings.LastIndex(whole[:strings.Index(whole, "Name")], "\r")+1:], problem: driver.ErrUpdatesUnreachable},
	} {
		apps, cut, hidden, err := parseUpgradeTable(tc.out)
		var got []string
		for _, app := range apps {
			got = append(got, strings.Join([]string{app.Name, app.Ref, app.Version, app.Available}, "|"))
		}
		if strings.Join(got, ", ") != tc.want || len(cut) != tc.cut || hidden != tc.hidden || !errors.Is(err, tc.problem) {
			t.Errorf("%s: %q, %d cut, %v, %v in\n%s", name, got, len(cut), hidden, err, tc.out)
		}
	}
}

// Any list of apps in any language of Winget comes back as it is.
func TestTheTableOfEachLanguage(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pick := func(from ...string) string { return from[random.IntN(len(from))] }
	for round := range 3000 {
		heading := headings[round%len(headings)]
		var parts [3][][]string
		var want []driver.Update
		for i := range parts {
			if i == 0 && random.IntN(5) == 0 {
				continue
			}
			for range random.IntN(4) {
				name := pick("Example", "例のメモ", "예제 노트", "Zürich", "Пример", "7", "Notes 2.5.0", "👍 Example", "e\u0301clair", "Example\u00a0Pro") + pick("", " 2.6", " (64-bit) with a rather long name behind it that goes on", " winget")
				ref := pick("Example.", "7example.", "Example.Longer.Publisher.") + pick("Notes", "Paint", "Reader.X64") + fmt.Sprint(len(want))
				version := pick("2.5", "2.5.0.12345", "Unknown", "< 2.0", "2.5 SP1", "build 7", "r12")
				available := pick("2.6", "2026.12.24.1", "3.0 beta", "v4")
				parts[i] = append(parts[i], []string{name, ref, version, available, ""})
				want = append(want, driver.Update{Ref: ref, Version: certain(version), Available: available})
			}
		}
		out := offers(heading, parts[0], parts[1], parts[2])
		apps, cut, _, err := parseUpgradeTable(out)
		if err != nil || len(cut) > 0 || len(apps) != len(want) {
			t.Fatalf("%v, %d apps of %d, %d cut in\n%s", err, len(apps), len(want), len(cut), out)
		}
		for i := range apps {
			apps[i].Name = ""
		}
		if len(want) > 0 && !reflect.DeepEqual(apps, want) {
			t.Fatalf("%+v\nwant %+v in\n%s", apps, want, out)
		}
	}
}

// Winget and Endstate can count the columns of a letter in two ways, and only in a name.
func TestALetterThatWingetCountsInAnotherWay(t *testing.T) {
	out := offers(english, [][]string{{"Example Paint 3", "Example.Paint", "3.1", "3.2", ""}, {"Notes X 2.5", "Example.Notes", "2.5", "2.6", ""}}, nil, nil)
	apps, _, _, err := parseUpgradeTable(strings.Replace(out, "X", "例", 1))
	if err != nil || len(apps) != 2 || apps[1].Ref != "Example.Notes" || apps[1].Version != "2.5" || apps[1].Available != "2.6" {
		t.Errorf("%+v, %v", apps, err)
	}
}

// Winget before 1.28 has no list with details. Its plain table gives everything but the entry in the
// uninstall list, so a third call has nothing to add.
func TestListUpdates_WithAnOlderWinget(t *testing.T) {
	defer func(was time.Duration) { retryDelay = was }(retryDelay)
	retryDelay = 0
	notes := func(offer string) []string { return []string{"Example Notes", "Example.Notes", "2.5.0", offer, ""} }
	mixer := []string{"Example Mixer", "Example.Mixer", "1.1", "1.2", ""}
	paint := []string{"Example Paint", "Example.Paint", "Unknown", "2.0", ""}
	long := []string{strings.Repeat("Long name ", 12), "Example.AVeryLongPublisherName.AVeryLongNameOfAnAppThatNeverEnds", "3.1", "3.2", ""}
	updates := func(apps ...driver.Update) driver.UpdateList { return driver.UpdateList{Updates: apps} }
	notesOffered := driver.Update{Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.5.9"}
	mixerHeld := driver.Update{Ref: "Example.Mixer", Name: "Example Mixer", Version: "1.1", Available: "1.2", Held: true}
	some := updates(notesOffered, mixerHeld)
	some.NotChecked = []driver.NotChecked{{Ref: "Example.Paint", Name: "Example Paint", Reason: driver.UpdateNoVersion}}
	for name, tc := range map[string]struct {
		withPins, without string
		code, calls       int
		want              driver.UpdateList
		err               error
	}{
		// The pin of Example Notes lets in only 2.5.9.
		"some are pinned": {offers(english, [][]string{notes("2.6.0"), paint}, nil, [][]string{mixer}), offers(english, [][]string{notes("2.5.9"), paint}, nil, nil) + pinsHidden, 0, 4, some, nil},
		"all are pinned":  {offers(english, nil, nil, [][]string{mixer}), nothingFound + pinsHidden, 0, 4, updates(mixerHeld), nil},
		"no updates":      {nothingFound, "", 0, 2, updates(), nil},
		"a cut ID":        {offers(english, [][]string{notes("2.5.9"), long}, nil, nil), offers(english, [][]string{notes("2.5.9"), long}, nil, nil), 0, 4, updates(notesOffered), driver.ErrUpdatesUnreadable},
		"no app at all":   {nothingFound, "", 0x8A150014, 4, updates(), driver.ErrUpdatesUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			got, err := listUpdates(context.Background(), func(args ...string) (string, int, error) {
				calls = append(calls, "winget "+strings.Join(args, " "))
				switch {
				case slices.Contains(args, "--details"):
					return realOutput(t, "details-winget-1.11.txt"), unknownArgument, nil
				case slices.Contains(args, "--include-pinned"):
					return tc.withPins, tc.code, nil
				}
				return tc.without, tc.code, nil
			})
			if !errors.Is(err, tc.err) || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("list = %+v, %v; want %+v, %v", got, err, tc.want, tc.err)
			}
			if len(calls) != tc.calls || calls[0] != withPinsArgs || calls[1] != tableArgs+" --include-pinned" {
				t.Errorf("calls = %q", calls)
			}
		})
	}
}

// One answer that nobody can read costs only the apps with a pin, with an old and with a new Winget.
func TestListUpdates_OneAnswerThatNobodyCanRead(t *testing.T) {
	notes, mixer := []string{"Example Notes", "Example.Notes", "2.5.0", "2.6.0", ""}, []string{"Example Mixer", "Example.Mixer", "1.1", "1.2", ""}
	pinHeading := []string{"Name", "Id", "Version", "Source", "Pin type", "Pinned version"}
	pinList := wingetTable(pinHeading, []string{"Example Mixer", "Example.Mixer", "1.1", "winget", "Blocking", ""})
	detail := func(number, name, ref, version, offer string) string {
		return number + name + " [" + ref + "]\nVersion: " + version + "\nAvailable Upgrades:\n  winget [" + offer + "]\n"
	}
	const broken = "Something else.\nAnd more.\n"
	for _, winget := range []struct {
		name                     string
		withPins, without, plain string
		unknown                  bool
	}{
		{"1.11", offers(english, [][]string{notes}, nil, [][]string{mixer}), offers(english, [][]string{notes}, nil, nil) + pinsHidden, "", true},
		{"1.30", detail("", "Example Notes", "Example.Notes", "2.5.0", "2.6.0") + "2 upgrades available.\n\n1 package(s) have a pin that needs to be removed before upgrade\n" + detail("", "Example Mixer", "Example.Mixer", "1.1", "1.2"),
			detail("", "Example Notes", "Example.Notes", "2.5.0", "2.6.0") + "1 upgrades available.\n" + pinsHidden, offers(english, [][]string{notes}, nil, nil) + pinsHidden, false},
	} {
		for name, tc := range map[string]struct {
			lost, pins   string
			notes, mixer string // the offered version, "held", or "?" for a row without one
			isIncomplete bool
			none         bool
		}{
			"all readable":           {notes: "2.6.0", mixer: "held"},
			"with pins":              {lost: "with pins", notes: "2.6.0", isIncomplete: true},
			"without pins":           {lost: "without pins", pins: pinList, notes: "2.6.0", mixer: "?"},
			"without, no pin":        {lost: "without pins", pins: "There are no pins configured.\n", notes: "2.6.0", mixer: "1.2"},
			"without, and the pins":  {lost: "without pins", pins: broken, none: true},
			"without, another pin":   {lost: "without pins", pins: wingetTable(pinHeading, []string{"Example Paint", `ARP\Machine\X64\Paint`, "1.1", "installed", "Blocking", ""}), none: true},
			"the versions":           {lost: "versions", pins: pinList, notes: "2.6.0", mixer: "held"},
			"the versions, the pins": {lost: "versions", pins: broken, notes: "?", mixer: "held"},
		} {
			if winget.unknown && tc.lost == "versions" {
				continue // there is no third call
			}
			t.Run(winget.name+" "+name, func(t *testing.T) {
				got, err := listUpdates(context.Background(), func(args ...string) (string, int, error) {
					details, pinned := slices.Contains(args, "--details"), slices.Contains(args, "--include-pinned")
					switch {
					case args[0] == "pin":
						return tc.pins, 0, nil
					case details && winget.unknown:
						return "", unknownArgument, nil
					case pinned && tc.lost == "with pins", !pinned && (details || winget.unknown) && tc.lost == "without pins":
						return broken, 0, nil
					case pinned:
						return winget.withPins, 0, nil
					case details || winget.unknown:
						return winget.without, 0, nil
					case tc.lost == "versions":
						return "", 1, nil
					}
					return winget.plain, 0, nil
				})
				if tc.none {
					if !errors.Is(err, driver.ErrUpdatesUnreadable) || len(got.Updates) > 0 {
						t.Fatalf("list = %+v, %v", got, err)
					}
					return
				}
				is := map[string]string{}
				for _, app := range got.Updates {
					switch {
					case app.Held:
						is[app.Ref] = "held"
					case app.Available == "":
						is[app.Ref] = "?"
					default:
						is[app.Ref] = app.Available
					}
				}
				var incomplete *driver.IncompleteUpdates
				if is["Example.Notes"] != tc.notes || is["Example.Mixer"] != tc.mixer || errors.As(err, &incomplete) != tc.isIncomplete || !tc.isIncomplete && err != nil {
					t.Errorf("%v, %v", is, err)
				}
			})
		}
	}
}
