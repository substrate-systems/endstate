// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (w *world) find(c *Computer, folder string) *PlacesResult {
	w.t.Helper()
	result, err := c.FindPlaces(context.Background(), PlacesOptions{Folder: folder})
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
	quick, err := w.old.FindPlaces(context.Background(), PlacesOptions{Quick: true})
	must(t, err)
	whole := w.find(w.old, "")
	whole.Disks[1].RoomBytes = whole.Disks[1].FreeBytes
	if !reflect.DeepEqual(quick, whole) {
		t.Errorf("a quick look differs in more than the room: %+v, %+v", quick, whole)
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
	if _, err := w.new.FindPlaces(context.Background(), PlacesOptions{Folder: "not/absolute"}); !errors.Is(err, ErrNoCopy) {
		t.Errorf("err = %v", err)
	}
	must(t, os.RemoveAll(w.disk))
	if found := w.find(w.new, ""); found.Proposed != "" || len(found.Disks) != 1 {
		t.Errorf("without a disk = %+v", found)
	}
}

// A new computer finds the copies of two others, also when the disk comes after the first look.
func TestTwoComputersOnADiskThatIsConnectedLater(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "12"})
	second := w.computer("second", "Kitchen", "Anna")
	w.write(second, "Documents/b.txt", "345")
	_, err := w.tryCopy(second)
	must(t, err)
	away := w.disk + " in a drawer"
	must(t, os.Rename(w.disk, away))
	if found := w.find(w.new, ""); len(found.Disks) != 1 || found.Proposed != "" {
		t.Errorf("before the disk is there = %+v", found)
	}
	must(t, os.Rename(away, w.disk))
	found := w.find(w.new, "")
	if len(found.Disks) != 2 || len(found.Disks[1].Copies) != 2 {
		t.Fatalf("with the disk = %+v", found)
	}
	bytes := map[string]int64{}
	for _, one := range found.Disks[1].Copies {
		bytes[one.Computer] = one.Chosen.Bytes
		if one.ThisComputer || !one.Readable {
			t.Errorf("copy = %+v", one)
		}
	}
	if bytes["Old laptop"] != 2 || bytes["Kitchen"] != 3 {
		t.Errorf("copies = %v", bytes)
	}
}

