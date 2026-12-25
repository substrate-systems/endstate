// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"slices"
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
	Priority  int      `json:"priority"`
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

// profileEntry is what one package brings to one place of a profile.
type profileEntry struct {
	attribute string
	priority  int
	file      string // where it is in the store, with no link before the last part
	node      *storeNode
}

func (e profileEntry) folder() bool { return e.node.Type == "directory" }

// refuses reports whether Nix cannot build a profile with both entries at one
// place (createLinks in Nix's buildenv.cc). Folders merge. Packages of one
// priority cannot bring anything else to one place, not even two links to one
// file. Of two priorities the lower number goes first and its file stays; only a
// folder that follows that file stops the profile.
func refuses(a, b profileEntry) bool {
	switch {
	case a.folder() && b.folder():
		return false
	case a.priority == b.priority:
		return true
	case a.priority < b.priority:
		return b.folder()
	default:
		return a.folder()
	}
}

const (
	storeDir = "/nix/store/"
	maxLinks = 40
)

// errUnread means that the lists cannot say what a link points at.
var errUnread = errors.New("the target of a link is not listed")

// followStorePath returns what a store path names and where that is, following
// every link on the way as stat does. It returns no node for a link that points
// at nothing, which a profile leaves out.
func followStorePath(file string, listOf func(string) (*storeNode, error), links int) (*storeNode, string, error) {
	rest, inStore := strings.CutPrefix(file, storeDir)
	parts := strings.Split(rest, "/")
	if !inStore || parts[0] == "" || parts[0] == ".." {
		return nil, "", errUnread
	}
	at := storeDir + parts[0]
	node, err := listOf(at)
	if err != nil {
		return nil, "", err
	}
	if node == nil {
		return nil, "", errUnread
	}
	var above []*storeNode
	for i := 1; ; i++ {
		if node.Type == "symlink" {
			if links == 0 {
				return nil, "", errUnread
			}
			target := node.Target
			if !path.IsAbs(target) {
				target = path.Dir(at) + "/" + target
			}
			return followStorePath(strings.Join(append([]string{target}, parts[i:]...), "/"), listOf, links-1)
		}
		if i == len(parts) {
			return node, at, nil
		}
		switch part := parts[i]; part {
		case "", ".":
		case "..":
			if len(above) == 0 { // out of this store path
				return followStorePath(storeDir+strings.Join(parts[i+1:], "/"), listOf, links)
			}
			node, above, at = above[len(above)-1], above[:len(above)-1], path.Dir(at)
		default:
			child := node.Entries[part]
			if child == nil {
				return nil, "", nil
			}
			above = append(above, node)
			node, at = child, at+"/"+part
		}
	}
}

