// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (w *world) find(c *Computer, folder string) *PlacesResult {
	w.t.Helper()
	result, err := c.FindPlaces(context.Background(), folder)
	must(w.t, err)
	return result
}

func TestTheProposedDisk(t *testing.T) {
	all := []string{"windows", "linux", "darwin"}
	disk := func(path string, free int64) DiskReport {
		return DiskReport{Disk: Disk{Path: path, Connection: ConnectionExternal, FreeBytes: free, Writable: true, ReadableBy: all}}
	}
	large, stick, earlier := disk("large", 412), disk("stick", 20), disk("earlier", 1)
	earlier.EarlierCopy = true
	internal, linux, full, locked, system, cloud := disk("internal", 999), disk("linux", 999), disk("full", 0), disk("locked", 999), disk("system", 999), disk("cloud", 999)
	internal.Connection, cloud.Connection, linux.ReadableBy, locked.Writable, system.system = ConnectionInternal, ConnectionCloud, []string{"linux"}, false, true
	leftovers := disk("leftovers", 10)
	leftovers.RoomBytes = 80
	for want, disks := range map[string][]DiskReport{
		"large":     {stick, large, full, internal, linux, locked, system, cloud},
		"earlier":   {large, earlier, stick},
		"":          {stick, full, internal, linux, locked, system, cloud},
		"leftovers": {stick, leftovers},
	} {
		if got := bestDisk(disks, 78); got != want {
			t.Errorf("proposed %q, want %q", got, want)
		}
	}
	if got := bestDisk(nil, 0); got != "" {
		t.Errorf("proposed %q without a disk", got)
	}
}

func TestTheCopiesOnADisk(t *testing.T) {
	w := newWorld(t)
	if found := w.find(w.new, ""); found.Proposed != w.disk || found.Disks[1].CopiesState != "none" || len(found.Disks[1].Copies) != 0 {
		t.Errorf("an empty disk = %+v", found)
	}
	w.copied(map[string]string{"Documents/a.txt": "12", "Pictures/b.jpg": "123"})
	ben := w.computer("ben", "Old laptop", "Ben")
	w.write(ben, "Documents/c.txt", "1")
	ben.now = func() time.Time { return testTime.AddDate(0, 0, 1) }
	_, err := w.tryCopy(ben)
	must(t, err)
	w.copy(only("pictures"))

	found := w.find(w.new, "")
	copies := found.Disks[1].Copies
	if found.Disks[1].CopiesState != "ok" || len(copies) != 2 || found.Disks[1].EarlierCopy {
		t.Fatalf("disk = %+v", found.Disks[1])
	}
	newest, other := copies[0], copies[1]
	if newest.Account != "Ben" || newest.Folder != "Old laptop (2)" || newest.Chosen.Files != 1 || newest.Check != checkPassed {
		t.Errorf("newest = %+v", newest)
	}
	if other.Account != "Anna" || other.Runs != 2 || other.Chosen.Files != 1 || other.Offered.Files != 2 || other.Offered.Bytes != 5 || other.ThisComputer {
		t.Errorf("other = %+v", other)
	}
	old := w.find(w.old, "")
	if !old.Disks[1].EarlierCopy || !old.Disks[1].Copies[1].ThisComputer || old.Disks[1].Copies[0].ThisComputer {
		t.Errorf("on the old computer = %+v", old.Disks[1])
	}
	// What a stopped run left counts as room.
	run := old.Disks[1].Copies[1].RunID
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", temporaryName(run, 1)), "12345678")
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", temporaryName(strings.Repeat("a", 32), 1)), "12345678")
	if d := w.find(w.old, "").Disks[1]; d.RoomBytes != d.FreeBytes+8 {
		t.Errorf("room = %d with %d free", d.RoomBytes, d.FreeBytes)
	}

	renamed := filepath.Join(w.disk, "Backup December")
	must(t, os.Rename(filepath.Join(w.disk, diskFolder), renamed))
	if found := w.find(w.new, ""); found.Disks[1].CopiesState != "none" {
		t.Errorf("a renamed folder = %+v", found.Disks[1])
	}
	if found := w.find(w.new, renamed); len(found.Chosen) != 2 {
		t.Errorf("chosen = %+v", found.Chosen)
	}
	if found := w.find(w.new, filepath.Join(renamed, "Old laptop")); len(found.Chosen) != 1 || found.Chosen[0].Account != "Anna" {
		t.Errorf("chosen = %+v", found.Chosen)
	}
	if _, err := w.new.FindPlaces(context.Background(), "not/absolute"); !errors.Is(err, ErrNoCopy) {
		t.Errorf("err = %v", err)
	}
	must(t, os.RemoveAll(w.disk))
	if found := w.find(w.new, ""); found.Proposed != "" || len(found.Disks) != 1 {
		t.Errorf("without a disk = %+v", found)
	}
}