// macOS reads NTFS and does not write it. The disk is named, and no copy goes there.
func TestAnNTFSDiskOnAMac(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	usual := w.old.Disks
	w.old.Disks = func() ([]Disk, error) {
		disks, err := usual()
		disks[1].FileSystem, disks[1].ReadableBy = fileSystemNamed("ntfs")
		disks[1].Writable = false
		return disks, err
	}
	found := w.find(w.old, "")
	if disk := found.Disks[1]; found.Proposed != "" || disk.Writable || disk.FileSystem != "ntfs" || !slices.Contains(disk.ReadableBy, "darwin") {
		t.Errorf("places = %+v", found)
	}
	if _, err := w.tryCopy(w.old); !errors.Is(err, ErrDisk) {
		t.Errorf("a copy: %v", err)
	}
	if got := tree(t, w.disk); len(got) != 0 {
		t.Errorf("the disk holds %v", got)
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
	writeFile(t, filepath.Join(root, "dev", "sda1"), "")
	link(t, filepath.Join(root, "dev", "sda1"), filepath.Join(root, "ids", "1A2B-3C4D"))
	disks := linuxDisks(linuxFiles{sys: root, labels: filepath.Join(root, "no"), ids: filepath.Join(root, "ids"), mountinfo: strings.Join([]string{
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
		if d.ID != "" {
			line += " " + d.ID
		}
		if d.system {
			line += " system"
		}
		if !d.Writable {
			line += " locked"
		}
		got = append(got, line)
	}
	want := []string{"/ " + string(filepath.Separator) + " internal ext4 system", "/run/media/anna/My Disk My Disk external exfat 1A2B-3C4D", "/media/card card external fat32 locked", "/net net network nfs4", "/cloud cloud cloud fuse.rclone"}
	if filepath.Separator == '/' && !slices.Equal(got, want) {
		t.Errorf("disks:\n%q, want\n%q", got, want)
	}
	if got := unescapeLabel(`My\x20Disk\x2`); got != `My Disk\x2` {
		t.Errorf("label = %q", got)
	}
}

// innerDisks is a Linux computer with its system on nvme0n1, encrypted, and other volumes.
func innerDisks(t *testing.T) (linuxFiles, func(...string) []Disk) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	files := linuxFiles{sys: root, labels: filepath.Join(root, "labels"), ids: filepath.Join(root, "ids"), udev: filepath.Join(root, "udev")}
	class := filepath.Join(root, "class", "block")
	must(t, os.MkdirAll(class, 0o755))
	number := 0
	device := func(way, name, properties string, slaves ...string) {
		number++
		folder := filepath.Join(root, "devices", way, name)
		dev := "8:" + strconv.Itoa(number)
		writeFile(t, filepath.Join(folder, "dev"), dev+"\n")
		writeFile(t, filepath.Join(folder, "size"), "2000000000\n")
		if filepath.Base(way) != "block" && !strings.HasPrefix(name, "dm-") {
			writeFile(t, filepath.Join(folder, "partition"), "1\n")
		} else {
			writeFile(t, filepath.Join(folder, "removable"), "0\n")
		}
		for _, slave := range slaves {
			writeFile(t, filepath.Join(folder, "slaves", slave), "")
		}
		if properties != "" {
			writeFile(t, filepath.Join(files.udev, "b"+dev), "S:x\nE:"+strings.ReplaceAll(properties, " ", "\nE:")+"\n")
		}
		link(t, folder, filepath.Join(class, name))
	}
	device("pci/nvme0/block", "nvme0n1", "")
	device("pci/nvme0/block/nvme0n1", "nvme0n1p2", "ID_FS_TYPE=crypto_LUKS")
	device("pci/nvme0/block/nvme0n1", "nvme0n1p3", "ID_FS_TYPE=ntfs ID_FS_UUID=01D9AAAAAAAAAAAA ID_FS_LABEL=Old_Windows ID_FS_LABEL_ENC=Old\\x20Windows")
	device("pci/nvme0/block/nvme0n1", "nvme0n1p4", "ID_FS_TYPE=ntfs ID_FS_UUID=01D9BBBBBBBBBBBB ID_PART_ENTRY_TYPE=de94bba4-06d1-4d40-a16a-bfd50179d6ac")
	device("pci/ata2/block", "sda", "")
	device("pci/ata2/block/sda", "sda1", "ID_FS_TYPE=ntfs ID_FS_UUID=01D9CCCCCCCCCCCC ID_FS_LABEL=Data ID_FS_LABEL_ENC=Data")
	device("virtual/block", "dm-0", "ID_FS_TYPE=btrfs", "nvme0n1p2")
	device("virtual/block", "dm-1", "ID_FS_TYPE=ext4", "nvme0n1p3", "sda1") // over two disks
	device("virtual/nvme-subsystem/nvme-subsys1/block", "nvme1n1", "")
	device("virtual/nvme-subsystem/nvme-subsys1/block/nvme1n1", "nvme1n1p1", "ID_FS_TYPE=ext4")
	return files, func(lines ...string) []Disk {
		files.mountinfo = strings.Join(append([]string{"22 1 0:33 /root / rw shared:1 - btrfs /dev/dm-0 rw"}, lines...), "\n")
		return linuxDisks(files)
	}
}

func TestAnInnerDiskOfLinux(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("paths of Linux")
	}
	_, disksWith := innerDisks(t)
	disks := disksWith(
		`23 22 8:6 / /mnt/data rw - ntfs3 /dev/sda1 rw`,
		`24 22 8:3 / /mnt/windows rw - ntfs3 /dev/nvme0n1p3 rw`,
		`25 22 8:8 / /mnt/both rw - ext4 /dev/dm-1 rw`,
		`26 22 8:10 / /mnt/games rw - ext4 /dev/nvme1n1p1 rw`,
	)
	home := diskOf(disks, "/home/anna")
	got := map[string]string{}
	for _, d := range disks {
		got[d.Path] = d.Connection + " " + withSystem(d, disks, home)
	}
	want := map[string]string{"/": "internal yes", "/mnt/data": "internal no", "/mnt/windows": "internal yes", "/mnt/both": "unknown unknown", "/mnt/games": "internal no"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("disks = %v, want %v", got, want)
	}
	// With the home folder on the other disk, that one counts as well.
	disks = disksWith(`23 22 8:6 / /home rw - ext4 /dev/sda1 rw`)
	if home := diskOf(disks, "/home/anna"); home.Path != "/home" || withSystem(disks[1], disks, home) != "yes" {
		t.Errorf("home = %+v of %+v", home, disks)
	}
}

// Windows leaves a disk of NTFS in use with Fast Startup and with hibernation. Linux then opens it only
// for reading, or not at all.
func TestADiskThatWindowsLeftInUse(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("paths of Linux")
	}
	files, disksWith := innerDisks(t)
	for line, want := range map[string]string{
		`23 22 8:6 / /mnt/data ro,relatime - fuseblk /dev/sda1 rw`: problemReadOnlyNTFS,
		`23 22 8:6 / /mnt/data rw,relatime - ntfs3 /dev/sda1 ro`:   problemReadOnlyNTFS,
		`23 22 8:6 / /mnt/data rw,relatime - ntfs3 /dev/sda1 rw`:   "",
		`23 22 8:6 / /mnt/data ro,relatime - ext4 /dev/sda1 ro`:    "",
	} {
		if disk := disksWith(line)[1]; disk.Problem != want || disk.Problem != "" && disk.Writable {
			t.Errorf("%s: %+v", line, disk)
		}
	}
	files.mountinfo = "22 1 0:33 /root / rw shared:1 - btrfs /dev/dm-0 rw"
	// Not the one that Windows keeps for its own repair, and none without a file system of Windows.
	want := []ClosedDisk{
		{ID: "01D9AAAAAAAAAAAA", Name: "Old Windows", FileSystem: "ntfs", Connection: ConnectionInternal, TotalBytes: 1024000000000},
		{ID: "01D9CCCCCCCCCCCC", Name: "Data", FileSystem: "ntfs", Connection: ConnectionInternal, TotalBytes: 1024000000000},
	}
	if got := linuxClosed(files); !reflect.DeepEqual(got, want) {
		t.Errorf("not open = %+v", got)
	}
	files.mountinfo += "\n23 22 8:6 / /mnt/data ro - fuseblk /dev/sda1 rw"
	if got := linuxClosed(files); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("not open with one that is = %+v", got)
	}
	files.udev = filepath.Join(files.udev, "none")
	if got := linuxClosed(files); len(got) != 0 {
		t.Errorf("not open without an answer of the system = %+v", got)
	}
}

