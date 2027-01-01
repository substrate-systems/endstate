// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"encoding/binary"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type icnsEntry struct {
	kind string
	data []byte
}

func icns(entries ...icnsEntry) []byte {
	out := []byte("icns\x00\x00\x00\x00")
	for _, e := range entries {
		out = binary.BigEndian.AppendUint32(append(out, e.kind...), uint32(8+len(e.data)))
		out = append(out, e.data...)
	}
	binary.BigEndian.PutUint32(out[4:], uint32(len(out)))
	return out
}

// macApp is an app whose icon file has this name and these bytes.
func macApp(t *testing.T, name string, data []byte) string {
	t.Helper()
	app := filepath.Join(t.TempDir(), "Tile.app")
	resources := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(resources, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resources, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestFromMacAppTakesTheNamedFile(t *testing.T) {
	picture := icns(icnsEntry{"icp5", pngBytes(t, drawn(32, 32))})
	app := macApp(t, "Tile 2.0.icns", picture)
	if err := os.WriteFile(filepath.Join(app, "Contents", "Outside.icns"), picture, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Tile 2.0", "Tile 2.0.icns"} {
		got, err := FromMacApp(app, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wantDrawn(t, got, 32, 32)
	}
	for _, name := range []string{"", "Other", "../Outside", `..\Outside`, "/etc/Outside", "a\x00b"} {
		if _, err := FromMacApp(app, name); err == nil {
			t.Errorf("%q gives an icon", name)
		}
	}
}

func TestFromMacAppChoosesThePicture(t *testing.T) {
	entry := func(kind string, side int) icnsEntry { return icnsEntry{kind, pngBytes(t, drawn(side, side))} }
	jpeg := icnsEntry{"ic07", []byte("\x00\x00\x00\x0cjP  \r\n\x87\n")}
	for name, test := range map[string]struct {
		entries []icnsEntry
		side    int
	}{
		"the usual size":        {[]icnsEntry{{"ic08", noPNG}, entry("icp4", 16), entry("ic07", 128), {"ic08", noPNG}}, 128},
		"a larger one":          {[]icnsEntry{entry("ic12", 64), {"ic09", []byte("\x89PNG")}, entry("ic13", 256)}, 128},
		"the largest small one": {[]icnsEntry{entry("ic11", 32), entry("ic12", 64), entry("icp4", 16)}, 64},
		"beside JPEG 2000":      {[]icnsEntry{jpeg, {"TOC ", nil}, entry("icp5", 32)}, 32},
		"in a large file":       {[]icnsEntry{{"ic10", append([]byte("\x89PNG"), make([]byte, maxRead)...)}, entry("ic08", 256)}, 128},
	} {
		got, err := FromMacApp(macApp(t, "a.icns", icns(test.entries...)), "a")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		wantDrawn(t, got, test.side, test.side)
	}
}

// packed gives the values of one colour as runs and as single bytes.
func packed(values []byte) (out []byte) {
	for len(values) > 0 {
		run := 1
		for run < len(values) && run < 130 && values[run] == values[0] {
			run++
		}
		if run >= 3 {
			out = append(out, byte(run+125), values[0])
		} else {
			run = min(2, len(values))
			out = append(append(out, byte(run-1)), values[:run]...)
		}
		values = values[run:]
	}
	return out
}

func TestFromMacAppReadsPlainColours(t *testing.T) {
	old := func(pixels, mask string, side int) []icnsEntry {
		img := drawn(side, side)
		var colours [3][]byte
		var shows []byte
		for y := range side {
			for x := range side {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				colours[0], colours[1], colours[2] = append(colours[0], c.R), append(colours[1], c.G), append(colours[2], c.B)
				shows = append(shows, c.A)
			}
		}
		var data []byte
		if side == 128 {
			data = make([]byte, 4)
		}
		for _, one := range colours {
			data = append(data, packed(one)...)
		}
		return []icnsEntry{{pixels, data}, {mask, shows}}
	}
	large, small := old("it32", "t8mk", 128), old("il32", "l8mk", 32)
	for name, test := range map[string]struct {
		entries []icnsEntry
		side    int
	}{
		"the largest":        {slices.Concat(small, large, []icnsEntry{{"icl8", make([]byte, 1024)}}), 128},
		"one without a mask": {append(small, large[0]), 32},
		"beside a PNG":       {append(small, icnsEntry{"icp4", pngBytes(t, drawn(16, 16))}), 16},
	} {
		got, err := FromMacApp(macApp(t, "a.icns", icns(test.entries...)), "a")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		wantDrawn(t, got, test.side, test.side)
	}
	for name, entries := range map[string][]icnsEntry{
		"cut colours": {{"it32", large[0].data[:len(large[0].data)/2]}, large[1]},
		"cut mask":    {large[0], {"t8mk", large[1].data[:9]}},
		"no colours":  {{"it32", nil}, large[1]},
	} {
		if _, err := FromMacApp(macApp(t, "a.icns", icns(entries...)), "a"); !errors.Is(err, errSize) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

var noPNG = []byte("no picture")

func TestFromMacAppRefusesABadFile(t *testing.T) {
	small := icnsEntry{"icp4", pngBytes(t, drawn(16, 16))}
	good := icns(small)
	withLength := func(length uint32) []byte {
		data := slices.Clone(good)
		binary.BigEndian.PutUint32(data[12:], length)
		return data
	}
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"nothing in it":     {icns(), errKind},
		"no known entry":    {icns(icnsEntry{"is32", make([]byte, 768)}), errKind},
		"length of nothing": {withLength(0), errSize},
		"length too long":   {withLength(uint32(len(good))), errSize},
		"largest length":    {withLength(1<<32 - 1), errSize},
		"cut head":          {append(slices.Clone(good), "ic0"...), errSize},
		"many entries":      {icns(append(slices.Repeat([]icnsEntry{{"junk", nil}}, maxPictures), small)...), errSize},
		"large picture":     {icns(icnsEntry{"ic10", append([]byte("\x89PNG"), make([]byte, maxRead)...)}), errSize},
		"many pixels":       {icns(icnsEntry{"ic10", claimedPNG(t, maxSourceSide+1, 16)}), errSize},
	} {
		if _, err := FromMacApp(macApp(t, "a.icns", test.data), "a"); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
}
