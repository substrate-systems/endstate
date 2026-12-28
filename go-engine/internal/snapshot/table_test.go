// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package snapshot

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable/tabletest"
)

// The headings of Winget are translated, and some have two words. Without the names an update of a save
// would never add an app.
func TestInstalledInEachLanguage(t *testing.T) {
	want := []SnapshotApp{
		{Name: "Example Runtime build313_25.1.1-2 (64-bit)", ID: "Example.Runtime3", Version: "build313_25.1.1-2"},
		{Name: "360 Example", ID: "360.360Example", Version: "1.0.0.1041"},
		{Name: "例のメモ帳", ID: "Example.Notes", Version: "2.5 2026"},
		{Name: "Node.js-Chat", ID: "7example.Chat.Beta", Version: "3.0.0-rc.1"},
		{Name: "Example Paint", ID: "9NBLGGH4NNS1", Version: "< 2.5"},
	}
	for _, heading := range tabletest.Headings {
		for _, offer := range []string{"", "build314_26.10.0-0"} {
			var rows [][]string
			for i, app := range want {
				rows = append(rows, []string{app.Name, app.ID, app.Version, offer, ""})
				if i > 0 {
					rows[i][3] = ""
				}
			}
			out := "\r-\r        \r" + tabletest.Table(heading, rows...) + "1 upgrades available.\r\n"
			restore := withFakeExec([]byte(out), nil)
			got, err := TakeSnapshot()
			restore()
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%+v, %v; want %+v in\n%s", got, err, want, out)
			}
		}
	}
}

// A list that can lack an app says so, and never gives another value as the ID.
func TestInstalledSaysWhatItCannotRead(t *testing.T) {
	const long = "Example.AVeryLongPublisherName.AVeryLongNameOfAnAppThatNeverEnds"
	notes := []string{"Example Notes", "Example.Notes", "2.5", "", ""}
	table := tabletest.Table(tabletest.English, notes, []string{"Example Paint", "Example.Paint", "3.1", "", ""})
	whole := []string{"Example.Notes", "Example.Paint"}
	for name, tc := range map[string]struct {
		out         string
		err         error
		want        []string
		lacks, sure string // an app that the list can lack, and one that is certainly not there
		problem     error
	}{
		"whole":                 {out: table, want: whole, sure: "Example.Other"},
		"a cut ID":              {out: tabletest.Table(tabletest.English, notes, []string{strings.Repeat("Long name ", 12), long, "3", "", ""}), want: whole[:1], lacks: long, sure: "Example.Other"},
		"a row out of line":     {out: strings.Replace(table, "Example Paint ", "Example  Paint ", 1), want: whole[:1], lacks: "Example.Paint", sure: "Example.Other"},
		"a cut in a name":       {out: table + "Example Library 2015 … Files\r\n", want: whole, sure: "Example.Other"},
		"an error and a table":  {out: table, err: exitCode(1), want: whole, lacks: "Example.Other"},
		"a silent source":       {out: "Failed when searching source: winget\r\n" + table, want: whole, lacks: "Example.Other", problem: driver.ErrUpdatesUnreachable},
		"an old copy of it":     {out: "Failed in attempting to update the source: winget\r\n" + table, want: whole, sure: "Example.Other"},
		"no readable app":       {out: noApp, err: exitError(toExit(0x8A150014)), problem: ErrNoInstalledApp},
		"no app of the source":  {out: noApp, sure: "Example.Other"},
		"after an old copy":     {out: "Failed in attempting to update the source: winget\r\n" + noApp, sure: "Example.Other"},
		"words of a new Winget": {out: "Nothing is here.\r\n", sure: "Example.Other"},
		"no app, not searched":  {out: "Failed when searching source; results will not be included: winget\r\n" + noApp, problem: driver.ErrUpdatesUnreachable},
		"only the failure":      {out: "Failed when searching source; results will not be included: winget\r\n", problem: driver.ErrUpdatesUnreachable},
		"an error as text":      {out: "An unexpected error occurred.\r\nExample.Notes\r\n", err: exitCode(15), problem: exitCode(15)},
		"text that nobody read": {out: "One.\r\nTwo.\r\n", problem: errUnreadable},
		"no output":             {problem: errUnreadable},
	} {
		for kind, winget := range map[string]Reader{"a look": Looking(context.Background()), "a save": {}} {
			was := runLook
			restore := withFakeExec([]byte(tc.out), tc.err)
			runLook = func(context.Context, *exec.Cmd, ...string) (string, int, error) {
				var code exitCode
				errors.As(tc.err, &code)
				if tc.problem == ErrNoInstalledApp && tc.err != nil {
					code = toExit(0x8A150014)
				}
				return tc.out, int(code), nil
			}
			apps, err := winget.Installed("winget")
			restore()
			runLook = was
			var got []string
			for _, app := range apps {
				got = append(got, app.ID)
			}
			var unsure *Unsure
			isUnsure := errors.As(err, &unsure)
			if !reflect.DeepEqual(got, tc.want) || tc.problem != nil && !errors.Is(err, tc.problem) || (err != nil) != (tc.problem != nil || tc.lacks != "") || isUnsure != (tc.lacks != "") {
				t.Errorf("%s, %s: %q, %v in\n%s", name, kind, got, err, tc.out)
				continue
			}
			if isUnsure && (!unsure.MayLack(tc.lacks) || tc.sure != "" && unsure.MayLack(tc.sure)) {
				t.Errorf("%s, %s: %+v", name, kind, unsure)
			}
		}
	}
}

