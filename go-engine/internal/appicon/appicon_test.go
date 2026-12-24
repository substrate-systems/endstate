// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func written(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadGivesAPNGWithinTheLimits(t *testing.T) {
	large := picture{256, 32, pngBytes(t, drawn(256, 256))}
	small := picture{32, 32, bitmap(32, 32, true)}
	other := picture{16, 32, bitmap(16, 32, true)}
	for name, test := range map[string]struct {
		file          string
		data          []byte
		index         int
		width, height int
	}{
		"small PNG":                     {"a.png", pngBytes(t, drawn(40, 40)), 0, 40, 40},
		"large PNG":                     {"a.png", pngBytes(t, drawn(1024, 512)), 0, 128, 64},
		"ico with a PNG picture":        {"a.ico", ico(small, large, other), 0, 128, 128},
		"ico with bitmaps":              {"a.ico", ico(other, small), 0, 32, 32},
		"bitmap with 24 bits":           {"a.ico", ico(picture{32, 24, bitmap(32, 24, false)}), 0, 32, 32},
		"bitmap with 8 bits":            {"a.ico", ico(picture{32, 8, bitmap(32, 8, false)}), 0, 32, 32},
		"bitmap with 4 bits":            {"a.ico", ico(picture{20, 4, bitmap(20, 4, false)}), 0, 20, 20},
		"32 bits without transparency":  {"a.ico", ico(picture{32, 32, bitmap(32, 32, false)}), 0, 32, 32},
		"more colours at the same size": {"a.ico", ico(picture{32, 4, []byte("not read")}, small), 0, 32, 32},
		"exe with 32 bits":              {"a.exe", programWith(false, []picture{other, large}, []picture{small}), 0, 128, 128},
		"dll with 64 bits":              {"a.dll", programWith(true, []picture{small}), 0, 32, 32},
		"the size that needs least":     {"a.ico", ico(picture{256, 32, []byte("not read")}, picture{128, 32, bitmap(128, 32, true)}, small), 0, 128, 128},
		"second group of a program":     {"a.exe", programWith(true, []picture{small}, []picture{other}), 1, 16, 16},
		"group of a program by its ID":  {"a.exe", programWith(true, []picture{small}, []picture{other}), -8, 16, 16},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := read(written(t, test.file, test.data), test.index)
			if err != nil {
				t.Fatal(err)
			}
			wantDrawn(t, got, test.width, test.height)
			if len(got) > 64<<10 {
				t.Errorf("the PNG has %d bytes", len(got))
			}
		})
	}
}

// A bitmap with one bit for each pixel has a palette of two colours.
func TestReadGivesABitmapWithTwoColours(t *testing.T) {
	data := bitmap(8, 8, false)[:40]
	data[14], data[32] = 1, 0 // no number of colours means all of them
	data = append(data, 0, 0, 255, 0, 255, 0, 0, 0)
	for range 8 {
		data = append(data, 0x0f, 0, 0, 0)
	}
	got, err := read(written(t, "a.ico", ico(picture{8, 1, append(data, make([]byte, 8*4)...)})), 0)
	if err != nil {
		t.Fatal(err)
	}
	img := drawn(8, 8)
	for y := range 8 {
		for x := range 8 {
			img.SetNRGBA(x, y, []color.NRGBA{red, blue}[x/4])
		}
	}
	if !bytes.Equal(got, pngBytes(t, img)) {
		t.Error("the picture is not red on the left and blue on the right")
	}
}

// A program can be much larger than the limit: only its icon is read.
func TestReadTakesAnIconFromALargeProgram(t *testing.T) {
	resources, _ := appendNode(nil, iconTree([]picture{{32, 32, bitmap(32, 32, true)}}))
	got, err := read(written(t, "a.exe", program(true, 3<<20, resources)), 0)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 32, 32)
}

// The answer is a new picture: nothing else that the file held is in it.
func TestReadWritesANewPNG(t *testing.T) {
	marker := []byte("text of a stranger")
	data := withChunk(pngBytes(t, drawn(40, 40)), "tEXt", append([]byte("Comment\x00"), marker...))
	got, err := read(written(t, "a.png", append(data, marker...)), 0)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 40, 40)
	if bytes.Contains(got, marker) {
		t.Error("the answer holds text of the file")
	}
}

// withChunk puts a chunk after the head of a PNG.
func withChunk(data []byte, kind string, content []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(content)))
	chunk = append(append(chunk, kind...), content...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append(append(bytes.Clone(data[:33]), chunk...), data[33:]...)
}

