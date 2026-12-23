// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package registryfile

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	registryHeader = "Windows Registry Editor Version 5.00"
	olderHeader    = "REGEDIT4"
)

// The value types that a file writes in a form of their own, or whose bytes are text.
const (
	textType       = 1 // REG_SZ
	expandTextType = 2 // REG_EXPAND_SZ
	binaryType     = 3 // REG_BINARY
	numberType     = 4 // REG_DWORD
	textListType   = 7 // REG_MULTI_SZ
)

// document is a registry file as it was read. This is the only reader of such files, and each file
// that Endstate imports is written from a document, so an import holds what was read and no more.
type document struct {
	header    string // the header line with its line end
	older     bool   // the header is the one of the older format
	entries   []entry
	trailer   string // blank lines and comments after the last entry
	commented bool
}

// windowsLineEnds says whether the lines of the file end as reg.exe ends them.
func (read document) windowsLineEnds() bool { return strings.HasSuffix(read.header, "\r\n") }

// entry is a key, or a value of the last key before it.
type entry struct {
	key    string // as written between the brackets, without the minus sign of a removal
	value  bool   // a value of key, not key itself
	remove bool   // the file removes the key or the value

	name   string // the name of the value, empty for the default value of the key
	kind   uint32 // the REG_* type
	data   []byte // the bytes that the registry holds: text is UTF-16LE and ends in a zero
	quoted bool   // the file has data as text in quotes, which can hold line breaks

	lead string // blank lines and comments before the entry
	raw  string // the entry as written, with its line end
}

// parseExport reads a file in the one spelling that reg.exe writes, with comments between entries.
func parseExport(text string) (document, error) {
	return (&parser{text: text}).read()
}

// parseFile reads a file that a person or another program can have written. It takes each
// spelling that can be read in one way only, such as blanks round a value or a short number.
func parseFile(data []byte) (document, error) {
	text, wide, err := decode(data)
	if err != nil {
		return document{}, err
	}
	read, err := (&parser{text: text, authored: true}).read()
	if err != nil {
		return document{}, err
	}
	if read.older && (wide || strings.IndexFunc(text, func(r rune) bool { return r > '~' }) >= 0) {
		// The older format has its text in the code page of the computer that wrote it.
		return document{}, errors.New("a registry file with the header " + olderHeader + " must be plain ASCII text")
	}
	return read, nil
}

type parser struct {
	text     string
	at       int
	authored bool // take what a person can write, not only what reg.exe writes
	document document
}

func (p *parser) read() (document, error) {
	if err := p.readHeader(); err != nil {
		return document{}, err
	}
	key, lead := "", p.at // the key that takes the next value, and the end of the last entry
	for p.at < len(p.text) {
		start := p.at
		blank, err := p.skipBlankOrComment()
		if err == nil && !blank {
			var next entry
			if next, err = p.readEntry(key); err == nil {
				next.lead, next.raw = p.text[lead:start], p.text[start:p.at]
				p.document.entries = append(p.document.entries, next)
				key, lead = next.key, p.at
				if next.remove && !next.value {
					key = ""
				}
			}
		}
		if err != nil {
			return document{}, fmt.Errorf("registry file line %d: %w", 1+strings.Count(p.text[:start], "\n"), err)
		}
	}
	p.document.trailer = p.text[lead:]
	return p.document, nil
}

func (p *parser) readHeader() error {
	for p.authored && p.at < len(p.text) {
		if p.skipBlanks(); !p.skipLineEnd() {
			break
		}
	}
	line, end := p.line()
	if line != registryHeader && !(p.authored && line == olderHeader) {
		return fmt.Errorf("registry file does not begin with the header %q", registryHeader)
	}
	p.document.header, p.document.older = p.text[p.at:end], line == olderHeader
	p.at = end
	return nil
}

func (p *parser) skipBlankOrComment() (bool, error) {
	start := p.at
	p.skipBlanks()
	if p.skipLineEnd() {
		return true, nil
	}
	if p.next() == ';' || p.next() == '#' {
		p.document.commented = true
		return true, p.skipComment()
	}
	if !p.authored {
		p.at = start // reg.exe does not indent an entry
	}
	return false, nil
}

