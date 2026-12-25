// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

type logMsg = struct {
	level int
	text  string
}

// Both messages are the text that Nix 2.35.6 printed on 2026-12-22.
const (
	buildFailedMessage = "error: Cannot build '/nix/store/a0j1i0d80wjfrqqj78q2lc9dgy9gbdnz-python3.13-pipx-1.8.0.drv'.\n       Reason: builder failed with exit code 1.\n       Output paths:\n         /nix/store/596inf4znn51v61lilfa5l5v0g0g4cly-python3.13-pipx-1.8.0\n       Last 25 log lines:\n       > open /root/x: Permission denied\n       > HTTP error 404\n       >\n       For full logs, run:\n         nix log /nix/store/a0j1i0d80wjfrqqj78q2lc9dgy9gbdnz-python3.13-pipx-1.8.0.drv"
	collisionMessage   = "error: An existing package already provides the following file:\n\n         \"/nix/store/q25n2pi3aa9dgk2map29cn9qqkyjhbrl-nodejs-22.23.2/bin/node\"\n\n       This is the conflicting file from the new package:\n\n         \"/nix/store/l07gdbxylzfl8pbx9pxy6fyg95w4hjwy-nodejs-24.19.0/bin/node\"\n\n       To remove the existing package:\n\n         nix profile remove nodejs_22\n\n       The new package can also be added next to the existing one by assigning a different priority.\n       The conflicting packages have a priority of 5."
)

// isolateBackend prepares one item per ID, in order, whose only output is
// /nix/store/<hash>-<id> unless outputs names another path.
func isolateBackend(t *testing.T, ids []string, outputs map[string]string, run func(args []string) (string, int)) (*Backend, []realizer.Installable, *[]string) {
	t.Helper()
	generation := 0
	var calls []string
	b := &Backend{Profile: filepath.Join(t.TempDir(), "profile"), genFn: func() int { return generation }}
	b.Run = func(args ...string) ([]byte, []byte, int, error) {
		if args[0] == "profile" && args[1] == "list" {
			return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
		}
		if args[0] != "build" && (args[0] != "profile" || args[1] != "add") {
			t.Fatalf("unexpected native command: %v", args)
		}
		calls = append(calls, strings.Join(args, " "))
		msg, exit := run(args)
		if exit != 0 {
			return nil, mkStderr([]logMsg{{0, msg}}, []int{actRealise, actBuilds}), exit, nil
		}
		if args[0] == "profile" {
			generation++
		}
		return nil, nil, 0, nil
	}
	var items []realizer.Installable
	for i, id := range ids {
		output := outputs[id]
		if output == "" {
			output = "/nix/store/hash-" + id
		}
		attr := "p" + strconv.Itoa(i)
		items = append(items, realizer.Installable{ID: id, Ref: id, Resolution: &realizer.InputResolution{
			Outputs: []string{"out"}, OutputPaths: map[string]string{"out": output},
			WrapperURL: "path:/nix/store/hash-wrapper", AttrPath: "packages." + nixSystem() + "." + attr,
			MutationRef: "path:/nix/store/hash-wrapper#" + attr + "^out",
		}})
	}
	b.prepared = items
	return b, items, &calls
}

func names(args []string, attr string) bool {
	return strings.Contains(strings.Join(args, " "), "#"+attr+"^")
}

func TestRealizeLeavesOutOnlyThePackageThatCannotBeBuilt(t *testing.T) {
	b, items, calls := isolateBackend(t, []string{"one", "broken", "three"}, nil, func(args []string) (string, int) {
		if names(args, "p1") {
			return buildFailedMessage, 1
		}
		return "", 0
	})
	res, err := b.Realize(items)
	if err != nil || res.Err != nil || !res.Advanced {
		t.Fatalf("the healthy packages were not added: %+v %v", res, err)
	}
	if res.FromGeneration != 0 || res.ToGeneration != 1 {
		t.Fatalf("want one generation, got %d to %d", res.FromGeneration, res.ToGeneration)
	}
	if len(res.Failed) != 1 || res.Failed[1].Err == nil || res.Failed[1].Err.Subcode != "build" {
		t.Fatalf("want only the broken package blamed for its build, got %+v", res.Failed)
	}
	last := (*calls)[len(*calls)-1]
	if !strings.HasPrefix(last, "profile add") || !strings.Contains(last, "#p0^") || !strings.Contains(last, "#p2^") || strings.Contains(last, "#p1^") {
		t.Fatalf("want one add of the healthy packages, got %q", last)
	}
}

