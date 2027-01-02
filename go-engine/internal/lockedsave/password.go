// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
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
	hide   func() (read reader, shown func(), err error) // nil without a terminal
	refuse error                                         // why no password can come in here
	note   string                                        // said before a password is read without a question
}

// reader asks a question and reads a line that the terminal does not show.
type reader func(question string) (string, error)

// AskAt reads from standard input, the only way that a password comes in. Questions go to say.
func AskAt(stdin *os.File, say io.Writer) Asker {
	asker := Asker{in: stdin, say: say}
	if term.IsTerminal(int(stdin.Fd())) {
		asker.hide = func() (reader, func(), error) { return hideAt(stdin, say) }
	}
	switch {
	case asker.hide != nil:
	case shownWhileTyped.MatchString(pipeName(stdin)):
		asker.refuse = ErrPasswordShown
	default:
		asker.note = "Endstate reads the password from standard input, as one line. If you type it here, it can be visible."
	}
	return asker
}

// shownWhileTyped is the name of the pipe that Git Bash, MSYS2 and Cygwin put in the place of a terminal.
// Endstate cannot hide there what a person types.
var shownWhileTyped = regexp.MustCompile(`^(?:\\Device\\NamedPipe)?\\(?:msys|cygwin)-[0-9a-f]+-pty[0-9]+-`)

// ErrPasswordShown says that the terminal would show the password.
var ErrPasswordShown = errors.New("this terminal would show the password while you type it: write winpty before the command, or use PowerShell or Windows Terminal")

// line reads the password without a question.
func (a Asker) line() (string, error) {
	if a.refuse != nil {
		return "", a.refuse
	}
	if a.note != "" {
		fmt.Fprintln(a.say, a.note)
	}
	password, err := readLine(a.in)
	if err == nil && password == "" {
		err = ErrNoPassword
	}
	return password, err
}

// Existing reads the password of a locked save.
func (a Asker) Existing() (string, error) {
	checkpoint.Reached("asking", "")
	if a.hide == nil {
		return a.line()
	}
	read, shown, err := a.hide()
	if err != nil {
		return "", err
	}
	defer shown()
	password, err := a.ask(read, "Password (it stays invisible): ")
	if err == nil && password == "" {
		err = ErrNoPassword
	}
	return password, err
}

// New reads the password for a new file. Warning comes first, also for a pipe: a person can have written
// the command. At a terminal the person types the password twice.
func (a Asker) New() (string, error) {
	checkpoint.Reached("asking", "")
	if a.hide == nil {
		if a.refuse == nil {
			fmt.Fprintln(a.say, Warning)
		}
		return a.line()
	}
	read, shown, err := a.hide()
	if err != nil {
		return "", err
	}
	defer shown()
	fmt.Fprintln(a.say, Warning)
	fmt.Fprintln(a.say, "Take four words that have nothing to do with each other. Spaces count.")
	return a.twice(read, "New password (it stays invisible): ", "password", func(password string) error {
		_, err := newPassword(password)
		return err
	})
}

// twice asks until check takes the first entry and the second one is the same.
func (a Asker) twice(read reader, question, name string, check func(string) error) (string, error) {
	for {
		first, err := a.ask(read, question)
		if err != nil {
			return "", err
		}
		if err := check(first); errors.Is(err, ErrNoPassword) {
			return "", err
		} else if err != nil {
			fmt.Fprintf(a.say, "Try again: %v.\n", err)
			continue
		}
		second, err := a.ask(read, "The same "+name+" again: ")
		if err != nil {
			return "", err
		}
		if first == second {
			return first, nil
		}
		fmt.Fprintf(a.say, "Try again: the two %ss are not the same.\n", name)
	}
}

// Hidden asks a person for other secrets than the password of a save.
type Hidden struct {
	asker Asker
	read  reader
	Done  func() // after the last question
}

// Hidden returns nil without a terminal, and has read nothing then. It fails at a terminal that would
// show the secret.
func (a Asker) Hidden() (*Hidden, error) {
	if a.refuse != nil {
		return nil, a.refuse
	}
	if a.hide == nil {
		return nil, nil
	}
	read, shown, err := a.hide()
	if err != nil {
		return nil, err
	}
	return &Hidden{a, read, shown}, nil
}

// Once asks for a secret that exists already. It can be empty.
func (h *Hidden) Once(question string) (string, error) { return h.asker.ask(h.read, question) }

// Twice asks for a new secret in the way of Asker.New. An empty one ends with ErrNoPassword.
func (h *Hidden) Twice(question, name string) (string, error) {
	return h.asker.twice(h.read, question, name, func(secret string) error {
		if strings.TrimSpace(secret) == "" {
			return ErrNoPassword
		}
		return nil
	})
}

func (a Asker) ask(read reader, question string) (string, error) {
	password, err := read(question)
	fmt.Fprintln(a.say)
	if err == nil && !utf8.ValidString(password) {
		// Such a letter would be a password that no other computer can repeat.
		fmt.Fprintln(a.say, "Try again: this terminal sends a letter in a way that Endstate cannot read. Use a terminal with UTF-8, or type only letters without an accent.")
		return a.ask(read, question)
	}
	return password, err
}

// readTyped is the question on Windows, and stands here so that every system can test it. It takes each key at once: the
// system itself would take half a letter away for one Backspace. It returns what was typed before an error too.
func readTyped(keys io.Reader) (string, error) {
	var line []byte
	var key [1]byte
	for {
		_, err := io.ReadFull(keys, key[:])
		if err != nil || key[0] == '\r' {
			if len(line) > maxPasswordBytes {
				return "", ErrPasswordText
			}
			return string(line), err
		}
		switch key[0] {
		case '\b':
			line = withoutLastLetter(line)
		case 0x7f: // Ctrl-Backspace
			line = withoutLastWord(line)
		case 0x1b: // Esc
			line = nil
		case '\n', 0x16: // the second half of a pasted line ending, and Ctrl-V, which many press to paste
		default:
			if len(line) <= maxPasswordBytes { // what is too long is still read, so that no shell gets it
				line = append(line, key[0])
			}
		}
	}
}

// withoutLastLetter takes the last letter away, with the accents that are characters of their own.
func withoutLastLetter(line []byte) []byte {
	for len(line) > 0 {
		last, size := utf8.DecodeLastRune(line)
		line = line[:len(line)-size]
		if !unicode.Is(unicode.M, last) {
			break
		}
	}
	return line
}

func withoutLastWord(line []byte) []byte {
	return line[:bytes.LastIndexByte(bytes.TrimRight(line, " "), ' ')+1]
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
