// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// windowsHas is a Windows computer with these apps, each written as "source|ref|name|version|entries".
// The entries of the uninstall list are written as "key=Name@Publisher", with commas between them; name
// and publisher have a default. An app of the uninstall list alone has its key as ref. A source with an
// exclamation mark does not answer or, for the uninstall list, not completely, one with a question mark is empty, and "blind|" is a source that does
// not say which entries its packages have. "unnamed|" is one that does not give their names either.
// "unlisted|key" takes an entry out of the list, which its package still names. The Store and Chocolatey
// always have one more app.
func windowsHas(lines ...string) {
	packages := map[string][]driver.InstalledPackage{
		"msstore":    {{Ref: "9NBLGGH49999", DisplayName: "Base Store", Version: "1", InventoryRelationshipKnown: true}},
		"chocolatey": {{Ref: "chocolatey", DisplayName: "chocolatey", Version: "1", InventoryRelationshipKnown: true}},
		"winget":     {{Ref: "Base.Winget", DisplayName: "Base", Version: "1", InventoryRelationshipKnown: true}},
	}
	listed := []arp.Entry{{Key: "Base_is1", DisplayName: "Base Thing", DisplayVersion: "1", Publisher: "Example"}}
	state := map[string]string{}
	entry := func(text, name, version string) arp.Entry {
		text, publisher, _ := strings.Cut(text, "@")
		key, own, _ := strings.Cut(text, "=")
		e := arp.Entry{Key: key, LocalIdentifier: "id-" + key, DisplayName: cmp.Or(own, name), DisplayVersion: version, Publisher: cmp.Or(publisher, "Example")}
		// Two package managers can name one entry, and the list has it once.
		if !slices.ContainsFunc(listed, func(other arp.Entry) bool {
			return other.Key == e.Key && other.DisplayName == e.DisplayName && other.Publisher == e.Publisher
		}) {
			listed = append(listed, e)
		}
		return e
	}
	for _, line := range lines {
		part := append(strings.Split(line, "|"), "", "", "", "")
		switch source := part[0]; {
		case strings.HasSuffix(source, "!"), strings.HasSuffix(source, "?"):
			state[source[:len(source)-1]] = source[len(source)-1:]
		case source == "blind", source == "unnamed":
			state[part[1]] = source
		case source == "uninstall_list":
			entry(part[1], part[2], part[3])
		case source == "unlisted":
			listed = slices.DeleteFunc(listed, func(e arp.Entry) bool { return e.Key == part[1] })
		default:
			p := driver.InstalledPackage{Ref: part[1], DisplayName: part[2], Version: part[3], InventoryRelationshipKnown: true}
			for text := range strings.SplitSeq(part[4], ",") {
				if text != "" {
					p.InventoryLocalIdentifiers = append(p.InventoryLocalIdentifiers, entry(text, part[2], part[3]).LocalIdentifier)
				}
			}
			packages[source] = append(packages[source], p)
		}
	}
	useWindows(func(source string) ([]driver.InstalledPackage, error) {
		found := slices.Clone(packages[source])
		switch state[source] {
		case "!":
			return nil, errors.New("exit status 1")
		case "?":
			return nil, nil
		case "blind", "unnamed":
			for i := range found {
				if state[source] == "unnamed" {
					found[i].DisplayName = ""
				}
				found[i].InventoryLocalIdentifiers, found[i].InventoryRelationshipKnown = nil, false
			}
		}
		return found, nil
	}, listed)
	uninstallListErrorFn = func() error {
		if state["uninstall_list"] != "" {
			return errors.New("access is denied")
		}
		return nil
	}
}

// savedLine writes an app of a save as "id source:ref entry seenVersion", with "=version" for a held one.
func savedLine(app manifest.App) string {
	in, entry := installPlace(savedAppOf(app).capturedApp), "-"
	if app.Fingerprint != nil {
		entry = app.Fingerprint.Key
	}
	line := strings.Join([]string{app.ID, cmp.Or(in.source, "-") + ":" + in.ref, entry, cmp.Or(app.SeenVersion, "-")}, " ")
	if app.Version != "" {
		line += " =" + app.Version
	}
	return line
}

func savedLines(t *testing.T, path string) (lines []string) {
	t.Helper()
	for _, entry := range modelEntries(t, path) {
		if !strings.Contains(strings.ToLower(entry.ID), "base") && entry.ID != "9nblggh49999" && entry.ID != "chocolatey" {
			lines = append(lines, savedLine(entry.App))
		}
	}
	return lines
}

func warningCodes(warnings []CommandWarning) (codes []string) {
	for _, w := range warnings {
		if strings.HasPrefix(w.Code, "uncertain_") || strings.HasPrefix(w.Code, "pinned_") {
			codes = append(codes, w.Code+" "+w.Source+" "+w.Ref)
		}
	}
	return codes
}

