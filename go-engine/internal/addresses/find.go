// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import (
	"bytes"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// SettingsHoldLogin says whether the text of a settings file has an address with a login.
//
// A person reads what comes of it, and stops reading a warning that is often wrong. So it is stricter than
// HoldsLogin: a placeholder, an example host and a name without a clear meaning are no login here. It finds
// most logins, not all, because a password can have each sign that ends an address.
func SettingsHoldLogin(text string) bool {
	const plainSign, escapedSign = "://", `:\/\/`
	after := func(sign string, start int) int {
		if at := strings.Index(text[start:], sign); at >= 0 {
			return start + at
		}
		return len(text)
	}
	plain, escaped := after(plainSign, 0), after(escapedSign, 0)
	one := address{markup: strings.HasPrefix(strings.TrimLeft(text, "\ufeff \t\r\n"), "<"), json: startOfJSON.MatchString(text)}
	for plain < len(text) || escaped < len(text) {
		begin, start := plain, plain+len(plainSign)
		if escaped < plain {
			begin, start = escaped, escaped+len(escapedSign)
			escaped = after(escapedSign, start)
		} else {
			plain = after(plainSign, start)
		}
		if one.read(text, begin, start, min(plain, escaped)) && one.holdsLogin() {
			return true
		}
	}
	return false
}

// startOfJSON tells JSON, with comments or without, from the [section] of a file of lines.
var startOfJSON = regexp.MustCompile(`^(?:[\s\x{feff}]|//[^\n]*\n|/\*(?s:.*?)\*/)*(?:\{|\[\s*(?:["{\[\]]|//|/\*)|"(?:[^"\\]|\\.)*"\s*$)`)

// address is an address in a text. The same one is used again for the next, to save memory.
type address struct {
	plain  []byte // behind the "://", as a program reads it
	next   int    // the place in the text behind the address
	end    int    // a sign here in plain ends the address, unless a password goes on behind it
	quoted bool   // the text has quotes around the address
	markup bool   // the text is XML
	json   bool   // the text is JSON, where \n in it is the end of a line. Elsewhere it is the \ of a domain and a name
	file   bool   // the address of a file, which has no login before the host
	query  bool   // the query of this address, or of one that this address stands in, has begun
}

// longestAddress is longer than every address that a program takes, and longestSecret than every password. They bound
// the time.
const (
	longestAddress = 1 << 16
	longestSecret  = 1 << 12
)

