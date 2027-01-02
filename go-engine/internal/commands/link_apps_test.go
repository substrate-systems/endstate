// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// linkBox is a computer with folders of its own, on which apps from links can be installed.
type linkBox struct {
	t        *testing.T
	root     string // of the engine
	links    string // the folder of the apps
	menu     string // the entries of the person in the start menu
	record   applinks.Record
	packages *mockDriver
	on       func(func()) // runs a command with the package managers of the box
	fetched  []string     // the addresses that a run asked for
}

func newLinkBox(t *testing.T, goos string) *linkBox {
	t.Helper()
	b := &linkBox{t: t, root: t.TempDir(), packages: &mockDriver{}, record: applinks.Record{Version: 1}}
	b.on = func(run func()) { withMockDriver(b.packages, run) }
	t.Setenv("ENDSTATE_ROOT", b.root)
	b.links = applinks.Root(filepath.Join(computerOf(t, goos), "AppData", "Local"))
	placeOnHostOS(t, goos)
	fetch, unpack, startMenu, list, path := fetchLinkFn, unpackLinkFn, startMenuFn, processListFn, processPathFn
	t.Cleanup(func() {
		fetchLinkFn, unpackLinkFn, startMenuFn, processListFn, processPathFn = fetch, unpack, startMenu, list, path
	})
	b.running()
	b.menu = filepath.Join(os.Getenv("HOME"), "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs")
	startMenuFn = func() (string, string) { return b.menu, "" }
	fetchLinkFn = func(d *manifest.Download) (*os.File, error) {
		b.fetched = append(b.fetched, d.URL)
		return nil, errors.New("this test has no network")
	}
	return b
}

func (b *linkBox) write(name, text string) string {
	b.t.Helper()
	writeRepoFile(b.t, b.root, name, text)
	return filepath.Join(b.root, name)
}

// sumOf is the checksum in the setup of the app with this ID.
func sumOf(id string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(id))) }

// linkRow is the row of an app with a link. more replaces or adds fields of its download.
func linkRow(id string, more ...string) string {
	fields := map[string]string{"url": "https://downloads.example.com/" + id + ".zip", "sha256": sumOf(id), "kind": "zip", "version": "1.2", "program": "Tool.exe", "signer": ""}
	for _, change := range more {
		name, value, _ := strings.Cut(change, "=")
		fields[name] = value
	}
	download, _ := json.Marshal(fields)
	return fmt.Sprintf(`{"id": %[1]q, "displayName": "The %[1]s", "manual": {"launch": "https://www.example.com/%[1]s"}, "download": %[2]s}`, id, download)
}

func (b *linkBox) setup(rows ...string) string {
	return b.write("setup.jsonc", `{"version": 1, "name": "example", "apps": [`+strings.Join(rows, ",")+`]}`)
}

// approvalFor names an app as linkRow gives it, with this checksum.
func approvalFor(id, sum string) linkApproval {
	return linkApproval{ID: id, Name: "The " + id, URL: "https://downloads.example.com/" + id + ".zip", SHA256: sum, Program: "Tool.exe", Version: "1.2", Page: "https://www.example.com/" + id}
}

// approve writes a file for --links that names these apps as linkRow gives them.
func (b *linkBox) approve(ids ...string) string {
	list := []linkApproval{}
	for _, id := range ids {
		list = append(list, approvalFor(id, strings.ToUpper(sumOf(id))))
	}
	data, _ := json.Marshal(list)
	return b.write("approved.json", string(data))
}

