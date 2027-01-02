// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// endstate-notices writes THIRD-PARTY-NOTICES, the licences of the works by others that a
// release holds. Run it after a dependency comes, goes or changes its licence. It is release
// tooling and no command of the engine runs it.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const noticesFile = "THIRD-PARTY-NOTICES"

// targets are the systems that .github/workflows/release.yml builds the engine for.
var targets = []struct{ goos, goarch, name string }{
	{"linux", "amd64", "Linux"},
	{"linux", "arm64", "Linux"},
	{"darwin", "amd64", "macOS"},
	{"darwin", "arm64", "macOS"},
	{"windows", "amd64", "Windows"},
}

// A work is one thing by others that a release holds.
type work struct {
	name    string
	licence string
	systems []string
	text    string
}

//go:embed texts
var texts embed.FS

// fixed are the works that no licence file beside a compiled package speaks for.
// TestEveryCopyrightHolderIsNamed finds a new one in the compiled files.
var fixed = []struct{ name, licence, file string }{
	{"Go standard library and runtime", "BSD-3-Clause", "go.txt"},
	{"Go standard library: parts of math, from Cephes", "free use, see the text", "go-math-cephes.txt"},
	{"Go standard library: parts of math, from FreeBSD", "SunPro", "go-math-sunpro.txt"},
	{"Go standard library: field arithmetic by fiat-crypto", "BSD-1-Clause", "go-fiat-crypto.txt"},
	{"Go runtime: memmove, from Inferno", "MIT", "go-memmove.txt"},
	{"Go standard library: debug/elf, from FreeBSD", "BSD-2-Clause", "go-debug-elf.txt"},
	{"Unicode data in the Go standard library", "Unicode-3.0", "unicode.txt"},
	{"filippo.io/age: bech32, from the reference code of BIP 173", "MIT", "age-bech32.txt"},
	{"Home Manager: names of programs and options in catalog/home-manager", "MIT", "home-manager.txt"},
	{"Windows Package Manager community repository: descriptions of packages in catalog/app-descriptions.json", "MIT", "winget-pkgs.txt"},
	{"Homebrew core and cask: descriptions of packages and names of casks in catalog/app-descriptions.json", "BSD-2-Clause", "homebrew.txt"},
}

const header = `THIRD-PARTY NOTICES

Endstate itself is under the Apache License, Version 2.0: see LICENSE and NOTICE.
A release of the Endstate engine also holds the works below. Each keeps its own licence.
A work is in the program for every system unless its line names the systems.

This file is generated. To change it, run "go run ./cmd/endstate-notices" in go-engine/.
`

func main() {
	if err := run(".."); err != nil {
		fmt.Fprintln(os.Stderr, "endstate-notices:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	packages, err := compiled(root)
	if err != nil {
		return err
	}
	content, err := notices(root, packages)
	if err != nil {
		return err
	}
	return safepath.AtomicWriteFile(filepath.Join(root, noticesFile), content, 0o644)
}

// A pkg is one package that is compiled into the engine, as `go list` describes it.
type pkg struct {
	ImportPath, Dir                     string
	GoFiles, SFiles, HFiles, EmbedFiles []string
	Module                              *struct {
		Path, Dir string
		Main      bool
	}
	systems []string
}

// compiled lists the packages of the engine for every released system. go.mod is no such
// list: it also names what only tests use, and a package may belong to one system.
func compiled(root string) (map[string]*pkg, error) {
	all := map[string]*pkg{}
	for _, target := range targets {
		cmd := exec.Command("go", "list", "-deps", "-json", "./cmd/endstate")
		cmd.Dir = filepath.Join(root, "go-engine")
		cmd.Env = append(os.Environ(), "GOOS="+target.goos, "GOARCH="+target.goarch, "CGO_ENABLED=0")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list for %s/%s: %w\n%s", target.goos, target.goarch, err, stderr.String())
		}
		for decoder := json.NewDecoder(bytes.NewReader(out)); ; {
			found := &pkg{}
			if err := decoder.Decode(found); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, err
			}
			known := all[found.ImportPath]
			if known == nil {
				known = found
				all[found.ImportPath] = known
			} else {
				known.GoFiles = append(known.GoFiles, found.GoFiles...)
				known.SFiles = append(known.SFiles, found.SFiles...)
				known.HFiles = append(known.HFiles, found.HFiles...)
				known.EmbedFiles = append(known.EmbedFiles, found.EmbedFiles...)
			}
			if !slices.Contains(known.systems, target.name) {
				known.systems = append(known.systems, target.name)
			}
		}
	}
	return all, nil
}