// Each case is a computer at the first save, the same one later, an update there, and what the save has
// then. The scan at the end has all sources, and says only what the update had said.
func TestAnUpdateAsksTheComparisonWhichAppIsWhich(t *testing.T) {
	recordWindows(t, nil)
	diary, notes := "winget|Ex.Diary|Private Diary|1.0|diary,diary-help=Private Diary Help", "winget|Ex.Notes|Notes|1.0|notes,notes-help=Notes Help"
	cases := map[string]struct {
		first     []string
		flags     CaptureFlags
		later     []string
		only      string
		exclude   string
		pin       bool
		apps, out []string
		warnings  []string
		scan      []string // the rows that are not "same"
	}{
		"Winget is empty": {
			first: []string{diary, notes}, flags: CaptureFlags{Exclude: "ex-diary"},
			later: []string{diary, notes, "winget?"},
			apps:  []string{"ex-notes winget:Ex.Notes - 1.0"}, out: []string{"winget Ex.Diary"},
			scan: []string{"winget Ex.Diary left_out"},
		},
		"Winget is empty, and there is one more app": {
			first: []string{notes},
			later: []string{notes, "winget?", "uninstall_list|mixer|Mixer|2.0"},
			apps:  []string{"ex-notes winget:Ex.Notes - 1.0"},
			scan:  []string{"uninstall_list mixer not_checked/source_failed"}, // the save did not read Winget
		},
		"Chocolatey has no record any more": {
			first: []string{"chocolatey|diary|diary|1.0|diary_is1=Private Diary", "chocolatey|notes|notes|1.0|notes_is1=My Notes"}, flags: CaptureFlags{Exclude: "diary"},
			later: []string{"chocolatey|diary|diary|1.0|diary_is1=Private Diary", "chocolatey|notes|notes|1.0|notes_is1=My Notes", "blind|chocolatey"},
			apps:  []string{"notes chocolatey:notes notes_is1 1.0"}, out: []string{"chocolatey diary"},
			scan: []string{"chocolatey diary left_out"},
		},
		"a left-out runtime with an update number": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"}, flags: CaptureFlags{Exclude: "{381}"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"},
			out:   []string{"uninstall_list {381} Example"}, warnings: []string{"uncertain_match_left_out uninstall_list {391}"},
			scan: []string{"uninstall_list {391} not_checked/uncertain_match"},
		},
		"a left-out app with its short version in the name": {
			first: []string{"uninstall_list|{py1}|Python 3.12.1 (64-bit)|3.12.1150.0"}, flags: CaptureFlags{Exclude: "{py1}"},
			later: []string{"uninstall_list|{py2}|Python 3.12.2 (64-bit)|3.12.2150.0"},
			out:   []string{"uninstall_list {py1} Example"}, warnings: []string{"uncertain_match_left_out uninstall_list {py2}"},
			scan: []string{"uninstall_list {py2} not_checked/uncertain_match"},
		},
		"a left-out app with another publisher": {
			first: []string{"uninstall_list|zoom1@Example Inc.|Zoom Workplace|6.1"}, flags: CaptureFlags{Exclude: "zoom1"},
			later: []string{"uninstall_list|zoom2@Example Communications|Zoom Workplace|6.2"},
			out:   []string{"uninstall_list zoom1 Example Inc."}, warnings: []string{"uncertain_match_left_out uninstall_list zoom2"},
			scan: []string{"uninstall_list zoom2 not_checked/uncertain_match"},
		},
		"a saved runtime with an update number": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"},
			apps:  []string{"{381} -: {381} 8.0.3810.9"}, warnings: []string{"uncertain_match uninstall_list {391}"},
			scan: []string{"uninstall_list {381} not_checked/uncertain_match", "uninstall_list {391} not_checked/uncertain_match"},
		},
		"the person leaves out one of two that a new app could be": {
			first: []string{"uninstall_list|toola@Example|Tool|1.0", "uninstall_list|toolb@Other|Tool|2.0"},
			later: []string{"uninstall_list|toolc@Third|Tool|3.0"}, exclude: "toola",
			apps:     []string{"toolb -: toolb 2.0"},
			out:      []string{"uninstall_list toola Example"},
			warnings: []string{"uncertain_match uninstall_list toolc"},
			scan:     []string{"uninstall_list toolb not_checked/uncertain_match", "uninstall_list toolc not_checked/uncertain_match"},
		},
		"the person leaves out one that a package can have now": {
			first: []string{"uninstall_list|toolb|Tool|2.0", "winget|Ex.Tool|Tool|1.0|"},
			later: []string{"winget|Ex.Tool|Tool|1.0|"}, exclude: "toolb",
			apps: []string{"ex-tool winget:Ex.Tool - 1.0"},
			out:  []string{"uninstall_list toolb Example"},
		},
		"a manager does not answer, and the uninstall list has an app like the one of the save": {
			first: []string{"chocolatey|notes|notes|1.0|notes", "uninstall_list|toola|Tool|1.0"},
			later: []string{"chocolatey!", "uninstall_list|toolb@Other|Tool|2.0"},
			apps:  []string{"notes chocolatey:notes notes 1.0", "toola -: toola 1.0"},
			scan: []string{"chocolatey chocolatey not_checked/source_failed", "chocolatey notes not_checked/source_failed",
				"uninstall_list toola not_checked/uncertain_match", "uninstall_list toolb not_checked/source_failed"},
		},
		"a package has the new entry of one saved app and one with the name of another": {
			first: []string{"uninstall_list|alpha|Tool|1.0", "uninstall_list|suite|Suite|2.0"},
			later: []string{"winget|Ex.Suite|Suite|2.0|suite2,help=Tool@Third"},
			apps:  []string{"alpha -: alpha 1.0", "suite winget:Ex.Suite suite 2.0"},
			scan:  []string{"uninstall_list alpha not_checked/uncertain_match"},
		},
		"the person leaves the new one out": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"}, exclude: "{391}",
			apps: []string{"{381} -: {381} 8.0.3810.9"}, warnings: []string{"uncertain_match uninstall_list {391}"},
			out:  []string{"uninstall_list {391} Example"},
			scan: []string{"uninstall_list {381} gone", "uninstall_list {391} left_out"},
		},
		"the person leaves the old one out": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"}, exclude: "{381}",
			out: []string{"uninstall_list {381} Example"}, warnings: []string{"uncertain_match_left_out uninstall_list {391}"},
			scan: []string{"uninstall_list {391} not_checked/uncertain_match"},
		},
		"the person takes the new one": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"}, only: "{391}",
			apps: []string{"{381} -: {391} 8.0.3910.13"},
		},
		"the person takes the new one by the old ID": {
			first: []string{"uninstall_list|{381}|Java 8 Update 381|8.0.3810.9"},
			later: []string{"uninstall_list|{391}|Java 8 Update 391|8.0.3910.13"}, only: "{381}",
			apps: []string{"{381} -: {391} 8.0.3910.13"},
		},
		"a held app comes from another manager, and the person names another app": {
			first: []string{"winget|Ex.Notes|Notes|1.1|notes", "winget|Ex.Zed|Zed|1.0|zed"}, flags: CaptureFlags{Pin: true},
			later: []string{"chocolatey|notes|notes|1.2|notes=Notes", "winget|Ex.Zed|Zed|2.0|zed"}, only: "ex-zed",
			apps: []string{"ex-notes winget:Ex.Notes notes 1.1 =1.1", "ex-zed winget:Ex.Zed zed 2.0 =1.0"}, warnings: []string{"pinned_version_kept winget Ex.Zed"},
			scan: []string{"chocolatey notes not_checked/other_source", "winget Ex.Zed moved/newer"},
		},
		"a held app comes from another manager": {
			first: []string{"winget|Ex.Notes|Notes|1.1|notes"}, flags: CaptureFlags{Pin: true},
			later: []string{"chocolatey|notes|notes|1.2|notes=Notes"},
			apps:  []string{"ex-notes winget:Ex.Notes notes 1.1 =1.1"}, warnings: []string{"pinned_version_kept chocolatey notes"},
			scan: []string{"chocolatey notes not_checked/other_source"},
		},
		"a held app comes from another manager, and the person names it": {
			first: []string{"winget|Ex.Notes|Notes|1.1|notes"}, flags: CaptureFlags{Pin: true},
			later: []string{"chocolatey|notes|notes|1.2|notes=Notes"}, only: "notes",
			apps: []string{"ex-notes chocolatey:notes notes 1.2"}, warnings: []string{"pinned_version_dropped chocolatey notes"},
		},
		"a held app comes from another manager, and the update holds versions": {
			first: []string{"winget|Ex.Notes|Notes|1.1|notes"}, flags: CaptureFlags{Pin: true},
			later: []string{"chocolatey|notes|notes|1.2|notes=Notes"}, pin: true,
			apps: []string{"ex-notes chocolatey:notes notes 1.2 =1.2"},
		},
		"an app gets a new name, a new version and a manager": {
			first: []string{"uninstall_list|tool_is1|Tool version 1.10|1.10"},
			later: []string{"winget|Ex.Tool|Tool version 3.0|3.0|tool2"},
			apps:  []string{"tool_is1 winget:Ex.Tool tool2 3.0"},
		},
		"an app loses its uninstall entry": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"},
			later: []string{"winget|Ex.Tool|Tool|2.0|"},
			apps:  []string{"ex-tool winget:Ex.Tool tool 2.0"}, // a later reading can have it again
		},
		"an app loses its uninstall entry, or it is in the part that does not open": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"},
			later: []string{"winget|Ex.Tool|Tool|2.0|", "uninstall_list!"},
			apps:  []string{"ex-tool winget:Ex.Tool tool 2.0"},
		},
		"only the uninstall list still knows an app": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"},
			later: []string{"uninstall_list|tool|Tool|2.0"},
			apps:  []string{"ex-tool winget:Ex.Tool tool 2.0"},
		},
		"a runtime and Endstate, which scan does not show": {
			first: []string{"winget|Microsoft.VCRedist.2015+.x64|Runtime|14.0|vc", "winget|" + endstateWingetIDs[0] + "|Endstate|2.0|endstate"}, flags: CaptureFlags{IncludeRuntimes: true},
			later: []string{"winget|Microsoft.VCRedist.2015+.x64|Runtime|14.1|vc", "winget|" + endstateWingetIDs[0] + "|Endstate|2.1|endstate"},
			apps:  []string{"microsoft-vcredist-2015+-x64 winget:Microsoft.VCRedist.2015+.x64 vc 14.1", "substratesystems-endstate winget:SubstrateSystems.Endstate endstate 2.1"},
		},
		"a manager does not answer, and the uninstall list has a new app": {
			first: []string{"chocolatey|tool|tool|1.0|tool_is1"},
			later: []string{"chocolatey!", "uninstall_list|paint|Paint|4.0"},
			apps:  []string{"tool chocolatey:tool tool_is1 1.0"},
			scan:  []string{"chocolatey chocolatey not_checked/source_failed", "chocolatey tool not_checked/source_failed", "uninstall_list paint not_checked/source_failed"},
		},
		"a manager does not answer, and another one has the app": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"},
			later: []string{"winget!", "chocolatey|tool|Tool|2.0|tool"},
			apps:  []string{"ex-tool winget:Ex.Tool tool 1.0"},
			scan:  []string{"chocolatey tool not_checked/source_failed", "uninstall_list Base_is1 not_checked/source_failed", "winget Base.Winget not_checked/source_failed"},
		},
		"another manager does not answer, and only the uninstall list has the app": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"},
			later: []string{"chocolatey!", "uninstall_list|tool|Tool|2.0"},
			apps:  []string{"ex-tool winget:Ex.Tool tool 1.0"},
			scan:  []string{"chocolatey chocolatey not_checked/source_failed", "uninstall_list tool not_checked/source_failed"},
		},
		"a manager does not answer, and the person names the app": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"}, only: "tool",
			later: []string{"winget!", "chocolatey|tool|Tool|2.0|tool"},
			apps:  []string{"ex-tool chocolatey:tool tool 2.0"},
			scan:  []string{"uninstall_list Base_is1 not_checked/source_failed", "winget Base.Winget not_checked/source_failed"},
		},
		"the person names both apps that an entry could be": {
			first: []string{"uninstall_list|tool@Example|Tool|1.0"}, only: "toola,toolb",
			later: []string{"uninstall_list|toola@Other|Tool|2.0", "uninstall_list|toolb@Third|Tool|3.0"},
			apps:  []string{"tool -: toola 2.0", "toolb -: toolb 3.0"},
		},
		"the person names the second entry that an app could be": {
			first: []string{"uninstall_list|toola@Example|Tool|1.0", "uninstall_list|toolb@Third|Tool|1.0"}, only: "toolb",
			later: []string{"uninstall_list|toolc@Other|Tool|2.0"},
			apps:  []string{"toola -: toola 1.0", "toolb -: toolc 2.0"},
			scan:  []string{"uninstall_list toola gone"},
		},
		"a held app that only the uninstall list still knows": {
			first: []string{"winget|Ex.Tool|Tool|1.0|tool"}, flags: CaptureFlags{Pin: true},
			later:    []string{"uninstall_list|tool|Tool|2.0"},
			apps:     []string{"ex-tool winget:Ex.Tool tool 1.0 =1.0"},
			warnings: []string{"pinned_version_kept uninstall_list tool"},
			scan:     []string{"uninstall_list tool not_checked/other_source"},
		},
		"two managers know one entry, and a new save left out the package of Winget": {
			first: []string{"winget|Ex.Notes|Notes|1.0|notes", "chocolatey|notes|notes|1.0|notes=Notes"}, flags: CaptureFlags{Exclude: "ex-notes"},
			later: []string{"winget|Ex.Notes|Notes|1.0|notes", "chocolatey|notes|notes|1.0|notes=Notes"},
			apps:  []string{"notes chocolatey:notes notes 1.0"}, out: []string{"winget Ex.Notes"},
			scan: []string{"winget Ex.Notes left_out"},
		},
		"two managers know one entry, and a new save has only the one of Chocolatey": {
			first: []string{"winget|Ex.Notes|Notes|1.0|notes", "chocolatey|notes|notes|1.0|notes=Notes"}, flags: CaptureFlags{Only: "notes"},
			later: []string{"winget|Ex.Notes|Notes|2.0|notes", "chocolatey|notes|notes|2.0|notes=Notes"},
			apps:  []string{"notes chocolatey:notes notes 2.0"}, out: []string{"chocolatey chocolatey", "msstore 9NBLGGH49999", "uninstall_list Base_is1 Example", "winget Base.Winget", "winget Ex.Notes"},
			scan: []string{"chocolatey chocolatey left_out", "msstore 9NBLGGH49999 left_out", "uninstall_list Base_is1 left_out", "winget Base.Winget left_out", "winget Ex.Notes left_out"},
		},
		"two managers know one entry, and the saved package is gone": {
			first: []string{"winget|Ex.Notes|Notes|1.0|notes", "chocolatey|notes|notes|1.0|notes=Notes"}, flags: CaptureFlags{Exclude: "notes"},
			later: []string{"chocolatey|notes|notes|1.0|notes=Notes"},
			apps:  []string{"ex-notes winget:Ex.Notes notes 1.0"}, out: []string{"chocolatey notes"},
			scan: []string{"chocolatey notes left_out", "winget Ex.Notes not_checked/other_source"},
		},
		"the person leaves out a package that the save has only as its entries": {
			first: []string{"uninstall_list|k1|Notes|1.0", "uninstall_list|k2|Notes Help|1.0"},
			later: []string{"winget|Ex.Notes|Notes|1.0|k1=Notes,k2=Notes Help"}, exclude: "ex-notes",
			out:  []string{"winget Ex.Notes"},
			scan: []string{"winget Ex.Notes left_out"},
		},
		"the person leaves out one entry of a package that the save has only as its entries": {
			first: []string{"uninstall_list|k1|Notes|1.0", "uninstall_list|k2|Notes Help|1.0"},
			later: []string{"winget|Ex.Notes|Notes|1.0|k1=Notes,k2=Notes Help"}, exclude: "k2",
			out:  []string{"winget Ex.Notes"},
			scan: []string{"winget Ex.Notes left_out"},
		},
		"the save has only the entries of a package": {
			first: []string{"uninstall_list|k1|Notes|1.0", "uninstall_list|k2|Notes Help|1.0"},
			later: []string{"winget|Ex.Notes|Notes|1.0|k1=Notes,k2=Notes Help"},
			apps:  []string{"k1 winget:Ex.Notes k1 1.0"},
		},
		"a runtime that is gone": {
			first: []string{"winget|Microsoft.VCRedist.2015+.x64|Runtime|14.0|vc", "winget|Ex.Notes|Notes|1.0|notes"}, flags: CaptureFlags{IncludeRuntimes: true},
			later: []string{"winget|Ex.Notes|Notes|1.0|notes"},
			apps:  []string{"ex-notes winget:Ex.Notes notes 1.0", "microsoft-vcredist-2015+-x64 winget:Microsoft.VCRedist.2015+.x64 vc 14.0"},
		},
		"two apps with the same name and one of them saved": {
			first: []string{"uninstall_list|notes@Example|Notes|1.0"},
			later: []string{"uninstall_list|notes@Example|Notes|1.0", "uninstall_list|notes9@Other|Notes|4.0"},
			apps:  []string{"notes -: notes 1.0", "notes9 -: notes9 4.0"},
		},
	}
	emptyCatalog(func() {
		for name, test := range cases {
			t.Run(name, func(t *testing.T) {
				windowsHas(test.first...)
				path, _, err := capturing(t, test.flags)
				if err != nil {
					t.Fatalf("%+v", err)
				}
				windowsHas(test.later...)
				path, answer, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Only: test.only, Exclude: test.exclude, Pin: test.pin, IncludeRuntimes: test.flags.IncludeRuntimes})
				if err != nil {
					t.Fatalf("%+v", err)
				}
				if got := savedLines(t, path); !slices.Equal(got, test.apps) {
					t.Errorf("apps = %q, want %q", got, test.apps)
				}
				wantLeftOut(t, path, test.out...)
				if got := warningCodes(answer.Warnings); !slices.Equal(got, test.warnings) {
					t.Errorf("warnings = %q, want %q", got, test.warnings)
				}
				for _, w := range answer.Warnings {
					if raw, _ := json.Marshal(w); strings.HasPrefix(w.Code, "uncertain_") {
						t.Log(string(raw))
					}
				}
				windowsHas(slices.DeleteFunc(slices.Clone(test.later), func(line string) bool {
					return line == "winget?" || line == "uninstall_list!" || strings.HasPrefix(line, "blind")
				})...)
				var rows []string
				for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
					if row.Change != "same" {
						rows = append(rows, scanText(row))
					}
				}
				slices.Sort(rows)
				if !slices.Equal(rows, test.scan) {
					t.Errorf("scan = %q, want %q", rows, test.scan)
				}
			})
		}
	})
}

