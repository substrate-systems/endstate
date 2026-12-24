// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk

package personalfiles

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"golang.org/x/sys/windows"
)

var realFileSystems = []string{"exfat", "fat32", "ntfs"}
var homeFileSystems = realFileSystems // a restore needs no hard links on Windows

func systemVersion() string {
	major, minor, build := windows.RtlGetNtVersionNumbers()
	return fmt.Sprintf("Windows %d.%d, build %d", major, minor, build)
}

const pulledLetter = "R"

// flushVolume needs the rights of an administrator; the engine does not have them.
func flushVolume(string) error {
	name, err := windows.UTF16PtrFromString(`\\.\` + pulledLetter + `:`)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	return windows.FlushFileBuffers(handle)
}

// asPerson runs fn without the rights of an administrator, as the engine runs for a person.
func asPerson(t *testing.T, fn func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var own, person windows.Token
	must(t, windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &own))
	defer own.Close()
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	must(t, err)
	disabled := windows.SIDAndAttributes{Sid: administrators}
	const withoutPrivileges = 1 // DISABLE_MAX_PRIVILEGE
	system := windows.NewLazySystemDLL("advapi32.dll")
	if ok, _, err := system.NewProc("CreateRestrictedToken").Call(uintptr(own), withoutPrivileges, 1, uintptr(unsafe.Pointer(&disabled)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&person))); ok == 0 {
		t.Fatal(err)
	}
	defer person.Close()
	if ok, _, err := system.NewProc("ImpersonateLoggedOnUser").Call(uintptr(person)); ok == 0 {
		t.Fatal(err)
	}
	defer func() { must(t, windows.RevertToSelf()) }()
	fn()
}

// A person who is no administrator gets to "complete" too. The volume by its letter is only
// written down: Windows documents its flush for administrators, and the engine does not use it.
func TestAPersonWithoutRights(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		w, disk := diskWorld(t, fileSystem)
		w.manyFiles()
		var volume, top, system error
		var result *CopyResult
		asPerson(t, func() {
			probe := filepath.Join(os.Getenv("SystemRoot"), "endstate-probe.txt")
			if system = os.WriteFile(probe, nil, 0o644); system == nil {
				_ = os.Remove(probe)
			}
			volume, top = flushVolume(disk.path), durable.SyncVolume(disk.path)
			result = w.copy()
		})
		how := disk.cut()
		broken := w.brokenOnDisk()
		t.Logf("PROOF %s, without rights: the volume by its letter: %v; by the engine: %v; %s, warnings %v, %d files are not there after %s",
			fileSystem, volume, top, result.State, result.Warnings, len(broken), how)
		if !os.IsPermission(system) {
			t.Errorf("this person can write to the folder of Windows: %v", system)
		}
		if result.State != StateComplete || len(broken) > 0 {
			t.Errorf("%+v, not on the disk: %v", result, broken)
		}
	})
}

// pulledDisk is a virtual disk in a file.
type pulledDisk struct {
	t      testing.TB
	path   string
	image  string
	copied error // why there is no copy of the disk
}

func (d *pulledDisk) diskpart(lines ...string) {
	d.t.Helper()
	script := filepath.Join(d.t.TempDir(), "script.txt")
	must(d.t, os.WriteFile(script, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o644))
	if out, err := exec.Command("diskpart", "/s", script).CombinedOutput(); err != nil {
		d.t.Fatalf("diskpart %q: %v\n%s", lines, err, out)
	}
}

func (d *pulledDisk) chosen() string { return `select vdisk file="` + d.image + `"` }

func newPulledDisk(t testing.TB, fileSystem string) *pulledDisk {
	folder, err := filepath.EvalSymlinks(t.TempDir()) // diskpart does not find a disk again by a short name
	must(t, err)
	d := &pulledDisk{t: t, path: pulledLetter + `:\`, image: filepath.Join(folder, "disk.vhd")}
	d.diskpart(`create vdisk file="`+d.image+`" maximum=256 type=fixed`, d.chosen(), "attach vdisk",
		"create partition primary", "format fs="+fileSystem+" quick", "assign letter="+pulledLetter)
	d.wait()
	t.Cleanup(d.eject)
	return d
}

func (d *pulledDisk) attach() {
	d.diskpart(d.chosen(), "attach vdisk")
	d.diskpart(d.chosen(), "select partition 1", "assign letter="+pulledLetter)
	d.wait()
}

func (d *pulledDisk) wait() {
	for range 100 {
		if _, err := os.ReadDir(d.path); err == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	d.t.Fatal("the disk did not come")
}

func (d *pulledDisk) eject() { d.diskpart(d.chosen(), "detach vdisk") }

// remember keeps the disk as it is at this moment. A copy of the file behind it has only what
// Windows wrote to the disk until now. When Windows does not let the test read that file, the disk
// is only detached, and it is not known what Windows writes while it does so.
func (d *pulledDisk) remember() { d.copied = copyOpenFile(d.image, d.image+".after.vhd") }

// replace takes the disk away, and connects the one that remember kept.
func (d *pulledDisk) replace() string {
	after := d.image + ".after.vhd"
	d.eject()
	how := "a copy of the disk at that moment"
	if d.copied == nil {
		must(d.t, os.Remove(d.image))
		must(d.t, os.Rename(after, d.image))
	} else {
		_ = os.Remove(after)
		how = "a detached disk (no copy: " + d.copied.Error() + ")"
	}
	d.attach()
	return how
}

func copyOpenFile(from, to string) error {
	name, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	in := os.NewFile(uintptr(handle), from)
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closing := out.Close(); err == nil {
		err = closing
	}
	return err
}
