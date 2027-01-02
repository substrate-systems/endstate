// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"time"
)

var (
	// ErrCloudOnly says that the content of a file is not on this computer.
	ErrCloudOnly = errors.New("the file is only in the cloud")
	// ErrNoFile says that the path is a folder, a device or the like.
	ErrNoFile = errors.New("not a file")
)

// WriteError is a failure of the place that a copy goes to, not of the file that is read.
type WriteError struct{ Err error }

func (e *WriteError) Error() string { return "write the copy: " + e.Err.Error() }
func (e *WriteError) Unwrap() error { return e.Err }

// LeadsElsewhere says that path stands for another file or folder: a symbolic link, a junction
// or a volume mounted there. A file or folder that a cloud service keeps on this computer is
// none, although Windows marks it as a reparse point too. IsLinkOrReparse refuses both.
func LeadsElsewhere(path string, info os.FileInfo) bool { return leadsElsewhere(path, info) }

// CloudOnly says from the attributes in info that opening the file would download it.
func CloudOnly(info os.FileInfo) bool { return cloudOnly(info) }

// LiteralPath gives an absolute, clean path for a direct call of Windows, also a long one.
// On other systems it is path itself.
func LiteralPath(path string) string { return literalPath(path) }

// CheckPersonFile refuses what CopyPersonFile does not copy, without opening it.
func CheckPersonFile(path string, info os.FileInfo) error {
	switch {
	case leadsElsewhere(path, info):
		return pathError(CodeLinkUnsupported, path, ErrLinkUnsupported)
	case info.IsDir():
		return ErrNoFile
	case cloudOnly(info):
		return ErrCloudOnly
	case !isFile(info):
		return ErrNoFile
	}
	return nil
}

// PersonFile is what CopyPersonFile read.
type PersonFile struct {
	SHA256   [sha256.Size]byte
	Size     int64
	Modified time.Time
	Mode     os.FileMode
}

// CopyPersonFile reads a file of a person once, writes its content to destination, which can
// be io.Discard, and hashes it. It refuses links and files that are only in the cloud, before
// it opens them. It gives ErrSourceChanged when the file changed while it was read, and a
// WriteError when destination fails. It calls progress with each number of bytes, and ends
// with the error of ctx when ctx is done.
func CopyPersonFile(ctx context.Context, source string, destination io.Writer, progress func(int64)) (PersonFile, error) {
	var none PersonFile
	before, err := os.Lstat(source)
	if err != nil {
		return none, err
	}
	if err := CheckPersonFile(source, before); err != nil {
		return none, err
	}
	input, err := os.Open(source)
	if err != nil {
		return none, err
	}
	defer input.Close()
	opened, err := input.Stat()
	if err != nil {
		return none, err
	}
	if !os.SameFile(before, opened) || !sameContentMark(before, opened) {
		return none, pathError(CodeSourceChanged, source, ErrSourceChanged)
	}
	hash := sha256.New()
	buffer := make([]byte, 1<<20)
	var size int64
	for {
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		n, readErr := input.Read(buffer)
		if n > 0 {
			hash.Write(buffer[:n])
			if _, err := destination.Write(buffer[:n]); err != nil {
				return none, &WriteError{Err: err}
			}
			if size += int64(n); size > opened.Size() {
				return none, pathError(CodeSourceChanged, source, ErrSourceChanged)
			}
			if progress != nil {
				progress(int64(n))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return none, readErr
		}
	}
	after, err := input.Stat()
	if err != nil {
		return none, err
	}
	now, err := os.Lstat(source)
	if err != nil {
		return none, err
	}
	if size != opened.Size() || !sameContentMark(opened, after) || !sameContentMark(opened, now) || !os.SameFile(opened, now) {
		return none, pathError(CodeSourceChanged, source, ErrSourceChanged)
	}
	result := PersonFile{Size: size, Modified: opened.ModTime(), Mode: opened.Mode()}
	copy(result.SHA256[:], hash.Sum(nil))
	return result, nil
}

func sameContentMark(a, b os.FileInfo) bool {
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
