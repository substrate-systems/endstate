// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

var (
	sumA = strings.Repeat("0a", 32)
	sumB = strings.Repeat("0b", 32)
)

func app(id, name, url, sum, program string) manifest.App {
	return manifest.App{ID: id, DisplayName: name, Manual: &manifest.ManualApp{Launch: "https://www.example.com/tool"},
		Download: &manifest.Download{URL: url, SHA256: sum, Kind: "zip", Version: "1.2", Program: program}}
}

var tool = app("example-tool", "Example Tool", "https://downloads.example.com/tool-1.2.zip", sumA, "tool/Tool.exe")

// computer has a state folder and the folder of the apps.
type computer struct {
	t           *testing.T
	root, state string
	record      Record
}

func newComputer(t *testing.T) *computer {
	t.Helper()
	local := t.TempDir()
	return &computer{t: t, root: Root(local), state: filepath.Join(local, "state"), record: Record{Version: 1}}
}

// install puts files on the disk as an installation of app, and into the record.
func (c *computer) install(app manifest.App, files map[string]string) *Installation {
	c.t.Helper()
	i := Installation{Number: len(c.record.Installations) + 1, Step: StepInstalled, ID: app.ID, Name: app.DisplayName,
		Download: *app.Download, Place: Place(c.root, app.DisplayName, app.Download.SHA256), Entry: Entry{State: EntryNone}}
	for name, text := range files {
		c.write(filepath.Join(i.Place, name), text)
		sum := sha256.Sum256([]byte(text))
		i.Files = append(i.Files, File{Path: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(text))})
	}
	id, err := safepath.IdentityOf(i.Place)
	if err != nil {
		c.t.Fatal(err)
	}
	i.Folder = Identity{Volume: id.Volume, File: id.Index}
	c.record.Installations = append(c.record.Installations, i)
	c.save()
	return &c.record.Installations[len(c.record.Installations)-1]
}

func (c *computer) save() {
	c.t.Helper()
	data, err := json.Marshal(c.record)
	if err != nil {
		c.t.Fatal(err)
	}
	c.write(RecordPath(c.state), string(data))
}

func (c *computer) write(name, text string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) row(app manifest.App) *manifest.LinkRow {
	return Look(c.root, c.state).Row(app, true)
}

