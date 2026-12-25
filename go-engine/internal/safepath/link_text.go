// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

const (
	tagJunction = 0xA0000003
	tagSymlink  = 0xA000000C
	// tagNamesAnother marks every kind of link: a file that stands for another place.
	tagNamesAnother = 0x20000000
)

// windowsLinkText gives what a link of Windows says, from the bytes that the file system
// keeps for it, or "" for a file that is no link, such as one of a cloud folder. A place
// that is not plainly a drive, a volume or a relative path comes as a device path, which
// NetworkShare does not take for a place on this computer.
func windowsLinkText(data []byte) (string, error) {
	broken := errors.New("the link cannot be read")
	if len(data) < 8 {
		return "", broken
	}
	tag := binary.LittleEndian.Uint32(data)
	if tag&tagNamesAnother == 0 {
		return "", nil
	}
	names, relative := 16, false // where the names begin
	switch tag {
	case tagJunction:
	case tagSymlink:
		if names = 20; len(data) >= names {
			relative = data[16]&1 != 0
		}
	default:
		return `\\?\GLOBALROOT\`, nil
	}
	if len(data) < names {
		return "", broken
	}
	from := names + int(binary.LittleEndian.Uint16(data[8:]))
	to := from + int(binary.LittleEndian.Uint16(data[10:]))
	if to > len(data) || (to-from)%2 != 0 || to == from {
		return "", broken
	}
	units := make([]uint16, 0, (to-from)/2)
	for ; from < to; from += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[from:]))
	}
	text := string(utf16.Decode(units))
	if relative {
		return text, nil
	}
	named, ok := strings.CutPrefix(text, `\??\`)
	switch {
	case !ok: // a name of the kernel, such as one that begins with \Device
		return `\\?\GLOBALROOT\` + strings.TrimLeft(text, `\`), nil
	case len(named) > 2 && named[1] == ':' && named[2] == '\\' && 'a' <= named[0]|0x20 && named[0]|0x20 <= 'z':
		return named, nil
	case len(named) > 4 && strings.EqualFold(named[:4], `UNC\`):
		// A place on a share, as a person writes it. The names of devices are no servers,
		// also not before a "/", which NetworkShare reads as a separator.
		server, share, _ := strings.Cut(named[4:], `\`)
		if server != "" && server != "?" && server != "." && !strings.Contains(server, "/") && share != "" && share[0] != '\\' {
			return `\\` + server + `\` + share, nil
		}
	}
	return `\\?\` + named, nil
}
