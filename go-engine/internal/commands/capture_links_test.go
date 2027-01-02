// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// answered leaves an installed app with this answer of the person, and gives its folder.
func (b *linkBox) answered(id, started string) string {
	b.t.Helper()
	place := b.install(id, sumOf(id))
	last := &b.record.Installations[len(b.record.Installations)-1]
	last.Page, last.Started = "https://www.example.com/"+id, started
	b.save()
	return place
}

// captured runs a capture on this computer, and gives the rows of the save as a setup reads them.
func (b *linkBox) captured(flags CaptureFlags) (path string, rows map[string]manifest.App, answer *CaptureResult) {
	b.t.Helper()
	emptyCatalog(func() {
		var err error
		written, result, failed := capturing(b.t, flags)
		if failed != nil {
			b.t.Fatalf("capture %+v: %+v", flags, failed)
		}
		path, answer = filepath.Join(b.t.TempDir(), "save.jsonc"), result
		if err = os.WriteFile(path, readCaptureManifestBytes(b.t, written), 0o600); err != nil {
			b.t.Fatal(err)
		}
		save, loadErr := loadManifest(path)
		if loadErr != nil {
			b.t.Fatal(loadErr)
		}
		rows = map[string]manifest.App{}
		for _, app := range save.Apps {
			rows[app.ID] = app
		}
	})
	if c := answer.Counts; c.TotalFound != c.Included+c.Skipped && !flags.Update {
		b.t.Errorf("counts = %+v", c)
	}
	return path, rows, answer
}

func linkWarnings(answer *CaptureResult) map[string]string {
	codes := map[string]string{}
	for _, w := range answer.Warnings {
		if strings.HasPrefix(w.Code, "link_") {
			codes[w.Ref] = strings.TrimSpace(codes[w.Ref] + " " + w.Code)
		}
	}
	return codes
}

func newCaptureBox(t *testing.T) *linkBox {
	b := newLinkBox(t, "windows")
	recordWindows(t, nil)
	windowsHas("winget|Ex.Notes|Notes|2.0|notes")
	return b
}

func TestANewSaveHasTheLinkOfAnAppThatStarted(t *testing.T) {
	b := newCaptureBox(t)
	b.answered("good", applinks.StartedYes)
	b.answered("silent", "")
	b.answered("dead", applinks.StartedNo)
	updated := b.answered("updated", applinks.StartedYes)
	b.fine(os.WriteFile(filepath.Join(updated, "Tool.exe"), []byte("a later version"), 0o600))
	gone := b.answered("gone", applinks.StartedYes)
	b.fine(os.RemoveAll(gone))
	before := b.content()

	for name, flags := range map[string]CaptureFlags{"a save": {}, "a list for others": {Sanitize: true}, "a transfer": {Portable: true}} {
		_, rows, answer := b.captured(flags)
		for _, id := range []string{"good", "silent", "dead", "updated", "gone"} {
			row := rows[id]
			if row.ID == "" || row.Manual == nil || row.DisplayName != "The "+id || row.Page() != "https://www.example.com/"+id || row.Driver != "" || len(row.Refs) != 0 {
				t.Errorf("%s: the row of %s is %+v", name, id, row)
				continue
			}
			if want := `%LOCALAPPDATA%\Programs\Endstate Apps\The ` + id + "-" + sumOf(id)[:8] + `\Tool.exe`; row.Manual.VerifyPath != want {
				t.Errorf("%s: verifyPath of %s = %s, want %s", name, id, row.Manual.VerifyPath, want)
			}
			if got := row.Download != nil; got != (id == "good") {
				t.Errorf("%s: %s has its link: %v", name, id, got)
			}
			if got := row.Manual.From != nil; got != slices.Contains([]string{"silent", "dead", "updated"}, id) {
				t.Errorf("%s: %s names its file: %v", name, id, got)
			}
		}
		if d := rows["good"].Download; d != nil && (d.Problem != "" || d.URL != "https://downloads.example.com/good.zip" || d.SHA256 != sumOf("good") || d.Program != "Tool.exe") {
			t.Errorf("%s: the link is %+v", name, d)
		}
		if rows["ex-notes"].ID == "" {
			t.Errorf("%s: the package is not in it: %v", name, slices.Collect(maps.Keys(rows)))
		}
		want := map[string]string{"silent": applinks.OutNoAnswer, "dead": applinks.OutNotStarted, "updated": applinks.OutChanged, "gone": applinks.OutGone}
		if got := linkWarnings(answer); !maps.Equal(got, want) {
			t.Errorf("%s: warnings = %v, want %v", name, got, want)
		}
		for _, app := range answer.AppsIncluded {
			if app.ManifestID == "good" && (app.Source != "manual" || app.ID != "good") {
				t.Errorf("%s: the answer has %+v", name, app)
			}
		}
	}
	after := b.content() // a capture writes files of its own beside the record
	for path, was := range before {
		if now, there := after[path]; !there || now != was {
			t.Errorf("a capture changed %s", path)
		}
	}
	for path := range after {
		if _, there := before[path]; !there && strings.HasPrefix(path, b.links+string(filepath.Separator)) {
			t.Errorf("a capture made %s in the folder of the apps", path)
		}
	}
}

