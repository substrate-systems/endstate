// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package wingettable reads the tables that Winget prints. Winget translates the headings and cuts long
// cells, and a name and a version can look like an ID. So the reader goes by the columns of the heading, as
// TableOutput.h of winget-cli writes them. It gives the ID of a row, or says that the row is not clear.
package wingettable

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Row is one app of a table. A cell that Winget cut ends with "…".
type Row struct {
	Name, Ref, Version string
	Available          string // the offered version, empty without one
	Source             string // empty when the table has no such column
}

// Cut says that the ID is not whole.
func (r Row) Cut() bool { return strings.HasSuffix(r.Ref, "…") }

// Answer is what Winget printed.
type Answer struct {
	Rows []Row
	// Unclear has the lines below a heading that are no clear row, also the text after a table.
	Unclear []string
	// Before is the text before the first table, or all of it without a table.
	Before []string
	Tables int
}

// Read reads all tables of out.
func Read(out string) (answer Answer) {
	lines := Lines(out)
	start := len(lines) // of the current table
	for i := len(lines) - 1; i > 0; i-- {
		if !IsRule(lines[i]) {
			continue
		}
		var rows []Row
		var unclear []string
		body := lines[i+1 : start]
		for j, row := range ReadRows(lines[i-1], body) {
			if row == nil {
				unclear = append(unclear, body[j])
			} else {
				rows = append(rows, *row)
			}
		}
		answer.Rows, answer.Unclear = append(rows, answer.Rows...), append(unclear, answer.Unclear...)
		answer.Tables++
		start = i - 1
	}
	answer.Before = lines[:start]
	return answer
}

