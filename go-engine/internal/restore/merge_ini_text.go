// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
)

// errINIRefused is the one answer when the lines of a file cannot be told apart for certain. It
// names no cause, because more than one reading can be the cause. Without a file on this computer
// the saved one is written as it is.
//
//lint:ignore ST1005 a person reads this sentence
var errINIRefused = errors.New("The saved settings were not merged. This step left the file on this computer as it is and wrote nothing. To use the saved file as it is, close the app, rename its file on this computer and restore again.")

// RefusedMergeText gives the text for a person when err says that the lines of a file cannot be told apart, else "".
func RefusedMergeText(err error) string {
	if errors.Is(err, errINIRefused) {
		return errINIRefused.Error()
	}
	return ""
}

const utf8Mark = "\ufeff"

var (
	iniColonKey     = regexp.MustCompile(`^([\w.-]+)\s*:(?:\s|$)`)
	iniColonAddress = regexp.MustCompile(`^[\w.-]+\s*:\s+\w[\w+.-]*://`)
	iniColonText    = regexp.MustCompile(`^(?:[A-Za-z]:\\|[A-Za-z][\w+.-]*://(?:[^\s/:]*:\d+(?:/|$))?)`)
	iniNoKey        = regexp.MustCompile(`^(?:-|\w[\w+.-]*://)`)
)

// MergeINI gives the text of target with the keys of source. It changes only the lines of these
// keys, so the comments, the empty lines, the order, the line ends and the encoding of target
// stay. A key that repeats in its section is one list, and each line that is no key and that
// target does not have is added. New lines stand at the end of their section, and new sections at
// the end of the file. A target that does not exist, or that is empty, becomes source as it is.
func MergeINI(target []byte, exists bool, source []byte) ([]byte, error) {
	if !exists || bytes.Equal(target, source) {
		return source, nil
	}
	saved, savedOrder, ok := configdoc.DecodeINIText(source)
	saved = strings.TrimPrefix(saved, utf8Mark)
	lines := cutINI(saved)
	if ok && !lines.unclear && !slices.ContainsFunc(lines.used, func(line iniLine) bool { return !line.header }) {
		return target, nil
	}
	if len(target) == 0 {
		return source, nil
	}
	if !ok {
		return nil, errINIRefused
	}
	own, ownOrder, ok := configdoc.DecodeINIText(target)
	if !ok {
		return nil, errINIRefused
	}
	if (ownOrder == nil) != (savedOrder == nil) || otherCodePage(own, saved) || otherCodePage(saved, own) {
		return nil, errINIRefused
	}
	mark := ""
	if strings.HasPrefix(own, utf8Mark) {
		mark, own = utf8Mark, own[len(utf8Mark):]
	}
	merged, err := mergeINIText(own, saved)
	if err != nil {
		return nil, err
	}
	return configdoc.EncodeINIText(mark+merged, ownOrder), nil
}

// otherCodePage reports that one has letters in UTF-8 and other has letters in another encoding.
func otherCodePage(one, other string) bool {
	return utf8.ValidString(one) && !utf8.ValidString(other) && strings.ContainsFunc(one, func(r rune) bool { return r > 127 })
}

// iniPlace names a key of a section. The place without a key has the lines that are no key.
type iniPlace struct{ section, key string }

// iniBlock is a key, or a line that is no key, with the lines that belong to it.
type iniBlock struct {
	place    iniPlace
	from, to int // in iniText.lines
	indent   string
	value    string // the text of every line, without the key and what is between them
	other    string // the key by "=", when the line can be read in both ways
}

// iniText is a file cut into its lines, each with its end.
type iniText struct {
	lines    []string
	used     []iniLine
	unclear  bool // the lines cannot be told apart, so the file is not merged
	blocks   []iniBlock
	sections map[string]*iniEnd
}

// iniEnd is where new lines of a section go: below this line, and no further in than the others.
type iniEnd struct {
	line   int
	indent string
	filled bool
}

// iniLine is a line that is neither empty nor a comment.
type iniLine struct {
	number, indent int
	text, section  string
	header         bool
	end            int // the lines up to this one, in the list of these lines, are further in
}

// isINISetting reports that a line has a name before "=", and is no address or option.
func isINISetting(text string) bool {
	return strings.Index(text, "=") > 0 && !iniNoKey.MatchString(text)
}