// A look at the places needs the first and the last line of a list. What lies between them
// can be as long as a hostile disk likes. Here the entries are gone: who counts them, gets none.
func TestThePlacesReadNoWholeList(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "12", "Pictures/b.jpg": "123"})
	list := filepath.Join(w.folder(), listName(1))
	content, err := os.ReadFile(list)
	must(t, err)
	lines := bytes.SplitAfter(content, []byte("\n"))
	first, last := lines[0], lines[len(lines)-2]
	const between = 1 << 20
	file, err := os.OpenFile(list, os.O_WRONLY|os.O_TRUNC, 0)
	must(t, err)
	_, err = file.Write(first)
	must(t, err)
	_, err = file.WriteAt(append([]byte("\n"), last...), between) // a hole, which takes no room
	must(t, errors.Join(err, file.Close()))
	one := w.find(w.new, "").Disks[1].Copies[0]
	if one.Check != checkPassed || one.Offered == nil || *one.Offered != (Count{2, 5}) || one.Chosen != (Count{2, 5}) {
		t.Errorf("copy = %+v", one)
	}

	// Without a last line, nobody says a number.
	must(t, os.WriteFile(list, bytes.Join(lines[:len(lines)-2], nil), 0o644))
	if one := w.find(w.new, "").Disks[1].Copies[0]; one.Check != checkNotRun || one.Offered != nil {
		t.Errorf("a stopped copy = %+v", one)
	}
}

func TestTextsOfADiskAreShortAndPlain(t *testing.T) {
	if got := shortText("a\x1b[31m\u202eb\nc\xff" + strings.Repeat("x", 300)); len([]rune(got)) != 100 || !strings.HasPrefix(got, "a[31mbc\uFFFD") {
		t.Errorf("%q", got)
	}
}

func TestDisksOfLinux(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	class := filepath.Join(root, "class", "block")
	must(t, os.MkdirAll(class, 0o755))
	device := func(name, way, removable string) {
		folder := filepath.Join(root, "devices", way, name)
		must(t, os.MkdirAll(folder, 0o755))
		if removable != "" {
			writeFile(t, filepath.Join(folder, "removable"), removable+"\n")
		}
		link(t, folder, filepath.Join(class, name))
	}
	device("sda1", "pci/usb3/sda", "0") // a hard disk in a case says that it cannot be removed
	device("nvme0n1p2", "pci/nvme/nvme0n1", "")
	writeFile(t, filepath.Join(root, "devices/pci/nvme/nvme0n1/removable"), "0\n")
	device("mmcblk0p1", "pci/mmc/mmcblk0", "")
	writeFile(t, filepath.Join(root, "devices/pci/mmc/mmcblk0/removable"), "1\n")
	device("dm-0", "virtual/block", "")
	link(t, filepath.Join(root, "devices/pci/nvme/nvme0n1/nvme0n1p2"), filepath.Join(root, "devices/virtual/block/dm-0/slaves/nvme0n1p2"))
	disks := linuxDisks(linuxFiles{sys: root, labels: filepath.Join(root, "no"), mountinfo: strings.Join([]string{
		`22 1 253:0 / / rw,relatime shared:1 - ext4 /dev/dm-0 rw`,
		`23 22 253:0 /home /home rw - ext4 /dev/dm-0 rw`,
		`24 22 8:1 / /run/media/anna/My\040Disk rw,nosuid - exfat /dev/sda1 rw`,
		`25 22 8:1 / /mnt/again rw - exfat /dev/sda1 rw`,
		`26 22 179:1 / /media/card ro,nosuid - vfat /dev/mmcblk0p1 ro`,
		`27 22 7:1 / /snap/program/1 ro - squashfs /dev/loop1 ro`,
		`28 22 0:50 / /proc rw - proc proc rw`,
		`29 22 0:51 / /net rw - nfs4 server:/share rw`,
		`30 22 0:52 / /cloud rw - fuse.rclone remote: rw`,
		`31 22 259:1 / /boot/efi rw - vfat /dev/nvme0n1p2 rw`,
		`cut`, ``}, "\n")})
	var got []string
	for _, d := range disks {
		line := d.Path + " " + d.Name + " " + d.Connection + " " + d.FileSystem
		if d.system {
			line += " system"
		}
		if !d.Writable {
			line += " locked"
		}
		got = append(got, line)
	}
	want := []string{"/ " + string(filepath.Separator) + " internal ext4 system", "/run/media/anna/My Disk My Disk external exfat", "/media/card card external fat32 locked", "/net net network nfs4", "/cloud cloud cloud fuse.rclone"}
	if filepath.Separator == '/' && !slices.Equal(got, want) {
		t.Errorf("disks:\n%q, want\n%q", got, want)
	}
	if got := unescapeLabel(`My\x20Disk\x2`); got != `My Disk\x2` {
		t.Errorf("label = %q", got)
	}
}