// A new save has no earlier settings that nobody looked at without saying so. What an app of the save has
// stays when the app is not on this computer, because nobody can read it again there.
func TestAnUpdateSaysWhichEarlierSettingsItDoesNotSaveNow(t *testing.T) {
	runtimeApp := aProgram{id: "runtime", name: "Example Runtime", named: map[string][]string{"windows winget": {"Ex.Runtime"}, "linux nix": {"example-runtime"}}}
	other := aProgram{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}, "linux nix": {"other"}}}
	module := func() string {
		return filepath.Join(os.Getenv("ENDSTATE_ROOT"), "modules", "apps", "runtime", "module.jsonc")
	}
	rules := map[string]func(t *testing.T){
		"known": func(*testing.T) {},
		"held back": func(t *testing.T) {
			data, err := os.ReadFile(module())
			if err != nil {
				t.Fatal(err)
			}
			text := strings.ReplaceAll(string(data), `"capture":{`, `"capture":{"excludeGlobs":["**/settings.json"],`)
			if err := os.WriteFile(module(), []byte(text), 0o600); err != nil || text == string(data) {
				t.Fatalf("the module captures nothing: %v", err)
			}
		},
		"refused": func(t *testing.T) {
			if err := os.WriteFile(module(), []byte(`{"id":"apps.runtime"`), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"unknown": func(t *testing.T) {
			if err := os.RemoveAll(filepath.Dir(module())); err != nil {
				t.Fatal(err)
			}
		},
	}
	both := []string{"other", "runtime"}
	cases := []struct {
		rules      string
		only, here bool // --only names the other app, and the app is on this computer
		files      []string
		warning    string
	}{
		{"known", false, true, both, ""}, {"known", false, false, both, ""}, {"known", true, true, both, ""}, {"known", true, false, both, ""},
		{"held back", false, true, []string{"other"}, "earlier_settings_left_out"}, {"held back", false, false, []string{"other"}, "earlier_settings_left_out"},
		{"held back", true, true, both, "earlier_settings_kept"}, {"held back", true, false, both, "earlier_settings_kept"},
		{"refused", false, true, both, "earlier_settings_unchecked"}, {"refused", false, false, both, "earlier_settings_unchecked"},
		{"refused", true, true, both, "earlier_settings_unchecked"}, {"refused", true, false, both, "earlier_settings_unchecked"},
		{"unknown", false, true, both, "earlier_settings_unchecked"}, {"unknown", false, false, both, "earlier_settings_unchecked"},
		{"unknown", true, true, both, "earlier_settings_unchecked"}, {"unknown", true, false, both, "earlier_settings_unchecked"},
	}
	for _, goos := range []string{"windows", "linux"} {
		copies := map[string][]aCopy{"windows": {{"winget", "Ex.Runtime", "Example Runtime"}, {"winget", "Ex.Other", "Other"}},
			"linux": {{"nix", "example-runtime", "Example Runtime"}, {"nix", "other", "Other"}}}[goos]
		for _, test := range cases {
			t.Run(fmt.Sprintf("%s, %s, only %v, here %v", goos, test.rules, test.only, test.here), func(t *testing.T) {
				put, capture := computerWith(t, goos, []aProgram{runtimeApp, other})
				put(copies)
				all, err := capture(CaptureFlags{})
				if err != nil || !slices.Equal(all.Files, both) {
					t.Fatalf("the first save: %+v, %+v", all, err)
				}
				rules[test.rules](t)
				if !test.here {
					put(copies[1:])
					if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".runtime")); err != nil {
						t.Fatal(err)
					}
				}
				flags := CaptureFlags{Update: true, Manifest: all.Path}
				if test.only {
					flags.Only = map[string]string{"windows": "ex-other", "linux": "other"}[goos]
				}
				for range 2 { // the second time it reads its own save
					now, err := capture(flags)
					if err != nil {
						t.Fatalf("%+v", err)
					}
					slices.Sort(now.Files)
					var got []string
					for _, w := range now.Warnings {
						if strings.HasPrefix(w.Code, "earlier_settings_") {
							got = append(got, w.Code+" "+w.ModuleID)
						}
					}
					want := []string{test.warning + " apps.runtime"}
					if test.warning == "" {
						want = nil
					}
					if !slices.Equal(now.Files, test.files) || !slices.Equal(got, want) || len(now.Apps) != len(all.Apps) {
						t.Errorf("files %q, warnings %q; want %q and %q; apps %q", now.Files, got, test.files, want, now.Apps)
					}
					if test.warning == "earlier_settings_left_out" {
						break // its own save has nothing of it
					}
					flags.Manifest = now.Path
				}
				if goos == "windows" && !test.only { // a person who leaves the app out does not find its settings in the save
					out, err := capture(CaptureFlags{Update: true, Manifest: all.Path, Exclude: "ex-runtime"})
					if err != nil || !slices.Equal(out.Files, []string{"other"}) || slices.ContainsFunc(out.Warnings, func(w CommandWarning) bool { return strings.HasPrefix(w.Code, "earlier_settings_") }) {
						t.Errorf("without the app: %+v, %+v", out, err)
					}
				}
			})
		}
	}
}

