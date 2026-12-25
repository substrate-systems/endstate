// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
)

// lineComputer has the programs that a printed line calls. sudo passes no variable on, as the
// real one does by default, and each engine writes down how it was called.
type lineComputer struct{ folder, called string }

func newLineComputer(t *testing.T) *lineComputer {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the lines are for a Linux shell")
	}
	folder := t.TempDir()
	c := &lineComputer{folder, filepath.Join(folder, "called")}
	program := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/bash\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	engine := "printf '%s\\n' \"$ENDSTATE_ROOT\" \"$0\" \"$@\" > " + shellWord(c.called)
	program(filepath.Join(folder, "bin", "sudo"), `exec env -u ENDSTATE_ROOT "$@"`)
	program(filepath.Join(folder, "bin", "rpmkeys"), `[ "$1" = --import ] && [ -f "$2" ] && cp "$2" `+shellWord(filepath.Join(folder, "imported")))
	program(filepath.Join(folder, "archive", "endstate"), engine)
	program(filepath.Join(folder, "packaged", "endstate-engine"), engine)
	program(filepath.Join(folder, "it's a home", "endstate"), engine)
	// The download is an archive with the same form as the release.
	program(filepath.Join(folder, "bin", "curl"),
		`[ "$*" = "-fL https://github.com/substrate-systems/endstate/releases/latest/download/endstate-linux-`+runtime.GOARCH+`.tar.gz" ] || exit 22
tar -cz -C `+shellWord(filepath.Join(folder, "archive"))+` .`)
	before, trusts := installedEngines, administratorTrusts
	t.Cleanup(func() { installedEngines, administratorTrusts = before, trusts })
	installedEngines = []administratorEngine{
		{filepath.Join(folder, "packaged", "endstate-engine"), filepath.Join(folder, "packaged", "catalogue")},
		{filepath.Join(folder, "opt", "endstate"), filepath.Join(folder, "opt")},
	}
	administratorTrusts = func(administratorEngine) bool { return false }
	return c
}

// run types the line exactly as printed. It gives the catalogue, the engine and its words.
func (c *lineComputer) run(t *testing.T, line string) (root, program string, words []string) {
	t.Helper()
	_ = os.Remove(c.called)
	shell := exec.Command("bash", "-c", line)
	shell.Env = append(os.Environ(), "PATH="+filepath.Join(c.folder, "bin")+":"+os.Getenv("PATH"), "ENDSTATE_ROOT=/a/home/folder")
	if out, err := shell.CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v: %s", line, err, out)
	}
	called, err := os.ReadFile(c.called)
	if err != nil {
		t.Fatalf("%s\ncalled no engine: %v", line, err)
	}
	all := strings.Split(strings.TrimSuffix(string(called), "\n"), "\n")
	return all[0], all[1], all[2:]
}