// Nix names the two packages of a conflict in the order of their profile element
// names, so either one can be called new.
func TestRealizeLeavesOutTheRequestedPackageOfAFileConflict(t *testing.T) {
	const node22, node24 = "/nix/store/q25n2pi3aa9dgk2map29cn9qqkyjhbrl-nodejs-22.23.2", "/nix/store/l07gdbxylzfl8pbx9pxy6fyg95w4hjwy-nodejs-24.19.0"
	swap := strings.NewReplacer(node22, node24, node24, node22)
	outputs := map[string]string{"node22": node22, "node24": node24}
	for _, tc := range []struct {
		name, message, excluded, other string
		requested                      []string
	}{
		{"both requested", collisionMessage, "node24", "node22", []string{"node22", "node24", "tool"}},
		{"both requested, Nix order reversed", swap.Replace(collisionMessage), "node24", "node22", []string{"node22", "node24", "tool"}},
		{"other installed", collisionMessage, "node24", "nodejs-22.23.2", []string{"node24", "tool"}},
		{"other installed, called new by Nix", swap.Replace(collisionMessage), "node24", "nodejs-22.23.2", []string{"node24", "tool"}},
	} {
		attr := "p" + strconv.Itoa(slices.Index(tc.requested, tc.excluded))
		b, items, calls := isolateBackend(t, tc.requested, outputs, func(args []string) (string, int) {
			if args[0] == "profile" && names(args, attr) {
				return tc.message, 1
			}
			return "", 0
		})
		res, err := b.Realize(items)
		if err != nil || res.Err != nil || !res.Advanced || len(res.Failed) != 1 {
			t.Fatalf("%s: want the rest added, got %+v %v", tc.name, res, err)
		}
		if got := res.Failed[slices.Index(tc.requested, tc.excluded)]; got.Err == nil || got.Err.Subcode != "collision" || got.ConflictsWith+got.ConflictsWithInstalled != tc.other {
			t.Fatalf("%s: want %s left out for %q, got %+v", tc.name, tc.excluded, tc.other, res.Failed)
		}
		if len(*calls) != 2 {
			t.Fatalf("%s: a named conflict needs no build search: %q", tc.name, *calls)
		}
	}
}

func TestRealizeBlamesNoPackageForABackendFailure(t *testing.T) {
	for name, message := range map[string]string{
		"network": "error: unable to download 'https://example.invalid/x'",
		"store":   "error: writing to file: No space left on device",
		"daemon":  "error: cannot connect to socket at '/nix/var/nix/daemon-socket/socket'",
	} {
		b, items, calls := isolateBackend(t, []string{"one", "two"}, nil, func([]string) (string, int) { return message, 1 })
		res, err := b.Realize(items)
		if err != nil || res.Err == nil || res.Advanced || len(res.Failed) != 0 || len(*calls) != 1 {
			t.Fatalf("%s: want one failed add and no search, got %+v calls=%v err=%v", name, res, *calls, err)
		}
	}
}

func TestRealizeKeepsTheWholeFailureWhenTheSearchProvesNothing(t *testing.T) {
	for name, probe := range map[string]string{"all build alone": "", "network lost": "error: unable to download 'https://example.invalid/x'"} {
		b, items, _ := isolateBackend(t, []string{"one", "two"}, nil, func(args []string) (string, int) {
			if args[0] == "profile" {
				return buildFailedMessage, 1
			}
			if probe == "" {
				return "", 0
			}
			return probe, 1
		})
		res, err := b.Realize(items)
		if err != nil || res.Err == nil || res.Err.Code != envelope.ErrInstallFailed || res.Advanced || len(res.Failed) != 0 {
			t.Fatalf("%s: want the set to fail without blame, got %+v %v", name, res, err)
		}
	}
}

func TestRealizeReportsEachPackageWhenAllFailToBuild(t *testing.T) {
	b, items, calls := isolateBackend(t, []string{"one", "two"}, nil, func([]string) (string, int) { return buildFailedMessage, 1 })
	res, err := b.Realize(items)
	if err != nil || res.Err == nil || res.Advanced || len(res.Failed) != 2 || len(*calls) != 3 {
		t.Fatalf("want both packages named after one add and two builds, got %+v calls=%v err=%v", res, *calls, err)
	}
}

