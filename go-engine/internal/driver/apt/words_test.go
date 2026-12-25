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
import json, os, subprocess, sys, tempfile, types

class Version:
    architecture, sha256 = "amd64", "a" * 64
    origins = [types.SimpleNamespace(site="s", origin="o", archive="a", component="c", trusted=True, not_automatic=False)]
    filename = "pool/editor.deb"
    def __init__(self, version):
        self.version, self.uris = version, ["http://s/pool/editor.deb"]
        if case == "mirror list":
            self.origins = [types.SimpleNamespace(**{**vars(self.origins[0]), "site": ""})]
            self.uris = ["mirror+file:/etc/apt/mirrors/example.list/pool/editor.deb"]

class Package:
    essential = has_config_files = marked_delete = marked_install = marked_upgrade = marked_downgrade = is_auto_installed = False
    def __init__(self, name, installed):
        self.name, self.shortname, self.fullname = name, name.partition(":")[0], name if ":" in name else name + ":amd64"
        self.is_installed, self.installed, self.candidate = bool(installed), installed, Version("2")
    def mark_install(self, **_):
        self.marked_install = self.marked_upgrade = True  # python3-apt says both of a new package
        if case.startswith("update"): library.marked_upgrade = library.is_auto_installed = True
        if case in ("removal", "update and removal"): other.marked_delete = True
        if case == "update and downgrade": other.marked_downgrade = True

class Cache(dict):
    broken_count, dpkg_journal_dirty, req_reinstall_pkgs = 0, False, []
    def __init__(self, **_):
        super().__init__({p.name: p for p in (editor, library, other)} if case.startswith(("update", "removal", "no candidate")) or case in ("new", "locked", "mirror list") else {})
        self._list = types.SimpleNamespace(list=repositories)
        if case.startswith("no candidate"): editor.candidate = None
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

editor, other = Package("editor", None), Package("other", Version("1"))
library = Package("library:i386" if case == "update of another architecture" else "library", Version("1"))

# Repositories, and the lists that APT has read. An index says so itself, or the Release file does.
folder, repositories = tempfile.mkdtemp(), []
def repository(uri, dist, *files, index=False):
    for file in files: open(os.path.join(folder, file), "w").close()
    repositories.append(types.SimpleNamespace(uri=uri, dist=dist, index_files=[
        types.SimpleNamespace(exists=False), types.SimpleNamespace(exists=index)]))
def distribution(): repository("http://mirror/debian/", "stable", "mirror_debian_dists_stable_InRelease")
if case in ("no list", "no candidate, no list"): repository("http://mirror/debian/", "stable")
elif "no repository" not in case: distribution()
if "vendor" in case: repository("https://vendor/linux/", "stable")
if "two more" in case:
    repository("https://second/", "./", "second_._Release")
    repository("https://third/linux/", "stable-updates", index=True)
if "older name" in case: repository("http://mirror/debian/", "stable-updates")
sys.modules["apt"] = types.SimpleNamespace(Cache=Cache)
sys.modules["apt_pkg"] = types.SimpleNamespace(config={}, SystemLock=Lock)
sys.modules["apt_pkg"].config = types.SimpleNamespace(set=lambda *_: None, find_dir=lambda _: folder)
sys.modules["apt_pkg"].uri_to_filename = lambda uri: uri.partition("://")[2].replace("/", "_")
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
	for name, from := range map[string]string{"new": "s/o/a/c", "mirror list": "mirror+file:/etc/apt/mirrors/example.list/o/a/c"} {
		if preview, err := ask(t, name, request{Names: names}); err != nil || preview.Effects[0].Repository != from {
			t.Errorf("%s: comes from %+v, %v", name, preview.Effects, err)
		}
	}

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
		"no list":                &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"no candidate, no list":  &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"no list, no repository": &native.NotFound{Packages: []string{"editor", "viewer"}},
		"not found":              &native.NotFound{Packages: []string{"editor", "viewer"}},
		"no candidate":           &native.NotFound{Packages: []string{"editor", "viewer"}},
		// Each repository has its own list, and the package can be in the one that is not read yet.
		"vendor not read":                 &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"vendor not read, two more read":  &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"no candidate, vendor not read":   &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"older name, its updates are not": &native.UpdateFirst{Missing: []string{"editor", "viewer"}},
		"two more read":                   &native.NotFound{Packages: []string{"editor", "viewer"}},
		// A package of another architecture keeps it in its name, because it is another package.
		"update of another architecture": &native.UpdateFirst{Packages: []string{"library:i386"}},
		"removal":                        nil,
		"update and removal":             nil,
		"update and downgrade":           nil,
	} {
		t.Run(name, func(t *testing.T) {
			names := []string{"editor"}
			update, _ := want.(*native.UpdateFirst)
			if _, missing := want.(*native.NotFound); missing || update != nil && update.Missing != nil {
				names = append(names, "viewer")
			}
			_, err := ask(t, name, request{Names: names})
			if err == nil {
				t.Fatal("native accepted an effect other than a new installation")
			}
			update = nil
			var missing *native.NotFound
			if isTyped := errors.As(err, &update) || errors.As(err, &missing); isTyped != (want != nil) || want != nil && !reflect.DeepEqual(err, want) {
				t.Errorf("error: %#v", err)
			}
		})
	}
}
