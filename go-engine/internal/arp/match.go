// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"regexp"
	"slices"
	"strings"
)

// Known is an uninstall entry as an earlier reading named it. Each part can be missing.
type Known struct{ Key, Publisher, Name, Version string }

// Found is what a later list says about one Known.
type Found struct {
	// Entries are indexes of the list. None means that the list does not have the known entry.
	Entries []int
	// Sure is false when an entry could be the known one and nothing proves it.
	Sure bool
}

// Match finds known entries in a later list. The key and the publisher name an entry. Many
// installers write a new key with each version. So when no entry has them any more, the known entry
// is the only new one with its publisher and its name without the version. Everything else that is
// like the known entry is not sure. The caller must then say neither that the app is gone nor that
// it is new.
//
// known must have everything that the earlier reading named, also the apps that the person left
// out: an entry that belongs to one Known is never a candidate for another.
func Match(known []Known, list []Entry) []Found {
	found := make([]Found, len(known))
	taken := make([]bool, len(list)) // by the known entry that has its key
	for i, was := range known {
		for j, entry := range list {
			if was.Key != "" && was.Publisher != "" && same(was.Key, entry.Key) && same(was.Publisher, entry.Publisher) {
				found[i] = Found{append(found[i].Entries, j), true}
				taken[j] = true
			}
		}
	}

	now := make([]named, len(list))
	for j, entry := range list {
		now[j] = withNames(Known{entry.Key, entry.Publisher, entry.DisplayName, entry.DisplayVersion})
	}
	before := make([]named, len(known))
	wanted := map[int]int{} // how many known entries could have become this one
	for i := range known {
		if found[i].Sure {
			continue
		}
		before[i] = named{known[i], known[i].Title(), "", ""}
		before[i].plain, before[i].loose = plainName(before[i].strict), looseName(before[i].strict)
		for j := range list {
			if !taken[j] && before[i].like(now[j]) {
				found[i].Entries = append(found[i].Entries, j)
				wanted[j]++
			}
		}
	}
	for i := range known {
		if !found[i].Sure && len(found[i].Entries) == 1 {
			j := found[i].Entries[0]
			found[i].Sure = wanted[j] == 1 && before[i].renamed(now[j])
		}
	}
	return found
}

// Title is the name without the version, as Match compares it. Without a version, each number with a
// dot counts as one.
func (k Known) Title() string {
	title := NameWithoutVersion(k.Name, k.Version)
	if strings.TrimSpace(k.Version) == "" {
		title = strings.Join(strings.Fields(WithoutVersionNumber(title)), " ")
	}
	return title
}

// named is an entry with its name as it is compared.
type named struct {
	Known
	strict, plain, loose string
}

func withNames(entry Known) named {
	strict := NameWithoutVersion(entry.Name, entry.Version)
	return named{entry, strict, plainName(strict), looseName(strict)}
}

// renamed says that now is was with another key, as far as two entries can say it.
func (was named) renamed(now named) bool {
	return was.samePublisher(now) && was.strict != "" && was.strict == now.strict
}

// like says whether now could be was.
func (was named) like(now named) bool {
	switch {
	case was.Key != "" && same(was.Key, now.Key): // with another publisher
		return true
	case was.strict == "":
		return was.samePublisher(now)
	case was.strict == now.strict, was.plain != "" && was.plain == now.plain:
		return true
	case was.Key == "" && strings.HasPrefix(now.strict, was.strict+" "): // a part of a package with several entries
		return true
	case strings.TrimSpace(was.Version) == "" && now.plain != "" && strings.HasPrefix(was.plain, now.plain+" ") && (was.samePublisher(now) || was.Publisher == "" || now.Publisher == ""):
		return true // the rest of the name can be a version such as "r3"
	}
	return was.loose != "" && was.loose == now.loose
}

func (was named) samePublisher(now named) bool {
	return was.Publisher != "" && same(was.Publisher, now.Publisher)
}

func same(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

var (
	architectureInName = regexp.MustCompile(`(?i)\b(x86[-_]64|x64|x86|amd64|arm64|win64|win32|(64|32)[- ]?bit)\b`)
	versionInName      = regexp.MustCompile(`(?i)\b(version\s*|v)?\d+(\.\d+)+\S*`)
	numberInName       = regexp.MustCompile(`\bv?\d+(\.\d+)*\b`)
	noLetter           = regexp.MustCompile(`[^\pL\pN+#]+`)
)

// WithoutVersionNumber is name without each number that has a dot. One number alone can be part of the name.
func WithoutVersionNumber(name string) string { return versionInName.ReplaceAllString(name, " ") }

// NameWithoutVersion is name in lower case without its version. version is what the entry gives as
// its version, and the name can have only the first parts of it, or more of them. Every other number
// stays, because it can be a part of the name.
func NameWithoutVersion(name, version string) string {
	version = strings.ToLower(strings.TrimSpace(version))
	words := slices.DeleteFunc(strings.Fields(strings.ToLower(name)), func(word string) bool {
		word = strings.TrimPrefix(strings.Trim(word, "()[]-,"), "v")
		return word == "" || version != "" && (word == version || strings.HasPrefix(version, word+".") || strings.HasPrefix(word, version+"."))
	})
	return strings.Join(words, " ")
}

// WithoutArchitecture is name without words such as x64.
func WithoutArchitecture(name string) string {
	return architectureInName.ReplaceAllString(name, " ")
}

// plainName leaves out the architecture. Another source can name the app without it.
func plainName(name string) string {
	return strings.TrimSpace(noLetter.ReplaceAllString(WithoutArchitecture(name), " "))
}

// looseName also leaves out the numbers, which can differ between two versions, and between two
// apps as well.
func looseName(name string) string {
	return plainName(numberInName.ReplaceAllString(WithoutArchitecture(name), " "))
}
