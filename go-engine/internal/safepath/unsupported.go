// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// UnsupportedPathError names a path that Endstate neither writes through nor copies: a link, a
// socket, a pipe, or a file where a folder must be. A later command finds the same, so a revert
// keeps such a target and goes on, while it stops at a file that it cannot read now.
type UnsupportedPathError struct {
	Path string
	Info os.FileInfo
	// Err is the message. It is optional.
	Err error
}

func (e *UnsupportedPathError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Path + " is " + e.kind() + ", which Endstate cannot copy"
}

func (e *UnsupportedPathError) Unwrap() error { return e.Err }

func (e *UnsupportedPathError) kind() string {
	switch mode := e.Info.Mode(); {
	case mode.IsRegular():
		return "a file"
	case mode&os.ModeSocket != 0:
		return "a socket"
	case mode&os.ModeNamedPipe != 0:
		return "a pipe"
	case mode&(os.ModeSymlink|os.ModeIrregular) != 0, mode.IsDir():
		return "a link"
	}
	return "a special file"
}

// WhyKept says why a revert leaves target as it is, or returns "" when err has a cause that a
// person can correct.
func WhyKept(target string, err error) string {
	var unsupported *UnsupportedPathError
	if !errors.As(err, &unsupported) {
		return ""
	}
	inside, err := filepath.Rel(target, unsupported.Path)
	switch {
	case err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)):
		return "stays as it is, because " + unsupported.Path + " is now " + unsupported.kind()
	case inside == ".":
		return "is now " + unsupported.kind() + ", so it stays as it is"
	}
	return "stays as it is, because it holds " + unsupported.Path + ", which is " + unsupported.kind() + " that Endstate cannot copy"
}
