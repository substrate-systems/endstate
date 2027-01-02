// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// endstateProgram is the engine as a document can call it, with a folder and an ending.
const endstateProgram = `(?:go run \./cmd/endstate|(?:[\w.\\/-]*[\\/])?endstate(?:\.(?:exe|ps1|cmd))?)`

var (
	continuedLine = regexp.MustCompile("\\\\\n\\s*")
	// joinedCommand is a call of the engine after another command of the same line.
	joinedCommand = regexp.MustCompile(`(?:\||&&|;)[ \t]*(` + endstateProgram + ` )`)
	// documentedLine is a command line in a code block, after a prompt or a variable, or in quotes.
	documentedLine = regexp.MustCompile("(?m)(?:^[ \\t]*(?:\\$ |(?:PS)?> |[A-Z_]+=\\S+ )*|[`'])(" + endstateProgram + ") +([^`'\\n#]+)")
	// nextCommand is what another program gets. A pipe before an option or a < is an alternative.
	nextCommand      = regexp.MustCompile(` (?:&&|\| [A-Za-z]|2>).*`)
	documentedOption = regexp.MustCompile(`(?:^|[\s\[(|])(--?[A-Za-z][A-Za-z0-9-]*)`)
	documentedRow    = regexp.MustCompile("(?m)^\\| `([a-z][a-z-]*)[^`|]*` \\|")
	commandWord      = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// documentProblems says what the command lines in text name that the engine does not have, and
// adds the commands that they do name to found.
func documentProblems(text string, found map[string]bool) (problems []string) {
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	text = continuedLine.ReplaceAllString(strings.ReplaceAll(text, "\r\n", "\n"), " ")
	text = joinedCommand.ReplaceAllString(text, "\n$1")
	for _, match := range documentedLine.FindAllStringSubmatch(text, -1) {
		program, line := match[1], nextCommand.ReplaceAllString(match[2], "")
		if strings.HasSuffix(program, ".ps1") || strings.HasSuffix(program, ".cmd") {
			add("%q calls %s, which does not exist", line, program)
		}
		words := strings.Fields(line)
		if len(words) == 0 || !commandWord.MatchString(words[0]) {
			continue // `endstate --version`, or a placeholder
		}
		command := words[0]
		if _, known := knownCommands[command]; !known {
			add("%q names no command of the engine", line)
			continue
		}
		found[command] = true
		usage := commandUsage(command)
		if usage == usageText {
			usage = "--json --events"
		}
		if slices.Contains([]string{"backup", "account", "schedule", "profile", "saves", "links"}, command) && len(words) > 1 && commandWord.MatchString(words[1]) &&
			!regexp.MustCompile(`(?m)^  `+words[1]+`\b`).MatchString(usage) {
			add("%q names no subcommand of %s", line, command)
		}
		for _, option := range documentedOptions(line) {
			alias := option == "--profile" && slices.Contains([]string{"apply", "verify", "plan"}, command) // of --manifest, as the general help says
			if !alias && !slices.Contains(documentedOptions(usage), option) {
				add("%q has the option %s, which the help of %s does not list", line, option, command)
			}
			if refused := unusableFlag(parseArgs([]string{command, option, "1"})); refused != "" {
				add("%q has the option %s, which the engine refuses", line, refused)
			}
		}
	}
	return problems
}

func documentedOptions(text string) (options []string) {
	for _, option := range documentedOption.FindAllStringSubmatch(text, -1) {
		options = append(options, option[1])
	}
	return options
}

// The readme and the contracts name only commands and options that the engine has, so a person
// who copies a line does not meet an error.
func TestDocumentsNameOnlyCommandsAndOptionsThatExist(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	files, err := filepath.Glob(filepath.Join(root, "docs", "contracts", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, file := range append(files, filepath.Join(root, "readme.md")) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		for _, problem := range documentProblems(string(data), found) {
			t.Errorf("%s: %s", name, problem)
		}
		if name != "readme.md" {
			continue
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		_, commands, _ := strings.Cut(text, "| Command")
		commands, _, _ = strings.Cut(commands, "\n\n")
		rows := documentedRow.FindAllStringSubmatch(commands, -1)
		if len(rows) < 10 {
			t.Errorf("the table of commands has %d rows", len(rows))
		}
		for _, row := range rows {
			if _, known := knownCommands[row[1]]; !known {
				t.Errorf("%s: the table names %q, which is no command of the engine", name, row[1])
			}
		}
	}
	if len(found) < 15 {
		t.Errorf("the documents have lines for %d commands, so the search for them is broken", len(found))
	}
}

func TestTheSearchFindsWrongCommandLines(t *testing.T) {
	for _, line := range []string{
		"endstate exampel", "`endstate exampel`", "run 'endstate exampel' first", "$ endstate doctor --exampel", "PS> endstate doctor --exampel",
		"endstate bootstrap -RepoRoot <path>", "endstate capture -Out a.jsonc", "endstate.exe doctor --exampel", "./endstate exampel", `.\bin\endstate.ps1 capture`,
		"go run ./cmd/endstate exampel", "echo word | endstate exampel", "endstate doctor && endstate exampel", "EXAMPLE=1 endstate exampel",
		"endstate backup exampel", "endstate capture \\\n  --exampel", "endstate apply --only a --exampel=1",
	} {
		if len(documentProblems(line, map[string]bool{})) == 0 {
			t.Errorf("no problem in %q", line)
		}
	}
	for _, line := range []string{
		"endstate --version", "`endstate <version>`", "endstate doctor --json | other -Last 1", "endstate doctor --json 2>&1", "endstate doctor # --exampel",
		"cd go-engine && go build -o endstate.exe ./cmd/endstate", "endstate schedule enable [--interval daily|weekly]",
		"endstate rollback [--to <generation> | --run-id <id>]", "Install the endstate command to a folder",
	} {
		if problems := documentProblems(line, map[string]bool{}); len(problems) != 0 {
			t.Errorf("%q: %q", line, problems)
		}
	}
}