// conflictBetween is Nix's message for two packages, by ID.
func conflictBetween(existing, added string) string {
	return strings.NewReplacer("q25n2pi3aa9dgk2map29cn9qqkyjhbrl-nodejs-22.23.2", "hash-"+existing,
		"l07gdbxylzfl8pbx9pxy6fyg95w4hjwy-nodejs-24.19.0", "hash-"+added).Replace(collisionMessage)
}

// b collides with a, and c only with b. Without b, c has no conflict left. Nix
// reports the pairs in either order.
func TestRealizeReturnsAPackageWhoseConflictIsGone(t *testing.T) {
	for name, order := range map[string][][2]string{"b and c first": {{"b", "c"}, {"a", "b"}}, "a and b first": {{"a", "b"}, {"b", "c"}}} {
		attrs := map[string]string{"a": "p0", "b": "p1", "c": "p2"}
		b, items, calls := isolateBackend(t, []string{"a", "b", "c"}, nil, func(args []string) (string, int) {
			for _, pair := range order {
				if names(args, attrs[pair[0]]) && names(args, attrs[pair[1]]) {
					return conflictBetween(pair[0], pair[1]), 1
				}
			}
			return "", 0
		})
		res, err := b.Realize(items)
		if err != nil || res.Err != nil || !res.Advanced || len(res.Failed) != 1 || res.Failed[1].ConflictsWith != "a" {
			t.Fatalf("%s: want only b left out, because of a, got %+v %v", name, res, err)
		}
		if last := (*calls)[len(*calls)-1]; !strings.Contains(last, "#p0^") || !strings.Contains(last, "#p2^") || res.ToGeneration != 1 {
			t.Fatalf("%s: want a and c in one generation, got %q", name, last)
		}
	}
}

// Both requested packages collide with an installed one, and with each other.
func TestRealizeNamesOnlyInstalledPackagesInAConflict(t *testing.T) {
	b, items, _ := isolateBackend(t, []string{"a", "b", "tool"}, nil, func(args []string) (string, int) {
		switch {
		case names(args, "p0") && names(args, "p1"):
			return conflictBetween("a", "b"), 1
		case names(args, "p0"):
			return conflictBetween("installed", "a"), 1
		case names(args, "p1"):
			return conflictBetween("installed", "b"), 1
		}
		return "", 0
	})
	res, err := b.Realize(items)
	if err != nil || res.Err != nil || !res.Advanced || len(res.Failed) != 2 {
		t.Fatalf("want both left out and the tool added, got %+v %v", res, err)
	}
	for id, failure := range res.Failed {
		if failure.ConflictsWith != "" || failure.ConflictsWithInstalled != "installed" {
			t.Errorf("package %d: blamed on %+v, want the installed package", id, failure)
		}
	}
}

// Two profiles can give two different packages one app ID.
func TestRealizeEndsWhenConflictingPackagesShareAnID(t *testing.T) {
	outputs := map[string]string{}
	b, items, calls := isolateBackend(t, []string{"a", "b"}, outputs, func(args []string) (string, int) {
		if names(args, "p0") && names(args, "p1") {
			return conflictBetween("a", "b"), 1
		}
		return "", 0
	})
	items[0].ID, items[1].ID = "node", "node"
	b.prepared = items
	res, err := b.Realize(items)
	if err != nil || res.Err != nil || !res.Advanced || len(*calls) != 2 {
		t.Fatalf("want two adds, got %d: %+v %v", len(*calls), res, err)
	}
	if _, first := res.Failed[0]; first || len(res.Failed) != 1 || res.Failed[1].Err == nil {
		t.Fatalf("want only the second entry left out, got %+v", res.Failed)
	}
}