// The next save takes over what happened to an app. It leaves the rows of the person and of other computers alone.
func TestAnUpdatedSaveFollowsTheAppsFromLinks(t *testing.T) {
	b := newCaptureBox(t)
	for _, id := range []string{"stays", "removed", "deleted", "refused"} {
		b.answered(id, applinks.StartedYes)
	}
	save := b.write("save.jsonc", `{"version": 1, "name": "saved", "captureOs": "windows", "apps": [`+strings.Join([]string{
		linkRow("stays"), linkRow("removed"), linkRow("deleted"), linkRow("refused"), linkRow("elsewhere"),
		`{"id": "own", "displayName": "Own", "manual": {"verifyPath": "%PROGRAMFILES%\\Own\\own.exe", "launch": "https://www.example.com/own", "instructions": "Mine."}}`,
	}, ",")+`]}`)
	if _, err := b.run("remove", "2"); err != nil {
		t.Fatalf("%+v", err)
	}
	b.load()
	b.fine(os.RemoveAll(b.record.Installations[2].Place))
	if _, err := b.run("forget", "3"); err != nil {
		t.Fatalf("%+v", err)
	}
	b.load()
	b.record.Installations[3].Started = applinks.StartedNo
	b.save()

	// A run for one app changes no other row.
	_, rows, _ := b.captured(CaptureFlags{Update: true, Manifest: save, Only: "ex-notes"})
	for _, id := range []string{"stays", "removed", "deleted", "refused", "elsewhere"} {
		if rows[id].Download == nil {
			t.Errorf("--only took the link of %s", id)
		}
	}

	path, rows, answer := b.captured(CaptureFlags{Update: true, Manifest: save})
	if _, there := rows["removed"]; there || len(rows["own"].Manual.Instructions) == 0 {
		t.Errorf("rows = %v", rows)
	}
	for id, want := range map[string]bool{"stays": true, "elsewhere": true, "deleted": false, "refused": false} {
		if row := rows[id]; row.ID == "" || (row.Download != nil) != want || row.Page() != "https://www.example.com/"+id {
			t.Errorf("%s = %+v, and it has a link: %v", id, row, want)
		}
	}
	if rows["refused"].Manual.From == nil || rows["deleted"].Manual.From != nil || rows["deleted"].Manual.VerifyPath == "" {
		t.Errorf("refused = %+v, deleted = %+v", rows["refused"].Manual, rows["deleted"].Manual)
	}
	want := map[string]string{"removed": applinks.OutGone, "deleted": applinks.OutGone, "refused": applinks.OutNotStarted}
	if got := linkWarnings(answer); !maps.Equal(got, want) {
		t.Errorf("warnings = %v, want %v", got, want)
	}

	// The person tried once more, and the link comes back. A removal takes out the row without a link too.
	b.record.Installations[3].Started = applinks.StartedYes
	b.save()
	path, rows, answer = b.captured(CaptureFlags{Update: true, Manifest: path})
	if rows["refused"].Download == nil || rows["refused"].Manual.From != nil || len(linkWarnings(answer)) != 0 {
		t.Errorf("after yes: %+v, warnings %v", rows["refused"], linkWarnings(answer))
	}
	b.record.Installations[3].Started = applinks.StartedNo
	b.save()
	path, _, _ = b.captured(CaptureFlags{Update: true, Manifest: path})
	if _, err := b.run("remove", "4"); err != nil {
		t.Fatalf("%+v", err)
	}
	if _, rows, _ = b.captured(CaptureFlags{Update: true, Manifest: path}); rows["refused"].ID != "" {
		t.Errorf("the save still has the removed app: %+v", rows["refused"])
	}
}

