// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	// maxShortcut bounds one entry of the start menu, maxShortcuts all of them, and maxDepth the folders in
	// folders.
	maxShortcut  = 64 << 10
	maxShortcuts = 2000
	maxDepth     = 5
	// maxFolder bounds the names in one folder. In a larger one, the first names count.
	maxFolder = 4096
)

// shortcut is what an entry of the start menu says about its program.
type shortcut struct {
	name   string // of the entry, without .lnk
	target string // the program, on a local drive
	icon   string // as in DisplayIcon
}

// readShortcut reads the target and the icon of a .lnk file ([MS-SHLLINK]). It reads the parts that hold
// them as text and nothing else: a target that only the shell can find stays unknown.
func readShortcut(data []byte) (link shortcut, ok bool) {
	const (
		header      = 0x4C
		class       = "\x01\x14\x02\x00\x00\x00\x00\x00\xC0\x00\x00\x00\x00\x00\x00\x46"
		hasIDs      = 1 << 0
		hasInfo     = 1 << 1
		hasIcon     = 1 << 6
		isWide      = 1 << 7
		localTarget = 1
	)
	if len(data) < header || u32(data) != header || string(data[4:20]) != class {
		return link, false
	}
	flags, index, rest := u32(data[20:]), int32(u32(data[56:])), data[header:]
	if flags&hasIDs != 0 {
		if len(rest) < 2 || len(rest)-2 < int(u16(rest)) {
			return link, false
		}
		rest = rest[2+int(u16(rest)):]
	}
	if flags&hasInfo != 0 {
		if len(rest) < 28 || u32(rest) < 28 || uint64(u32(rest)) > uint64(len(rest)) {
			return link, false
		}
		info := rest[:u32(rest)]
		rest = rest[len(info):]
		if u32(info[8:])&localTarget != 0 {
			at := func(field int) []byte { return info[min(uint64(u32(info[field:])), uint64(len(info))):] }
			link.target = plainText(at(16)) + plainText(at(24))
			if u32(info[4:]) >= 0x24 && len(info) >= 0x24 {
				if wide := wideText(at(28)); wide != "" {
					link.target = wide + wideText(at(32))
				}
			}
			if strings.ContainsRune(link.target, 0) {
				link.target = "" // it has letters of a code page that nobody names
			}
		}
	}
	for part := uint32(1 << 2); part <= hasIcon; part <<= 1 {
		if flags&part == 0 {
			continue
		}
		if len(rest) < 2 {
			return link, false
		}
		length := int(u16(rest))
		if flags&isWide != 0 {
			length *= 2
		}
		if rest = rest[2:]; length > len(rest) {
			return link, false
		}
		if part == hasIcon && length > 0 {
			icon := plainText(append(rest[:length:length], 0))
			if flags&isWide != 0 {
				icon = wideText(append(rest[:length:length], 0, 0))
			}
			if !strings.ContainsRune(icon, 0) {
				link.icon = icon + "," + strconv.Itoa(int(index))
			}
		}
		rest = rest[length:]
	}
	return link, link.target != "" || link.icon != ""
}

// plainText is the text up to its zero byte. A letter outside ASCII depends on the code
// page, so it becomes a zero.
func plainText(data []byte) string {
	text, _, ended := strings.Cut(string(data), "\x00")
	if !ended {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r >= 0x80 {
			return 0
		}
		return r
	}, text)
}

func wideText(data []byte) string {
	var text []uint16
	for i := 0; i+2 <= len(data); i += 2 {
		letter := u16(data[i:])
		if letter == 0 {
			return string(utf16.Decode(text))
		}
		text = append(text, letter)
	}
	return ""
}

// shortcutsBelow reads the entries of a start menu folder on a local drive.
func shortcutsBelow(folder string) (links []shortcut) {
	left := maxShortcuts
	var walk func(folder string, depth int)
	walk = func(folder string, depth int) {
		for _, file := range namesIn(folder) {
			path := filepath.Join(folder, file.Name())
			if file.IsDir() {
				if depth < maxDepth {
					walk(path, depth+1)
				}
				continue
			}
			if !strings.EqualFold(filepath.Ext(path), ".lnk") {
				continue
			}
			if left--; left < 0 {
				return
			}
			if link, ok := openShortcut(path); ok {
				links = append(links, link)
			}
		}
	}
	walk(folder, 1)
	return links
}

func openShortcut(path string) (link shortcut, ok bool) {
	f, err := openLocal(path)
	if err != nil {
		return link, false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxShortcut {
		return link, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxShortcut))
	if err != nil {
		return link, false
	}
	link, ok = readShortcut(data)
	link.name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return link, ok
}

// namesIn lists a folder on a local drive.
func namesIn(folder string) []os.DirEntry {
	f, err := openLocal(folder)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, _ := f.ReadDir(maxFolder)
	return names
}
