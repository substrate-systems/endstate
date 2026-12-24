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
}

// linuxDisks reads the disks of a Linux computer. It looks at the way from the volume to its
// controller, because a hard disk on a cable does not call itself removable.
func linuxDisks(files linuxFiles) []Disk {
	names := map[string]string{} // device to label
	if entries, err := os.ReadDir(files.labels); err == nil {
		for _, entry := range entries {
			if target, err := filepath.EvalSymlinks(filepath.Join(files.labels, entry.Name())); err == nil {
				names[filepath.Base(target)] = unescapeLabel(entry.Name())
			}
		}
	}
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
			disk.Connection = linuxConnection(files.sys, device)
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
		disk.system = mount == "/"
		disk.Writable = !strings.HasPrefix(fields[5]+",", "ro,")
		disks = append(disks, disk)
	}
	return disks
}

func resolvedDevice(device string) string {
	if target, err := filepath.EvalSymlinks(device); err == nil {
		device = target
	}
	return filepath.Base(device)
}

// linuxConnection follows a volume to its disk, also through an encrypted volume.
func linuxConnection(sys, device string) string {
	name := resolvedDevice(device)
	for range 8 {
		way, err := filepath.EvalSymlinks(filepath.Join(sys, "class", "block", name))
		if err != nil {
			return ConnectionUnknown
		}
		slaves, _ := os.ReadDir(filepath.Join(way, "slaves"))
		if len(slaves) == 1 {
			name = slaves[0].Name()
			continue
		}
		if strings.Contains(way, "/usb") || strings.Contains(way, "/firewire") {
			return ConnectionExternal
		}
		if strings.Contains(way, "/virtual/") {
			return ConnectionUnknown
		}
		for _, folder := range []string{way, filepath.Dir(way)} { // a volume, and the disk that it is on
			if value, err := os.ReadFile(filepath.Join(folder, "removable")); err == nil {
				if strings.TrimSpace(string(value)) == "1" {
					return ConnectionExternal
				}
				return ConnectionInternal
			}
		}
		return ConnectionUnknown
	}
	return ConnectionUnknown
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