// read reads the address of text that has its "://" from begin to start, up to limit. It gives false when
// nothing says what kind of address it is.
func (a *address) read(text string, begin, start, limit int) bool {
	if a.next != begin {
		a.query = false // it does not begin in the address before it
	}
	a.plain, a.end = a.plain[:0], -1
	begin = len(strings.TrimSuffix(text[:begin], `\`)) // a properties file has http\://
	kind := begin
	for kind > 0 && begin-kind < longestName && isKindOfAddress(text[kind-1]) {
		kind--
	}
	if kind == begin || strings.IndexByte("+.-:", text[begin-1]) >= 0 {
		return false
	}
	a.file = strings.HasSuffix(strings.ToLower(text[kind:begin]), "file")

	quote, escapedQuote := byte(0), false
	switch before := text[:kind]; {
	case strings.HasSuffix(before, `\"`), strings.HasSuffix(before, "&quot;"):
		quote, escapedQuote = '"', true
	case kind > 0 && strings.IndexByte("\"'`", text[kind-1]) >= 0:
		quote = text[kind-1]
	}
	a.quoted = quote != 0

	at := start
	for limit = min(limit, start+longestAddress); at < limit; {
		sign, size := signAt(text[at:limit])
		if sign <= ' ' || sign == quote && (size == 1 || escapedQuote) {
			break
		}
		if !a.quoted && a.markup && size == 1 && strings.IndexByte("\"<>", sign) >= 0 {
			break
		}
		newLine := a.json && size == 1 && sign == '\\' && at+1 < limit && strings.IndexByte("nrt", text[at+1]) >= 0
		if a.end < 0 && (newLine || !a.quoted && strings.IndexByte("\"'`<>", sign) >= 0) {
			a.end = len(a.plain)
		}
		a.plain = append(a.plain, sign)
		at += size
	}
	a.next = at
	if a.end < 0 {
		a.end = len(a.plain)
	}
	return true
}

// isKindOfAddress says whether sign can stand before "://", as in jdbc:mysql:// and git+ssh://.
func isKindOfAddress(sign byte) bool {
	return 'a' <= sign && sign <= 'z' || 'A' <= sign && sign <= 'Z' || '0' <= sign && sign <= '9' || strings.IndexByte("+.-:", sign) >= 0
}

var entity = regexp.MustCompile(`^&#?\w{2,6};`)

// signAt gives the first sign of text, and the length that it has as JSON, XML, a shell or a properties file writes it.
func signAt(text string) (sign byte, size int) {
	switch text[0] {
	case '\\':
		if len(text) >= len(`\u0026`) && strings.HasPrefix(text, `\u00`) {
			if sign, err := strconv.ParseUint(text[4:6], 16, 7); err == nil {
				return byte(sign), 6
			}
		}
		if len(text) > 1 && strings.IndexByte("\"'`/\\:=#!", text[1]) >= 0 {
			return text[1], 2
		}
	case '&':
		if found := entity.FindString(text[:min(len(text), 10)]); found != "" {
			if plain := html.UnescapeString(found); len(plain) == 1 {
				return plain[0], len(found)
			}
		}
	}
	return text[0], 1
}

// holdsLogin says whether the address has a login, before the host or in the query.
func (a *address) holdsLogin() bool {
	if !bytes.ContainsAny(a.plain, "@?#;&") {
		return false
	}
	plain, end, at := string(a.plain), a.end, -1
	if !a.file {
		at = endOfUser(plain, end)
	}
	if at >= end {
		end = len(plain) // the password went on
	}
	path := end
	if next := strings.IndexAny(plain[at+1:end], "/?#"); next >= 0 {
		path = at + 1 + next
	}
	user, word, host := splitAuthority(plain[:path])
	example := exampleHost.MatchString(host)
	if usage, cut := strings.CutSuffix(word, "]"); cut && strings.HasSuffix(user, "[") && isPlaceholder(usage) {
		word = "" // [user[:password]@]host, as a manual writes it
	}
	if at >= 0 && !example && !digest.MatchString(host) && (word != "" && !isPlaceholder(word) && !standIn.MatchString(plain[:at]) || tokenStarts.MatchString(user) && isKey(user)) {
		return true
	}

	from := at + 1
	if !a.query {
		start := strings.IndexAny(plain[from:end], "?#;")
		if start < 0 || strings.HasSuffix(plain[from:from+start], "/badge.svg") {
			return false // the key of a badge is for everyone
		}
		from, a.query = from+start+1, true
	}
	if example {
		return false
	}
	for next := 0; from < end; from = next + 1 {
		next = end
		if stop := strings.IndexAny(plain[from:end], "?&;#"); stop >= 0 {
			next = from + stop
		}
		name, value, _ := strings.Cut(plain[from:next], "=")
		if len(name) > longestName || value == "" {
			continue // no name of a login, or no value of one
		}
		from += len(name) + 1
		name = lettersAndDigits(unescape(name))
		isWord := namesPassword(name)
		if isWord && len(value) < longestSecret {
			more := plain[next:min(end, from+longestSecret)]
			if stop := strings.IndexAny(more, "&;"); stop >= 0 {
				more = more[:stop]
			}
			if !strings.ContainsAny(more, "/=") {
				next += len(more) // a ? or # of the password
				value = plain[from:next]
			}
		}
		if !a.quoted {
			value = strings.TrimRight(value, ").,]|")
		}
		if isWord && isPassword(value) || namesKey(name) && isKey(value) {
			return true
		}
	}
	return false
}

var (
	// port is what can stand between a colon and a path.
	port = regexp.MustCompile(`^(?i:\d{0,5}|\w*port)$`)
	// hostAndPort is the end of an address that has only a host, a port and a path.
	hostAndPort = regexp.MustCompile(`^[\w.-]+:\d{1,5}(?:/[^@]*)?$`)
	hostAlone   = regexp.MustCompile(`^[\w.-]+(?:/[^@]*)?$`)
)

// endOfUser gives the place of the @ behind the user name and the password, and -1 without one. end is where
// the address ends. A person can type a password with signs that end the user information elsewhere.
func endOfUser(plain string, end int) int {
	stop := end
	if sign := strings.IndexAny(plain[:end], "/?#"); sign >= 0 {
		stop = sign
	}
	at := strings.LastIndexByte(plain[:stop], '@')
	last := strings.LastIndexByte(plain[:min(len(plain), stop+longestSecret)], '@')
	user, word, found := strings.Cut(plain[:stop], ":")
	if last < stop || !found || plain[0] == '[' {
		return at
	}
	if at < 0 && (word == "" && stop == end || !port.MatchString(word) && !standIn.MatchString(word)) {
		return last
	}
	if at < 0 && word == "" && len(user) != 1 && hostAlone.MatchString(plain[last+1:]) {
		return last // the password begins with a slash. One letter is a drive
	}
	if stop < end && (hostAndPort.MatchString(plain[last+1:]) || plain[stop] != '/' && !strings.ContainsAny(plain[stop+1:last], "/=")) {
		return last
	}
	return at
}
