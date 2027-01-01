// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	doubleQuoted = `"(?:[^"\\\n]|\\.)*"`
	windowsName  = `(?:windows|win32|win64|mswin)`
)

var (
	// nosemgrep: ep-word-search-go -- the marks of quotes and comments, not words
	quotedOrComment = regexp.MustCompile(`(?m)` + doubleQuoted + "|'[^'\n]*'|`[^`\n]*`" +
		`|--\[\[(?s:.*?)(?:\]\]|\z)|<!--(?s:.*?)(?:-->|\z)|<#(?s:.*?)(?:#>|\z)|(?:^|\s)/\*(?s:.*?)(?:\*/|\z)` +
		`|(?:^|[ \t])(?:#|//|;|--(?:[\s\[-]|$)|"[^"\n]*$)[^\n]*`)
	jsonToken    = regexp.MustCompile(doubleQuoted + `|//[^\n]*|/\*(?s:.*?)(?:\*/|\z)|[{}\[\],]`)
	windowsPaths = regexp.MustCompile("(?:[A-Za-z]:|%\\w+%)[\\\\/][^\"'`,;]*")
	humps        = regexp.MustCompile(`([a-z])([A-Z])`)
	namesWindows = regexp.MustCompile(`(?i)(?:^|[^a-z\\/]|[^a-z]is_?)` + windowsName + `(?:[^a-z]|$)`)
	// nosemgrep: ep-word-search-go -- keys of a settings file, not free text
	oneSystem     = regexp.MustCompile(`(?i)^\s*(?:-\s+)?["']?(?:[\w.]*_)?(?:os|platform|system|for|when)["']?\s*[:=]\s*["']?(?:is_?)?` + windowsName + `["']?\s*,?\s*$`)
	header        = regexp.MustCompile(`^\s*\[+\s*[\w.-][^\],]*\]+\s*$`)
	listItem      = regexp.MustCompile(`^\s*-\s+`)
	quotedText    = regexp.MustCompile("\"((?:[^\"\\\\]|\\\\.)*)\"|'([^']*)'|`([^`]*)`")
	plainValue    = regexp.MustCompile("(?:[:=]\\s*|^\\s*-\\s+)([^\\s\"'`,;#(\\[{][^\"'`,;#]*)")
	nameOfSetting = regexp.MustCompile(`([\w.$-]+)["'\])]*\s*(:=|[:=])?[\s{\[-]*$`)
	argument      = regexp.MustCompile("^\\s+[-/\"'`%${@\\\\]")
	startsAPath   = regexp.MustCompile(`^(?:[A-Za-z]:|[%$~.\\/])`)
	// nosemgrep: ep-word-search-go -- keywords at the start of a line of a script, not free text
	asksFirst = regexp.MustCompile(`(?m)^\s*(?:if|elif|elseif)\b`)
	noProgram = regexp.MustCompile(`[*?<>|"]|://|^//`)
)

// A setting whose last word is one of running runs its value. With a word of comparing it only
// looks for a program. A system can stand at the end of the name.
var (
	// nosemgrep: ep-word-set-hint-go -- words in the name of a setting, not free text
	running = []string{"shell", "program", "prog", "command", "cmd", "exec", "executable", "run", "terminal", "path", "editor", "edit", "open", "opener", "pager", "browser", "launcher", "interpreter"}
	// nosemgrep: ep-word-search-go -- words in the name of a setting, not free text
	comparing = regexp.MustCompile(`filter|match|ignore|exclude|skip`)
	// nosemgrep: ep-word-set-hint-go -- names of operating systems in the name of a setting
	systems = []string{"linux", "unix", "osx", "mac", "macos", "darwin"}
)

