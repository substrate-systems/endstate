// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package personalfiles

import (
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// FAT and exFAT answer with these. Then nothing arrives there, because every other way to give
// a name could replace a file.
func TestVolumesWithoutHardLinks(t *testing.T) {
	for _, err := range []error{unix.EPERM, unix.ENOTSUP} {
		if !noHardLinks(&os.LinkError{Op: "link", Err: err}) {
			t.Errorf("%v is not taken for a volume without hard links", err)
		}
	}
	if noHardLinks(&os.LinkError{Op: "link", Err: unix.EEXIST}) {
		t.Error("a name that exists is taken for a volume without hard links")
	}
}

var (
	errDiskFull     error = unix.ENOSPC
	errOtherVolume  error = unix.EXDEV
	errHeld         error = unix.ETXTBSY
	errNoLinks      error = unix.EPERM
	errRefusedFlush error = unix.EINVAL
)

// lockFile keeps the person out of a file, and gives a function that lets them in again.
func lockFile(t *testing.T, path string) (unlock func()) {
	must(t, os.Chmod(path, 0))
	return func() { must(t, os.Chmod(path, 0o644)) }
}
