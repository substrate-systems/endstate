// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/unix"
)

// The calls that hideAt needs. noKey stands for a key that does nothing.
const (
	getTerminal          = unix.TIOCGETA
	setTerminal          = unix.TIOCSETA
	setTerminalAndForget = unix.TIOCSETAF
	noKey                = 0xff
)

// suspendKeys are Ctrl-Z and Ctrl-Y, which stops at the next read.
var suspendKeys = []int{unix.VSUSP, unix.VDSUSP}

var errAccessList = errors.New("other accounts can read new files in this folder")

// dropAccessList takes away the entries that a new, empty folder got from the one around it. The mode
// 0700 does not stop them. A disk that knows no such entries can refuse the call, and lists none.
func dropAccessList(path string) error {
	_ = exec.Command("/bin/chmod", "-N", path).Run()
	list, err := exec.Command("/bin/ls", "-lde", path).Output()
	if err != nil {
		return err
	}
	if strings.Contains(string(list), "\n 0: ") {
		return &os.PathError{Op: "protect", Path: path, Err: errAccessList}
	}
	return nil
}

// This system makes no file without a name.
func createNameless(string, os.FileMode) *os.File { return nil }
func pathOf(file *os.File) string                 { return file.Name() }
func giveNameless(*os.File, string) error         { return unix.ENOTSUP }

func renameNoReplace(from, to string) error { return unix.RenamexNp(from, to, unix.RENAME_EXCL) }
