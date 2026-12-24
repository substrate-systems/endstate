// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk

package personalfiles

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

var realFileSystems = []string{"exfat", "fat32", "ntfs"}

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

// pulledDisk is a virtual disk in a file.
type pulledDisk struct {
	t     testing.TB
	path  string
	image string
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

// cut takes the disk away at this moment. A copy of the file behind it has only what Windows
// wrote to the disk until now. When Windows does not let the test read that file, the disk is
// only detached, and it is not known what Windows writes while it does so.
func (d *pulledDisk) cut() string {
	after := d.image + ".after.vhd"
	copied := copyOpenFile(d.image, after)
	d.eject()
	how := "a copy of the disk at that moment"
	if copied == nil {
		must(d.t, os.Remove(d.image))
		must(d.t, os.Rename(after, d.image))
	} else {
		_ = os.Remove(after)
		how = "a detached disk (no copy: " + copied.Error() + ")"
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