// runsItsValue says whether the setting with this name runs the program that its value names.
func runsItsValue(setting string) bool {
	words := strings.FieldsFunc(strings.ToLower(humps.ReplaceAllString(setting, "$1 $2")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for len(words) > 0 && slices.Contains(systems, words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	return len(words) > 0 && slices.Contains(running, strings.TrimSuffix(words[len(words)-1], "s")) &&
		!slices.ContainsFunc(words, comparing.MatchString)
}

// isForWindows says whether text names Windows, other than as a folder of a path.
func isForWindows(text string) bool {
	return namesWindows.MatchString(humps.ReplaceAllString(windowsPaths.ReplaceAllString(text, ""), "$1 $2"))
}

func isJSON(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return strings.HasPrefix(ext, ".json") || slices.Contains([]string{".code-snippets", ".sublime-settings", ".sublime-keymap", ".sublime-mousemap"}, ext)
}

// blank puts a space for every byte of text and keeps the ends of its lines.
func blank(text string) string {
	out := []byte(text)
	for i, b := range out {
		if b != '\n' {
			out[i] = ' '
		}
	}
	return string(out)
}

// foundProgram is a program of Windows with the line that runs it, from 1.
type foundProgram struct {
	line int
	name string
}

// windowsPrograms gives the programs of Windows that the file name runs, and the text without the parts for Windows. A file for several systems has such parts, and
// what they name is right there. In JSON the names above a value say that, in other files the
// lines and the sections.
func windowsPrograms(name, text string) (programs []foundProgram, rest string) {
	if isJSON(name) {
		return windowsProgramsInJSON(text)
	}
	code := strings.Split(quotedOrComment.ReplaceAllStringFunc(text, func(found string) string {
		if last := len(found) - 1; last > 0 && found[0] == found[last] && strings.Contains("\"'`", found[:1]) {
			return found
		}
		return blank(found)
	}), "\n")
	lines := strings.Split(text, "\n")
	above := ""
	for i, part := range windowsParts(code, lines) {
		switch {
		case part:
			lines[i] = ""
		case strings.TrimSpace(code[i]) != "":
			if program := windowsProgramIn(code[i], above, strings.EqualFold(path.Ext(name), ".kdl")); program != "" {
				if near := above + "\n" + code[i]; !asksFirst.MatchString(near) || strings.Count(near, program) == 1 {
					programs = append(programs, foundProgram{i + 1, program}) // the file does not ask before whether it is there
				}
			}
			above = code[i]
		}
	}
	return programs, strings.Join(lines, "\n")
}

// windowsParts says of each line whether it is for Windows only: it says so itself, it is further
// in than a line above it that says so, or it is in a section or a list item that says so. code
// is lines without the comments.
func windowsParts(code, lines []string) []bool {
	parts, open, section := make([]bool, len(lines)), -1, false
	indent := func(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }
	for i, line := range code {
		in := indent(lines[i])
		if strings.TrimSpace(line) == "" {
			parts[i] = section || open >= 0 && in > open
			continue
		}
		if header.MatchString(line) {
			section = isForWindows(line)
		}
		parts[i] = section || open >= 0 && in > open
		if parts[i] && !section {
			continue
		}
		open = -1
		if !section && isForWindows(line) {
			parts[i], open = true, in
		}
	}
	done := map[int]int{} // by the column of a block, where the last such block ends
	for i, line := range code {
		column := max(indent(line), len(listItem.FindString(line)))
		if i < done[column] || !oneSystem.MatchString(line) {
			continue
		}
		first, last := i, i+1
		for {
			parts[first] = true
			item := len(listItem.FindString(code[first]))
			if first == 0 || item > 0 && item == column {
				break
			}
			first--
			above := code[first]
			if strings.TrimSpace(above) != "" && (header.MatchString(above) || max(indent(above), len(listItem.FindString(above))) < column) {
				break
			}
		}
		for ; last < len(code) && (strings.TrimSpace(code[last]) == "" || !header.MatchString(code[last]) && indent(code[last]) >= column); last++ {
			parts[last] = true
		}
		done[column] = last
	}
	return parts
}

// windowsProgramsInJSON is windowsPrograms for JSON, with or without comments.
func windowsProgramsInJSON(text string) (programs []foundProgram, rest string) {
	type part struct {
		start, name int // where it begins, and where the last name in it does
		key         string
		list, used  bool // used is set after the first item of a list
		windows     bool
		before      int // how many programs were found before it
	}
	var others [][2]int // what is for Windows
	remove := func(from, to int) {
		for len(others) > 0 && others[len(others)-1][0] >= from {
			others = others[:len(others)-1]
		}
		others = append(others, [2]int{from, to})
	}
	open, line, counted := []*part{{}}, 1, 0
	for _, at := range jsonToken.FindAllStringIndex(text, -1) {
		token, top := text[at[0]:at[1]], open[len(open)-1]
		line, counted = line+strings.Count(text[counted:at[0]], "\n"), at[0]
		switch token[0] {
		case ',':
			top.used = true
		case '{', '[':
			below := &part{start: at[0], list: token == "[", windows: !top.list && isForWindows(top.key), before: len(programs)}
			if below.list {
				below.key = top.key
			}
			open = append(open, below)
		case '}', ']':
			if len(open) == 1 {
				continue
			}
			open = open[:len(open)-1]
			if top.windows {
				remove(top.start, at[1])
				programs = programs[:top.before]
			}
		case '"':
			value := token[1 : len(token)-1]
			switch {
			case !top.list && strings.HasPrefix(strings.TrimLeft(text[at[1]:], " \t\r\n"), ":"):
				top.key, top.name = value, at[0]
			case !top.list && isForWindows(top.key):
				remove(top.name, at[1])
			case !top.list && oneSystem.MatchString(top.key+":"+value):
				top.windows = true
			case (!top.list || !top.used) && runsItsValue(top.key):
				if program := windowsProgram(value); program != "" {
					programs = append(programs, foundProgram{line, program})
				}
			}
		}
	}
	kept := []byte(text)
	for _, other := range others {
		copy(kept[other[0]:], blank(text[other[0]:other[1]]))
	}
	return programs, string(kept)
}

// windowsProgramIn gives the name of a program of Windows that a setting on line runs, or "".
// above is the line before it, which can hold the name of the setting. noSign says that the file
// has no sign between a name and its value.
func windowsProgramIn(line, above string, noSign bool) string {
	runs := func(before string) bool {
		before = before[max(0, len(before)-200):] // enough for a name
		if strings.Trim(before, " \t-[{") == "" {
			before = above + before
		}
		setting := nameOfSetting.FindStringSubmatch(before)
		return setting != nil && (setting[2] != "" || noSign) && runsItsValue(setting[1])
	}
	for _, at := range quotedText.FindAllStringSubmatchIndex(line, -1) {
		if after := strings.TrimLeft(line[at[1]:], " \t"); strings.HasPrefix(after, ":") || strings.HasPrefix(after, "=") && !strings.HasPrefix(after, "==") {
			continue // the name of a setting
		}
		for group := 2; group < len(at); group += 2 {
			if at[group] < 0 {
				continue
			}
			if name := windowsProgram(line[at[group]:at[group+1]]); name != "" && runs(line[:at[0]]) {
				return name
			}
		}
	}
	plain := quotedText.ReplaceAllString(line, `""`)
	if at := plainValue.FindStringSubmatchIndex(plain); at != nil && runs(plain[:at[2]]) {
		return windowsProgram(plain[at[2]:at[3]])
	}
	return ""
}

// windowsProgram gives the name of the program of Windows that value is, with or without a path
// and arguments.
func windowsProgram(value string) string {
	value = strings.TrimSpace(strings.TrimLeft(value, `\"' `))
	program, rest := value, ""
	if at := strings.Index(strings.ToLower(value), ".exe"); at >= 0 {
		program, rest = value[:at+4], strings.TrimLeft(value[at+4:], `\"'`)
	} else if at := strings.IndexAny(value, " \t"); at >= 0 {
		program, rest = value[:at], value[at:]
	}
	if noProgram.MatchString(program) || rest != "" && !argument.MatchString(rest) ||
		strings.ContainsAny(program, " \t") && !startsAPath.MatchString(program) {
		return ""
	}
	name := program[strings.LastIndexAny(program, `\/`)+1:]
	if lower := strings.ToLower(name); strings.HasSuffix(lower, ".exe") && lower != ".exe" || slices.Contains([]string{"powershell", "pwsh", "cmd", "wsl"}, lower) {
		return name
	}
	return ""
}

// programsThere gives the question whether a program is on the computer goos after a run. here
// says that it is this computer. An app that the run installs or finds brings the commands of its
// module, also when this session does not have the folder of the command on its PATH yet.
// afterSetup says that the run can set up Nix, so the apps count that wait for it.
func programsThere(goos string, here, afterSetup bool, actions []ApplyAction, apps []manifest.App, catalog map[string]*modules.Module) func(name string) bool {
	brings := map[string]bool{}
	for id := range modulesOfActions(actions, apps, catalog, func(a ApplyAction) bool { return a.isThere(false) || a.arrives(afterSetup) }) {
		if platform := catalog[id].PlatformFor(goos); platform != nil {
			for _, check := range platform.Verify {
				brings[check.Command] = brings[check.Command] || check.Type == "command-exists"
			}
		}
	}
	return func(name string) bool {
		if brings[name] {
			return true
		}
		_, err := commandpath.Look(name)
		return here && err == nil
	}
}