// skipComment moves past a comment and its line end. Programs disagree whether a carriage return
// alone ends a comment, so what follows one can be read in two ways.
func (p *parser) skipComment() error {
	line, end := p.line()
	if strings.Contains(line, "\r") {
		return errors.New("a carriage return without a line feed in a comment")
	}
	p.at = end
	return nil
}

func (p *parser) readEntry(key string) (entry, error) {
	switch p.next() {
	case '[':
		return p.readKey()
	case '@', '"':
		if key == "" {
			return entry{}, errors.New("a value without a key")
		}
		return p.readValue(key)
	}
	return entry{}, errors.New("neither a key nor a value nor a comment")
}

func (p *parser) readKey() (entry, error) {
	line, end := p.line()
	if len(line) < 3 || line[len(line)-1] != ']' {
		return entry{}, errors.New("a key without a closing bracket")
	}
	p.at = end
	key := line[1 : len(line)-1]
	name, remove := strings.CutPrefix(key, "-")
	return entry{key: name, remove: remove}, nil
}

func (p *parser) readValue(key string) (entry, error) {
	read := entry{key: key, value: true}
	if !p.skip('@') {
		name, err := p.readQuoted()
		if err != nil {
			return entry{}, fmt.Errorf("value name: %w", err)
		}
		if strings.ContainsAny(name, "\r\n") {
			return entry{}, errors.New("a value name with a line break")
		}
		read.name = name
	}
	p.skipAuthoredBlanks()
	if !p.skip('=') {
		return entry{}, errors.New("a value name without an equals sign")
	}
	p.skipAuthoredBlanks()
	if err := p.readData(&read); err != nil {
		return entry{}, err
	}
	p.skipAuthoredBlanks()
	if p.authored && p.next() == ';' {
		p.document.commented = true
		return read, p.skipComment()
	}
	if !p.skipLineEnd() {
		return entry{}, errors.New("more text after the data of a value")
	}
	return read, nil
}

func (p *parser) readData(read *entry) error {
	switch {
	case p.next() == '"':
		text, err := p.readQuoted()
		if err != nil {
			return fmt.Errorf("text of a value: %w", err)
		}
		read.kind, read.data, read.quoted = textType, encodeWide(text+"\x00"), true
	case p.skip('-'):
		read.remove = true
	case p.skipWord("dword:"):
		p.skipAuthoredBlanks()
		digits := p.hexDigits(8)
		if digits == "" || len(digits) < 8 && !p.authored {
			return errors.New("a number that is not eight hexadecimal digits")
		}
		number, _ := strconv.ParseUint(digits, 16, 32)
		read.kind, read.data = numberType, []byte{byte(number), byte(number >> 8), byte(number >> 16), byte(number >> 24)}
	case p.skipWord("hex"):
		read.kind = binaryType
		if p.skip('(') {
			kind, err := strconv.ParseUint(p.hexDigits(8), 16, 32)
			if err != nil || !p.skip(')') {
				return errors.New("bytes of an unknown type")
			}
			read.kind = uint32(kind)
		}
		if !p.skip(':') {
			return errors.New("bytes without a colon")
		}
		data, err := p.readBytes()
		if err != nil {
			return err
		}
		if p.document.older && (read.kind == textType || read.kind == expandTextType || read.kind == textListType) {
			data, err = widen(data)
		}
		read.data = data
		return err
	default:
		return errors.New("data of an unknown form")
	}
	return nil
}

// readBytes reads hexadecimal bytes with commas between them. A backslash at the end of a line
// means that they go on in the next one.
func (p *parser) readBytes() ([]byte, error) {
	data := []byte{}
	for first := true; ; first = false {
		p.skipAuthoredBlanks()
		continued := p.skip('\\')
		if continued {
			p.skipAuthoredBlanks()
			if !p.skipLineEnd() || !p.skipIndent() {
				return nil, errors.New("bytes that stop at a backslash")
			}
		}
		digits := p.hexDigits(2)
		if digits == "" && !continued && (first || p.authored) {
			return data, nil // no bytes, or a comma after the last one
		}
		if digits == "" || len(digits) < 2 && !p.authored {
			return nil, errors.New("a byte that is not two hexadecimal digits")
		}
		number, _ := strconv.ParseUint(digits, 16, 8)
		data = append(data, byte(number))
		p.skipAuthoredBlanks()
		if !p.skip(',') {
			return data, nil
		}
	}
}

