// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

const savedPackageSource = "github:NixOS/nixpkgs/1111111111111111111111111111111111111111"

// packageNix is a nix command line that knows every attribute, and adds an element to
// the profile unless one of the same name comes from the same source, as nix does.
type packageNix struct {
	t        *testing.T
	profile  string
	elements map[string]map[string]any
	packages map[string]map[string]string // wrapper -> element attribute -> package name
	switches int
}

func newPackageNix(t *testing.T) *packageNix {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "xdg"))
	return &packageNix{t: t, profile: filepath.Join(root, "profile"), elements: map[string]map[string]any{}, packages: map[string]map[string]string{}}
}

func (n *packageNix) backend() *nix.Backend {
	b := nix.New()
	b.Profile, b.Pin, b.Run = n.profile, savedPackageSource, n.run
	return b
}

func (n *packageNix) run(args ...string) ([]byte, []byte, int, error) {
	encode := func(value any) ([]byte, []byte, int, error) {
		data, err := json.Marshal(value)
		if err != nil {
			n.t.Fatal(err)
		}
		return data, nil, 0, nil
	}
	target := args[len(args)-1]
	name := target[strings.LastIndexAny(target, "#")+1:]
	switch args[0] {
	case "flake":
		source, _, _ := strings.Cut(target, "#")
		return encode(map[string]any{"url": source, "locked": map[string]string{"type": "github", "rev": "1111111111111111111111111111111111111111"}})
	case "eval":
		return encode(map[string]any{"drvPath": "/nix/store/" + name + ".drv", "priority": 5})
	case "build":
		for i, arg := range args {
			if arg == "--output-lock-file" {
				if err := os.WriteFile(args[i+1], []byte(`{"version":7,"root":"root","nodes":{"root":{}}}`), 0o600); err != nil {
					n.t.Fatal(err)
				}
				return encode([]any{map[string]any{"drvPath": "/nix/store/" + name + ".drv", "outputs": map[string]string{"out": "/nix/store/hash-" + name}}})
			}
		}
		return nil, nil, 0, nil // keeps a derivation or the metadata
	case "store":
		data, err := os.ReadFile(filepath.Join(target, "packages.json"))
		if err != nil {
			n.t.Fatal(err)
		}
		var metadata struct {
			Packages map[string]struct{ DrvPath string }
		}
		if err := json.Unmarshal(data, &metadata); err != nil {
			n.t.Fatal(err)
		}
		wrapper := fmt.Sprintf("/nix/store/%x-metadata", sha256.Sum256(data))
		n.packages["path:"+wrapper] = map[string]string{}
		for attribute, item := range metadata.Packages {
			n.packages["path:"+wrapper][attribute] = strings.TrimSuffix(filepath.Base(item.DrvPath), ".drv")
		}
		return []byte(wrapper), nil, 0, nil
	case "profile":
		if args[1] == "list" {
			return encode(map[string]any{"version": 3, "elements": n.elements})
		}
		changed := false
		for _, ref := range args[4 : len(args)-2] {
			wrapper, attribute, _ := strings.Cut(ref, "#")
			attribute, _, _ = strings.Cut(attribute, "^")
			if existing := n.elements[attribute]; existing != nil && existing["originalUrl"] == wrapper {
				continue
			}
			key := attribute
			for i := 1; n.elements[key] != nil; i++ {
				key = fmt.Sprintf("%s-%d", attribute, i)
			}
			n.elements[key] = map[string]any{"attrPath": "packages." + nix.System() + "." + attribute, "originalUrl": wrapper, "url": wrapper, "storePaths": []string{"/nix/store/hash-" + n.packages[wrapper][attribute]}}
			changed = true
		}
		if changed {
			n.switches++
			_ = os.Remove(n.profile)
			if err := os.Symlink(fmt.Sprintf("profile-%d-link", n.switches), n.profile); err != nil {
				n.t.Fatal(err)
			}
		}
		return nil, nil, 0, nil
	}
	n.t.Fatalf("unexpected native command: %v", args)
	return nil, nil, 1, nil
}

// copies counts the profile elements that hold a package.
func (n *packageNix) copies(name string) int {
	count := 0
	for _, element := range n.elements {
		if element["storePaths"].([]string)[0] == "/nix/store/hash-"+name {
			count++
		}
	}
	return count
}

func (n *packageNix) apply(run string, apps ...manifest.App) []ApplyAction {
	n.t.Helper()
	raw, failure := runApplyRealizer(ApplyFlags{Manifest: "manifest.jsonc"}, &manifest.Manifest{Version: 1, Apps: apps}, n.backend(), noopEmitter(), run, nil, nil, nil, nil, nil)
	if failure != nil {
		n.t.Fatalf("%s: %+v", run, failure)
	}
	return raw.(*ApplyResult).Actions
}

func packageApp(id, ref string) manifest.App {
	return manifest.App{ID: id, Refs: map[string]string{runtime.GOOS: ref}}
}

func actionOf(t *testing.T, actions []ApplyAction, id string) ApplyAction {
	t.Helper()
	for _, a := range actions {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no action for %s in %+v", id, actions)
	return ApplyAction{}
}

// An apply of a saved manifest names a package by the pinned source it came from. A later
// request for the bare attribute means the same package: every plan says so, no apply adds
// it again, and a prune keeps it.
func TestABareRequestFindsThePackageOfASavedManifest(t *testing.T) {
	n := newPackageNix(t)
	n.apply("first", packageApp("tree", "tree"))
	n.apply("saved", packageApp("tree", savedPackageSource+"#tree"), packageApp("fd", "fd"))
	desired := []realizer.Installable{{ID: "tree", Ref: "tree"}, {ID: "fd", Ref: "fd"}}
	for range 20 { // the inventory is a map, so one plan proves little
		if diff, err := n.backend().Plan(desired); err != nil || len(diff.ToAdd) != 0 {
			t.Fatalf("plan adds %+v, %v", diff.ToAdd, err)
		}
	}
	current, err := n.backend().Current()
	if drift := computeDrift(current, desired); err != nil || len(drift) != 0 {
		t.Fatalf("a prune removes %q, %v", drift, err)
	}
	for _, ref := range []string{"tree", savedPackageSource + "#tree"} {
		if !presentInSet(current, ref) {
			t.Errorf("the settings of %s find no installed package", ref)
		}
	}
	actions := n.apply("bare", packageApp("sl", "sl"), packageApp("tree", "tree"))
	if got := actionOf(t, actions, "tree"); got.Status != "present" || n.copies("tree") != 1 || n.copies("sl") != 1 {
		t.Fatalf("tree is %s with %d copies, sl has %d", got.Status, n.copies("tree"), n.copies("sl"))
	}
}
