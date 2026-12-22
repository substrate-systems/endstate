// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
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
	if len(res.Failed) != 1 || res.Failed["broken"].Err == nil || res.Failed["broken"].Err.Subcode != "build" {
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
		if got := res.Failed[tc.excluded]; got.Err == nil || got.Err.Subcode != "collision" || got.ConflictsWith != tc.other {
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