// claimedPNG says that a small PNG has other sides.
func claimedPNG(t *testing.T, width, height uint32) []byte {
	data := pngBytes(t, drawn(4, 4))
	binary.BigEndian.PutUint32(data[16:], width)
	binary.BigEndian.PutUint32(data[20:], height)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func patched(data []byte, at int, value uint32) []byte {
	data = bytes.Clone(data)
	binary.LittleEndian.PutUint32(data[at:], value)
	return data
}

// noise cannot be compressed, so its PNG is larger than its pixels.
func noise(side int) *image.NRGBA {
	img, random := image.NewNRGBA(image.Rect(0, 0, side, side)), rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Uint32())
	}
	return img
}

func TestReadRefusesABadFileAtASmallCost(t *testing.T) {
	icon := picture{32, 32, bitmap(32, 32, true)}
	bits, small := bitmap(32, 32, true), pngBytes(t, drawn(8, 8))
	tree, _ := appendNode(nil, iconTree([]picture{icon}))
	exe := program(true, 0, tree)
	const resources = 0x400 // where the resources of exe start: two types, first the icons
	groups := resources + int(binary.LittleEndian.Uint32(tree[16+8+4:])&^(1<<31))
	group := binary.LittleEndian.Uint32(exe[groups+16+4:]) &^ (1 << 31)
	leaf := binary.LittleEndian.Uint32(exe[resources+int(group)+16+4:])

	manyGroups := make([][]picture, 1<<14+1)
	for i := range manyGroups {
		manyGroups[i] = []picture{{8, 1, nil}}
	}
	manyGroups[0] = []picture{icon}

	for name, data := range map[string][]byte{
		"empty":                             {},
		"SVG":                               []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"/>`),
		"script":                            []byte("#!/bin/sh\ntrue\n"),
		"text":                              []byte("MZ is how this text starts, and it goes on until it is longer than a header of a program."),
		"PNG that claims 60,000 pixels":     claimedPNG(t, 60000, 60000),
		"PNG that claims one long row":      claimedPNG(t, 1<<30, 1),
		"PNG just over the limit":           pngBytes(t, image.NewGray(image.Rect(0, 0, 1025, 1))),
		"PNG file over the limit":           append(pngBytes(t, drawn(8, 8)), make([]byte, 1<<20)...),
		"answer over the limit":             pngBytes(t, noise(128)),
		"bitmap that claims 60,000 pixels":  ico(picture{32, 32, patched(patched(bits, 4, 60000), 8, 120000)}),
		"bitmap with no width":              ico(picture{32, 32, patched(bits, 4, 0)}),
		"bitmap with a negative height":     ico(picture{32, 32, patched(bits, 8, 1<<32-64)}),
		"bitmap with a width of 31 bits":    ico(picture{32, 32, patched(bits, 4, 1<<31-1)}),
		"bitmap with a compression":         ico(picture{32, 32, patched(bits, 16, 1)}),
		"bitmap with 7 bits":                ico(picture{32, 32, patched(bits, 12, 7<<16)}),
		"bitmap with 4 billion colours":     ico(picture{32, 32, patched(bits, 32, 1<<32-1)}),
		"bitmap with a colour not listed":   ico(picture{32, 8, patched(bitmap(32, 8, false), 32, 1)}),
		"bitmap without its pixels":         ico(picture{32, 32, bits[:200]}),
		"bitmap that is no icon":            bits,
		"bitmap without its mask":           ico(picture{32, 24, bitmap(32, 24, false)[:40+32*32*3]}),
		"ico without pictures":              ico(),
		"ico with 65,535 pictures":          append(patched(ico(icon), 4, 0xffff), make([]byte, 1<<20-8192)...),
		"ico with 257 pictures":             ico(slices.Repeat([]picture{icon}, 257)...),
		"picture after the end":             patched(ico(icon), 6+12, 1<<31),
		"picture larger than the file":      patched(ico(icon), 6+8, 1<<32-1),
		"picture larger than the limit":     append(patched(ico(icon), 6+8, 2<<20), make([]byte, 3<<20)...),
		"program with a header at the end":  patched(exe, 60, 1<<32-1),
		"program for an older Windows":      patched(exe, 64, 'N'|'E'<<8),
		"picture and list over the limit":   ico(picture{32, 32, withChunk(small, "tEXt", make([]byte, 1<<20-10-len(small)-12))}),
		"program with no resources":         patched(exe, 64+24+112+16, 0),
		"resources after the end":           patched(exe, 64+24+112+16, 1<<32-1),
		"section after the end":             patched(exe, 64+24+112+128+40+20, 1<<32-1),
		"types that name themselves":        patched(patched(exe, resources+16+4, 1<<31), resources+24+4, 1<<31),
		"groups that name themselves":       patched(exe, groups+16+4, 1<<31|uint32(groups-resources)),
		"group that names itself":           patched(exe, resources+int(group)+16+4, 1<<31|group),
		"folder where the group should be":  patched(exe, resources+int(group)+16+4, 1<<31|leaf),
		"icon where a folder should be":     patched(exe, resources+24+4, leaf),
		"folder after the end":              patched(exe, resources+24+4, 1<<32-1),
		"group with 257 pictures":           programWith(true, slices.Repeat([]picture{icon}, 257)),
		"program with 16,385 groups":        programWith(true, manyGroups...),
		"program with 97 sections":          patched(exe, 64+4, 97<<16),
		"program with 2 directories":        patched(exe, 64+24+108, 2),
		"65,535 types":                      append(patched(exe, resources+12, 0xffff<<16), make([]byte, 1<<20-65536)...),
		"group after the end":               patched(exe, resources+int(leaf), 1<<32-1),
		"group larger than the file":        patched(exe, resources+int(leaf)+4, 1<<32-1),
		"group with an icon that is absent": patched(exe, resources+int(leaf)+16+6+10, 99<<16),
		"group without icons":               patched(exe, resources+int(leaf)+16+4, 0),
	} {
		t.Run(name, func(t *testing.T) {
			path := written(t, "a.exe", data)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			got, err := read(path, 0)
			if err == nil {
				t.Errorf("an answer of %d bytes, want an error", len(got))
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("it took %v", took)
			}
			runtime.ReadMemStats(&after)
			if used := after.TotalAlloc - before.TotalAlloc; used > 16<<20 {
				t.Errorf("it took %d MiB of memory", used>>20)
			}
		})
	}
}

