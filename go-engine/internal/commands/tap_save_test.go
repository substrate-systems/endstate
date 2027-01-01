// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const toolsViewer = "cask:example/tools/viewer"

// tapMac is a Mac with these packages of Homebrew. The value of a cask is the name that Homebrew has for it. The
// value "unreadable" is a cask that Homebrew lists without its tap.
func tapMac(t *testing.T, packages map[string]string) {
	t.Helper()
	homebrew := &brewWithCasks{}
	casks := []map[string]any{}
	for ref, name := range packages {
		if isCaskRef(ref) && name != "unreadable" {
			casks = append(casks, map[string]any{"token": lastPart(caskToken(ref)), "name": []string{name}})
		}
		homebrew.apps = append(homebrew.apps, driver.InstalledPackage{Ref: ref, DisplayName: fullName(ref), Version: "3.0", TapUnknown: name == "unreadable"})
	}
	slices.SortFunc(homebrew.apps, func(a, b driver.InstalledPackage) int { return cmp.Compare(a.Ref, b.Ref) })
	answer, err := json.Marshal(map[string]any{"casks": casks})
	if err != nil {
		t.Fatal(err)
	}
	homebrew.answer = string(answer)
	macWithApps(t, homebrew, nil)
}

// tapSave is a save of this computer. Each row is its ID, its reference, its name and who wrote it.
func tapSave(t *testing.T, more string, rows ...[4]string) string {
	t.Helper()
	var apps []string
	for _, row := range rows {
		apps = append(apps, fmt.Sprintf(`{"id": %q, "driver": "brew", "refs": {"darwin": %q}, "displayName": %q, "seenVersion": "3.0", "seenSource": %q}`, row[0], row[1], row[2], row[3]))
	}
	return writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "computerId": "`+computerID()+`", "readSources": ["brew", "other"], `+more+` "apps": [`+strings.Join(apps, ",")+`]}`)
}

func refsAndNames(apps []manifest.App) string {
	var rows []string
	for _, app := range apps {
		rows = append(rows, app.ID+" "+app.Refs["darwin"]+" "+app.DisplayName)
	}
	slices.Sort(rows)
	return strings.Join(rows, ", ")
}

func rowsByName(t *testing.T, path string) string {
	t.Helper()
	var rows []string
	for _, app := range scan(t, ScanFlags{Manifest: path}).Apps {
		rows = append(rows, app.Name+" "+app.Change)
	}
	slices.Sort(rows)
	return strings.Join(rows, ", ")
}

// Homebrew can stop reading a cask, for example because its tap is gone. It is still the one that the save has.
func TestAnUpdateKeepsTheTapThatHomebrewCannotName(t *testing.T) {
	withCaskNames(t)
	tapped := [4]string{"mine", toolsViewer, "example/tools/viewer", "brew"}
	bare := [4]string{"viewer", "cask:viewer", "viewer", "brew"}
	with := func(row [4]string, at int, value string) [4]string { row[at] = value; return row }
	both := "mine " + toolsViewer + " Picture Viewer, viewer cask:viewer viewer"
	for name, test := range map[string]struct {
		installed map[string]string
		more      string
		rows      [][4]string
		scan      string
		after     string
	}{
		"the save has the tap": {installed: map[string]string{"cask:viewer": "unreadable"}, rows: [][4]string{tapped},
			scan: "viewer same", after: "mine " + toolsViewer + " viewer"},
		"the save has the token alone": {installed: map[string]string{"cask:viewer": "unreadable"}, rows: [][4]string{bare},
			scan: "viewer same", after: "viewer cask:viewer viewer"},
		"the cask is left out": {installed: map[string]string{"cask:viewer": "unreadable", "cask:player": "Player"},
			more: `"leftOut": [{"source": "brew", "ref": "` + toolsViewer + `", "name": "Picture Viewer", "by": "person"}],`,
			scan: "player new, viewer left_out", after: "player cask:player player"},
		"another token": {installed: map[string]string{"cask:player": "unreadable"}, rows: [][4]string{tapped},
			scan: "player new, viewer gone", after: "mine " + toolsViewer + " example/tools/viewer, player cask:player player"},
		"both rows, and Homebrew cannot say which": {installed: map[string]string{"cask:viewer": "unreadable"}, rows: [][4]string{tapped, bare},
			scan: "viewer (example/tools/viewer) gone, viewer same", after: "mine " + toolsViewer + " example/tools/viewer, viewer cask:viewer viewer"},
		"both rows after the repair": {installed: map[string]string{toolsViewer: "Picture Viewer"}, rows: [][4]string{tapped, bare},
			scan: "Picture Viewer same", after: "mine " + toolsViewer + " Picture Viewer"},
		"both rows the other way round": {installed: map[string]string{toolsViewer: "Picture Viewer"}, rows: [][4]string{bare, tapped},
			scan: "Picture Viewer same", after: "mine " + toolsViewer + " Picture Viewer"},
		"a person wrote the bare row": {installed: map[string]string{toolsViewer: "Picture Viewer"}, rows: [][4]string{tapped, with(bare, 3, "")},
			scan: "Picture Viewer same, viewer gone", after: both},
		"a person named the bare row": {installed: map[string]string{toolsViewer: "Picture Viewer"}, rows: [][4]string{tapped, with(bare, 2, "Mine")},
			scan: "Mine gone, Picture Viewer same", after: strings.Replace(both, "cask:viewer viewer", "cask:viewer Mine", 1)},
		"only Homebrew's own is here": {installed: map[string]string{"cask:viewer": "Viewer"}, rows: [][4]string{tapped, bare},
			scan: "viewer (example/tools/viewer) gone, viewer same", after: "mine " + toolsViewer + " example/tools/viewer, viewer cask:viewer viewer"},
	} {
		t.Run(name, func(t *testing.T) {
			tapMac(t, test.installed)
			path := tapSave(t, test.more, test.rows...)
			if got := rowsByName(t, path); got != test.scan {
				t.Errorf("scan says %q, want %q", got, test.scan)
			}
			for range 2 { // a second update changes nothing
				path = updateMac(t, path, CaptureFlags{}).OutputPath
				if got := refsAndNames(savedApps(t, path)); got != test.after {
					t.Errorf("after an update the save has %q, want %q", got, test.after)
				}
			}
		})
	}
}

// Nobody can tell what the bare row of a save of another computer is, so it stays.
func TestAnUpdateOnAnotherMacKeepsBothRows(t *testing.T) {
	withCaskNames(t)
	tapMac(t, map[string]string{toolsViewer: "Picture Viewer"})
	path := writeSave(t, `{"version": 1, "name": "x", "captureOS": "darwin", "computerId": "another", "readSources": ["brew", "other"], "apps": [
		{"id": "mine", "driver": "brew", "refs": {"darwin": "`+toolsViewer+`"}, "seenSource": "brew"},
		{"id": "viewer", "driver": "brew", "refs": {"darwin": "cask:viewer"}, "seenSource": "brew"}]}`)
	path = updateMac(t, path, CaptureFlags{}).OutputPath
	if apps := savedApps(t, path); len(apps) != 2 {
		t.Errorf("the save has %+v", apps)
	}
}

func TestAPackageOfATapHasAShortName(t *testing.T) {
	withCaskNames(t)
	tapMac(t, map[string]string{toolsViewer: "Picture Viewer", "cask:example/tools/player": "", "example/tools/format": "", "viewer": ""})
	path, result := seenCapture(t, CaptureFlags{})
	want := "example/tools/format example/tools/format format, example/tools/player cask:example/tools/player player, example/tools/viewer " + toolsViewer + " Picture Viewer, viewer viewer viewer"
	path = captureOutputPathForTest(path)
	if got := refsAndNames(savedApps(t, path)); got != want {
		t.Errorf("a new save has %q, want %q", got, want)
	}
	shown := "Picture Viewer, format, player, viewer"
	var names []string
	for _, app := range result.AppsIncluded {
		names = append(names, app.Name)
	}
	slices.Sort(names)
	if got := strings.Join(names, ", "); got != shown {
		t.Errorf("capture says %q, want %q", got, shown)
	}
	if got := rowsByName(t, path); got != strings.ReplaceAll(shown, ",", " same,")+" same" {
		t.Errorf("scan says %q", got)
	}
	if got := namesOfPlan(t, path); got != shown {
		t.Errorf("plan says %q, want %q", got, shown)
	}

	// An earlier engine saved the whole reference as the name.
	long := tapSave(t, "", [4]string{"a", toolsViewer, "example/tools/viewer", "brew"}, [4]string{"b", "example/tools/format", "example/tools/format", "brew"},
		[4]string{"c", "cask:example/tools/player", "example/tools/player", ""})
	if got := namesOfPlan(t, long); got != "format, player, viewer" {
		t.Errorf("plan says %q of an older save", got)
	}
	if got := rowsByName(t, long); got != "Picture Viewer same, format same, player not_checked, viewer new" {
		t.Errorf("scan says %q of an older save", got)
	}
	long = updateMac(t, long, CaptureFlags{}).OutputPath
	if got := refsAndNames(savedApps(t, long)); got != "a "+toolsViewer+" Picture Viewer, b example/tools/format format, c cask:example/tools/player example/tools/player, viewer viewer viewer" {
		t.Errorf("an update of an older save has %q", got)
	}

	// The name of a person stays.
	named := tapSave(t, "", [4]string{"a", toolsViewer, "Mine", "brew"}, [4]string{"b", "example/tools/format", "My format", "brew"})
	named = updateMac(t, named, CaptureFlags{}).OutputPath
	if got := namesOfPlan(t, named); got != "Mine, My format, player, viewer" {
		t.Errorf("plan says %q of a save with names", got)
	}
}

func TestTwoPackagesOfATapDoNotLookAlike(t *testing.T) {
	withCaskNames(t)
	tapMac(t, map[string]string{toolsViewer: "Picture Viewer", "cask:example/other/looker": "Picture Viewer", "example/tools/format": "", "format": ""})
	want := "Picture Viewer, Picture Viewer (example/tools/viewer), format, format (example/tools/format)"
	path, _ := seenCapture(t, CaptureFlags{})
	path = captureOutputPathForTest(path)
	if got := namesOfPlan(t, path); got != want {
		t.Errorf("plan says %q, want %q", got, want)
	}
	if got := rowsByName(t, path); got != "Picture Viewer (example/tools/viewer) same, Picture Viewer same, format (example/tools/format) same, format same" {
		t.Errorf("scan says %q", got)
	}

	// Without a name in the save.
	path = tapSave(t, "", [4]string{"a", "cask:viewer", "", "brew"}, [4]string{"b", toolsViewer, "example/tools/viewer", "brew"}, [4]string{"c", "example/tools/viewer", "", "brew"})
	want = "viewer, viewer (cask:example/tools/viewer), viewer (example/tools/viewer)"
	if got := namesOfPlan(t, path); got != want {
		t.Errorf("plan says %q, want %q", got, want)
	}
}

func TestTheUpdatesNameAPackageOfATap(t *testing.T) {
	withCaskNames(t)
	var result UpdatesResult
	result.add("brew", driver.UpdateList{Updates: []driver.Update{{Ref: "example/tools/format"}, {Ref: "format"}, {Ref: toolsViewer}, {Ref: "cask:lamp"}}})
	var rows []string
	for _, row := range result.Updates {
		rows = append(rows, row.Ref+"="+row.Name)
	}
	if got := strings.Join(rows, " "); got != "cask:example/tools/viewer=viewer cask:lamp= example/tools/format=format (example/tools/format) format=" {
		t.Errorf("the updates are %q", got)
	}
}

func namesOfPlan(t *testing.T, path string) string {
	t.Helper()
	placeOnHostOS(t, "darwin")
	raw, failure := RunPlan(PlanFlags{Manifest: path})
	if failure != nil {
		t.Fatal(failure)
	}
	var names []string
	for _, action := range raw.(*PlanResult).Actions {
		names = append(names, action.DisplayName)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}
