// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import "slices"

const (
	// maxSections is the limit of the Windows loader itself.
	maxSections = 96
	// maxEntries bounds one folder of the resources. An icon library can have
	// some thousands of pictures, and this many cost an eighth of maxRead.
	maxEntries = 1 << 14

	typeIcon      = 3
	typeIconGroup = 14
	isFolder      = 1 << 31
)

// programPicture gives the bytes of the best picture in one icon group of an
// .exe or .dll. It reads the headers and the resources and nothing else.
func programPicture(s *source, index int) ([]byte, error) {
	r, err := openResources(s)
	if err != nil {
		return nil, err
	}
	group, err := r.find(typeIconGroup, func(groups []entry) int {
		if index >= 0 {
			return index
		}
		return slices.IndexFunc(groups, func(e entry) bool { return int64(e.id) == -int64(index) })
	})
	if err != nil {
		return nil, err
	}
	if len(group) < 6 || int(u16(group[4:])) > maxPictures {
		return nil, errSize
	}
	chosen := best(group[6:min(len(group), 6+14*int(u16(group[4:])))], 14)
	if chosen == nil {
		return nil, errKind
	}
	return r.find(typeIcon, func(icons []entry) int {
		return slices.IndexFunc(icons, func(e entry) bool { return e.id == uint32(u16(chosen[12:])) })
	})
}

// resources are the resources of a program. They are folders in three levels:
// the type, the name or ID, and the language.
type resources struct {
	*source
	sections []byte
	start    int64
}

type entry struct{ id, offset uint32 }

func openResources(s *source) (*resources, error) {
	dos, err := s.read(0, 64)
	if err != nil {
		return nil, err
	}
	at := int64(u32(dos[60:]))
	head, err := s.read(at, 24)
	if err != nil {
		return nil, err
	}
	if string(head[:4]) != "PE\x00\x00" {
		return nil, errKind
	}
	sections, length := int64(u16(head[6:])), int64(u16(head[20:]))
	if sections > maxSections {
		return nil, errSize
	}
	optional, err := s.read(at+24, length)
	if err != nil {
		return nil, err
	}
	if len(optional) < 2 {
		return nil, errKind
	}
	directories := map[uint16]int{0x10b: 96, 0x20b: 112}[u16(optional)]
	if directories == 0 || len(optional) < directories+3*8 || u32(optional[directories-4:]) < 3 {
		return nil, errKind
	}
	r := &resources{source: s}
	if r.sections, err = s.read(at+24+length, sections*40); err != nil {
		return nil, err
	}
	r.start, err = r.place(u32(optional[directories+2*8:]))
	return r, err
}

// place turns an address in the loaded program into an offset in the file.
func (r *resources) place(address uint32) (int64, error) {
	for s := r.sections; len(s) >= 40; s = s[40:] {
		first, length := u32(s[12:]), u32(s[16:])
		if address >= first && address-first < length {
			return int64(u32(s[20:])) + int64(address-first), nil
		}
	}
	return 0, errSize
}

// find gives the data of one resource. It goes down exactly three levels, so a
// folder that names itself cannot hold it up.
func (r *resources) find(kind uint32, choose func([]entry) int) ([]byte, error) {
	var at uint32
	for _, pick := range []func([]entry) int{
		func(types []entry) int {
			return slices.IndexFunc(types, func(e entry) bool { return e.id == kind })
		},
		choose,
		func([]entry) int { return 0 }, // an icon is the same in every language
	} {
		entries, err := r.folder(at)
		if err != nil {
			return nil, err
		}
		i := pick(entries)
		if i < 0 || i >= len(entries) {
			return nil, errKind
		}
		at = entries[i].offset
	}
	leaf, err := r.read(r.start+int64(at), 16)
	if err != nil {
		return nil, err
	}
	offset, err := r.place(u32(leaf))
	if err != nil {
		return nil, err
	}
	return r.read(offset, int64(u32(leaf[4:])))
}

func (r *resources) folder(at uint32) ([]entry, error) {
	start := r.start + int64(at&^isFolder)
	head, err := r.read(start, 16)
	if err != nil {
		return nil, err
	}
	count := int64(u16(head[12:])) + int64(u16(head[14:]))
	if count > maxEntries {
		return nil, errSize
	}
	list, err := r.read(start+16, count*8)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, count)
	for i := range entries {
		entries[i] = entry{u32(list[8*i:]), u32(list[8*i+4:])}
	}
	return entries, nil
}
