// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package macapps

import (
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
)

func binaryPlistOf(top uint64, objects ...[]byte) []byte {
	data := []byte("bplist00")
	var places []byte
	for _, object := range objects {
		places = binary.BigEndian.AppendUint16(places, uint16(len(data)))
		data = append(data, object...)
	}
	table := len(data)
	data = append(append(data, places...), 0, 0, 0, 0, 0, 0, 2, 1)
	data = binary.BigEndian.AppendUint64(data, uint64(len(objects)))
	data = binary.BigEndian.AppendUint64(data, top)
	return binary.BigEndian.AppendUint64(data, uint64(table))
}

func ascii(text string) []byte {
	if len(text) < 15 {
		return append([]byte{0x50 + byte(len(text))}, text...)
	}
	return append([]byte{0x5f, 0x10, byte(len(text))}, text...)
}

func TestReadBinaryPlist(t *testing.T) {
	wide := []byte{0x64, 0, 'G', 0, ' ', 0xd8, 0x3d, 0xde, 0x80}
	data := binaryPlistOf(1, wide,
		[]byte{0xd5, 2, 3, 4, 5, 2, 0, 6, 1, 7, 3}, // keys, then values; one value is this dictionary
		ascii("Name"), ascii("A key with more than fifteen letters"), ascii("Ring"), ascii("Number"),
		ascii("1.2"), []byte{0x11, 1, 2})
	got, err := readPlist(data, "Name", "A key with more than fifteen letters", "Ring", "Number", "Missing")
	want := map[string]string{"Name": "G 🚀", "A key with more than fifteen letters": "1.2", "Ring": "", "Number": ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("readPlist = %q, %v, want %q", got, err, want)
	}
}

func hostilePlists() map[string][]byte {
	good := binaryPlistOf(0, []byte{0xd1, 1, 1}, ascii("Name"))
	changed := func(fromEnd int, value uint64) []byte {
		data := append([]byte(nil), good...)
		binary.BigEndian.PutUint64(data[len(data)-fromEnd:], value)
		return data
	}
	return map[string][]byte{
		"header alone":         []byte("bplist00"),
		"table outside":        changed(8, ^uint64(0)),
		"top outside":          changed(16, 2),
		"count that overflows": changed(24, 1<<63),
		"no place size":        changed(32, 1),
		"no list":              binaryPlistOf(0, []byte{0xa0}),
		"cut dictionary":       binaryPlistOf(0, []byte{0xd9, 0}),
		"huge dictionary":      binaryPlistOf(0, append([]byte{0xdf, 0x13}, "\xff\xff\xff\xff\xff\xff\xff\xff"...)),
		"cut number":           binaryPlistOf(0, []byte{0xdf, 0x13}),
		"too many keys":        binaryPlistOf(0, append([]byte{0xdf, 0x11, (maxKeys + 1) >> 8, (maxKeys + 1) & 0xff}, make([]byte, 2*(maxKeys+1))...)),
	}
}

func TestReadPlistRefusesABrokenList(t *testing.T) {
	for name, data := range hostilePlists() {
		if got, err := readPlist(data, "Name"); err == nil {
			t.Errorf("%s: readPlist = %q", name, got)
		}
	}
}

func TestReadBinaryPlistPassesOverABrokenText(t *testing.T) {
	for name, value := range map[string][]byte{
		"cut text":      append([]byte{0x5e}, "abc"...),
		"cut wide text": {0x62, 0, 'a', 0},
		"huge text":     append([]byte{0x6f, 0x13}, "\x80\x00\x00\x00\x00\x00\x00\x01"...),
		"long text":     append([]byte{0x5f, 0x11, (maxText + 1) >> 8, (maxText + 1) & 0xff}, strings.Repeat("x", maxText+1)...),
	} {
		// The value lies last, so a reader without limits leaves the objects.
		got, err := readPlist(binaryPlistOf(0, []byte{0xd1, 1, 2}, ascii("Name"), value), "Name")
		if err != nil || got["Name"] != "" {
			t.Errorf("%s: readPlist = %q, %v", name, got, err)
		}
	}
	if got, err := readPlist(binaryPlistOf(0, []byte{0xd1, 1, 200}, ascii("Name")), "Name"); err != nil || got["Name"] != "" {
		t.Errorf("a value outside the list: readPlist = %q, %v", got, err)
	}
}

func TestReadPlistDoesNotMindADeepValue(t *testing.T) {
	const depth = 50_000
	data := xmlPlist("<key>Deep</key>" + strings.Repeat("<array>", depth) + strings.Repeat("</array>", depth) +
		"<key>Name</key><string>Notes</string>")
	if got, err := readPlist([]byte(data), "Name"); err != nil || got["Name"] != "Notes" {
		t.Fatalf("readPlist = %q, %v", got, err)
	}
}

func FuzzReadPlist(f *testing.F) {
	f.Add(binaryPlistOf(0, []byte{0xd1, 1, 2}, ascii("Name"), ascii("Notes")))
	f.Add([]byte(xmlPlist("<key>Name</key><string>Notes</string>")))
	for _, data := range hostilePlists() {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := readPlist(data, "Name")
		if err != nil && len(got) != 0 || len(got["Name"]) > 3*maxText {
			t.Fatalf("readPlist = %d bytes, %v", len(got["Name"]), err)
		}
	})
}