// The settings of an app stay with it, or stay out with it, also when it has another key or another
// package manager now.
func TestAnUpdateKeepsSettingsWithTheirApp(t *testing.T) {
	byName := aProgram{id: "runtime", name: "Example Runtime", listed: []string{"^Example Runtime"}}
	byPackage := aProgram{id: "runtime", name: "Example Runtime",
		named: map[string][]string{"windows winget": {"Ex.Runtime"}, "linux nix": {"example-runtime"}, "linux dnf": {"example-runtime-dnf"}}}
	other := aProgram{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}, "linux nix": {"other"}}}
	cases := map[string]struct {
		goos         string
		program      aProgram
		first, later aCopy
		id           string // of the app in the save
		unsure, out  bool   // the update warns about the saved app, and about the left-out one
		more         string // a preference that only the package brings
	}{
		"another key":     {"windows", byName, aCopy{"listed", "{381}", "Example Runtime 8 Update 381"}, aCopy{"listed", "{391}", "Example Runtime 8 Update 391"}, "{381}", false, true, ""},
		"no package":      {"windows", byPackage, aCopy{"winget", "Ex.Runtime", "Example Runtime"}, aCopy{"listed", "{391}", "Example Runtime"}, "ex-runtime", true, true, ""},
		"a package now":   {"windows", byPackage, aCopy{"listed", "{381}", "Example Runtime"}, aCopy{"winget", "Ex.Runtime", "Example Runtime"}, "{381}", true, true, "{381}: apps.runtime/tabs"},
		"another manager": {"linux", byPackage, aCopy{"dnf", "example-runtime-dnf", "Example Runtime"}, aCopy{"nix", "example-runtime", "Example Runtime"}, "example-runtime", false, false, ""},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			put, capture := computerWith(t, test.goos, []aProgram{test.program, other})
			putOne := func(app, always aCopy) {
				put([]aCopy{app, always})
				ask := discoverLinuxFn
				discoverLinuxFn = func(ctx context.Context, request discovery.Request, nix realizer.Realizer) (discovery.Result, error) {
					found, err := ask(ctx, request, nix)
					for _, id := range []string{(discovery.RealizerInventoryAdapter{}).ID(), (discovery.RPMAdapter{}).ID()} {
						found.Sources = append(found.Sources, discovery.SourceStatus{ID: id, State: discovery.SourceSucceeded})
					}
					if app.from == "dnf" { // the catalogue knows the package
						found.NativeInventory = nil
						found.Resolved = append(found.Resolved, discovery.ResolvedIntent{ID: test.id, DisplayName: app.name, Installable: test.id, Equivalents: map[string][]string{"dnf": {app.ref}},
							Evidence: []discovery.Evidence{{Source: "rpm", Kind: discovery.EvidencePackage, Ref: app.ref, Version: "1.0"}}})
					}
					return found, err
				}
			}
			always := map[string]aCopy{"windows": {"winget", "Ex.Other", "Other"}, "linux": {"nix", "other", "Other"}}[test.goos]
			putOne(test.first, always)
			all, err := capture(CaptureFlags{})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			id := test.id
			if !slices.Contains(all.Apps, id) || !slices.Contains(all.Files, "runtime") {
				t.Fatalf("this save does not hold the app and its settings: %+v", all)
			}
			without, err := capture(CaptureFlags{Exclude: id})
			if err != nil {
				t.Fatalf("%+v", err)
			}

			putOne(test.later, always)
			kept, err := capture(CaptureFlags{Update: true, Manifest: all.Path})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			want := slices.Clone(all.Preferences)
			if test.more != "" {
				want = append(want, test.more)
			}
			slices.Sort(want)
			slices.Sort(kept.Preferences)
			if !slices.Equal(kept.Apps, all.Apps) || !slices.Equal(kept.Files, all.Files) || !slices.Equal(kept.Preferences, want) || kept.Additive != test.unsure {
				t.Errorf("the update of everything:\n got %+v\nwant %+v", kept, all)
			}
			out, err := capture(CaptureFlags{Update: true, Manifest: without.Path})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if !slices.Equal(out.Apps, without.Apps) || !slices.Equal(out.Files, []string{"other"}) || len(out.Preferences) != 1 {
				t.Errorf("the update without the app: %+v", out)
			}
			if got := warningCodes(kept.Warnings); (len(got) == 1 && strings.HasPrefix(got[0], "uncertain_match ")) != test.unsure || !test.unsure && len(got) > 0 {
				t.Errorf("warnings of the update of everything: %q", got)
			}
			if got := warningCodes(out.Warnings); (len(got) == 1 && strings.HasPrefix(got[0], "uncertain_match_left_out ")) != test.out || !test.out && len(got) > 0 {
				t.Errorf("warnings of the update without the app: %q", got)
			}
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				t.Fatal(homeErr)
			}
			putHome(t, home, map[string]string{".runtime/settings.json": ` {"file":"of runtime"}`}) // nobody asks for the file of now
			for _, was := range []savedSetup{all, without} {                                        // --only changes the named app and nothing else
				one, err := capture(CaptureFlags{Update: true, Manifest: was.Path, Only: map[string]string{"windows": "ex-other", "linux": "other"}[test.goos]})
				if err != nil {
					t.Fatalf("%+v", err)
				}
				if !slices.Equal(one.Apps, was.Apps) || !slices.Equal(one.Preferences, was.Preferences) || !slices.Equal(one.Files, was.Files) || !slices.Equal(one.Texts, was.Texts) {
					t.Errorf("the update of one other app:\n got %+v\nwant %+v", one, was)
				}
			}
			if err := os.Remove(filepath.Join(home, ".other", "settings.json")); err != nil {
				t.Fatal(err)
			}
			// It has no settings here, so the earlier ones stay, and a warning says so.
			now, err := capture(CaptureFlags{Update: true, Manifest: all.Path, Only: "ex-other,apps.other"})
			if test.goos == "windows" && (err != nil || !slices.Equal(now.Files, []string{"other", "runtime"}) ||
				!slices.ContainsFunc(now.Warnings, func(w CommandWarning) bool {
					return w.Code == "earlier_settings_not_found" && w.ModuleID == "apps.other"
				})) {
				t.Errorf("the update of an app without its settings: %+v, %+v", now, err)
			}
			putHome(t, home, map[string]string{".other/settings.json": `{"file":"of other"}`})
			if test.goos == "windows" { // a person who names a module gets its settings, also when its app stays out
				named, err := capture(CaptureFlags{Update: true, Manifest: without.Path, Only: "ex-other,apps.runtime"})
				if err != nil {
					t.Fatalf("%+v", err)
				}
				if !slices.Equal(named.Apps, []string{"ex-other"}) || !slices.Equal(named.Files, []string{"other", "runtime"}) {
					t.Errorf("the update that names the module: %+v", named)
				}
			}
			if test.later.from == "winget" { // a person who names the app gets its settings too
				back, err := capture(CaptureFlags{Update: true, Manifest: without.Path, Only: "ex-runtime"})
				if err != nil {
					t.Fatalf("%+v", err)
				}
				if !slices.Equal(back.Apps, []string{"ex-other", "ex-runtime"}) || !slices.Equal(back.Files, []string{"other", "runtime"}) {
					t.Errorf("the update that brings the app back: %+v", back)
				}
				if test.id != "ex-runtime" { // only the person says that the package is the saved app, and leaves the package out
					stays, err := capture(CaptureFlags{Update: true, Manifest: all.Path, Only: "ex-runtime", Exclude: "winget:Ex.Runtime"})
					if err != nil {
						t.Fatalf("%+v", err)
					}
					if !slices.Equal(stays.Apps, all.Apps) || !slices.Equal(stays.Files, all.Files) || !slices.Equal(stays.Preferences, all.Preferences) {
						t.Errorf("the update that takes the package in and leaves it out:\n got %+v\nwant %+v", stays, all)
					}
				}
			}
			gone, err := capture(CaptureFlags{Update: true, Manifest: all.Path, Exclude: id})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if slices.Contains(gone.Apps, id) || !slices.Equal(gone.Files, []string{"other"}) || len(gone.Preferences) != 1 {
				t.Errorf("the update that leaves it out: %+v", gone)
			}
			for _, path := range []string{kept.Path, out.Path, gone.Path} {
				for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
					if row.Change == "gone" || row.Change == "new" || row.Change == "moved" {
						t.Errorf("the scan says %s", scanText(row))
					}
				}
			}
		})
	}
}

