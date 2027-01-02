// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const (
	looksFolder = "ENDSTATE_TEST_LOOKS"
	farHost     = "far.invalid"
	farLink     = "far-link"
)

// A preview does not look at a network share. The commands that only look run in a process of their own over
// one setup that names a share at each place that takes a path, and the test sees each path that the process
// gives to the system. So a new place that looks fails here by itself.
func TestNoPreviewLooksAtANetworkShare(t *testing.T) {
	folder := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestTheCommandsThatOnlyLook$", "-test.v")
	command.Env = append(os.Environ(), looksFolder+"="+folder)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	paths, ended := pathsOf(t, command)
	if !ended {
		t.Errorf("the commands failed:\n%s", output.String())
	}
	now, steps := "", 0
	for _, path := range paths {
		if step, is := strings.CutPrefix(path, filepath.Join(folder, farLink, "step")+"/"); is {
			now, steps = step, steps+1
		} else {
			t.Errorf("%s looks at %s", now, path)
		}
	}
	if steps == 0 {
		t.Error("the test does not see what the process looks at")
	}
	if t.Failed() {
		t.Log(output.String())
	}
}

// TestTheCommandsThatOnlyLook is the process that TestNoPreviewLooksAtANetworkShare watches.
func TestTheCommandsThatOnlyLook(t *testing.T) {
	folder := os.Getenv(looksFolder)
	if folder == "" {
		t.Skip("runs for TestNoPreviewLooksAtANetworkShare")
	}
	link := filepath.Join(folder, farLink)
	if err := os.Symlink("/net/"+farHost+"/share", link); err != nil {
		t.Fatal(err)
	}
	t.Run("text", func(t *testing.T) { lookAtASetup(t, link, "/net/"+farHost+"/share", "files") })
	t.Run("link", func(t *testing.T) { lookAtASetup(t, link, link, "config") })
}

