// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"unicode/utf8"

	"filippo.io/age"
)

// Lock writes a locked copy of the file at from to the new file out, and opens it again with the
// password before it gives it its name. It does not look whether from is a save.
func Lock(from, out, password string) error { return lock(from, out, password, writeCost) }

func lock(from, out, password string, cost int) error {
	password, err := onePassword(password)
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	if !strings.HasSuffix(out, Ending) {
		return ErrOutputName
	}
	source, _, err := openFile(from)
	if err != nil {
		return err
	}
	defer source.Close()
	if locked, err := IsLocked(source); err != nil {
		return err
	} else if locked {
		return ErrLocked
	}
	target, err := newOutput(out, "lock", false)
	if err != nil {
		return err
	}
	defer target.discard()

	recipient, err := age.NewScryptRecipient(password)
	if err != nil {
		return err
	}
	recipient.SetWorkFactor(cost)
	// The file starts only with the first byte of the header, after the work on the password. So a
	// lack of memory in that work leaves no file.
	writer, err := age.Encrypt(target, recipient)
	if err != nil {
		return err
	}
	written := sha256.New()
	size, err := io.Copy(io.MultiWriter(writer, written), source)
	if err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	debug.FreeOSMemory() // the memory of the first work on the password, before the second takes as much
	info, err := target.file.Stat()
	if err != nil {
		return err
	}
	content, contentSize, err := Open(target.file, info.Size(), password)
	if err != nil {
		return fmt.Errorf("the locked save does not open: %w", err)
	}
	read := sha256.New()
	if _, err := io.Copy(read, io.NewSectionReader(content, 0, contentSize)); err != nil {
		return err
	}
	if contentSize != size || !bytes.Equal(read.Sum(nil), written.Sum(nil)) {
		return fmt.Errorf("the locked save has another content: %w", ErrDamaged)
	}
	return target.publish()
}

// Unlock writes the content of the locked save at from to the new file out, which only this person
// can read. check looks whether the content is a save; its error is returned as it is. Nothing is
// written before the whole file and check have passed.
func Unlock(from, out, password string, check func(content io.ReaderAt, size int64) error) error {
	source, size, err := openFile(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := newOutput(out, "unlock", true)
	if err != nil {
		return err
	}
	defer target.discard()
	content, contentSize, err := Open(source, size, password)
	if err != nil {
		return err
	}
	if err := check(content, contentSize); err != nil {
		return err
	}
	// Each part is checked once more here, should the file change in the meantime.
	if err := target.open(); err != nil {
		return err
	}
	if _, err := io.Copy(target, io.NewSectionReader(content, 0, contentSize)); err != nil {
		return err
	}
	return target.publish()
}

func openFile(path string) (*os.File, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, &os.PathError{Op: "open", Path: path, Err: errors.New("not a file")}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	if info, err = file.Stat(); err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	return file, info.Size(), nil
}

func exists(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return ErrOutputExists
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}
