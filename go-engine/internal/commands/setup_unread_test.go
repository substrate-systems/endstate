// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

func TestSetupReportsUnreadCapture(t *testing.T) {
	newComputer(t, "windows")
	ownUserDir(t)
	root := writeTargetCatalogue(t)
	t.Setenv("ENDSTATE_ROOT", root)
	path := func(record string) string {
		folder := t.TempDir()
		write(t, filepath.Join(folder, "manifest.jsonc"), `{
			"version": 1, "name": "Example setup", "captureOs": "windows",
			"apps": [{"id":"writer","refs":{"windows":"Example.FixtureWriter"},
				"fingerprint":{"key":"writer","publisher":"Example"},"equivalents":{"dnf":["writer"]}}]
			`+record+`}`)
		return zipFolder(t, folder)
	}
	saved := path(`,
		"unreadApps":[{"source":"dnf","ref":"Writer"},{"source":"uninstall_list","ref":"writer"},
			{"source":"winget","ref":"Example.\u001bNotes\nNew"}],
		"unreadSettings":["apps.fixture-writer","apps.unknown","*"],
		"unreadSources":["msstore"]`)
	older := path(`,"readSources":["winget"]`)
	const want = `{"apps":[{"source":"winget","ref":"Example.\u001bNotes\nNew"}],"settings":[{"moduleId":"apps.fixture-writer","displayName":"FixtureWriter"},{"moduleId":"apps.unknown"},{"moduleId":"*"}],"sources":["msstore"]}`
	for name, run := range map[string]func(string) (any, *envelope.Error){
		"plan": func(path string) (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: path}) },
		"plan on another system": func(path string) (any, *envelope.Error) {
			return RunPlan(PlanFlags{Manifest: path, Target: "linux"})
		},
		"apply preview": func(path string) (any, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: path, DryRun: true})
		},
		"apply live": func(path string) (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: path}) },
		"rebuild preview": func(path string) (any, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: path, DryRun: true})
		},
		"rebuild live": func(path string) (any, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: path, NoRestore: true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			withMockDriver(&mockDriver{installed: map[string]bool{"Example.FixtureWriter": true}}, func() {
				answer := func(path string) (string, string) {
					t.Helper()
					result, err := run(path)
					if err != nil {
						t.Fatalf("setup: %+v", err)
					}
					data, marshalErr := json.Marshal(result)
					if marshalErr != nil {
						t.Fatal(marshalErr)
					}
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(data, &fields); err != nil {
						t.Fatal(err)
					}
					if strings.Count(string(data), `"unread":`) > 1 {
						t.Error("the answer printed the object twice")
					}
					return string(fields["unread"]), Text(result, false)
				}
				got, plain := answer(saved)
				if got != want {
					t.Errorf("unread = %s, want %s", got, want)
				}
				for _, part := range []string{"Example.�Notes New", "FixtureWriter", "apps.unknown", "msstore"} {
					if !strings.Contains(plain, part) {
						t.Errorf("terminal text is missing %q", part)
					}
				}
				if strings.Contains(plain, "\x1b") || strings.Contains(plain, "\nNew") {
					t.Errorf("terminal text contains the raw name: %q", plain)
				}
				if got, plain := answer(older); got != "" || strings.Contains(plain, "could not read") {
					t.Errorf("older save reported unread = %q in %q", got, plain)
				}
			})
		})
	}
}

func TestCaptureRecordsUnreadSources(t *testing.T) {
	failed := map[string]error{"chocolatey": errors.New("no answer")}
	recordWindows(t, failed)
	check := func(flags CaptureFlags, want ...string) string {
		t.Helper()
		_, result := seenCapture(t, flags)
		var info struct {
			Version       int      `json:"version"`
			ReadSources   []string `json:"readSources"`
			UnreadSources []string `json:"unreadSources"`
		}
		if err := json.Unmarshal(readCaptureManifestBytes(t, result.OutputPath), &info); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(info.UnreadSources, want) {
			t.Errorf("unreadSources = %q, want %q", info.UnreadSources, want)
		}
		for _, source := range want {
			if slices.Contains(info.ReadSources, source) {
				t.Errorf("failed source %s was read completely", source)
			}
		}
		if info.Version != 1 {
			t.Errorf("version = %d, want 1", info.Version)
		}
		return result.OutputPath
	}
	before := check(CaptureFlags{}, "chocolatey")
	check(CaptureFlags{Drivers: []string{"winget"}})
	check(CaptureFlags{Share: true, Only: "vendor-player"})
	check(CaptureFlags{Sanitize: true})
	check(CaptureFlags{Portable: true})
	delete(failed, "chocolatey")
	// An update that does not ask the source knows nothing new about it.
	check(CaptureFlags{Update: true, Manifest: before, Drivers: []string{"winget"}}, "chocolatey")
	check(CaptureFlags{Update: true, Manifest: before})
}

