// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package lockedsave writes and reads a save that is locked with a password: a binary file of the
// public format age-encryption.org/v1 with one scrypt recipient. Its content is the unchanged save.
package lockedsave

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/text/unicode/norm"
)

const (
	// Ending is the only ending of a name that Lock writes.
	Ending = ".endstate"
	// MinPasswordLength counts characters, not bytes.
	MinPasswordLength = 12

	firstLine = "age-encryption.org/v1\n"
	writeCost = 18 // 2^18, which takes 256 MiB of memory
	maxCost   = 20 // 2^20, which takes 1 GiB
)

var (
	ErrLocked           = errors.New("the save is locked with a password")
	ErrNotLocked        = errors.New("the file is not a locked save")
	ErrPasswordWrong    = errors.New("the password does not open the save, or the file is damaged")
	ErrPasswordTooShort = errors.New("the password has fewer than 12 characters")
	ErrPasswordText     = errors.New("the password is not valid text")
	ErrOutputExists     = errors.New("a file with this name exists already")
	ErrOutputName       = errors.New("the name of a locked save ends in " + Ending)
	ErrCostTooHigh      = errors.New("the file asks for more work on the password than is allowed")
	// ErrDamaged also stands for a file of the format that no password opens.
	ErrDamaged = errors.New("the locked save is damaged or incomplete")
)

// IsLocked looks at the first line of a file, and not at its name.
func IsLocked(file io.ReaderAt) (bool, error) {
	start := make([]byte, len(firstLine))
	n, err := file.ReadAt(start, 0)
	if n == len(start) {
		return string(start) == firstLine, nil
	}
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	return false, err
}

// Open gives the content of a locked save and its size. It has read the whole file by then, so
// every part and the end are known to be as they were written.
func Open(file io.ReaderAt, size int64, password string) (io.ReaderAt, int64, error) {
	if locked, err := IsLocked(file); err != nil {
		return nil, 0, err
	} else if !locked {
		return nil, 0, ErrNotLocked
	}
	password, err := onePassword(password)
	if err != nil {
		return nil, 0, err
	}
	source := &source{file: file}
	content, contentSize, err := age.DecryptReaderAt(source, size, passwordIdentity(password))
	if err == nil {
		_, err = io.Copy(io.Discard, io.NewSectionReader(content, 0, contentSize))
	}
	if err != nil {
		return nil, 0, source.explain(err)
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

// passwordIdentity opens the key of a file, and refuses a cost that is too high before the work.
type passwordIdentity string

func (password passwordIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	if len(stanzas) != 1 || stanzas[0].Type != "scrypt" || len(stanzas[0].Args) != 2 {
		return nil, ErrDamaged // also a file for a key and not for a password
	}
	cost, err := strconv.Atoi(stanzas[0].Args[1])
	if errors.Is(err, strconv.ErrRange) || err == nil && cost > maxCost {
		return nil, ErrCostTooHigh
	}
	if password == "" {
		return nil, ErrPasswordWrong // the format knows no empty password
	}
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
	case errors.Is(err, ErrPasswordWrong), errors.Is(err, ErrCostTooHigh), errors.Is(err, ErrDamaged):
		return err
	}
	return fmt.Errorf("%w: %v", ErrDamaged, err)
}
