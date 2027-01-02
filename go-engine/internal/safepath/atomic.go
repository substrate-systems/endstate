// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

var ErrByteLimit = errors.New("regular file exceeds byte limit")

var openAtomicCopySource = openAny

// TemporaryPrefix starts the name of each temporary file of this package.
const TemporaryPrefix = ".endstate-write-"

// OwnedTemporaryPrefix starts the name of each temporary file that owner writes, so that a
// later command can find the file of a write that was stopped.
func OwnedTemporaryPrefix(owner string) string { return TemporaryPrefix + owner + "-" }

// Mine is a pattern for os.CreateTemp and os.MkdirTemp that has this process in the name, so that a later
// run can see that nobody needs the file any more.
func Mine(prefix string) string { return prefix + strconv.Itoa(os.Getpid()) + "-*" }

// MakerOf gives the process that made a file with a name of Mine or AtomicWriteFileFor, or 0.
func MakerOf(name string, prefixes ...string) int {
	for _, prefix := range prefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			if id, _, ok := strings.Cut(rest, "-"); ok {
				if maker, err := strconv.Atoi(id); err == nil && strconv.Itoa(maker) == id {
					return maker
				}
			}
		}
	}
	return 0
}

// Insist repeats a change of a file for a moment: Windows refuses it while another run reads the file.
func Insist(change func() error) error {
	err := change()
	for tries := 0; err != nil && tries < 50; tries++ {
		time.Sleep(20 * time.Millisecond)
		err = change()
	}
	return err
}

func AtomicWriteFile(destination string, data []byte, mode os.FileMode) error {
	return atomicWriteFile(TemporaryPrefix, destination, data, mode)
}

// AtomicWriteFileFor is AtomicWriteFile with the ID of owner in the name of the temporary file.
func AtomicWriteFileFor(owner, destination string, data []byte, mode os.FileMode) error {
	return atomicWriteFile(OwnedTemporaryPrefix(owner), destination, data, mode)
}

func atomicWriteFile(prefix, destination string, data []byte, mode os.FileMode) error {
	return atomicWrite(prefix, destination, mode, func(file *os.File) error {
		_, err := file.Write(data)
		return err
	})
}

// AtomicWriteFrom is AtomicWriteFile for the content that source gives, for a copy that can be made again. It
// does not wait until the disk has the content. On a disk that refuses mode, the file is for its owner alone.
func AtomicWriteFrom(destination string, source io.Reader, mode os.FileMode) error {
	return writeThenRename(TemporaryPrefix, destination, func(file *os.File) error {
		_ = file.Chmod(mode.Perm()) // the temporary file has 0600
		_, err := io.Copy(file, source)
		return err
	})
}

func AtomicCopyFile(source, destination string, mode os.FileMode) error {
	return atomicCopyFile(TemporaryPrefix, source, destination, mode)
}

// AtomicCopyFileFor is AtomicCopyFile with the ID of owner in the name of the temporary file.
func AtomicCopyFileFor(owner, source, destination string, mode os.FileMode) error {
	return atomicCopyFile(OwnedTemporaryPrefix(owner), source, destination, mode)
}

func atomicCopyFile(prefix, source, destination string, mode os.FileMode) error {
	input, openedInfo, err := openVerifiedRegularFile(source)
	if err != nil {
		return err
	}
	defer input.Close()
	return atomicWrite(prefix, destination, mode, func(file *os.File) error {
		if _, err := io.Copy(file, input); err != nil {
			return err
		}
		return verifyAtomicCopySource(source, openedInfo)
	})
}

// ReadAtMost is os.ReadFile, but it stops with ErrByteLimit before it has read more than maxBytes+1.
func ReadAtMost(path string, maxBytes int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readAtMost(file, path, maxBytes)
}