func TestNativeLineRunsForEachInstallation(t *testing.T) {
	for name, tc := range map[string]struct {
		trusted func(c *lineComputer, e administratorEngine) bool
		want    func(c *lineComputer) administratorEngine
		copies  bool
	}{
		"the rpm or the deb": {
			func(_ *lineComputer, e administratorEngine) bool { return e == installedEngines[0] },
			func(*lineComputer) administratorEngine { return installedEngines[0] }, false},
		"a copy for the administrator": {
			func(_ *lineComputer, e administratorEngine) bool { return e == installedEngines[1] },
			func(*lineComputer) administratorEngine { return installedEngines[1] }, false},
		"only a home folder": {
			func(*lineComputer, administratorEngine) bool { return false },
			func(*lineComputer) administratorEngine { return installedEngines[1] }, true},
	} {
		t.Run(name, func(t *testing.T) {
			c := newLineComputer(t)
			administratorTrusts = func(e administratorEngine) bool { return tc.trusted(c, e) }
			if !tc.copies { // the engine of this installation is there already
				if err := os.CopyFS(filepath.Join(c.folder, "opt"), os.DirFS(filepath.Join(c.folder, "archive"))); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{
				{"--ref", "fixture-one,fixture-two", "--dry-run"},
				{"--ref", "fixture-one,fixture-two", "--approve", "0a1b"},
				{"--run-id", "native-20260102-030405-006-0a1b2c3d", "--dry-run"},
			} {
				line, copies := nativeLine(args...)
				root, program, words := c.run(t, line)
				want := tc.want(c)
				if copies != tc.copies || root != want.root || program != want.program || !slices.Equal(words, append([]string{"native"}, args...)) {
					t.Errorf("%s\ncopies %v, root %q, program %q, words %q", line, copies, root, program, words)
				}
				if strings.Contains(line, "\n") {
					t.Errorf("more than one line: %q", line)
				}
			}
		})
	}
}

// A person can unpack Endstate in any folder of the administrator.
func TestNativeLineQuotesTheFolder(t *testing.T) {
	c := newLineComputer(t)
	home := administratorEngine{filepath.Join(c.folder, "it's a home", "endstate"), filepath.Join(c.folder, "it's a home")}
	installedEngines = []administratorEngine{home}
	administratorTrusts = func(e administratorEngine) bool { return e == home }
	line, _ := nativeLine("--ref", "fixture", "--dry-run")
	if root, program, _ := c.run(t, line); root != home.root || program != home.program {
		t.Errorf("%s\nroot %q, program %q", line, root, program)
	}
}

// The first line names every chosen package that native accepts, and it is the end of the
// message, so a person can copy it from there.
func TestPlanGivesOneLineForAllSystemPackages(t *testing.T) {
	root := writeOutcomeCatalogue(t, "")
	for id, class := range map[string]string{"second": "exact", "partial": "lossy"} {
		writeRepoFile(t, root, "modules/apps/fixture-"+id+"/module.jsonc", `{"id":"apps.fixture-`+id+`","displayName":"`+id+`","sensitivity":"none",
  "matches":{"winget":["Example.`+id+`"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"`+class+`","note":"A note about it.","install":{"driver":"packagekit","ref":"fixture-`+id+`"}}}}`)
	}
	newComputer(t, "linux")
	c := newLineComputer(t)
	administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
	hostReleaseFn = func() (distro.Release, error) {
		return distro.Release{ID: "fixture-os", Version: "1", Manager: distro.DNF}, nil
	}
	packagekitResolveFn = func(_ context.Context, asked []packagekit.Request) (out []packagekit.Resolution, _ error) {
		for _, r := range asked {
			out = append(out, packagekit.Resolution{Request: r, Status: packagekit.Available})
		}
		return out, nil
	}
	plan := runTargetPlan(t, PlanFlags{
		Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+strings.Join([]string{fixtureApp("Native"), fixtureApp("second"), fixtureApp("partial")}, ",")+`]}`),
		Choices:  writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Example.partial":{"allowLossy":true}}}`),
	})
	for _, id := range []string{"native", "second"} {
		message := plan.row(id).Message
		at := strings.Index(message, "sudo ")
		if at < 0 {
			t.Fatalf("%s has no line: %q", id, message)
		}
		_, _, words := c.run(t, message[at:])
		if want := []string{"native", "--ref", "fixture-native,fixture-second", "--dry-run"}; !slices.Equal(words, want) {
			t.Errorf("%s: %q, want %q", id, words, want)
		}
	}
	if message := plan.row("second").Message; !strings.HasPrefix(message, "A note about it. The administrator") {
		t.Errorf("the note: %q", message)
	}
	// native takes no lossy mapping, so a line for it would only fail.
	if message := plan.row("partial").Message; strings.Contains(message, "sudo") || !strings.Contains(message, "Install fixture-partial with") {
		t.Errorf("a package that native refuses: %q", message)
	}
}