// widen gives text of the older format, which has one byte for a character, as UTF-16LE.
func widen(data []byte) ([]byte, error) {
	wide := make([]byte, 0, 2*len(data))
	for _, character := range data {
		if character > '~' {
			return nil, errors.New("text of the older format that is not plain ASCII")
		}
		wide = append(wide, character, 0)
	}
	return wide, nil
}

// readQuoted reads text in quotes, in which only a quote and a backslash have a backslash before
// them. reg.exe writes a line feed of a text as a return and a line feed, and each other character as
// it is. So this pair stands for the line feed, and a return that the text has before a line feed is
// one more. In a file with the line ends of another system, a line feed is written as it is.
func (p *parser) readQuoted() (string, error) {
	var text strings.Builder
	for at := p.at + 1; at < len(p.text); at++ {
		switch character := p.text[at]; character {
		case '"':
			p.at = at + 1
			return text.String(), nil
		case '\\':
			at++
			if at == len(p.text) || p.text[at] != '\\' && p.text[at] != '"' {
				return "", errors.New("a backslash before a character other than a quote or a backslash")
			}
			text.WriteByte(p.text[at])
		case '\r':
			if !p.document.windowsLineEnds() || !strings.HasPrefix(p.text[at:], "\r\n") {
				text.WriteByte(character)
			}
		default:
			text.WriteByte(character)
		}
	}
	return "", errors.New("no closing quote")
}

// next is the next character, or 0 at the end of the text.
func (p *parser) next() byte {
	if p.at == len(p.text) {
		return 0
	}
	return p.text[p.at]
}

func (p *parser) skip(character byte) bool {
	if p.at == len(p.text) || p.text[p.at] != character {
		return false
	}
	p.at++
	return true
}

func (p *parser) skipWord(word string) bool {
	if len(p.text)-p.at < len(word) || !strings.EqualFold(p.text[p.at:p.at+len(word)], word) {
		return false
	}
	p.at += len(word)
	return true
}

func (p *parser) hexDigits(most int) string {
	start := p.at
	for p.at < len(p.text) && p.at-start < most && strings.IndexByte("0123456789abcdefABCDEF", p.text[p.at]) >= 0 {
		p.at++
	}
	return p.text[start:p.at]
}

func (p *parser) skipBlanks() {
	for p.at < len(p.text) && (p.text[p.at] == ' ' || p.text[p.at] == '\t') {
		p.at++
	}
}

func (p *parser) skipAuthoredBlanks() {
	if p.authored {
		p.skipBlanks()
	}
}

// skipIndent moves past the blanks before bytes that go on. reg.exe always writes some.
func (p *parser) skipIndent() bool {
	start := p.at
	p.skipBlanks()
	return p.at > start || p.authored
}

// skipLineEnd moves past a line end, which the end of the text also is. An authored file can have
// more than one carriage return before the line feed.
func (p *parser) skipLineEnd() bool {
	at := p.at
	for at < len(p.text) && p.text[at] == '\r' && (p.authored || at == p.at) {
		at++
	}
	if at < len(p.text) && p.text[at] == '\n' {
		p.at = at + 1
		return true
	}
	if at == len(p.text) && (p.authored || at == p.at) {
		p.at = at
		return true
	}
	return false
}

// line gives the rest of the line without its line end, and the place where the next line begins.
func (p *parser) line() (string, int) {
	line, end := p.text[p.at:], len(p.text)
	if length := strings.IndexByte(line, '\n'); length >= 0 {
		line, end = strings.TrimSuffix(line[:length], "\r"), p.at+length+1
	}
	if p.authored {
		line = strings.TrimRight(line, " \t\r")
	}
	return line, end
}
