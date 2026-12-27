// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// stopped leaves what the engine leaves when it is killed while it unpacks the app.
func (b *linkBox) stopped(id string) (folder string) {
	b.t.Helper()
	folder = filepath.Join(b.links, ".new-1")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "Tool.exe"), []byte("half"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	identity, err := safepath.IdentityOf(folder)
	if err != nil {
		b.t.Fatal(err)
	}
	b.record.Installations = append(b.record.Installations, applinks.Installation{
		Number: len(b.record.Installations) + 1, Step: applinks.StepFilling, ID: id, Name: "The " + id, Place: applinks.Place(b.links, "The "+id, sumOf(id)), Working: ".new-1",
		Download: manifest.Download{URL: "https://downloads.example.com/" + id + ".zip", SHA256: sumOf(id), Kind: "zip", Version: "1.2", Program: "Tool.exe"},
		Folder:   applinks.Identity{Volume: identity.Volume, File: identity.Index},
	})
	b.save()
	return folder
}

func (b *linkBox) content() map[string]string {
	b.t.Helper()
	found := map[string]string{}
	for _, root := range []string{b.links, state.StateDir()} {
		err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() && filepath.Ext(path) != ".lock" {
				var data []byte
				data, err = os.ReadFile(path)
				found[path] = string(data)
			}
			return err
		})
		if err != nil {
			b.t.Fatal(err)
		}
	}
	return found
}

func warningsOf(warnings []CommandWarning, code string) (texts []string) {
	for _, w := range warnings {
		if w.Code == code {
			texts = append(texts, w.Message)
		}
	}
	return texts
}

// Only an apply with an approval may move the folder of a stopped installation. Every other command says
// that it is there.
func TestOnlyAnApplyWithAnApprovalEndsAStoppedInstallation(t *testing.T) {
	b := newLinkBox(t, "windows")
	folder := b.stopped("half")
	setup := b.setup(linkRow("half"), linkRow("tool"))
	before := b.content()

	var verified *VerifyResult
	b.on(func() {
		raw, err := RunVerify(VerifyFlags{Manifest: setup})
		if err != nil {
			t.Fatalf("verify: %+v", err)
		}
		verified = raw.(*VerifyResult)
	})
	for command, warnings := range map[string][]CommandWarning{
		"plan":                       b.plan(PlanFlags{Manifest: setup}).Warnings,
		"verify":                     verified.Warnings,
		"a preview with an approval": b.apply(ApplyFlags{Manifest: setup, Links: b.approve("tool"), DryRun: true}).Warnings,
		"an apply without approval":  b.apply(ApplyFlags{Manifest: setup}).Warnings,
	} {
		texts := warningsOf(warnings, "linked_app_unfinished")
		if len(texts) != 1 || !strings.Contains(texts[0], "The half") || !strings.Contains(texts[0], folder) {
			t.Errorf("%s says %q", command, texts)
		}
	}
	after := b.content()
	for path, data := range before {
		if after[path] != data {
			t.Errorf("%s changed", path)
		}
	}

	result := b.apply(ApplyFlags{Manifest: setup, Links: b.approve("tool")})
	aside := filepath.Join(b.links, "Removed", "The half-1")
	if texts := warningsOf(result.Warnings, "linked_app_unfinished"); len(texts) != 1 || !strings.Contains(texts[0], aside) {
		t.Errorf("the apply says %q", texts)
	}
	if data, err := os.ReadFile(filepath.Join(aside, "Tool.exe")); err != nil || string(data) != "half" {
		t.Errorf("the file is %q, %v", data, err)
	}
	record, err := applinks.ReadRecord(b.links, state.StateDir())
	if err != nil || record.Installations[0].Step != applinks.StepNotFinished {
		t.Errorf("the record: %+v, %v", record, err)
	}
	if row := result.rows()["half"]; row.Link.State != manifest.LinkCanInstall {
		t.Errorf("the app that can be installed again: %+v", row.Link)
	}
}

