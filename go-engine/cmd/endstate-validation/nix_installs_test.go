// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

func TestProfileClashesSaysWhatNixCannotPutInOneProfile(t *testing.T) {
	type nodes = map[string]*storeNode
	file := func() *storeNode { return &storeNode{Type: "regular"} }
	link := func(target string) *storeNode { return &storeNode{Type: "symlink", Target: target} }
	dir := func(entries nodes) *storeNode { return &storeNode{Type: "directory", Entries: entries} }
	bin := func(names ...string) *storeNode {
		entries := nodes{}
		for _, name := range names {
			entries[name] = file()
		}
		return dir(entries)
	}
	// Each store path is named after its package.
	pkg := func(attribute string, priority int, store string) nixEvidence {
		return nixEvidence{Attribute: attribute, Status: "available", Priority: priority, OutPaths: []string{"/nix/store/" + store}}
	}
	for _, row := range []struct {
		name                        string
		packages                    []nixEvidence
		lists                       nodes
		clashes, unlisted, unjudged []string
	}{
		{
			name:     "folder links merge",
			packages: []nixEvidence{pkg("bind", 5, "bind"), pkg("gnupg", 5, "gnupg")},
			lists: nodes{
				"bind":  dir(nodes{"bin": bin("named"), "sbin": link("bin")}),
				"gnupg": dir(nodes{"bin": bin("gpg"), "sbin": link("bin")}),
			},
		},
		{
			name:     "a file behind a folder link clashes",
			packages: []nixEvidence{pkg("bind", 5, "bind"), pkg("gnupg", 5, "gnupg")},
			lists: nodes{
				"bind":  dir(nodes{"bin": bin("named"), "sbin": link("bin")}),
				"gnupg": dir(nodes{"sbin": bin("named")}),
			},
			clashes: []string{"bind and gnupg both bring sbin/named"},
		},
		{
			name:     "two names of one store path",
			packages: []nixEvidence{pkg("postgresql", 5, "postgresql"), pkg("postgresql_18", 5, "postgresql")},
			lists:    nodes{"postgresql": dir(nodes{"bin": bin("psql")})},
		},
		{
			name:     "two links to one file",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a": dir(nodes{"common": link("/nix/store/s/x")}),
				"b": dir(nodes{"common": link("/nix/store/s/x")}),
				"s": dir(nodes{"x": file()}),
			},
			clashes: []string{"a and b both bring common"},
		},
		{
			name:     "two links to one folder bring its files twice",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a": dir(nodes{"share": link("/nix/store/s/share")}),
				"b": dir(nodes{"share": link("/nix/store/s/share")}),
				"s": dir(nodes{"share": bin("y")}),
			},
			clashes: []string{"a and b both bring share/y"},
		},
		{
			name:     "a lower number wins between two files",
			packages: []nixEvidence{pkg("firefox", 4, "firefox"), pkg("other", 5, "other")},
			lists:    nodes{"firefox": dir(nodes{"bin": bin("x")}), "other": dir(nodes{"bin": bin("x")})},
		},
		{
			name:     "a folder cannot follow a file of a lower number",
			packages: []nixEvidence{pkg("first", 4, "first"), pkg("later", 5, "later"), pkg("last", 10, "last")},
			lists: nodes{
				"first": dir(nodes{"one": file(), "two": bin("x")}),
				"later": dir(nodes{"one": bin("x"), "two": file()}),
				"last":  dir(nodes{"two": file()}),
			},
			clashes: []string{"first and later both bring one"},
		},
		{
			name:     "no file takes the place of a folder that two packages merged",
			packages: []nixEvidence{pkg("a", 4, "a"), pkg("b", 4, "b"), pkg("c", 5, "c")},
			lists: nodes{
				"a": dir(nodes{"share": bin("a")}),
				"b": dir(nodes{"share": bin("b")}),
				"c": dir(nodes{"share": file()}),
			},
			clashes: []string{"a and c both bring share", "b and c both bring share"},
		},
		{
			name:     "minikube brings a kubectl of its own",
			packages: []nixEvidence{pkg("kubectl", 5, "kubectl"), pkg("minikube", 5, "minikube")},
			lists: nodes{
				"kubectl":  dir(nodes{"bin": bin("kubectl")}),
				"minikube": dir(nodes{"bin": dir(nodes{"minikube": file(), "kubectl": link("minikube")})}),
			},
			clashes: []string{"kubectl and minikube both bring bin/kubectl"},
		},
		{
			name:     "a link into another store path is followed",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a":     dir(nodes{"share": dir(nodes{"man": link("/nix/store/man/pages"), "icons": link("../../icons/theme")})}),
				"b":     dir(nodes{"share": dir(nodes{"man": bin("a.1", "b.1"), "icons": bin("other")})}),
				"man":   dir(nodes{"pages": bin("a.1", "b.1")}),
				"icons": dir(nodes{"theme": bin("own")}),
			},
			clashes: []string{"a and b both bring share/man/a.1 and 1 more"},
		},
		{
			name:     "a target that no list covers is named, not judged",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a": dir(nodes{"etc": link("/etc/own"), "share": link("/nix/store/unlisted/share")}),
				"b": dir(nodes{"etc": bin("x"), "share": bin("y")}),
			},
			unjudged: []string{"a at etc and 1 more"},
		},
		{
			name:     "a link to nothing is left out",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a": dir(nodes{"bin": dir(nodes{"tool": link("gone"), "through": link("../bin/tool/x")})}),
				"b": dir(nodes{"bin": bin("tool", "through")}),
			},
		},
		{
			name:     "files that a profile leaves out",
			packages: []nixEvidence{pkg("a", 5, "a"), pkg("b", 5, "b")},
			lists: nodes{
				"a": dir(nodes{"nix-support": bin("setup"), ".keep": file(), "share": dir(nodes{"info": bin("dir"), "log": file()})}),
				"b": dir(nodes{"nix-support": bin("setup"), ".keep": file(), "share": dir(nodes{"info": bin("dir"), "log": file()})}),
			},
		},
		{
			name:     "a package without a list is named",
			packages: []nixEvidence{pkg("free", 5, "free"), pkg("paid", 5, "paid")},
			lists:    nodes{"free": dir(nodes{"bin": bin("x")})},
			unlisted: []string{"paid"},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			evidence, err := json.Marshal(map[string]any{"installs": row.packages})
			if err != nil {
				t.Fatal(err)
			}
			listOf := func(storePath string) (*storeNode, error) {
				return row.lists[strings.TrimPrefix(storePath, "/nix/store/")], nil
			}
			clashes, unlisted, unjudged, err := profileClashes(evidence, listOf)
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range []struct {
				what      string
				got, want []string
			}{{"clashes", clashes, row.clashes}, {"unlisted", unlisted, row.unlisted}, {"unjudged", unjudged, row.unjudged}} {
				if !slices.Equal(got.got, got.want) {
					t.Errorf("%s %q, want %q", got.what, got.got, got.want)
				}
			}
		})
	}
	const one = `{"installs":[{"attribute":"a","status":"available","outPaths":["/nix/store/a"]}]}`
	if _, _, _, err := profileClashes([]byte(one), func(string) (*storeNode, error) { return nil, errors.New("offline") }); err == nil {
		t.Error("an unanswered list was accepted")
	}
}

func TestProfileClashesListAcceptsOnlyWhatStillClashes(t *testing.T) {
	rows := []acceptedClash{{"jdk17", "jre8", "two versions"}, {"gone", "jre8", "was one"}}
	problems, accepted := judgeClashes([]string{
		"jdk17 and jre8 both bring bin/java and 2 more",
		"jdk17 and jre80 both bring bin/java",
	}, rows)
	if want := []string{"jdk17 and jre8 both bring bin/java and 2 more (two versions)"}; !slices.Equal(accepted, want) {
		t.Errorf("accepted %q, want %q", accepted, want)
	}
	want := []string{
		"jdk17 and jre80 both bring bin/java",
		"gone and jre8: listed in acceptedClashes, but no clash of theirs was found; remove the row",
	}
	if !slices.Equal(problems, want) {
		t.Errorf("problems %q, want %q", problems, want)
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
