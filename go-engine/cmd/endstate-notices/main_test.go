// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

const root = "../../.."

var listed = sync.OnceValues(func() (map[string]*pkg, error) { return compiled(root) })

func TestTheNoticesAreCurrent(t *testing.T) {
	packages, err := listed()
	if err != nil {
		t.Fatal(err)
	}
	want, err := notices(root, packages)
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile(filepath.Join(root, noticesFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(have) != string(want) {
		t.Fatalf("%s is not current: run `go run ./cmd/endstate-notices` in go-engine/", noticesFile)
	}
}

var (
	copyright = regexp.MustCompile(`(?i)(?:copyright|©)(?:[\s,–-]|\(c\)|©|by|\d{4})*\d{4}(?:[\s,–-]|by|\d{4})*(.*)`)
	word      = regexp.MustCompile(`[\pL&.-]+`)
)

// holder gives the first two words of the name in a copyright line, or nothing.
func holder(line string) string {
	match := copyright.FindStringSubmatch(line)
	if match == nil {
		return ""
	}
	name, _, _ := strings.Cut(strings.ToLower(match[1]), "all rights reserved")
	words := word.FindAllString(strings.TrimPrefix(name, "the "), 2)
	return strings.Trim(strings.Join(words, " "), ".")
}

// Files inside a module, and inside the Go standard library, carry notices of others that the
// licence file of the module does not repeat.
func TestEveryCopyrightHolderIsNamed(t *testing.T) {
	packages, err := listed()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root, noticesFile))
	if err != nil {
		t.Fatal(err)
	}
	named := strings.ToLower(string(content))
	seen := map[string]bool{"": true, "substrate systems": true}
	files := 0
	for _, p := range packages {
		for _, list := range [][]string{p.GoFiles, p.SFiles, p.HFiles, p.EmbedFiles} {
			for _, name := range list {
				source, err := os.ReadFile(filepath.Join(p.Dir, name))
				if err != nil {
					t.Fatal(err)
				}
				files++
				for line := range strings.Lines(string(source)) {
					who := holder(line)
					if seen[who] {
						continue
					}
					seen[who] = true
					if !strings.Contains(named, who) {
						t.Errorf("%s in %s names %q, and %s does not: add the notice to `fixed`", name, p.ImportPath, who, noticesFile)
					}
				}
			}
		}
	}
	// Proof that the search sees the lines it is for.
	for _, who := range []string{"go authors", "sun microsystems", "lucent technologies", "stephen l", "google inc", "fiat-crypto authors", "alessio treglia", "takatoshi nakagawa"} {
		if !seen[who] {
			t.Errorf("no compiled file names %q among %d", who, files)
		}
	}
}

func TestLicenceOf(t *testing.T) {
	const (
		mit = "Permission is hereby granted, free of charge, to any person.\nThe above copyright notice and this\npermission notice shall be included in all copies."
		bsd = "Redistributions in binary form must reproduce the above copyright notice."
	)
	for text, want := range map[string]string{
		mit: "MIT",
		bsd: "BSD-2-Clause",
		bsd + "\nNeither the name of the holder may be used.": "BSD-3-Clause",
		"Apache License\n   Version 2.0, January 2004":        "Apache-2.0",
		"GNU GENERAL PUBLIC LICENSE Version 3":                "",
		"GNU LESSER GENERAL PUBLIC LICENSE\n" + mit:           "",
		"Mozilla Public License Version 2.0":                  "",
		"All rights reserved.":                                "",
	} {
		have, err := licenceOf(text)
		if have != want || (err == nil) != (want != "") {
			t.Errorf("licenceOf(%q) = %q, %v; want %q", text, have, err, want)
		}
	}
}