// Lines gives the lines of out as a terminal shows them, without empty ones.
func Lines(out string) (lines []string) {
	for _, line := range strings.Split(out, "\n") {
		if line = Shown(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// Shown is what a terminal shows of a line. A progress bar writes over itself with carriage returns.
func Shown(line string) string {
	line = strings.TrimRight(line, "\r")
	return strings.TrimRight(line[strings.LastIndexByte(line, '\r')+1:], " ")
}

// IsRule says that line is the one between the heading of a table and its rows.
func IsRule(line string) bool { return len(line) > 10 && strings.Trim(line, "-") == "" }

// idHeadings are the headings of the ID, or the first word of one, in the languages of Winget.
var idHeadings = []string{"ID", "ИД", "장치", "識別碼"}

// ReadRows reads the lines below a heading, and gives nil for a line that is no clear row. In each
// language of Winget the first heading has one word. A later one can have two, so the choice counts in which
// most lines have an ID and a version where the headings are. An ID has no spaces, so another choice has
// none there.
func ReadRows(heading string, lines []string) []*Row {
	starts, best, most := wordColumns(heading), make([]*Row, len(lines)), 0
	if len(starts) == 0 || slices.ContainsFunc(idHeadings, func(word string) bool { return strings.EqualFold(strings.Fields(heading)[0], word) }) {
		return best // no app has a name, so Winget left that column out
	}
	for version := 2; version < len(starts); version++ {
		id, refWidth, versionWidth := starts[1], starts[version]-starts[1], 0
		if version+1 < len(starts) {
			versionWidth = starts[version+1] - starts[version]
		}
		rows, inPlace := make([]*Row, len(lines)), 0
		for i, line := range lines {
			text := []rune(line)
			if ref, isThere := further(text, 0, id); isThere {
				if rows[i] = readCells(text, ref, refWidth, versionWidth); rows[i] != nil {
					inPlace++
				}
			}
			// Winget and Width can count a rare letter of a name in two ways. So with such letters the only
			// place counts where the cells fit.
			if strings.ContainsFunc(line, func(r rune) bool { return r > unicode.MaxASCII && r != '…' }) {
				rows[i] = onlyPlace(text, refWidth, versionWidth)
			}
		}
		if inPlace > most {
			best, most = rows, inPlace
		}
	}
	return best
}

func onlyPlace(text []rune, refWidth, versionWidth int) (found *Row) {
	for ref := range text {
		if text[ref] == ' ' || ref > 0 && text[ref-1] != ' ' {
			continue
		}
		if row := readCells(text, ref, refWidth, versionWidth); row != nil {
			if found != nil {
				return nil
			}
			found = row
		}
	}
	return found
}

// readCells reads the row whose ID starts at ref. The next two columns are refWidth and versionWidth further.
// versionWidth is 0 when the version is the last column.
func readCells(text []rune, ref, refWidth, versionWidth int) *Row {
	version, isThere := further(text, ref, refWidth)
	if !isThere {
		return nil
	}
	rest := len(text)
	if versionWidth > 0 {
		at, over := move(text, version, versionWidth)
		if over < 0 || over == 0 && text[at-1] != ' ' {
			return nil
		}
		rest = at
	}
	row := &Row{Name: cell(text[:ref]), Ref: cell(text[ref:version]), Version: cell(text[version:rest])}
	row.Available = cell(text[rest:])
	for _, source := range []string{"winget", "msstore"} {
		if offer, isThere := strings.CutSuffix(" "+row.Available, " "+source); isThere {
			row.Available, row.Source = strings.TrimSpace(offer), source
			break
		}
	}
	if !isID(row.Ref) || strings.Contains(row.Version, "  ") || strings.Contains(row.Available, "  ") {
		return nil
	}
	return row
}

func cell(text []rune) string { return strings.TrimSpace(string(text)) }

// storeID is the ID of a package of the Store.
var storeID = regexp.MustCompile(`^[0-9A-Z]{12,}$`)

// isID says that a cell can be an ID, whole or cut. A version can look the same. A lone "…" is of a name:
// the column of the IDs is at least as wide as its heading, so some letters of an ID always stay.
func isID(text string) bool {
	if text == "" || text == "…" || strings.ContainsFunc(text, func(r rune) bool { return r == '\\' || unicode.IsSpace(r) }) {
		return false
	}
	return strings.HasSuffix(text, "…") || storeID.MatchString(text) ||
		strings.Contains(text, ".") && !strings.HasPrefix(text, ".") && !strings.HasSuffix(text, ".") && !strings.Contains(text, "..")
}

// Mentions gives the words of line that can be an ID, for a line that is no clear row.
func Mentions(line string) (words []string) {
	for _, word := range strings.FieldsFunc(line, unicode.IsSpace) {
		if isID(word) {
			words = append(words, word)
		}
	}
	return words
}

// IsRef says that shown is the ID ref, which Winget can cut.
func IsRef(shown, ref string) bool {
	start, isCut := strings.CutSuffix(shown, "…")
	// Winget cuts only a value wider than the column. A single ASCII letter would fit in place of the ellipsis.
	return strings.EqualFold(shown, ref) || isCut && len(ref) > len(start)+1 && strings.EqualFold(ref[:len(start)], start)
}

// wordColumns gives the column of the console in which each word starts.
func wordColumns(line string) (starts []int) {
	at, last := 0, ' '
	for _, letter := range line {
		if letter != ' ' && last == ' ' {
			starts = append(starts, at)
		}
		at, last = at+Width(letter), letter
	}
	return starts
}

// move gives the place that is width columns behind start. left is not 0 when no place is, below 0 inside
// a wide letter and above 0 behind the end.
func move(text []rune, start, width int) (at, left int) {
	at, left = start, width
	for ; at < len(text) && left > 0; at++ {
		left -= Width(text[at])
	}
	return at, left
}

// further is move to the start of a cell with text.
func further(text []rune, start, width int) (int, bool) {
	at, left := move(text, start, width)
	return at, left == 0 && at > 0 && at < len(text) && text[at-1] == ' ' && text[at] != ' '
}

// Width is how many columns of a console Winget counts for a letter: two for a wide one of East Asia and
// none for one that belongs to the letter before it.
func Width(letter rune) int {
	switch {
	case unicode.In(letter, unicode.Mn, unicode.Me) || letter == '\u200d' || letter >= 0x1F3FB && letter <= 0x1F3FF:
		return 0
	case letter >= 0x1100 && letter <= 0x115F, letter >= 0x2E80 && letter <= 0xA4CF && letter != 0x303F, letter >= 0xA960 && letter <= 0xA97F,
		letter >= 0xAC00 && letter <= 0xD7A3, letter >= 0xF900 && letter <= 0xFAFF, letter >= 0xFE30 && letter <= 0xFE6F,
		letter >= 0xFF01 && letter <= 0xFF60, letter >= 0xFFE0 && letter <= 0xFFE6,
		letter >= 0x1F300 && letter <= 0x1F64F, letter >= 0x1F680 && letter <= 0x1F6FF, letter >= 0x1F900 && letter <= 0x1F9FF,
		letter >= 0x20000 && letter <= 0x3FFFD:
		return 2
	}
	return 1
}
