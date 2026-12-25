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

var errAccessList = errors.New("other accounts can read new files in this folder")

// dropAccessList takes away the entries that the folder gave to the new, empty file. The mode 0600
// does not stop them. A disk that knows no such entries can refuse the call, and lists none.
func dropAccessList(path string) error {
	_ = exec.Command("/bin/chmod", "-N", path).Run()
	list, err := exec.Command("/bin/ls", "-le", path).Output()
	if err != nil {
		return err
	}
	if strings.Contains(string(list), "\n 0: ") {
		return &os.PathError{Op: "protect", Path: path, Err: errAccessList}
	}
	return nil
}

func renameNoReplace(from, to string) error { return unix.RenamexNp(from, to, unix.RENAME_EXCL) }