// An app that could be one of the left-out ones stays out with its settings, also when only its package
// says which settings are its own.
func TestAnUpdateLeavesOutTheSettingsOfACandidate(t *testing.T) {
	put, capture := computerWith(t, "windows", []aProgram{
		{id: "runtime", name: "Unrelated", named: map[string][]string{"windows winget": {"Ex.Runtime"}}},
		{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}}}})
	other := aCopy{"winget", "Ex.Other", "Other"}
	put([]aCopy{{"listed", "{381}", "Example Runtime"}, other})
	without, err := capture(CaptureFlags{Exclude: "{381}"})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	put([]aCopy{{"winget", "Ex.Runtime", "Example Runtime"}, other})
	out, err := capture(CaptureFlags{Update: true, Manifest: without.Path})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got := warningCodes(out.Warnings); !slices.Equal(got, []string{"uncertain_match_left_out winget Ex.Runtime"}) || !slices.Equal(out.Apps, []string{"ex-other"}) ||
		!slices.Equal(out.Files, []string{"other"}) || !slices.Equal(out.Preferences, []string{"ex-other: apps.other/tabs"}) {
		t.Errorf("warnings %q, %+v", got, out)
	}
}

// --only with the ID of the save picks no app that nothing proves to be the only one.
func TestAnUpdateAsksWhichOfTwoAppsAnIDMeans(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		windowsHas("uninstall_list|tool@Example|Tool|1.0")
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		windowsHas("uninstall_list|toola@Other|Tool|2.0", "uninstall_list|toolb@Third|Tool|3.0")
		_, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path, Only: "tool"})
		if err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, "tool") {
			t.Errorf("error = %+v", err)
		}
	})
}

