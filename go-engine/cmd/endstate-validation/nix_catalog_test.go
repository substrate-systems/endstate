// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNixMappingsRefusesEmptyAdvertisedCatalog(t *testing.T) {
	// A missing catalog must not become successful zero-mapping release evidence.
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "catalog", "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runCLICommands([]string{"nix-mappings", "--repo", repo, "--system", "aarch64-linux"}, &stdout, &stderr, nil)
	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if code == 0 || !strings.Contains(stdout.String(), "empty package catalog") {
		t.Fatalf("empty advertised catalog was not identified: exit=%d result=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestPrebuiltProblemsNamesWhatThePublicCacheLacks(t *testing.T) {
	const evidence = `{"mappings":[
		{"attribute":"cached","status":"available","free":true,"outPaths":["/nix/store/a-cached","/nix/store/b-cached-man"]},
		{"attribute":"halfcached","status":"available","free":true,"outPaths":["/nix/store/c-half","/nix/store/d-half-man"]},
		{"attribute":"sourceonly","status":"available","free":true,"outPaths":["/nix/store/e-source"]},
		{"attribute":"stale","status":"available","free":true,"outPaths":["/nix/store/f-stale"]},
		{"attribute":"unfree","status":"available","free":false,"outPaths":["/nix/store/g-unfree"]},
		{"attribute":"elsewhere","status":"unavailable"}],
		"installs":[
		{"attribute":"moduleonly","status":"available","unfree":false,"outPaths":["/nix/store/h-moduleonly"]},
		{"attribute":"modulepaid","status":"available","unfree":true,"outPaths":["/nix/store/i-unfree"]}]}`
	const exceptions = `{"sourceonly":"small script","stale":"was not cached","gone":"left the catalogue"}`
	cached := map[string]bool{"/nix/store/a-cached": true, "/nix/store/b-cached-man": true, "/nix/store/c-half": true, "/nix/store/f-stale": true}
	var asked []string
	problems, err := prebuiltProblems([]byte(evidence), []byte(exceptions), func(storePath string) (bool, error) {
		asked = append(asked, storePath)
		return cached[storePath], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 4 || !strings.HasPrefix(problems[0], "gone:") || !strings.HasPrefix(problems[1], "halfcached:") || !strings.HasPrefix(problems[2], "moduleonly:") || !strings.HasPrefix(problems[3], "stale:") {
		t.Fatalf("want gone, halfcached, moduleonly and stale named, got %q", problems)
	}
	if strings.Contains(strings.Join(asked, " "), "unfree") {
		t.Fatalf("an unfree package was required from the public cache: %v", asked)
	}
	// A cache that does not answer says nothing about the package.
	if _, err := prebuiltProblems([]byte(evidence), []byte(exceptions), func(string) (bool, error) { return false, errors.New("offline") }); err == nil {
		t.Fatal("an unanswered path was accepted")
	}
}

func TestCachedAtTellsAMissingCopyFromAFailedRequest(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/served.narinfo":
		case "/late.narinfo":
			if asked++; asked < 3 {
				w.WriteHeader(http.StatusNotFound)
			}
		case "/missing.narinfo":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	wait := cacheAskAgain
	cacheAskAgain = 0
	defer func() { cacheAskAgain = wait }()
	for storePath, want := range map[string]bool{"/nix/store/served-tool-1.0": true, "/nix/store/missing-tool-1.0": false, "/nix/store/late-tool-1.0": true} {
		if got, err := cachedAt(context.Background(), server.URL, storePath); err != nil || got != want {
			t.Errorf("%s: got %v, %v; want %v", storePath, got, err, want)
		}
	}
	if _, err := cachedAt(context.Background(), server.URL, "/nix/store/broken-tool-1.0"); err == nil {
		t.Error("a failed request was read as an answer")
	}
}