// iniGoesOn reports that a value can go on in the next lines, whatever they hold.
func iniGoesOn(value string) bool {
	return strings.HasPrefix(value, "<<<") ||
		strings.HasPrefix(value, `"`) && strings.Count(value, `"`)%2 == 1 && (strings.Trim(value, `"`) == "" || !strings.HasSuffix(value, `"`))
}

// iniWays has the name of a line for each way to read it as a setting, and "" where that way sees none.
// Two lines with the same ways are the same setting for every app.
type iniWays struct{ equals, colon, spaced, last string }

// waysOf gives the text before "=", before the first ":", before the first ":" with a space or the
// line end behind it, and before that one or else the last ":". A ":" behind "=" ends no name, and
// neither do the colons of a drive letter and of the scheme and the port of an address at the start
// of the line.
func waysOf(line string) (ways iniWays) {
	text := line
	if equals := strings.Index(line, "="); equals > 0 {
		text = line[:equals]
		ways.equals = strings.TrimSpace(text)
	}
	from := max(1, len(iniColonText.FindString(text)))
	for at := from; at < len(text); at++ {
		if text[at] != ':' {
			continue
		}
		name := strings.TrimSpace(text[:at])
		if ways.last = name; ways.colon == "" {
			ways.colon = name
		}
		if at+1 == len(line) || line[at+1] == ' ' || line[at+1] == '\t' {
			ways.spaced = name
			break
		}
	}
	return ways
}

// waysBelow gives the ways of each line of a value below its first one that has any. It takes the
// lines as the file has them, with the comments, so nothing that readINI does can hide one.
func (file *iniText) waysBelow(block iniBlock) (lines []iniWays) {
	for _, line := range file.lines[block.from+1 : block.to] {
		if ways := waysOf(strings.TrimSpace(line)); ways != (iniWays{}) {
			lines = append(lines, ways)
		}
	}
	return lines
}

// cutINI cuts a file into its lines and finds the ones that have a meaning of their own.
func cutINI(content string) *iniText {
	file := &iniText{lines: strings.SplitAfter(content, "\n")}
	if last := len(file.lines) - 1; file.lines[last] == "" {
		file.lines = file.lines[:last]
	}
	top := math.MaxInt // how far in the last line is that is not below another one
	for number := 0; number < len(file.lines); number++ {
		raw := file.lines[number]
		text := strings.TrimSpace(raw)
		if text == "" {
			continue
		}
		if text[0] == ';' || text[0] == '#' {
			// Some apps end a line there. That matters when a key or a section follows.
			for _, part := range strings.Split(text, "\r")[1:] {
				part = strings.TrimSpace(part)
				_, header := configdoc.INIHeader(part)
				file.unclear = file.unclear || header || waysOf(part) != (iniWays{})
			}
			continue
		}
		file.unclear = file.unclear || strings.Contains(text, "\r")
		line := iniLine{number: number, indent: strings.Index(raw, text), text: text}
		line.section, line.header = configdoc.INIHeader(text)
		if line.indent > top && text[0] == '[' && (line.header || !strings.Contains(text, "=")) {
			file.unclear = true
		}
		if line.header {
			top = math.MaxInt
		} else {
			top = min(top, line.indent)
			for _, colons := range []bool{false, true} {
				key, value := iniKey(text, colons)
				file.unclear = file.unclear || key != "" && iniGoesOn(value)
			}
		}
		file.used = append(file.used, line)
	}
	return file
}

// colonsNameKeys reports that a file separates its keys with ":". In another file "a: b=1" is
// the key "a: b".
func colonsNameKeys(content string) bool {
	return slices.ContainsFunc(cutINI(content).used, func(line iniLine) bool {
		return strings.Index(line.text, "=") <= 0 && iniColonKey.MatchString(line.text) || iniColonAddress.MatchString(line.text)
	})
}

// iniKey gives the key and the value of a line. "=" separates them, or ":" after a plain name.
func iniKey(text string, colons bool) (key, value string) {
	at := strings.Index(text, "=")
	if at <= 0 || colons {
		if name := iniColonKey.FindStringSubmatchIndex(text); name != nil {
			return text[:name[3]], strings.TrimSpace(text[name[1]:])
		}
	}
	if at > 0 {
		return strings.TrimSpace(text[:at]), strings.TrimSpace(text[at+1:])
	}
	return "", text
}

