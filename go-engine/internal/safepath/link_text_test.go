// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

// linkData gives what the file system keeps for a link that leads to text. A folder view
// shows another text. Windows writes that one second, and takes no junction in which it is
// the first.
func linkData(tag uint32, relative bool, text string, shownFirst bool) []byte {
	target, shown := utf16.Encode([]rune(text)), utf16.Encode([]rune(`D:\shown`))
	var data []byte
	number := func(value int) { data = binary.LittleEndian.AppendUint16(data, uint16(value)) }
	names, targetAt, shownAt := [][]uint16{target, shown}, 0, 2*(len(target)+1)
	if shownFirst {
		names, targetAt, shownAt = [][]uint16{shown, target}, 2*(len(shown)+1), 0
	}
	number(targetAt)
	number(2 * len(target))
	number(shownAt)
	number(2 * len(shown))
	if tag == tagSymlink {
		flags := uint32(0)
		if relative {
			flags = 1
		}
		data = binary.LittleEndian.AppendUint32(data, flags)
	}
	for _, name := range names {
		for _, unit := range append(name, 0) {
			number(int(unit))
		}
	}
	head := binary.LittleEndian.AppendUint32(nil, tag)
	head = binary.LittleEndian.AppendUint16(head, uint16(len(data)))
	return append(append(head, 0, 0), data...)
}

func TestWindowsLinkText(t *testing.T) {
	const volume = `Volume{00000000-0000-0000-0000-000000000000}\`
	for _, test := range []struct {
		name     string
		tag      uint32
		relative bool
		text     string
		want     string
		share    bool
	}{
		{"relative", tagSymlink, true, `..\setup\own`, `..\setup\own`, false},
		{"from the top of the drive", tagSymlink, true, `\setup\own`, `\setup\own`, false},
		{"drive", tagSymlink, false, `\??\C:\setup\own`, `C:\setup\own`, false},
		{"junction to a drive", tagJunction, false, `\??\c:\setup\Ünïcode`, `c:\setup\Ünïcode`, false},
		{"top of a drive", tagJunction, false, `\??\D:\`, `D:\`, false},
		{"volume", tagJunction, false, `\??\` + volume, `\\?\` + volume, false},
		{"share", tagSymlink, false, `\??\UNC\files.example\setups\a`, `\\files.example\setups\a`, true},
		{"share in small letters", tagJunction, false, `\??\unc\files.example\setups`, `\\files.example\setups`, true},
		{"share with the name of a device", tagSymlink, false, `\??\UNC\?\C:\setup`, `\\?\UNC\?\C:\setup`, true},
		{"share with the name of the local devices", tagSymlink, false, `\??\UNC\.\C:\setup`, `\\?\UNC\.\C:\setup`, true},
		{"share with the name of a device before a slash", tagSymlink, false, `\??\UNC\?/C:\setup`, `\\?\UNC\?/C:\setup`, true},
		{"share with the name of the local devices before a slash", tagSymlink, false, `\??\UNC\./C:\setup`, `\\?\UNC\./C:\setup`, true},
		{"server without a share", tagSymlink, false, `\??\UNC\files.example`, `\\?\UNC\files.example`, true},
		{"share without a name", tagSymlink, false, `\??\UNC\files.example\\a`, `\\?\UNC\files.example\\a`, true},
		{"relative text of a share", tagSymlink, true, `\\files.example\setups\a`, `\\files.example\setups\a`, true},
		{"kernel name", tagJunction, false, `\Device\Mup\files.example\setups`, `\\?\GLOBALROOT\Device\Mup\files.example\setups`, true},
		{"kernel name of a drive", tagSymlink, false, `\DosDevices\C:\setup`, `\\?\GLOBALROOT\DosDevices\C:\setup`, true},
		{"kernel name behind the drives", tagSymlink, false, `\??\GLOBALROOT\Device\Mup\files.example\a`, `\\?\GLOBALROOT\Device\Mup\files.example\a`, true},
		{"another device", tagJunction, false, `\??\pipe\example`, `\\?\pipe\example`, true},
		{"drive that is none", tagJunction, false, `\??\1:\setup`, `\\?\1:\setup`, true},
		{"another kind of link", 0xA000001D, false, `ignored`, `\\?\GLOBALROOT\`, true},
		{"file of a cloud folder", 0x9000001A, false, `ignored`, ``, false},
		{"program of the store", 0x8000001B, false, `ignored`, ``, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, shownFirst := range []bool{false, true} {
				got, err := windowsLinkText(linkData(test.tag, test.relative, test.text, shownFirst))
				if err != nil || got != test.want || (NetworkShare(got) != "") != test.share {
					t.Errorf("text = %q, %v, share %q; want %q, a share: %v", got, err, NetworkShare(got), test.want, test.share)
				}
			}
		})
	}
	whole := linkData(tagSymlink, false, `\??\C:\setup`, true)
	for name, data := range map[string][]byte{
		"nothing": nil, "no names": whole[:12], "a symlink without its flags": whole[:18], "a text that is cut": whole[:len(whole)-4],
		"an empty text": linkData(tagSymlink, true, ``, false),
	} {
		if got, err := windowsLinkText(data); err == nil {
			t.Errorf("%s: text = %q, want an error", name, got)
		}
	}
}
