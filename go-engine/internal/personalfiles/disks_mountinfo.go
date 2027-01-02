// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// linuxFiles are the folders of the system that tell about disks.
type linuxFiles struct {
	mountinfo string // the content of /proc/self/mountinfo
	sys       string // /sys
	labels    string // /dev/disk/by-label
	ids       string // /dev/disk/by-uuid
	udev      string // /run/udev/data
}

// linuxDisks reads the disks of a Linux computer. It looks at the way from the volume to its
// controller, because a hard disk on a cable does not call itself removable.
func linuxDisks(files linuxFiles) []Disk {
	names, ids := linksToDevices(files.labels), linksToDevices(files.ids)
	var disks []Disk
	systemDevice := ""
	seen := map[string]bool{}
	for line := range strings.SplitSeq(files.mountinfo, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		fields, source := strings.Fields(before), strings.Fields(after)
		if !ok || len(fields) < 6 || len(source) < 2 {
			continue
		}
		mount, kind, device := unescapeOctal(fields[4]), source[0], unescapeOctal(source[1])
		disk := Disk{Path: mount}
		disk.FileSystem, disk.ReadableBy = fileSystemNamed(kind)
		if mount == "/" {
			systemDevice = device
		}
		switch {
		case strings.HasPrefix(kind, "nfs") || kind == "cifs" || kind == "smb3" || kind == "fuse.sshfs" || kind == "fuse.gvfsd-fuse" || kind == "davfs" || kind == "fuse.davfs" || kind == "9p":
			disk.Connection = ConnectionNetwork
		case kind == "fuse.rclone" || kind == "fuse.onedriver" || kind == "fuse.google-drive-ocamlfuse" || kind == "fuse.insync":
			disk.Connection = ConnectionCloud
		case strings.HasPrefix(device, "/dev/"):
			if seen[device] || device == systemDevice && mount != "/" || strings.HasPrefix(filepath.Base(device), "loop") {
				continue // the same volume once more, or the image of a program
			}
			disk.Connection, disk.physical = linuxConnection(files.sys, device)
		default:
			continue
		}
		if mount != "/" && (strings.HasPrefix(mount, "/boot") || strings.HasPrefix(mount, "/efi")) {
			continue
		}
		seen[device] = true
		if disk.Name = names[resolvedDevice(device)]; disk.Name == "" {
			disk.Name = filepath.Base(mount)
		}
		disk.ID = ids[resolvedDevice(device)]
		disk.system = mount == "/"
		disk.Writable = !strings.HasPrefix(fields[5]+",", "ro,")
		// The volume itself can be open only for reading, also when the place says something else.
		if whole := len(source) > 2 && strings.HasPrefix(source[2]+",", "ro,"); whole || !disk.Writable {
			disk.Writable = false
			if disk.FileSystem == "ntfs" && strings.HasPrefix(device, "/dev/") {
				disk.Problem = problemReadOnlyNTFS
			}
		}
		disks = append(disks, disk)
	}
	return disks
}

// mountsIn gives the folders of the volumes in the table of the file systems, /etc/fstab, and of
// those that are mounted now.
func mountsIn(fstab, mountinfo string) (known, now []string) {
	folders := func(content string, at int) (out []string) {
		for line := range strings.SplitSeq(content, "\n") {
			fields := strings.Fields(line)
			if len(fields) > at && !strings.HasPrefix(fields[0], "#") && strings.HasPrefix(fields[at], "/") {
				out = append(out, filepath.Clean(unescapeOctal(fields[at])))
			}
		}
		return out
	}
	return folders(fstab, 1), folders(mountinfo, 4)
}

// linksToDevices reads a folder of links that are named after something that a volume has, and
// gives that name for each device.
func linksToDevices(folder string) map[string]string {
	names := map[string]string{}
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		if target, err := filepath.EvalSymlinks(filepath.Join(folder, entry.Name())); err == nil {
			names[filepath.Base(target)] = unescapeLabel(entry.Name())
		}
	}
	return names
}

func resolvedDevice(device string) string {
	if target, err := filepath.EvalSymlinks(device); err == nil {
		device = target
	}
	return filepath.Base(device)
}

