// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk

package personalfiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// ntfs-3g is the driver outside of the system, through FUSE.
var realFileSystems = []string{"exfat", "vfat", "ntfs3", "ntfs-3g", "ext4", "btrfs", "xfs", "f2fs"}

// homeFileSystems are the ones to which a restore brings files. It refuses a file system without
// hard links.
var homeFileSystems = []string{"ntfs3", "ntfs-3g", "ext4", "btrfs"}

func systemVersion() string {
	out, err := exec.Command("uname", "-sr").Output()
	if err != nil {
		return err.Error()
	}
	return strings.TrimSpace(string(out))
}

func flushVolume(folder string) error { return durable.SyncVolume(folder) }

// pulledDisk is a disk that is a file, behind a loop device.
type pulledDisk struct {
	t                        testing.TB
	path                     string
	fileSystem, image, block string
	driver                   string
}

func (d *pulledDisk) run(name string, arguments ...string) string {
	d.t.Helper()
	out, err := exec.Command(name, arguments...).CombinedOutput()
	if err != nil {
		d.t.Fatalf("%s %s: %v\n%s", name, strings.Join(arguments, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newPulledDisk(t testing.TB, fileSystem string) *pulledDisk {
	folder := t.TempDir()
	d := &pulledDisk{t: t, path: filepath.Join(folder, "disk"), image: filepath.Join(folder, "image"), fileSystem: fileSystem}
	must(t, os.Mkdir(d.path, 0o755))
	must(t, os.WriteFile(d.image, nil, 0o600))
	must(t, os.Truncate(d.image, 320<<20)) // xfs takes no smaller one
	switch fileSystem {
	case "exfat":
		d.run("mkfs.exfat", d.image)
	case "vfat":
		d.run("mkfs.vfat", "-F", "32", d.image)
	case "ntfs3", "ntfs-3g":
		d.run("mkfs.ntfs", "--fast", "--force", d.image)
	default:
		d.run("mkfs."+fileSystem, "-q", d.image)
	}
	d.attach()
	t.Cleanup(d.away)
	return d
}

func (d *pulledDisk) attach() {
	d.block = d.run("losetup", "--find", "--show", d.image)
	options := "rw"
	switch d.fileSystem {
	case "ntfs3":
		options = "rw,force" // a pulled disk has the mark of one that was not taken out
	case "xfs":
		options = "rw,nouuid" // the disk from before the cut can still be there
	}
	d.run("mount", "-t", d.fileSystem, "-o", options, d.block, d.path)
}

// eject takes the disk out as a person should.
func (d *pulledDisk) eject() {
	d.run("umount", d.path)
	d.run("losetup", "--detach", d.block)
}

// remember keeps the disk as it is at this moment. What the system did not write to the device
// until now is not in the copy of the image.
func (d *pulledDisk) remember() {
	d.driver = d.run("findmnt", "--noheadings", "--output", "FSTYPE", d.path)
	d.run("cp", "--sparse=always", d.image, d.image+" after")
}

// replace takes the disk away, and connects the one that remember kept.
func (d *pulledDisk) replace() string {
	d.away()
	must(d.t, os.Rename(d.image+" after", d.image))
	d.attach()
	return "a copy of the device at that moment (driver " + d.driver + ")"
}

// away also works while the engine still holds a file open.
func (d *pulledDisk) away() {
	if exec.Command("umount", d.path).Run() != nil {
		d.run("umount", "--lazy", d.path)
	}
	d.run("losetup", "--detach", d.block)
}
