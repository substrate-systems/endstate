// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
)

// cutLogins cuts an address of text with a sign of a login, right behind its "://", and counts the cuts. Such a
// sign is an at-sign, or the name of a password, a token or a key in a query. A login in the path has none and stays.
//
// A person can type a password with every sign, so no reader knows where it ends. This one does not try. It cuts
// up to the end of the string, the text or the attribute that the address stands in, and elsewhere up to the end
// of the line. So a share also loses harmless addresses that only have an at-sign.
func cutLogins(text string) (string, int) {
	file := cutter{text: text}
	if file.registry() {
		return file.result()
	}
	lines := cutter{text: text}
	lines.lines(0, len(text))
	if lines.count == 0 {
		return text, 0 // a string or a text has no more in one line than the line
	}
	for _, read := range []func(*cutter) bool{(*cutter).json, (*cutter).xml} {
		if file := (cutter{text: text}); read(&file) {
			return file.result()
		}
	}
	return lines.result()
}

// cutAddress stands behind the "://" of an address that was cut.
const cutAddress = "redacted"

// cutter writes text again without the parts that it cuts. The methods named after a kind of file give false when
// text is not of this kind.
type cutter struct {
	text  string
	out   strings.Builder
	done  int // out has text up to here
	count int
}

func (c *cutter) result() (string, int) {
	c.out.WriteString(c.text[c.done:])
	return c.out.String(), c.count
}

// cut puts instead in the place of a part of the text.
func (c *cutter) cut(from, to int, instead string) {
	c.out.WriteString(c.text[c.done:from])
	c.out.WriteString(instead)
	c.done = to
	c.count++
}

// lineEnd gives the end of the line that has at, not after to.
func (c *cutter) lineEnd(at, to int) int {
	if next := strings.IndexAny(c.text[at:to], "\r\n"); next >= 0 {
		return at + next
	}
	return to
}

// whole cuts in a string, a text or an attribute, up to its end or to the end of the line.
func (c *cutter) whole(from, to int) {
	for ; from < to; from++ {
		end := c.lineEnd(from, to)
		if start, _, _ := loginIn(c.text[from:end]); start >= 0 {
			c.cut(from+start, end, cutAddress)
		}
		from = end
	}
}

// lines cuts in lines of a text of any kind. A line goes on in the next one behind a backslash.
func (c *cutter) lines(from, to int) {
	for ; from < to; from++ {
		end := c.lineEnd(from, to)
		for end < to && end > from && c.text[end-1] == '\\' {
			if strings.HasPrefix(c.text[end:to], "\r\n") {
				end++
			}
			end = c.lineEnd(end+1, to)
		}
		if start, behind, value := loginIn(c.text[from:end]); start >= 0 {
			if start, behind = from+start, from+behind; !value {
				end = c.lineEnd(behind, end)
			}
			c.cut(start, end, cutAddress+restOfLine(c.text[from:start], c.text[start:behind], c.text[behind:end], value))
		}
		from = end
	}
}

var (
	endOfMarkup = regexp.MustCompile(`</?[A-Za-z]|-->|\*/|\?>`)
	lastMarkup  = regexp.MustCompile(`(</[\w:.-]+|\?)[>/]\s*$`)
	lastClosers = regexp.MustCompile("[\\\\\"'`,;)\\]}>\\s]*$")
	onlyClosers = regexp.MustCompile("^[\\\\\"'`,;)\\]}>/\\s]*$")
	// closersFirst are the closers right behind a string, and the comma or the semicolon right behind them.
	closersFirst = regexp.MustCompile("^((?:\\s*(?:\\\\*[\"'`]|[)\\]}>]))*)([,;]?)")
	// quoteOfAddress is a quote right before an address.
	quoteOfAddress = regexp.MustCompile("(\\\\*[\"'`])[\\w+.:-]{1,64}(?:[:\\\\/]|%[0-9A-Fa-f]{2}){3,8}$")
)