func TestCaptureRecordsAPartlyReadSource(t *testing.T) {
	recordLinux(t)
	withDiscovery(t, func(result *discovery.Result) error {
		result.Sources = append(result.Sources, discovery.SourceStatus{ID: discoveryID("dnf"), State: discovery.SourceFailed, Discovered: 1})
		return nil
	})
	_, result := linuxSeenCapture(t, CaptureFlags{})
	var info struct {
		UnreadSources []string `json:"unreadSources"`
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, result.OutputPath), &info); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(info.UnreadSources, "dnf") {
		t.Errorf("unreadSources = %q, want dnf", info.UnreadSources)
	}
}

// A refresh clears a mark, also when no app changed. It adds none: the first capture read the source.
func TestRefreshOnlyClearsTheMarksOfSources(t *testing.T) {
	app := &pcApp{source: "winget", ref: "Example.Writer", name: "Writer", version: "1"}
	c := newPC(t, app)
	c.fails["chocolatey"] = errors.New("no answer")
	c.byHand(nil)
	c.switchOn(true)
	marks := func(want ...string) {
		t.Helper()
		if got := c.newest().UnreadSources; !slices.Equal(got, want) {
			t.Errorf("unreadSources = %q, want %q", got, want)
		}
	}
	marks("chocolatey")
	app.version = "2"
	c.refresh(SavesFlags{})
	marks("chocolatey")

	delete(c.fails, "chocolatey")
	if result := c.refresh(SavesFlags{}); result.Save == nil || len(result.Save.Changes) != 0 {
		t.Errorf("want a new save with only the mark cleared, got %+v", result)
	}
	marks()

	c.fails["chocolatey"] = errors.New("no answer")
	if result := c.refresh(SavesFlags{}); result.Status != refreshUnchanged {
		t.Errorf("a source that fails today changed the save: %+v", result)
	}
	app.version = "3"
	c.refresh(SavesFlags{})
	marks()
}

// A computer without an app from the Store answers that the Store is not available, and that reads it whole.
func TestAnEmptyStoreClearsItsMark(t *testing.T) {
	t.Run("refresh", func(t *testing.T) {
		c := newPC(t, &pcApp{source: "winget", ref: "Example.Writer", name: "Writer", version: "1"})
		c.fails["msstore"] = errors.New("no answer")
		c.byHand(nil)
		c.switchOn(true)
		if got := c.newest().UnreadSources; !slices.Equal(got, []string{"msstore"}) {
			t.Fatalf("unreadSources = %q, want msstore", got)
		}
		c.fails["msstore"] = snapshot.ErrNoSource
		c.refresh(SavesFlags{})
		if got := c.newest().UnreadSources; len(got) != 0 {
			t.Errorf("unreadSources = %q, want none", got)
		}
	})
	t.Run("update", func(t *testing.T) {
		failed := map[string]error{"msstore": errors.New("no answer")}
		recordWindows(t, failed)
		_, before := seenCapture(t, CaptureFlags{})
		failed["msstore"] = snapshot.ErrNoSource
		_, now := seenCapture(t, CaptureFlags{Update: true, Manifest: before.OutputPath})
		if was, is := savedFile(t, before).UnreadSources, savedFile(t, now).UnreadSources; !slices.Equal(was, []string{"msstore"}) || len(is) != 0 {
			t.Errorf("unreadSources = %q, then %q; want msstore, then none", was, is)
		}
	})
}

func TestUnreadSetupGroupsEntriesThatCouldBelongToSavedApps(t *testing.T) {
	for _, app := range []struct{ source, ref, entry string }{
		{"winget", "Example.Notes", "notes"},
		{"chocolatey", "editor", "editor-key"},
	} {
		t.Run(app.source, func(t *testing.T) {
			recordWindows(t, nil)
			windowsHas("winget|Example.Player|Player|1|player")
			_, before := seenCapture(t, CaptureFlags{})
			windowsHas("winget|Example.Player|Player|1|player",
				app.source+"|"+app.ref+"|Example App|1|"+app.entry+"=Another Name", "blind|"+app.source)
			_, now := seenCapture(t, CaptureFlags{Update: true, Manifest: before.OutputPath})
			save := savedFile(t, now)
			if !slices.ContainsFunc(save.Apps, func(a manifest.App) bool {
				return a.Refs["windows"] == app.ref && a.Fingerprint == nil
			}) || !slices.ContainsFunc(save.UnreadApps, func(a manifest.LeftOutApp) bool {
				return a.Source == "uninstall_list" && a.Ref == app.entry
			}) {
				t.Fatal("the fixture must hold the package without its key and record the unmatched entry")
			}
			unread := unreadOf(save, nil)
			if unread == nil || len(unread.Apps) > 0 {
				t.Errorf("the save named apps as unread: %+v", unread)
			}
			var p page
			p.unread(unread)
			if got := strings.Count(p.String(), "could not be matched"); got != 1 {
				t.Errorf("want one sentence about unmatched entries, got %q", p.String())
			}
		})
	}
}

