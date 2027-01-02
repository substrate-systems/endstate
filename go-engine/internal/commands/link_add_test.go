// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// empty is a computer on which Endstate has its folders, and nothing in them.
func (b *linkBox) empty() map[string]string {
	b.t.Helper()
	b.fine(os.MkdirAll(b.links, 0o755))
	b.fine(os.MkdirAll(state.StateDir(), 0o755))
	return b.content()
}

const newLinkAddress = "https://downloads.example.com/tool.zip"

// newLinkFlags is what a person says of an app that linkRow gives too.
func newLinkFlags(id string) LinksFlags {
	signer := ""
	return LinksFlags{Args: []string{"add", "https://downloads.example.com/" + id + ".zip"}, ID: id, Name: "The " + id, SHA256: strings.ToUpper(sumOf(id)),
		Program: "Tool.exe", Page: "https://www.example.com/" + id, Signer: &signer}
}

func reasonIn(err *envelope.Error) any {
	detail, _ := err.Detail.(map[string]any)
	return detail["reason"]
}

func TestALookAtALinkSaysWhatTheFileHas(t *testing.T) {
	b := newLinkBox(t, "windows")
	fetch, examine := fetchNewLinkFn, examineLinkFn
	t.Cleanup(func() { fetchNewLinkFn, examineLinkFn = fetch, examine })
	var asked []string
	fetchNewLinkFn = func(address string) (*os.File, string, error) {
		file, err := os.CreateTemp(t.TempDir(), "")
		return file, sumOf("tool"), err
	}
	examineLinkFn = func(_ *os.File, address, program string) (*applinks.Found, error) {
		asked = append(asked, address+" "+program)
		if program == "Other.exe" {
			return nil, &applinks.Failure{Reason: applinks.ReasonArchive, Message: "It is not in it."}
		}
		found := &applinks.Found{Host: "downloads.example.com", Programs: []string{"Tool.exe"}, Message: "Choose one."}
		if program != "" {
			found.Program, found.Signer = program, new(string)
		}
		return found, nil
	}
	before := b.empty()
	for _, program := range []string{"", "Tool.exe"} {
		data, err := RunLinks(LinksFlags{Args: []string{"look", newLinkAddress}, Program: program})
		if err != nil {
			t.Fatal(err)
		}
		look := data.(*LinkLook)
		if look.URL != newLinkAddress || look.SHA256 != sumOf("tool") {
			t.Errorf("the look gives %+v", look)
		}
		text := Text(look, false)
		if !strings.Contains(text, sumOf("tool")) || !strings.Contains(text, `"Tool.exe"`) || strings.Contains(text, "--signer=") != (program != "") {
			t.Errorf("a person reads %q", text)
		}
	}
	if _, err := RunLinks(LinksFlags{Args: []string{"look", newLinkAddress}, Program: "Other.exe"}); err == nil || err.Code != envelope.ErrInstallFailed || reasonIn(err) != applinks.ReasonArchive {
		t.Errorf("a program that is not in it: %+v", err)
	}
	if want := []string{newLinkAddress + " ", newLinkAddress + " Tool.exe", newLinkAddress + " Other.exe"}; !slices.Equal(asked, want) {
		t.Errorf("looked at %q, want %q", asked, want)
	}
	fetchNewLinkFn = func(address string) (*os.File, string, error) {
		t.Errorf("the engine asked for %s", address)
		return nil, "", errors.New("no")
	}
	for _, address := range []string{"https://me:word@downloads.example.com/tool.zip", newLinkAddress + "?key=word", "http://downloads.example.com/word", "https://192.168.1.1/word"} {
		if _, err := RunLinks(LinksFlags{Args: []string{"look", address}}); err == nil || err.Code != envelope.ErrManifestValidationError || strings.Contains(err.Message, "word") {
			t.Errorf("%s: %+v", address, err)
		}
	}
	if after := b.content(); !maps.Equal(before, after) {
		t.Errorf("a look changed the computer: %q", after)
	}
}

// A stop in the middle of a look leaves a program of a stranger in the unpack folder.
func TestALookDeletesWhatAStoppedOneLeft(t *testing.T) {
	newLinkBox(t, "windows")
	fetch := fetchNewLinkFn
	t.Cleanup(func() { fetchNewLinkFn = fetch })
	left, err := bundle.LookFolder()
	if err != nil {
		t.Fatal(err)
	}
	// No process has this number.
	stopped := strings.Replace(left, bundle.LookPrefix, bundle.LookPrefix+"99999999", 1)
	if err := os.Rename(left, stopped); err != nil {
		t.Fatal(err)
	}
	fetchNewLinkFn = func(string) (*os.File, string, error) { return nil, "", errors.New("no network") }
	if _, err := RunLinks(LinksFlags{Args: []string{"look", newLinkAddress}}); err == nil {
		t.Fatal("the look had a network")
	}
	there(t, false, stopped)
}

