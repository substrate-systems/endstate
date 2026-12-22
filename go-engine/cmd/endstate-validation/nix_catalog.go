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
	"os/exec"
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
	flags.BoolVar(&requirePrebuilt, "require-prebuilt", false, "fail when a free package has no prebuilt copy in the public cache")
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
	inputs, err := releaseinputs.Load()
	if err != nil {
		return writeCommandError(stdout, "invalid release inputs")
	}
	// Pass data through native string arguments, never through Nix source interpolation.
	catalogJSON, err := json.Marshal(entries)
	if err != nil {
		return writeCommandError(stdout, "cannot encode package catalog")
	}
	inputJSON, err := json.Marshal(inputs.Nixpkgs)
	if err != nil {
		return writeCommandError(stdout, "cannot encode release input")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "nix", "--extra-experimental-features", "nix-command flakes", "eval", "--json", "--expr", nixCatalogExpression,
		"--argstr", "system", system, "--argstr", "inputJSON", string(inputJSON), "--argstr", "catalogJSON", string(catalogJSON), "result")
	var result bytes.Buffer
	command.Stdout, command.Stderr = &result, stderr
	if err := command.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return writeCommandError(stdout, "Nix mapping evaluation failed")
	}
	if _, err := stdout.Write(result.Bytes()); err != nil {
		return 1
	}
	if !requirePrebuilt {
		return 0
	}
	problems, err := prebuiltProblems(result.Bytes(), sourceBuildsJSON, func(paths []string) ([]byte, error) {
		query := exec.CommandContext(ctx, "nix", append([]string{"--extra-experimental-features", "nix-command flakes",
			"path-info", "--json", "--store", publicCache}, paths...)...)
		query.Stderr = stderr
		return query.Output()
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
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

// sourceBuildsJSON lists, by attribute, the free packages that a person's
// machine has to build from source, each with the reason that is acceptable.
//
//go:embed nix_source_builds.json
var sourceBuildsJSON []byte

// prebuiltProblems names each free package that the public cache cannot serve at
// the pinned revision and that has no listed reason, and each listed package that
// no longer needs its entry. A package the cache lacks was not built there: a
// person's machine compiles it, and may fail.
func prebuiltProblems(evaluated, exceptions []byte, query func(paths []string) ([]byte, error)) ([]string, error) {
	var result struct {
		Mappings []struct {
			Attribute string   `json:"attribute"`
			Status    string   `json:"status"`
			OutPaths  []string `json:"outPaths"`
			Free      bool     `json:"free"`
		} `json:"mappings"`
	}
	if err := json.Unmarshal(evaluated, &result); err != nil {
		return nil, fmt.Errorf("read mapping evidence: %w", err)
	}
	var reasons map[string]string
	if err := json.Unmarshal(exceptions, &reasons); err != nil {
		return nil, fmt.Errorf("read source build list: %w", err)
	}
	needed := map[string][]string{}
	var paths []string
	for _, mapping := range result.Mappings {
		if mapping.Status == "available" && mapping.Free && needed[mapping.Attribute] == nil {
			needed[mapping.Attribute] = mapping.OutPaths
			paths = append(paths, mapping.OutPaths...)
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("the mapping evidence lists no free package")
	}
	answer, err := query(paths)
	if err != nil {
		return nil, fmt.Errorf("query the public cache: %w", err)
	}
	var known map[string]json.RawMessage
	if err := json.Unmarshal(answer, &known); err != nil {
		return nil, fmt.Errorf("read the public cache answer: %w", err)
	}
	var problems []string
	for attribute, outputs := range needed {
		prebuilt := true
		for _, output := range outputs {
			info, answered := known[output]
			if !answered {
				info, answered = known[strings.TrimPrefix(output, "/nix/store/")]
			}
			if !answered {
				return nil, fmt.Errorf("the public cache gave no answer for %s", output)
			}
			prebuilt = prebuilt && string(info) != "null"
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