func TestARowSaysWhichAppItIsHere(t *testing.T) {
	files := map[string]string{"tool/Tool.exe": "program", "tool/lib.dll": "library", "tool/tool.ini": "a=1"}
	other := func(change func(*manifest.App)) manifest.App {
		d := *tool.Download
		a := tool
		a.Download = &d
		change(&a)
		return a
	}
	for name, test := range map[string]struct {
		app    manifest.App
		change func(*computer, *Installation)
		want   string
		says   []string
	}{
		"as it was":          {app: tool, want: "present"},
		"under another name": {app: other(func(a *manifest.App) { a.ID, a.DisplayName = "my-tool", "My Tool" }), want: "present"},
		"settings and new files": {app: tool, want: "present", change: func(c *computer, i *Installation) {
			c.write(filepath.Join(i.Place, "tool/tool.ini"), "a=2 and more")
			c.write(filepath.Join(i.Place, "tool/new.dll"), "new")
		}},
		"another library": {app: tool, want: "changed", change: func(c *computer, i *Installation) {
			c.write(filepath.Join(i.Place, "tool/lib.dll"), "LIBRARY")
		}},
		"unpacked again by the person": {app: tool, want: "changed", change: func(c *computer, i *Installation) {
			if err := os.Rename(i.Place, i.Place+" old"); err != nil {
				c.t.Fatal(err)
			}
			for name, text := range files {
				c.write(filepath.Join(i.Place, name), text)
			}
		}},
		"gone":          {app: tool, want: "changed", change: func(c *computer, i *Installation) { os.RemoveAll(i.Place) }},
		"not finished":  {app: tool, want: "changed", says: []string{"stopped before its end"}, change: func(c *computer, i *Installation) { i.Step, i.Working = StepReady, ".new-1"; c.save() }},
		"a new version": {app: other(func(a *manifest.App) { a.Download.SHA256, a.Download.Version = sumB, "2.0" }), want: "unclear", says: []string{"2.0", "1.2"}},
		"another address": {app: other(func(a *manifest.App) { a.Download.URL, a.Download.SHA256 = "https://other.example.org/tool.zip", sumB }), want: "unclear",
			says: []string{`"tool/Tool.exe" from "other.example.org"`, `"tool/Tool.exe" from "downloads.example.com"`}},
		"another program":      {app: other(func(a *manifest.App) { a.ID, a.Download.Program = "tool-64", "tool/Tool64.exe" }), want: "unclear"},
		"another file there":   {app: other(func(a *manifest.App) { a.ID, a.Download.SHA256 = "tool-2", sumB }), want: "unclear"},
		"removed, same folder": {app: tool, want: "folder_exists", change: func(c *computer, i *Installation) { i.Step = StepRemoved; c.save() }},
		"removed": {app: tool, want: "can_install", change: func(c *computer, i *Installation) {
			i.Step = StepRemoved
			c.save()
			os.RemoveAll(i.Place)
		}},
		"new": {app: app("other", "Other", "https://downloads.example.com/other.zip", sumB, "Other.exe"), want: "can_install", says: []string{"downloads.example.com"}},
		"a record that nobody can read": {app: tool, want: "unclear", says: []string{"links.json"}, change: func(c *computer, i *Installation) {
			c.write(RecordPath(c.state), `{"version":1,"installations":[`)
		}},
		"a record of a later version": {app: tool, want: "unclear", change: func(c *computer, i *Installation) { c.record.Version = 2; c.save() }},
		"a step of a later version":   {app: tool, want: "unclear", change: func(c *computer, i *Installation) { i.Step = "paused"; c.save() }},
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer(t)
			i := c.install(tool, files)
			if test.change != nil {
				test.change(c, i)
			}
			row := c.row(test.app)
			if row.State != test.want || !contains(row.Message, test.says) {
				t.Errorf("state %q, %q; want %q with %q", row.State, row.Message, test.want, test.says)
			}
			if there := test.want != "can_install" && !strings.HasPrefix(name, "a record") && !strings.HasPrefix(name, "a step"); there != (row.Folder == i.Place) {
				t.Errorf("folder %q, the app is at %q", row.Folder, i.Place)
			}
		})
	}
}

// The setup was compared with itself first, and no installed app makes such a row one to approve or
// one that is there.
func TestTheSetupDecidesBeforeTheComputer(t *testing.T) {
	c := newComputer(t)
	c.install(tool, map[string]string{"tool/Tool.exe": "program"})
	for want, change := range map[string]func(*manifest.Download){
		"conflict":      func(d *manifest.Download) { d.Clash = "one, two" },
		"same_as":       func(d *manifest.Download) { d.SameAs = "first" },
		"not_supported": func(d *manifest.Download) { d.Problem = "It is of another kind." },
	} {
		d := *tool.Download
		change(&d)
		a := tool
		a.Download = &d
		if row := c.row(a); row.State != want || !contains(row.Message, []string{d.Clash, d.SameAs, d.Problem}) {
			t.Errorf("state %q, %q; want %q", row.State, row.Message, want)
		} else if (row.URL == "") != (want == "not_supported") || row.Page == "" || row.Host != "downloads.example.com" {
			t.Errorf("%s: %+v", want, row)
		}
	}
	if row := Look(c.root, c.state).Row(tool, false); row.State != "other_system" {
		t.Errorf("another system: %+v", row)
	}
	if row := Look("", c.state).Row(tool, true); row.State != "unclear" {
		t.Errorf("no folder for local programs: %+v", row)
	}
	if row := Another().Row(tool, true); row.State != "can_install" {
		t.Errorf("a new computer: %+v", row)
	}
}

