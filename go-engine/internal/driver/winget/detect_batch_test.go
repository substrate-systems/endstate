// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

const (
	sourceFailed = "Failed when searching source; results will not be included: winget\n"
	storeFailed  = "Failed when searching source; results will not be included: msstore\n"
)

// An app is missing only when Winget read the installed apps and searched the source. Where the list is not
// clear, Winget is asked about the app.
func TestDetectBatch_AsksWhereTheListIsNotClear(t *testing.T) {
	list, delay := takeSnapshotFn, retryDelay
	t.Cleanup(func() { takeSnapshotFn, retryDelay = list, delay })
	retryDelay = time.Nanosecond
	const long = "Example.AVeryLongPublisherName.AVeryLongNameOfAnApp"
	notes := []snapshot.SnapshotApp{{Name: "Example Notes", ID: "Example.Notes", Version: "2.5"}}
	cut := &snapshot.Unsure{IDs: []string{"Example.AVeryLong…"}}
	silent := &snapshot.Unsure{Err: driver.ErrUpdatesUnreachable}
	alone := wingetTable(english, []string{"Example Long", long, "3.1", "", ""})
	for name, tc := range map[string]struct {
		apps        []snapshot.SnapshotApp
		err         error
		out         string
		code        int
		asked       int
		isInstalled bool
		fails       bool
	}{
		"a whole list":                 {apps: notes},
		"no app of this source":        {},
		"a cut ID, installed":          {apps: notes, err: cut, out: alone, asked: 1, isInstalled: true},
		"a cut ID, not installed":      {apps: notes, err: cut, out: nothingFound, asked: 1},
		"a cut ID, no answer":          {apps: notes, err: cut, code: 15, asked: 1, fails: true},
		"a cut ID, no output":          {apps: notes, err: cut, asked: 1, fails: true},
		"a cut ID, not searched":       {apps: notes, err: cut, out: sourceFailed + nothingFound, asked: 1, fails: true},
		"another cut ID":               {apps: notes, err: &snapshot.Unsure{IDs: []string{"Other.A…"}}},
		"a silent source, installed":   {apps: notes, err: silent, out: alone, asked: 1, isInstalled: true},
		"a silent source, no answer":   {apps: notes, err: silent, out: sourceFailed + nothingFound, asked: 1, fails: true},
		"the apps could not be read":   {err: snapshot.ErrNoInstalledApp, fails: true},
		"no answer":                    {err: errors.New("broken"), fails: true},
		"no answer from a source only": {err: driver.ErrUpdatesUnreachable, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			lists, asked := 0, 0
			takeSnapshotFn = func() ([]snapshot.SnapshotApp, error) { lists++; return tc.apps, tc.err }
			d := New()
			d.ExecCommand = func(name string, args ...string) *exec.Cmd {
				asked++
				if !strings.Contains(strings.Join(args, " "), "--id "+long+" --source winget -e") {
					t.Errorf("asked %q", args)
				}
				return fakeCommand(tc.code, tc.out, "")(name, args...)
			}
			got, err := d.DetectBatch([]string{"Example.Notes", long})
			if (err != nil) != tc.fails || asked != tc.asked || got[long].Installed != tc.isInstalled || tc.isInstalled && got[long].Version != "3.1" {
				t.Errorf("%+v, %v, asked %d times", got, err, asked)
			}
			if err == nil && got["Example.Notes"].Installed != (len(tc.apps) > 0) {
				t.Errorf("Example.Notes: %+v", got)
			}
			if tries := map[bool]int{true: 2, false: 1}[errors.Is(tc.err, snapshot.ErrNoInstalledApp)]; lists != tries {
				t.Errorf("listed %d times, want %d", lists, tries)
			}
		})
	}
	var _ driver.BatchDetector = New()
}

