// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// checkedSource splits a recorded check into the installable that it evaluates
// and the requests that its expression holds.
func checkedSource(t *testing.T, args []string) (string, []availabilityRequest) {
	t.Helper()
	line := strings.Join(args, " ")
	if args[0] != "eval" || strings.Contains(line, "--impure") || strings.Contains(line, "currentSystem") {
		t.Fatalf("the check is not a pure evaluation: %q", args)
	}
	for _, option := range []string{"--option pure-eval true", "--no-write-lock-file"} {
		if !strings.Contains(line, option) {
			t.Fatalf("the check lacks %q: %q", option, args)
		}
	}
	expr := args[slices.Index(args, "--apply")+1]
	start, end := strings.Index(expr, `fromJSON "`)+len(`fromJSON "`), strings.Index(expr, `";`)
	unescaped := strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\${`, "${").Replace(expr[start:end])
	var reqs []availabilityRequest
	if err := json.Unmarshal([]byte(unescaped), &reqs); err != nil {
		t.Fatalf("embedded request is not JSON after Nix unescaping: %v\n%s", err, expr[start:end])
	}
	return args[len(args)-1], reqs
}

// The filter must cost one evaluation for each source and map answers back to
// package references, because an app ID can be shared; null means available.
func TestUnavailable_OneEvaluationForEachSource(t *testing.T) {
	checked := map[string][]availabilityRequest{}
	var order []string
	b := &Backend{Pin: "github:NixOS/nixpkgs/abc", Run: func(args ...string) ([]byte, []byte, int, error) {
		source, reqs := checkedSource(t, args)
		checked[source] = reqs
		order = append(order, source)
		if source == "nixpkgs#." {
			return []byte(`{"nixpkgs#nosuchpkg^bin":"not_found"}`), nil, 0, nil
		}
		return []byte(`{"ripgrep":null,"vscode":"unfree"}`), nil, 0, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{
		{ID: "code", Ref: "nixpkgs#nosuchpkg^bin"},
		{ID: "rg", Ref: "ripgrep"},
		{ID: "code", Ref: "vscode"},
		{ID: "store", Ref: "/nix/store/abc-foo"},
	})
	if err != nil {
		t.Fatalf("Unavailable: %v", err)
	}
	if want := map[string]string{"vscode": "unfree", "nixpkgs#nosuchpkg^bin": "not_found"}; !reflect.DeepEqual(reasonsOf(got), want) {
		t.Errorf("unavailable = %v, want %v", got, want)
	}
	want := map[string][]availabilityRequest{
		"github:NixOS/nixpkgs/abc#.": {{Ref: "ripgrep", Attr: "ripgrep"}, {Ref: "vscode", Attr: "vscode"}},
		"nixpkgs#.":                  {{Ref: "nixpkgs#nosuchpkg^bin", Attr: "nosuchpkg"}},
	}
	if len(order) != 2 || !reflect.DeepEqual(checked, want) {
		t.Errorf("checked sources = %+v (%q), want %+v (store paths are not checked)", checked, order, want)
	}
}

// fakeNix answers the commands of the check for sources and packages that fail.
type fakeNix struct {
	unreadable []string // sources that Nix cannot read
	failing    []string // attributes whose evaluation ends the command
	stopped    bool     // Nix cannot open its store
	calls      [][]string
}

func (f *fakeNix) run(t *testing.T) Runner {
	fail := func(text string) ([]byte, []byte, int, error) { return nil, []byte("error: " + text), 1, nil }
	return func(args ...string) ([]byte, []byte, int, error) {
		f.calls = append(f.calls, args)
		ref := args[len(args)-1]
		source, attr, _ := strings.Cut(strings.TrimSuffix(ref, "^bin"), "#")
		switch {
		case f.stopped:
			return fail("cannot open the store")
		case args[0] == "store":
			return nil, nil, 0, nil
		case slices.Contains(f.unreadable, source):
			return fail("unable to download '" + source + "'")
		case args[0] == "flake":
			return []byte("{}"), nil, 0, nil
		case attr == "gone":
			return fail("flake '" + source + "' does not provide attribute 'gone'")
		case slices.Contains(f.failing, attr):
			return fail("evaluation aborted")
		}
		_, reqs := checkedSource(t, args)
		answers := map[string]*string{}
		for _, req := range reqs {
			answers[req.Ref] = nil
			if attr == "." && slices.Contains(f.failing, req.Attr) {
				return fail("evaluation aborted")
			}
		}
		out, err := json.Marshal(answers)
		return out, nil, 0, err
	}
}

// count tells how often the check ran a command, such as "flake metadata".
func (f *fakeNix) count(command string) int {
	n := 0
	for _, args := range f.calls {
		if strings.HasPrefix(strings.Join(args, " "), command) {
			n++
		}
	}
	return n
}

func installables(refs ...string) []realizer.Installable {
	var list []realizer.Installable
	for _, ref := range refs {
		list = append(list, realizer.Installable{ID: ref, Ref: ref})
	}
	return list
}

func reasonsOf(answers map[string]realizer.Unavailability) map[string]string {
	reasons := map[string]string{}
	for ref, answer := range answers {
		reasons[ref] = answer.Reason
	}
	return reasons
}

// A source that cannot be read costs only its own apps, the engine's pin
// included, and each answer names the source and holds what Nix said.
func TestUnavailable_SourceCannotBeRead(t *testing.T) {
	const pin, tools, single = "github:NixOS/nixpkgs/abc", "github:example/tools", "github:example/single"
	refsOf := map[string][]string{
		pin:    {"ripgrep"},
		tools:  {tools + "#demo", tools + "#more"},
		single: {single + "^bin"}, // the default package of the source
	}
	for _, unreadable := range [][]string{{tools}, {pin}, {single}, {pin, tools, single}} {
		nix := &fakeNix{unreadable: unreadable}
		b := &Backend{Pin: pin, Run: nix.run(t)}
		got, err := b.Unavailable(installables(slices.Concat(refsOf[pin], refsOf[tools], refsOf[single])...))
		if err != nil {
			t.Fatalf("Unavailable with %q unreadable: %v", unreadable, err)
		}
		want := 0
		for _, source := range unreadable {
			for _, ref := range refsOf[source] {
				want++
				answer := got[ref]
				if answer.Reason != "source_unreadable" || answer.Source != source || !strings.Contains(answer.Cause, "unable to download '"+source+"'") {
					t.Errorf("answer for %q = %+v, want source_unreadable with its source and cause", ref, answer)
				}
			}
		}
		if len(got) != want {
			t.Errorf("Unavailable with %q unreadable = %+v, want only the apps of these sources", unreadable, got)
		}
	}
}

// When a source answers, a package that ends the shared evaluation costs no
// other app: each is then checked by the reference that the install uses.
func TestUnavailable_PackageCannotBeEvaluated(t *testing.T) {
	const pin, tools = "github:NixOS/nixpkgs/abc", "github:example/tools"
	nix := &fakeNix{failing: []string{"stuck"}}
	b := &Backend{Pin: pin, Run: nix.run(t)}
	got, err := b.Unavailable(installables("ripgrep", "stuck", tools+"#demo^bin", tools+"#stuck", tools+"#gone"))
	if err != nil {
		t.Fatalf("Unavailable: %v", err)
	}
	want := map[string]string{"stuck": "eval_failed", tools + "#stuck": "eval_failed", tools + "#gone": "not_found"}
	if !reflect.DeepEqual(reasonsOf(got), want) {
		t.Errorf("unavailable = %v, want %v", reasonsOf(got), want)
	}
	var alone []string
	for _, args := range nix.calls {
		if ref := args[len(args)-1]; args[0] == "eval" && !strings.HasSuffix(ref, "#.") {
			checkedSource(t, args)
			alone = append(alone, ref)
		}
	}
	if wantAlone := []string{pin + "#ripgrep", pin + "#stuck", tools + "#demo^bin", tools + "#stuck", tools + "#gone"}; !slices.Equal(alone, wantAlone) {
		t.Errorf("checked alone = %q, want %q", alone, wantAlone)
	}
	if n := nix.count("flake metadata"); n != 2 {
		t.Errorf("asked %d times whether a source answers, want once for each source", n)
	}
}

// A check that succeeds asks nothing more, and a default package, which has no
// attribute to look up, is checked by its own reference.
func TestUnavailable_DefaultPackage(t *testing.T) {
	nix := &fakeNix{}
	b := &Backend{Pin: "nixpkgs", Run: nix.run(t)}
	if got, err := b.Unavailable(installables("ripgrep", "/nix/store/abc-foo")); err != nil || len(got) != 0 || len(nix.calls) != 1 {
		t.Fatalf("Unavailable = %v, %v after %q; want one evaluation and no answers", got, err, nix.calls)
	}
	for _, ref := range []string{"github:example/single", "github:example/single#", "github:example/single^bin"} {
		nix.calls = nil
		if got, err := b.Unavailable(installables(ref)); err != nil || len(got) != 0 {
			t.Errorf("Unavailable(%q) = %v, %v; want no answers", ref, got, err)
		}
		if last := nix.calls[len(nix.calls)-1]; last[0] != "eval" || last[len(last)-1] != ref {
			t.Errorf("last call for %q = %q, want its own evaluation", ref, last)
		}
	}
}

// When Nix itself does not work, or its output is no answer, the check says nothing
// about the packages. Apply then realizes the set unfiltered, and the install
// reports the cause.
func TestUnavailable_NixDoesNotWork(t *testing.T) {
	for name, run := range map[string]Runner{
		"store":  (&fakeNix{stopped: true}).run(t),
		"binary": func(...string) ([]byte, []byte, int, error) { return nil, nil, -1, exec.ErrNotFound },
		"output": func(...string) ([]byte, []byte, int, error) { return []byte(`{"priority":5}`), nil, 0, nil },
		"answer": func(...string) ([]byte, []byte, int, error) { return []byte(`{}`), nil, 0, nil },
	} {
		b := &Backend{Pin: "nixpkgs", Run: run}
		if got, err := b.Unavailable(installables("ripgrep", "github:example/tools#demo")); err == nil || got != nil {
			t.Errorf("%s: Unavailable = %v, %v; want an error and no answers", name, got, err)
		}
	}
}

// The native evaluator answers each reason purely, also for a local flake with
// edits that are not committed, and leaves no lock file behind. It tells a source
// that it cannot read from one whose package ends the evaluation.
func TestUnavailable_NativeNix(t *testing.T) {
	for _, tool := range []string{"nix", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	work := t.TempDir()
	t.Cleanup(func() { // Nix makes its store read-only.
		_ = filepath.WalkDir(work, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				return os.Chmod(path, 0o700)
			}
			return nil
		})
	})
	flake := filepath.Join(work, "tools")
	if err := os.Mkdir(flake, 0o700); err != nil {
		t.Fatal(err)
	}
	source := `{ outputs = _: let
  package = meta: derivation { name = "demo"; system = "` + nixSystem() + `"; builder = "/bin/sh"; } // { inherit meta; };
in { packages.` + nixSystem() + ` = {
  demo = package {};
  paid = package { unfree = true; };
  old = package { broken = true; };
  failing = throw "no value";
  here = package { unfree = builtins ? currentSystem; };
}; }; }`
	if err := os.WriteFile(filepath.Join(flake, "flake.nix"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "flake.nix"}} {
		if out, err := exec.Command("git", append([]string{"-C", flake}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}
	mixed, unusable := filepath.Join(work, "mixed"), filepath.Join(work, "unusable")
	for dir, text := range map[string]string{
		mixed: `{ outputs = _: { packages.` + nixSystem() + ` = rec {
  good = derivation { name = "good"; system = "` + nixSystem() + `"; builder = "/bin/sh"; };
  default = good;
  aborting = builtins.abort "no value";
}; }; }`,
		unusable: `{`,
	} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "flake.nix"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mixed, unusable = "path:"+mixed, "path:"+unusable
	b := &Backend{Pin: "git+file://" + flake, Run: func(args ...string) ([]byte, []byte, int, error) {
		cmd := exec.Command("nix", append([]string{"--store", filepath.Join(work, "store")}, args...)...)
		cmd.Env = append(os.Environ(), "HOME="+work, "XDG_CACHE_HOME="+filepath.Join(work, "cache"), "NIX_REMOTE=",
			"NIX_CONFIG=experimental-features = nix-command flakes\nflake-registry =\nsubstituters =")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if _, exited := err.(*exec.ExitError); exited {
			err = nil
		}
		return stdout.Bytes(), stderr.Bytes(), cmd.ProcessState.ExitCode(), err
	}}
	missing := "path:" + filepath.Join(work, "missing") + "#demo"
	got, err := b.Unavailable(installables("demo", "paid", "old", "failing", "here", "nosuchpkg", flake+"#demo", flake+"#paid",
		mixed, mixed+"#good", mixed+"#aborting", mixed+"#nosuchpkg", missing, unusable+"#demo"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"paid": "unfree", "old": "broken", "failing": "eval_failed", "nosuchpkg": "not_found",
		flake + "#paid": "unfree", mixed + "#aborting": "eval_failed", mixed + "#nosuchpkg": "not_found",
		missing: "source_unreadable", unusable + "#demo": "source_unreadable",
	}
	if !reflect.DeepEqual(reasonsOf(got), want) {
		t.Errorf("unavailable = %+v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(flake, "flake.lock")); !os.IsNotExist(err) {
		t.Errorf("the check wrote a lock file: %v", err)
	}
}