// Two commands that write one record would lose the app of the first.
func TestASecondCommandDoesNothingWhileAnotherOneInstalls(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.stopped("half")
	setup, approved, before := b.setup(linkRow("tool")), b.approve("tool"), b.content()
	unlock, lockErr := lockMachineState()
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	defer unlock()
	b.on(func() {
		if _, err := RunApply(ApplyFlags{Manifest: setup, Links: approved}); err == nil || !strings.Contains(err.Message, "Another command of Endstate is at work") {
			t.Errorf("error = %+v", err)
		}
	})
	if len(b.fetched) != 0 || !maps.Equal(before, b.content()) {
		t.Errorf("it asked %v, and the computer has %v", b.fetched, b.content())
	}
}

// archive gives the file of an app with one program, which has no signature, and its checksum. The name of
// a second file makes it another archive.
func (b *linkBox) archive(second string) (path, sum string) {
	b.t.Helper()
	own, err := os.Executable()
	if err != nil {
		b.t.Fatal(err)
	}
	program, err := os.Open(own)
	if err != nil {
		b.t.Fatal(err)
	}
	defer program.Close()
	path = filepath.Join(b.t.TempDir(), "file.zip")
	file, err := os.Create(path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	w := zip.NewWriter(io.MultiWriter(file, hash))
	out, err := w.CreateHeader(&zip.FileHeader{Name: "Tool.exe"})
	if err == nil {
		_, err = io.Copy(out, program)
	}
	if err == nil {
		_, err = w.CreateHeader(&zip.FileHeader{Name: second})
	}
	if err != nil || w.Close() != nil {
		b.t.Fatal(err)
	}
	return path, hex.EncodeToString(hash.Sum(nil))
}

// An approved app goes through the real installation. Only Windows can mark a file as one from the
// internet, so the other systems show the way of a refusal.
func TestAnApprovedAppIsReallyInstalled(t *testing.T) {
	b := newLinkBox(t, "windows")
	if err := os.MkdirAll(b.menu, 0o755); err != nil {
		t.Fatal(err)
	}
	file, got := b.archive("read me.txt")
	fetchLinkFn = func(*manifest.Download) (*os.File, error) { return os.Open(file) }
	setup := b.setup(linkRow("tool", "sha256="+got))
	list, _ := json.Marshal([]linkApproval{approvalFor("tool", got)})

	result := b.apply(ApplyFlags{Manifest: setup, Links: b.write("approved.json", string(list))})
	row, place := result.rows()["tool"], applinks.Place(b.links, "The tool", got)
	record, err := applinks.ReadRecord(b.links, state.StateDir())
	if err != nil || len(record.Installations) != 1 || record.Installations[0].Run != result.StateRunID || result.StateRunID == "" {
		t.Fatalf("the record: %+v, %v", record, err)
	}
	_, statErr := os.Lstat(filepath.Join(b.menu, "The tool.lnk"))
	if runtime.GOOS != "windows" {
		if row.Status != "failed" || row.Reason != "link_no_mark" || record.Installations[0].Step != applinks.StepNotFinished || statErr == nil {
			t.Errorf("without marks: %+v, %s", row, record.Installations[0].Step)
		}
		if history, err := provision.List(); err != nil || len(history) != 0 {
			t.Errorf("a refused app leaves a run to take back: %+v, %v", history, err)
		}
		return
	}
	if row.Status != "installed" || row.Link.State != manifest.LinkPresent || row.Link.Folder != place || !strings.Contains(row.Message, place) || statErr != nil {
		t.Errorf("%+v, %+v, the entry: %v", row, row.Link, statErr)
	}
	undone, undoErr := b.rollback(RollbackFlags{RunID: result.StateRunID, Confirm: true})
	if undoErr != nil || !slices.Equal(undone.said(), []string{"tool removed"}) {
		t.Errorf("the undo of the run: %+v, %v", undone, undoErr)
	}
	there(t, false, place, filepath.Join(b.menu, "The tool.lnk"))
}

// Two windows of a person can each install an app from a link. The second command must neither fail nor
// write a record without the app of the first.
func TestASecondInstallationWaitsAndTheRecordHasBothApps(t *testing.T) {
	b := newLinkBox(t, "windows")
	if err := os.MkdirAll(b.menu, 0o755); err != nil {
		t.Fatal(err)
	}
	ownPackageManagerLock(t)
	lines := captureEvents(t)
	files, rows, approved := map[string]string{}, []string{}, map[string]string{}
	for _, id := range []string{"first", "second"} {
		file, sum := b.archive(id)
		files["https://downloads.example.com/"+id+".zip"] = file
		rows = append(rows, linkRow(id, "sha256="+sum))
		list, _ := json.Marshal([]linkApproval{approvalFor(id, sum)})
		approved[id] = b.write(id+".json", string(list))
	}
	setup, asked, answer := b.setup(rows...), make(chan string, 2), make(chan struct{})
	fetchLinkFn = func(d *manifest.Download) (*os.File, error) {
		asked <- d.URL
		<-answer
		return os.Open(files[d.URL])
	}
	type outcome struct {
		result any
		err    *envelope.Error
	}
	start := func(id, events string) chan outcome {
		ended := make(chan outcome, 1)
		go func() {
			result, err := RunApply(ApplyFlags{Manifest: setup, Links: approved[id], Events: events})
			ended <- outcome{result, err}
		}()
		return ended
	}
	b.on(func() {
		first := start("first", "")
		select {
		case <-asked:
		case got := <-first:
			t.Fatalf("the first one ended: %+v", got.err)
		}
		// The second command is another process, which has its own part of the lock.
		own := packageManagers
		defer func() { packageManagers = own }()
		packageManagers = &packageManagerUse{}
		second := start("second", "jsonl")
		for got := ""; got != "waiting package-managers"; {
			got = lines.next(t)
		}
		select {
		case got := <-asked:
			t.Errorf("the second one asked %s while the first one works", got)
		case <-time.After(aMoment):
		}
		close(answer)
		for id, ended := range map[string]chan outcome{"first": first, "second": second} {
			got := <-ended
			if got.err != nil {
				t.Fatalf("%s: %+v", id, got.err)
			}
			row, want := got.result.(*ApplyResult).rows()[id], "installed"
			if runtime.GOOS != "windows" { // no other system can mark a file
				want = "failed"
			}
			if row.Status != want || want == "failed" && row.Reason != "link_no_mark" {
				t.Errorf("%s: %+v", id, row)
			}
		}
	})
	record, err := applinks.ReadRecord(b.links, state.StateDir())
	if err != nil || len(record.Installations) != 2 || record.Installations[0].ID != "first" || record.Installations[1].ID != "second" {
		t.Errorf("the record: %+v, %v", record, err)
	}
}

// A validation run changes only what its own isolation covers, and the folder of these apps is not in it.
func TestAValidationRunTakesNoApproval(t *testing.T) {
	b := newLinkBox(t, "windows")
	file := b.approve("tool")
	original := currentValidationMode
	t.Cleanup(func() { currentValidationMode = original })
	if approved, err := readApprovals(file); err != nil || len(approved) != 1 {
		t.Fatalf("%v, %+v", approved, err)
	}
	currentValidationMode = &validationmode.Context{}
	if approved, err := readApprovals(file); err != nil || len(approved) != 0 {
		t.Errorf("%v, %+v", approved, err)
	}
}

// features.links is absent until the installation is proven on real computers. Until then the desktop
// app shows these apps as ones to install by hand, and the engine must not tell a person otherwise.
func TestNoAnswerSaysThatEndstateCanInstallAnAppFromALink(t *testing.T) {
	b := newLinkBox(t, "windows")
	setup := b.setup(linkRow("tool"))
	plan := b.plan(PlanFlags{Manifest: setup})
	answers := map[string]any{"plan": plan, "verify": b.verify(setup), "a preview": b.apply(ApplyFlags{Manifest: setup, DryRun: true}), "the text of plan": Text(plan, false)}
	for name, answer := range answers {
		data, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.ToLower(string(data)); strings.Contains(text, "can install") || strings.Contains(text, "apply installs") || !strings.Contains(text, "nobody checked ") {
			t.Errorf("%s says %s", name, data)
		}
	}
	capabilities, err := RunCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(capabilities.(CapabilitiesData).Features); len(data) < 10 || strings.Contains(string(data), `"links"`) {
		t.Errorf("capabilities promise links: %s", data)
	}
}
