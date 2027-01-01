// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package additions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func link(t *testing.T, to string, names ...string) {
	t.Helper()
	place := filepath.Join(names...)
	if err := os.MkdirAll(filepath.Dir(place), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, place); err != nil {
		t.Fatal(err)
	}
}

func TestAReaderFollowsNoLinkOut(t *testing.T) {
	h := testHost(t, "linux", nil)
	outside := put(t, extensions(extension("example.linter", "1.2.3", "gallery")), h.Root, "outside.json")
	link(t, outside, h.Home, ".vscode", "extensions", "extensions.json")
	npmPackage(t, "typescript", "typescript", "5.0.0", h.Root, "outside")
	link(t, filepath.Join(h.Root, "outside", "typescript"), h.Home, ".local", "lib", "node_modules", "typescript")
	r := h.Read()
	// npm link makes such a link to a folder of the person. It is named, and nothing behind it is read.
	wantList(t, r, manifest.Addition{Kind: NPM, Name: "typescript", Source: FromOther})
	if len(r.Unread) != 1 || r.Unread[0] != VSCode {
		t.Errorf("unread = %v", r.Unread)
	}
}

func TestPrefixOfNPM(t *testing.T) {
	h := testHost(t, "linux", nil)
	usr := filepath.Join(h.Root, "usr")
	put(t, "", usr, "bin", "node")
	put(t, "", usr, "lib", "node_modules", "npm", "bin", "npm-cli.js")
	link(t, "../lib/node_modules/npm/bin/npm-cli.js", usr, "bin", "npm")

	tool, err := h.FindTool(NPM, "")
	if err != nil || tool.Place != usr || tool.Moved {
		t.Fatalf("tool %+v, %v", tool, err)
	}
	for _, folder := range []string{filepath.Join(usr, "lib", "node_modules"), filepath.Join(usr, "bin")} {
		if err := os.Chmod(folder, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	}
	tool, err = h.FindTool(NPM, "")
	if err != nil || tool.Place != filepath.Join(h.Home, ".local") || !tool.Moved {
		t.Fatalf("without rights: %+v, %v", tool, err)
	}
	if tool.Commands() != filepath.Join(h.Home, ".local", "bin") {
		t.Errorf("commands in %q", tool.Commands())
	}
	if earlier, err := h.FindTool(NPM, usr); err != nil || earlier.Place != usr {
		t.Errorf("the undo uses the prefix of the run: %+v, %v", earlier, err)
	}
}

// People keep their settings in one collection and link to them.
func TestSettingsBehindALink(t *testing.T) {
	for _, test := range []struct{ name, text, source string }{
		{"the public registry", "registry=https://registry.npmjs.org/", FromUnknown},
		{"another registry", "registry=https://" + secret + "@registry.example.com/", FromOther},
		{"a target that is gone", "", FromOther},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := npmHost(t, nil)
			target := filepath.Join(h.Root, "collection", "npmrc")
			if test.text != "" {
				put(t, test.text, target)
			}
			link(t, target, h.Home, ".npmrc")
			wantSource(t, h, test.source)
		})
	}
	t.Run("a target on a network share", func(t *testing.T) {
		h := npmHost(t, nil)
		link(t, "//files.example/share/npmrc", h.Home, ".npmrc")
		wantSource(t, h, FromOther)
		if _, err := readSettings(filepath.Join(h.Home, ".npmrc")); err != errNotAFile {
			t.Errorf("error %v, so something asked for the file", err)
		}
	})
	t.Run("a folder that is gone", func(t *testing.T) {
		h := testHost(t, "linux", nil)
		pipxTool(t, h, "black", "black", "[]", "{}")
		wantSource(t, h, FromUnknown)
		link(t, filepath.Join(h.Root, "gone"), h.Home, ".config", "pip")
		wantSource(t, h, FromOther)
	})
}
