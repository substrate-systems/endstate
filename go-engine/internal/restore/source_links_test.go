// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func putSource(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
}

// realFolder gives a folder whose path has no link and no short name.
func realFolder(t *testing.T) string {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// A source of the setup can be a link, or lie behind one. The place is where it ends, when
// that is outside the setup.
func TestSourceLeadsTo(t *testing.T) {
	base := realFolder(t)
	setup, outside := filepath.Join(base, "setup"), filepath.Join(base, "outside")
	putSource(t, filepath.Join(setup, "own", "a.json"))
	putSource(t, filepath.Join(outside, "deep", "a.json"))
	for at, to := range map[string]string{
		"file.json":     filepath.Join(outside, "deep", "a.json"),
		"folder":        outside,
		"relative":      filepath.Join("..", "outside", "deep"),
		"own/up":        filepath.Join("..", "folder"), // to a link that leads out
		"near":          "own",
		"near.json":     filepath.Join(setup, "own", "a.json"),
		"own/back":      filepath.Join("..", "..", "setup", "own"),
		"round":         "round",
		"gone":          filepath.Join(base, "gone"),
		"self":          ".",
		"through":       filepath.Join("folder", "deep"),
		"through-there": filepath.Join("folder", "..", "setup", "own"), // folder leads out, and its parent back
	} {
		link(t, to, filepath.Join(setup, filepath.FromSlash(at)))
	}
	link(t, setup, filepath.Join(base, "alias"))
	for source, want := range map[string]string{
		"./file.json":          filepath.Join(outside, "deep", "a.json"),
		"./folder":             outside,
		"./folder/deep/a.json": filepath.Join(outside, "deep", "a.json"),
		"./folder/no/a.json":   filepath.Join(outside, "no", "a.json"),
		"./relative/a.json":    filepath.Join(outside, "deep", "a.json"),
		"./own/up/deep":        filepath.Join(outside, "deep"),
		"./through/a.json":     filepath.Join(outside, "deep", "a.json"),
		"./gone/a.json":        filepath.Join(base, "gone", "a.json"),

		"./own/a.json": "", "./own": "", ".": "", "./no/a.json": "", "./own/a.json/below": "",
		"./near/a.json": "", "./near.json": "", "./own/back/a.json": "", "./self/own/a.json": "", "./through-there/a.json": "",
		"./round":               "", // it leads nowhere
		"./folder/../own":       "", // the restore cleans the path first
		"../outside/deep":       "", // the text of the source says it
		filepath.ToSlash(setup): "",
	} {
		for _, dir := range []string{setup, filepath.Join(base, "alias")} {
			action := RestoreAction{Type: "copy", Source: source}
			for _, opts := range []RestoreOptions{{ManifestDir: dir}, {ExportRoot: dir}} {
				if got := SourceLeadsTo(action, opts); got != want {
					t.Errorf("source %q of %s leads to %q, want %q", source, filepath.Base(dir), got, want)
				}
			}
			if want != "" && SourceStaysInside(action, RestoreOptions{ManifestDir: dir}) {
				t.Errorf("source %q stays inside", source)
			}
		}
	}
	if SourceStaysInside(RestoreAction{Type: "copy", Source: "./round"}, RestoreOptions{ManifestDir: setup}) {
		t.Error("a source that cannot be followed stays inside")
	}
	if got := SourceLeadsTo(RestoreAction{Type: "delete-glob", Source: "./folder"}, RestoreOptions{ManifestDir: setup}); got != "" {
		t.Errorf("an entry that reads no source leads to %q", got)
	}
}

// The text of a link says that it leads to a network share. Nothing looks behind it: what
// this test puts there would change each answer.
func TestALinkToANetworkShareIsNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the share of this test is a folder that only other systems find under such a path")
	}
	base := realFolder(t)
	setup, outside := filepath.Join(base, "setup"), filepath.Join(base, "outside")
	putSource(t, filepath.Join(setup, "own", "a.json"))
	putSource(t, filepath.Join(outside, "deep", "a.json"))
	link(t, "deep", filepath.Join(outside, "next"))
	share := "/" + outside // reads as a share, and is the folder on this computer
	link(t, share, filepath.Join(setup, "away"))
	link(t, share+"/next/a.json", filepath.Join(setup, "file.json"))
	link(t, "away", filepath.Join(setup, "near"))
	target := filepath.Join(base, "home", "a.json")
	putSource(t, target) // equal to the source, so a look would answer that it is up to date

	for source, want := range map[string]string{
		"./file.json": share + "/next/a.json", "./away/next/a.json": share + "/next/a.json", "./near/next/a.json": share + "/next/a.json", "./away": share,
	} {
		for _, opts := range []RestoreOptions{{ManifestDir: setup, DryRun: true}, {ExportRoot: setup, ManifestDir: base, DryRun: true}} {
			action := RestoreAction{Type: "copy", Source: source, Target: target}
			if got := SourceLeadsTo(action, opts); got != want {
				t.Errorf("source %q leads to %q, want %q", source, got, want)
			}
			if SourceStaysInside(action, opts) || SourceIsFolder(action, opts) {
				t.Errorf("source %q stays inside, or was looked at", source)
			}
			results, err := RunRestore([]RestoreAction{action}, opts, nil)
			if err != nil || len(results) != 1 {
				t.Fatalf("%q: %+v, %v", source, results, err)
			}
			if r := results[0]; r.Status != "restored" || r.Reason != ReasonNetworkPathNotChecked || !r.TargetExistedBefore || r.Source != filepath.Join(setup, source) {
				t.Errorf("preview of %q = %+v, want no look and %s", source, r, ReasonNetworkPathNotChecked)
			}
			opts.DryRun, opts.BackupDir = false, t.TempDir()
			if source == "./away" {
				continue
			}
			if results, err = RunRestore([]RestoreAction{action}, opts, nil); err != nil || results[0].Status != "skipped_up_to_date" {
				t.Errorf("a run of %q = %+v, %v, want one that reads the source", source, results, err)
			}
		}
	}
	registry := RestoreAction{Type: "registry-import", Source: "./file.json", Target: `HKCU\Software\Example`}
	if err := ValidateRegistryImportActionScope(registry, RestoreOptions{ManifestDir: setup, DryRun: true}); err != nil {
		t.Errorf("a preview reads the registry file behind the link: %v", err)
	}
}

