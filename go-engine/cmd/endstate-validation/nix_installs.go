// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// nixInstall is a module's Linux install that Nix carries out.
type nixInstall struct {
	ID             string `json:"id"`
	Attribute      string `json:"attribute"`
	RequiresUnfree bool   `json:"-"`
}

// moduleNixInstalls reads the Linux installs that the repository's modules hand
// to Nix, ordered by module.
func moduleNixInstalls(repo string) ([]nixInstall, error) {
	catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(repo)
	if err != nil {
		return nil, err
	}
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == "error" {
			return nil, fmt.Errorf("%s: %s", diagnostic.FilePath, diagnostic.Message)
		}
	}
	var installs []nixInstall
	for id, module := range catalog {
		install := module.Platforms["linux"].Install
		if install == nil || install.Driver != "" && install.Driver != "nix" {
			continue
		}
		installs = append(installs, nixInstall{ID: id, Attribute: install.Ref, RequiresUnfree: install.RequiresUnfree})
	}
	sort.Slice(installs, func(i, j int) bool { return installs[i].ID < installs[j].ID })
	return installs, nil
}

// nixEvidence is what the pinned revision says about one attribute.
type nixEvidence struct {
	ID        string   `json:"id"`
	Attribute string   `json:"attribute"`
	Status    string   `json:"status"`
	Unfree    bool     `json:"unfree"`
	OutPaths  []string `json:"outPaths"`
}

// installProblems names each module install that the pinned revision cannot
// carry out, and each whose nonfree consent differs from what nixpkgs says. A
// package may leave the ARM architecture out, but not the desktop's.
func installProblems(evaluated []byte, declared []nixInstall, system string) ([]string, error) {
	var result struct {
		Installs []nixEvidence `json:"installs"`
	}
	if err := json.Unmarshal(evaluated, &result); err != nil {
		return nil, fmt.Errorf("read install evidence: %w", err)
	}
	answers := map[string]nixEvidence{}
	for _, answer := range result.Installs {
		answers[answer.ID] = answer
	}
	var problems []string
	for _, install := range declared {
		answer, found := answers[install.ID]
		if !found {
			return nil, fmt.Errorf("the install evidence has no answer for %s", install.ID)
		}
		name := install.ID + ": " + install.Attribute
		switch answer.Status {
		case "available":
		case "unavailable":
			if system == "x86_64-linux" {
				problems = append(problems, name+" does not run on "+system)
			}
		case "missing":
			problems = append(problems, name+" does not exist at the pinned revision")
			continue
		default:
			problems = append(problems, name+" is "+answer.Status+" at the pinned revision")
		}
		switch {
		case answer.Unfree && !install.RequiresUnfree:
			problems = append(problems, name+" is not free, so its install needs requiresUnfree")
		case !answer.Unfree && install.RequiresUnfree:
			problems = append(problems, name+" is free, so its install must not ask with requiresUnfree")
		}
	}
	return problems, nil
}

// storeNode is one file of a store path, as a binary cache lists it.
type storeNode struct {
	Type    string                `json:"type"`
	Target  string                `json:"target"`
	Entries map[string]*storeNode `json:"entries"`
}

// profileSkips reports whether a profile leaves this file of a package out, as
// Nix does when it builds one.
func profileSkips(file string) bool {
	if strings.HasPrefix(path.Base(file), ".") {
		return true
	}
	for _, suffix := range []string{"/propagated-build-inputs", "/nix-support", "/perllocal.pod", "/log", "/info/dir", "/manifest.nix", "/manifest.json"} {
		if strings.HasSuffix("/"+file, suffix) {
			return true
		}
	}
	return false
}

// sharesAProfile reports whether one profile can hold both files at one path.
// Directories merge. A link may point at a directory, which a list does not say,
// so a link beside a directory is not judged.
func sharesAProfile(a, b *storeNode) bool {
	switch {
	case a.Type == "directory" && b.Type == "directory":
		return true
	case a.Type == "directory":
		return b.Type == "symlink"
	case b.Type == "directory":
		return a.Type == "symlink"
	}
	return a.Type == "symlink" && b.Type == "symlink" && path.IsAbs(a.Target) && a.Target == b.Target
}

