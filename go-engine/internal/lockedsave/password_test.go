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
)

func TestThePasswordIsOneLineOfStandardInput(t *testing.T) {
	for in, want := range map[string]string{
		"four words of mine\n":           "four words of mine",
		"four words of mine\r\n":         "four words of mine",
		"four words of mine":             "four words of mine",
		" spaces count \n":               " spaces count ",
		"first line\nsecond line\n":      "first line",
		"only one return goes\r\r\n":     "only one return goes\r",
		"":                               "",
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

func TestAPersonIsWarnedAndTypesANewPasswordTwice(t *testing.T) {
	var said bytes.Buffer
	typed := []string{"short", "four words of mine", "four words of mind", "four words of mine", "four words of mine"}
	asker := Asker{say: &said, hidden: func() (string, error) {
		if len(typed) == 0 {
			return "", io.EOF
		}
		next := typed[0]
		typed = typed[1:]
		return next, nil
	}}
	password, err := asker.New()
	if err != nil || password != "four words of mine" || len(typed) != 0 {
		t.Fatalf("%q, %v, not asked for: %q", password, err, typed)
	}
	text := said.String()
	if !strings.HasPrefix(text, Warning) || !strings.Contains(text, "not the same") || !strings.Contains(text, ErrPasswordTooShort.Error()) {
		t.Errorf("the person reads %q", text)
	}
	if strings.Contains(text, "four words of mi") {
		t.Errorf("the screen shows the password: %q", text)
	}
	if _, err := asker.New(); !errors.Is(err, io.EOF) {
		t.Errorf("a closed terminal: %v", err)
	}
}

func TestTheFilesAreLookedAtBeforeThePassword(t *testing.T) {
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	for name, content := range map[string]string{"plain": "PK", "locked": firstLine + "rest", "taken": ""} {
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
		{ErrOutputExists, CanUnlock(path("locked"), path("taken"))},
		{nil, CanUnlock(path("locked"), path("new"))},
		{ErrNotLocked, CanUnlock(path("plain"), path("new"))},
		{os.ErrNotExist, CanUnlock(path("missing"), path("new"))},
	} {
		if !errors.Is(c.got, c.what) {
			t.Errorf("%v, want %v", c.got, c.what)
		}
	}
}
