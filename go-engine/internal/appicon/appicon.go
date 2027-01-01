// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package appicon reads the icon of an installed app from data on this computer.
//
// Every icon file is input from a stranger. The package runs and loads none of
// them, checks each size before it allocates, and answers with a PNG that it
// wrote itself.
package appicon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
)

const (
	// maxRead is all that one icon may cost to read. A program can be larger,
	// because only its icon is read. AppStream data has the same limit after it
	// is unpacked.
	maxRead = 1 << 20
	// maxSourceSide bounds the pixels that a small file can make the engine
	// decode. Icons with more pixels are not in use.
	maxSourceSide = 1024
	// maxSide and MaxBytes are the size that a reader of the answer can rely on.
	maxSide  = 128
	MaxBytes = 64 << 10
)

var (
	errKind = errors.New("not a kind of icon file that is read")
	errSize = errors.New("the icon file claims a size outside its limits")
)

// read gives the icon in an icon file or a program on a local drive. index chooses the icon group
// of a program, as in DisplayIcon: a position, or a resource ID when negative.
func read(path string, index int) ([]byte, error) {
	f, err := openLocal(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	head := make([]byte, 4)
	if info.Mode().IsRegular() {
		if _, err := f.ReadAt(head, 0); err != nil {
			return nil, err
		}
	}
	if isPNG(head) {
		return nil, errKind // Windows shows none that a file is by itself, only one inside an icon
	}
	return readOpen(f, index)
}

func readOpen(f *os.File, index int) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errKind
	}
	return convert(f, info.Size(), index)
}

// FromSave decodes the icon of a save and writes it anew. A save holds only what this package
// gave, so any other picture is refused.
func FromSave(data []byte) ([]byte, error) {
	claim, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes || claim.Width > maxSide || claim.Height > maxSide {
		return nil, errSize
	}
	return convert(bytes.NewReader(data), int64(len(data)), 0)
}

func convert(file io.ReaderAt, size int64, index int) ([]byte, error) {
	s := &source{file: file, size: size, left: maxRead}
	head, err := s.read(0, 4)
	if err != nil {
		return nil, err
	}
	var data []byte
	switch {
	case isPNG(head):
		data, err = s.read(0, size)
	case bytes.Equal(head, []byte{0, 0, 1, 0}):
		data, err = icoPicture(s)
	case string(head) == "icns":
		data, err = icnsPicture(s)
	case string(head[:2]) == "MZ":
		data, err = programPicture(s, index)
	default:
		err = errKind
	}
	if err != nil {
		return nil, err
	}
	img, err := decode(data)
	if err != nil {
		return nil, err
	}
	var answer bytes.Buffer
	if err := png.Encode(&answer, shrink(img)); err != nil {
		return nil, err
	}
	if answer.Len() > MaxBytes {
		return nil, errSize
	}
	return answer.Bytes(), nil
}

// source hands out parts of a file until the limit for one icon is used up. It
// checks a part before it allocates it, and every loop of the readers takes its
// input from here, so no claim in a file can cost more than maxRead.
type source struct {
	file       io.ReaderAt
	size, left int64
}

func (s *source) read(offset, length int64) ([]byte, error) {
	if offset < 0 || length < 0 || length > s.left || offset > s.size-length {
		return nil, errSize
	}
	s.left -= length
	data := make([]byte, length)
	_, err := io.ReadFull(io.NewSectionReader(s.file, offset, length), data)
	return data, err
}

func isPNG(data []byte) bool { return bytes.HasPrefix(data, []byte("\x89PNG")) }

// decode reads one picture. An .ico file and a program hold the same two kinds.
func decode(data []byte) (image.Image, error) {
	if !isPNG(data) {
		return decodeBitmap(data)
	}
	claim, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if !sidesAllowed(claim.Width, claim.Height) {
		return nil, errSize
	}
	return png.Decode(bytes.NewReader(data))
}

func sidesAllowed(width, height int) bool {
	return width > 0 && height > 0 && width <= maxSourceSide && height <= maxSourceSide
}

// shrink copies a picture. When a side is longer than maxSide, each new pixel is
// the average of the pixels that it covers.
func shrink(img image.Image) *image.NRGBA {
	from := img.Bounds()
	width, height := from.Dx(), from.Dy()
	if longest := max(width, height); longest > maxSide {
		width, height = max(1, width*maxSide/longest), max(1, height*maxSide/longest)
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom := y*from.Dy()/height, (y+1)*from.Dy()/height
		for x := range width {
			left, right := x*from.Dx()/width, (x+1)*from.Dx()/width
			var sum [4]uint32
			for fy := top; fy < bottom; fy++ {
				for fx := left; fx < right; fx++ {
					r, g, b, a := img.At(from.Min.X+fx, from.Min.Y+fy).RGBA()
					sum[0], sum[1], sum[2], sum[3] = sum[0]+r, sum[1]+g, sum[2]+b, sum[3]+a
				}
			}
			n := uint32((bottom - top) * (right - left))
			out.Set(x, y, color.RGBA64{uint16(sum[0] / n), uint16(sum[1] / n), uint16(sum[2] / n), uint16(sum[3] / n)})
		}
	}
	return out
}