// profileClashes names each pair of attributes whose packages no one profile can
// hold, with the places where Nix would stop. It also returns what it could not
// compare: each attribute with an output that the cache lists no files for, and
// each place where a link leads to a target that no list covers.
func profileClashes(evaluated []byte, listOf func(storePath string) (*storeNode, error)) (clashes, unlisted, unjudged []string, err error) {
	var result struct {
		Mappings []nixEvidence `json:"mappings"`
		Installs []nixEvidence `json:"installs"`
	}
	if err := json.Unmarshal(evaluated, &result); err != nil {
		return nil, nil, nil, fmt.Errorf("read install evidence: %w", err)
	}
	answers := append(result.Mappings, result.Installs...)
	sort.SliceStable(answers, func(i, j int) bool { return answers[i].Attribute < answers[j].Attribute })
	// A profile takes each store path once, whatever number of names it has.
	packages := map[string]profileEntry{}
	for _, answer := range answers {
		if answer.Status != "available" {
			continue
		}
		for _, output := range answer.OutPaths {
			held, found := packages[output]
			if !found {
				held = profileEntry{attribute: answer.Attribute, priority: answer.Priority, file: output}
			}
			held.priority = min(held.priority, answer.Priority)
			packages[output] = held
		}
	}
	outputs := make([]string, 0, len(packages))
	for output := range packages {
		outputs = append(outputs, output)
	}
	sort.Strings(outputs)

	lists := map[string]*storeNode{}
	listed := func(storePath string) (*storeNode, error) {
		if root, asked := lists[storePath]; asked {
			return root, nil
		}
		root, err := listOf(storePath)
		if err != nil {
			return nil, fmt.Errorf("list the files of %s: %w", storePath, err)
		}
		lists[storePath] = root
		return root, nil
	}

	shared, unread := map[string]map[string]bool{}, map[string]map[string]bool{}
	note := func(into map[string]map[string]bool, name, file string) {
		if into[name] == nil {
			into[name] = map[string]bool{}
		}
		into[name][file] = true
	}
	var merge func(place string, folders []profileEntry) error
	merge = func(place string, folders []profileEntry) error {
		named := map[string][]profileEntry{}
		for _, folder := range folders {
			for name, child := range folder.node.Entries {
				if !profileSkips(path.Join(place, name)) {
					named[name] = append(named[name], profileEntry{folder.attribute, folder.priority, folder.file + "/" + name, child})
				}
			}
		}
		for name, entries := range named {
			if len(entries) < 2 {
				continue // one package alone brings it, so nothing can stop the profile
			}
			file := path.Join(place, name)
			clash := func(a, b profileEntry) {
				pair := []string{a.attribute, b.attribute}
				sort.Strings(pair)
				note(shared, pair[0]+" and "+pair[1], file)
			}
			var held, inner []profileEntry
			for _, entry := range entries {
				node, at, err := followStorePath(entry.file, listed, maxLinks)
				switch {
				case errors.Is(err, errUnread):
					note(unread, entry.attribute, file)
				case err != nil:
					return err
				case node != nil:
					entry.node, entry.file = node, at
					held = append(held, entry)
				}
			}
			for i, first := range held {
				if first.folder() {
					inner = append(inner, first)
				}
				for _, second := range held[i+1:] {
					if refuses(first, second) {
						clash(first, second)
					}
				}
			}
			// Two folders of lower numbers leave a real folder behind, and no file
			// can take its place.
			for _, entry := range held {
				if entry.folder() {
					continue
				}
				var before []profileEntry
				for _, folder := range inner {
					if folder.priority < entry.priority {
						before = append(before, folder)
					}
				}
				if len(before) > 1 {
					for _, folder := range before {
						clash(folder, entry)
					}
				}
			}
			if len(inner) > 1 {
				if err := merge(file, inner); err != nil {
					return err
				}
			}
		}
		return nil
	}

	var roots []profileEntry
	for _, output := range outputs {
		entry := packages[output]
		node, at, err := followStorePath(output, listed, maxLinks)
		switch {
		case errors.Is(err, errUnread):
			unlisted = append(unlisted, entry.attribute)
		case err != nil:
			return nil, nil, nil, err
		case node != nil && node.Type == "directory": // Nix leaves a package that is a file out
			entry.node, entry.file = node, at
			roots = append(roots, entry)
		}
	}
	if err := merge("", roots); err != nil {
		return nil, nil, nil, err
	}
	slices.Sort(unlisted)
	return inPlaces(shared, " both bring "), slices.Compact(unlisted), inPlaces(unread, " at "), nil
}

// inPlaces writes one line for each name: its first place and how many more.
func inPlaces(found map[string]map[string]bool, word string) []string {
	var lines []string
	for name, files := range found {
		sorted := make([]string, 0, len(files))
		for file := range files {
			sorted = append(sorted, file)
		}
		sort.Strings(sorted)
		line := name + word + sorted[0]
		if len(sorted) > 1 {
			line += fmt.Sprintf(" and %d more", len(sorted)-1)
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return lines
}

// acceptedClash is a pair of attributes that no one profile can hold and that
// stays advertised all the same, with the reason.
type acceptedClash struct {
	first, second, reason string // first sorts before second, as in a clash line
}

// acceptedClashes holds only clashes between files. The engine learns those from
// Nix: it installs the package that a setup names first, leaves the other out and
// tells the person which one already provides its files.
var acceptedClashes = []acceptedClash{
	{"jdk17", "temurin-jre-bin-8", "two versions of Java, and a person can want either"},
}

// judgeClashes splits the clashes into problems and those that a row accepts. A
// row whose pair no longer clashes is a problem too, so the list cannot outlive
// its reason.
func judgeClashes(clashes []string, rows []acceptedClash) (problems, accepted []string) {
	used := make([]bool, len(rows))
	for _, clash := range clashes {
		row := slices.IndexFunc(rows, func(row acceptedClash) bool {
			return strings.HasPrefix(clash, row.first+" and "+row.second+" both bring ")
		})
		if row < 0 {
			problems = append(problems, clash)
			continue
		}
		used[row] = true
		accepted = append(accepted, clash+" ("+rows[row].reason+")")
	}
	for i, row := range rows {
		if !used[i] {
			problems = append(problems, row.first+" and "+row.second+": listed in acceptedClashes, but no clash of theirs was found; remove the row")
		}
	}
	return problems, accepted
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