// linuxClosed gives the volumes with NTFS that nobody mounted, from what the system wrote down when it
// found them. It opens no device.
func linuxClosed(files linuxFiles) []ClosedDisk {
	open := map[string]bool{}
	for line := range strings.SplitSeq(files.mountinfo, "\n") {
		before, after, _ := strings.Cut(line, " - ")
		if fields, source := strings.Fields(before), strings.Fields(after); len(fields) > 2 && len(source) > 1 {
			open[fields[2]], open[resolvedDevice(unescapeOctal(source[1]))] = true, true
		}
	}
	var closed []ClosedDisk
	devices, _ := os.ReadDir(filepath.Join(files.sys, "class", "block"))
	for _, device := range devices {
		name := device.Name()
		folder := filepath.Join(files.sys, "class", "block", name)
		number, err := os.ReadFile(filepath.Join(folder, "dev"))
		at := strings.TrimSpace(string(number))
		if err != nil || open[at] || open[name] || strings.HasPrefix(name, "loop") {
			continue
		}
		content, _ := os.ReadFile(filepath.Join(files.udev, "b"+at))
		says := map[string]string{}
		for line := range strings.SplitSeq(string(content), "\n") {
			if property, ok := strings.CutPrefix(line, "E:"); ok {
				key, value, _ := strings.Cut(property, "=")
				says[key] = value
			}
		}
		kind, _ := fileSystemNamed(says["ID_FS_TYPE"])
		if kind != "ntfs" || windowsRepair[strings.ToLower(says["ID_PART_ENTRY_TYPE"])] {
			continue
		}
		disk := ClosedDisk{ID: says["ID_FS_UUID"], Name: unescapeLabel(says["ID_FS_LABEL_ENC"]), FileSystem: kind}
		disk.Connection, _ = linuxConnection(files.sys, name)
		if size, err := os.ReadFile(filepath.Join(folder, "size")); err == nil {
			sectors, _ := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
			disk.TotalBytes = sectors * 512 // whatever the sectors of the disk are
		}
		closed = append(closed, disk)
	}
	return closed
}

// windowsRepair are the kinds of a volume that Windows keeps for its own repair, on GPT and on MBR.
var windowsRepair = map[string]bool{"de94bba4-06d1-4d40-a16a-bfd50179d6ac": true, "0x27": true}

// linuxConnection follows a volume to its disk, also through an encrypted volume, and gives the name
// of that disk. The name is "" when several disks can stand behind the volume.
func linuxConnection(sys, device string) (connection, physical string) {
	name := resolvedDevice(device)
	for range 8 {
		way, err := filepath.EvalSymlinks(filepath.Join(sys, "class", "block", name))
		if err != nil {
			return ConnectionUnknown, ""
		}
		slaves, _ := os.ReadDir(filepath.Join(way, "slaves"))
		if len(slaves) == 1 {
			name = slaves[0].Name()
			continue
		}
		// Linux puts a disk that could be reached on two ways there, also when it has only one.
		oneOfTwoWays := strings.Contains(way, "/virtual/nvme-subsystem/")
		if strings.Contains(way, "/virtual/") && !oneOfTwoWays {
			return ConnectionUnknown, ""
		}
		physical := filepath.Base(way)
		if exists(filepath.Join(way, "partition")) {
			physical = filepath.Base(filepath.Dir(way))
		}
		if strings.Contains(way, "/usb") || strings.Contains(way, "/firewire") {
			return ConnectionExternal, physical
		}
		for _, folder := range []string{way, filepath.Dir(way)} { // a volume, and the disk that it is on
			if value, err := os.ReadFile(filepath.Join(folder, "removable")); err == nil {
				if strings.TrimSpace(string(value)) == "1" {
					return ConnectionExternal, physical
				}
				return ConnectionInternal, physical
			}
		}
		return ConnectionUnknown, physical
	}
	return ConnectionUnknown, ""
}

func unescapeOctal(value string) string {
	return unescape(value, `\`, 3, 8)
}

func unescapeLabel(value string) string {
	return unescape(value, `\x`, 2, 16)
}

func unescape(value, mark string, digits, base int) string {
	var b strings.Builder
	for {
		before, after, ok := strings.Cut(value, mark)
		b.WriteString(before)
		if !ok {
			return b.String()
		}
		if len(after) < digits {
			b.WriteString(mark)
			value = after
			continue
		}
		number, err := strconv.ParseUint(after[:digits], base, 8)
		if err != nil {
			b.WriteString(mark)
			value = after
			continue
		}
		b.WriteByte(byte(number))
		value = after[digits:]
	}
}