// restOfLine gives what stays of a line behind the last sign of a login, so that the file can still be read: the end
// of the comment, the string, the brackets and the element that the address stands in. before stands before the
// address, login has the address up to the sign, and rest stands behind the sign. value says that a password, a
// token or a key of a query can go on in rest.
//
// What follows the address stays too when a quote in rest ends it and no password can have that quote in it. An
// at-sign can also stand far behind the address, as in a comment. Then nobody can tell a part of the line from a
// password, and only the ends stay.
func restOfLine(before, login, rest string, value bool) string {
	open, _ := unpaired(signsIn(before))
	near := before[max(0, len(before)-100):]
	if at := quoteOfAddress.FindStringSubmatchIndex(near); at != nil {
		quote := sign{len(before) - len(near) + at[2], near[at[2]:at[3]]}
		open, _ = unpaired(signsIn(before[:quote.at])) // a string can stand in a string, as in "$(open "https://…")"
		open = append(open, quote)
	}
	for _, comment := range [][2]string{{"/*", "*/"}, {"<!--", "-->"}} {
		if strings.LastIndex(before, comment[0]) <= strings.LastIndex(before, comment[1]) {
			continue
		}
		if at := strings.Index(rest, comment[1]); at >= 0 && !value && !strings.Contains(login, comment[1]) {
			return rest[at:]
		}
		if _, behind, found := strings.Cut(login+rest, comment[1]); found {
			return comment[1] + closing(open, behind)
		}
	}
	lineGoesOn, earlier := "", ""
	if !value {
		lineGoesOn, earlier = rest[len(strings.TrimRight(rest, " \t")):], ")]}>"
		if strings.HasSuffix(rest, `\`) {
			lineGoesOn = ` \`
		}
	}

	quotesInLogin, quotesInRest := quotesIn(login), quotesIn(rest)
	for i, quote := range slices.Backward(open) {
		kind := quote.text[len(quote.text)-1:]
		if !strings.Contains(quotes, kind) {
			continue
		}
		inLogin, inRest := quotesInLogin[quote.text], quotesInRest[quote.text]
		if len(inRest) == 0 && !(value && strings.Contains(rest, kind)) {
			if len(inLogin) == 0 {
				continue // no quote of a string, as in don't
			}
			if len(inLogin)%2 == 0 {
				return lineGoesOn // another string goes on in the next line
			}
		}
		behind := []string{rest}
		if len(inLogin) > 0 {
			behind = append(behind, login[inLogin[0]+len(quote.text):]+rest)
		}
		if len(inRest) > 0 {
			first, last := inRest[0], inRest[len(inRest)-1]
			end := first
			if value {
				end = last
			}
			whole := len(inLogin) == 0 || len(inRest)%2 == 1 && inPairs(login[inLogin[0]:]+rest[:end])
			if whole && (!value || onlyClosers.MatchString(rest[end:])) {
				return rest[end:]
			}
			behind = append(behind, rest[first+len(quote.text):], rest[last+len(quote.text):])
		}
		return quote.text + ends(open[:i], earlier, behind...) + endOfElement(before, rest) + lineGoesOn
	}

	if value {
		return ends(open, earlier, rest) + endOfElement(before, rest)
	}
	if at := endOfMarkup.FindStringIndex(rest); at != nil {
		return rest[at[0]:]
	}
	_, words, _ := strings.Cut(login, " ") // no password
	return ends(open, earlier+quotes, rest, words+rest, login+rest) + lineGoesOn
}

const opens, closes, quotes = "([{<", ")]}>", "\"'`"

// sign is a bracket, or a quote with the backslashes before it.
type sign struct {
	at   int
	text string
}

// signsIn gives the brackets and the quotes in text. An apostrophe as in don't is no quote.
func signsIn(text string) []sign {
	letter := func(at int) bool {
		return at >= 0 && at < len(text) && (text[at]|0x20 >= 'a' && text[at]|0x20 <= 'z' || text[at] >= 0x80)
	}
	var signs []sign
	begin := 0 // of the backslashes
	for at := range len(text) {
		switch text[at] {
		case '\\':
			continue
		case '"', '\'', '`':
			if text[at] != '\'' || !letter(at-1) || !letter(at+1) {
				signs = append(signs, sign{begin, text[begin : at+1]})
			}
		case '(', ')', '[', ']', '{', '}', '<', '>':
			signs = append(signs, sign{at, text[at : at+1]})
		}
		begin = at + 1
	}
	return signs
}

// quotesIn gives the places of each kind of quote in text. The backslashes before a quote make another kind of it.
func quotesIn(text string) map[string][]int {
	places := map[string][]int{}
	for _, one := range signsIn(text) {
		if !strings.Contains(opens+closes, one.text) {
			places[one.text] = append(places[one.text], one.at)
		}
	}
	return places
}

// unpaired gives the signs that close what the signs open and do not close, each at the place of its opening, and
// counts the signs that close and have no opening. A single quote is both.
func unpaired(signs []sign) (open []sign, closed map[string]int) {
	begun := map[string][]int{}
	closed = map[string]int{}
	for _, one := range signs {
		kind := strings.Index(opens, one.text)
		if kind >= 0 {
			one.text = closes[kind : kind+1]
		}
		if places := begun[one.text]; kind < 0 && len(places) > 0 {
			begun[one.text] = places[:len(places)-1]
		} else if kind < 0 && strings.Contains(closes, one.text) {
			closed[one.text]++
		} else {
			begun[one.text] = append(places, one.at)
		}
	}
	for text, places := range begun {
		for _, at := range places {
			open = append(open, sign{at, text})
			if !strings.Contains(closes, text) {
				closed[text]++
			}
		}
	}
	slices.SortFunc(open, func(a, b sign) int { return a.at - b.at })
	return open, closed
}

// inPairs says whether text closes each bracket that it opens, and no other one.
func inPairs(text string) bool {
	open, closed := unpaired(signsIn(text))
	bracket := func(one sign) bool { return strings.Contains(closes, one.text) }
	return !slices.ContainsFunc(open, bracket) &&
		closed[")"]+closed["]"]+closed["}"]+closed[">"] == 0
}

// closing gives the ends of all that is open and that one of the texts behind it closes, the last opened first.
func closing(open []sign, behind ...string) string {
	closed := map[string]int{}
	for _, text := range behind {
		_, more := unpaired(signsIn(text))
		for sign, count := range more {
			closed[sign] = max(closed[sign], count)
		}
	}
	var kept strings.Builder
	for _, one := range slices.Backward(open) {
		if closed[one.text] > 0 {
			kept.WriteString(one.text)
			closed[one.text]--
		}
	}
	return kept.String()
}

// ends gives what closing gives, and the comma or the semicolon behind it. Then behind[0] is the end of the line, and
// each other text starts right behind the string that has the address. The last signs of the line can also close what
// an earlier line opens. These stay when they are in earlier.
func ends(open []sign, earlier string, behind ...string) string {
	kept, last := closing(open, behind...), behind[min(1, len(behind)-1)]
	all := kept
	if earlier != "" {
		_, closed := unpaired(signsIn(last))
		for _, one := range signsIn(kept) {
			closed[one.text]--
		}
		var before []string
		for _, one := range slices.Backward(signsIn(lastClosers.FindString(last))) {
			if closed[one.text] > 0 && strings.Contains(earlier, one.text[len(one.text)-1:]) {
				before = append(before, one.text)
				closed[one.text]--
			}
		}
		slices.Reverse(before)
		all += strings.Join(before, "")
	}
	if rest := strings.TrimRight(behind[0], " \t"); strings.HasSuffix(rest, ",") || strings.HasSuffix(rest, ";") {
		return all + rest[len(rest)-1:]
	}
	for _, text := range behind[1:] {
		first := closersFirst.FindStringSubmatch(text)
		var signs strings.Builder
		for _, one := range signsIn(first[1]) {
			signs.WriteString(one.text)
		}
		if signs.String() == all {
			return first[1] + first[2]
		}
	}
	return all
}

// endOfElement gives the end of the element at the end of rest, when before has its start.
func endOfElement(before, rest string) string {
	at := lastMarkup.FindStringSubmatchIndex(rest)
	if at == nil {
		return ""
	}
	begin := "<?"
	if end := rest[at[2]:at[3]]; end != "?" {
		begin = "<" + end[len("</"):]
	}
	if !strings.Contains(before, begin) {
		return ""
	}
	return rest[at[0]:]
}

// json reads JSON, also with comments and with a comma behind the last entry.
func (c *cutter) json() bool {
	plain := make([]byte, 0, len(c.text)) // without comments and such commas
	comma := false
	for at := 0; at < len(c.text); at++ {
		rest := c.text[at:]
		switch sign := rest[0]; {
		case strings.IndexByte(" \t\r\n", sign) >= 0:
			plain = append(plain, sign)
		case strings.HasPrefix(rest, "//"):
			end := c.lineEnd(at, len(c.text))
			c.lines(at+2, end)
			at = end - 1
		case strings.HasPrefix(rest, "/*"):
			size := strings.Index(rest[2:], "*/")
			if size < 0 {
				return false
			}
			c.lines(at+2, at+2+size)
			at += 2 + size + 1
		default:
			if comma && sign != ']' && sign != '}' {
				plain = append(plain, ',')
			}
			if comma = sign == ','; comma {
				continue
			}
			size := 1
			if sign == '"' {
				if size = quotedLength(rest); size == 0 {
					return false
				}
				c.whole(at+1, at+size-1)
			}
			plain = append(plain, rest[:size]...)
			at += size - 1
		}
	}
	return !comma && json.Valid(plain)
}

// quotedLength gives the length of the string in quotes that text begins with, or 0 without its end.
func quotedLength(text string) int {
	for at := 1; at < len(text); at++ {
		switch text[at] {
		case '\\':
			at++
		case '"':
			return at + 1
		}
	}
	return 0
}

// section is a part of a text of XML that its signs mark.
type section struct {
	from, to    int
	open, close string
}

// xml reads XML. What stands between two tags is one text, also with sections and comments in it.
func (c *cutter) xml() bool {
	if !isXML(c.text) {
		return false
	}
	begin, sections := 0, []section(nil)
	for at := 0; ; {
		next := strings.IndexByte(c.text[at:], '<')
		if next < 0 {
			c.content(begin, len(c.text), sections)
			return true
		}
		at += next
		one := section{from: at}
		for _, kind := range []section{{open: "<![CDATA[", close: "]]>"}, {open: "<!--", close: "-->"}, {open: "<?", close: "?>"}} {
			if strings.HasPrefix(c.text[at:], kind.open) {
				one.open, one.close = kind.open, kind.close
			}
		}
		if one.open != "" {
			size := strings.Index(c.text[at+len(one.open):], one.close)
			if size < 0 {
				return false
			}
			at += len(one.open) + size + len(one.close)
			one.to = at
			sections = append(sections, one)
			continue
		}
		c.content(begin, at, sections)
		if strings.HasPrefix(c.text[at:], "<!") {
			size := len(plainDoctype.FindString(c.text[at:]))
			if size == 0 {
				return false
			}
			at += size
		} else if at = c.tag(at); at < 0 {
			return false
		}
		begin, sections = at, sections[:0]
	}
}

// isXML says whether text is well-formed. Else a sign of a password can look like the end of a text.
func isXML(text string) bool {
	if !strings.HasPrefix(strings.TrimLeft(text, " \t\r\n"), "<") {
		return false
	}
	reader := xml.NewDecoder(strings.NewReader(text))
	reader.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil } // text is decoded
	for {
		if _, err := reader.Token(); err != nil {
			return err == io.EOF
		}
	}
}

// content cuts between two tags. It closes a section that a cut begins in, and opens one that it ends in.
func (c *cutter) content(from, to int, sections []section) {
	in := func(at int) section {
		next := sort.Search(len(sections), func(i int) bool { return at <= sections[i].to-len(sections[i].close) })
		if next < len(sections) && sections[next].from+len(sections[next].open) <= at {
			return sections[next]
		}
		return section{}
	}
	for ; from < to; from++ {
		end := c.lineEnd(from, to)
		if start, _, _ := loginIn(c.text[from:end]); start >= 0 {
			instead := cutAddress
			if first, last := in(from+start), in(end); first != last {
				instead += first.close + last.open
			}
			c.cut(from+start, end, instead)
		}
		from = end
	}
}

// plainDoctype is a declaration that has no address of a person.
var plainDoctype = regexp.MustCompile(`^<!DOCTYPE\s+[\w:.-]+(?:\s+(?:PUBLIC\s+"[^"@]*"|SYSTEM)\s+"[^"@?]*")?\s*>`)

// tag cuts in the attributes of the tag that begins at from. It gives its end, or -1.
func (c *cutter) tag(from int) int {
	for at := from; at < len(c.text); at++ {
		switch sign := c.text[at]; sign {
		case '>':
			return at + 1
		case '"', '\'':
			size := strings.IndexByte(c.text[at+1:], sign)
			if size < 0 {
				return -1
			}
			c.whole(at+1, at+1+size)
			at += 1 + size
		}
	}
	return -1
}

var (
	registryText  = regexp.MustCompile(`^(?:@|"(?:[^"\\]|\\.)*")[ \t]*=[ \t]*"`)
	registryBytes = regexp.MustCompile(`^(?:@|"(?:[^"\\]|\\.)*")[ \t]*=[ \t]*hex(?:\([0-9A-Fa-f]+\))?:`)
	onlyBytes     = regexp.MustCompile(`^[0-9A-Fa-f,\\\s]*$`)
)

// registry reads a registry export. A value that is written as bytes goes whole, so that a restore sets nothing
// for it.
func (c *cutter) registry() bool {
	text := c.text
	if head := strings.TrimLeft(text, " \t\r\n"); !strings.HasPrefix(head, "Windows Registry Editor") && !strings.HasPrefix(head, "REGEDIT4") {
		return false
	}
	for at := 0; at < len(text); at++ {
		end := c.lineEnd(at, len(text))
		if begin := registryBytes.FindString(text[at:end]); begin != "" {
			from := at + len(begin)
			for end < len(text) && strings.HasSuffix(strings.TrimRight(text[from:end], " \t"), `\`) {
				if strings.HasPrefix(text[end:], "\r\n") {
					end++
				}
				end = c.lineEnd(end+1, len(text))
			}
			if !onlyBytes.MatchString(text[from:end]) {
				c.lines(at, end)
				at = end
				continue
			}
			if bytesHoldLogin(text[from:end]) {
				if strings.HasPrefix(text[end:], "\r\n") {
					end++
				}
				end = min(end+1, len(text))
				c.cut(at, end, "")
				at = end - 1
				continue
			}
			c.name(at)
			at = end
			continue
		}
		if begin := registryText.FindString(text[at:end]); begin != "" {
			quote := at + len(begin) - 1
			size := quotedLength(text[quote:])
			last := c.lineEnd(quote+size, len(text))
			if size > 0 && strings.Trim(text[quote+size:last], " \t") == "" {
				c.name(at)
				c.whole(quote+1, quote+size-1)
				at = last
				continue
			}
		}
		if key := strings.TrimRight(text[at:end], " \t"); strings.HasPrefix(key, "[") && strings.HasSuffix(key, "]") {
			c.whole(at, at+len(key)-1)
		} else {
			c.lines(at, end)
		}
		at = end
	}
	return true
}

// name cuts in the name of a value that begins at from. The default value has none.
func (c *cutter) name(from int) {
	if c.text[from] == '"' {
		c.whole(from+1, from+quotedLength(c.text[from:])-1)
	}
}

// bytesHoldLogin says whether the bytes that a registry export writes have an address to cut, as text with one byte
// or with two for each sign. A zero ends a text, or one of a list.
func bytesHoldLogin(written string) bool {
	data := writtenBytes(written)
	for _, wide := range [][]byte{data, data[min(1, len(data)):]} {
		if text, _ := decodeUTF16(wide[:len(wide)&^1], true); textsHoldLogin(text) {
			return true
		}
	}
	return textsHoldLogin(string(data))
}

// writtenBytes gives the bytes that a registry export writes as 68,00,74,00, also over several lines.
func writtenBytes(written string) (data []byte) {
	for _, digits := range strings.FieldsFunc(written, func(sign rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEF", sign) }) {
		number, _ := strconv.ParseUint(digits, 16, 8)
		data = append(data, byte(number))
	}
	return data
}

func textsHoldLogin(data string) bool {
	for _, text := range strings.FieldsFunc(data, func(sign rune) bool { return sign == 0 || sign == '\r' || sign == '\n' }) {
		if start, _, _ := loginIn(text); start >= 0 {
			return true
		}
	}
	return false
}

// longestSecretName is longer than each name that a query gives to a password or a key.
const longestSecretName = 64

// loginIn finds the first "://" of text behind which a sign of a login stands: an at-sign, or the name of a password,
// a token or a key in a query. start is the place behind the "://", or -1. behind is the place behind the last such
// sign, and value says that a value of a query can go on there.
func loginIn(text string) (start, behind int, value bool) {
	if !strings.ContainsAny(text, "@=%\\&") {
		return -1, 0, false
	}
	read := readUnescaped(text)
	start = strings.Index(read.text, "://")
	if start < 0 {
		return -1, 0, false
	}
	start += len("://")
	last, name := -1, -1
	for at := start; at < len(read.text); at++ {
		switch read.text[at] {
		case '@':
			last = at + 1 // also one in a value
		case '?', '&', ';', '#':
			name = at + 1
		case '=':
			if name >= 0 && at-name <= longestSecretName && at+1 < len(read.text) && addresses.MayNameLogin(read.text[name:at]) {
				last, value = at+1, true
			}
			name = -1
		}
	}
	if last < 0 {
		return -1, 0, false
	}
	return read.place(start), read.place(last), value
}

// reading is a text as a program reads it. places has the place in the file of each of its bytes and of its end. It
// is nil when they are the same.
type reading struct {
	text   string
	places []int32
}

func (r reading) place(at int) int {
	if r.places == nil {
		return at
	}
	return int(r.places[at])
}

// mostEscapes is how often a text can be escaped, as for JSON in a string of JSON in an attribute of XML.
const mostEscapes = 8

// readUnescaped takes away every way in which JSON, XML, a shell, a properties file or an address writes a sign in
// another form. It reads them in every kind of file, because a file can hold a text of another kind. An address that
// text has as it is stays one.
func readUnescaped(text string) reading {
	read := reading{text: text}
	for again := 0; again < mostEscapes && strings.ContainsAny(read.text, `%\&`); again++ {
		next := reading{places: make([]int32, 0, len(read.text)+1)}
		var out strings.Builder
		for at := 0; at < len(read.text); {
			sign, size := signAt(read.text[at:])
			out.WriteByte(sign)
			next.places = append(next.places, int32(read.place(at)))
			at += size
		}
		if next.text = out.String(); len(next.text) == len(read.text) {
			break
		}
		next.places = append(next.places, int32(read.place(len(read.text))))
		read = next
	}
	return read
}

var (
	escapedByNumber = regexp.MustCompile(`^\\(?:u00|U000000|x|u\{0{0,4})([0-7][0-9A-Fa-f])\}?`)
	xmlEntity       = regexp.MustCompile(`^&(?:#[0-9]{1,8}|#[xX][0-9A-Fa-f]{1,8}|[A-Za-z]{2,8});?`)
)

// signAt gives the first sign of text and its length there. It reads only signs of ASCII in another form.
func signAt(text string) (sign byte, size int) {
	switch text[0] {
	case '%':
		if len(text) > 2 {
			if sign, err := strconv.ParseUint(text[1:3], 16, 7); err == nil {
				return byte(sign), 3
			}
		}
	case '\\':
		switch {
		case len(text) == 1:
		case text[1] == 'u' || text[1] == 'U' || text[1] == 'x':
			if number := escapedByNumber.FindStringSubmatch(text[:min(len(text), 12)]); number != nil {
				sign, _ := strconv.ParseUint(number[1], 16, 7)
				return byte(sign), len(number[0])
			}
		case '!' <= text[1] && text[1] <= '~' && !isLetterOrDigit(text[1]):
			return text[1], 2
		}
	case '&':
		if entity := xmlEntity.FindString(text[:min(len(text), 12)]); entity != "" {
			if plain := html.UnescapeString(entity); len(plain) == 1 {
				return plain[0], len(entity)
			}
		}
	}
	return text[0], 1
}

func isLetterOrDigit(sign byte) bool {
	return '0' <= sign && sign <= '9' || 'a' <= sign|0x20 && sign|0x20 <= 'z'
}