// profileClashes names each pair of attributes whose packages bring a different
// file to the same place in a profile, so that no profile can hold both. It also
// returns the attributes that it could not compare in full, because the cache
// lists no files for one of their outputs.
func profileClashes(evaluated []byte, listOf func(storePath string) (*storeNode, error)) (clashes, unlisted []string, err error) {
	var result struct {
		Mappings []nixEvidence `json:"mappings"`
		Installs []nixEvidence `json:"installs"`
	}
	if err := json.Unmarshal(evaluated, &result); err != nil {
		return nil, nil, fmt.Errorf("read install evidence: %w", err)
	}
	outputs := map[string][]string{}
	for _, answer := range append(result.Mappings, result.Installs...) {
		if answer.Status == "available" {
			outputs[answer.Attribute] = answer.OutPaths
		}
	}
	attributes := make([]string, 0, len(outputs))
	for attribute := range outputs {
		attributes = append(attributes, attribute)
	}
	sort.Strings(attributes)

	type owned struct {
		attribute string
		node      *storeNode
	}
	owners := map[string][]owned{}
	for _, attribute := range attributes {
		complete := true
		for _, output := range outputs[attribute] {
			root, err := listOf(output)
			if err != nil {
				return nil, nil, fmt.Errorf("list the files of %s: %w", attribute, err)
			}
			if root == nil {
				complete = false
				continue
			}
			var walk func(prefix string, node *storeNode)
			walk = func(prefix string, node *storeNode) {
				for name, child := range node.Entries {
					file := path.Join(prefix, name)
					if profileSkips(file) {
						continue
					}
					owners[file] = append(owners[file], owned{attribute, child})
					walk(file, child)
				}
			}
			walk("", root)
		}
		if !complete {
			unlisted = append(unlisted, attribute)
		}
	}

	files := map[string][]string{}
	for file, held := range owners {
		for i, first := range held {
			for _, second := range held[i+1:] {
				if first.attribute != second.attribute && !sharesAProfile(first.node, second.node) {
					pair := first.attribute + " and " + second.attribute
					files[pair] = append(files[pair], file)
				}
			}
		}
	}
	for pair, shared := range files {
		sort.Strings(shared)
		clash := pair + " both bring " + shared[0]
		if len(shared) > 1 {
			clash += fmt.Sprintf(" and %d more", len(shared)-1)
		}
		clashes = append(clashes, clash)
	}
	sort.Strings(clashes)
	return clashes, unlisted, nil
}

// storeListAt returns the files of storePath from a binary cache's list, or
// nothing when the cache has no list for it.
func storeListAt(ctx context.Context, cache, storePath string, decompress func(encoding string, body []byte) ([]byte, error)) (*storeNode, error) {
	hash, _, _ := strings.Cut(path.Base(storePath), "-")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, cache+"/"+hash+".ls", nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", request.URL, response.Status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" {
		if body, err = decompress(encoding, body); err != nil {
			return nil, fmt.Errorf("read %s: %w", request.URL, err)
		}
	}
	var list struct {
		Root *storeNode `json:"root"`
	}
	if err := json.Unmarshal(body, &list); err != nil || list.Root == nil {
		return nil, fmt.Errorf("%s is not a file list: %v", request.URL, err)
	}
	return list.Root, nil
}

// decompressWithTool unpacks a list with the tool of its encoding. The cache
// sends encodings that Go's standard library does not read.
func decompressWithTool(encoding string, body []byte) ([]byte, error) {
	tool, found := map[string]string{"zstd": "zstd", "br": "brotli", "xz": "xz"}[encoding]
	if !found {
		return nil, fmt.Errorf("unknown encoding %q", encoding)
	}
	command := exec.Command(tool, "-d", "-c")
	command.Stdin = bytes.NewReader(body)
	return command.Output()
}
