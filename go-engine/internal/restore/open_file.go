// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// heldOpen says that a read or a write of path failed with err because a program holds path
// open. A test replaces it.
var heldOpen = fileHeldOpen

const (
	oneFileOpen = " is open in another program. Close it and set up again."
	othersStay  = " The other files of this folder were set up."
)

// writeFailure is the error of an entry whose write of target failed.
func writeFailure(doing string, err error, target string) string {
	if heldOpen(err, target) {
		return filepath.Base(target) + oneFileOpen
	}
	return doing + ": " + err.Error()
}

// readFailure is the error of an entry that could not read target, or a file in it, before it
// wrote anything.
func readFailure(doing string, err error, target string) string {
	path := target
	var failed *os.PathError
	if errors.As(err, &failed) {
		path = failed.Path
	}
	if !heldOpen(err, path) {
		return doing + ": " + err.Error()
	}
	if inside, err := filepath.Rel(target, path); err == nil && inside != "." && filepath.IsLocal(inside) {
		return filepath.ToSlash(inside) + oneFileOpen
	}
	return filepath.Base(path) + oneFileOpen
}

// openFiles names each file of a folder that was not written because a program holds it open.
func openFiles(names []string) string {
	if len(names) == 1 {
		return names[0] + oneFileOpen
	}
	return "These files are open in another program: " + strings.Join(names, ", ") + ". Close them and set up again."
}
