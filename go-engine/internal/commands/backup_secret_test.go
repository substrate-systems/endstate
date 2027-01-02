// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

// The terminal of Git Bash shows what a person types. The command says what to do, and that nothing is broken.
func TestATerminalThatShowsThePassphraseGetsAnAdvice(t *testing.T) {
	two := func(io.Reader) (string, string, error) { return "", "", lockedsave.ErrPasswordShown }
	defer WithPassphraseReader(func(io.Reader) (string, error) { return "", lockedsave.ErrPasswordShown })()
	defer WithSignupReader(two)()
	defer WithRecoveryReader(two)()
	for _, command := range []string{"signup", "login", "claim", "recover"} {
		_, got := RunBackup(BackupFlags{Subcommand: command, Email: "user@example.com", Token: strings.Repeat("a", 43), SaveRecoveryTo: t.TempDir() + "/phrase"})
		if got == nil || got.Code != envelope.ErrSavePasswordNotHidden || !strings.Contains(got.Message, "would show the passphrase") {
			t.Errorf("%s: %+v", command, got)
			continue
		}
		for _, way := range []string{"PowerShell", "Windows Terminal", "standard input, from a file or a password manager"} {
			if !strings.Contains(got.Remediation, way) {
				t.Errorf("%s does not name %s: %s", command, way, got.Remediation)
			}
		}
	}
}

// The desktop app writes the lines to a pipe. They come in as they are, and nobody is asked.
func TestAPipedPassphraseStaysAsItIs(t *testing.T) {
	for input, want := range map[string][2]string{
		"one\ntwo\n":       {"one", "two"},
		"one\r\ntwo\r\n":   {"one", "two"},
		" one \x7f\b\ntwo": {" one \x7f\b", "two"},
		"w\xc3rd\n\x16":    {"w\xc3rd", "\x16"},
		"one":              {"one", ""},
		"":                 {"", ""},
	} {
		for name, read := range map[string]func(io.Reader) (string, string, error){
			"login": func(r io.Reader) (string, string, error) {
				one, err := readPassphraseFromStdin(r)
				return one, want[1], err
			},
			"signup":  readSignupFromStdin,
			"recover": readRecoveryFromStdin,
		} {
			in, app, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			said, messages, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.WriteString(input); err != nil {
				t.Fatal(err)
			}
			_ = app.Close()
			before := os.Stderr
			os.Stderr = messages
			one, two, err := read(in)
			os.Stderr = before
			_ = messages.Close()
			text, _ := io.ReadAll(said)
			_, _ = in.Close(), said.Close()
			if err != nil || [2]string{one, two} != want || len(text) != 0 {
				t.Errorf("%s of %q: %q, %q, %v, and says %q", name, input, one, two, err, text)
			}
		}
	}
}