// A person can leave out an app again that an earlier save left out and that is no longer here.
func TestAnUpdateLeavesOutWhatIsOutAlready(t *testing.T) {
	again := func(path string, ids map[string]bool) {
		for id, known := range ids {
			_, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: id})
			if known != (err == nil) {
				t.Errorf("--exclude %s: %+v", id, err)
			}
		}
	}
	t.Run("windows", func(t *testing.T) {
		recordWindows(t, nil)
		emptyCatalog(func() {
			windowsHas("winget|Ex.Notes|Notes|1.0|notes", "winget|Ex.Tool|Tool|1.0|tool")
			path, _, err := capturing(t, CaptureFlags{Exclude: "ex-tool"})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			windowsHas("winget|Ex.Notes|Notes|1.0|notes")
			again(path, map[string]bool{"ex-tool": true, "winget:Ex.Tool": true, "ex-zed": false})
		})
	})
	t.Run("an older save, and its manager does not answer", func(t *testing.T) {
		recordWindows(t, nil)
		windowsHas("winget!")
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		if err := os.WriteFile(path, []byte(`{"version":1,"name":"saved","apps":[{"id":"ex-tool","refs":{"windows":"Ex.Tool"}},{"id":"ex-notes","refs":{"windows":"Ex.Notes"}}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		emptyCatalog(func() {
			path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: "ex-tool"})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			wantLeftOut(t, path, "winget Ex.Tool")
		})
	})
	t.Run("linux", func(t *testing.T) {
		here := map[string][]discovery.Evidence{
			"jq":    {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.6"}},
			"hello": {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "hello", Version: "2.12"}},
		}
		seenLinux(t, []string{"dnf"}, here)
		path, _, err := capturing(t, CaptureFlags{Exclude: "jq"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		delete(here, "jq")
		seenLinux(t, []string{"dnf"}, here)
		again(path, map[string]bool{"jq": true, "zed": false})

		// The name of a Flatpak is not the ID that the save gave the app.
		path = filepath.Join(t.TempDir(), "saved.jsonc")
		if err := os.WriteFile(path, []byte(`{"version":1,"name":"saved","captureOs":"linux","apps":[{"id":"hello","refs":{"linux":"`+seenPin+`hello"}}],"leftOut":[{"source":"flatpak","ref":"org.example.Notes","name":"notes"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		again(path, map[string]bool{"notes": true, "zed": false})
	})
}

// A double is one app, also for a person who names its second entry and decides which app it is.
func TestAnUpdateDecidesForBothEntriesOfADouble(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("uninstall_list|toola@Other|Tool|2.0")
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	app := func(id string) string {
		return `{"id":"` + id + `","refs":{"windows":"Ex.Tool"},"displayName":"Tool","seenVersion":"1.0","seenSource":"winget"}`
	}
	text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + computerID() + `","readSources":["uninstall_list","winget"],"apps":[` + app("tool") + "," + app("tool-2") + `]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyCatalog(func() {
		path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Only: "tool-2"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := savedLines(t, path), []string{"tool winget:Ex.Tool toola 2.0"}; !slices.Equal(got, want) {
			t.Errorf("apps = %q, want %q", got, want)
		}
	})
}

// A module that finds a program says nothing that the save of its app could take over.
func TestAnUpdateLeavesAnAppThatOnlyAModuleFinds(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("winget|Ex.Notes|Notes|1.0|notes")
	programs := t.TempDir()
	if err := os.WriteFile(filepath.Join(programs, "Studio.exe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	entry := `{"id":"studio","displayName":"Example Studio","refs":{},"fingerprint":{"key":"{19}","publisher":"Example"},"seenVersion":"19.0","seenSource":"uninstall_list"}`
	text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + computerID() + `","readSources":["uninstall_list","winget"],"apps":[` + entry + `]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	withMockCatalog(studioCatalog(programs), nil, func() {
		path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := savedLines(t, path), []string{"ex-notes winget:Ex.Notes notes 1.0", "studio -: {19} 19.0"}; !slices.Equal(got, want) {
			t.Errorf("apps = %q, want %q", got, want)
		}
	})
}

// An edited save can have one package twice with two versions. Nobody knows which one the person wants, so
// both stay.
func TestAnUpdateKeepsBothHeldVersions(t *testing.T) {
	recordWindows(t, nil)
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	app := func(id, version string) string {
		return `{"id":"` + id + `","refs":{"windows":"Ex.Notes"},"version":"` + version + `","seenVersion":"1.0","seenSource":"winget"}`
	}
	text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + computerID() + `","readSources":["winget"],"apps":[` + app("notes", "1.0") + "," + app("notes-old", "0.9") + `]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, computer := range []string{"winget|Ex.Notes|Notes|1.0|", "winget|Ex.Tool|Tool|1.0|"} {
		windowsHas(computer)
		emptyCatalog(func() {
			updated, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			got := slices.DeleteFunc(savedLines(t, updated), func(line string) bool { return strings.HasPrefix(line, "ex-tool ") })
			if want := []string{"notes winget:Ex.Notes - 1.0 =1.0", "notes-old winget:Ex.Notes - 1.0 =0.9"}; !slices.Equal(got, want) {
				t.Errorf("%s: apps = %q, want %q", computer, got, want)
			}
		})
	}
}

// The first entry of a double stays, and gets what this computer says, also when only the second one says
// where the app came from.
func TestAnUpdateBringsTheFirstOfADoubleUpToDate(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("winget|Ex.Notes|Notes|2.0|")
	for _, test := range []struct{ only, held, want string }{
		{"", "", "notes winget:Ex.Notes - 2.0"},
		{"", "1.0", "notes winget:Ex.Notes - 2.0 =1.0"},
		{"ex-notes", "1.0", "notes winget:Ex.Notes - 2.0 =1.0"},
	} {
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		app := func(id, source string) string {
			return `{"id":"` + id + `","refs":{"windows":"Ex.Notes"},"version":"` + test.held + `","seenVersion":"1.0","seenSource":"` + source + `"}`
		}
		text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + computerID() + `","readSources":["winget"],"apps":[` + app("notes", "uninstall_list") + "," + app("notes-winget", "winget") + `]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		emptyCatalog(func() {
			path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Only: test.only})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if got := savedLines(t, path); !slices.Equal(got, []string{test.want}) {
				t.Errorf("%+v: apps = %q", test, got)
			}
		})
	}
}