func TestDisksOfOtherSystems(t *testing.T) {
	answer := diskutilAnswer([]byte(`<?xml version="1.0"?><plist><dict><key>BusProtocol</key><string>USB</string><key>Internal</key><false/><key>FreeSpace</key><integer>7</integer></dict></plist>`))
	if answer["BusProtocol"] != "USB" || answer["Internal"] != "false" || answer["FreeSpace"] != "7" || macConnection(answer) != ConnectionExternal {
		t.Errorf("answer = %v", answer)
	}
	for want, values := range map[string]map[string]string{ConnectionInternal: {"Internal": "true", "BusProtocol": "Apple Fabric"}, ConnectionUnknown: {"Internal": "false", "BusProtocol": "Disk Image"}} {
		if got := macConnection(values); got != want {
			t.Errorf("%v is %s", values, got)
		}
	}
	_ = diskutilAnswer([]byte("<cut"))
	for _, one := range []struct {
		kind  uint32
		bus   int
		label string
		want  string
	}{
		{driveFixed, busUSB, "Backup", ConnectionExternal}, // Windows calls an external hard disk fixed
		{driveRemovable, busUSB, "", ConnectionExternal}, {driveFixed, 17, "", ConnectionInternal}, {driveRemote, noBus, "", ConnectionNetwork},
		{driveFixed, noBus, "Google Drive", ConnectionCloud}, {driveFixed, 15, "Image", ConnectionUnknown}, {5, busUSB, "", ConnectionUnknown}, {driveRemovable, 11, "", ConnectionExternal},
	} {
		if got := windowsConnection(one.kind, one.bus, one.label); got != one.want {
			t.Errorf("%+v is %s", one, got)
		}
	}
}

func TestFoldersThatASystemReports(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	found := userDirs("# comment\nXDG_DOCUMENTS_DIR=\"$HOME/Dokumente\"\nXDG_MUSIC_DIR=\"$HOME/\"\nXDG_VIDEOS_DIR=\"relative\"\nOTHER=\"/x\"\n", home)
	if found["documents"] != filepath.Join(home, "Dokumente") || found["videos"] != "" || len(found) > 2 {
		t.Errorf("found = %v", found)
	}
	dropbox := filepath.Join(home, "Dropbox")
	info := filepath.Join(home, "info.json")
	writeFile(t, info, `{"personal":{"path":`+strconv.Quote(dropbox)+`},"business":{"path":"relative"}}`)
	clouds := dropboxFolders(info)
	if len(clouds) != 1 || clouds[0].Path != dropbox {
		t.Errorf("clouds = %v", clouds)
	}
	c := &Computer{Clouds: clouds}
	if c.cloudService(filepath.Join(dropbox, "not there", "yet")) != "Dropbox" || c.cloudService(home) != "" || c.cloudService(dropbox+" 2") != "" {
		t.Error("the wrong folders belong to the service")
	}
	if dropboxFolders(filepath.Join(home, "no")) != nil {
		t.Error("folders without a file")
	}
}

// The reader of this system, on a file of the test.
func TestReadingPastTheMemory(t *testing.T) {
	for _, size := range []int{0, 1, 4095, 4096, 4097, 1 << 20, 1<<20 + 5, 3<<20 + 4096} {
		content := []byte(strings.Repeat("0123456789", size/10+1)[:size])
		path := filepath.Join(t.TempDir(), "file")
		must(t, os.WriteFile(path, content, 0o644))
		c := &Computer{}
		sum, read, _, err := c.hashPastMemory(context.Background(), path, nil)
		must(t, err)
		want := sumOf(string(content))
		if sum != hex.EncodeToString(want[:]) || read != int64(size) {
			t.Errorf("a file of %d bytes reads back with other bytes", size)
		}
	}
}
