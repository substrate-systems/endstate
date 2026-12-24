// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// The pictures of these tests have one colour in each quarter, so that a wrong
// row order, channel order or mask shows.
var (
	clear = color.NRGBA{}
	red   = color.NRGBA{R: 255, A: 255}
	blue  = color.NRGBA{B: 255, A: 255}
	green = color.NRGBA{G: 255, A: 255}
)

func drawn(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetNRGBA(x, y, quarter(x*2/width, y*2/height))
		}
	}
	return img
}

func quarter(right, bottom int) color.NRGBA {
	return [2][2]color.NRGBA{{clear, blue}, {red, green}}[bottom][right]
}

func pngBytes(t testing.TB, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// wantDrawn fails unless data is the drawn picture as a PNG of this size.
func wantDrawn(t *testing.T, data []byte, width, height int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the answer is no PNG: %v", err)
	}
	if got := img.Bounds(); got != image.Rect(0, 0, width, height) {
		t.Fatalf("size = %v, want %d x %d", got, width, height)
	}
	for bottom := range 2 {
		for right := range 2 {
			got := color.NRGBAModel.Convert(img.At(width/4+right*width/2, height/4+bottom*height/2))
			if want := quarter(right, bottom); got != want {
				t.Errorf("quarter %d,%d = %v, want %v", right, bottom, got, want)
			}
		}
	}
}

// bitmap is the drawn picture as an icon keeps it: from the last row to the
// first, and then a mask with one bit for each pixel.
func bitmap(side, bits int, alpha bool) []byte {
	palette := []color.NRGBA{clear, red, blue, green}
	if bits > 8 {
		palette = nil
	}
	head := make([]byte, 40)
	binary.LittleEndian.PutUint32(head, 40)
	binary.LittleEndian.PutUint32(head[4:], uint32(side))
	binary.LittleEndian.PutUint32(head[8:], uint32(side*2))
	binary.LittleEndian.PutUint16(head[14:], uint16(bits))
	binary.LittleEndian.PutUint32(head[32:], uint32(len(palette)))
	for _, c := range palette {
		head = append(head, c.B, c.G, c.R, 0)
	}
	stride, maskStride := (side*bits+31)/32*4, (side+31)/32*4
	pixels, mask := make([]byte, stride*side), make([]byte, maskStride*side)
	for y := range side {
		row, maskRow := pixels[(side-1-y)*stride:], mask[(side-1-y)*maskStride:]
		for x := range side {
			c := quarter(x*2/side, y*2/side)
			switch bits {
			case 32:
				copy(row[x*4:], []byte{c.B, c.G, c.R, 0})
				if alpha {
					row[x*4+3] = c.A
				}
			case 24:
				copy(row[x*3:], []byte{c.B, c.G, c.R})
			default:
				for i, p := range palette {
					if p == c {
						row[x*bits/8] |= byte(i << (8 - bits - x*bits%8))
					}
				}
			}
			if c == clear && !alpha {
				maskRow[x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return append(append(head, pixels...), mask...)
}

type picture struct {
	side, bits int
	data       []byte
}

func ico(pictures ...picture) []byte {
	list := pictureList(pictures, 16)
	offset, data := len(list), []byte(nil)
	for i, p := range pictures {
		binary.LittleEndian.PutUint32(list[6+16*i+12:], uint32(offset+len(data)))
		data = append(data, p.data...)
	}
	return append(list, data...)
}

// pictureList is the head of an .ico file and, with entries of 14 bytes, an icon
// group of a program.
func pictureList(pictures []picture, stride int) []byte {
	list := make([]byte, 6+stride*len(pictures))
	list[2] = 1
	binary.LittleEndian.PutUint16(list[4:], uint16(len(pictures)))
	for i, p := range pictures {
		entry := list[6+stride*i:]
		entry[0], entry[1] = byte(p.side), byte(p.side) // 256 is written as 0
		binary.LittleEndian.PutUint16(entry[6:], uint16(p.bits))
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(p.data)))
	}
	return list
}

// node is a folder or a leaf of the resources of a program.
type node struct {
	id       uint32
	children []node
	data     []byte
}

const codeAddress, resourceAddress = 0x1000, 0x800000

func appendNode(out []byte, n node) ([]byte, uint32) {
	at := uint32(len(out))
	if n.children == nil {
		out = binary.LittleEndian.AppendUint32(out, resourceAddress+at+16)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(n.data)))
		out = append(append(out, make([]byte, 8)...), n.data...)
		return append(out, make([]byte, -len(out)&3)...), at
	}
	out = append(out, make([]byte, 16+8*len(n.children))...)
	binary.LittleEndian.PutUint16(out[at+14:], uint16(len(n.children)))
	for i, child := range n.children {
		var offset uint32
		out, offset = appendNode(out, child)
		if child.children != nil {
			offset |= 1 << 31
		}
		entry := out[int(at)+16+8*i:]
		binary.LittleEndian.PutUint32(entry, child.id)
		binary.LittleEndian.PutUint32(entry[4:], offset)
	}
	return out, at
}

// iconTree is the resources of a program with these icon groups. The first group
// has the ID 7, the next one 8.
func iconTree(groups ...[]picture) node {
	icons, lists := node{id: 3}, node{id: 14}
	for i, pictures := range groups {
		list := pictureList(pictures, 14)
		for k, p := range pictures {
			id := uint32(len(icons.children) + 1)
			binary.LittleEndian.PutUint16(list[6+14*k+12:], uint16(id))
			icons.children = append(icons.children, node{id: id, children: []node{{id: 1033, data: p.data}}})
		}
		lists.children = append(lists.children, node{id: uint32(7 + i), children: []node{{id: 1033, data: list}}})
	}
	return node{children: []node{icons, lists}}
}

// program is an .exe or .dll with a part for its code, which holds only zeros,
// and a part for its resources.
func program(wide bool, code int, resources []byte) []byte {
	directories, magic := 96, uint16(0x10b)
	if wide {
		directories, magic = 112, 0x20b
	}
	start := 0x400 + code
	out := make([]byte, start, start+len(resources))
	copy(out, "MZ")
	out[60] = 64
	copy(out[64:], "PE\x00\x00")
	out[64+6] = 2 // sections
	binary.LittleEndian.PutUint16(out[64+20:], uint16(directories+128))
	optional := out[88:]
	binary.LittleEndian.PutUint16(optional, magic)
	binary.LittleEndian.PutUint32(optional[directories-4:], 16)
	binary.LittleEndian.PutUint32(optional[directories+16:], resourceAddress)
	binary.LittleEndian.PutUint32(optional[directories+20:], uint32(len(resources)))
	for i, section := range []struct {
		name                    string
		address, length, offset int
	}{{".text", codeAddress, code, 0x400}, {".rsrc", resourceAddress, len(resources), start}} {
		head := optional[directories+128+40*i:]
		copy(head, section.name)
		binary.LittleEndian.PutUint32(head[8:], uint32(section.length))
		binary.LittleEndian.PutUint32(head[12:], uint32(section.address))
		binary.LittleEndian.PutUint32(head[16:], uint32(section.length))
		binary.LittleEndian.PutUint32(head[20:], uint32(section.offset))
	}
	return append(out, resources...)
}

func programWith(wide bool, groups ...[]picture) []byte {
	resources, _ := appendNode(nil, iconTree(groups...))
	return program(wide, 0, resources)
}