// Two entries of a save can have only their uninstall entry in common: one names its package, and the
// other does not.
func TestAnUpdateHealsAnAppWithTwoEntriesOfOneProgram(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("uninstall_list|notes@Example|Notes|2.0")
	listed := `{"id":"notes","refs":{},"displayName":"Notes","fingerprint":{"key":"notes","publisher":"Example"},"seenVersion":"1.0","seenSource":"uninstall_list"`
	package1 := `{"id":"ex-notes","refs":{"windows":"Ex.Notes"},"displayName":"Notes","fingerprint":{"key":"notes","publisher":"Example"},"seenVersion":"1.0","seenSource":"uninstall_list"}`
	for name, test := range map[string]struct {
		apps string
		want []string
	}{
		"the same program":      {package1 + "," + listed + "}", []string{"ex-notes winget:Ex.Notes notes 2.0"}},
		"the entry comes first": {listed + "}," + package1, []string{"ex-notes winget:Ex.Notes notes 2.0"}},
		"another system has the second one": {package1 + "," + strings.Replace(listed, `"refs":{}`, `"refs":{"linux":"notes"}`, 1) + "}",
			[]string{"ex-notes winget:Ex.Notes notes 2.0", "notes -: notes 1.0"}},
	} {
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + computerID() + `","readSources":["uninstall_list","winget"],"apps":[` + test.apps + `]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		emptyCatalog(func() {
			path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if got := savedLines(t, path); !slices.Equal(got, test.want) {
				t.Errorf("%s: apps = %q, want %q", name, got, test.want)
			}
		})
	}
}

// What another computer had proves nothing here. The update then makes the save the one of this computer.
func TestAnUpdateOfAnotherComputersSave(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("winget|Ex.Notes|Notes|2.0|notes")
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	app := func(id, ref string) string {
		return `{"id":"` + id + `","refs":{"windows":"` + ref + `"},"equivalents":{"apt":["` + id + `"]},"seenVersion":"1.0","seenSource":"winget"}`
	}
	text := `{"version":1,"name":"saved","captureOs":"windows","computerId":"` + otherComputer + `","readSources":["winget"],"apps":[` + app("ex-notes", "Ex.Notes") + "," + app("ex-tool", "Ex.Tool") + `]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyCatalog(func() {
		path, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := savedLines(t, path), []string{"ex-notes winget:Ex.Notes notes 2.0", "ex-tool winget:Ex.Tool - -"}; !slices.Equal(got, want) {
			t.Errorf("apps = %q, want %q", got, want)
		}
		for _, app := range modelEntries(t, path) {
			if (app.ID == "ex-notes" || app.ID == "ex-tool") && !slices.Equal(app.Equivalents["apt"], []string{app.ID}) {
				t.Errorf("the package of another system is lost: %s", app.raw)
			}
		}
		if _, _, id := savedRecord(t, path); id != computerID() {
			t.Errorf("the save is the one of %q", id)
		}
	})
}

// Each Nix package set has other references. The save has one entry for a package, also when an older
// engine wrote one for each update.
func TestAnUpdateHasANixPackageOnce(t *testing.T) {
	saved := func(t *testing.T) string {
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		entry := func(id, commit string) string {
			return `{"id":"` + id + `","refs":{"linux":"github:NixOS/nixpkgs/` + commit + `#jq"},"seenVersion":"1.6","seenSource":"nix"}`
		}
		text := `{"version":1,"name":"saved","captureOs":"linux","computerId":"` + computerID() + `","readSources":["dnf","flatpak","nix","nix_user","other"],"apps":[` +
			strings.Join([]string{entry("jq", strings.Repeat("a", 40)), entry("jq-nix", strings.Repeat("b", 40)), entry("jq-nix-2", strings.Repeat("c", 40))}, ",") + `]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	fd := []discovery.Evidence{{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "fd", Version: "9.0"}}
	t.Run("this computer no longer has it", func(t *testing.T) {
		seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{"fd": fd})
		path, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: saved(t)})
		if got := savedLines(t, path); !slices.Contains(got, "jq nix:github:NixOS/nixpkgs/"+strings.Repeat("a", 40)+"#jq - 1.6") || strings.Contains(strings.Join(got, " "), "jq-nix") {
			t.Errorf("apps = %q", got)
		}
	})
	t.Run("a profile has it twice", func(t *testing.T) {
		seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
			"jq":   {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.7"}},
			"jq-1": {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: "github:NixOS/nixpkgs/" + strings.Repeat("b", 40) + "#jq", Version: "1.6"}},
		})
		ask := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, nix realizer.Realizer) (discovery.Result, error) {
			found, err := ask(ctx, request, nix)
			for i := range found.Resolved {
				found.Resolved[i].Installable = found.Resolved[i].Evidence[0].Ref
			}
			return found, err
		}
		first, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		updated, _, err := capturing(t, CaptureFlags{Update: true, Manifest: first})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got := strings.Join(savedLines(t, updated), " "); !strings.Contains(got, "jq nix:"+seenPin+"jq - 1.7") || strings.Contains(got, "jq-1 ") {
			t.Errorf("apps = %s", got)
		}
		for _, path := range []string{first, updated} {
			for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
				if row.Change != "same" {
					t.Errorf("the scan says %s", scanText(row))
				}
			}
		}
		// The save has only the older one, which the profile names second.
		older := "github:NixOS/nixpkgs/" + strings.Repeat("b", 40) + "#jq"
		path := filepath.Join(t.TempDir(), "older.jsonc")
		if err := os.WriteFile(path, []byte(`{"version":1,"name":"older","captureOs":"linux","computerId":"`+computerID()+`","readSources":["dnf","nix","nix_user"],"apps":[{"id":"jq","refs":{"linux":"`+older+`"},"seenVersion":"1.6","seenSource":"nix_user"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		updated, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got := savedLines(t, updated); !slices.Contains(got, "jq nix:"+older+" - 1.6") {
			t.Errorf("an update of the older one gives %q", got)
		}
	})
	t.Run("one entry has a package of another system too", func(t *testing.T) {
		seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{"fd": fd})
		for _, at := range []int{1, 2, 3} { // jq, jq-nix or jq-nix-2 has it
			path := saved(t)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			parts := strings.SplitAfterN(string(data), `"refs":{`, 4)
			parts[at] = `"windows":"Ex.Jq",` + parts[at]
			if err := os.WriteFile(path, []byte(strings.Join(parts, "")), 0o600); err != nil {
				t.Fatal(err)
			}
			updated, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: path})
			var ids []string
			for _, entry := range modelEntries(t, updated) {
				if strings.HasPrefix(entry.ID, "jq") {
					ids = append(ids, entry.ID)
				}
			}
			if want := [][]string{{"jq"}, {"jq", "jq-nix"}, {"jq", "jq-nix-2"}}[at-1]; !slices.Equal(ids, want) {
				t.Errorf("entry %d: apps = %q, want %q", at, ids, want)
			}
		}
	})
	t.Run("what the entry says of Windows stays", func(t *testing.T) {
		seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
			"jq": {{Source: "endstate-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.7"}}})
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		text := `{"version":1,"name":"saved","captureOs":"linux","computerId":"` + computerID() + `","apps":[{"id":"jq","refs":{"linux":"` + seenPin + `jq","windows":"Ex.Jq"},"version":"1.6","fingerprint":{"key":"jq_is1","publisher":"Example"}}]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		updated, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: path})
		for _, app := range modelEntries(t, updated) {
			if app.ID == "jq" && (app.Refs["windows"] != "Ex.Jq" || app.Version != "1.6" || app.SeenVersion != "1.7" || app.Fingerprint == nil || app.Fingerprint.Key != "jq_is1") {
				t.Errorf("jq = %s", app.raw)
			}
		}
	})
	t.Run("only another one, and a version of a hand", func(t *testing.T) {
		seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{"fd": fd})
		path := filepath.Join(t.TempDir(), "saved.jsonc")
		text := `{"version":1,"name":"saved","captureOs":"linux","computerId":"` + computerID() + `","apps":[{"id":"jq","refs":{"linux":"` + seenPin + `jq"},"version":"1.6"}]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		updated, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: path, Only: "fd"})
		if got := savedLines(t, updated); !slices.Contains(got, "jq nix:"+seenPin+"jq - - =1.6") {
			t.Errorf("apps = %q", got)
		}
	})
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"jq": {{Source: "endstate-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.7"}},
		"fd": fd,
	})
	for name, test := range map[string]struct {
		flags CaptureFlags
		want  []string
	}{
		"plain":              {CaptureFlags{}, []string{"jq"}},
		"only it":            {CaptureFlags{Only: "jq"}, []string{"jq"}},
		"only another one":   {CaptureFlags{Only: "fd"}, []string{"fd", "jq", "jq-nix", "jq-nix-2"}},
		"without it":         {CaptureFlags{Exclude: "jq"}, nil},
		"without the second": {CaptureFlags{Exclude: "jq-nix"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			test.flags.Update, test.flags.Manifest = true, saved(t)
			path, answer := linuxSeenCapture(t, test.flags)
			var ids []string
			for _, entry := range modelEntries(t, path) {
				if entry.ID != "Notes" && (entry.ID != "fd" || test.flags.Only == "fd") {
					ids = append(ids, entry.ID)
				}
				if entry.ID == "jq" && test.flags.Only != "fd" && (entry.SeenVersion != "1.7" || entry.Refs["linux"] != seenPin+"jq") {
					t.Errorf("jq is not of now: %s", entry.raw)
				}
			}
			slices.Sort(ids)
			if !slices.Equal(ids, test.want) {
				t.Errorf("apps = %q, want %q; warnings %+v", ids, test.want, answer.Warnings)
			}
		})
	}
}