func readAtMost(file *os.File, path string, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err == nil && int64(len(data)) > maxBytes {
		err = fmt.Errorf("%s: %w", path, ErrByteLimit)
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// IsOrdinary says that a file is no folder, pipe, device or socket. A file that a cloud program keeps has an
// irregular mode on Windows, and is an ordinary file.
func IsOrdinary(info os.FileInfo) bool {
	return info.Mode()&(os.ModeDir|os.ModeNamedPipe|os.ModeSocket|os.ModeDevice|os.ModeCharDevice) == 0
}

// ErrNotOrdinary is the error of OpenOrdinary for a pipe, a device, a socket or a folder. It is an
// ErrUnsafePath too.
var ErrNotOrdinary error = notOrdinary{}

type notOrdinary struct{}

func (notOrdinary) Error() string { return "is no ordinary file" }
func (notOrdinary) Unwrap() error { return ErrUnsafePath }

// OpenOrdinary opens an ordinary file to read. It follows links, and it asks the opened file and
// not the path what it is, so anything else gives ErrNotOrdinary at once and no content.
func OpenOrdinary(path string) (*os.File, os.FileInfo, error) {
	file, err := openAny(path)
	if err != nil {
		// A socket, and a device without the right to it, cannot be opened to ask.
		if info, statErr := os.Stat(path); statErr == nil && !IsOrdinary(info) {
			return nil, nil, fmt.Errorf("%s %w", path, ErrNotOrdinary)
		}
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !IsOrdinary(info) {
		err = fmt.Errorf("%s %w", path, ErrNotOrdinary)
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

// ReadOrdinaryFile is ReadAtMost for what OpenOrdinary opens.
func ReadOrdinaryFile(path string, maxBytes int64) ([]byte, error) {
	file, _, err := OpenOrdinary(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readAtMost(file, path, maxBytes)
}

func ReadRegularFile(source string) ([]byte, os.FileMode, error) {
	return readRegularFileBounded(source, math.MaxInt64)
}

// ReadRegularFileBounded returns race-checked regular-file bytes, rejecting a
// file whose verified size exceeds maxBytes.
func ReadRegularFileBounded(source string, maxBytes int64) ([]byte, os.FileMode, error) {
	return readRegularFileBounded(source, maxBytes)
}

func readRegularFileBounded(source string, maxBytes int64) ([]byte, os.FileMode, error) {
	input, openedInfo, err := openVerifiedRegularFile(source)
	if err != nil {
		return nil, 0, err
	}
	defer input.Close()
	if maxBytes < 0 || openedInfo.Size() < 0 || openedInfo.Size() > maxBytes {
		return nil, 0, ErrByteLimit
	}
	reader := io.Reader(input)
	if maxBytes < math.MaxInt64 {
		reader = io.LimitReader(input, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) > maxBytes {
		return nil, 0, ErrByteLimit
	}
	postReadInfo, err := input.Stat()
	if err != nil {
		return nil, 0, err
	}
	if err := verifyHashedFileRead(openedInfo, postReadInfo, int64(len(data))); err != nil {
		return nil, 0, err
	}
	if err := verifyAtomicCopySource(source, openedInfo); err != nil {
		return nil, 0, err
	}
	return data, openedInfo.Mode(), nil
}

// HashRegularFile hashes a race-checked regular file without buffering its
// contents. Files larger than maxBytes are rejected before any content read.
func HashRegularFile(source string, maxBytes int64) ([sha256.Size]byte, int64, error) {
	var zero [sha256.Size]byte
	input, openedInfo, err := openVerifiedRegularFile(source)
	if err != nil {
		return zero, 0, err
	}
	defer input.Close()
	if maxBytes < 0 || openedInfo.Size() < 0 || openedInfo.Size() > maxBytes {
		return zero, 0, ErrByteLimit
	}
	hash := sha256.New()
	reader := io.Reader(input)
	if maxBytes < math.MaxInt64 {
		reader = io.LimitReader(input, maxBytes+1)
	}
	written, err := io.Copy(hash, reader)
	if err != nil {
		return zero, 0, err
	}
	if written > maxBytes {
		return zero, 0, ErrByteLimit
	}
	postReadInfo, err := input.Stat()
	if err != nil {
		return zero, 0, err
	}
	if err := verifyHashedFileRead(openedInfo, postReadInfo, written); err != nil {
		return zero, 0, err
	}
	if err := verifyAtomicCopySource(source, openedInfo); err != nil {
		return zero, 0, err
	}
	var result [sha256.Size]byte
	copy(result[:], hash.Sum(nil))
	return result, written, nil
}

func verifyHashedFileRead(before, after os.FileInfo, bytesRead int64) error {
	if before == nil || after == nil || !os.SameFile(before, after) || before.Mode() != after.Mode() || before.Size() != after.Size() || bytesRead != before.Size() || !before.ModTime().Equal(after.ModTime()) {
		return pathError(CodeSourceChanged, "", ErrSourceChanged)
	}
	return nil
}

func openVerifiedRegularFile(source string) (*os.File, os.FileInfo, error) {
	preOpenInfo, err := os.Lstat(source)
	if err != nil {
		return nil, nil, err
	}
	if isLinkOrReparse(preOpenInfo) {
		return nil, nil, pathError(CodeLinkUnsupported, source, ErrLinkUnsupported)
	}
	if !preOpenInfo.Mode().IsRegular() {
		return nil, nil, pathError(CodeUnsafePath, source, ErrUnsafePath)
	}
	input, err := openAtomicCopySource(source)
	if err != nil {
		return nil, nil, err
	}
	openedInfo, err := input.Stat()
	if err != nil {
		_ = input.Close()
		return nil, nil, err
	}
	if !openedInfo.Mode().IsRegular() {
		_ = input.Close()
		return nil, nil, pathError(CodeSourceChanged, source, ErrSourceChanged)
	}
	if err := verifyAtomicCopySource(source, openedInfo); err != nil {
		_ = input.Close()
		return nil, nil, err
	}
	if !os.SameFile(preOpenInfo, openedInfo) {
		_ = input.Close()
		return nil, nil, pathError(CodeSourceChanged, source, ErrSourceChanged)
	}
	return input, openedInfo, nil
}

func verifyAtomicCopySource(source string, openedInfo os.FileInfo) error {
	currentInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if isLinkOrReparse(currentInfo) {
		return pathError(CodeLinkUnsupported, source, ErrLinkUnsupported)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(currentInfo, openedInfo) {
		return pathError(CodeSourceChanged, source, fmt.Errorf("%w: file identity differs", ErrSourceChanged))
	}
	return nil
}

func AtomicRename(source, destination string) error {
	return atomicReplace(source, destination)
}

func atomicWrite(prefix, destination string, mode os.FileMode, write func(*os.File) error) error {
	return writeThenRename(prefix, destination, func(temporary *os.File) error {
		if err := temporary.Chmod(mode.Perm()); err != nil {
			return err
		}
		if err := write(temporary); err != nil {
			return err
		}
		return checkpoint.Flush(temporary.Name(), temporary.Sync)
	})
}

// writeThenRename gives write a new file beside destination, which then takes its place.
func writeThenRename(prefix, destination string, write func(*os.File) error) (resultErr error) {
	temporary, err := os.CreateTemp(filepath.Dir(destination), prefix+"*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		if resultErr != nil {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := write(temporary); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	checkpoint.Reached("temporary", temporaryPath)
	if err := atomicReplace(temporaryPath, destination); err != nil {
		return err
	}
	checkpoint.Reached("written", destination)
	return nil
}
