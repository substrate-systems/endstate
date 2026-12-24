// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"encoding/binary"
	"image"
	"image/color"
)

// maxPictures is far above any real icon, which has one picture for each size
// and number of colours.
const maxPictures = 256

var u16, u32 = binary.LittleEndian.Uint16, binary.LittleEndian.Uint32

// icoPicture gives the bytes of the best picture in an .ico file.
func icoPicture(s *source) ([]byte, error) {
	head, err := s.read(0, 6)
	if err != nil {
		return nil, err
	}
	count := int64(u16(head[4:]))
	if count > maxPictures {
		return nil, errSize
	}
	list, err := s.read(6, count*16)
	if err != nil {
		return nil, err
	}
	entry := best(list, 16)
	if entry == nil {
		return nil, errKind
	}
	return s.read(int64(u32(entry[12:])), int64(u32(entry[8:])))
}

// best chooses from a list of pictures the smallest one that needs no
// enlargement, else the largest, and of two such the one with more colours. An
// .ico file and an icon group start their entries alike: width, height, number
// of colours, zero, planes, bits, length.
func best(list []byte, stride int) (entry []byte) {
	bestRank := -1
	for ; len(list) >= stride; list = list[stride:] {
		side := int(list[0])
		if side == 0 {
			side = 256
		}
		if side >= maxSide {
			side = 1024 - side
		}
		if rank := side<<16 | int(u16(list[6:])); rank > bestRank {
			bestRank, entry = rank, list[:stride]
		}
	}
	return entry
}

// decodeBitmap reads a bitmap as an icon keeps it: a header of 40 bytes, the
// palette, the pixels from the last row to the first, and a mask with one bit
// for each pixel. Its height counts the pixels and the mask.
func decodeBitmap(data []byte) (image.Image, error) {
	if len(data) < 40 || u32(data) != 40 || u32(data[16:]) != 0 {
		return nil, errKind
	}
	width, height := int(int32(u32(data[4:]))), int(int32(u32(data[8:])))/2
	bits, colours := int(u16(data[14:])), int64(u32(data[32:]))
	if !sidesAllowed(width, height) {
		return nil, errSize
	}
	switch bits {
	case 1, 4, 8:
		if colours == 0 {
			colours = 1 << bits
		}
	case 24, 32:
	default:
		return nil, errKind
	}
	if colours > 256 {
		return nil, errSize
	}
	stride, maskStride := (width*bits+31)/32*4, (width+31)/32*4
	start := 40 + 4*int(colours)
	if len(data) < start+stride*height {
		return nil, errSize
	}
	palette, pixels, mask := data[40:start], data[start:start+stride*height], data[start+stride*height:]

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	transparency := false
	for y := range height {
		row := pixels[(height-1-y)*stride:]
		for x := range width {
			c := row[x*bits/8:]
			if bits <= 8 {
				i := int(c[0]>>(8-bits-x*bits%8)) & (1<<bits - 1)
				if i >= int(colours) {
					return nil, errSize
				}
				c = palette[4*i:]
			}
			alpha := byte(255)
			if bits == 32 {
				alpha = c[3]
				transparency = transparency || alpha != 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: c[2], G: c[1], B: c[0], A: alpha})
		}
	}
	if transparency {
		return img, nil
	}
	if len(mask) < maskStride*height {
		return nil, errSize
	}
	for y := range height {
		row := mask[(height-1-y)*maskStride:]
		for x := range width {
			// A set bit hides the pixel.
			img.Pix[img.PixOffset(x, y)+3] = row[x/8]>>(7-x%8)&1 - 1
		}
	}
	return img, nil
}
