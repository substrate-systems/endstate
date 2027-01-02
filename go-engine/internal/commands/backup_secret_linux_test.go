// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/ptytest"
)

// secretReaders are the readers of the account commands. backup claim reads as signup does.
var secretReaders = map[string]func() ([]string, error){
	"login": func() ([]string, error) {
		one, err := loginPassphraseReader(os.Stdin)
		return []string{one}, err
	},
	"signup": func() ([]string, error) {
		one, two, err := signupReader(os.Stdin)
		return []string{one, two}, err
	},
	"recover": func() ([]string, error) {
		one, two, err := recoveryReader(os.Stdin)
		return []string{one, two}, err
	},
}

// TestTheReaderItself is a reader in a process of its own, for a test that needs it at a terminal.
func TestTheReaderItself(t *testing.T) {
	out := os.Getenv("ENDSTATE_TEST_SECRETS")
	if out == "" {
		return
	}
	lines, err := secretReaders[os.Getenv("ENDSTATE_TEST_READER")]()
	if err != nil {
		t.Fatal(err)
	}
	content, err := json.Marshal(lines)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestThePassphraseIsInvisible(t *testing.T) {
	const phrase, passphrase, again = "invented words of nobody", "Zwölf blue ladders", "The same passphrase again"
	for _, c := range []struct {
		reader    string
		questions []string
		typed     []string
		want      []string
	}{
		{"login", []string{"Passphrase of"}, []string{passphrase + "\n"}, []string{passphrase}},
		{"login", []string{"Passphrase of"}, []string{"\x04"}, []string{""}},
		{"signup", []string{"New passphrase", again, "Recovery phrase"}, []string{passphrase + "\n", passphrase + "\n", phrase + "\n"}, []string{passphrase, phrase}},
		{"signup", []string{"New passphrase", again, "Recovery phrase"}, []string{passphrase + "\n", passphrase + "\n", "\n"}, []string{passphrase, ""}},
		{"signup", []string{"New passphrase"}, []string{" \n"}, []string{"", ""}},
		{"signup", []string{"New passphrase", again}, []string{passphrase + "\n", "\x04"}, []string{"", ""}},
		{"recover", []string{"Recovery phrase", "New passphrase", again}, []string{phrase + "\n", passphrase + "\n", passphrase + "\n"}, []string{phrase, passphrase}},
		{"recover", []string{"Recovery phrase", "New passphrase", again, "are not the same.", again},
			[]string{phrase + "\n", passphrase + "\n", "Zwölf blue laders\n", passphrase + "\n", passphrase + "\n"}, []string{phrase, passphrase}},
	} {
		out := filepath.Join(t.TempDir(), "secrets")
		command := exec.Command(os.Args[0], "-test.run=^TestTheReaderItself$")
		command.Env = append(os.Environ(), "ENDSTATE_TEST_SECRETS="+out, "ENDSTATE_TEST_READER="+c.reader, "TMPDIR="+t.TempDir())
		window := ptytest.Start(t, command)
		for i, question := range c.questions {
			times := 1
			for _, earlier := range c.questions[:i] {
				if earlier == question {
					times++
				}
			}
			window.WaitFor(question, times)
			window.WaitUntilHidden()
			window.Type(c.typed[i])
		}
		if err := window.Wait(); err != nil {
			t.Fatalf("%s: %v: %s", c.reader, err, window.Screen())
		}
		content, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		if err := json.Unmarshal(content, &got); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: read %q, %v, want %q", c.reader, got, err, c.want)
		}
		if screen := window.Screen(); strings.Contains(screen, "ladders") || strings.Contains(screen, "nobody") || window.State() != window.Before() {
			t.Errorf("%s: the screen, and the terminal %s: %s", c.reader, window.State(), screen)
		}
	}
}

func TestCtrlCAtTheSecondSecretGivesTheTerminalBack(t *testing.T) {
	out := filepath.Join(t.TempDir(), "secrets")
	command := exec.Command(os.Args[0], "-test.run=^TestTheReaderItself$")
	command.Env = append(os.Environ(), "ENDSTATE_TEST_SECRETS="+out, "ENDSTATE_TEST_READER=recover", "TMPDIR="+t.TempDir())
	window := ptytest.Start(t, command)
	window.WaitFor("Recovery phrase", 1)
	window.WaitUntilHidden()
	window.Type("invented words\n")
	window.WaitFor("New passphrase", 1)
	window.WaitUntilHidden()
	window.Type("half a ladder\x03")
	_ = window.Wait()
	if by := command.ProcessState.Sys().(syscall.WaitStatus); !by.Signaled() || by.Signal() != syscall.SIGINT {
		t.Errorf("ended with %v", command.ProcessState)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the reader went on")
	}
	if screen := window.Screen(); strings.Contains(screen, "ladder") || window.State() != window.Before() {
		t.Errorf("the screen, and the terminal %s: %s", window.State(), screen)
	}
}
