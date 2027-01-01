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
	"path/filepath"
	"runtime/debug"
	"strings"

	"filippo.io/age"
)

// CanLock says before the question for a password why Lock would refuse the files.
func CanLock(from, out string) error {
	if !strings.HasSuffix(out, Ending) {
		return ErrOutputName
	}
	return canStart(from, out, false)
}

// CanUnlock is CanLock for Unlock.
func CanUnlock(from, out string) error {
	if !ordinaryName(out) {
		return ErrPlainName
	}
	return canStart(from, out, true)
}

// ordinaryName reports whether the other commands take a file with this name for a save.
func ordinaryName(path string) bool {
	ending := filepath.Ext(path)
	return strings.EqualFold(ending, Ending) || strings.EqualFold(ending, ".zip")
}

func canStart(from, out string, wantLocked bool) error {
	source, _, err := openFile(from)
	if err != nil {
		return err
	}
	defer source.Close()
	if wantLocked {
		if err := mustBeLocked(source); err != nil {
			return err
		}
	} else if locked, err := IsLocked(source); err != nil {
		return err
	} else if locked {
		return ErrLocked
	}
	if err := canMakeFile(filepath.Dir(out)); err != nil {
		return err
	}
	if wantLocked {
		place, err := holdPlace(filepath.Dir(out))
		if err != nil {
			return err
		}
		_ = place.Close()
	}
	return exists(out)
}

// Lock writes a locked copy of the file at from to the new file out, and opens it again before it
// gives it its name. check looks whether the content is a save; its error is returned as it is.
func Lock(from, out, password string, check func(content io.ReaderAt, size int64) error) error {
	return lock(from, out, password, writeCost, check)
}

func lock(from, out, password string, cost int, check func(io.ReaderAt, int64) error) (err error) {
	password, err = newPassword(password)
	if err != nil {
		return err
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
	target, err := newOutput(out, "lock", false, nil)
	if err != nil {
		return err
	}
	defer func() { err = target.end(err) }()

	// Both works on the password come before the file. So a lack of memory in them leaves no file.
	start := &heldBack{}
	writer, key, err := startLocked(start, password, cost)
	if err != nil {
		return err
	}
	if err := start.release(target); err != nil {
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
	content, err := openAgain(target.file, key, size, written.Sum(nil))
	if err != nil {
		return fmt.Errorf("the locked save does not open: %w", err)
	}
	if err := check(content, size); err != nil {
		return err
	}
	return target.publish()
}

// startLocked writes the header, and opens it with the password as a later reader does. key is what
// the password gave, so that the finished file can be opened without a third work on it.
func startLocked(start *heldBack, password string, cost int) (writer io.WriteCloser, key age.Identity, err error) {
	recipient, err := age.NewScryptRecipient(password)
	if err != nil {
		return nil, nil, err
	}
	recipient.SetWorkFactor(cost)
	if writer, err = age.Encrypt(start, recipient); err != nil {
		return nil, nil, err
	}
	header, err := age.ExtractHeader(bytes.NewReader(start.held.Bytes()))
	if err != nil {
		return nil, nil, err
	}
	debug.FreeOSMemory() // the memory of the first work, before the second takes as much
	fileKey, err := age.DecryptHeader(header, passwordIdentity(password))
	if err != nil {
		return nil, nil, fmt.Errorf("the password does not open the new header: %w", err)
	}
	return writer, age.NewInjectedFileKeyIdentity(fileKey), nil
}

// heldBack keeps what is written until release names the place for it.
type heldBack struct {
	held bytes.Buffer
	to   io.Writer
}

func (h *heldBack) Write(p []byte) (int, error) {
	if h.to != nil {
		return h.to.Write(p)
	}
	return h.held.Write(p)
}

func (h *heldBack) release(to io.Writer) error {
	h.to = to
	_, err := h.held.WriteTo(to)
	return err
}

// openAgain gives the content of the new file when it is what was locked.
func openAgain(file *os.File, key age.Identity, size int64, sum []byte) (io.ReaderAt, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	read := sha256.New()
	content, contentSize, err := openWith(file, info.Size(), key, read)
	if err != nil {
		return nil, err
	}
	if contentSize != size || !bytes.Equal(read.Sum(nil), sum) {
		return nil, fmt.Errorf("%w: it has another content", ErrDamaged)
	}
	return content, nil
}

// LeftError says that the content of a save can still be readable at Paths after a failed Unlock. A
// file counts as left when its removal failed for any reason: a disk that went away answers "not
// found" too.
type LeftError struct {
	Paths   []string
	Cause   error // what ended the run
	removal error
}

func (e *LeftError) Error() string {
	return fmt.Sprintf("%v. A readable copy of the save, or a part of one, can still be at %s, because it could not be removed", e.Cause, strings.Join(e.Paths, " and "))
}

func (e *LeftError) Unwrap() []error { return []error{e.Cause, e.removal} }

// Unlock writes the content of the locked save at from to the new file out, which only this person
// can read. check looks whether the content is a save; its error is returned as it is. Nothing is
// written before the whole file and check have passed. An error after that is a *LeftError when the
// unfinished file could not be removed. tell hears before the first byte where a readable copy can stay
// after an end that no program notices. It hears nothing when none can stay. Its error ends the run.
func Unlock(from, out, password string, check func(content io.ReaderAt, size int64) error, tell func(path string) error) (err error) {
	if !ordinaryName(out) {
		return ErrPlainName
	}
	source, size, err := openFile(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := newOutput(out, "unlock", true, tell)
	if err != nil {
		return err
	}
	defer func() { err = target.end(err) }()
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
