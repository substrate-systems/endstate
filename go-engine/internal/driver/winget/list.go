// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// unknownArgument is the exit code of Winget for an option that it does not have.
const unknownArgument = 0x8A150002

// listDetails runs `winget list` with args and --details. Winget before 1.28 does not know that
// option: then out is the plain table, which does not name the entry in the uninstall list.
func listDetails(winget func(args ...string) (string, int, error), args ...string) (out string, table bool, err error) {
	args = append([]string{"list"}, args...)
	out, code, err := winget(append(args[:len(args):len(args)], "--details")...)
	if err == nil && uint32(code) == unknownArgument {
		out, code, err = winget(args...)
		table = code == 0 // else it says that there is no app
	}
	if err == nil {
		err = exitError(code)
	}
	return out, table, err
}

var wholeNumber = regexp.MustCompile(`\d+`)

// parseUpgradeTable reads the plain table of `winget list --upgrade-available --source winget`, as
// ReportListResult in Workflows/WorkflowBase.cpp of winget-cli writes it: a table and the number of
// updates, or one line that says that there is none. Up to two more parts follow, each after an empty line
// and with a heading of its own: apps that update only by name, and apps with a pin.
// Winget cuts a long ID. Such a row is in cut and not in apps.
func parseUpgradeTable(out string) (apps, cut []driver.Update, pinsHidden bool, err error) {
	var parts [][]string // without empty lines
	isNew := true
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(withoutProgress(line), " ")
		switch {
		case strings.TrimSpace(line) == "":
			isNew = true
			continue
		case strings.Contains(line, "--include-pinned"):
			pinsHidden = true
			continue
		case isNew:
			parts, isNew = append(parts, nil), false
		}
		parts[len(parts)-1] = append(parts[len(parts)-1], line)
	}

	rows, count := 0, -1
	for i, lines := range parts {
		dashes := slices.IndexFunc(lines, func(line string) bool { return len(line) > 10 && strings.Trim(line, "-") == "" })
		before := lines
		if dashes > 0 {
			before = lines[:dashes-1]
		}
		if i == 0 && slices.ContainsFunc(before, func(line string) bool { return strings.Contains(line, "winget") }) {
			// As in parseUpgrades: Winget names the source that failed, and ends with 0.
			return nil, nil, false, driver.ErrUpdatesUnreachable
		}
		if dashes < 1 {
			if i > 0 || len(lines) != 1 { // else the one line that says that there is no update
				return nil, nil, false, unreadable("no table")
			}
			continue
		}
		table := lines[dashes+1:]
		if i == 0 {
			if len(table) < 2 {
				return nil, nil, false, unreadable("the end is missing")
			}
			if count, err = strconv.Atoi(wholeNumber.FindString(table[len(table)-1])); err != nil {
				return nil, nil, false, unreadable("the number of updates is missing")
			}
			table = table[:len(table)-1]
		}
		read, err := readUpgradeRows(lines[dashes-1], table)
		if err != nil {
			return nil, nil, false, err
		}
		rows += len(read)
		for _, app := range read {
			if strings.HasSuffix(app.Ref, "…") {
				cut = append(cut, app)
			} else {
				apps = append(apps, app)
			}
		}
	}
	if len(parts) == 0 && !pinsHidden {
		return nil, nil, false, unreadable("no output")
	}
	if count >= 0 && count != rows {
		return nil, nil, false, unreadable("an app is missing")
	}
	return apps, cut, pinsHidden, nil
}

// readUpgradeRows reads the rows below one heading. A version and a name can have spaces, so the reader
// goes by the columns. The headings are translated and can have spaces too: each choice of three words
// that fits every row counts, and two choices with different rows are no answer.
func readUpgradeRows(heading string, lines []string) ([]driver.Update, error) {
	starts := wordColumns(heading)
	starts = starts[min(1, len(starts)):]
	var found []driver.Update
	for a := range starts {
		for b := a + 1; b < len(starts); b++ {
			for c := b + 1; c < len(starts); c++ {
				rows := make([]driver.Update, 0, len(lines))
				for _, line := range lines {
					row, fits := readUpgradeRow(line, starts[a], starts[b]-starts[a], starts[c]-starts[b])
					if !fits {
						break
					}
					rows = append(rows, row)
				}
				if len(rows) < len(lines) || slices.Equal(rows, found) {
					continue
				}
				if found != nil {
					return nil, unreadable("the columns are not clear")
				}
				found = rows
			}
		}
	}
	if len(found) == 0 {
		return nil, unreadable("a row does not fit its heading")
	}
	return found, nil
}

