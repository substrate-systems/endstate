// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestModuleNixInstallsReadsWhatNixInstalls(t *testing.T) {
	repo := t.TempDir()
	for name, install := range map[string]string{
		"zulu":    `{ "ref": "zulu-tool", "requiresUnfree": true }`,
		"alpha":   `{ "ref": "alpha-tool" }`,
		"flatpak": `{ "ref": "org.example.App", "driver": "flatpak" }`,
	} {
		dir := filepath.Join(repo, "modules", "apps", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		module := `{ // a comment
			"id": "apps.` + name + `", "displayName": "` + name + `", "sensitivity": "none",
			"matches": { "winget": ["Example.` + name + `"] }, "verify": [], "restore": [],
			"platforms": { "linux": { "class": "exact", "install": ` + install + ` } } }`
		if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), []byte(module), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := moduleNixInstalls(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []nixInstall{{ID: "apps.alpha", Attribute: "alpha-tool"}, {ID: "apps.zulu", Attribute: "zulu-tool", RequiresUnfree: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestModuleNixInstallsReadsTheShippedModules(t *testing.T) {
	installs, err := moduleNixInstalls(filepath.Join("..", "..", ".."))
	if err != nil || len(installs) == 0 {
		t.Fatalf("shipped Nix installs: %d, %v", len(installs), err)
	}
}

func TestInstallProblemsNamesWhatThePinCannotCarryOut(t *testing.T) {
	const evidence = `{"installs":[
		{"id":"apps.fine","attribute":"fine","status":"available","unfree":false},
		{"id":"apps.asked","attribute":"asked","status":"available","unfree":true},
		{"id":"apps.unasked","attribute":"unasked","status":"available","unfree":true},
		{"id":"apps.overasked","attribute":"overasked","status":"available","unfree":false},
		{"id":"apps.gone","attribute":"gone","status":"missing"},
		{"id":"apps.broken","attribute":"broken","status":"broken","unfree":false},
		{"id":"apps.desktop","attribute":"desktop","status":"unavailable","unfree":false}]}`
	declared := []nixInstall{
		{ID: "apps.fine", Attribute: "fine"},
		{ID: "apps.asked", Attribute: "asked", RequiresUnfree: true},
		{ID: "apps.unasked", Attribute: "unasked"},
		{ID: "apps.overasked", Attribute: "overasked", RequiresUnfree: true},
		{ID: "apps.gone", Attribute: "gone"},
		{ID: "apps.broken", Attribute: "broken"},
		{ID: "apps.desktop", Attribute: "desktop"},
	}
	named := func(system string) []string {
		problems, err := installProblems([]byte(evidence), declared, system)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, problem := range problems {
			id, _, _ := strings.Cut(problem, ":")
			ids = append(ids, id)
		}
		return ids
	}
	if got, want := named("x86_64-linux"), []string{"apps.unasked", "apps.overasked", "apps.gone", "apps.broken", "apps.desktop"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("x86_64 named %v, want %v", got, want)
	}
	// A package may leave the ARM architecture out.
	if got, want := named("aarch64-linux"), []string{"apps.unasked", "apps.overasked", "apps.gone", "apps.broken"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("aarch64 named %v, want %v", got, want)
	}
	// An install that the evaluation did not answer for proves nothing.
	if _, err := installProblems([]byte(`{"installs":[]}`), declared, "x86_64-linux"); err == nil {
		t.Fatal("an unanswered install was accepted")
	}
}

func TestProfileClashesNamesPackagesThatOneProfileCannotHold(t *testing.T) {
	file := func() *storeNode { return &storeNode{Type: "regular"} }
	link := func(target string) *storeNode { return &storeNode{Type: "symlink", Target: target} }
	dir := func(entries map[string]*storeNode) *storeNode { return &storeNode{Type: "directory", Entries: entries} }
	lists := map[string]*storeNode{
		"/nix/store/a-cluster": dir(map[string]*storeNode{
			"bin":         dir(map[string]*storeNode{"ctl": link("cluster"), "cluster": file()}),
			"share":       dir(map[string]*storeNode{"common": link("/nix/store/s-common/x"), "tree": link("/nix/store/s-tree")}),
			"nix-support": dir(map[string]*storeNode{"setup": file()}),
			".keep":       file(),
		}),
		"/nix/store/b-ctl": dir(map[string]*storeNode{
			"bin":         dir(map[string]*storeNode{"ctl": file()}),
			"share":       dir(map[string]*storeNode{"common": link("/nix/store/s-common/x"), "tree": dir(map[string]*storeNode{"y": file()})}),
			"nix-support": dir(map[string]*storeNode{"setup": file()}),
			".keep":       file(),
		}),
		"/nix/store/c-shadow": dir(map[string]*storeNode{"bin": file()}),
	}
	const evidence = `{"mappings":[
		{"attribute":"ctl","status":"available","outPaths":["/nix/store/b-ctl"]}],
		"installs":[
		{"attribute":"cluster","status":"available","outPaths":["/nix/store/a-cluster"]},
		{"attribute":"ctl","status":"available","outPaths":["/nix/store/b-ctl"]},
		{"attribute":"shadow","status":"available","outPaths":["/nix/store/c-shadow"]},
		{"attribute":"unfree","status":"available","outPaths":["/nix/store/d-unfree"]},
		{"attribute":"elsewhere","status":"unavailable"}]}`
	listOf := func(storePath string) (*storeNode, error) { return lists[storePath], nil }
	clashes, unlisted, err := profileClashes([]byte(evidence), listOf)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"cluster and ctl both bring bin/ctl", "cluster and shadow both bring bin", "ctl and shadow both bring bin"}
	if !reflect.DeepEqual(clashes, want) {
		t.Errorf("clashes %q, want %q", clashes, want)
	}
	if !reflect.DeepEqual(unlisted, []string{"unfree"}) {
		t.Errorf("unlisted %q, want the package without a list", unlisted)
	}
	if _, _, err := profileClashes([]byte(evidence), func(string) (*storeNode, error) { return nil, errors.New("offline") }); err == nil {
		t.Error("an unanswered list was accepted")
	}
}

func TestStoreListAtTellsAMissingListFromAFailedRequest(t *testing.T) {
	const list = `{"version":1,"root":{"type":"directory","entries":{"bin":{"type":"directory","entries":{"tool":{"type":"regular"}}}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain.ls":
			w.Write([]byte(list))
		case "/packed.ls":
			w.Header().Set("Content-Encoding", "zstd")
			w.Write([]byte("packed"))
		case "/missing.ls":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	decompress := func(encoding string, body []byte) ([]byte, error) {
		if encoding != "zstd" || string(body) != "packed" {
			return nil, errors.New("unexpected body")
		}
		return []byte(list), nil
	}
	for _, name := range []string{"plain", "packed"} {
		root, err := storeListAt(context.Background(), server.URL, "/nix/store/"+name+"-tool-1.0", decompress)
		if err != nil || root == nil || root.Entries["bin"].Entries["tool"] == nil {
			t.Errorf("%s: got %+v, %v", name, root, err)
		}
	}
	if root, err := storeListAt(context.Background(), server.URL, "/nix/store/missing-tool-1.0", decompress); root != nil || err != nil {
		t.Errorf("missing: got %+v, %v", root, err)
	}
	if _, err := storeListAt(context.Background(), server.URL, "/nix/store/broken-tool-1.0", decompress); err == nil {
		t.Error("a failed request was read as an answer")
	}
}
