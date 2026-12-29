// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// splitAuthority gives the user name, the password and the host. The host is empty when it is none, such as
// a variable.
func splitAuthority(authority string) (user, password, host string) {
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, password, _ = strings.Cut(authority[:at], ":")
		authority = authority[at+1:]
	}
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		return user, password, authority[:end+1]
	}
	end := strings.IndexFunc(authority, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-._", r)
	})
	if end < 0 {
		end = len(authority)
	}
	return user, password, strings.ToLower(authority[:end])
}

var (
	exampleHost = regexp.MustCompile(`(?:^|\.)example(?:\.(?:com|net|org|edu))?$`)
	digest      = regexp.MustCompile(`^(?:sha\d+|md5)$`) // name:tag@sha256:… is an image
)

// longestName is longer than every name that a query gives to a login.
const longestName = 64

// isPassword says whether value is long enough for a password in a query, where password=1 can be an option.
func isPassword(value string) bool {
	return utf8.RuneCountInString(value) >= 4 && !isPlaceholder(value)
}

// isKey says whether value looks like what a program made: no word and no number.
func isKey(value string) bool {
	return len(value) >= 8 && strings.ContainsAny(value, "0123456789") && strings.IndexFunc(value, unicode.IsLetter) >= 0 && !isPlaceholder(value)
}

var (
	// standIn is for a value that is a variable, a sign for a text or a search pattern as a whole. A password
	// can have each of these signs in it.
	standIn = regexp.MustCompile(`^(?:` +
		`\$(?:[A-Z_][A-Z0-9_]*|[A-Za-z_]+|\d)(?::\w+)?|\$\([^()]*\)|[$#]?\{[^{}]*\}|\$?\{\{[^{}]*\}\}|` + // $NAME, $env:NAME, $(…), ${NAME}, {name}, {{…}}
		`%(?:[A-Z_][A-Z0-9_]*|[A-Za-z_]+)%|%(?:\d\$)?[a-z@]|%\(\w+\)[a-z]|` + // %NAME%, %s, %1$s, %(name)s
		`<[^<>]*>|\[[A-Za-z _-]*\]|\*|[xX]{3}[xX]*|\.{3}|…|•|:` +
		`)+$|^\(?(?:\.|\\[wS])[*+]\??\)?$|\[\^@`)
	// nosemgrep: ep-word-search-go -- a whole value in an address, not free text
	placeholderWord = regexp.MustCompile(`(?i)^(?:(?:your|the)?(?:password|passwd|passphrase|passcode|pass|pwd|pw|secret|token|key|apikey|apitoken|accesskey|accesstoken|authtoken|secretkey|value)(?:here)?|changeme|example|placeholder|redacted|removed|hidden|masked|none|null|undefined|true|false)$`)
	between         = strings.NewReplacer("-", "", "_", "", " ", "")
)

// isPlaceholder says whether value as a whole stands for another one.
func isPlaceholder(value string) bool {
	plain := unescape(value)
	return standIn.MatchString(value) || standIn.MatchString(plain) || placeholderWord.MatchString(between.Replace(plain))
}

func lettersAndDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}