// readUpgradeRow reads one row. The ID starts in the column id, and the next two columns are refWidth and
// versionWidth further. Winget and columns can count a rare letter of the name in two ways. Then the only
// other place in the row where all three fit counts.
func readUpgradeRow(line string, id, refWidth, versionWidth int) (driver.Update, bool) {
	text := []rune(line)
	read := func(ref int) (driver.Update, bool) {
		version, isThere := further(text, ref, refWidth)
		if !isThere {
			return driver.Update{}, false
		}
		available, isThere := further(text, version, versionWidth)
		if !isThere {
			return driver.Update{}, false
		}
		// Winget names the source only when it asks more than one.
		offer, _ := strings.CutSuffix(" "+string(text[available:]), " winget")
		app := driver.Update{
			Name: strings.TrimSpace(string(text[:ref])), Ref: strings.TrimSpace(string(text[ref:version])),
			Version: strings.TrimSpace(string(text[version:available])), Available: strings.TrimSpace(offer),
		}
		if !strings.Contains(app.Ref, ".") || strings.Contains(app.Ref, " ") || strings.Trim(app.Ref, "0123456789.") == "" ||
			strings.Contains(app.Version, "  ") || app.Available == "" || strings.Contains(app.Available, "  ") {
			return driver.Update{}, false
		}
		app.Version = certain(app.Version)
		return app, true
	}
	if ref, isThere := further(text, 0, id); isThere {
		if app, fits := read(ref); fits {
			return app, true
		}
	}
	var app driver.Update
	fitting := 0
	for ref := 1; ref < len(text) && strings.ContainsFunc(line, func(r rune) bool { return r > unicode.MaxASCII && r != '…' }); ref++ {
		if text[ref-1] != ' ' || text[ref] == ' ' {
			continue
		}
		if other, fits := read(ref); fits {
			app = other
			fitting++
		}
	}
	return app, fitting == 1
}

// wordsOf gives the words between the spaces that Winget writes. A name can have other kinds of space.
func wordsOf(line string) []string {
	return strings.FieldsFunc(line, func(letter rune) bool { return letter == ' ' })
}

// wordColumns gives the column of the console in which each of these words starts.
func wordColumns(line string) (starts []int) {
	at, last := 0, ' '
	for _, letter := range line {
		if letter != ' ' && last == ' ' {
			starts = append(starts, at)
		}
		at, last = at+columns(letter), letter
	}
	return starts
}

// further gives the place that is width columns behind start, when a cell starts there.
func further(text []rune, start, width int) (int, bool) {
	at := start
	for ; at < len(text) && width > 0; at++ {
		width -= columns(text[at])
	}
	return at, width == 0 && at > 0 && at < len(text) && text[at-1] == ' ' && text[at] != ' '
}

// columns is how many columns of a console Winget counts for a letter: two for a wide one of East Asia and
// none for one that belongs to the letter before it.
func columns(letter rune) int {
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

// parsePins reads `winget pin list` and says of an app whether a pin can hold it. A pin for an entry of the
// uninstall list does not name the app, so the list then gives no answer.
func parsePins(out string) (isPinned func(ref string) bool, err error) {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(withoutProgress(line)); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 1 && !strings.Contains(lines[0], "winget") { // the one line that says that there is no pin
		return func(string) bool { return false }, nil
	}
	if len(lines) < 3 || strings.Trim(lines[1], "-") != "" {
		return nil, unreadable("no list of pins")
	}
	var words []string
	for _, line := range lines[2:] {
		row := strings.Fields(line)
		if !slices.Contains(row, "winget") {
			return nil, unreadable("a pin without its app")
		}
		words = append(words, row...)
	}
	return func(ref string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return isRef(word, ref) })
	}, nil
}

// isRef says that shown is the ID ref, which Winget can cut.
func isRef(shown, ref string) bool {
	start, isCut := strings.CutSuffix(shown, "…")
	return strings.EqualFold(shown, ref) || isCut && len(ref) >= len(start) && strings.EqualFold(ref[:len(start)], start)
}