// Every pair collides, and Nix names the last pair first. Each round learns one
// pair, so there is at most one add per pair and a final one.
func TestRealizeEndsSoonWhenEveryPackageConflicts(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	b, items, calls := isolateBackend(t, ids, nil, func(args []string) (string, int) {
		for later := len(ids) - 1; later > 0; later-- {
			for earlier := later - 1; earlier >= 0; earlier-- {
				if names(args, "p"+strconv.Itoa(earlier)) && names(args, "p"+strconv.Itoa(later)) {
					return conflictBetween(ids[earlier], ids[later]), 1
				}
			}
		}
		return "", 0
	})
	res, err := b.Realize(items)
	if err != nil || res.Err != nil || !res.Advanced || len(res.Failed) != len(ids)-1 {
		t.Fatalf("want only the first package, got %+v %v", res, err)
	}
	if limit := len(ids)*(len(ids)-1)/2 + 1; len(*calls) > limit {
		t.Errorf("%d adds, want at most %d", len(*calls), limit)
	}
	for position, failure := range res.Failed {
		if failure.ConflictsWith != "a" {
			t.Errorf("package %d is blamed on %q, which is not installed", position, failure.ConflictsWith)
		}
	}
}

// Nix warns about a cache that it cannot reach and goes on, so the build error
// decides. The connection stays a possible cause of that one package. Without
// any connection no package is blamed.
func TestRealizeSeparatesTheConnectionFromABuildFailure(t *testing.T) {
	const (
		unreachable = "warning: error: unable to download 'https://cache.example.invalid/nix-cache-info': Could not resolve hostname; retrying in 300 ms"
		offline     = "warning: you don't have Internet access; disabling some network-dependent features"
	)
	for _, tc := range []struct {
		name, warning string
		requested     []string
		blamed        bool
	}{
		{"one cache unreachable", unreachable, []string{"one", "broken", "three"}, true},
		{"one cache unreachable, broken package alone", unreachable, []string{"one", "broken"}, true},
		{"offline, one package in the store", offline, []string{"one", "broken"}, false},
	} {
		b, items, _ := isolateBackend(t, tc.requested, nil, nil)
		generation := 0
		b.genFn = func() int { return generation }
		b.Run = func(args ...string) ([]byte, []byte, int, error) {
			if args[0] == "profile" && args[1] == "list" {
				return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
			}
			if names(args, "p1") {
				return nil, mkStderr([]logMsg{{1, tc.warning}, {0, buildFailedMessage}}, nil), 1, nil
			}
			if args[0] == "profile" {
				generation++
			}
			return nil, nil, 0, nil
		}
		res, err := b.Realize(items)
		if err != nil || res.Advanced != tc.blamed || (len(res.Failed) == 1) != tc.blamed {
			t.Fatalf("%s: got %+v %v", tc.name, res, err)
		}
		if tc.blamed && res.Failed[1].Err.Subcode != "network" || !tc.blamed && res.Err.Subcode != "network" {
			t.Errorf("%s: the connection is not named: %+v", tc.name, res)
		}
	}
}

// The connection can be lost between the add and the search for its cause.
func TestRealizeBlamesNoPackageWhenTheSearchLosesTheConnection(t *testing.T) {
	b, items, _ := isolateBackend(t, []string{"one", "two"}, nil, nil)
	b.Run = func(args ...string) ([]byte, []byte, int, error) {
		if args[0] == "profile" && args[1] == "list" {
			return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
		}
		log := []logMsg{{0, buildFailedMessage}}
		if args[0] == "build" {
			log = append(log, logMsg{1, "warning: you don't have Internet access; disabling some network-dependent features"})
		}
		return nil, mkStderr(log, nil), 1, nil
	}
	res, err := b.Realize(items)
	if err != nil || res.Err == nil || res.Advanced || len(res.Failed) != 0 {
		t.Fatalf("want the set to fail without blame, got %+v %v", res, err)
	}
}