const noApp = "No installed package found matching input criteria.\r\n"

// The first call for the Store on a new computer prints its agreements, also with the option that accepts them.
// Then Winget says that it installed no app of the Store. The first run has to read this as an answer.
func TestInstalledReadsTheFirstAnswerOfTheStore(t *testing.T) {
	english := "The `msstore` source requires that you view the following agreements before using.\r\n" +
		"Terms of Transaction: https://aka.ms/microsoft-store-terms-of-transaction\r\n" +
		"The source requires the current machine's 2-letter geographic region to be sent to the backend service to function properly (ex. \"US\").\r\n\r\n"
	german := "Die Quelle \"msstore\" erfordert, dass Sie die folgenden Vereinbarungen vor der Verwendung anzeigen.\r\n" +
		"Terms of Transaction: https://aka.ms/microsoft-store-terms-of-transaction\r\n" +
		"Die Quelle erfordert, dass die geografische Region des aktuellen Computers aus 2 Buchstaben an den Back-End-Dienst gesendet wird, damit er ordnungsgemäß funktioniert (z. B. „US“).\r\n\r\n"
	japanese := "'msstore' ソースでは、使用する前に次の契約を表示する必要があります。\r\n" +
		"Terms of Transaction: https://aka.ms/microsoft-store-terms-of-transaction\r\n" +
		"ソースが正常に機能するには、現在のマシンの 2 文字の地理的リージョンをバックエンド サービスに送信する必要があります (例: \"US\")。\r\n\r\n"
	paint := tabletest.Table(tabletest.English, []string{"Example Paint", "9NBLGGH4NNS1", "3.1", "", ""})
	for name, tc := range map[string]struct {
		out  string
		apps int
		err  error
	}{
		"English":                {english + noApp, 0, nil},
		"German":                 {german + "Es wurde kein installiertes Paket gefunden, das den Eingabekriterien entspricht.\r\n", 0, nil},
		"Japanese":               {japanese + "入力条件に一致するインストール済みのパッケージが見つかりませんでした。\r\n", 0, nil},
		"with an app":            {english + paint, 1, nil},
		"the search failed":      {english + "Failed when searching source; results will not be included: msstore\r\n" + noApp, 0, driver.ErrUpdatesUnreachable},
		"only the agreements":    {english, 0, errUnreadable},
		"words that nobody read": {english + "Nothing is here.\r\n", 0, errUnreadable},
	} {
		restore := withFakeExec([]byte("\r-\r        \r"+tc.out), nil)
		apps, err := TakeSnapshotSource("msstore")
		restore()
		if len(apps) != tc.apps || (err != nil) != (tc.err != nil) || !errors.Is(err, tc.err) {
			t.Errorf("%s: %+v, %v", name, apps, err)
		}
	}
}