func TestReadRefusesAGroupThatIsNotThere(t *testing.T) {
	path := written(t, "a.exe", programWith(true, []picture{{32, 32, bitmap(32, 32, true)}}))
	for _, index := range []int{1, -1, -8, math.MaxInt, math.MinInt} {
		if _, err := read(path, index); err == nil {
			t.Errorf("group %d gives an icon, and the program has only one with the ID 7", index)
		}
	}
}

// Every file that ends too early costs only the icon.
func TestReadRefusesACutFile(t *testing.T) {
	icon := picture{16, 8, bitmap(16, 8, false)}
	for name, data := range map[string][]byte{
		"png": pngBytes(t, drawn(16, 16)),
		"ico": ico(icon),
		"exe": programWith(false, []picture{icon}),
	} {
		for length := range len(data) - 3 { // up to 3 bytes at the end only fill up
			if _, err := convert(bytes.NewReader(data[:length]), int64(length), 0); err == nil {
				t.Fatalf("%s with %d of %d bytes gives an icon", name, length, len(data))
			}
		}
	}
}

// A file that gets shorter while it is read is a cut file too.
func TestReadRefusesAFileThatGetsShorter(t *testing.T) {
	data := pngBytes(t, drawn(16, 16))
	if _, err := convert(bytes.NewReader(data[:40]), int64(len(data)), 0); err == nil {
		t.Error("a file without its end gives an icon")
	}
}

func TestReadRefusesAFolder(t *testing.T) {
	if _, err := read(t.TempDir(), 0); err == nil {
		t.Error("a folder gives an icon")
	}
}

func FuzzICO(f *testing.F) {
	small := picture{8, 32, bitmap(8, 32, true)}
	f.Add(ico(small, picture{8, 4, bitmap(8, 4, false)}))
	f.Add(ico(picture{8, 24, bitmap(8, 24, false)}))
	f.Add(ico(picture{8, 32, pngBytes(f, drawn(8, 8))}))
	f.Fuzz(func(t *testing.T, data []byte) { convertAnything(t, data, 0) })
}

func FuzzProgram(f *testing.F) {
	small := picture{8, 32, bitmap(8, 32, true)}
	f.Add(programWith(true, []picture{small}, []picture{small}), 1)
	f.Add(programWith(false, []picture{small}), -7)
	f.Fuzz(convertAnything)
}

func convertAnything(t *testing.T, data []byte, index int) {
	got, err := convert(bytes.NewReader(data), int64(len(data)), index)
	if err != nil {
		return
	}
	if config, err := png.DecodeConfig(bytes.NewReader(got)); err != nil || config.Width > 128 || config.Height > 128 || len(got) > 64<<10 {
		t.Errorf("an answer of %d bytes with %d x %d pixels, %v", len(got), config.Width, config.Height, err)
	}
}
