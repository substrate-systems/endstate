// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const toolAddress = "https://downloads.example.com/tool.zip"

// examine looks into an archive, and says whether the look left something.
func (b *box) examine(program string, entries ...entry) (*Found, error) {
	b.t.Helper()
	place := b.t.TempDir()
	found, err := b.Examine(archiveOf(b.t, entries...), toolAddress, program, func() (string, error) { return os.MkdirTemp(place, "") })
	if left, readErr := os.ReadDir(place); readErr != nil || len(left) != 0 {
		b.t.Errorf("the look at %q left %v, %v", program, left, readErr)
	}
	return found, err
}

func TestALookNamesTheProgramsAndChangesNothing(t *testing.T) {
	b := newBox(t)
	before := b.files()
	more := append(slices.Clone(good), entry{name: "B.EXE", text: programOf("two", 0)}, entry{name: "strange\u202e.exe", text: programOf("three", 0)})
	b.signature = func(*os.File, string) Signature { t.Error("a signature was checked"); return Signature{} }
	found, err := b.examine("", more...)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"B.EXE", "tool/Tool.exe"}; !slices.Equal(found.Programs, want) || found.Host != "downloads.example.com" {
		t.Errorf("found %+v, want the programs %q", found, want)
	}
	if found.Signature != "" || found.Signer != nil || found.Program != "" {
		t.Errorf("nobody asked for a program: %+v", found)
	}
	if found, err := b.examine("", entry{name: "read me.txt", text: "hello"}); err != nil || found.Programs == nil || len(found.Programs) != 0 || !strings.Contains(found.Message, "no program") {
		t.Errorf("without a program: %+v, %v", found, err)
	}
	if after := b.files(); !maps.Equal(before, after) {
		t.Errorf("the look changed the computer: %q", after)
	}
}

func TestALookGivesThePublisherOfOneProgram(t *testing.T) {
	works, none := "Example Works", ""
	for name, test := range map[string]struct {
		signed Signature
		state  string
		signer *string
		says   string
	}{
		"signed":             {Signature{State: Signed, Name: works}, Signed, &works, `"Example Works" signed it`},
		"not signed":         {Signature{State: NotSigned}, NotSigned, &none, "it is not signed"},
		"a broken signature": {Signature{State: Invalid, Cause: errors.New("it does not fit")}, Invalid, nil, "Windows refuses the signature"},
		"no answer":          {Signature{State: NotChecked, Cause: errors.New("no answer")}, NotChecked, nil, "Not checked"},
		"no name":            {Signature{State: Signed}, NotChecked, nil, "cannot read whose it is"},
	} {
		b := newBox(t)
		b.signature = func(file *os.File, signer string) Signature {
			if signer != "" {
				t.Errorf("%s: the look expects the publisher %q", name, signer)
			}
			if data, err := io.ReadAll(io.NewSectionReader(file, 0, 1<<20)); err != nil || string(data) != programOf("one", 0) {
				t.Errorf("%s: the look checks another file, %v", name, err)
			}
			if err := b.marked(file.Name()); err != nil {
				t.Errorf("%s: the program has no mark: %v", name, err)
			}
			return test.signed
		}
		found, err := b.examine("tool/Tool.exe", good...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if found.Program != "tool/Tool.exe" || found.Signature != test.state || !strings.Contains(found.Message, test.says) || strings.Contains(found.Message, "The setup") {
			t.Errorf("%s: %+v", name, found)
		}
		if (found.Signer == nil) != (test.signer == nil) || found.Signer != nil && *found.Signer != *test.signer {
			t.Errorf("%s: the signer is %v", name, found.Signer)
		}
	}
}

func TestALookRefusesWhatAnInstallationRefuses(t *testing.T) {
	b := newBox(t)
	for name, test := range map[string]struct {
		program string
		entries []entry
		reason  string
	}{
		"a name that leads out":      {"", append(slices.Clone(good), entry{name: "../out.exe", text: "x"}), ReasonArchive},
		"another program":            {"tool/Other.exe", good, ReasonArchive},
		"a library":                  {"tool/lib/help.dll", good, ReasonArchive},
		"no program for Windows":     {"Tool.exe", []entry{{name: "Tool.exe", text: "text"}}, ReasonArchive},
		"no program for the request": {"Tool.exe", []entry{{name: "read me.txt", text: "text"}}, ReasonArchive},
	} {
		if found, err := b.examine(test.program, test.entries...); reasonOf(err) != test.reason {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
	b.mark = func(string, string) error { return errors.New("no room for it") }
	if _, err := b.examine("tool/Tool.exe", good...); reasonOf(err) != ReasonNoMark {
		t.Errorf("a program without a mark: %v", err)
	}
	b.free = func(string) (uint64, error) { return 1, nil }
	if _, err := b.examine("tool/Tool.exe", good...); reasonOf(err) != ReasonNoSpace {
		t.Errorf("a full disk: %v", err)
	}
}

// Nobody has a checksum yet, and then nothing may compare one.
func TestANewDownloadComesWithItsChecksum(t *testing.T) {
	n := newNetwork(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) })
	file, sum, err := n.download(&manifest.Download{URL: toolAddress})
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(file); err != nil || string(text) != content {
		t.Errorf("read %q, %v", text, err)
	}
	file.Close()
	if want := sha256.Sum256([]byte(content)); sum != hex.EncodeToString(want[:]) {
		t.Errorf("the checksum is %s", sum)
	}
	n.empty(t)
	if _, err := n.fetch(&manifest.Download{URL: toolAddress}); reasonOf(err) != ReasonOtherFile {
		t.Errorf("an app without a checksum came: %v", err)
	}
	for _, address := range []string{"https://user:word@downloads.example.com/tool.zip", toolAddress + "?key=word"} {
		if _, _, err := n.download(&manifest.Download{URL: address}); reasonOf(err) != ReasonNotPublic || strings.Contains(err.Error(), "word") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestTheAnswerIsWrittenDownAndCanChange(t *testing.T) {
	b := newBox(t)
	text, err := b.Install(tool, archiveOf(t, good...))
	if err != nil || !strings.Contains(text, "endstate links answer 1 yes") {
		t.Fatalf("%q, %v", text, err)
	}
	for _, started := range []bool{true, false, true} {
		want := map[bool]string{true: StartedYes, false: StartedNo}[started]
		app, err := b.Answer(1, started)
		if err != nil || app.Started != want || app.Status != StepInstalled || strings.Contains(app.Message, "links answer") {
			t.Errorf("%v: %+v, %v", started, app, err)
		}
		if got := b.installed()[0].Started; got != want {
			t.Errorf("%v: the record has %q", started, got)
		}
	}
	if _, err := b.Answer(2, true); reasonOf(err) != ReasonNoSuchNumber {
		t.Errorf("another number: %v", err)
	}
	if err := os.WriteFile(filepath.Join(b.place(), "tool", "Tool.exe"), []byte("another"), 0o600); err != nil {
		t.Fatal(err)
	}
	if app, err := b.Answer(1, true); err != nil || app.Status != "changed" || strings.Contains(app.Message, "the next save has its link") {
		t.Errorf("a changed app: %+v, %v", app, err)
	}
	if _, err := b.Remove(1, running(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Answer(1, true); reasonOf(err) != ReasonNotInstalled {
		t.Errorf("a removed app: %v", err)
	}
}