func TestWhichDiskAVolumeIsOn(t *testing.T) {
	answer := func(kind, number uint32) []byte {
		return binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, kind), number), 1)
	}
	for _, one := range []struct {
		bus    int
		answer []byte
		want   string
	}{
		{17, answer(7, 0), "0"}, {11, answer(7, 1), "1"},
		{11, answer(7, 0xFFFFFFFF), ""}, {11, answer(2, 1), ""}, {11, nil, ""},
		{busSpaces, answer(7, 3), ""}, {noBus, answer(7, 3), ""}, // several disks can stand behind it
	} {
		if got := windowsPhysical(one.bus, one.answer); got != one.want {
			t.Errorf("%+v is on %q", one, got)
		}
	}
	apfs := diskutilAnswer([]byte(`<plist><dict><key>APFSPhysicalStores</key><array><dict><key>APFSPhysicalStore</key><string>disk0s2</string></dict></array><key>Internal</key><true/><key>ParentWholeDisk</key><string>disk3</string></dict></plist>`))
	for want, values := range map[string]map[string]string{"disk0": apfs, "disk4": {"ParentWholeDisk": "disk4", "BusProtocol": "SATA"}, "": {}} {
		if got := macPhysical(values); got != want {
			t.Errorf("%v is on %q, want %q", values, got, want)
		}
	}
}

