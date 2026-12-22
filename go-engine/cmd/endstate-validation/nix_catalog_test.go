// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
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
		{"attribute":"elsewhere","status":"unavailable"}]}`
	const exceptions = `{"sourceonly":"small script","stale":"was not cached","gone":"left the catalogue"}`
	answer := `{"/nix/store/a-cached":{},"/nix/store/b-cached-man":{},"/nix/store/c-half":{},"/nix/store/d-half-man":null,"/nix/store/e-source":null,"/nix/store/f-stale":{}}`
	var asked []string
	problems, err := prebuiltProblems([]byte(evidence), []byte(exceptions), func(paths []string) ([]byte, error) {
		asked = paths
		return []byte(answer), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 3 || !strings.HasPrefix(problems[0], "gone:") || !strings.HasPrefix(problems[1], "halfcached:") || !strings.HasPrefix(problems[2], "stale:") {
		t.Fatalf("want gone, halfcached and stale named, got %q", problems)
	}
	if strings.Contains(strings.Join(asked, " "), "unfree") {
		t.Fatalf("an unfree package was required from the public cache: %v", asked)
	}
	// A missing answer is not a prebuilt copy and not a missing one.
	if _, err := prebuiltProblems([]byte(evidence), []byte(exceptions), func([]string) ([]byte, error) { return []byte(`{}`), nil }); err == nil {
		t.Fatal("an unanswered path was accepted")
	}
}