// An answer without any details gets a second try, and an answer that there is no app does not need one.
func TestDetailsSaysWhatItCannotRead(t *testing.T) {
	for name, tc := range map[string]struct {
		out string
		err error
	}{
		"no app":         {noApp, nil},
		"not searched":   {"Failed when searching source; results will not be included: winget\r\n" + noApp, driver.ErrUpdatesUnreachable},
		"nothing at all": {"", errUnreadable},
		"other text":     {"One.\r\nTwo.\r\n", errUnreadable},
	} {
		restore := withFakeExec([]byte(tc.out), nil)
		details, err := Reader{}.Details("winget")
		restore()
		if len(details) != 0 || (err != nil) != (tc.err != nil) || !errors.Is(err, tc.err) {
			t.Errorf("%s: %+v, %v", name, details, err)
		}
	}
}

func toExit(code uint32) exitCode { return exitCode(int32(code)) }

// An older Winget ends the list of the Store with the same exit code when it cannot read the apps and when none
// is from the Store. The apps of the Store in a save then have to count as missing, and not as unread.
func TestAnEmptyStoreOfAnOlderWingetIsAnAnswer(t *testing.T) {
	notes := []string{"Example Notes", `ARP\Machine\X64\Example Notes`, "2.5", "", ""}
	app := tabletest.Table(tabletest.English, notes)
	withStore := tabletest.Table(tabletest.English, notes, []string{"Example Paint", "9NBLGGH4NNS1", "3.1", "", "msstore"}, []string{"Example Tool", "Example.Tool", "1.0", "", "winget"})
	none := exitError(toExit(0x8A150014))
	was := ExecCommand
	defer func() { ExecCommand = was }()
	for name, tc := range map[string]struct {
		source, all string
		added       string // a source that somebody added
		fails       error
		apps        []string
		want        error
	}{
		"Winget reads the apps":         {source: "msstore", all: app},
		"with a source that is silent":  {source: "msstore", all: app, fails: exitCode(1)},
		"it was busy at the Store":      {source: "msstore", all: withStore, apps: []string{"9NBLGGH4NNS1"}},
		"the Store did not answer":      {source: "msstore", all: "Failed when searching source; results will not be included: msstore\r\n" + app, want: ErrNoInstalledApp},
		"Winget cannot read them":       {source: "msstore", all: noApp, fails: none, want: ErrNoInstalledApp},
		"only an error":                 {source: "msstore", all: "Something else.\r\n", want: ErrNoInstalledApp},
		"another source would be asked": {source: "msstore", all: withStore, added: `{"Name":"corp"}`, want: ErrNoInstalledApp},
		// Windows always has apps of the community source, so its empty list is no answer.
		"the community source": {source: "winget", all: app, want: ErrNoInstalledApp},
	} {
		ExecCommand = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if slices.Contains(args, "--source") {
				return []byte(noApp), none
			}
			if args[0] == "source" {
				return []byte(`{"Name":"msstore"}` + "\r\n" + `{"Name":"winget"}` + "\r\n" + `{"Explicit":true,"Name":"winget-font"}` + "\r\n" + tc.added), nil
			}
			return []byte(tc.all), tc.fails
		}
		apps, err := TakeSnapshotSource(tc.source)
		var got []string
		for _, app := range apps {
			got = append(got, app.ID)
		}
		if !slices.Equal(got, tc.apps) || !errors.Is(err, tc.want) || (err == nil) != (tc.want == nil) {
			t.Errorf("%s: %v, %v; want %v, %v", name, got, err, tc.apps, tc.want)
		}
	}
}