// A computer that gets another system often has a second disk inside.
func TestACopyToAnInnerDisk(t *testing.T) {
	w := newWorld(t)
	inner := func(physical string, change func(*Disk)) func(func() ([]Disk, error)) func() ([]Disk, error) {
		return func(disks func() ([]Disk, error)) func() ([]Disk, error) {
			return func() ([]Disk, error) {
				found, err := disks()
				found[0].physical = "one"
				found[1].Connection, found[1].physical = ConnectionInternal, physical
				if change != nil {
					change(&found[1])
				}
				return found, err
			}
		}
	}
	plain := w.old.Disks
	w.write(w.old, "Documents/a.txt", "a")
	for physical, want := range map[string]string{"one": "yes", "two": "no", "": "unknown"} {
		w.old.Disks = inner(physical, nil)(plain)
		found := w.find(w.old, "")
		if !found.Disks[0].System || found.Disks[1].System || found.Disks[1].WithSystem != want || found.Proposed != "" {
			t.Errorf("on %q: %+v, proposed %q", physical, found.Disks, found.Proposed)
		}
		if result := w.copy(); result.State != StateComplete {
			t.Errorf("a copy to %q = %+v", physical, result)
		}
	}
	if found := w.find(w.old, ""); !found.Disks[1].EarlierCopy || found.Proposed != "" {
		t.Errorf("with an earlier copy: %+v, proposed %q", found.Disks[1], found.Proposed)
	}
	// Linux opened it only for reading. The copy says why, and the files come back all the same.
	locked := func(d *Disk) { d.Writable, d.FileSystem, d.Problem = false, "ntfs", problemReadOnlyNTFS }
	w.old.Disks = inner("two", locked)(plain)
	if _, err := w.tryCopy(w.old); !errors.Is(err, ErrDisk) || !errors.Is(err, ErrLeftInUse) {
		t.Errorf("a disk that Windows left in use: %v", err)
	}
	w.new.Disks = inner("two", locked)(w.new.Disks)
	if found := w.find(w.new, ""); len(found.Disks[1].Copies) != 1 {
		t.Errorf("the copies on it = %+v", found.Disks[1])
	}
	if brought := w.restore(); brought.State != StateComplete || brought.Brought.Files != 1 {
		t.Errorf("brought from it = %+v", brought)
	}
}

// A person has to restart after disk_not_flushed. Without this value nobody could tell whether they did.
func TestTheStartOfTheComputerIsKnown(t *testing.T) {
	if first := computerStart(); first == "" || first != computerStart() {
		t.Errorf("the start of this computer is %q, then %q", first, computerStart())
	}
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	copied := w.copy()
	w.new.start = func() string { return "one" }
	w.old.Disks, w.new.Disks = withID(w.old.Disks), withID(w.new.Disks)
	if again := w.copy(); copied.DiskID != "" || again.DiskID != "1A2B-3C4D" {
		t.Errorf("the disk of the runs is %q and %q", copied.DiskID, again.DiskID)
	}
	places, brought := w.find(w.new, ""), w.restore()
	undone, err := w.new.Undo(context.Background(), UndoOptions{})
	must(t, err)
	if places.ComputerStart != "one" || brought.ComputerStart != "one" || undone.ComputerStart != "one" {
		t.Errorf("starts: %q, %q, %q", places.ComputerStart, brought.ComputerStart, undone.ComputerStart)
	}
}

func withID(disks func() ([]Disk, error)) func() ([]Disk, error) {
	return func() ([]Disk, error) {
		found, err := disks()
		for i := range found {
			found[i].ID = "1A2B-3C4D"
		}
		return found, err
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
