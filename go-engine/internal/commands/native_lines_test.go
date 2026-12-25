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
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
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
	for name, trusted := range map[string]int{"the rpm or the deb": 0, "a copy for the administrator": 1} {
		t.Run(name, func(t *testing.T) {
			c := newLineComputer(t)
			want := installedEngines[trusted]
			administratorTrusts = func(e administratorEngine) bool { return e == want }
			if err := os.CopyFS(filepath.Join(c.folder, "opt"), os.DirFS(filepath.Join(c.folder, "archive"))); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{
				{"--ref", "fixture-one,fixture-two", "--dry-run"},
				{"--ref", "fixture-one,fixture-two", "--approve", "0a1b"},
				{"--run-id", "native-20260102-030405-006-0a1b2c3d", "--dry-run"},
			} {
				line := nativeLine(args...)
				root, program, words := c.run(t, line)
				if root != want.root || program != want.program || !slices.Equal(words, append([]string{"native"}, args...)) {
					t.Errorf("%s\nroot %q, program %q, words %q", line, root, program, words)
				}
				if strings.Contains(line, "\n") {
					t.Errorf("more than one line: %q", line)
				}
			}
		})
	}
}

// With an engine in a home folder only, there is nothing safe to type as the administrator.
// The person reads where the steps are, and no text has a download in it.
func TestAHomeFolderGivesNoLineForTheAdministrator(t *testing.T) {
	newLineComputer(t)
	administratorTrusts = func(administratorEngine) bool { return false }
	before := administratorFn
	t.Cleanup(func() { administratorFn = before })
	administratorFn = func() bool { return false }
	request := []string{"--ref", "fixture", "--dry-run"}
	next := nativeApproval(request[:2], "0a1b", missingKeys{})
	if line := nativeLine(request...); line != "" || next != "" {
		t.Errorf("a line that nobody can type: %q, %q", line, next)
	}
	preview := nativeAnswer{nativeResult: nativeResult{Status: "preview"}, NextCommand: next}
	for _, text := range []string{nativeRemediation(request[:2]), preview.String()} {
		if !strings.Contains(text, "#system-packages-on-linux") || strings.Contains(text, "sudo") || strings.Contains(text, "curl") {
			t.Errorf("the text: %s", text)
		}
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "..", "readme.md"))
	if err != nil || !strings.Contains(strings.ReplaceAll(string(readme), "\r\n", "\n"), "\n### System packages on Linux\n") {
		t.Errorf("the readme has no section for that link: %v", err)
	}
}