var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([.-].*)?$`)

func notices(root string, packages map[string]*pkg) ([]byte, error) {
	works := map[string]*work{}
	add := func(name, licence, text string, systems []string) {
		known := works[name]
		if known == nil {
			known = &work{name: name, licence: licence, text: clean(text)}
			works[name] = known
		}
		for _, system := range systems {
			if !slices.Contains(known.systems, system) {
				known.systems = append(known.systems, system)
			}
		}
	}

	for _, p := range packages {
		if p.Module == nil || p.Module.Main {
			continue
		}
		// From the package up to its module: a folder inside a module can have its own licence.
		found := false
		for dir, name := p.Dir, p.ImportPath; ; dir, name = filepath.Dir(dir), path.Dir(name) {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				if entry.IsDir() || !licenceFile.MatchString(entry.Name()) {
					continue
				}
				text, err := os.ReadFile(filepath.Join(dir, entry.Name()))
				if err != nil {
					return nil, err
				}
				label := name
				licence := "notice"
				if patents := strings.HasPrefix(strings.ToLower(entry.Name()), "patents"); patents || strings.HasPrefix(strings.ToLower(entry.Name()), "notice") {
					if patents {
						licence = "patent grant"
					}
					label += " (" + entry.Name() + ")"
				} else if licence, err = licenceOf(string(text)); err != nil {
					return nil, fmt.Errorf("%s, %s: %w", name, entry.Name(), err)
				} else {
					found = true
				}
				add(label, licence, string(text), p.systems)
			}
			if name == p.Module.Path {
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%s has no licence file", p.Module.Path)
		}
	}

	for _, one := range fixed {
		text, err := texts.ReadFile("texts/" + one.file)
		if err != nil {
			return nil, err
		}
		add(one.name, one.licence, string(text), systemNames())
	}
	// Some builds of Go come without the file, so the text is kept here and compared if it can be.
	//lint:ignore SA1019 this tool runs only where Go is installed, with `go run`
	if theirs, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "LICENSE")); err == nil {
		if clean(string(theirs)) != works["Go standard library and runtime"].text {
			return nil, errors.New("the licence of Go has changed: replace texts/go.txt")
		}
	}
	// One file of go-keyring is under another licence than its module.
	apache, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil {
		return nil, err
	}
	head, err := texts.ReadFile("texts/go-keyring-darwin.txt")
	if err != nil {
		return nil, err
	}
	add("github.com/zalando/go-keyring: keyring_darwin.go", "Apache-2.0",
		clean(string(head))+"\n\n"+string(apache), []string{"macOS"})

	return render(works), nil
}

// render writes each text once, below the names of all works that it belongs to.
func render(works map[string]*work) []byte {
	groups := map[string][]*work{}
	for _, one := range works {
		groups[one.text] = append(groups[one.text], one)
	}
	byName := func(a, b *work) int {
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	}
	sorted := make([][]*work, 0, len(groups))
	for _, group := range groups {
		slices.SortFunc(group, byName)
		sorted = append(sorted, group)
	}
	slices.SortFunc(sorted, func(a, b []*work) int { return byName(a[0], b[0]) })

	var out strings.Builder
	out.WriteString(header)
	line := strings.Repeat("=", 80)
	for _, group := range sorted {
		fmt.Fprintf(&out, "\n%s\n", line)
		for _, one := range group {
			out.WriteString(one.name)
			if len(one.systems) < len(systemNames()) {
				slices.Sort(one.systems)
				fmt.Fprintf(&out, " (%s only)", strings.Join(one.systems, " and "))
			}
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "Licence: %s\n%s\n\n%s\n", group[0].licence, line, group[0].text)
	}
	return []byte(out.String())
}

func systemNames() []string {
	var names []string
	for _, target := range targets {
		if !slices.Contains(names, target.name) {
			names = append(names, target.name)
		}
	}
	return names
}

// licenceOf names the licence of a text. It knows only licences that a program under the
// Apache License 2.0 may hold, so a dependency with another one stops here for a person.
func licenceOf(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	has := func(part string) bool { return strings.Contains(text, part) }
	switch {
	case has("GNU ") || has("Mozilla Public License"):
	case has("Apache License Version 2.0"):
		return "Apache-2.0", nil
	case has("Permission is hereby granted, free of charge") && has("this permission notice shall be included"):
		return "MIT", nil
	case has("Redistributions in binary form must reproduce") && has("Neither the name"):
		return "BSD-3-Clause", nil
	case has("Redistributions in binary form must reproduce"):
		return "BSD-2-Clause", nil
	}
	return "", errors.New("unknown licence: read whether it allows this use, then add it to licenceOf")
}

func clean(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}