func lookAtASetup(t *testing.T, link, far, kind string) {
	// step is a look that the other process has to see. It names the command that starts.
	step := func(name string) { _, _ = os.Stat(filepath.Join(link, "step", name)) }
	setup, _, home, _, _ := capturedStrategyFixture(t, capturedFixtureOptions{sibling: true})
	homeManager := map[string]any{"config": far + "/home.nix"}
	if kind == "files" {
		homeManager = map[string]any{"settings": map[string]any{"files": map[string]any{".tool": far + "/tool"}}}
	}
	homeManager["secrets"] = []map[string]any{{"name": "token", "path": far + "/token"}}
	wild := strings.Replace(far, "far", "fa?", 1)
	manual := func(id, path string) map[string]any {
		return map[string]any{"id": id, "manual": map[string]any{"verifyPath": path}}
	}
	declared := map[string]any{
		"homeManager": homeManager,
		"apps":        []any{manual("tool", far+"/tool"), manual("tools", far+"/tool *"), manual("wild", wild+"/tool")},
		"restore": []any{
			map[string]any{"type": "copy", "source": "./b", "target": far + "/b"},
			map[string]any{"type": "merge-json", "source": "./c.json", "target": far + "/c.json"},
			map[string]any{"type": "merge-ini", "source": "./d.ini", "target": far + "/d.ini"},
		},
		"verify": []any{
			map[string]any{"type": "file-exists", "path": far + "/tool"}, map[string]any{"type": "file-exists", "path": wild + "/tool"},
			map[string]any{"type": "command-exists", "command": far + "/tool"},
		},
	}
	declareInManifest(t, setup, declared)
	// Only a setup without captured settings can name the source of an entry outside its folder.
	written := filepath.Join(t.TempDir(), "written.jsonc")
	putFile(t, written, `{"version":1,"name":"written"}`)
	declared["restore"] = append(declared["restore"].([]any),
		map[string]any{"type": "copy", "source": far + "/a", "target": filepath.Join(home, "a")},
		map[string]any{"type": "merge-json", "source": far + "/e.json", "target": filepath.Join(home, "e.json")})
	declareInManifest(t, written, declared)
	including := filepath.Join(filepath.Dir(setup), "including.jsonc")
	putFile(t, including, `{"version":1,"name":"including","includes":["`+far+`/part.jsonc"],"apps":[]}`)
	save := filepath.Join(t.TempDir(), "save.endstate")
	zipOf(t, save, setup)

	for name, run := range map[string]func(path string) *envelope.Error{
		"plan": func(path string) *envelope.Error { _, err := RunPlan(PlanFlags{Manifest: path}); return err },
		"plan with the rows that are left out": func(path string) *envelope.Error {
			_, err := RunPlan(PlanFlags{Manifest: path, Only: "tool", ShowLeftOut: true})
			return err
		},
		"apply": func(path string) *envelope.Error {
			_, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, NoBootstrap: true})
			return err
		},
		"apply with the rows that are left out": func(path string) *envelope.Error {
			_, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, NoBootstrap: true, Only: "tool", ShowLeftOut: true})
			return err
		},
		"rebuild": func(path string) *envelope.Error {
			_, err := RunRebuild(RebuildFlags{From: path, DryRun: true, NoBootstrap: true})
			return err
		},
		"restore": func(path string) *envelope.Error {
			_, err := RunRestore(RestoreFlags{Manifest: path, DryRun: true, EnableRestore: true})
			return err
		},
		"profile inspect": func(path string) *envelope.Error {
			_, err := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}})
			return err
		},
		"export": func(path string) *envelope.Error {
			_, err := RunExport(ExportFlags{Manifest: path, DryRun: true})
			return err
		},
	} {
		step(name)
		for _, path := range []string{setup, written} {
			if err := run(path); err != nil {
				t.Errorf("%s of %s: %+v", name, filepath.Base(path), err)
			}
		}
		_ = run(including) // a command may refuse the include
	}

	profiles := t.TempDir()
	putFile(t, filepath.Join(profiles, "work", "manifest.jsonc"), `{"version":1,"name":"work","apps":[],"includes":["`+far+`/part.jsonc"]}`)
	for _, name := range []string{"work/metadata.json", "work.meta.json", "other.jsonc"} {
		if err := os.Symlink(far+"/"+filepath.Base(name), filepath.Join(profiles, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	step("profile list")
	if _, err := runProfileListFromDir(profiles); err != nil {
		t.Error(err)
	}
	// verify looks for an app that came by hand, so here it has only the checks of the setup.
	checks := filepath.Join(t.TempDir(), "checks.jsonc")
	putFile(t, checks, `{"version":1,"name":"checks","apps":[]}`)
	declareInManifest(t, checks, map[string]any{"verify": declared["verify"]})
	step("verify")
	if _, err := RunVerify(VerifyFlags{Manifest: checks, NoRestore: true}); err != nil {
		t.Error(err)
	}
	step("validate-export")
	_, _ = RunValidateExport(ValidateExportFlags{Manifest: written, Export: t.TempDir()})
	step("rollback")
	_, _ = RunRollback(RollbackFlags{DryRun: true, EnableRestore: true})
	step("saves")
	_, _ = RunSaves(SavesFlags{Subcommand: "list"})
	step("the check of a new save")
	_ = checkSave(save)
}

// zipOf makes a save that holds only the manifest.
func zipOf(t *testing.T, save, setup string) {
	t.Helper()
	text, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	var packed bytes.Buffer
	archive := zip.NewWriter(&packed)
	entry, err := archive.Create(manifest.BundleManifestEntry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write(text); err == nil {
		err = archive.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, save, packed.String())
}

// pathCalls are the calls that look at a path: where the path stands among the arguments, and whether the
// call then follows a link in the last name of the path.
var pathCalls = map[uint64]struct {
	path    int
	follows func(arguments []uint64) bool
}{
	unix.SYS_NEWFSTATAT: {1, unlessFlag(3, unix.AT_SYMLINK_NOFOLLOW)}, unix.SYS_STATX: {1, unlessFlag(2, unix.AT_SYMLINK_NOFOLLOW)},
	unix.SYS_OPENAT: {1, unlessFlag(2, unix.O_NOFOLLOW)}, unix.SYS_OPENAT2: {1, always}, unix.SYS_OPEN: {0, unlessFlag(1, unix.O_NOFOLLOW)},
	unix.SYS_READLINKAT: {1, never}, unix.SYS_READLINK: {0, never}, unix.SYS_LSTAT: {0, never}, unix.SYS_STAT: {0, always},
	unix.SYS_ACCESS: {0, always}, unix.SYS_FACCESSAT: {1, always}, unix.SYS_FACCESSAT2: {1, always}, unix.SYS_STATFS: {0, always},
	unix.SYS_CHDIR: {0, always}, unix.SYS_EXECVE: {0, always}, unix.SYS_GETXATTR: {0, always}, unix.SYS_LGETXATTR: {0, never},
}

func always([]uint64) bool { return true }
func never([]uint64) bool  { return false }
func unlessFlag(argument int, flag uint64) func([]uint64) bool {
	return func(arguments []uint64) bool { return arguments[argument]&flag == 0 }
}

// pathsOf runs command and gives each path behind farLink or below /net that it or a process of it gives to
// the system, and whether it ended well.
func pathsOf(t *testing.T, command *exec.Cmd) (paths []string, ended bool) {
	t.Helper()
	runtime.LockOSThread() // one thread follows the process
	defer runtime.UnlockOSThread()
	output, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	said := command.Stdout.(*bytes.Buffer)
	command.Stdout, command.Stderr = output, output // no thread of this process has to read it
	command.SysProcAttr = &syscall.SysProcAttr{Ptrace: true, Setpgid: true}
	if err := command.Start(); err != nil {
		t.Skipf("the system lets no process follow another one: %v", err)
	}
	first := command.Process.Pid
	var status unix.WaitStatus
	if _, err := unix.Wait4(first, &status, 0, nil); err != nil {
		t.Fatal(err)
	}
	const follow = unix.PTRACE_O_TRACESYSGOOD | unix.PTRACE_O_TRACECLONE | unix.PTRACE_O_TRACEFORK | unix.PTRACE_O_TRACEVFORK | unix.PTRACE_O_TRACEEXEC | unix.PTRACE_O_EXITKILL
	if err := unix.PtraceSetOptions(first, follow); err != nil {
		t.Fatal(err)
	}
	if err := unix.PtraceSyscall(first, 0); err != nil {
		t.Fatal(err)
	}
	for {
		// Each process of command is in its group.
		thread, err := unix.Wait4(-first, &status, unix.WALL, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			break // none is left
		}
		if status.Exited() || status.Signaled() {
			if thread == first {
				ended = status.Exited() && status.ExitStatus() == 0
			}
			continue
		}
		signal := 0
		switch stop := status.StopSignal(); {
		case stop == unix.SIGTRAP|0x80:
			if path := pathOfCall(thread); strings.Contains(path, "/net/") || strings.Contains(path, "/"+farLink+"/") {
				paths = append(paths, path)
			}
		case stop == unix.SIGTRAP, stop == unix.SIGSTOP:
		default:
			signal = int(stop)
		}
		_ = unix.PtraceSyscall(thread, signal)
	}
	_ = command.Process.Release()
	text, _ := os.ReadFile(output.Name())
	said.Write(text)
	return paths, ended
}

// pathOfCall gives the path that thread gives to the system now, with a "/" after it when the system
// follows a link there, or "" at the end of a call and for one that takes no path.
func pathOfCall(thread int) string {
	var call [88]byte // struct ptrace_syscall_info: the kind, the number at 24 and six arguments
	_, _, failed := unix.Syscall6(unix.SYS_PTRACE, unix.PTRACE_GET_SYSCALL_INFO, uintptr(thread), uintptr(len(call)), uintptr(unsafe.Pointer(&call)), 0, 0)
	if failed != 0 || call[0] != unix.PTRACE_SYSCALL_INFO_ENTRY {
		return ""
	}
	known, looks := pathCalls[binary.LittleEndian.Uint64(call[24:])]
	if !looks {
		return ""
	}
	arguments := make([]uint64, 6)
	for i := range arguments {
		arguments[i] = binary.LittleEndian.Uint64(call[32+8*i:])
	}
	var path []byte
	for len(path) < unix.PathMax {
		word := make([]byte, 8)
		if _, err := unix.PtracePeekData(thread, uintptr(arguments[known.path])+uintptr(len(path)), word); err != nil {
			break
		}
		if end := bytes.IndexByte(word, 0); end >= 0 {
			path = append(path, word[:end]...)
			break
		}
		path = append(path, word...)
	}
	if text := string(path); !known.follows(arguments) || filepath.Base(text) != farLink {
		return text
	}
	return fmt.Sprintf("%s/", path)
}
