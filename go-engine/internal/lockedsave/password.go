// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

// Warning is what a person has to know before the password of a new file.
const Warning = "Nobody can open this file without the password. Endstate cannot reset it or look it up. Write it down."

// maxPasswordBytes keeps a wrong file on standard input from being read as a password.
const maxPasswordBytes = 4096

// Asker reads a password: hidden when a person is at the terminal, else one line of standard input.
type Asker struct {
	in     io.Reader
	say    io.Writer
	hidden func() (string, error) // nil without a terminal
	refuse error                  // why no password can come in here
	note   string                 // said before a password is read without a question
}

// AskAt reads from standard input, the only way that a password comes in. Questions go to say.
func AskAt(stdin *os.File, say io.Writer) Asker {
	asker := Asker{in: stdin, say: say}
	if terminal := int(stdin.Fd()); term.IsTerminal(terminal) {
		asker.hidden = func() (string, error) { return readHidden(terminal) }
	}
	switch {
	case asker.hidden != nil:
	case shownWhileTyped.MatchString(pipeName(stdin)):
		asker.refuse = ErrPasswordShown
	default:
		asker.note = "Endstate reads the password from standard input, as one line."
	}
	return asker
}

// shownWhileTyped is the name of the pipe that Git Bash, MSYS2 and Cygwin put in the place of a terminal.
// Endstate cannot hide there what a person types.
var shownWhileTyped = regexp.MustCompile(`^(?:\\Device\\NamedPipe)?\\(?:msys|cygwin)-[0-9a-f]+-pty[0-9]+-`)

// ErrPasswordShown says that the terminal would show the password.
var ErrPasswordShown = errors.New("this terminal would show the password while you type it")

// line reads the password without a question.
func (a Asker) line() (string, error) {
	if a.refuse != nil {
		return "", a.refuse
	}
	if a.note != "" {
		fmt.Fprintln(a.say, a.note)
	}
	return readLine(a.in)
}

// Existing reads the password of a locked save.
func (a Asker) Existing() (string, error) {
	if a.hidden == nil {
		return a.line()
	}
	return a.ask("Password (it stays invisible): ")
}

// New reads the password for a new file. A person reads Warning first and types it twice.
func (a Asker) New() (string, error) {
	if a.hidden == nil {
		return a.line()
	}
	fmt.Fprintln(a.say, Warning)
	fmt.Fprintln(a.say, "Take four words that have nothing to do with each other. Spaces count.")
	for {
		first, err := a.ask("New password (it stays invisible): ")
		if err != nil {
			return "", err
		}
		if _, err := newPassword(first); err != nil {
			fmt.Fprintf(a.say, "Try again: %v.\n", err)
			continue
		}
		second, err := a.ask("The same password again: ")
		if err != nil {
			return "", err
		}
		if first == second {
			return first, nil
		}
		fmt.Fprintln(a.say, "Try again: the two passwords are not the same.")
	}
}

func (a Asker) ask(question string) (string, error) {
	fmt.Fprint(a.say, question)
	password, err := a.hidden()
	fmt.Fprintln(a.say)
	if err == nil && !utf8.ValidString(password) {
		// Backspace can take only a part of such a letter away.
		fmt.Fprintln(a.say, "Try again: do not use Backspace after a letter with an accent or of another alphabet. Type the whole password again.")
		return a.ask(question)
	}
	return password, err
}

// readLine reads one line without its ending. What follows the line is not looked at, because the
// other side may keep standard input open.
func readLine(in io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(in, maxPasswordBytes+1)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if len(line) > maxPasswordBytes {
		return "", ErrPasswordText
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

// readHidden reads a line from the terminal. A person who stops the program there gets back a
// terminal that shows what they type.
func readHidden(terminal int) (string, error) {
	before, err := term.GetState(terminal)
	if err != nil {
		return "", err
	}
	defer watchStop(func(by os.Signal) {
		_ = term.Restore(terminal, before)
		endBy(by) // nothing was written yet
	})()
	password, err := term.ReadPassword(terminal)
	return string(password), err
}
