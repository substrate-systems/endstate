// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package apt

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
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
        if case in ("update", "update and removal", "update and downgrade"): library.marked_upgrade = library.is_auto_installed = True
        if case in ("removal", "update and removal"): other.marked_delete = True
        if case == "update and downgrade": other.marked_downgrade = True

class Cache(dict):
    broken_count, dpkg_journal_dirty, req_reinstall_pkgs = 0, False, []
    def __init__(self, **_):
        super().__init__({p.name: p for p in (editor, library, other)} if case not in ("no list", "no list, no repository", "not found") else {})
        self._cache = types.SimpleNamespace(file_list=[types.SimpleNamespace(not_source=True)] +
            ([types.SimpleNamespace(not_source=False)] if "list" not in case else []))
        self._list = types.SimpleNamespace(list=[] if case == "no list, no repository" else ["a repository"])
        if case in ("no candidate", "no candidate, no list"): editor.candidate = None
    def __enter__(self): return self
    def __exit__(self, *_): pass
    def get_changes(self): return [p for p in self.values() if p.marked_install or p.marked_upgrade or p.marked_delete or p.marked_downgrade]
    def commit(self, **_):
        os.write(1, b"dpkg: error processing package editor\n")
        raise SystemError("installArchives() failed")

class Lock:
    def __enter__(self):
        if case == "locked": raise SystemError("E:Could not get lock /var/lib/dpkg/lock-frontend")
    def __exit__(self, *_): pass

editor, library, other = Package("editor", None), Package("library", Version("1")), Package("other", Version("1"))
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

// An update is the answer only when it can change something. A package that a list does not have
// is missing for good, and so is an installation that would take away or downgrade another one.
func TestAPTNeedsAnUpdateFirst(t *testing.T) {
	for name, want := range map[string]error{
		"update":                 &native.UpdateFirst{Packages: []string{"library"}},
		"no list":                &native.UpdateFirst{NoList: true},
		"no candidate, no list":  &native.UpdateFirst{NoList: true},
		"no list, no repository": &native.NotFound{Packages: []string{"editor", "viewer"}},
		"not found":              &native.NotFound{Packages: []string{"editor", "viewer"}},
		"no candidate":           &native.NotFound{Packages: []string{"editor", "viewer"}},
		"removal":                nil,
		"update and removal":     nil,
		"update and downgrade":   nil,
	} {
		t.Run(name, func(t *testing.T) {
			names := []string{"editor"}
			if _, missing := want.(*native.NotFound); missing {
				names = append(names, "viewer")
			}
			_, err := ask(t, name, request{Names: names})
			if err == nil {
				t.Fatal("native accepted an effect other than a new installation")
			}
			var update *native.UpdateFirst
			var missing *native.NotFound
			if isTyped := errors.As(err, &update) || errors.As(err, &missing); isTyped != (want != nil) || want != nil && !reflect.DeepEqual(err, want) {
				t.Errorf("error: %#v", err)
			}
		})
	}
}