func TestDetectBatch_UncertainVersions(t *testing.T) {
	list := wingetTable(english, []string{"Orb", "Orb.Studio", "Unknown", "", ""}, []string{"Flare", "Orb.Fl…", "1.0", "", ""})
	alone := wingetTable(english, []string{"Flare", "Orb.Flare", "< 1.2", "", ""})
	d := &WingetDriver{ExecCommand: fakeCommand(0, alone, "")}
	refs := []string{"Orb.Studio", "Orb.Flare"}
	got, err := d.detectBatch(refs, "winget", func() ([]snapshot.SnapshotApp, error) {
		return snapshot.InstalledIn(list, nil, "winget")
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if app := got[ref]; !app.Installed || app.Err != nil || app.Version != "" {
			t.Errorf("%s: %+v, want installed without a version", ref, app)
		}
	}
}

// The list of the Store names only the apps that Winget itself installed. So Winget is asked once about each
// other one, and an app without an answer costs only its own row.
func TestDetectBatchSource_AsksAboutEachAppOfTheStore(t *testing.T) {
	list := takeSnapshotSourceFn
	t.Cleanup(func() { takeSnapshotSourceFn = list })
	const listed, fromStore, gone, unread, next = "9NBLGGH4NNS1", "9NBLGGH4NNS2", "9NBLGGH4NNS3", "9NBLGGH4NNS4", "9NBLGGH4NNS5"
	for name, tc := range map[string]struct {
		answers map[string]answer
		asked   []string
		failed  []string
	}{
		"each has an answer": {map[string]answer{fromStore: {stdout: wingetTable(english, []string{"Example Paint", fromStore, "3.1", "", ""})}, gone: {stdout: nothingFound}, unread: {stdout: nothingFound}, next: {stdout: nothingFound}},
			[]string{fromStore, gone, unread, next}, nil},
		"one has none": {map[string]answer{fromStore: {stdout: wingetTable(english, []string{"Example Paint", fromStore, "3.1", "", ""})}, gone: {stdout: nothingFound}, unread: {exitCode: 15}, next: {stdout: nothingFound}},
			[]string{fromStore, gone, unread, next}, []string{unread}},
		"one search fails": {map[string]answer{fromStore: {stdout: wingetTable(english, []string{"Example Paint", fromStore, "3.1", "", ""})}, gone: {stdout: storeFailed + nothingFound}, unread: {stdout: nothingFound}, next: {stdout: storeFailed + nothingFound}},
			[]string{fromStore, gone, unread, next}, []string{gone, next}},
		// The Store is not asked again for each app.
		"the Store is silent": {map[string]answer{fromStore: {stdout: wingetTable(english, []string{"Example Paint", fromStore, "3.1", "", ""})}, gone: {stdout: storeFailed + nothingFound}, unread: {stdout: storeFailed + nothingFound}},
			[]string{fromStore, gone, unread}, []string{gone, unread, next}},
	} {
		t.Run(name, func(t *testing.T) {
			takeSnapshotSourceFn = func(source string) ([]snapshot.SnapshotApp, error) {
				if source != "msstore" {
					t.Errorf("listed %s", source)
				}
				return []snapshot.SnapshotApp{{Name: "Example Notes", ID: listed, Version: "2.5"}}, nil
			}
			var asked []string
			d := &WingetDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
				ref := args[slices.Index(args, "--id")+1]
				if asked = append(asked, ref); !strings.Contains(strings.Join(args, " "), "--source msstore -e") {
					t.Errorf("asked %q", args)
				}
				return fakeCommand(tc.answers[ref].exitCode, tc.answers[ref].stdout, "")(name, args...)
			}}
			got, err := d.DetectBatchSource([]string{listed, fromStore, gone, unread, next}, "msstore")
			if err != nil || !slices.Equal(asked, tc.asked) {
				t.Fatalf("%v, asked %q, want %q", err, asked, tc.asked)
			}
			for ref, app := range got {
				if app.Installed != (ref == listed || ref == fromStore) || (app.Err != nil) != slices.Contains(tc.failed, ref) {
					t.Errorf("%s: %+v", ref, app)
				}
			}
			if len(got) != 5 {
				t.Errorf("%d answers", len(got))
			}
		})
	}
}

// The exit code for a missing app is also the one after a search that failed. A process on Linux cannot end
// with it, so the test asks the function.
func TestOneAppIsMissingOnlyAfterASearch(t *testing.T) {
	const noApp = -1978335212 // 0x8A150014
	for _, tc := range []struct {
		name, out, source string
		code              int
		isMissing         bool
		reason            error
	}{
		// With this code, a list of all apps has to say what it means.
		{"not found", nothingFound, "winget", noApp, false, errNoInstalledApp},
		{"not found, German", "Es wurde kein installiertes Paket gefunden, das den Eingabekriterien entspricht.\r\n", "msstore", noApp, false, errNoInstalledApp},
		{"the other source failed", sourceFailed + nothingFound, "msstore", noApp, false, errNoInstalledApp},
		{"an old copy of the source", "Failed in attempting to update the source: winget\r\n" + nothingFound, "winget", noApp, false, errNoInstalledApp},
		{"not searched", storeFailed + nothingFound, "msstore", noApp, false, driver.ErrUpdatesUnreachable},
		{"not searched, German", "Fehler beim Durchsuchen der Quelle. Ergebnisse werden nicht einbezogen: msstore\r\nEs wurde kein installiertes Paket gefunden, das den Eingabekriterien entspricht.\r\n", "msstore", noApp, false, driver.ErrUpdatesUnreachable},
		{"not searched, Korean", "원본을 검색하는 동안 실패했습니다. 결과가 포함되지 않습니다. msstore\r\n입력 조건과 일치하는 설치된 패키지를 찾을 수 없습니다.\r\n", "msstore", noApp, false, driver.ErrUpdatesUnreachable},
		{"not searched, Italian", "Errore durante la ricerca nell'origine; i risultati non verranno inclusi: 'winget'\r\nNon è stato trovato alcun pacchetto installato corrispondente ai criteri di input.\r\n", "winget", noApp, false, driver.ErrUpdatesUnreachable},
		{"a source that cannot be opened", "", "msstore", -1978335163, false, driver.ErrUpdatesUnreachable}, // 0x8A150045
		{"code 0, missing", nothingFound, "winget", 0, true, nil},
		{"code 0, not searched", sourceFailed + nothingFound, "winget", 0, false, driver.ErrUpdatesUnreachable},
		{"code 0, no text", "", "winget", 0, false, driver.ErrUpdatesUnreadable},
		{"code 0, a line that nobody knows", "One.\n", "winget", 0, false, driver.ErrUpdatesUnreadable},
		{"code 0, two lines that nobody knows", "One.\nTwo.\n", "winget", 0, false, driver.ErrUpdatesUnreadable},
		{"another error", nothingFound, "winget", 1, false, nil},
	} {
		found, _, err := askAbout(func(...string) (string, int, error) { return tc.out, tc.code, nil }, "Example.Notes", tc.source)
		if found || (err == nil) != tc.isMissing || tc.reason != nil && !errors.Is(err, tc.reason) {
			t.Errorf("%s: %v, %v", tc.name, found, err)
		}
	}
}