// A preview opens nothing that lies on another computer, however the place is written. What
// this test puts there equals the target, so a look would answer that it is up to date.
func TestAPreviewOpensNothingOnAShare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the share of this test is a folder that only other systems find under such a path")
	}
	base := realFolder(t)
	setup, export, target := filepath.Join(base, "setup"), filepath.Join(base, "export"), filepath.Join(base, "home", "a.json")
	for _, file := range []string{filepath.Join(setup, "own", "a.json"), filepath.Join(base, "away", "a.json"), filepath.Join(base, "away", "folder", "b.json"), filepath.Join(export, "x"), target} {
		putSource(t, file)
	}
	share := "/" + filepath.Join(base, "away")
	link(t, share, filepath.Join(setup, "away"))
	link(t, share, filepath.Join(base, "side"))
	link(t, "side", filepath.Join(base, "near"))
	link(t, filepath.Join(base, "gone"), filepath.Join(export, "away")) // the first folder leads out, the second one to the share
	link(t, "round", filepath.Join(setup, "round"))
	link(t, "round", filepath.Join(base, "round"))
	t.Chdir(base)

	preview := func(action RestoreAction, opts RestoreOptions) RestoreResult {
		t.Helper()
		opts.DryRun = true
		results, err := RunRestore([]RestoreAction{action}, opts, nil)
		if err != nil || len(results) != 1 {
			t.Fatalf("%+v: %+v, %v", action, results, err)
		}
		return results[0]
	}
	here, both := RestoreOptions{ManifestDir: setup}, RestoreOptions{ExportRoot: export, ManifestDir: setup}
	for _, test := range []struct {
		source string
		opts   RestoreOptions
	}{
		{"../side/a.json", here}, {"own/../../side/a.json", here}, {"../near/a.json", here}, {"../setup/away/a.json", here},
		{filepath.Join(base, "side", "a.json"), here}, {filepath.Join(setup, "away", "a.json"), here}, {filepath.Join(base, "near", "a.json"), here},
		{"away/a.json", both}, {"side/a.json", RestoreOptions{}},
	} {
		for _, kind := range []string{"copy", "merge-json", ""} {
			action := RestoreAction{Type: kind, Source: test.source, Target: target}
			if r := preview(action, test.opts); r.Status != "restored" || r.Reason != ReasonNetworkPathNotChecked || !r.TargetExistedBefore {
				t.Errorf("preview of the source %q = %+v, want no look and %s", test.source, r, ReasonNetworkPathNotChecked)
			}
			if SourceIsFolder(RestoreAction{Type: kind, Source: filepath.Dir(test.source)}, test.opts) {
				t.Errorf("the source %q was looked at", test.source)
			}
		}
	}
	// The run refuses a target behind a link before it looks there. So does the preview.
	for _, target := range []string{filepath.Join(base, "side", "a.json"), filepath.Join(base, "near", "a.json"), "side/a.json", "round/a.json"} {
		for _, action := range []RestoreAction{{Type: "copy", Source: "own/a.json", Target: target}, {Type: "delete-glob", Target: target, Pattern: "*.json"}} {
			if r := preview(action, here); r.Status != "failed" || !strings.Contains(r.Error, "is a link") {
				t.Errorf("preview of the target %q = %+v, want the refusal of the run", target, r)
			}
			look := DescribeAction(action, RestoreOptions{ManifestDir: setup, DryRun: true})
			if look.TargetExisted || look.TargetUnchecked {
				t.Errorf("a look at the target %q = %+v, want none, and no word of a share that its text does not name", target, look)
			}
		}
	}
	inside := func(path string) WriteTarget {
		target, ok := WriteTargetOf(RestoreAction{Type: "copy", Target: path})
		if !ok {
			t.Fatalf("the target %q cannot be compared", path)
		}
		return target
	}
	// Compared by its text: a look would find that the folder has another name.
	if !inside(filepath.Join(base, "side", "FOLDER", "b.json")).Same(inside(filepath.Join(base, "side", "folder", "b.json"))) {
		t.Error("two targets on a share are not compared by their text")
	}

	// A link that leads nowhere: the preview refuses, as the run does, and looks nowhere else.
	for name, action := range map[string]RestoreAction{
		"source":          {Type: "copy", Source: "round/a.json", Target: target},
		"source by path":  {Type: "copy", Source: filepath.Join(setup, "round", "a.json"), Target: target},
		"optional source": {Type: "copy", Source: "round/a.json", Target: target, Optional: true},
	} {
		for _, opts := range []RestoreOptions{here, both} {
			if r := preview(action, opts); r.Status != "failed" || r.Reason != "" || r.Error == "" {
				t.Errorf("preview of a %s behind a link that leads nowhere = %+v, want a refusal", name, r)
			}
		}
	}
	if err := ValidateRegistryImportActionScope(RestoreAction{Type: "registry-import", Source: "round/a.reg", Target: `HKCU\Software\Example`}, RestoreOptions{ManifestDir: setup, DryRun: true}); err == nil {
		t.Error("a registry file behind a link that leads nowhere is accepted")
	}
}