func TestAnAddedLinkIsInstalledAndCanBeUndone(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.stopped("begun")
	var got manifest.App
	fetchLinkFn = func(d *manifest.Download) (*os.File, error) {
		b.fetched = append(b.fetched, d.URL+" "+d.SHA256)
		return os.CreateTemp(t.TempDir(), "")
	}
	run := ""
	unpackLinkFn = func(app manifest.App, _ *os.File, id string) (string, error) {
		got, run = app, id
		b.load() // the stopped one is ended now
		return "Its folder is " + b.ran(id, app.ID) + ".", nil
	}
	flags := newLinkFlags("tool")
	data, err := RunLinks(flags)
	if err != nil {
		t.Fatal(err)
	}
	result := data.(*LinksResult)
	if len(result.Apps) != 1 || result.Apps[0].ID != "tool" || result.Apps[0].Number != 2 || !strings.HasPrefix(result.Apps[0].Message, `Installed from "downloads.example.com". Its folder is`) {
		t.Errorf("the answer: %+v", result.Apps)
	}
	if len(warningsOf(result.Warnings, "linked_app_unfinished")) != 1 {
		t.Errorf("the answer is silent about the stopped one: %+v", result.Warnings)
	}
	want := manifest.Download{URL: flags.Args[1], SHA256: sumOf("tool"), Kind: "zip", Version: "unknown", Program: "Tool.exe"}
	if got.ID != "tool" || got.DisplayName != "The tool" || got.Page() != flags.Page || *got.Download != want {
		t.Errorf("installed %+v with %+v", got, got.Download)
	}
	if want := []string{flags.Args[1] + " " + sumOf("tool")}; !slices.Equal(b.fetched, want) {
		t.Errorf("asked for %q, want %q", b.fetched, want)
	}

	// The ID and the file are taken until the app goes.
	other := newLinkFlags("tool")
	other.SHA256 = sumOf("other")
	for name, flags := range map[string]LinksFlags{"present": newLinkFlags("tool"), "unclear": other} {
		before := b.content()
		if _, err := RunLinks(flags); err == nil || err.Code != envelope.ErrInstallFailed || reasonIn(err) != name {
			t.Errorf("%s: %+v", name, err)
		}
		if len(b.fetched) != 1 || !maps.Equal(before, b.content()) {
			t.Errorf("%s: asked for %q, or changed something", name, b.fetched)
		}
	}
	if undone, err := b.rollback(RollbackFlags{RunID: run, Confirm: true}); err != nil || !slices.Equal(undone.said(), []string{"tool removed"}) {
		t.Errorf("the undo: %+v, %v", undone, err)
	}
	if _, err := RunLinks(newLinkFlags("tool")); err != nil {
		t.Errorf("after the removal: %+v", err)
	}
}

func TestAnAddedLinkNeedsEveryValueAndAPublicAddress(t *testing.T) {
	b := newLinkBox(t, "windows")
	before := b.empty()
	for name, change := range map[string]func(*LinksFlags){
		"--id":        func(f *LinksFlags) { f.ID = "" },
		"--name":      func(f *LinksFlags) { f.Name = "" },
		"--sha256":    func(f *LinksFlags) { f.SHA256 = "" },
		"--program":   func(f *LinksFlags) { f.Program = "" },
		"--page":      func(f *LinksFlags) { f.Page = "" },
		"--signer":    func(f *LinksFlags) { f.Signer = nil },
		"--id has":    func(f *LinksFlags) { f.ID = "a,b" },
		"--name has":  func(f *LinksFlags) { f.Name = "tool\u202e" },
		"--page is":   func(f *LinksFlags) { f.Page = "https://me:word@www.example.com/" },
		"has a login": func(f *LinksFlags) { f.Args[1] = "https://me:word@downloads.example.com/tool.zip" },
		"? or #":      func(f *LinksFlags) { f.Args[1] += "?key=word" },
		"checksum":    func(f *LinksFlags) { f.SHA256 = "0a" },
		"one .exe":    func(f *LinksFlags) { f.Program = `..\Tool.exe` },
	} {
		flags := newLinkFlags("tool")
		change(&flags)
		if _, err := RunLinks(flags); err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, name) || strings.Contains(err.Message, "word") {
			t.Errorf("%s: %+v", name, err)
		}
	}
	flags := newLinkFlags("tool")
	flags.Args[0] = "look" // and it takes no name
	if _, err := RunLinks(flags); err == nil || err.Code != envelope.ErrManifestValidationError {
		t.Errorf("a look with a name: %+v", err)
	}
	if after := b.content(); len(b.fetched) != 0 || !maps.Equal(before, after) {
		t.Errorf("asked for %q, the computer has %q", b.fetched, after)
	}

	fetchLinkFn = func(*manifest.Download) (*os.File, error) {
		return nil, &applinks.Failure{Reason: applinks.ReasonOtherFile, Message: "It is another file."}
	}
	if _, err := RunLinks(newLinkFlags("tool")); err == nil || err.Code != envelope.ErrInstallFailed || reasonIn(err) != applinks.ReasonOtherFile {
		t.Errorf("another file than at the look: %+v", err)
	}
}

func TestTheAnswerOfAPersonIsInTheList(t *testing.T) {
	b := newLinkBox(t, "windows")
	b.install("tool", sumOf("tool"))
	if list, err := b.run(); err != nil || list.Apps[0].Started != "" || !strings.Contains(list.Apps[0].Message, "endstate links answer 1 yes") {
		t.Errorf("before the answer: %+v, %v", list, err)
	}
	for _, answer := range []string{"yes", "no"} {
		if result, err := b.run("answer", "1", answer); err != nil || result.Apps[0].Started != answer {
			t.Errorf("%s: %+v, %v", answer, result, err)
		}
		if list, err := b.run(); err != nil || list.Apps[0].Started != answer {
			t.Errorf("the list after %s: %+v, %v", answer, list, err)
		}
	}
	if _, err := b.run("answer", "2", "yes"); err == nil || err.Code != envelope.ErrNotFound {
		t.Errorf("another number: %+v", err)
	}
}
