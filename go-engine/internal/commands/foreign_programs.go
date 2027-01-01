// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	doubleQuoted = `"(?:[^"\\\n]|\\.)*"`
	windowsName  = `(?:windows|win32|win64|mswin)`
	linuxName    = `(?:linux|unix)`
	linuxPaths   = "(?:^|[\\s\"'`=:])~?/[^\"'`,;]*"
)

var (
	// nosemgrep: ep-word-search-go -- the marks of quotes and comments, not words
	quotedOrComment = regexp.MustCompile(`(?m)` + doubleQuoted + "|'[^'\n]*'|`[^`\n]*`" +
		`|--\[\[(?s:.*?)(?:\]\]|\z)|<!--(?s:.*?)(?:-->|\z)|<#(?s:.*?)(?:#>|\z)|(?:^|\s)/\*(?s:.*?)(?:\*/|\z)` +
		`|(?:^|[ \t])(?:#|//|;|--(?:[\s\[-]|$)|"[^"\n]*$)[^\n]*`)
	jsonToken     = regexp.MustCompile(doubleQuoted + `|//[^\n]*|/\*(?s:.*?)(?:\*/|\z)|[{}\[\],]`)
	humps         = regexp.MustCompile(`([a-z])([A-Z])`)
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

// oldSystem is what the search knows of the system that a file comes from.
type oldSystem struct {
	names   *regexp.Regexp // a text that names it
	only    *regexp.Regexp // a setting that says that what stands around it is for this system alone
	paths   *regexp.Regexp // whose folders can have such a name too
	program func(value string) string
}

func systemNamed(name, paths string, program func(string) string) *oldSystem {
	return &oldSystem{
		names: regexp.MustCompile(`(?i)(?:^|[^a-z\\/]|[^a-z]is_?)` + name + `(?:[^a-z]|$)`),
		// nosemgrep: ep-word-search-go -- keys of a settings file, not free text
		only:    regexp.MustCompile(`(?i)^\s*(?:-\s+)?["']?(?:[\w.]*_)?(?:os|platform|system|for|when)["']?\s*[:=]\s*["']?(?:is_?)?` + name + `["']?\s*,?\s*$`),
		paths:   regexp.MustCompile(paths),
		program: program,
	}
}

var (
	oldWindows = systemNamed(windowsName, "(?:[A-Za-z]:|%\\w+%)[\\\\/][^\"'`,;]*", windowsProgram)
	oldLinux   = systemNamed(linuxName, linuxPaths, linuxProgram)
	// Between two computers with Linux, the parts of a file for Linux count, and those for other systems do not.
	otherLinux = systemNamed(`(?:windows|win32|win64|mswin|osx|macos|mac|darwin)`, linuxPaths, programOfLinux)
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

// isFor says whether text names the system, other than as a folder of a path.
func (old *oldSystem) isFor(text string) bool {
	return old.names.MatchString(humps.ReplaceAllString(old.paths.ReplaceAllString(text, ""), "$1 $2"))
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

// foundProgram is a program of the old system with the line that runs it, from 1.
type foundProgram struct {
	line int
	name string
}

// programsIn gives the programs of the system that the file name runs, and the text without the parts for
// that system. A file for several systems has such parts, and what they name is right there. In JSON the names above a value say that, in other files the
// lines and the sections.
func (old *oldSystem) programsIn(name, text string) (programs []foundProgram, rest string) {
	if isJSON(name) {
		return old.programsInJSON(text)
	}
	code := strings.Split(quotedOrComment.ReplaceAllStringFunc(text, func(found string) string {
		if last := len(found) - 1; last > 0 && found[0] == found[last] && strings.Contains("\"'`", found[:1]) {
			return found
		}
		return blank(found)
	}), "\n")
	lines := strings.Split(text, "\n")
	above := ""
	for i, part := range old.parts(code, lines) {
		switch {
		case part:
			lines[i] = ""
		case strings.TrimSpace(code[i]) != "":
			if program := old.programIn(code[i], above, strings.EqualFold(path.Ext(name), ".kdl")); program != "" {
				if near := above + "\n" + code[i]; !asksFirst.MatchString(near) || strings.Count(near, program) == 1 {
					programs = append(programs, foundProgram{i + 1, program}) // the file does not ask before whether it is there
				}
			}
			above = code[i]
		}
	}
	return programs, strings.Join(lines, "\n")
}

// parts says of each line whether it is for the system only: it says so itself, it is further
// in than a line above it that says so, or it is in a section or a list item that says so. code
// is lines without the comments.
func (old *oldSystem) parts(code, lines []string) []bool {
	parts, open, section := make([]bool, len(lines)), -1, false
	indent := func(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }
	for i, line := range code {
		in := indent(lines[i])
		if strings.TrimSpace(line) == "" {
			parts[i] = section || open >= 0 && in > open
			continue
		}
		if header.MatchString(line) {
			section = old.isFor(line)
		}
		parts[i] = section || open >= 0 && in > open
		if parts[i] && !section {
			continue
		}
		open = -1
		if !section && old.isFor(line) {
			parts[i], open = true, in
		}
	}
	done := map[int]int{} // by the column of a block, where the last such block ends
	for i, line := range code {
		column := max(indent(line), len(listItem.FindString(line)))
		if i < done[column] || !old.only.MatchString(line) {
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

// programsInJSON is programsIn for JSON, with or without comments.
func (old *oldSystem) programsInJSON(text string) (programs []foundProgram, rest string) {
	type part struct {
		start, name int // where it begins, and where the last name in it does
		key         string
		list, used  bool // used is set after the first item of a list
		ours        bool // for the system
		before      int  // how many programs were found before it
	}
	var others [][2]int // what is for the system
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
			below := &part{start: at[0], list: token == "[", ours: !top.list && old.isFor(top.key), before: len(programs)}
			if below.list {
				below.key = top.key
			}
			open = append(open, below)
		case '}', ']':
			if len(open) == 1 {
				continue
			}
			open = open[:len(open)-1]
			if top.ours {
				remove(top.start, at[1])
				programs = programs[:top.before]
			}
		case '"':
			value := token[1 : len(token)-1]
			switch {
			case !top.list && strings.HasPrefix(strings.TrimLeft(text[at[1]:], " \t\r\n"), ":"):
				top.key, top.name = value, at[0]
			case !top.list && old.isFor(top.key):
				remove(top.name, at[1])
			case !top.list && old.only.MatchString(top.key+":"+value):
				top.ours = true
			case (!top.list || !top.used) && runsItsValue(top.key):
				if program := old.program(value); program != "" {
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

// programIn gives the name of a program of the system that a setting on line runs, or "".
// above is the line before it, which can hold the name of the setting. noSign says that the file
// has no sign between a name and its value.
func (old *oldSystem) programIn(line, above string, noSign bool) string {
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
			if name := old.program(line[at[group]:at[group+1]]); name != "" && runs(line[:at[0]]) {
				return name
			}
		}
	}
	plain := quotedText.ReplaceAllString(line, `""`)
	if at := plainValue.FindStringSubmatchIndex(plain); at != nil && runs(plain[:at[2]]) {
		return old.program(plain[at[2]:at[3]])
	}
	return ""
}

// windowsProgram gives the program of Windows that value is, as it is written there: with its path when it
// has one, and without its arguments.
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
		return program
	}
	return ""
}

// linuxShells are the shells that a terminal of Linux starts and that Windows does not have. PowerShell and
// Nushell are on both.
// nosemgrep: ep-word-set-hint-go -- names of programs, not free text
var linuxShells = []string{"sh", "bash", "dash", "zsh", "fish", "ksh", "tcsh", "csh"}

// linuxProgram gives the shell of Linux that value starts, as it is written there: with its path when it has
// one, and without its arguments. Every other program is missed: its name does not say that only Linux has it.
func linuxProgram(value string) string {
	program, rest, _ := strings.Cut(strings.TrimSpace(strings.TrimLeft(value, `"' `)), " ")
	program = strings.TrimRight(program, `"'`)
	if noProgram.MatchString(program) || rest != "" && !argument.MatchString(" "+rest) {
		return ""
	}
	if name := path.Base(program); slices.Contains(linuxShells, name) && (name == program || startsAPath.MatchString(program)) {
		return program
	}
	return ""
}

// programOfLinux is linuxProgram for a file that comes to another computer with Linux. There PowerShell and
// Nushell count too, and every program that value names by its path in a folder for programs.
func programOfLinux(value string) string {
	program, rest, _ := strings.Cut(strings.TrimSpace(strings.TrimLeft(value, `"' `)), " ")
	program = strings.TrimRight(program, `"'`)
	if noProgram.MatchString(program) || rest != "" && !argument.MatchString(" "+rest) {
		return ""
	}
	if folder := path.Base(path.Dir(program)); (folder == "bin" || folder == "sbin") && (program[0] == '/' || homeFolder.MatchString(program)) {
		return program
	}
	if program == "nu" || program == "pwsh" {
		return program
	}
	return linuxProgram(value)
}

// hostLook is what the search knows of the computer that a file comes to.
type hostLook struct {
	goos    string
	program func(name string) bool // whether it has the program
	// place says whether something is at a path there. It is nil when nobody can look, as in plan --target.
	place func(path string) bool
}

// from gives what the search knows of the system goos, for a file that comes from there.
func (c hostLook) from(goos string) *oldSystem {
	switch {
	case goos != modules.PlatformLinux:
		return oldWindows
	case c.goos == modules.PlatformLinux && c.place != nil:
		return otherLinux
	}
	return oldLinux
}

// has reports whether the computer has program, a name or a path. A path counts by what is there and by
// nothing else: a program with the same name in another folder is not the one that the file starts.
func (c hostLook) has(program string) bool {
	return c.program(program) || namesPath(program) && c.place != nil && c.place(program)
}

func namesPath(program string) bool { return strings.ContainsAny(program, `/\`) }

var homeFolder = regexp.MustCompile(`^(?:~|\$HOME|\$\{(?:env:)?HOME\})/`)

// inHome writes a path in the home folder out in full, and gives every other one as it is.
func inHome(at string) string {
	return homeFolder.ReplaceAllStringFunc(at, func(string) string {
		home, _ := os.UserHomeDir()
		return strings.TrimSuffix(filepath.ToSlash(home), "/") + "/"
	})
}

// nosemgrep: ep-word-search-go -- names of folders in a path, not free text
var movedText = regexp.MustCompile(`(?:^|file://|[^\w./~*})-])(/(?:home|mnt|media|run/media)/)[^\s/"'*]`)

// lacksPlace reports a path on line that is not on this computer, among those that another one with the same
// system need not have: below the home folder of another name, and where drives are mounted. home is the
// name of the home folder here. Nobody knows where a path without quotes ends, so it is there when any of
// its beginnings is.
func lacksPlace(line, home string, there func(path string) bool) bool {
	for _, at := range movedText.FindAllStringSubmatchIndex(line, -1) {
		whole := line[at[2]:min(len(line), at[2]+4096)]
		if end := strings.IndexAny(whole, "\"'`<>|*?$"); end > 0 {
			whole = whole[:end]
		}
		whole = strings.ReplaceAll(whole, `\ `, " ")
		if strings.HasPrefix(whole+"/", "/home/"+home+"/") {
			continue
		}
		if strings.HasSuffix(line[:at[2]], "file://") {
			if text, err := url.PathUnescape(whole); err == nil {
				whole = text
			}
		}
		found := there(strings.TrimSpace(whole))
		for end := len(whole) - 1; end > 0 && !found; end-- {
			if strings.IndexByte(" \t\r:;,)]}", whole[end]) >= 0 && strings.Count(whole[:end], "/") > 1 {
				found = there(whole[:end])
			}
		}
		if !found {
			return true
		}
	}
	return false
}

// slowPlace is how long a look at one path may take. A network drive that does not answer would hold the
// run up for good.
var slowPlace = 2 * time.Second

// lookAt is how placesThere looks at a path. A link that leads nowhere is nothing.
var lookAt = func(path string) error { _, err := os.Stat(path); return err }

// placesThere gives the question whether Endstate finds something at a path on this computer. What it cannot
// look at, and a path of which nobody knows the start, it does not find. Neither does it find a path that
// names a network share or leads to one through a link: a settings file chose the path, and a look at it would
// contact that computer. The same holds for what lies below /net. After one path that does not answer it asks no
// other one on the same drive.
func placesThere() func(path string) bool {
	known, silent := map[string]bool{}, map[string]bool{}
	return func(at string) bool {
		at = inHome(at)
		if !strings.HasPrefix(at, "/") && !filepath.IsAbs(at) || safepath.NetworkShare(at) != "" {
			return false
		}
		drive := strings.Join(strings.SplitN(at, "/", 4)[:min(3, strings.Count(at, "/")+1)], "/")
		if there, again := known[at]; again || silent[drive] {
			return there
		}
		answer := make(chan error, 1)
		go func() {
			if belowNet(at) {
				answer <- restore.ErrOnNetworkShare
				return
			}
			share, err := safepath.LeadsToShare("", at)
			switch {
			case err != nil:
			case share != "":
				err = restore.ErrOnNetworkShare
			default:
				err = lookAt(at)
			}
			answer <- err
		}()
		select {
		case err := <-answer:
			known[at] = err == nil
		case <-time.After(slowPlace):
			silent[drive] = true
		}
		return known[at]
	}
}

// maxLinksOfPlace is how many links one path may go through.
const maxLinksOfPlace = 40

// belowNet says that a path with / at its start is below /net, or leads there through a link. Where a system
// connects folders on demand, each name in /net is another computer, and a look at it contacts that one. It reads
// the links on the way one by one and nothing below /net.
func belowNet(at string) bool {
	if !strings.HasPrefix(at, "/") {
		return false
	}
	place, left := "/", strings.Split(at, "/")
	for links := 0; len(left) > 0; {
		name := left[0]
		left = left[1:]
		if name == "" || name == "." {
			continue
		}
		next := path.Join(place, name)
		if name != ".." && (strings.EqualFold(place, "/net") || strings.EqualFold(place, "/System/Volumes/Data/net")) {
			return true
		}
		target, err := os.Readlink(next)
		if err != nil || strings.EqualFold(next, "/net") { // macOS has a link there
			place = next
			continue
		}
		if links++; links > maxLinksOfPlace {
			return true // it ends nowhere
		}
		target = filepath.ToSlash(target)
		if strings.HasPrefix(target, "/") {
			place = "/"
		}
		left = append(strings.Split(target, "/"), left...)
	}
	return false
}

// programsThere gives what the search knows of the computer goos after a run: its programs and its places. here
// says that it is this computer. An app that the run installs or finds brings the commands of its
// module, also when this session does not have the folder of the command on its PATH yet. By a path they
// count only when they are there, and in a preview when the run puts them there.
// afterSetup says that the run can set up Nix, so the apps count that wait for it.
func programsThere(goos string, here, afterSetup bool, actions []ApplyAction, apps []manifest.App, catalog map[string]*modules.Module) hostLook {
	brings := map[string]bool{}
	bring := func(folder string, counts func(ApplyAction) bool) {
		for id := range modulesOfActions(actions, apps, catalog, counts) {
			if platform := catalog[id].PlatformFor(goos); platform != nil {
				for _, check := range platform.Verify {
					if check.Type == "command-exists" {
						brings[folder+check.Command] = true
					}
				}
			}
		}
	}
	bring("", func(a ApplyAction) bool { return a.isThere(false) || a.arrives(afterSetup) })
	if here {
		bring(filepath.ToSlash(nix.DefaultProfile())+"/bin/", func(a ApplyAction) bool { return a.Driver == "nix" && a.arrives(afterSetup) })
	}
	computer := hostLook{goos: goos, program: func(program string) bool {
		if brings[inHome(program)] {
			return true
		}
		if !here || namesPath(program) {
			return false
		}
		_, err := commandpath.Look(program)
		return err == nil
	}}
	if here {
		computer.place = placesThere()
	}
	return computer
}
