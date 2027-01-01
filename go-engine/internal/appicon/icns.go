// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"path"
	"strings"
)

// icnsSides are the entries of an .icns file that can hold a PNG, with the pixels of a side. JPEG 2000 in
// them is passed over.
var icnsSides = map[string]int{
	"icp4": 16, "icp5": 32, "icp6": 64, "ic07": 128, "ic08": 256, "ic09": 512, "ic10": 1024,
	"ic11": 32, "ic12": 64, "ic13": 256, "ic14": 512,
}

// icnsPixels are the entries with plain colours, from before macOS 10.7, and icnsMasks those that say how
// much of each pixel shows. An icon without a PNG can have them alone.
var (
	icnsPixels = map[string]int{"is32": 16, "il32": 32, "ih32": 48, "it32": 128}
	icnsMasks  = map[string]int{"s8mk": 16, "l8mk": 32, "h8mk": 48, "t8mk": 128}
)

// FromMacApp gives the icon of an app on a Mac. folder is its .app folder, and icon is CFBundleIconFile from its
// Info.plist, which can leave out the end .icns.
func FromMacApp(folder, icon string) ([]byte, error) {
	if !plainFileName(icon) {
		return nil, errKind
	}
	if !strings.EqualFold(path.Ext(icon), ".icns") {
		icon += ".icns"
	}
	return readInside(folder, "Contents/Resources/"+icon)
}

// icnsPicture gives the bytes of the best PNG in an .icns file: the smallest one that needs no enlargement,
// else the largest. Without a PNG it is the largest one with plain colours. It reads only the heads of the others, so a file can be larger than maxRead.
func icnsPicture(s *source) ([]byte, error) {
	const head = 8 // the kind and the length of an entry, and of the file itself
	var start, length int64
	best := 0
	type part struct{ start, length int64 }
	pixels, masks := map[int]part{}, map[int]part{}
	for at, count := int64(head), 0; at < s.size; count++ {
		if count == maxPictures {
			return nil, errSize
		}
		entry, err := s.read(at, head)
		if err != nil {
			return nil, err
		}
		all := int64(binary.BigEndian.Uint32(entry[4:]))
		if all < head || all > s.size-at {
			return nil, errSize
		}
		if side := icnsPixels[string(entry[:4])]; side > 0 {
			pixels[side] = part{at + head, all - head}
		} else if side := icnsMasks[string(entry[:4])]; side > 0 {
			masks[side] = part{at + head, all - head}
		}
		side := icnsSides[string(entry[:4])]
		if side >= maxSide {
			side = 2*maxSourceSide - side
		}
		if side > best && all >= head+4 {
			if mark, err := s.read(at+head, 4); err != nil {
				return nil, err
			} else if isPNG(mark) {
				best, start, length = side, at+head, all-head
			}
		}
		at += all
	}
	if best > 0 {
		return s.read(start, length)
	}
	for side := range pixels {
		if _, there := masks[side]; there {
			best = max(best, side)
		}
	}
	if best == 0 {
		return nil, errKind
	}
	colours, err := s.read(pixels[best].start, pixels[best].length)
	if err != nil {
		return nil, err
	}
	mask, err := s.read(masks[best].start, masks[best].length)
	if err != nil {
		return nil, err
	}
	return plainPicture(best, colours, mask)
}

// plainPicture makes a PNG of the entries with plain colours: all red values, then the green and the blue ones,
// each packed as runs. The largest size has four empty bytes before them.
func plainPicture(side int, colours, mask []byte) ([]byte, error) {
	if side == 128 && len(colours) >= 4 {
		colours = colours[4:]
	}
	count := side * side
	values := make([]byte, 0, 3*count+130)
	for len(colours) > 1 && len(values) < 3*count {
		n := int(colours[0])
		if n >= 128 {
			values = append(values, bytes.Repeat(colours[1:2], n-125)...)
			colours = colours[2:]
			continue
		}
		n = min(n+1, len(colours)-1)
		values = append(values, colours[1:1+n]...)
		colours = colours[1+n:]
	}
	if len(values) < 3*count || len(mask) < count {
		return nil, errSize
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range count {
		copy(img.Pix[4*i:], []byte{values[i], values[count+i], values[2*count+i], mask[i]})
	}
	var picture bytes.Buffer
	err := png.Encode(&picture, img)
	return picture.Bytes(), err
}
