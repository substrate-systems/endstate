// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// What a name can have beside the program and a number.
var (
	forWhomInName       = regexp.MustCompile(`(?i)\((?:(?:current |all )?users?|machine|system|installed for [^()]*)\)`)
	beforeVersionInName = regexp.MustCompile(`(?i)\b(?:release|version) (v?[0-9])`)
	// nosemgrep: ep-word-search-go -- what installers write around a version, not free text; a wrong guess costs a question
	releaseInName = regexp.MustCompile(`(?i)(\d\S*)\s+(?:(?:alpha|beta|preview|rc)[ .]?\d+|\(?(?:build|hotfix|patch|rev|revision|sp|update)[ .]?\d+\)?)(\s|$)`)
	// nosemgrep: ep-word-search-go -- what installers write around a version, not free text; a wrong guess costs a question
	stageInName = regexp.MustCompile(`(?i)(\d+(?:\.\d+)+\S*)\s+(?:alpha|beta|preview|rc)(\s|$)`)
)

// WithoutInstallerWords is name without whom the program is for and without the word before its version.
func WithoutInstallerWords(name string) string {
	return strings.TrimSpace(beforeVersionInName.ReplaceAllString(forWhomInName.ReplaceAllString(name, " "), "$1"))
}

// Program is the name of an entry without what differs between two copies of one program: its version with words
// such as "Beta 5" after the number, its architecture, its language and what an installer adds. A whole number
// stays, because "Example 2" can be another program than "Example 3", and so does a word before the version, as in
// "Example Beta 4.6".
func Program(name string) string {
	name = WithoutArchitecture(withoutLanguage(WithoutInstallerWords(name)))
	for _, words := range []*regexp.Regexp{releaseInName, stageInName, releaseInName} {
		name = words.ReplaceAllString(name, "$1$2")
	}
	return strings.Join(strings.Fields(emptyInName.ReplaceAllString(WithoutVersionNumber(name), " ")), " ")
}

// SameProgram says whether two entries are copies of one program by their names.
func SameProgram(a, b string) bool {
	program := NameKey(Program(a))
	return program != "" && program == NameKey(Program(b))
}

// NewerFirst orders two versions by all of their numbers.
func NewerFirst(a, b string) int {
	numbers := func(version string) (list []string) {
		for _, number := range digits.FindAllString(version, -1) {
			list = append(list, strings.TrimLeft(number, "0"))
		}
		return list
	}
	return slices.CompareFunc(numbers(b), numbers(a), func(x, y string) int {
		return cmp.Or(len(x)-len(y), strings.Compare(x, y))
	})
}

var digits = regexp.MustCompile(`\d+`)
