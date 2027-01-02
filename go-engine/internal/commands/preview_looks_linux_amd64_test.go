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
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

const (
	looksFolder = "ENDSTATE_TEST_LOOKS"
	farHost     = "far.invalid"
	farLink     = "far-link"
	// looksLimit is far more than the commands need. Then the test ends them and fails.
	looksLimit = 4 * time.Minute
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
	paths, err := pathsOf(t, command, looksLimit)
	if err != nil {
		t.Errorf("the commands failed: %v\n%s", err, output.String())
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
	for name, text := range map[string]string{"loop": "loop", "near/c.json": "", "near/home.nix": "", "near/a": "", "near/e.json": ""} {
		if text == "" {
			putFile(t, filepath.Join(folder, filepath.FromSlash(name)), "{}")
		} else if err := os.Symlink(text, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	step("a program in a session of its own", link)
	program := exec.Command("/bin/sh", "-c", ":")
	program.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := program.Run(); err != nil {
		t.Fatal(err)
	}
	t.Run("text", func(t *testing.T) { lookAtASetup(t, link, "/net/"+farHost+"/share", "files") })
	t.Run("link", func(t *testing.T) { lookAtASetup(t, link, link, "config") })
	// Without the way back in its text, each of these paths stays on this computer.
	t.Run("back", func(t *testing.T) { lookAtASetup(t, link, "/proc/self/cwd/"+farLink+"/../near", "config") })
	t.Run("computer", func(t *testing.T) { lookWithoutASetup(t, link) })
}

// step is a look that the other process has to see. It names the command that starts.
func step(name, link string) { _, _ = os.Stat(filepath.Join(link, "step", name)) }

func lookAtASetup(t *testing.T, link, far, kind string) {
	step := func(name string) { step(t.Name()+" "+name, link) }
	setup, _, home, _, _ := capturedStrategyFixture(t, capturedFixtureOptions{sibling: true})
	t.Chdir(filepath.Dir(link))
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
		"apps": []any{manual("tool", far+"/tool"), manual("tools", far+"/tool *"), manual("wild", wild+"/tool"),
			manual("loop", far+"/*/../../loop/tool"), manual("relative", filepath.Base(link)+"/../near/tool")},
		"restore": []any{
			map[string]any{"type": "copy", "source": "./b", "target": far + "/b"},
			map[string]any{"type": "merge-json", "source": "./c.json", "target": far + "/c.json"},
			map[string]any{"type": "merge-ini", "source": "./d.ini", "target": far + "/d.ini"},
		},
		"verify": []any{
			map[string]any{"type": "file-exists", "path": far + "/tool"}, map[string]any{"type": "file-exists", "path": wild + "/tool"},
			map[string]any{"type": "file-exists", "path": far + "/*/../../loop/tool"},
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
		"plan for another computer": func(path string) *envelope.Error {
			seen := loadPlacementCatalogFn
			defer func() { loadPlacementCatalogFn = seen }()
			loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
				return map[string]*modules.Module{"apps.other": {ID: "apps.other"}}, nil
			}
			for _, system := range []string{"windows", "darwin", "linux"} {
				if _, err := RunPlan(PlanFlags{Manifest: path, Target: system}); err != nil {
					return err
				}
			}
			return nil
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
		"profile validate": func(path string) *envelope.Error {
			_, err := RunProfile(ProfileFlags{Subcommand: "validate", Args: []string{path}})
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
	for _, name := range []string{"work/metadata.json", "work.meta.json", "other.meta.json"} {
		if err := os.Symlink(far+"/"+filepath.Base(name), filepath.Join(profiles, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	putFile(t, filepath.Join(profiles, "other.jsonc"), `{"version":1,"name":"other","apps":[]}`)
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
	step("the check of a new save")
	_ = checkSave(save)

	// The restore of a setup left its entry on the share out.
	root := t.TempDir()
	results := []restore.RestoreResult{{Source: far + "/a", Target: far + "/b", Status: "skipped_missing_source", RestoreType: "copy"}}
	if err := restore.WriteJournal(filepath.Join(root, "logs"), "restore-1", written, filepath.Dir(written), "", results); err != nil {
		t.Fatal(err)
	}
	seenRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return root }
	step("revert")
	_, err := RunRevert(RevertFlags{DryRun: true})
	resolveRepoRootFn = seenRoot
	if err != nil {
		t.Errorf("%+v", err)
	}
	withLinuxCapture(t, nil, fakeHostPackages{manager: distro.APT})
	step("scan")
	for _, path := range []string{setup, written} {
		if _, err := RunScan(ScanFlags{Manifest: path, Icons: true}); err != nil {
			t.Errorf("scan of %s: %+v", filepath.Base(path), err)
		}
	}
}

// lookWithoutASetup runs the commands that take no setup.
func lookWithoutASetup(t *testing.T, link string) {
	t.Setenv("HOME", t.TempDir())
	step("saves", link)
	_, _ = RunSaves(SavesFlags{Subcommand: "list"})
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

// pathCall says where the paths stand among the arguments of a call, whether the folder of a relative one stands
// before it, and whether the call follows a link in the last name of a path.
type pathCall struct {
	paths   []int
	at      bool
	follows func(arguments []uint64) bool
}

var (
	followsLast = pathCall{[]int{0}, false, always}
	keepsLast   = pathCall{[]int{0}, false, never}
	bothKept    = pathCall{[]int{0, 1}, false, never}
	atKept      = pathCall{[]int{1}, true, never}
	atFollowed  = pathCall{[]int{1}, true, always}
)

// pathCalls are the calls that look at a path or change what is there.
var pathCalls = map[uint64]pathCall{
	unix.SYS_NEWFSTATAT: {[]int{1}, true, unlessFlag(3, unix.AT_SYMLINK_NOFOLLOW)}, unix.SYS_STATX: {[]int{1}, true, unlessFlag(2, unix.AT_SYMLINK_NOFOLLOW)},
	unix.SYS_OPENAT: {[]int{1}, true, unlessFlag(2, unix.O_NOFOLLOW)}, unix.SYS_OPEN: {[]int{0}, false, unlessFlag(1, unix.O_NOFOLLOW)},
	unix.SYS_OPENAT2: atFollowed, unix.SYS_CREAT: followsLast, unix.SYS_TRUNCATE: followsLast,
	unix.SYS_READLINKAT: atKept, unix.SYS_READLINK: keepsLast, unix.SYS_LSTAT: keepsLast, unix.SYS_STAT: followsLast, unix.SYS_STATFS: followsLast,
	unix.SYS_ACCESS: followsLast, unix.SYS_FACCESSAT: atFollowed, unix.SYS_FACCESSAT2: atFollowed,
	unix.SYS_CHDIR: followsLast, unix.SYS_EXECVE: followsLast, unix.SYS_EXECVEAT: atFollowed,
	unix.SYS_GETXATTR: followsLast, unix.SYS_LGETXATTR: keepsLast, unix.SYS_LISTXATTR: followsLast, unix.SYS_LLISTXATTR: keepsLast,
	unix.SYS_MKDIR: keepsLast, unix.SYS_MKDIRAT: atKept, unix.SYS_MKNOD: keepsLast, unix.SYS_MKNODAT: atKept,
	unix.SYS_RMDIR: keepsLast, unix.SYS_UNLINK: keepsLast, unix.SYS_UNLINKAT: atKept,
	unix.SYS_RENAME: bothKept, unix.SYS_LINK: bothKept,
	unix.SYS_RENAMEAT: {[]int{1, 3}, true, never}, unix.SYS_RENAMEAT2: {[]int{1, 3}, true, never}, unix.SYS_LINKAT: {[]int{1, 3}, true, never},
	unix.SYS_SYMLINK: {[]int{1}, false, never}, unix.SYS_SYMLINKAT: {[]int{2}, true, never}, // the text of the link is no look
	unix.SYS_CHMOD: followsLast, unix.SYS_FCHMODAT: atFollowed, unix.SYS_CHOWN: followsLast, unix.SYS_LCHOWN: keepsLast,
	unix.SYS_FCHOWNAT: {[]int{1}, true, unlessFlag(4, unix.AT_SYMLINK_NOFOLLOW)}, unix.SYS_UTIMENSAT: {[]int{1}, true, unlessFlag(3, unix.AT_SYMLINK_NOFOLLOW)},
	unix.SYS_INOTIFY_ADD_WATCH: {[]int{1}, false, always},
}

func always([]uint64) bool { return true }
func never([]uint64) bool  { return false }
func unlessFlag(argument int, flag uint64) func([]uint64) bool {
	return func(arguments []uint64) bool { return arguments[argument]&flag == 0 }
}

// pathsOf runs command and gives each path to a network share that it or a process of it gives to the system,
// and an error when it did not end well. After limit it ends them all.
func pathsOf(t *testing.T, command *exec.Cmd, limit time.Duration) (paths []string, failure error) {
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
	command.SysProcAttr = &syscall.SysProcAttr{Ptrace: true}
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
	var lock sync.Mutex
	running, late := map[int]bool{first: true}, false
	timer := time.AfterFunc(limit, func() {
		lock.Lock()
		defer lock.Unlock()
		late = true
		for thread := range running {
			_ = unix.Kill(thread, unix.SIGKILL)
		}
	})
	defer timer.Stop()
	if err := unix.PtraceSyscall(first, 0); err != nil {
		t.Fatal(err)
	}
	for {
		// A process of command can have a group and a session of its own. This thread follows them all, and no
		// process of another test.
		thread, err := unix.Wait4(-1, &status, unix.WALL|unix.WNOTHREAD, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			break // none is left
		}
		lock.Lock()
		if running[thread] = true; status.Exited() || status.Signaled() {
			delete(running, thread)
		} else if late {
			_ = unix.Kill(thread, unix.SIGKILL)
		}
		lock.Unlock()
		if status.Exited() || status.Signaled() {
			if thread == first && (status.Signaled() || status.ExitStatus() != 0) {
				failure = fmt.Errorf("it ended with the status %#x", int(status))
			}
			continue
		}
		signal := 0
		switch stop := status.StopSignal(); {
		case stop == unix.SIGTRAP|0x80:
			paths = append(paths, farPathsOfCall(thread)...)
		case stop == unix.SIGTRAP, stop == unix.SIGSTOP:
		default:
			signal = int(stop)
		}
		_ = unix.PtraceSyscall(thread, signal)
	}
	_ = command.Process.Release()
	if late {
		failure = fmt.Errorf("it, or a program that it started, still ran after %s", limit)
	}
	text, _ := os.ReadFile(output.Name())
	said.Write(text)
	return paths, failure
}

// farPathsOfCall gives the paths to a network share that thread gives to the system now. It gives none at the
// end of a call.
func farPathsOfCall(thread int) (far []string) {
	var call [88]byte // struct ptrace_syscall_info: the kind, the number at 24 and six arguments
	_, _, failed := unix.Syscall6(unix.SYS_PTRACE, unix.PTRACE_GET_SYSCALL_INFO, uintptr(thread), uintptr(len(call)), uintptr(unsafe.Pointer(&call)), 0, 0)
	if failed != 0 || call[0] != unix.PTRACE_SYSCALL_INFO_ENTRY {
		return nil
	}
	known, looks := pathCalls[binary.LittleEndian.Uint64(call[24:])]
	if !looks {
		return nil
	}
	arguments := make([]uint64, 6)
	for i := range arguments {
		arguments[i] = binary.LittleEndian.Uint64(call[32+8*i:])
	}
	for _, argument := range known.paths {
		path := textAt(thread, uintptr(arguments[argument]))
		if path == "" {
			continue
		}
		if path[0] != '/' {
			folder := fmt.Sprintf("/proc/%d/cwd", thread)
			if known.at && int32(arguments[argument-1]) != unix.AT_FDCWD {
				folder = fmt.Sprintf("/proc/%d/fd/%d", thread, int32(arguments[argument-1]))
			}
			base, err := os.Readlink(folder)
			if err != nil {
				continue // the system does not find it either
			}
			path = base + "/" + path
		}
		if reachesShare(path, thread, known.follows(arguments)) {
			far = append(far, path)
		}
	}
	return far
}

func textAt(thread int, address uintptr) string {
	var text []byte
	for len(text) < unix.PathMax {
		word := make([]byte, 8)
		if _, err := unix.PtracePeekData(thread, address+uintptr(len(text)), word); err != nil {
			break
		}
		if end := bytes.IndexByte(word, 0); end >= 0 {
			return string(append(text, word[:end]...))
		}
		text = append(text, word...)
	}
	return string(text)
}

// reachesShare walks path name by name as the system does for thread, and says whether it comes to /net. That
// folder itself counts: it is missing on most computers, and a look behind it stops there. last says that the
// system follows a link in the last name.
func reachesShare(path string, thread int, last bool) bool {
	place, names := "/", strings.Split(path, "/")
	for links := 0; len(names) > 0 && links < 40; {
		name := names[0]
		names = names[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			place = filepath.Dir(place)
			continue
		}
		place = filepath.Join(place, name)
		switch {
		case place == "/net":
			return true
		case place == "/proc/self":
			place = "/proc/" + strconv.Itoa(thread)
			continue
		case len(names) == 0 && !last:
			return false
		}
		text, err := os.Readlink(place)
		if err != nil {
			continue // no link
		}
		if links++; text != "" && text[0] == '/' {
			place = "/"
		} else {
			place = filepath.Dir(place)
		}
		names = slices.Concat(strings.Split(text, "/"), names)
	}
	return false
}

// Each way to write a path to a share counts as a look at it, and a program that does not end is ended.
func TestTheWatchOfTheCommandsSeesEachLook(t *testing.T) {
	for script, want := range map[string]bool{
		"cat far-link/a": true, "cat far-link/../a": true, "cat /proc/self/cwd/far-link/a": true, "mkdir far-link/a": true, "rm -f far-link/a": true,
		"ls /net": true, "cat twice": true, "setsid cat far-link/a": true, "readlink far-link": false, "cat a": false, "ln -s /net/a new": false,
	} {
		t.Run(script, func(t *testing.T) {
			paths, err := pathsOf(t, shellBesideFarLink(t, script+"; exit 0"), time.Minute)
			if err != nil || (len(paths) > 0) != want {
				t.Errorf("looks at %q, %v; want a look: %v", paths, err, want)
			}
		})
	}
	started := time.Now()
	if _, err := pathsOf(t, shellBesideFarLink(t, "setsid sleep 60 &"), time.Second); err == nil || time.Since(started) > 30*time.Second {
		t.Errorf("a program that goes on gives %v after %s", err, time.Since(started))
	}
}

func shellBesideFarLink(t *testing.T, script string) *exec.Cmd {
	t.Helper()
	command := exec.Command("/bin/sh", "-c", script)
	command.Dir, command.Stdout = t.TempDir(), &bytes.Buffer{}
	for name, text := range map[string]string{farLink: "/net/" + farHost + "/share", "twice": farLink} {
		if err := os.Symlink(text, filepath.Join(command.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return command
}
