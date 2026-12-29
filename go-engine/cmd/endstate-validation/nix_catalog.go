// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

//go:embed nix_catalog.nix
var nixCatalogExpression string

func runNixMappings(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("endstate-validation nix-mappings", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	repo, system := "", ""
	requirePrebuilt := false
	flags.StringVar(&repo, "repo", "", "repository root")
	flags.StringVar(&system, "system", "", "Nix target system")
	flags.BoolVar(&requirePrebuilt, "require-prebuilt", false, "ask the public cache: fail when a free package has no prebuilt copy, or one profile cannot hold two of the packages")
	// These are the two Linux architecture targets fixed by the release contract.
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || repo == "" || (system != "x86_64-linux" && system != "aarch64-linux") {
		return writeCommandError(stdout, "invalid nix-mappings flags")
	}
	catalog, err := packagecatalog.Load(filepath.Join(repo, "catalog", "packages"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return writeCommandError(stdout, "invalid package catalog")
	}
	entries := catalog.Entries()
	if len(entries) == 0 {
		return writeCommandError(stdout, "empty package catalog")
	}
	installs, err := moduleNixInstalls(repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return writeCommandError(stdout, "invalid modules")
	}
	inputs, err := releaseinputs.Load()
	if err != nil {
		return writeCommandError(stdout, "invalid release inputs")
	}
	// Pass data through native string arguments, never through Nix source interpolation.
	catalogJSON, err := json.Marshal(entries)
	if err != nil {
		return writeCommandError(stdout, "cannot encode package catalog")
	}
	installsJSON, err := json.Marshal(installs)
	if err != nil {
		return writeCommandError(stdout, "cannot encode module installs")
	}
	inputJSON, err := json.Marshal(inputs.Nixpkgs)
	if err != nil {
		return writeCommandError(stdout, "cannot encode release input")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "nix", "--extra-experimental-features", "nix-command flakes", "eval", "--json", "--expr", nixCatalogExpression,
		"--argstr", "system", system, "--argstr", "inputJSON", string(inputJSON), "--argstr", "catalogJSON", string(catalogJSON), "--argstr", "installsJSON", string(installsJSON), "result")
	var result bytes.Buffer
	command.Stdout, command.Stderr = &result, stderr
	if err := command.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return writeCommandError(stdout, "Nix mapping evaluation failed")
	}
	if _, err := stdout.Write(result.Bytes()); err != nil {
		return 1
	}
	problems, err := installProblems(result.Bytes(), installs, system)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if requirePrebuilt {
		prebuilt, err := prebuiltProblems(result.Bytes(), sourceBuildsJSON, func(storePath string) (bool, error) {
			return cachedAt(ctx, publicCache, storePath)
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		clashes, unlisted, unjudged, err := profileClashes(result.Bytes(), func(storePath string) (*storeNode, error) {
			return storeListAt(ctx, publicCache, storePath, decompressWithTool)
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		// What the lists cannot say proves nothing either way, so it is named and
		// does not fail the check. The cache lists no nonfree package; a free one
		// without a prebuilt copy also fails the check above.
		if len(unlisted) > 0 {
			fmt.Fprintln(stderr, "files not compared, because the public cache lists none: "+strings.Join(unlisted, ", "))
		}
		if len(unjudged) > 0 {
			fmt.Fprintln(stderr, "links not judged, because no list covers their target: "+strings.Join(unjudged, ", "))
		}
		clashes, accepted := judgeClashes(clashes, unlisted, acceptedClashes)
		for _, clash := range accepted {
			fmt.Fprintln(stderr, "accepted: "+clash)
		}
		problems = append(problems, prebuilt...)
		problems = append(problems, clashes...)
	}
	for _, problem := range problems {
		fmt.Fprintln(stderr, problem)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

const publicCache = "https://cache.nixos.org"

// cachedAt reports whether a binary cache serves storePath. The cache can say once that it lacks a path that it has, so
// only the same answer three times counts.
func cachedAt(ctx context.Context, cache, storePath string) (has bool, err error) {
	for try := range 3 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(cacheAskAgain):
			}
		}
		if has, err = askCache(ctx, cache, storePath); has || err != nil {
			break
		}
	}
	return has, err
}

var cacheAskAgain = 10 * time.Second

// askCache asks once. Nix itself stops at the first path that a cache lacks, so it cannot list them all.
func askCache(ctx context.Context, cache, storePath string) (bool, error) {
	hash, _, _ := strings.Cut(path.Base(storePath), "-")
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, cache+"/"+hash+".narinfo", nil)
	if err != nil {
		return false, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false, err
	}
	response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("%s answered %s", request.URL, response.Status)
}

// sourceBuildsJSON lists, by attribute, the free packages that a person's
// machine has to build from source, each with the reason that is acceptable.
//
//go:embed nix_source_builds.json
var sourceBuildsJSON []byte

// prebuiltProblems names each free package, of the catalogue or of a module's
// install, that the public cache cannot serve at the pinned revision and that has
// no listed reason, and each listed package that no longer needs its entry. A
// package the cache lacks was not built there: a person's machine compiles it,
// and may fail.
func prebuiltProblems(evaluated, exceptions []byte, cached func(storePath string) (bool, error)) ([]string, error) {
	var result struct {
		Mappings []struct {
			Attribute string   `json:"attribute"`
			Status    string   `json:"status"`
			OutPaths  []string `json:"outPaths"`
			Free      bool     `json:"free"`
		} `json:"mappings"`
		Installs []nixEvidence `json:"installs"`
	}
	if err := json.Unmarshal(evaluated, &result); err != nil {
		return nil, fmt.Errorf("read mapping evidence: %w", err)
	}
	var reasons map[string]string
	if err := json.Unmarshal(exceptions, &reasons); err != nil {
		return nil, fmt.Errorf("read source build list: %w", err)
	}
	needed := map[string][]string{}
	for _, mapping := range result.Mappings {
		if mapping.Status == "available" && mapping.Free && needed[mapping.Attribute] == nil {
			needed[mapping.Attribute] = mapping.OutPaths
		}
	}
	if len(needed) == 0 {
		return nil, fmt.Errorf("the mapping evidence lists no free package")
	}
	for _, install := range result.Installs {
		if install.Status == "available" && !install.Unfree && needed[install.Attribute] == nil {
			needed[install.Attribute] = install.OutPaths
		}
	}
	var problems []string
	for attribute, outputs := range needed {
		prebuilt := true
		for _, output := range outputs {
			found, err := cached(output)
			if err != nil {
				return nil, fmt.Errorf("query the public cache for %s: %w", attribute, err)
			}
			prebuilt = prebuilt && found
		}
		reason, listed := reasons[attribute]
		switch {
		case !prebuilt && strings.TrimSpace(reason) == "":
			problems = append(problems, attribute+": no prebuilt copy at the pinned revision, so every machine builds it from source")
		case prebuilt && listed:
			problems = append(problems, attribute+": has a prebuilt copy now; remove it from nix_source_builds.json")
		}
	}
	for attribute := range reasons {
		if needed[attribute] == nil {
			problems = append(problems, attribute+": listed in nix_source_builds.json but not advertised as a free package")
		}
	}
	sort.Strings(problems)
	return problems, nil
}