// A copy takes no source that is a link itself. Its preview gives the answer of the run, and
// the run changes nothing. The other types read what the link leads to.
func TestAPreviewAnswersLikeTheRunForASourceThatIsALink(t *testing.T) {
	for _, test := range []struct{ kind, source, target, want string }{
		{"copy", "file.json", "new/a.json", "failed"},
		{"copy", "file.json", "other.json", "failed"},
		{"copy", "file.json", "equal.json", "skipped_up_to_date"},
		{"copy", "folder", "new", "failed"},
		{"copy", "folder/a.json", "new/a.json", "restored"},
		{"copy", "holds-link", "new", "failed"},
		{"merge-json", "file.json", "new/a.json", "restored"},
		{"merge-ini", "file.json", "new/a.json", "restored"},
		{"append", "file.json", "new/a.json", "restored"},
	} {
		t.Run(test.kind+" "+test.source+" to "+test.target, func(t *testing.T) {
			setup, home := realFolder(t), realFolder(t)
			for _, file := range []string{filepath.Join(setup, "real", "a.json"), filepath.Join(home, "equal.json")} {
				putSource(t, file)
			}
			if err := os.WriteFile(filepath.Join(home, "other.json"), []byte(`{"other": true}`), 0o600); err != nil {
				t.Fatal(err)
			}
			link(t, filepath.Join("real", "a.json"), filepath.Join(setup, "file.json"))
			link(t, "real", filepath.Join(setup, "folder"))
			if err := os.Mkdir(filepath.Join(setup, "holds-link"), 0o700); err != nil {
				t.Fatal(err)
			}
			link(t, filepath.Join("..", "real", "a.json"), filepath.Join(setup, "holds-link", "a.json"))
			answer := func(dryRun bool) RestoreResult {
				t.Helper()
				results, err := RunRestore([]RestoreAction{{Type: test.kind, Source: test.source, Target: filepath.Join(home, test.target), Backup: true}},
					RestoreOptions{ManifestDir: setup, DryRun: dryRun, BackupDir: t.TempDir()}, nil)
				if err != nil || len(results) != 1 {
					t.Fatalf("RunRestore = %+v, %v; want one result", results, err)
				}
				return results[0]
			}
			preview, run := answer(true), answer(false)
			if preview.Status != test.want || run.Status != test.want || preview.Error != run.Error || (test.want == "failed") != (run.Error != "") {
				t.Errorf("preview %s %q, run %s %q; want %s with the same error", preview.Status, preview.Error, run.Status, run.Error, test.want)
			}
			if run.Status == "failed" {
				if _, err := os.Lstat(filepath.Join(home, "new")); !os.IsNotExist(err) || run.BackupCreated || run.BackupPath != "" {
					t.Errorf("the refused run made something: %v, %+v", err, run)
				}
			}
		})
	}
}

