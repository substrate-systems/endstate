// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package apt

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

// systemAPT stands in for python3-apt: "editor" is new, and may need a newer "library".
const systemAPT = `
import json, os, subprocess, sys, types

class Version:
    architecture, sha256 = "amd64", "a" * 64
    origins = [types.SimpleNamespace(site="s", origin="o", archive="a", component="c", trusted=True, not_automatic=False)]
    def __init__(self, version): self.version = version

class Package:
    essential = has_config_files = marked_delete = marked_install = marked_upgrade = marked_downgrade = is_auto_installed = False
    def __init__(self, name, installed):
        self.name = self.fullname = name
        self.is_installed, self.installed, self.candidate = bool(installed), installed, Version("2")
    def mark_install(self, **_):
        self.marked_install = self.marked_upgrade = True  # python3-apt says both of a new package
        if case == "update": library.marked_upgrade = library.is_auto_installed = True
        if case == "removal": library.marked_delete = True

class Cache(dict):
    broken_count, dpkg_journal_dirty, req_reinstall_pkgs = 0, False, []
    def __init__(self, **_): super().__init__({p.name: p for p in (editor, library)} if case != "no list" else {})
    def __enter__(self): return self
    def __exit__(self, *_): pass
    def get_changes(self): return [p for p in self.values() if p.marked_install or p.marked_upgrade or p.marked_delete]
    def commit(self, **_):
        os.write(1, b"dpkg: error processing package editor\n")
        raise SystemError("installArchives() failed")

class Lock:
    def __enter__(self):
        if case == "locked": raise SystemError("E:Could not get lock /var/lib/dpkg/lock-frontend")
    def __exit__(self, *_): pass

editor, library = Package("editor", None), Package("library", Version("1"))
sys.modules["apt"] = types.SimpleNamespace(Cache=Cache)
sys.modules["apt_pkg"] = types.SimpleNamespace(config={}, SystemLock=Lock)
sys.modules["apt_pkg"].config = types.SimpleNamespace(set=lambda *_: None)
subprocess.check_output = lambda *_, **__: b""
os.geteuid = lambda: 0
`

// ask gives the answer of the real script about one case of that system.
func ask(t *testing.T, name string, req request) (response, error) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs Python 3")
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(python, "-I", "-B", "-c", "case = '"+name+"'\n"+systemAPT+transaction)
	cmd.Stdin = bytes.NewReader(data)
	result, err := cmd.Output()
	return read(req, result, err)
}

func TestAPTSaysWhyItFailed(t *testing.T) {
	names := []string{"editor"}
	preview, err := ask(t, "new", request{Names: names})
	if err != nil || len(preview.Effects) != 1 {
		t.Fatalf("a new package: %+v, %v", preview, err)
	}
	commit := request{Names: names, Effects: preview.Effects, Commit: true}

	_, err = ask(t, "new", commit)
	if !errors.Is(err, native.ErrUncertain) || !strings.Contains(err.Error(), "APT says:\n") ||
		!strings.Contains(err.Error(), "dpkg: error processing package editor") || !strings.HasSuffix(err.Error(), "installArchives() failed") {
		t.Errorf("a failed installation: %v", err)
	}
	_, err = ask(t, "locked", commit)
	if !errors.Is(err, native.ErrUncertain) || !strings.Contains(err.Error(), "Could not get lock") || strings.Contains(err.Error(), "Traceback") {
		t.Errorf("a lock: %v", err)
	}
}

func TestAPTNeedsAnUpdateFirst(t *testing.T) {
	for name, want := range map[string]*native.UpdateFirst{
		"update":  {Packages: []string{"library"}},
		"no list": {Unknown: "editor"},
		"removal": nil,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ask(t, name, request{Names: []string{"editor"}})
			if err == nil {
				t.Fatal("native accepted an effect other than a new installation")
			}
			var update *native.UpdateFirst
			if errors.As(err, &update) != (want != nil) || want != nil && (!slices.Equal(update.Packages, want.Packages) || update.Unknown != want.Unknown) {
				t.Errorf("error: %v", err)
			}
		})
	}
}
