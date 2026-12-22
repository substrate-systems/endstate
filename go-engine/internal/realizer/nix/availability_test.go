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
	if len(got) != 2 || got["vscode"] != "unfree" || got["nixpkgs#nosuchpkg^bin"] != "not_found" {
		t.Errorf("unavailable = %v, want vscode=unfree and nosuchpkg=not_found", got)
	}
	want := map[string][]availabilityRequest{
		"github:NixOS/nixpkgs/abc#.": {{Ref: "ripgrep", Attr: "ripgrep"}, {Ref: "vscode", Attr: "vscode"}},
		"nixpkgs#.":                  {{Ref: "nixpkgs#nosuchpkg^bin", Attr: "nosuchpkg"}},
	}
	if len(order) != 2 || !reflect.DeepEqual(checked, want) {
		t.Errorf("checked sources = %+v (%q), want %+v (store paths are not checked)", checked, order, want)
	}
}

// A source that cannot be evaluated costs only its own apps, but a failure of
// the engine's pin is left to the install, which can say why.
func TestUnavailable_OneSourceFails(t *testing.T) {
	refs := []realizer.Installable{{ID: "rg", Ref: "ripgrep"}, {ID: "demo", Ref: "github:example/tools#demo"}, {ID: "more", Ref: "github:example/tools#more"}}
	for failing, want := range map[string]map[string]string{
		"github:example/tools#.": {"github:example/tools#demo": "eval_failed", "github:example/tools#more": "eval_failed"},
		"nixpkgs#.":              nil,
	} {
		b := &Backend{Pin: "nixpkgs", Run: func(args ...string) ([]byte, []byte, int, error) {
			source, reqs := checkedSource(t, args)
			if source == failing {
				return nil, []byte("error: cannot fetch"), 1, nil
			}
			answers := map[string]*string{}
			for _, req := range reqs {
				answers[req.Ref] = nil
			}
			out, err := json.Marshal(answers)
			return out, nil, 0, err
		}}
		got, err := b.Unavailable(refs)
		if (err != nil) != (want == nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("Unavailable with %q failing = %v, %v; want %v", failing, got, err, want)
		}
	}
}

// When no source answers, the check says nothing about the packages.
func TestUnavailable_OnlySourceFails(t *testing.T) {
	b := &Backend{Pin: "nixpkgs", Run: func(args ...string) ([]byte, []byte, int, error) {
		return nil, []byte("error: cannot fetch"), 1, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{{ID: "demo", Ref: "github:example/tools#demo"}})
	if err == nil || got != nil {
		t.Fatalf("Unavailable = %v, %v; want an error and no answers", got, err)
	}
}

// The native evaluator answers each reason purely, also for a local flake with
// edits that are not committed, and leaves no lock file behind.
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
	var refs []realizer.Installable
	for _, ref := range []string{"demo", "paid", "old", "failing", "here", "nosuchpkg", flake + "#demo", flake + "#paid", missing} {
		refs = append(refs, realizer.Installable{ID: ref, Ref: ref})
	}
	got, err := b.Unavailable(refs)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"paid": "unfree", "old": "broken", "failing": "eval_failed", "nosuchpkg": "not_found",
		flake + "#paid": "unfree", missing: "eval_failed",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unavailable = %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(flake, "flake.lock")); !os.IsNotExist(err) {
		t.Errorf("the check wrote a lock file: %v", err)
	}
}

// A failing evaluation is an error, so apply realizes the set unfiltered
// instead of reporting every app as unavailable.
func TestUnavailable_EvalFailureIsAnError(t *testing.T) {
	b := &Backend{Pin: "nixpkgs", Run: func(args ...string) ([]byte, []byte, int, error) {
		return nil, []byte("error: cannot fetch"), 1, nil
	}}
	got, err := b.Unavailable([]realizer.Installable{{ID: "rg", Ref: "ripgrep"}})
	if err == nil || got != nil {
		t.Fatalf("Unavailable = %v, %v; want an error and no answers", got, err)
	}
}
