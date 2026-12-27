// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package applinks

import (
	"errors"
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// testSystem keeps the marks by the identity of the files, so a renamed file has its mark and a copy has none.
func testSystem() (s system, unmark func(path string)) {
	s = thisSystem()
	marks := map[safepath.FileID]bool{}
	set := func(path string, marked bool) error {
		id, err := safepath.IdentityOf(path)
		if err == nil {
			marks[id] = marked
		}
		return err
	}
	s.mark = func(path, _ string) error { return set(path, true) }
	s.marked = func(path string) error {
		id, err := safepath.IdentityOf(path)
		if err == nil && !marks[id] {
			err = errors.New("no mark")
		}
		return err
	}
	s.shortcut = func(path, program string) error { return os.WriteFile(path, []byte("starts "+program), 0o600) }
	return s, func(path string) { _ = set(path, false) }
}
