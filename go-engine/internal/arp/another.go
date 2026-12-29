// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

var (
	// ofStore is the key that a game store or a browser gives a game or a web app. Any program can have its name.
	ofStore       = regexp.MustCompile(`(?i)^(?:steam app \d+|\d+_is1|[0-9a-f]{32})$`)
	companyForm   = regexp.MustCompile(`(?i)[\s,-]+(?:a/?s|ab|ag|b\.?v|co|company|corp|corporation|e\.?v|gmbh|inc|incorporated|kg|limited|llc|ltd|oy|pbc|plc|pte|pty|s\.?a|s\.?r\.?[lo])\.?\s*$`)
	addressInName = regexp.MustCompile(`(?i)https?://(?:www\.)?|\bwww\.`)
)

// PublisherKey is publisher without what two writings of it differ in, such as "Ltd.".
func PublisherKey(publisher string) string {
	publisher = addressInName.ReplaceAllString(publisher, "")
	for {
		shorter := companyForm.ReplaceAllString(publisher, "")
		if shorter == publisher || NameKey(shorter) == "" {
			return NameKey(publisher)
		}
		publisher = shorter
	}
}

// Doubt is what speaks against an entry being the program whose name it has.
type Doubt int

const (
	NoDoubt      Doubt = iota // its publisher makes the program, or it shows none, or nobody knows who makes it
	OtherMaker                // it shows another publisher. A maker can get a new name, so it can be the program all the same.
	OtherProgram              // it has the key of a store or of a web page that a browser shows as an app
)

// DoubtOf judges an entry that has the name of a program. makers are the known publishers of that program.
func DoubtOf(key, publisher string, makers []string) Doubt {
	if ofStore.MatchString(strings.TrimSpace(key)) {
		return OtherProgram
	}
	known, own := false, PublisherKey(publisher)
	for _, maker := range makers {
		maker = PublisherKey(maker)
		if known = known || maker != ""; maker != "" && maker == own {
			return NoDoubt
		}
	}
	if known && own != "" {
		return OtherMaker
	}
	return NoDoubt
}

// What a name can have beside the program and a number.
var (
	forWhomInName       = regexp.MustCompile(`(?i)\((?:(?:current |all )?users?|machine|system|installed for [^()]*)\)`)
	beforeVersionInName = regexp.MustCompile(`(?i)\b(?:release|version) (v?[0-9])`)
	releaseInName       = regexp.MustCompile(`(?i)(\d\S*)\s+(?:(?:alpha|beta|preview|rc)[ .]?\d+|\(?(?:build|hotfix|patch|rev|revision|sp|update)[ .]?\d+\)?)(\s|$)`)
	stageInName         = regexp.MustCompile(`(?i)(\d+(?:\.\d+)+\S*)\s+(?:alpha|beta|preview|rc)(\s|$)`)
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
	name = WithoutArchitecture(languageInName.ReplaceAllString(WithoutInstallerWords(name), " "))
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
