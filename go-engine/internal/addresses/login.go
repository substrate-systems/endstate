// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package addresses says whether an address holds a password or a token. A capture is a
// file that a person can give to somebody else, so it keeps no such address.
package addresses

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// tokenStarts are the fixed beginnings of the access tokens of well-known services.
var tokenStarts = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:gh[opsur]_|github_pat_|gl[a-z]{2,6}-[a-z0-9_-]{10}|hf_[a-z0-9]{10}|xox[a-z]-|sk-[a-z0-9_-]{10}|npm_[a-z0-9]{10}|pypi-[a-z0-9_-]{10}|atbb[a-z0-9]{10}|atatt[a-z0-9]{10}|dckr_pat_|eyj[a-z0-9_-]{10}|akia[a-z0-9]{12}|asia[a-z0-9]{12})`)

// HoldsLogin says whether text has an address with a password or a token in it: as the user
// information before the host, or in a query or fragment. A plain user name, as in
// ssh://git@host, is none. Over HTTP a name that stands alone before the host is the whole
// login, so it counts as one unless it is git or the path has it too. text can be one address or a longer text with addresses in it.
func HoldsLogin(text string) bool {
	return holdsLogin(text, 0)
}

func holdsLogin(text string, depth int) bool {
	if depth > 4 {
		return true // an address in an address in an address: nothing real is lost
	}
	for _, field := range strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'`<>", r)
	}) {
		if fieldHoldsLogin(field, depth) {
			return true
		}
	}
	return false
}

func fieldHoldsLogin(field string, depth int) bool {
	field = strings.ReplaceAll(field, `\`, "/") // as browsers and some tools read it
	field = fewSlashes.ReplaceAllString(field, "$1//$2")
	address := strings.Contains(field, "//")
	for rest := field; ; {
		scheme, after, found := strings.Cut(rest, "//")
		if !found {
			break
		}
		end := strings.IndexAny(after, "/?#")
		if end < 0 {
			end = len(after)
		}
		if authorityHoldsLogin(after[:end], after[end:]) || webScheme.MatchString(scheme) && loneLogin(after[:end], after[end:]) {
			return true
		}
		rest = after
	}
	// scp-like and shorthand addresses have a scheme or a user, but no authority.
	scheme := strings.IndexByte(field, ':')
	if !address && scheme < 0 {
		return false
	}
	if tokenStarts.MatchString(unescape(field)) {
		return true
	}
	start := strings.IndexAny(field, "?#;")
	if start < 0 {
		return false
	}
	for _, part := range strings.FieldsFunc(field[start+1:], func(r rune) bool { return strings.ContainsRune("?&;#", r) }) {
		name, value, found := strings.Cut(part, "=")
		if !found || strings.TrimSpace(unescape(value)) == "" {
			continue
		}
		if namesLogin(lettersAndDigits(unescape(name))) || holdsLogin(unescape(value), depth+1) {
			return true
		}
	}
	return false
}

// authorityHoldsLogin looks at what lies between the slashes and the path. rest is what
// follows: a password can itself have a slash in it when nobody escaped it.
func authorityHoldsLogin(authority, rest string) bool {
	at := strings.LastIndexByte(authority, '@')
	if at < 0 {
		host := authority
		if i := strings.LastIndexByte(host, ']'); i >= 0 {
			host = host[i+1:]
		}
		_, port, found := strings.Cut(host, ":")
		return found && strings.Trim(port, "0123456789") != "" && strings.Contains(rest, "@")
	}
	user := unescape(authority[:at])
	return strings.Contains(user, ":") || looksLikeToken(user)
}

// fewSlashes finds a web address with one slash or none after its scheme, which some programs take too.
var fewSlashes = regexp.MustCompile(`(?i)^((?:[a-z]+\+)?https?:)/?([^/])`)

var webScheme = regexp.MustCompile(`(?i)https?:$`)

// loneLogin says whether the user information of a web address is an access key without a
// name. An address that names the owner of the path a second time, as the ones that some
// code hosts offer for copying, tells nothing new.
func loneLogin(authority, rest string) bool {
	at := strings.LastIndexByte(authority, '@')
	if at < 0 {
		return false
	}
	user := unescape(authority[:at])
	if user == "" || strings.EqualFold(user, "git") {
		return false
	}
	path, _, _ := strings.Cut(rest, "?")
	path, _, _ = strings.Cut(path, "#")
	return !slices.ContainsFunc(strings.Split(path, "/"), func(name string) bool { return strings.EqualFold(strings.TrimPrefix(unescape(name), "~"), user) })
}

func looksLikeToken(user string) bool {
	if len(user) >= 32 || tokenStarts.MatchString(user) {
		return true
	}
	return len(user) >= 20 && strings.ContainsAny(user, "0123456789") && strings.IndexFunc(user, unicode.IsLetter) >= 0
}

func unescape(text string) string {
	for range 3 {
		plain, err := url.PathUnescape(text)
		if err != nil || plain == text {
			break
		}
		text = plain
	}
	return text
}