func TestUnreadSetupOmitsAppsLeftOutOnPurpose(t *testing.T) {
	recordWindows(t, nil)
	const notes = "winget|Ex.Notes|Notes|1|notes"
	windowsHas(notes)
	_, before := seenCapture(t, CaptureFlags{})
	windowsHas(notes, "chocolatey|tool|tool|1|tool=Tool", "blind|chocolatey")
	_, now := seenCapture(t, CaptureFlags{Update: true, Manifest: before.OutputPath, Exclude: "chocolatey:tool"})
	save := savedFile(t, now)
	if !slices.ContainsFunc(save.UnreadApps, func(a manifest.LeftOutApp) bool {
		return a.Source == "uninstall_list" && a.Ref == "tool"
	}) || !slices.ContainsFunc(save.LeftOut, func(a manifest.LeftOutApp) bool {
		return a.Source == "chocolatey" && a.Ref == "tool" && a.By == manifest.ByPerson
	}) {
		t.Fatal("the fixture must have an unmatched uninstall entry and a package left out on purpose")
	}
	save.UnreadApps = append(save.UnreadApps, manifest.LeftOutApp{Source: "chocolatey", Ref: "Tool"})
	unread := unreadOf(save, nil)
	if unread != nil && len(unread.Apps) > 0 {
		t.Errorf("the setup named a left-out app: %+v", unread)
	}
}

func TestUnreadSetupUsesUninstallDisplayNames(t *testing.T) {
	recordWindows(t, nil)
	const notes = "winget|Ex.Notes|Notes|1|notes"
	const key = "{00000000-0000-0000-0000-000000000001}"
	windowsHas(notes, "chocolatey|editor|editor|1|"+key+"=Example Editor", "blind|chocolatey")
	_, private := seenCapture(t, CaptureFlags{Exclude: "ex-notes"})
	save := savedFile(t, private)
	if !slices.ContainsFunc(save.UnreadApps, func(a manifest.LeftOutApp) bool {
		return a.Source == "uninstall_list" && a.Ref == key && a.Name == "Example Editor"
	}) {
		t.Errorf("the saved entry has no display name: %+v", save.UnreadApps)
	}
	// The same reading can leave unmatched entries. A file for others carries none.
	for _, flags := range []CaptureFlags{
		{Share: true, Only: "editor", Exclude: "ex-notes"},
		{Sanitize: true, Exclude: "ex-notes"},
		{Portable: true, Exclude: "ex-notes"},
	} {
		_, shared := seenCapture(t, flags)
		if got := savedFile(t, shared).UnreadApps; len(got) > 0 {
			t.Errorf("a file for others has unread entries: %+v", got)
		}
	}

	// A save can supply a name for an entry whose ownership is known.
	save = &manifest.Manifest{CaptureRecord: manifest.CaptureRecord{UnreadApps: []manifest.LeftOutApp{
		{Source: "uninstall_list", Ref: key, Name: "Example \x1bEditor"},
		{Source: "uninstall_list", Ref: "{00000000-0000-0000-0000-000000000002}"},
		{Source: "uninstall_list", Ref: "{00000000-0000-0000-0000-000000000003}"},
	}}}
	unread := unreadOf(save, nil)
	data, err := json.Marshal(unread)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"name":"Example \u001bEditor"`) ||
		!strings.Contains(string(data), `"unmatchedUninstallEntries":2`) {
		t.Errorf("want the name and the unnamed-entry count, got %s", data)
	}
	var p page
	p.unread(unread)
	if plain := p.String(); !strings.Contains(plain, "Example �Editor") ||
		strings.Contains(plain, "{00000000") || strings.Contains(plain, "\x1b") {
		t.Errorf("want the cleaned display name without keys, got %q", plain)
	}
}

func TestUnreadSetupExplainsAppsHeldFromFailedSources(t *testing.T) {
	save := &manifest.Manifest{
		Apps:          []manifest.App{{ID: "editor", SeenSource: "chocolatey"}},
		CaptureRecord: manifest.CaptureRecord{UnreadSources: []string{"chocolatey", "winget"}},
	}
	var p page
	p.unread(unreadOf(save, nil))
	if plain := p.String(); !strings.Contains(plain, "from an earlier reading of \"chocolatey\".") ||
		strings.Contains(plain, "from an earlier reading of \"winget") {
		t.Errorf("want an explanation about the source whose apps are held, got %q", plain)
	}
}
