// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package applinks

import (
	"errors"
	"os"
	"testing"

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

// Windows refuses to move a folder with an open file. Here a folder that nobody may write in stays in its
// parent. The app stays as it was, and so does everything around it.
func TestAnAppThatCannotBeMovedStaysAndNothingNewIsThere(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move every folder")
	}
	b := withTool(t)
	if err := os.Chmod(b.place(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(b.place(), 0o700) })
	before := b.files(b.computer.root, b.startMenu)
	if app, err := b.Remove(1, running(), false); reasonOf(err) != ReasonNotMoved {
		t.Errorf("%+v, %v", app, err)
	}
	if other := changed(before, b.files(b.computer.root, b.startMenu)); len(other) != 0 || b.installed()[0].Step != StepInstalled {
		t.Errorf("something changed: %q, and the step is %s", other, b.installed()[0].Step)
	}
}
