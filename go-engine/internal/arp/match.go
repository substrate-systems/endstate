// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package arp

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Known is an uninstall entry as an earlier reading named it. Each part can be missing.
type Known struct {
	Key, Publisher, Name, Version string
	Package                       bool // Name is the ID of a package, as in Entry
}

// Found is what a later list says about one Known.
type Found struct {
	// Entries are indexes of the list. None means that the list does not have the known entry.
	Entries []int
	// Sure is false when an entry could be the known one and nothing proves it.
	Sure bool
}

// OtherKey says that both readings name a key of the uninstall list and that the keys differ. A saved
// app that Match gave to such an entry followed a likeness.
func OtherKey(saved, now string) bool {
	saved, now = strings.TrimSpace(saved), strings.TrimSpace(now)
	return saved != "" && now != "" && !strings.EqualFold(saved, now)
}

// Match finds known entries in a later list. The key and the publisher name an entry, and so do the key and
// the name without the version, because a maker can change its name. Many installers write a new key with
// each version. So when no entry has them any more, the known entry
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
		now[j] = withNames(Known{entry.Key, entry.Publisher, entry.DisplayName, entry.DisplayVersion, entry.Package})
	}
	before := make([]named, len(known))
	wanted := map[int]int{}  // how many known entries could have become this one
	again := map[int][]int{} // the known entries that have the key and the name of this one, and another publisher
	for i := range known {
		if found[i].Sure {
			continue
		}
		before[i] = withNames(known[i])
		before[i].strict = known[i].Title()
		before[i].plain, before[i].loose = plainName(before[i].strict), looseName(before[i].strict)
		for j := range list {
			if !taken[j] && known[i].Is(list[j]) {
				again[j] = append(again[j], i)
			}
		}
	}
	for j, was := range again {
		if len(was) == 1 {
			found[was[0]] = Found{append(found[was[0]].Entries, j), true}
			taken[j] = true
		}
	}
	for i := range known {
		slices.Sort(found[i].Entries)
		if found[i].Sure {
			continue
		}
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

// Is says that entry has the key of k, and also its publisher or its name without the version. A maker can change its name,
// and the key with the name still names the app.
func (k Known) Is(entry Entry) bool {
	if strings.TrimSpace(k.Key) == "" || !same(k.Key, entry.Key) {
		return false
	}
	title := k.Title()
	return strings.TrimSpace(k.Publisher) != "" && same(k.Publisher, entry.Publisher) || title != "" && title == NameWithoutVersion(entry.DisplayName, entry.DisplayVersion)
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
	joined               [3]string // as joinedNames gives them
}

func withNames(entry Known) named {
	strict := NameWithoutVersion(entry.Name, entry.Version)
	return named{entry, strict, plainName(strict), looseName(strict), joinedNames(entry.Name, entry.Version)}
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
	return was.loose != "" && was.loose == now.loose || was.Package != now.Package && (was.Package && now.isWrittenAs(was.joined[0]) || now.Package && was.isWrittenAs(now.joined[0]))
}

// MayBeNamed says that name, such as the ID of a Chocolatey package, can be another writing of the name of
// an uninstall entry with this version. It is the one answer to whether a package and an entry can be one
// app by their names. They are compared without the version of the entry, the architecture, the spaces and
// the punctuation. A number in name stays: Python 3.12 is not the entry Python.
// Match has the same rule for a name with Package, so an app that this one hides is always one that Match
// finds possible. A name is never a proof.
func MayBeNamed(name, entry, version string) bool {
	return named{joined: joinedNames(entry, version)}.isWrittenAs(joinedNames(name, "")[0])
}

func (was named) isWrittenAs(name string) bool {
	return name != "" && slices.Contains(was.joined[:], name)
}

// joinedNames gives a name as one word: as it is, without a version number, and without a version such as r3
// that is a word of its own.
func joinedNames(name, version string) [3]string {
	join := func(text string) string {
		return strings.ToLower(noLetter.ReplaceAllString(WithoutArchitecture(text), ""))
	}
	words := strings.Fields(name)
	if _, err := strconv.Atoi(version); err != nil {
		words = slices.DeleteFunc(words, func(word string) bool { return strings.EqualFold(word, version) })
	}
	return [3]string{join(name), join(WithoutVersionNumber(name)), join(strings.Join(words, " "))}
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
	languageInName     = regexp.MustCompile(`\b[a-z]{2,3}-[A-Z]{2}\b`)
	shortLanguage      = regexp.MustCompile(`\(((?i:x64|x86|arm64)) ([a-z]{2,3}(?:-[a-z]{5,8})?)\)`) // as in "Example (x64 de)"
	wholeNumberInName  = regexp.MustCompile(`(?i)(\s(version\s*|v)?\d+([-+]\S*)?)+(\s|$)`)           // not at the start, where it is a part of the name
	emptyInName        = regexp.MustCompile(`\([\s,]*\)`)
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

// ProgramName is the name of an entry without its version, its architecture and its language.
func ProgramName(name string) string {
	name = WithoutVersionNumber(WithoutArchitecture(withoutLanguage(name)))
	name = emptyInName.ReplaceAllString(wholeNumberInName.ReplaceAllString(name, " "), " ")
	return strings.Join(strings.Fields(name), " ")
}

// MajorVersion is the first number of the name of an entry, else of its version.
func MajorVersion(name, version string) string {
	number := numberInName.FindString(WithoutArchitecture(name))
	if number == "" {
		number = numberInName.FindString(version)
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(number, "v"), ".")
	return major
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

// companyForm is how a company writes its legal form at the end of its name.
var companyForm = regexp.MustCompile(`(?i)[\s,-]+(?:a/?s|ab|ag|b\.?v|co|company|corp|corporation|e\.?v|gmbh|inc|incorporated|kg|limited|llc|ltd|oy|pbc|plc|pte|pty|s\.?a|s\.?r\.?[lo])\.?\s*$`)

// addressInName is the start of a web address. Some installers write their address as the publisher, or behind it.
var addressInName = regexp.MustCompile(`(?i)https?://(?:www\.)?|\bwww\.`)

// mailInName is the mail address that some installers write behind the name of a person.
var mailInName = regexp.MustCompile(`<[^<>@]*@[^<>]*>`)

// PublisherKey is the name of a publisher without what two writings of it differ in, so that "Example Ltd." and
// "EXAMPLE, Inc" are the same, and so are "Example, https://www.example.org" and "Example, example.org".
func PublisherKey(publisher string) string {
	publisher = addressInName.ReplaceAllString(mailInName.ReplaceAllString(publisher, ""), "")
	for {
		shorter := companyForm.ReplaceAllString(publisher, "")
		if shorter == publisher || NameKey(shorter) == "" {
			return NameKey(publisher)
		}
		publisher = shorter
	}
}

// ofStore describes the key of an entry that a store or a browser wrote: Steam, GOG or a web page that a browser shows
// as an app. Such an entry can have the name of any program.
var ofStore = regexp.MustCompile(`(?i)^(?:steam app \d+|\d+_is1|[0-9a-f]{32})$`)

// Judgement is what Judge says.
type Judgement int

const (
	Another  Judgement = iota // it is another program: of a store or a browser, or with more in its name and of another maker
	Doubtful                  // its name is the one of the program, and only its publisher is another one
	Named                     // nothing speaks against it, and only the name speaks for it
	Proven                    // it also shows the maker of the program
)

// Judge says whether an uninstall entry that has the name of a program is that program. It is the one answer to that
// question, so ask here and do not take the name for it. whole says that the name of the program is all of the name of
// the entry, without the version. madeBy says whether the program has a publisher, and is nil when nobody knows one. An
// entry without a publisher shows nothing. A maker can change its name, and the list of makers can be wrong, so another publisher alone is a question for the person and no answer.
func Judge(key, publisher string, whole bool, madeBy func(publisher string) bool) Judgement {
	switch {
	case ofStore.MatchString(strings.TrimSpace(key)):
		return Another
	case madeBy != nil && madeBy(publisher):
		return Proven
	case madeBy == nil || PublisherKey(publisher) == "":
		return Named
	case whole:
		return Doubtful
	}
	return Another
}

// AnyOf is the madeBy of a program with these publishers, as PublisherKey writes them.
func AnyOf(publishers []string) func(string) bool {
	if len(publishers) == 0 {
		return nil
	}
	return func(publisher string) bool { return slices.Contains(publishers, PublisherKey(publisher)) }
}

// NameKey is name without what two writings of it differ in, so that "Example Notes"
// and "example-notes" are the same, and "Example" and "Example++" are not.
func NameKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '+' || r == '#' {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// Language is the code in the name of an entry, such as "de" or "en-GB", or "".
func Language(name string) string {
	if found := shortLanguage.FindStringSubmatch(name); found != nil {
		return found[2]
	}
	return languageInName.FindString(name)
}

func withoutLanguage(name string) string {
	return languageInName.ReplaceAllString(shortLanguage.ReplaceAllString(name, "($1)"), " ")
}