// Windows refuses these names, or takes them as another file. A change of only one result here would part the
// apps that are installed already from their folders: the record of each one names a place with the old result.
func TestTheFolderHasASafeName(t *testing.T) {
	for name, want := range map[string]string{
		"Example Tool": "Example Tool-0a0a0a0a", `..\..\evil`: `_.._evil-0a0a0a0a`, "a/b:c*?": "a_b_c__-0a0a0a0a", "con": "_con-0a0a0a0a",
		"COM1.tool": "_COM1.tool-0a0a0a0a", "nul .x": "_nul .x-0a0a0a0a", " . ": "_-0a0a0a0a", "ab\u202egnp": "ab_gnp-0a0a0a0a",
		strings.Repeat("ä", 200):           strings.Repeat("ä", 60) + "-0a0a0a0a",
		"Example Tool 2.1 (64-bit)_beta+1": "Example Tool 2.1 (64-bit)_beta+1-0a0a0a0a", "Example & Co. [Tool], 100%": "Example _ Co. _Tool__ 100_-0a0a0a0a",
		"  .Example Tool. ": "Example Tool-0a0a0a0a", "例え ツール": "例え ツール-0a0a0a0a", "e\u0301xample": "e\u0301xample-0a0a0a0a", "Example\u00a0Tool": "Example_Tool-0a0a0a0a",
		"": "_-0a0a0a0a", "COM10": "COM10-0a0a0a0a", "com\u00b9": "com_-0a0a0a0a", "Console": "Console-0a0a0a0a", "CONOUT$": "CONOUT_-0a0a0a0a",
		strings.Repeat("a", 59) + " and more":             strings.Repeat("a", 59) + "-0a0a0a0a",
		"Aux. The audio mixer " + strings.Repeat("b", 60): "_Aux. The audio mixer " + strings.Repeat("b", 39) + "-0a0a0a0a",
	} {
		if got := filepath.Base(Place("root", name, sumA)); got != want {
			t.Errorf("%q gives %q, want %q", name, got, want)
		}
	}
}

func contains(text string, parts []string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}

// An error of Windows ends with a full stop, and Go writes the call and its paths before it.
func TestAPersonReadsTheReasonAndAProgramTheCall(t *testing.T) {
	denied := errors.New("Access is denied.")
	old, now := filepath.Join("apps", "tool"), filepath.Join("apps", "gone")
	moved := &os.LinkError{Op: "rename", Old: old, New: now, Err: denied}
	opened := &fs.PathError{Op: "open", Path: old, Err: denied}
	for name, test := range map[string]struct {
		err        error
		want, call string
	}{
		"a move whose folder the sentence names": {fmt.Errorf("its folder %s cannot be moved: %w", Shown(old), moved),
			"It stays, because its folder " + Shown(old) + " cannot be moved: Access is denied. Close it.", moved.Error()},
		"a move alone":        {moved, "It stays, because " + Shown(old) + ": Access is denied. Close it.", moved.Error()},
		"an open file":        {opened, "It stays, because " + Shown(old) + ": Access is denied. Close it.", opened.Error()},
		"no call":             {denied, "It stays, because Access is denied. Close it.", ""},
		"a failure inside it": {failure(ReasonRecord, "It is odd: %v.", opened), "It stays, because It is odd: " + Shown(old) + ": Access is denied. Close it.", opened.Error()},
	} {
		got := failure(ReasonNotMoved, "It stays, because %v. Close it.", test.err)
		call, _ := got.Detail()["call"].(string)
		if got.Message != test.want || call != test.call || got.Detail()["reason"] != ReasonNotMoved {
			t.Errorf("%s: %q with %v, want %q with the call %q", name, got.Message, got.Detail(), test.want, test.call)
		}
	}
	if got := AsFailure(ReasonFailed, opened); got.Message != Shown(old)+": Access is denied." || got.Reason != ReasonFailed || got.Call != opened.Error() {
		t.Errorf("an error without a reason gives %+v", got)
	}
}
