// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package appicon

import (
	"path/filepath"
	"testing"
)

func TestANixPackageWithProgramsAndNoEntryIsATool(t *testing.T) {
	store := t.TempDir()
	tool, app, font := filepath.Join(store, "0a-tool"), filepath.Join(store, "0b-app"), filepath.Join(store, "0c-font")
	file(t, filepath.Join(tool, "bin/tool"), nil)
	file(t, filepath.Join(app, "bin/app"), nil)
	file(t, filepath.Join(app, "share/applications/app.desktop"), nil)
	file(t, filepath.Join(font, "share/fonts/font.ttf"), nil)
	for _, row := range []struct {
		paths []string
		tool  bool
	}{{[]string{tool}, true}, {[]string{app}, false}, {[]string{tool, app}, false}, {[]string{font}, false}, {[]string{t.TempDir()}, false}, {nil, false}} {
		if got := isNixTool(store, row.paths); got != row.tool {
			t.Errorf("%v: a tool: %v", row.paths, got)
		}
	}
}

func TestTheCommentOfADesktopEntry(t *testing.T) {
	store := t.TempDir()
	app := filepath.Join(store, "0a-notes")
	entry := []byte("[Desktop Entry]\nName=Notes\nComment[xx]=Other\nComment=Take notes\n[Desktop Action new]\nComment=New\n")
	file(t, filepath.Join(app, "share/applications/notes.desktop"), entry)
	if got := nixComment(store, []string{app}); got != "Take notes" {
		t.Errorf("Nix says %q", got)
	}
	if got := desktopComment([]string{filepath.Join(app, "share")}, "notes"); got != "Take notes" {
		t.Errorf("the distribution says %q", got)
	}
}