// A file conflict and a full disk are certain without a connection.
func TestRealizeOfflineKeepsACauseThatNeedsNoConnection(t *testing.T) {
	const offline = "warning: you don't have Internet access; disabling some network-dependent features"
	run := func(message string) realizer.Result {
		b, items, _ := isolateBackend(t, []string{"a", "b", "c"}, nil, nil)
		generation := 0
		b.genFn = func() int { return generation }
		b.Run = func(args ...string) ([]byte, []byte, int, error) {
			if args[0] == "profile" && args[1] == "list" {
				return []byte(`{"version":3,"elements":{}}`), nil, 0, nil
			}
			if names(args, "p1") {
				return nil, mkStderr([]logMsg{{1, offline}, {0, message}}, nil), 1, nil
			}
			generation++
			return nil, nil, 0, nil
		}
		res, err := b.Realize(items)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(conflictBetween("a", "b")); !res.Advanced || len(res.Failed) != 1 || res.Failed[1].ConflictsWith != "a" {
		t.Errorf("conflict: want only b left out, got %+v", res)
	}
	if res := run("error: writing to file: No space left on device"); res.Err == nil || res.Err.Subcode != "store" || len(res.Failed) != 0 {
		t.Errorf("full disk: want a store failure, got %+v", res)
	}
}

// A package can only link to a folder of another one, as a compiler does with its manual pages, or
// bring another one with it. Nix then names one package twice, or two that nobody asked for.
func TestRealizeFindsTheTwoPackagesOfAConflict(t *testing.T) {
	store := t.TempDir()
	conflictStore = store
	t.Cleanup(func() { conflictStore = StoreRoot })
	write := func(content string, names ...string) {
		t.Helper()
		file := filepath.Join(append([]string{store}, names...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"13", "14"} {
		write("", "hash-pages-"+version, "share", "man", "c.1")
		write("", "hash-compiler-"+version, "bin", "c"+version)
		write(store+"/hash-compiler-"+version+"\n", "hash-set-"+version, "nix-support", "propagated-user-env-packages")
		if err := os.Symlink(filepath.Join(store, "hash-pages-"+version, "share"), filepath.Join(store, "hash-compiler-"+version, "share")); err != nil {
			t.Skip("this system lets no test make a link")
		}
	}
	page := func(name string) string { return store + "/hash-" + name + "/share/man/c.1" }
	twice := func(name string) string {
		return "error: An existing package already provides the following file:\n\n  \"" + page(name) + "\"\n\nThis is the conflicting file from the new package:\n\n  \"" + page(name) + "\"\n\nTo remove the existing package:\n"
	}
	neither := func(a, b string) string {
		return "error: Unable to build profile. There is a conflict for the following files:\n\n  " + page(a) + "\n  " + page(b)
	}
	for _, tc := range []struct {
		message, installed string
		requested          []string
		excluded           int
		other              string
	}{
		{twice("compiler-14"), "compiler-13", []string{"tool", "compiler-14"}, 1, "compiler-13"},
		{twice("compiler-13"), "compiler-13", []string{"tool", "compiler-14"}, 1, "compiler-13"},
		{neither("pages-14", "compiler-13"), "set-13", []string{"set-14", "tool"}, 0, "set-13"},
		{twice("compiler-13"), "compiler-13", []string{"set-14", "tool"}, 0, "compiler-13"},
		{twice("compiler-14"), "", []string{"compiler-13", "tool", "compiler-14"}, 2, "compiler-13"},
		{twice("compiler-13"), "", []string{"compiler-13", "tool", "compiler-14"}, 2, "compiler-13"},
		{neither("pages-14", "compiler-13"), "", []string{"set-14", "tool", "set-13"}, 2, "set-14"},
	} {
		outputs := map[string]string{}
		for _, name := range tc.requested {
			outputs[name] = store + "/hash-" + name
		}
		b, items, calls := isolateBackend(t, tc.requested, outputs, func(args []string) (string, int) {
			if args[0] == "profile" && names(args, "p"+strconv.Itoa(tc.excluded)) {
				return tc.message, 1
			}
			return "", 0
		})
		run := b.Run
		b.Run = func(args ...string) ([]byte, []byte, int, error) {
			if args[1] == "list" && tc.installed != "" {
				paths := `"` + store + "/hash-" + tc.installed + `-man","` + store + "/hash-" + tc.installed + `"`
				return []byte(`{"version":3,"elements":{"p7":{"active":true,"storePaths":[` + paths + `]}}}`), nil, 0, nil
			}
			return run(args...)
		}
		res, err := b.Realize(items)
		if err != nil || res.Err != nil || !res.Advanced || len(res.Failed) != 1 || len(*calls) != 2 ||
			res.Failed[tc.excluded].ConflictsWith+res.Failed[tc.excluded].ConflictsWithInstalled != tc.other {
			t.Errorf("%q beside %q: want %d left out for %s, got %+v %v", tc.requested, tc.installed, tc.excluded, tc.other, res, err)
		}
	}
}
