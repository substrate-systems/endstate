// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

// secretLines returns how to read the next secret line of r, and what to do after the last one. A person
// at a terminal reads the question and does not see what they type. Any other input is read line by line,
// without a question. An end of the input counts as an empty line.
func secretLines(r io.Reader) (next func(question string) (string, error), done func(), err error) {
	if stdin, ok := r.(*os.File); ok {
		ask, shown, err := lockedsave.AskAt(stdin, os.Stderr).Hidden()
		if err != nil {
			return nil, nil, err
		}
		if ask != nil {
			return func(question string) (string, error) {
				line, err := ask(question)
				if errors.Is(err, lockedsave.ErrNoPassword) {
					err = nil
				}
				return line, err
			}, shown, nil
		}
	}
	lines := bufio.NewReader(r)
	return func(string) (string, error) {
		line, err := lines.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		return strings.TrimRight(strings.TrimRight(line, "\n"), "\r"), nil
	}, func() {}, nil
}

// readTwoSecrets reads two lines, for the commands that need a passphrase and a recovery phrase.
func readTwoSecrets(r io.Reader, first, second string) (string, string, error) {
	next, done, err := secretLines(r)
	if err != nil {
		return "", "", err
	}
	defer done()
	one, err := next(first)
	if err != nil {
		return "", "", err
	}
	two, err := next(second)
	if err != nil {
		return "", "", err
	}
	return one, two, nil
}