// A person can unpack Endstate in any folder of the administrator.
func TestNativeLineQuotesTheFolder(t *testing.T) {
	c := newLineComputer(t)
	home := administratorEngine{filepath.Join(c.folder, "it's a home", "endstate"), filepath.Join(c.folder, "it's a home")}
	installedEngines = []administratorEngine{home}
	administratorTrusts = func(e administratorEngine) bool { return e == home }
	line := nativeLine("--ref", "fixture", "--dry-run")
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
	administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
	install := native.Effect{NEVRA: "editor-2.1-3.x86_64", Action: "Install", Reason: "User", Repository: "main"}
	library := native.Effect{NEVRA: "editor-lib-2.1-3.noarch", Action: "Install", Reason: "Dependency", Repository: "main"}
	undo := nativeLine("--run-id", "native-1", "--dry-run")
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
	administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
	before := administratorFn
	t.Cleanup(func() { administratorFn = before })
	key := filepath.Join(c.folder, "the key")
	if err := os.WriteFile(key, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := []string{"--ref", "fixture-one,fixture-two"}
	approve, preview := []string{"--approve", "0a1b"}, []string{"--dry-run"}
	for name, tc := range map[string]struct {
		administrator bool
		keys          missingKeys
		want          []string // nil means no line
		says          string
	}{
		"administrator":                       {true, missingKeys{}, approve, "To install them, type:"},
		"a key that the distribution brought": {true, missingKeys{[]string{"0123abcd"}, key}, approve, "does not have: 0123abcd.\n"},
		"a key that nobody brought":           {true, missingKeys{[]string{"0123abcd"}, ""}, nil, "does not have: 0123abcd.\n"},
		"another user":                        {false, missingKeys{[]string{"0123abcd"}, key}, preview, "make the preview as the administrator"},
	} {
		t.Run(name, func(t *testing.T) {
			administratorFn = func() bool { return tc.administrator }
			_ = os.Remove(filepath.Join(c.folder, "imported"))
			line := nativeApproval(request, "0a1b", tc.keys)
			answer := nativeAnswer{nativeResult: nativeResult{Status: "preview"}, NextCommand: line, MissingKeys: tc.keys.ids}
			if text := answer.String(); !strings.Contains(text, tc.says) || line != "" && !strings.HasSuffix(text, "\n\n  "+line) {
				t.Errorf("text: %s", text)
			}
			if tc.want == nil {
				if line != "" {
					t.Errorf("a line that DNF5 would refuse: %s", line)
				}
				return
			}
			if _, _, words := c.run(t, line); !slices.Equal(words, slices.Concat([]string{"native"}, request, tc.want)) {
				t.Errorf("%s\nwords %q", line, words)
			}
			_, err := os.Stat(filepath.Join(c.folder, "imported"))
			if imported := err == nil; imported != (tc.administrator && tc.keys.file != "") {
				t.Errorf("%s\nadded the key: %v", line, imported)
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
	administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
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

// The update comes before the preview, in one line. Without an engine of the administrator
// the person gets the update and where the steps for a copy are.
func TestNativeSaysToUpdateFirst(t *testing.T) {
	c := newLineComputer(t)
	updates := filepath.Join(c.folder, "updates")
	for _, manager := range []string{"dnf", "apt"} {
		body := "#!/bin/bash\necho " + manager + " \"$@\" >> " + shellWord(updates) + "\n"
		if err := os.WriteFile(filepath.Join(c.folder, "bin", manager), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	request := []string{"--ref", "fixture-one,fixture-two"}
	older := &native.UpdateFirst{Packages: []string{"library", "libstdc++6"}}
	for name, tc := range map[string]struct {
		manager distro.Manager
		needs   *native.UpdateFirst
		want    string
	}{
		"dnf": {distro.DNF, older, "dnf upgrade --refresh\n"},
		// apt upgrade holds back what a distribution gives out in steps, so it could not help.
		"apt":          {distro.APT, older, "apt update\napt install --only-upgrade library libstdc++6\n"},
		"apt, no list": {distro.APT, &native.UpdateFirst{Missing: []string{"netbird"}}, "apt update\n"},
	} {
		t.Run(name, func(t *testing.T) {
			administratorTrusts = func(administratorEngine) bool { return false }
			alone := nativeUpdateFirst(tc.manager, tc.needs, request)
			if !strings.HasSuffix(alone, administratorCopy) || strings.Contains(alone, "ENDSTATE_ROOT") {
				t.Errorf("without a copy of the administrator: %s", alone)
			}
			administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
			text := nativeUpdateFirst(tc.manager, tc.needs, request)
			_ = os.Remove(updates)
			_, _, words := c.run(t, text[strings.Index(text, "sudo "):])
			if !slices.Equal(words, slices.Concat([]string{"native"}, request, []string{"--dry-run"})) {
				t.Errorf("%s\nwords %q", text, words)
			}
			if did, _ := os.ReadFile(updates); string(did) != tc.want {
				t.Errorf("%s\nupdated with %q", text, did)
			}
		})
	}
}

// A package that no repository has is a final answer. It names the ref, and the other packages
// keep their line. Nobody is asked for the same line again.
func TestNativeLeavesOutWhatNoRepositoryHas(t *testing.T) {
	c := newLineComputer(t)
	administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
	names := func(ref string) []string { return map[string][]string{"moby-engine": {"docker.io", "docker-cli"}}[ref] }
	for name, tc := range map[string]struct {
		refs, missing, says string
		left                string // the refs of the line, or empty without one
	}{
		"one of three":      {"build-essential,moby-engine,netbird", "netbird", "No repository of this system has netbird", "build-essential,moby-engine"},
		"with another name": {"build-essential,moby-engine", "docker-cli", "No repository of this system has docker-cli (for moby-engine)", "build-essential"},
		"all of them":       {"netbird,tailscale", "netbird tailscale", "No repository of this system has netbird, tailscale", ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := nativeNotFound(envelope.ErrInstallFailed, &native.NotFound{Packages: strings.Fields(tc.missing)}, tc.refs, func(ref string) []string {
				if n := names(ref); n != nil {
					return n
				}
				return []string{ref}
			})
			if !strings.Contains(err.Message, tc.says) {
				t.Errorf("message: %s", err.Message)
			}
			at := strings.Index(err.Remediation, "sudo ")
			if tc.left == "" {
				if at >= 0 {
					t.Errorf("a line that cannot help: %s", err.Remediation)
				}
				return
			}
			if at < 0 {
				t.Fatalf("no line: %s", err.Remediation)
			}
			if _, _, words := c.run(t, err.Remediation[at:]); !slices.Equal(words, []string{"native", "--ref", tc.left, "--dry-run"}) {
				t.Errorf("words %q", words)
			}
		})
	}
}