// install leaves on the disk and in the record what an installation of the app leaves.
func (b *linkBox) install(id, sum string) string {
	b.t.Helper()
	place := applinks.Place(b.links, "The "+id, sum)
	if err := os.MkdirAll(place, 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(place, "Tool.exe"), []byte("program"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	folder, err := safepath.IdentityOf(place)
	if err != nil {
		b.t.Fatal(err)
	}
	program := sha256.Sum256([]byte("program"))
	b.record.Installations = append(b.record.Installations, applinks.Installation{
		Number: len(b.record.Installations) + 1, Step: applinks.StepInstalled, ID: id, Name: "The " + id, Place: place,
		Download: manifest.Download{URL: "https://downloads.example.com/" + id + ".zip", SHA256: sum, Kind: "zip", Version: "1.2", Program: "Tool.exe"},
		Folder:   applinks.Identity{Volume: folder.Volume, File: folder.Index},
		Files:    []applinks.File{{Path: "Tool.exe", SHA256: hex.EncodeToString(program[:]), Size: 7}},
	})
	b.save()
	return place
}

// load takes over what a command wrote into the record.
func (b *linkBox) load() {
	b.t.Helper()
	record, err := applinks.ReadRecord(b.links, state.StateDir())
	if err != nil {
		b.t.Fatal(err)
	}
	b.record = *record
}

func (b *linkBox) save() {
	b.t.Helper()
	data, err := json.Marshal(b.record)
	if err != nil {
		b.t.Fatal(err)
	}
	if err := os.MkdirAll(state.StateDir(), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(applinks.RecordPath(state.StateDir()), data, 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *linkBox) plan(flags PlanFlags) *PlanResult {
	b.t.Helper()
	var plan *PlanResult
	b.on(func() { plan = runTargetPlan(b.t, flags) })
	return plan
}

func (b *linkBox) apply(flags ApplyFlags) *ApplyResult {
	b.t.Helper()
	var result *ApplyResult
	b.on(func() {
		raw, err := RunApply(flags)
		if err != nil {
			b.t.Fatalf("apply: %+v", err)
		}
		result = raw.(*ApplyResult)
	})
	return result
}

func (b *linkBox) verify(setup string) map[string]VerifyItem {
	b.t.Helper()
	items := map[string]VerifyItem{}
	b.on(func() {
		raw, err := RunVerify(VerifyFlags{Manifest: setup})
		if err != nil {
			b.t.Fatalf("verify: %+v", err)
		}
		for _, item := range raw.(*VerifyResult).Results {
			items[item.ID] = item
		}
	})
	return items
}

func (r *ApplyResult) rows() map[string]ApplyAction {
	rows := map[string]ApplyAction{}
	for _, action := range r.Actions {
		rows[action.ID] = action
	}
	return rows
}

// Plan, apply and verify answer the same question about one app, and a client shows them beside
// each other. A row that apply calls installed and verify calls missing would be a bug of trust.
func TestPlanApplyAndVerifySayTheSameOfAnAppFromALink(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.install("there", sumOf("there"))
	b.install("newer", sumOf("the file of last month"))
	if err := os.WriteFile(filepath.Join(b.install("edited", sumOf("edited")), "Tool.exe"), []byte("another"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(applinks.Place(b.links, "The folder", sumOf("folder")), 0o755); err != nil {
		t.Fatal(err)
	}
	setup := b.setup(linkRow("free"), linkRow("there"), linkRow("newer"), linkRow("edited"), linkRow("folder"),
		strings.Replace(linkRow("free"), `"id": "free"`, `"id": "twin"`, 1),
		linkRow("one", "url=https://downloads.example.com/same.zip"), linkRow("two", "url=https://downloads.example.com/same.zip"),
		linkRow("later", "kind=msi"), `{"id": "package", "refs": {"windows": "Example.Package"}}`)

	plan := b.plan(PlanFlags{Manifest: setup})
	preview := b.apply(ApplyFlags{Manifest: setup, DryRun: true}).rows()
	live := b.apply(ApplyFlags{Manifest: setup}).rows()
	checked := b.verify(setup)
	for id, want := range map[string]struct{ state, apply, verify string }{
		"free":   {manifest.LinkCanInstall, "skipped link_not_approved", "fail missing"},
		"there":  {manifest.LinkPresent, "present already_installed", "pass "},
		"newer":  {manifest.LinkUnclear, "skipped link_not_approved", "fail unclear"},
		"edited": {manifest.LinkChanged, "skipped link_not_approved", "fail changed"},
		"folder": {manifest.LinkFolderExists, "skipped link_not_approved", "fail folder_exists"},
		"twin":   {manifest.LinkSameAs, "skipped link_not_approved", "fail same_as"},
		"one":    {manifest.LinkConflict, "skipped link_not_approved", "fail conflict"},
		"two":    {manifest.LinkConflict, "skipped link_not_approved", "fail conflict"},
		"later":  {manifest.LinkNotSupported, "skipped manual_required", "fail missing"},
	} {
		row := plan.row(id)
		for command, link := range map[string]*manifest.LinkRow{"plan": row.Link, "the preview": preview[id].Link, "apply": live[id].Link, "verify": checked[id].Link} {
			if link == nil || link.State != want.state {
				t.Errorf("%s of %s: %+v, want the state %s", command, id, link, want.state)
			}
		}
		if row.Driver != "manual" || (row.CurrentStatus == "present") != (id == "there") {
			t.Errorf("plan of %s: %+v", id, row)
		}
		if got := live[id].Status + " " + live[id].Reason; got != want.apply {
			t.Errorf("apply of %s: %s, want %s", id, got, want.apply)
		}
		if got := checked[id].Status + " " + checked[id].Reason; got != want.verify {
			t.Errorf("verify of %s: %s, want %s", id, got, want.verify)
		}
		if live[id].Message == "" || checked[id].Message == "" {
			t.Errorf("%s: a row without a reason for the person: %+v, %+v", id, live[id], checked[id])
		}
	}
	if !strings.Contains(live["later"].Message, "https://www.example.com/later") {
		t.Errorf("the person does not learn where the app is: %s", live["later"].Message)
	}
	if b.packages.installCalls != 1 || len(b.fetched) != 0 {
		t.Errorf("%d packages installed and %v asked, want the one package and no server", b.packages.installCalls, b.fetched)
	}
}

// The rows that a person does not choose still say what the chosen one is.
func TestAChoiceOfOneRowHidesNoConflict(t *testing.T) {
	b := newLinkBox(t, "windows")
	setup := b.setup(linkRow("one"), linkRow("two", "url=https://downloads.example.com/one.zip"))
	if row := b.plan(PlanFlags{Manifest: setup, Only: "one"}).row("one"); row.Link == nil || row.Link.State != manifest.LinkConflict {
		t.Errorf("plan: %+v", row)
	}
	unpackLinkFn = func(manifest.App, *os.File, string) (string, error) { return "", nil }
	row := b.apply(ApplyFlags{Manifest: setup, Only: "one", Links: b.approve("one")}).rows()["one"]
	if row.Status != "skipped" || row.Reason != "manual_required" || len(b.fetched) != 0 {
		t.Errorf("an approved row that contradicts another one: %+v, asked %v", row, b.fetched)
	}
}

// A setup for several systems goes to a computer without Windows. The app is not a failure there.
func TestAnAppFromALinkIsLeftOutOnAnotherSystem(t *testing.T) {
	for name, nix := range map[string]*bool{"linux": nil, "linux with Nix": new(true), "darwin with Nix": new(true), "darwin with Homebrew alone": new(false)} {
		goos, _, _ := strings.Cut(name, " ")
		b := newLinkBox(t, goos)
		if nix != nil {
			workingBackends(t)
			if !*nix {
				bootstrapBackendsFn = func([]bootstrap.Backend, bool, Consent, *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
					return nil, nil
				}
			}
			b.on = func(run func()) { withFakeRealizer(&fakeRealizer{}, run) }
		}
		setup := b.setup(linkRow("tool"))
		result := b.apply(ApplyFlags{Manifest: setup, Links: b.approve("tool")})
		row, checked := result.rows()["tool"], b.verify(setup)["tool"]
		if planned := b.plan(PlanFlags{Manifest: setup}).row("tool"); planned.Reason != "other_system" || planned.CurrentStatus != "skipped" {
			t.Errorf("%s: plan %+v", name, planned)
		}
		if row.Status != "skipped" || row.Reason != "other_system" || row.Link.State != manifest.LinkOtherSystem || result.Summary.Failed != 0 {
			t.Errorf("%s: apply %+v, %+v", name, row, result.Summary)
		}
		if checked.Status != "skip" || checked.Reason != "other_system" {
			t.Errorf("%s: verify %+v", name, checked)
		}
		t.Setenv("ENDSTATE_ROOT", writeFixtureCatalogue(t))
		if row := b.plan(PlanFlags{Manifest: setup, Target: "windows"}).row("tool"); row.Link == nil || row.Link.State != manifest.LinkCanInstall {
			t.Errorf("%s: a plan for a new Windows computer: %+v", name, row)
		}
	}
}

// Nothing in a file that comes from elsewhere can stand for the "yes" of the person.
func TestOnlyAFullApprovalInstallsFromALink(t *testing.T) {
	b := newLinkBox(t, "windows")
	unpackLinkFn = func(manifest.App, *os.File, string) (string, error) { return "", nil }
	files := 0
	list := func(change func(*linkApproval)) string {
		yes := approvalFor("tool", sumOf("tool"))
		change(&yes)
		data, _ := json.Marshal([]linkApproval{yes})
		files++
		return b.write(fmt.Sprintf("approved-%d.json", files), string(data))
	}
	yes := list(func(*linkApproval) {})
	setup := b.setup(linkRow("tool"))
	inside := b.write("inside.jsonc", strings.Replace(`{"version": 1, "links": [{"id": "tool"}], "apps": [`+linkRow("tool")+`]}`,
		`"download"`, `"approved": true, "links": "yes", "download"`, 1))
	for name, flags := range map[string]ApplyFlags{
		"no approval":     {Manifest: setup},
		"another program": {Manifest: setup, Links: list(func(a *linkApproval) { a.Program = "Other.exe" })},
		"another file":    {Manifest: setup, Links: list(func(a *linkApproval) { a.SHA256 = sumOf("other") })},
		"another app":     {Manifest: setup, Links: list(func(a *linkApproval) { a.ID = "other" })},
		// The setup changed after the person looked at it.
		"another server":          {Manifest: setup, Links: list(func(a *linkApproval) { a.URL = "https://mirror.example.com/tool.zip" })},
		"another name":            {Manifest: setup, Links: list(func(a *linkApproval) { a.Name = "Another Tool" })},
		"another publisher":       {Manifest: setup, Links: list(func(a *linkApproval) { a.Signer = "Example Works" })},
		"another page":            {Manifest: setup, Links: list(func(a *linkApproval) { a.Page = "https://www.example.org/tool" })},
		"another version":         {Manifest: setup, Links: list(func(a *linkApproval) { a.Version = "1.3" })},
		"an approval in a setup":  {Manifest: inside},
		"with settings and --yes": {Manifest: setup, EnableRestore: true, Confirm: true, BootstrapBackends: true},
	} {
		if row := b.apply(flags).rows()["tool"]; row.Status != "skipped" || row.Reason != "link_not_approved" || len(b.fetched) != 0 {
			t.Errorf("%s: %+v, asked %v", name, row, b.fetched)
		}
	}
	var rebuilt *RebuildResult
	b.on(func() {
		raw, err := RunRebuild(RebuildFlags{From: setup, Confirm: true})
		if err != nil {
			t.Fatalf("rebuild: %+v", err)
		}
		rebuilt = raw.(*RebuildResult)
	})
	if row := rebuilt.Apply.(*ApplyResult).rows()["tool"]; row.Reason != "link_not_approved" || len(b.fetched) != 0 {
		t.Errorf("rebuild: %+v, asked %v", row, b.fetched)
	}
	if b.apply(ApplyFlags{Manifest: setup, Links: yes, DryRun: true}); len(b.fetched) != 0 {
		t.Errorf("a preview asked %v", b.fetched)
	}
	if b.apply(ApplyFlags{Manifest: setup, Links: yes}); len(b.fetched) != 1 {
		t.Errorf("the approved app asked %v", b.fetched)
	}
	// The approval that plan shows is one that apply takes, also of an app without a name.
	b.fetched = nil
	setup = b.setup(strings.Replace(linkRow("nameless"), `"displayName": "The nameless", `, "", 1))
	_, shown, _ := strings.Cut(Text(b.plan(PlanFlags{Manifest: setup}), false), "In the file for --links: ")
	shown, _, _ = strings.Cut(shown, "\n")
	if row := b.apply(ApplyFlags{Manifest: setup, Links: b.write("shown.json", "["+shown+"]")}).rows()["nameless"]; len(b.fetched) != 1 {
		t.Errorf("%s: %+v", shown, row)
	}
}

// A value that the row shows and no approval has could change after the person looked at it.
func TestAnApprovalHasEachValueThatTheRowShows(t *testing.T) {
	fields := func(of any) (names []string) {
		for kind, i := reflect.TypeOf(of), 0; i < kind.NumField(); i++ {
			name, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			names = append(names, name)
		}
		return names
	}
	bound := fields(linkApproval{})
	// What Endstate itself says: the state with its sentence, the host of url, the folder that follows from
	// the name and the checksum, the number in its own list, and the row that is the same app.
	own := []string{"state", "-", "host", "folder", "number", "sameAs"}
	for _, shown := range append(fields(manifest.LinkRow{}), "id", "name") {
		if slices.Contains(bound, shown) == slices.Contains(own, shown) {
			t.Errorf("the row shows %q: bound %v, of Endstate itself %v", shown, slices.Contains(bound, shown), slices.Contains(own, shown))
		}
	}
	// Each of them counts: with any other value it is another approval, and a file without it is refused.
	signer := "Example Works"
	link := manifest.LinkRow{URL: "https://downloads.example.com/tool.zip", SHA256: sumOf("tool"), Program: "Tool.exe", Version: "1.2", Signer: &signer, Page: "https://www.example.com/tool"}
	data, _ := json.Marshal(approvalOf("tool", "The tool", &link))
	b := newLinkBox(t, "windows")
	for _, name := range bound {
		var entry map[string]string
		if err := json.Unmarshal(data, &entry); err != nil || entry[name] == "" {
			t.Fatalf("the approval has no %s: %s, %v", name, data, err)
		}
		entry[name] += "x"
		changed, _ := json.Marshal([]any{entry})
		if got, err := readApprovals(b.write("approved.json", string(changed))); err != nil || len(got) != 1 || got[approvalOf("tool", "The tool", &link)] {
			t.Errorf("another %s: %v, %+v", name, got, err)
		}
		delete(entry, name)
		without, _ := json.Marshal([]any{entry})
		if _, err := readApprovals(b.write("approved.json", string(without))); err == nil || !strings.Contains(err.Message, "no "+name) {
			t.Errorf("a file without %s: %+v", name, err)
		}
	}
}

// A misread file could approve nothing without a word, or more than the person chose.
func TestAnUnusableFileOfApprovalsStopsBeforeAnything(t *testing.T) {
	b := newLinkBox(t, "windows")
	setup := b.setup(linkRow("tool"), `{"id": "package", "refs": {"windows": "Example.Package"}}`)
	for name, text := range map[string]string{
		"no list": `{"id": "tool"}`, "no program": `[{"id": "tool", "sha256": "` + sumOf("tool") + `"}]`,
		"no address":    `[{"id": "tool", "name": "The tool", "sha256": "1", "program": "Tool.exe", "version": "1", "signer": "", "page": ""}]`,
		"another field": `[{"id": "tool", "name": "The tool", "url": "https://downloads.example.com/tool.zip", "sha256": "1", "program": "Tool.exe", "version": "1", "signer": "", "page": "", "all": true}]`, "two lists": `[][]`, "no text": "",
		"nothing of the publisher": `[{"id": "tool", "name": "The tool", "url": "https://downloads.example.com/tool.zip", "sha256": "1", "program": "Tool.exe", "version": "1", "signer": null, "page": ""}]`,
		"no name":                  `[{"id": "tool", "name": "", "url": "https://downloads.example.com/tool.zip", "sha256": "1", "program": "Tool.exe", "version": "1", "signer": "", "page": ""}]`,
	} {
		file := b.write("approved.json", text)
		b.on(func() {
			if _, err := RunApply(ApplyFlags{Manifest: setup, Links: file}); err == nil || !strings.Contains(err.Message, "--links") {
				t.Errorf("%s: %+v", name, err)
			}
		})
	}
	if b.packages.installCalls != 0 {
		t.Error("a package was installed")
	}
}

// One app that cannot come must not cost the others, and the person needs the page of its maker.
func TestAFailedDownloadStopsNoOtherApp(t *testing.T) {
	b := newLinkBox(t, "windows")
	fetchLinkFn = func(d *manifest.Download) (*os.File, error) {
		if strings.Contains(d.URL, "moved") {
			return nil, &applinks.Failure{Reason: "link_other_file", Message: "downloads.example.com gave another file."}
		}
		return os.CreateTemp(t.TempDir(), "")
	}
	unpackLinkFn = func(app manifest.App, file *os.File, _ string) (string, error) {
		if _, err := file.Stat(); err != nil {
			return "", err
		}
		if app.ID == "unchecked" {
			return "", &applinks.Failure{Reason: applinks.ReasonNotChecked, Message: "Not checked: Windows gave no answer."}
		}
		return "Its folder is " + b.install(app.ID, app.Download.SHA256) + ".", nil
	}
	setup := b.setup(linkRow("moved"), linkRow("unchecked"), linkRow("good"), `{"id": "package", "refs": {"windows": "Example.Package"}}`)
	result := b.apply(ApplyFlags{Manifest: setup, Links: b.approve("moved", "unchecked", "good")})
	moved, good := result.rows()["moved"], result.rows()["good"]
	if moved.Status != "failed" || moved.Reason != "link_other_file" || !strings.Contains(moved.Message, "https://www.example.com/moved") {
		t.Errorf("the app that cannot come: %+v", moved)
	}
	if row := result.rows()["unchecked"]; row.Status != "skipped" || row.Reason != "manual_required" || !strings.HasPrefix(row.Message, "Not checked") || !strings.Contains(row.Message, "https://www.example.com/unchecked") {
		t.Errorf("the app that nobody could check: %+v", row)
	}
	if want := `Installed from "downloads.example.com". Its folder is ` + applinks.Place(b.links, "The good", sumOf("good")) + "."; good.Message != want {
		t.Errorf("the message is %q, want %q", good.Message, want)
	}
	if good.Status != "installed" || good.Link.State != manifest.LinkPresent || b.packages.installCalls != 1 {
		t.Errorf("the other app: %+v, %d packages", good, b.packages.installCalls)
	}
	if result.Summary.Success != 2 || result.Summary.Failed != 1 || result.Summary.Skipped != 1 {
		t.Errorf("summary %+v", result.Summary)
	}
}

// A person at a terminal must see which app waits, and for what.
func TestTheTextNamesTheAppsThatWaitForAnApproval(t *testing.T) {
	b := newLinkBox(t, "windows")
	// The last one has texts that read like sentences of Endstate.
	strange := strings.ReplaceAll(strings.Replace(linkRow("zz", "program=zz is safe.exe", "version=zz", "signer=zz Works"), "The zz", "zz is checked", 1), "example.com/zz", "zz.example.com/")
	setup := b.setup(linkRow("tool"), linkRow("later", "kind=msi"), linkRow("signed", "signer=Example Works"), strange, strings.Replace(strange, `"zz"`, `"zz-2"`, 1))
	var verified any
	b.on(func() { verified, _ = RunVerify(VerifyFlags{Manifest: setup}) })
	for name, result := range map[string]any{"plan": b.plan(PlanFlags{Manifest: setup}), "apply": b.apply(ApplyFlags{Manifest: setup}), "verify": verified} {
		want := map[string][]string{
			"plan":  {"The tool", "https://downloads.example.com/tool.zip", "https://www.example.com/tool", "names no publisher", `the publisher "Example Works", and nobody checked`, `{"id":"tool","name":"The tool","url":"https://downloads.example.com/tool.zip","sha256":"` + sumOf("tool") + `","program":"Tool.exe","version":"1.2","signer":"","page":"https://www.example.com/tool"}`, "3 waiting for your approval"},
			"apply": {"The tool", "nobody checked it", "https://www.example.com/later"},
		}[name]
		got := Text(result, false)
		for _, part := range want {
			if !strings.Contains(got, part) {
				t.Errorf("%s does not say %q:\n%s", name, part, got)
			}
		}
		if bare := regexp.MustCompile(`"[^"]*"`).ReplaceAllString(got, ""); !strings.Contains(got, "zz") || strings.Contains(bare, "zz") {
			t.Errorf("%s: a text of the setup reads like one of Endstate:\n%s", name, got)
		}
	}
}

// An update writes each app of the save again. The link of an app is only in the save, so nothing could bring it back.
func TestAnUpdateOfASaveKeepsTheLinkOfAnApp(t *testing.T) {
	recordWindows(t, nil)
	windowsHas("winget|Ex.Notes|Notes|2.0|notes")
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	rows := []string{linkRow("tool"), linkRow("later", "runsAs=administrator"), linkRow("secret", "url=https://name:word@downloads.example.com/secret.zip")}
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"saved","captureOs":"windows","apps":[`+strings.Join(rows, ",")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyCatalog(func() {
		before, loadErr := loadManifest(path)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		written, _, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		after := map[string]*manifest.Download{}
		for _, entry := range modelEntries(t, written) {
			after[entry.ID] = entry.Download
		}
		// The computer of this test has four other packages.
		if got, want := slices.Sorted(maps.Keys(after)), []string{"9nblggh49999", "base-winget", "base_is1", "chocolatey", "ex-notes", "later", "tool"}; !slices.Equal(got, want) {
			t.Errorf("apps = %v, want %v: the save takes no address with a login", got, want)
		}
		for _, app := range before.Apps[:2] {
			got, err := json.Marshal(after[app.ID])
			want, _ := json.Marshal(app.Download)
			if after[app.ID] == nil || err != nil || string(got) != string(want) {
				t.Errorf("%s has the link %s, want %s", app.ID, got, want)
			}
		}
	})
}

// A save of Windows that Linux reads loses what only Windows can use, and the row of a link says so itself.
func TestALinkOfAWindowsSaveIsForAnotherSystemOnLinux(t *testing.T) {
	b := newLinkBox(t, "linux")
	plan := b.plan(PlanFlags{Manifest: b.write("setup.jsonc", `{"version": 1, "name": "example", "captureOs": "windows", "apps": [`+linkRow("tool")+`]}`)})
	if len(plan.Actions) != 1 || plan.Actions[0].Link == nil || plan.Actions[0].Link.State != manifest.LinkOtherSystem {
		t.Errorf("plan = %+v", plan.Actions)
	}
}