func TestNativeAnswerEndsWithTheNextLine(t *testing.T) {
	c := newLineComputer(t)
	install := native.Effect{NEVRA: "editor-2.1-3.x86_64", Action: "Install", Reason: "User", Repository: "main"}
	library := native.Effect{NEVRA: "editor-lib-2.1-3.noarch", Action: "Install", Reason: "Dependency", Repository: "main"}
	undo, _ := nativeLine("--run-id", "native-1", "--dry-run")
	installed := nativeAnswer{nativeResult: nativeResult{StateRunID: "native-1", Status: "installed", Effects: []native.Effect{install, library}}, NextCommand: undo}
	text := installed.String()
	if !strings.Contains(text, "Installed as native-1:\n  editor-2.1-3.x86_64, from main\n  editor-lib-2.1-3.noarch, which the others need, from main\n") {
		t.Errorf("the packages: %s", text)
	}
	lines := strings.Split(text, "\n")
	if _, _, words := c.run(t, lines[len(lines)-1]); !slices.Equal(words, []string{"native", "--run-id", "native-1", "--dry-run"}) {
		t.Errorf("the last line gives %q", words)
	}
	if text := (nativeAnswer{nativeResult: nativeResult{Status: "undone", Undo: true}}).String(); strings.Contains(text, "sudo") {
		t.Errorf("nothing is left to do: %s", text)
	}
	data, err := json.Marshal(installed)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil || fields["nextCommand"] != undo || fields["stateRunId"] != "native-1" {
		t.Errorf("JSON: %s", data)
	}
}

// The administrator's preview gives the approval. An ordinary user's one gives that preview.
func TestNativeApprovalLine(t *testing.T) {
	c := newLineComputer(t)
	before := administratorFn
	t.Cleanup(func() { administratorFn = before })
	key := filepath.Join(c.folder, "the key")
	if err := os.WriteFile(key, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := []string{"--ref", "fixture-one,fixture-two"}
	for name, tc := range map[string]struct {
		administrator bool
		key           string
		want          []string
	}{
		"administrator":              {true, "", []string{"--approve", "0a1b"}},
		"administrator, without key": {true, key, []string{"--approve", "0a1b"}},
		"another user":               {false, key, []string{"--dry-run"}},
	} {
		t.Run(name, func(t *testing.T) {
			administratorFn = func() bool { return tc.administrator }
			_ = os.Remove(filepath.Join(c.folder, "imported"))
			line := nativeApproval(request, "0a1b", tc.key)
			if _, _, words := c.run(t, line); !slices.Equal(words, slices.Concat([]string{"native"}, request, tc.want)) {
				t.Errorf("%s\nwords %q", line, words)
			}
			_, err := os.Stat(filepath.Join(c.folder, "imported"))
			if imported := err == nil; imported != (tc.administrator && tc.key != "") {
				t.Errorf("%s\nadded the key: %v", line, imported)
			}
			answer := nativeAnswer{nativeResult: nativeResult{Status: "preview"}, NextCommand: line, key: tc.key}
			if text := answer.String(); !strings.HasSuffix(text, "\n\n  "+line) ||
				strings.Contains(text, "has no key") != (tc.administrator && tc.key != "") {
				t.Errorf("text: %s", text)
			}
		})
	}
}

// Without a catalogue of the administrator, native says how to get one and not only that it is missing.
func TestNativeWithoutACatalogueSaysWhatToType(t *testing.T) {
	if release, err := distro.New().Release(); err != nil || (release.Manager != distro.DNF && release.Manager != distro.APT) {
		t.Skip("native changes need dnf or apt")
	}
	c := newLineComputer(t)
	ownPackageManagerLock(t)
	before := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = before })
	resolveRepoRootFn = func() string { return "" }
	_, err := RunNative("fixture", "", "", true)
	if err == nil {
		t.Fatal("no error")
	}
	at := strings.Index(err.Remediation, "sudo ")
	if at < 0 {
		t.Fatalf("no line: %+v", err)
	}
	if _, _, words := c.run(t, err.Remediation[at:]); !slices.Equal(words, []string{"native", "--ref", "fixture", "--dry-run"}) {
		t.Errorf("words %q", words)
	}
}