// A folder can hold something that is no file, such as the socket of a program that runs.
// The copy of the folder fails before it writes a part of it.
func TestAPreviewRefusesAFolderWithASocket(t *testing.T) {
	setup, target := realFolder(t), filepath.Join(realFolder(t), "new")
	putSource(t, filepath.Join(setup, "folder", "a.json"))
	t.Chdir(filepath.Join(setup, "folder"))
	socket, err := net.Listen("unix", "socket") // a short name: a system limits its length
	if err != nil {
		t.Skipf("no socket in a folder here: %v", err)
	}
	defer socket.Close()
	for _, dryRun := range []bool{true, false} {
		results, err := RunRestore([]RestoreAction{{Type: "copy", Source: "folder", Target: target}}, RestoreOptions{ManifestDir: setup, DryRun: dryRun}, nil)
		if err != nil || len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "socket") {
			t.Errorf("dry run %v: %+v, %v; want a refusal that names the socket", dryRun, results, err)
		}
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("a part of the folder was copied: %v", err)
	}
}

// Windows gives a junction no link of its own kind, and anyone may make one.
func TestSourceBehindAJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are of Windows")
	}
	base := realFolder(t)
	setup, outside := filepath.Join(base, "setup"), filepath.Join(base, "outside")
	putSource(t, filepath.Join(setup, "own", "a.json"))
	putSource(t, filepath.Join(outside, "a.json"))
	for at, to := range map[string]string{"away": outside, "near": filepath.Join(setup, "own")} {
		if output, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(setup, at), to).CombinedOutput(); err != nil {
			t.Fatalf("junction: %v: %s", err, output)
		}
	}
	opts := RestoreOptions{ManifestDir: setup}
	for source, want := range map[string]string{"./away/a.json": filepath.Join(outside, "a.json"), "./away": outside, "./near/a.json": ""} {
		action := RestoreAction{Type: "copy", Source: source}
		if got := SourceLeadsTo(action, opts); got != want || SourceStaysInside(action, opts) != (want == "") {
			t.Errorf("source %q leads to %q, want %q", source, got, want)
		}
	}
}

// A setup in an archive has only what is in the archive. A link beside it leads no source
// elsewhere, and a file beside it is read as before.
func TestNoSourceBehindALinkBesideAnArchive(t *testing.T) {
	setup, export, home, away := realFolder(t), realFolder(t), realFolder(t), realFolder(t)
	for _, file := range []string{filepath.Join(away, "a.json"), filepath.Join(setup, "beside.json"), filepath.Join(setup, "real", "a.json"), filepath.Join(export, "away", "exported.json")} {
		putSource(t, file)
	}
	link(t, away, filepath.Join(setup, "away"))
	link(t, "real", filepath.Join(setup, "near"))
	for source, want := range map[string]string{
		"away/a.json": "failed", "beside.json": "restored", "near/a.json": "restored", "away/exported.json": "restored",
		filepath.Join(away, "a.json"): "restored",
	} {
		for _, dryRun := range []bool{true, false} {
			for _, archive := range []bool{true, false} {
				results, err := RunRestore([]RestoreAction{{Type: "copy", Source: source, Target: filepath.Join(home, map[bool]string{true: "archive", false: "folder"}[archive], filepath.Base(source))}},
					RestoreOptions{ManifestDir: setup, ExportRoot: export, Archive: archive, DryRun: dryRun, BackupDir: t.TempDir()}, nil)
				if err != nil || len(results) != 1 {
					t.Fatalf("%s: %+v, %v", source, results, err)
				}
				status := results[0].Status
				if status == "skipped_up_to_date" {
					status = "restored" // another source of this test has the same content
				}
				if archive && status != want || !archive && status != "restored" {
					t.Errorf("%s, archive %t, dry run %t: %s %s, want %s", source, archive, dryRun, status, results[0].Error, want)
				}
			}
		}
	}
}

// A link that cannot be followed hides what a restore reads, also when the other folder has
// a file with that name.
func TestAPreviewRefusesALinkThatLeadsNowhere(t *testing.T) {
	setup, export, home := realFolder(t), realFolder(t), realFolder(t)
	putSource(t, filepath.Join(setup, "a.json"))
	link(t, "a.json", filepath.Join(export, "a.json"))
	results, err := RunRestore([]RestoreAction{{Type: "copy", Source: "a.json", Target: filepath.Join(home, "a.json")}},
		RestoreOptions{ManifestDir: setup, ExportRoot: export, DryRun: true}, nil)
	if err != nil || len(results) != 1 || results[0].Status != "failed" || results[0].Error == "" {
		t.Errorf("results = %+v, %v, want a failed one with an error", results, err)
	}
}
