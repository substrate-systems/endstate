// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package lockedsave writes and reads a save that is locked with a password: a binary file of the
// public format age-encryption.org/v1 with one scrypt recipient. Its content is the unchanged save.
package lockedsave

import (
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"filippo.io/age"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/text/unicode/norm"
)

const (
	// Ending is the only ending of a name that Lock writes.
	Ending = ".endstate"
	// MinPasswordLength counts characters, not bytes.
	MinPasswordLength = 12

	firstLine = "age-encryption.org/v1\n"
	maxCost   = 20 // 2^20, which takes 1 GiB
)

// writeCost is 2^18, which takes 256 MiB of memory. Only a test changes it.
var writeCost = 18

var (
	ErrLocked           = errors.New("the save is locked with a password")
	ErrNotLocked        = errors.New("the file is not a locked save")
	ErrPasswordWrong    = errors.New("the password does not open the save, or the file is damaged")
	ErrPasswordTooShort = errors.New("the password has fewer than 12 characters")
	ErrNoPassword       = errors.New("no password came in")
	ErrPasswordText     = errors.New("the password holds characters that are not text")
	ErrOutputExists     = errors.New("a file with this name exists already")
	ErrOutputName       = errors.New("the name of a locked save ends in " + Ending)
	ErrPlainName        = errors.New("the name of an ordinary save ends in " + Ending + " or .zip")
	ErrStopped          = errors.New("the run was stopped before the new file was complete")
	ErrNotTold          = errors.New("nobody can be told where a readable copy can stay")
	ErrNotPrivate       = errors.New("other accounts could get at a new file in this folder")
	ErrCostTooHigh      = errors.New("the file asks for more work on the password than is allowed")
	ErrDamaged          = errors.New("the locked save is damaged or incomplete")
	// ErrForKey is a whole header of the format, for a person's key.
	ErrForKey = errors.New("the file is locked for a key and not with a password")
)

// IsLocked looks at the first line of a file, and not at its name.
func IsLocked(file io.ReaderAt) (bool, error) {
	err := mustBeLocked(file)
	if errors.Is(err, ErrNotLocked) || errors.Is(err, ErrDamaged) {
		return false, nil
	}
	return err == nil, err
}

// mustBeLocked is IsLocked for a file that a person calls locked. One that ends inside the first line, or
// is empty, is then a damaged one: to use it as an ordinary save would be the wrong advice.
func mustBeLocked(file io.ReaderAt) error {
	start := make([]byte, len(firstLine))
	n, err := file.ReadAt(start, 0)
	switch {
	case n < len(start) && !errors.Is(err, io.EOF):
		return err
	case string(start[:n]) != firstLine[:n]:
		return ErrNotLocked
	case n < len(start):
		return fmt.Errorf("%w: it ends in its first line", ErrDamaged)
	}
	return nil
}

// Open gives the content of a locked save and its size. It has read the whole file by then, so
// every part and the end are known to be as they were written.
func Open(file io.ReaderAt, size int64, password string) (io.ReaderAt, int64, error) {
	composed, err := onePassword(password)
	if err != nil {
		return nil, 0, err
	}
	content, contentSize, err := openWith(file, size, passwordIdentity(composed), io.Discard)
	if errors.Is(err, ErrPasswordWrong) && composed != password {
		// Another program can have taken the letters as they were typed.
		debug.FreeOSMemory() // the memory of the first work, before the second takes as much
		return openWith(file, size, passwordIdentity(password), io.Discard)
	}
	return content, contentSize, err
}

// openWith is Open for any key. The whole content also goes to also.
func openWith(file io.ReaderAt, size int64, key age.Identity, also io.Writer) (io.ReaderAt, int64, error) {
	if err := mustBeLocked(file); err != nil {
		return nil, 0, err
	}
	source := &source{file: file}
	parts, contentSize, err := age.DecryptReaderAt(source, size, key)
	if err != nil {
		return nil, 0, source.explain(err)
	}
	content := &verified{parts: parts, source: source}
	if _, err := io.Copy(also, io.NewSectionReader(content, 0, contentSize)); err != nil {
		return nil, 0, err
	}
	return content, contentSize, nil
}

// onePassword brings the letters to one form: systems write the same accented letter in two ways.
func onePassword(password string) (string, error) {
	if !utf8.ValidString(password) {
		return "", ErrPasswordText
	}
	return norm.NFC.String(password), nil
}

// newPassword is onePassword for a new file. It refuses what no person types: a line ending or a mark
// that came along from a file or a program would make a file that the typed password does not open.
func newPassword(password string) (string, error) {
	password, err := onePassword(password)
	if err != nil {
		return "", err
	}
	if strings.ContainsFunc(password, func(r rune) bool { return unicode.IsControl(r) || r == '\ufeff' }) {
		return "", ErrPasswordText
	}
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return "", ErrPasswordTooShort
	}
	return password, nil
}

// keyTypes are the ways in which the released age programs lock a file for a key. Any other type can be a
// changed byte.
var keyTypes = []string{"X25519", "mlkem768x25519", "p256tag", "mlkem768p256tag", "piv-p256", "ssh-ed25519", "ssh-rsa"}

// passwordIdentity opens the key of a file, and refuses a cost that is too high before the work.
type passwordIdentity string

// String keeps the password out of every text that prints the identity.
func (passwordIdentity) String() string { return "a password" }

func (password passwordIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	if len(stanzas) > 0 && !slices.ContainsFunc(stanzas, func(s *age.Stanza) bool { return !slices.Contains(keyTypes, s.Type) }) {
		return nil, ErrForKey
	}
	if len(stanzas) != 1 || stanzas[0].Type != "scrypt" || len(stanzas[0].Args) != 2 {
		return nil, ErrDamaged
	}
	cost, err := strconv.Atoi(stanzas[0].Args[1])
	if errors.Is(err, strconv.ErrRange) || err == nil && cost > maxCost {
		return nil, ErrCostTooHigh
	}
	if password == "" {
		return nil, ErrPasswordWrong // the format knows no empty password
	}
	checkpoint.Reached("work", "")
	identity, err := age.NewScryptIdentity(string(password))
	if err != nil {
		return nil, err
	}
	identity.SetMaxWorkFactor(maxCost)
	key, err := identity.Unwrap(stanzas)
	if errors.Is(err, age.ErrIncorrectIdentity) {
		return nil, ErrPasswordWrong
	}
	return key, err
}

// source remembers an error of the disk, which says nothing about the content of the file.
type source struct {
	file   io.ReaderAt
	failed error
}

func (s *source) ReadAt(p []byte, offset int64) (int, error) {
	n, err := s.file.ReadAt(p, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		s.failed = err
	}
	return n, err
}

func (s *source) explain(err error) error {
	switch {
	case s.failed != nil:
		return s.failed
	case errors.Is(err, ErrPasswordWrong), errors.Is(err, ErrCostTooHigh), errors.Is(err, ErrDamaged), errors.Is(err, ErrForKey):
		return err
	}
	return fmt.Errorf("%w: %.200s", ErrDamaged, err) // the text can repeat a part of the file, of any length
}

// verified gives the same errors when the file changes, or its disk goes away, after Open.
type verified struct {
	parts  io.ReaderAt
	source *source
}

func (v *verified) ReadAt(p []byte, offset int64) (int, error) {
	n, err := v.parts.ReadAt(p, offset)
	if err != nil && err != io.EOF { // which stands alone only at the true end
		err = v.source.explain(err)
	}
	return n, err
}