func TestAnUpdateAddsAnAppFromALinkAndKeepsItOutWhenAsked(t *testing.T) {
	b := newCaptureBox(t)
	first, _, _ := b.captured(CaptureFlags{})
	b.answered("tool", applinks.StartedYes)
	path, rows, _ := b.captured(CaptureFlags{Update: true, Manifest: first})
	if rows["tool"].Download == nil {
		t.Fatalf("rows = %v", rows)
	}
	for _, name := range []string{"tool", "by_hand:tool"} {
		for what, flags := range map[string]CaptureFlags{"a new save": {Exclude: name}, "an updated one": {Update: true, Manifest: path, Exclude: name}, "one that did not have it": {Update: true, Manifest: first, Exclude: name}} {
			without, rows, answer := b.captured(flags)
			if rows["tool"].ID != "" || len(linkWarnings(answer)) != 0 {
				t.Errorf("%s has %s: %+v", what, name, rows["tool"])
			}
			if _, rows, _ = b.captured(CaptureFlags{Update: true, Manifest: without}); rows["tool"].ID != "" {
				t.Errorf("%s: the next update brought %s back", what, name)
			}
			if _, rows, _ = b.captured(CaptureFlags{Update: true, Manifest: without, Only: "tool"}); rows["tool"].Download == nil || rows["ex-notes"].ID == "" {
				t.Errorf("%s: --only did not bring %s back: %v", what, name, rows)
			}
		}
	}
	if _, rows, _ := b.captured(CaptureFlags{Only: "tool"}); len(rows) != 1 || rows["tool"].Download == nil {
		t.Errorf("--only tool: %v", rows)
	}
}

// Two rows with one ID, one address or one file would contradict each other, and a setup would install neither.
func TestAnAppFromALinkNeverMakesAnotherRowUnusable(t *testing.T) {
	b := newCaptureBox(t)
	b.answered("ex-notes", applinks.StartedYes)
	b.answered("tool", applinks.StartedYes)
	_, rows, answer := b.captured(CaptureFlags{})
	if rows["ex-notes"].Download != nil || rows["ex-notes"].Refs["windows"] != "Ex.Notes" || rows["tool"].Download == nil {
		t.Errorf("rows = %v", rows)
	}
	if got := linkWarnings(answer); !maps.Equal(got, map[string]string{"ex-notes": warningLinkNotAdded}) {
		t.Errorf("warnings = %v", got)
	}

	for name, c := range map[string]struct {
		row    string
		warned map[string]string
	}{
		"another ID":                       {linkRow("mine", "url=https://downloads.example.com/tool.zip", "sha256="+sumOf("tool")), nil},
		"another file at the address":      {linkRow("mine", "url=https://downloads.example.com/tool.zip"), map[string]string{"tool": warningLinkNotAdded}},
		"another program of the archive":   {linkRow("mine", "sha256="+sumOf("tool"), "program=Other.exe"), map[string]string{"tool": warningLinkNotAdded}},
		"another file with the ID of it":   {linkRow("tool", "url=https://downloads.example.com/other.zip", "sha256="+sumOf("other")), map[string]string{"tool": warningLinkNotAdded}},
		"an app of the person with its ID": {`{"id": "Tool", "displayName": "Own", "manual": {"verifyPath": "%PROGRAMFILES%\\Own\\own.exe", "launch": "https://www.example.com/own"}}`, map[string]string{"tool": warningLinkNotAdded}},
	} {
		save := b.write("save.jsonc", `{"version": 1, "name": "saved", "captureOs": "windows", "apps": [`+c.row+`]}`)
		before, err := loadManifest(save)
		if err != nil {
			t.Fatal(err)
		}
		was := before.Apps[0]
		_, rows, answer := b.captured(CaptureFlags{Update: true, Manifest: save, Exclude: "ex-notes"})
		linked := 0
		for _, row := range rows {
			if row.Download != nil {
				linked++
				if row.Download.Clash != "" || row.Download.SameAs != "" || row.Download.Problem != "" {
					t.Errorf("%s: %+v", name, row.Download)
				}
			}
		}
		now := rows[was.ID]
		if now.ID == "" || (now.Download == nil) != (was.Download == nil) || now.Download != nil && (now.Download.URL != was.Download.URL || now.Download.SHA256 != was.Download.SHA256) || linked > 1 {
			t.Errorf("%s: rows = %v", name, rows)
		}
		if got := linkWarnings(answer); !maps.Equal(got, c.warned) {
			t.Errorf("%s: warnings = %v, want %v", name, got, c.warned)
		}
	}
}

