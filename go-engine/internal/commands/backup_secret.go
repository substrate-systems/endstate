// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

// secret is one line that an account command reads from standard input.
type secret struct {
	question string
	isNew    bool // nobody can look it up later, so a person types it twice
}

// askNewPassphrase is the secret that signup, claim and recover set.
var askNewPassphrase = secret{"New passphrase for your Endstate account (it stays invisible): ", true}

// readSecrets reads one line of r for each secret. A person at a terminal reads the questions and does not
// see what they type. Any other input is read line by line, without a question. An end of the input counts
// as an empty line, and the command says what is missing.
func readSecrets(r io.Reader, secrets ...secret) ([]string, error) {
	answers := make([]string, len(secrets))
	if stdin, ok := r.(*os.File); ok {
		person, err := lockedsave.AskAt(stdin, os.Stderr).Hidden()
		if err != nil {
			return nil, err
		}
		if person != nil {
			defer person.Done()
			for i, secret := range secrets {
				if secret.isNew {
					answers[i], err = person.Twice(secret.question, "passphrase")
				} else {
					answers[i], err = person.Once(secret.question)
				}
				if errors.Is(err, lockedsave.ErrNoPassword) {
					return answers, nil
				}
				if err != nil {
					return nil, err
				}
			}
			return answers, nil
		}
	}
	lines := bufio.NewReader(r)
	for i := range secrets {
		line, err := lines.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		answers[i] = strings.TrimRight(strings.TrimRight(line, "\n"), "\r")
	}
	return answers, nil
}

func readTwoSecrets(r io.Reader, first, second secret) (string, string, error) {
	answers, err := readSecrets(r, first, second)
	if err != nil {
		return "", "", err
	}
	return answers[0], answers[1], nil
}

// notTyped goes with every advice to use standard input: a shell can keep what somebody types inside a command.
const notTyped = "from a file or a password manager"

func waysToGive(what string) string {
	return "Type the " + what + " at a terminal, or give it as one line on standard input, " + notTyped + "."
}

// secretInputError is the answer when a secret of the account did not come in. A terminal that would show it is no
// fault of Endstate, so it gets the code and the advice of lock and unlock.
func secretInputError(err error, other *envelope.Error) *envelope.Error {
	if errors.Is(err, lockedsave.ErrPasswordShown) {
		return wouldBeShown("passphrase")
	}
	return other
}
