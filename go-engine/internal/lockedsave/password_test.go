// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestThePasswordIsOneLineOfStandardInput(t *testing.T) {
	for in, want := range map[string]string{
		"four words of mine\n":           "four words of mine",
		"four words of mine\r\n":         "four words of mine",
		"four words of mine":             "four words of mine",
		" spaces count \n":               " spaces count ",
		"first line\nsecond line\n":      "first line",
		"only one return goes\r\r\n":     "only one return goes\r",
		strings.Repeat("a", 4095) + "\n": strings.Repeat("a", 4095),
	} {
		asker := Asker{in: strings.NewReader(in), say: io.Discard}
		if got, err := asker.Existing(); err != nil || got != want {
			t.Errorf("existing of %.40q: %.40q, %v", in, got, err)
		}
		asker.in = strings.NewReader(in)
		if got, err := asker.New(); err != nil || got != want {
			t.Errorf("new of %.40q: %.40q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "\n", "\r\n"} {
		for name, ask := range map[string]func(Asker) (string, error){"new": Asker.New, "existing": Asker.Existing} {
			if password, err := ask(Asker{in: strings.NewReader(in), say: io.Discard}); password != "" || !errors.Is(err, ErrNoPassword) {
				t.Errorf("%s of %q: %q, %v", name, in, password, err)
			}
		}
	}
	if _, err := readLine(strings.NewReader(strings.Repeat("a", 5000))); !errors.Is(err, ErrPasswordText) {
		t.Errorf("an endless line: %v", err)
	}
}

// The app may keep standard input open after the password.
func TestThePasswordDoesNotWaitForTheEndOfTheInput(t *testing.T) {
	in, app := io.Pipe()
	defer app.Close()
	go func() { _, _ = app.Write([]byte("four words of mine\n")) }()
	if got, err := readLine(in); err != nil || got != "four words of mine" {
		t.Errorf("%q, %v", got, err)
	}
}

// Windows gives the keys as they come, and Endstate itself does what the keys for corrections say.
func TestTheKeysOfAConsole(t *testing.T) {
	for keys, want := range map[string]string{
		"größ\r":                         "größ",
		"größ\b\b\r":                     "gr",
		"ä\b\r":                          "",
		"\b\bä\b\bab\r":                  "ab",
		"key \U0001f511\b\r":             "key ",
		"ka\u0308\u0323\bo\r":            "ko",
		"four words\x7fkeys\r":           "four keys",
		"four words  \x7f\x7f\x7fkey\r":  "key",
		"wrong\x1bright\r":               "right",
		"\x16pasted\n\r":                 "pasted",
		" spaces count \rthe next":       " spaces count ",
		strings.Repeat("ä", 2048) + "\r": strings.Repeat("ä", 2048),
	} {
		if got, err := readTyped(iotest.OneByteReader(strings.NewReader(keys))); err != nil || got != want {
			t.Errorf("%.40q: %.40q, %v", keys, got, err)
		}
	}
	if got, err := readTyped(strings.NewReader("no Enter")); got != "no Enter" || !errors.Is(err, io.EOF) {
		t.Errorf("a closed console: %q, %v", got, err)
	}
	for _, end := range []string{"", "\r"} {
		if got, err := readTyped(strings.NewReader(strings.Repeat("a", 5000) + end)); got != "" || !errors.Is(err, ErrPasswordText) {
			t.Errorf("an endless line: %.40q, %v", got, err)
		}
	}
}

// typing is a terminal at which a person types each of these lines, and then closes it.
func typing(said *bytes.Buffer, typed *[]string, shown *int) func() (reader, func(), error) {
	return func() (reader, func(), error) {
		return func(question string) (string, error) {
			said.WriteString(question)
			if len(*typed) == 0 {
				return "", ErrNoPassword
			}
			next := (*typed)[0]
			*typed = (*typed)[1:]
			return next, nil
		}, func() { *shown++ }, nil
	}
}

func TestAPersonIsWarnedAndTypesANewPasswordTwice(t *testing.T) {
	var said bytes.Buffer
	typed := []string{"short", "four words of mine", "four words of mind", "four words of mine", "four words of mine"}
	shown := 0
	asker := Asker{say: &said, hide: typing(&said, &typed, &shown)}
	password, err := asker.New()
	if err != nil || password != "four words of mine" || len(typed) != 0 || shown != 1 {
		t.Fatalf("%q, %v, not asked for: %q", password, err, typed)
	}
	text := said.String()
	if !strings.HasPrefix(text, Warning) || !strings.Contains(text, "not the same") || !strings.Contains(text, ErrPasswordTooShort.Error()) {
		t.Errorf("the person reads %q", text)
	}
	if strings.Contains(text, "four words of mi") {
		t.Errorf("the screen shows the password: %q", text)
	}
	if _, err := asker.New(); !errors.Is(err, ErrNoPassword) || shown != 2 {
		t.Errorf("a closed terminal: %v, and shown %d times", err, shown)
	}
	typed = []string{""}
	if _, err := asker.Existing(); !errors.Is(err, ErrNoPassword) {
		t.Errorf("only Enter: %v", err)
	}
}

func TestTheFilesAreLookedAtBeforeThePassword(t *testing.T) {
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	for name, content := range map[string]string{"plain": "PK", "locked": firstLine + "rest", "cut": firstLine[:5], "taken.endstate": ""} {
		if err := os.WriteFile(path(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		what error
		got  error
	}{
		{nil, CanLock(path("plain"), path("new.endstate"))},
		{ErrLocked, CanLock(path("locked"), path("new.endstate"))},
		{ErrOutputName, CanLock(path("plain"), path("new.zip"))},
		{ErrOutputExists, CanUnlock(path("locked"), path("taken.endstate"))},
		{nil, CanUnlock(path("locked"), path("new.ZIP"))},
		{ErrPlainName, CanUnlock(path("locked"), path("new"))},
		{ErrPlainName, CanUnlock(path("locked"), path("new.jsonc"))},
		{ErrNotLocked, CanUnlock(path("plain"), path("new.endstate"))},
		{ErrDamaged, CanUnlock(path("cut"), path("new.endstate"))},
		{ErrDamaged, CanUnlock(path("taken.endstate"), path("new.endstate"))}, // an empty file
		{nil, CanLock(path("cut"), path("new.endstate"))},                     // Lock says that it is no save
		{os.ErrNotExist, CanUnlock(path("missing"), path("new.endstate"))},
	} {
		if !errors.Is(c.got, c.what) {
			t.Errorf("%v, want %v", c.got, c.what)
		}
	}
	if left := names(t, folder); len(left) != 4 {
		t.Errorf("the look leaves %v", left)
	}
}

// A terminal without UTF-8 sends other bytes for a letter with an accent. The person types again and does not get a password that
// nobody can repeat.
func TestALetterThatIsNoTextIsAskedForAgain(t *testing.T) {
	for name, ask := range map[string]func(Asker) (string, error){"new": Asker.New, "existing": Asker.Existing} {
		var said bytes.Buffer
		typed := []string{"four w\xc3rds of mine", "four words of mine", "four w\xc3rds of mine", "four words of mine"}
		password, err := ask(Asker{say: &said, hide: typing(&said, &typed, new(int))})
		if err != nil || password != "four words of mine" || !strings.Contains(said.String(), "UTF-8") || strings.Contains(said.String(), "rds of") {
			t.Errorf("%s: %q, %v, %s", name, password, err, said.String())
		}
	}
}

// Git Bash and others put a pipe where the person thinks that a terminal is.
func TestThePipeOfAnotherTerminal(t *testing.T) {
	for name, want := range map[string]bool{
		`\msys-dd50a72ab4668b33-pty0-to-master`:                      true,
		`\cygwin-c5e39b7a9d22bafb-pty12-from-master`:                 true,
		`\Device\NamedPipe\msys-1888ae32e00d56aa-pty1-to-master-nat`: true,
		`\msys-dd50a72ab4668b33-dsize`:                               false,
		`\endstate-msys-dd50a72ab4668b33-pty0-to-master`:             false,
		`\Win32Pipes.00001234.00000001`:                              false,
		"":                                                           false,
	} {
		if got := shownWhileTyped.MatchString(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	var said bytes.Buffer
	asker := Asker{in: strings.NewReader("four words of mine\n"), say: &said, refuse: ErrPasswordShown}
	for name, ask := range map[string]func() (string, error){"new": asker.New, "existing": asker.Existing} {
		if password, err := ask(); password != "" || !errors.Is(err, ErrPasswordShown) || said.Len() != 0 {
			t.Errorf("%s: %q, %v, %s", name, password, err, said.String())
		}
	}
}

// A person can have written the command with the pipe, and nobody can take a lost password back.
func TestWhatIsSaidBeforeAPipeIsRead(t *testing.T) {
	const note = "Endstate reads the password from standard input, as one line. If you type it here, it can be visible.\n"
	for _, c := range []struct {
		ask  func(Asker) (string, error)
		want string
	}{
		{Asker.New, Warning + "\n" + note},
		{Asker.Existing, note},
	} {
		in, app, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.WriteString("four words of mine\n"); err != nil {
			t.Fatal(err)
		}
		var said bytes.Buffer
		if password, err := c.ask(AskAt(in, &said)); err != nil || password != "four words of mine" {
			t.Errorf("%q, %v", password, err)
		}
		if said.String() != c.want {
			t.Errorf("said %q, want %q", said.String(), c.want)
		}
		_, _ = in.Close(), app.Close()
	}
}