func TestACaptureGoesOnWithoutTheRecordOfTheLinks(t *testing.T) {
	b := newCaptureBox(t)
	b.answered("tool", applinks.StartedYes)
	path, _, _ := b.captured(CaptureFlags{})
	b.fine(os.WriteFile(applinks.RecordPath(state.StateDir()), []byte("{"), 0o600))
	_, rows, answer := b.captured(CaptureFlags{})
	if rows["ex-notes"].ID == "" || rows["tool"].ID != "" || len(warningsOf(answer.Warnings, warningLinkRecord)) != 1 {
		t.Errorf("rows = %v, warnings = %v", rows, answer.Warnings)
	}
	if _, rows, _ = b.captured(CaptureFlags{Update: true, Manifest: path}); rows["tool"].Download == nil {
		t.Errorf("an update without the record took the link: %+v", rows["tool"])
	}
}

func TestARebuildPassesTheApprovalsOn(t *testing.T) {
	b := newLinkBox(t, "windows")
	setup := b.setup(linkRow("tool"))
	for approved, want := range map[string]int{"": 0, b.approve("tool"): 1} {
		b.fetched = nil
		b.on(func() {
			if _, err := RunRebuild(RebuildFlags{From: setup, Links: approved, NoRestore: true}); err != nil {
				t.Fatalf("%+v", err)
			}
		})
		if len(b.fetched) != want {
			t.Errorf("with the approvals %q the run asked for %v", approved, b.fetched)
		}
	}
}

// A save keeps a download that this engine cannot read as the file has it. The file can spell a letter as a
// number, so the search for a login reads what the letters say.
func TestALoginInADownloadThatNobodyCanReadStaysOutOfTheSave(t *testing.T) {
	const login, plain = `https:\u002f\u002fme\u003asecret\u0040files.example.com/x`, `https:\u002f\u002ffiles.example.com/x`
	for name, test := range map[string]struct {
		field string
		kept  bool
	}{
		"a value":                     {`"mirror": "` + login + `"`, false},
		"a token behind \\u0026":      {`"mirror": "https://files.example.com/x?a=b\u0026access_token\u003dsecret"`, false},
		"a name":                      {`"` + login + `": 1`, false},
		"deep in a list":              {`"mirrors": [{"at": ["` + login + `"]}]`, false},
		"a field that is there twice": {`"mirror": "` + login + `", "mirror": "x"`, false},
		"no login":                    {`"mirror": "` + plain + `"`, true},
	} {
		var save manifest.Manifest
		row := `{"apps": [{"id": "tool", "manual": {"launch": "https://www.example.com/tool"}, "download": {"url": "https://downloads.example.com/tool.zip", ` + test.field + `}}]}`
		if err := json.Unmarshal([]byte(row), &save); err != nil || len(save.Apps) != 1 || save.Apps[0].Download == nil {
			t.Fatalf("%s: %v, %+v", name, err, save.Apps)
		}
		if said := leaveOutSavedLogins(&save); (len(save.Apps) == 1) != test.kept || (len(said) == 0) != test.kept {
			t.Errorf("%s: the save has %d apps, and capture says %+v", name, len(save.Apps), said)
		}
	}
}