// What this run reads anew leaves the earlier save, except when an app uses it too that nobody named: when
// this run then gets nothing of it, the earlier files stay.
func TestWhatAnUpdateOfSomeAppsReadsAnew(t *testing.T) {
	module := func(id string, refs ...string) *modules.Module {
		return &modules.Module{ID: id, Matches: modules.MatchCriteria{Winget: refs}}
	}
	own, shared, others := module("apps.own", "Ex.Named"), module("apps.shared", "Ex.Named", "Ex.Other"), module("apps.others", "Ex.Other")
	prepared := &captureConfigPreparation{
		Catalog:    map[string]*modules.Module{own.ID: own, shared.ID: shared},
		Everything: map[string]*modules.Module{own.ID: own, shared.ID: shared, others.ID: others},
	}
	k := &settingsToKeep{others: []manifest.App{{ID: "ex-other", Refs: map[string]string{"windows": "Ex.Other"}}}}
	keep := k.from(prepared, captureExclusion{modules: map[string]bool{"apps.excluded": true}})
	if !keep.Read[own.ID] || keep.Read[shared.ID] || keep.Read[others.ID] || !maps.Equal(keep.Excluded, map[string]bool{"apps.excluded": true}) {
		t.Errorf("read anew: %v, left out: %v", keep.Read, keep.Excluded)
	}
}

func TestAnUpdateKeepsEarlierFilesWhenAFolderHasNoMatch(t *testing.T) {
	app := aProgram{id: "example", name: "Example", named: map[string][]string{"windows winget": {"Example.App"}}}
	put, capture := computerWith(t, "windows", []aProgram{app})
	put([]aCopy{{"winget", "Example.App", "Example"}})
	writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/example/module.jsonc", `{
	  "id":"apps.example", "displayName":"Example", "sensitivity":"low", "matches":{"winget":["Example.App"]},
	  "capture":{"files":[{"source":"~/.example","dest":"apps/example/settings","includeGlobs":["*.json"]}]},
	  "restore":[{"type":"copy","source":"./payload/apps/example/settings","target":"~/.example","backup":true}]
	}`)
	first, captureErr := capture(CaptureFlags{})
	if captureErr != nil || !slices.Equal(first.Texts, []string{`{"file":"of example"}`}) {
		t.Fatalf("first capture = %+v, %v", first, captureErr)
	}
	source := filepath.Join(os.Getenv("HOME"), ".example", "settings.json")
	if err := os.Rename(source, filepath.Join(filepath.Dir(source), "draft.txt")); err != nil {
		t.Fatal(err)
	}

	next, captureErr := capture(CaptureFlags{Update: true, Manifest: first.Path})
	if captureErr != nil {
		t.Fatal(captureErr)
	}
	if !slices.Equal(next.Texts, first.Texts) || !next.says("earlier_settings_not_found", "apps.example") {
		t.Errorf("updated files %q, warnings %+v", next.Texts, next.Warnings)
	}
}
