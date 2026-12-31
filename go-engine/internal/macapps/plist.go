// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package macapps

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"slices"
	"unicode/utf16"
)

const (
	// maxText is the longest value that is read, in bytes. No name and no version comes near it.
	maxText = 1024
	// maxKeys bounds the main dictionary of a binary list, whose keys can all lead to one text.
	maxKeys = 4096
)

var errPlist = errors.New("not a property list that is read")

// readPlist gives the texts of the wanted keys in the main dictionary of a property list. It passes over
// every other value and does not look into it, so a deep value or a ring of values costs nothing. The first of
// two equal keys counts.
func readPlist(data []byte, wanted ...string) (map[string]string, error) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		return readBinary(data, wanted)
	}
	return readXML(xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff")))), wanted)
}

func readXML(d *xml.Decoder, wanted []string) (map[string]string, error) {
	for _, name := range []string{"plist", "dict"} {
		if start, err := child(d); err != nil || start != name {
			return nil, errPlist
		}
	}
	values := map[string]string{}
	for {
		start, err := child(d)
		if err != nil {
			return nil, err
		}
		if start == "" {
			return values, nil
		}
		if start != "key" {
			return nil, errPlist
		}
		key, err := text(d)
		if err != nil {
			return nil, err
		}
		start, err = child(d)
		if err != nil || start == "" {
			return nil, errPlist
		}
		if _, known := values[key]; start != "string" || known || !slices.Contains(wanted, key) {
			if err := d.Skip(); err != nil {
				return nil, err
			}
		} else if values[key], err = text(d); err != nil {
			return nil, err
		}
	}
}

// child gives the name of the next element inside the open one, and "" at its end.
func child(d *xml.Decoder) (string, error) {
	for {
		token, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			return t.Name.Local, nil
		case xml.EndElement:
			return "", nil
		}
	}
}

// text gives what the open element holds, and nothing for a text over the limit.
func text(d *xml.Decoder) (string, error) {
	var all []byte
	for {
		token, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.CharData:
			all = append(all, t...)
		case xml.StartElement:
			return "", errPlist
		case xml.EndElement:
			if len(all) > maxText {
				return "", nil
			}
			return string(all), nil
		}
	}
}

// binaryPlist is a list of objects, a table with the place of each, and 32 bytes about the table.
type binaryPlist struct {
	objects, table     []byte
	placeSize, refSize int
}

func readBinary(data []byte, wanted []string) (map[string]string, error) {
	const header, trailer = 8, 32
	if len(data) < header+trailer {
		return nil, errPlist
	}
	body, end := data[:len(data)-trailer], data[len(data)-trailer:]
	p := binaryPlist{placeSize: int(end[6]), refSize: int(end[7])}
	count, top, table := binary.BigEndian.Uint64(end[8:]), binary.BigEndian.Uint64(end[16:]), binary.BigEndian.Uint64(end[24:])
	if p.placeSize < 1 || p.placeSize > 8 || p.refSize < 1 || p.refSize > 8 || table > uint64(len(body)) ||
		count > (uint64(len(body))-table)/uint64(p.placeSize) {
		return nil, errPlist
	}
	p.objects, p.table = body[:table], body[table:table+count*uint64(p.placeSize)]

	kind, pairs, refs := p.object(top)
	if kind != 0xd || pairs > maxKeys || pairs*2*uint64(p.refSize) > uint64(len(refs)) {
		return nil, errPlist
	}
	keys, contents := refs[:int(pairs)*p.refSize], refs[int(pairs)*p.refSize:]
	values := map[string]string{}
	for at := 0; at < len(keys); at += p.refSize {
		key := p.text(number(keys[at : at+p.refSize]))
		if _, known := values[key]; known || !slices.Contains(wanted, key) {
			continue
		}
		values[key] = p.text(number(contents[at : at+p.refSize]))
	}
	return values, nil
}

// object gives the kind of an object, the number of its parts, and the bytes from its first part on. The kind
// is 0, which no text and no dictionary has, for a place outside the list.
func (p binaryPlist) object(ref uint64) (kind byte, parts uint64, rest []byte) {
	if ref >= uint64(len(p.table)/p.placeSize) {
		return 0, 0, nil
	}
	place := number(p.table[int(ref)*p.placeSize:][:p.placeSize])
	if place >= uint64(len(p.objects)) {
		return 0, 0, nil
	}
	kind, parts, rest = p.objects[place]>>4, uint64(p.objects[place]&0xf), p.objects[place+1:]
	if parts < 0xf {
		return kind, parts, rest
	}
	// A larger number follows as an integer object of 1, 2, 4 or 8 bytes.
	if len(rest) == 0 || rest[0] < 0x10 || rest[0] > 0x13 || len(rest) < 1+1<<(rest[0]&0xf) {
		return 0, 0, nil
	}
	size := 1 << (rest[0] & 0xf)
	return kind, number(rest[1 : 1+size]), rest[1+size:]
}

// text gives nothing for another kind of object and for a text over the limit.
func (p binaryPlist) text(ref uint64) string {
	kind, length, rest := p.object(ref)
	switch {
	case length > maxText || length > uint64(len(rest)):
	case kind == 5:
		return string(rest[:length])
	case kind == 6 && 2*length <= uint64(len(rest)):
		units := make([]uint16, length)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(rest[2*i:])
		}
		return string(utf16.Decode(units))
	}
	return ""
}

func number(data []byte) (value uint64) {
	for _, b := range data {
		value = value<<8 | uint64(b)
	}
	return value
}