// readINI finds the keys of a file. Its work grows with the length of the file.
func readINI(content string, colons bool) *iniText {
	file := cutINI(content)
	file.sections = map[string]*iniEnd{"": {line: -1}}
	lines := file.used

	// The lines below each one that are further in, and how many of the lines before it are keys.
	keys := make([]int, len(lines)+1)
	for at := len(lines) - 1; at >= 0; at-- {
		end := at + 1
		for !lines[at].header && end < len(lines) && !lines[end].header && lines[end].indent > lines[at].indent {
			end = lines[end].end
		}
		lines[at].end = end
	}
	for at, line := range lines {
		keys[at+1] = keys[at]
		if isINISetting(line.text) {
			keys[at+1]++
		}
	}

	section, place := "", file.sections[""]
	for at := 0; at < len(lines); {
		line := lines[at]
		if line.header {
			section, place = line.section, nil // new keys go where the name comes first
			if file.sections[section] == nil {
				place = &iniEnd{line: line.number}
				file.sections[section] = place
			}
			at++
			continue
		}
		key, value := iniKey(line.text, colons)
		// The lines that are further in are the value of a key without one. Below a value they are
		// a part of it too, unless all of them are keys. An address or an option is no key.
		end, below, belowKeys := at+1, line.end-at-1, keys[line.end]-keys[at+1]
		if key != "" && value == "" || belowKeys < below && (key != "" || belowKeys == 0) {
			end = line.end
		}
		if last := lines[end-1]; end < len(lines) && strings.HasSuffix(last.text, `\`) &&
			lines[end].number == last.number+1 && !lines[end].header {
			next, _ := iniKey(lines[end].text, false)
			file.unclear = file.unclear || next == "" || iniNoKey.MatchString(lines[end].text)
		}
		block := iniBlock{place: iniPlace{section, key}, from: line.number, to: lines[end-1].number + 1}
		if other, _ := iniKey(line.text, false); colons && key != "" && other != "" && other != key && !iniColonAddress.MatchString(line.text) {
			block.other = other
		}
		block.indent = file.lines[line.number][:line.indent]
		var whole strings.Builder
		whole.WriteString(value)
		for i, more := range lines[at:end] {
			if i > 0 {
				whole.WriteString("\n" + strings.TrimRight(strings.TrimPrefix(file.lines[more.number], block.indent), " \t\r\n"))
			}
		}
		block.value = whole.String()
		file.blocks = append(file.blocks, block)
		if place != nil {
			place.line = block.to - 1
			if !place.filled || len(block.indent) < len(place.indent) {
				place.indent, place.filled = block.indent, true
			}
		}
		at = end
	}
	return file
}

// lists gives the values of each key, in the order of the file.
func (file *iniText) lists() map[iniPlace][]string {
	lists := map[iniPlace][]string{}
	for _, block := range file.blocks {
		lists[block.place] = append(lists[block.place], block.value)
	}
	return lists
}

// written gives the lines of a block below indent, each with the line end of another line.
func (file *iniText) written(block iniBlock, indent, end string) string {
	var text strings.Builder
	for _, line := range file.lines[block.from:block.to] {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) != "" {
			line = indent + strings.TrimPrefix(line, block.indent)
		}
		text.WriteString(line + end)
	}
	return text.String()
}

// mergeINIText does the work of MergeINI for a text that is not empty.
func mergeINIText(target, source string) (string, error) {
	colons := colonsNameKeys(target) || colonsNameKeys(source)
	own, saved := readINI(target, colons), readINI(source, colons)
	if own.unclear || saved.unclear {
		return "", errINIRefused
	}

	// A file ends with a line end or without one, and stays so.
	fileEnd, open := "\n", !strings.HasSuffix(target, "\n")
	if strings.Contains(target, "\r\n") || !strings.Contains(target, "\n") && strings.Contains(source, "\r\n") {
		fileEnd = "\r\n"
	}
	if open && len(own.lines) > 0 {
		own.lines[len(own.lines)-1] += fileEnd
	}
	endOf := func(line int) string {
		if len(own.lines) == 0 {
			return fileEnd
		}
		text := own.lines[max(line, 0)]
		return text[len(strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")):]
	}

	want, wanted := own.lists(), saved.lists()
	mine := map[iniPlace][]iniBlock{}
	words := map[iniPlace]bool{} // by section and text
	for _, block := range own.blocks {
		mine[block.place] = append(mine[block.place], block)
		if block.place.key == "" {
			words[iniPlace{block.place.section, block.value}] = true
		}
	}
	// goes reports that the lines of a value can go. Each one that can be a setting of its own is there
	// again with the same ways: in the saved value of the key, or as a saved key of the section.
	type setting struct {
		place iniPlace // without the key for a key of the section
		ways  iniWays
	}
	again := map[setting]bool{}
	for _, block := range saved.blocks {
		for _, ways := range saved.waysBelow(block) {
			again[setting{block.place, ways}] = true
		}
		if block.place.key != "" {
			again[setting{iniPlace{section: block.place.section}, waysOf(strings.TrimSpace(saved.lines[block.from]))}] = true
		}
	}
	goes := func(line iniBlock) bool {
		return !slices.ContainsFunc(own.waysBelow(line), func(ways iniWays) bool {
			return !again[setting{line.place, ways}] && !again[setting{iniPlace{section: line.place.section}, ways}]
		})
	}
	type change struct {
		to   int
		text string
	}
	instead, after := map[int]change{}, map[int][]string{}
	added, order := map[string][]string{}, []string{} // the lines of each new section
	taken := map[iniPlace]int{}
	for _, block := range saved.blocks {
		place := block.place
		switch {
		case place.key != "":
			at, list := taken[place], mine[place]
			taken[place]++
			want[place] = wanted[place]
			if at < len(list) {
				if line := list[at]; line.value != block.value {
					// The lines can be settings of their own, or the "=" can name another one.
					if line.other != block.other || !goes(line) {
						return "", errINIRefused
					}
					instead[line.from] = change{line.to, saved.written(block, line.indent, endOf(line.from))}
				}
				continue
			}
			if len(list) > 0 {
				last := list[len(list)-1]
				after[last.to-1] = append(after[last.to-1], saved.written(block, last.indent, endOf(last.to-1)))
				continue
			}
		case words[iniPlace{place.section, block.value}]:
			continue
		default:
			want[place] = append(want[place], block.value)
		}
		if end := own.sections[place.section]; end != nil {
			indent := block.indent
			if end.filled {
				indent = end.indent
			}
			after[end.line] = append(after[end.line], saved.written(block, indent, endOf(end.line)))
			continue
		}
		if len(added[place.section]) == 0 {
			order = append(order, place.section)
			added[place.section] = []string{"[" + place.section + "]" + fileEnd}
		}
		added[place.section] = append(added[place.section], saved.written(block, block.indent, fileEnd))
	}
	for _, line := range own.blocks {
		count, isSaved := taken[line.place]
		if !isSaved {
			continue
		}
		if taken[line.place]--; count > 0 {
			continue // it was compared above
		}
		if line.other != "" || !goes(line) {
			return "", errINIRefused
		}
		instead[line.from] = change{to: line.to}
	}

	var text strings.Builder
	add := func(lines []string) {
		for _, line := range lines {
			text.WriteString(line)
		}
	}
	add(after[-1])
	for at := 0; at < len(own.lines); {
		change, changed := instead[at]
		if !changed {
			change.to, change.text = at+1, own.lines[at]
		}
		text.WriteString(change.text)
		for ; at < change.to; at++ {
			add(after[at])
		}
	}
	for _, section := range order {
		add(added[section])
	}
	merged := text.String()
	if open {
		merged = strings.TrimSuffix(merged, "\n")
		if fileEnd == "\r\n" {
			merged = strings.TrimSuffix(merged, "\r")
		}
	}

	// A line can mean something else below another one. So the result is read again, and it is
	// written only when each key of the saved file has its values and nothing else changed.
	result := readINI(merged, colons)
	got := result.lists()
	for _, lists := range []map[iniPlace][]string{got, want} {
		for place, lines := range lists {
			if place.key == "" {
				slices.Sort(lines)
			}
		}
	}
	if result.unclear || !maps.EqualFunc(want, got, slices.Equal) {
		return "", errINIRefused
	}
	if colons && !colonsNameKeys(merged) && !colonsNameKeys(source) {
		// The line that showed the ":" is gone, so the next run reads the keys in another way.
		if again, err := mergeINIText(merged, source); err != nil || again != merged {
			return "", errINIRefused
		}
	}
	return merged, nil
}
