// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// lookIcon gives a square PNG of one colour, so that each icon of a test is another one.
func lookIcon(t *testing.T, shade uint8, side int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 0xff
		if i%4 == 0 {
			img.Pix[i] = shade
		}
	}
	return pngOf(t, img)
}

func pngOf(t *testing.T, img image.Image) string {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// shades says what the looks show: the maker, and the shade of the icon or - without one.
func shades(t *testing.T, looks map[string]Look) map[string]string {
	t.Helper()
	got := map[string]string{}
	for id, look := range looks {
		got[id] = look.Maker + "/-"
		if look.Icon != nil {
			img, err := png.Decode(bytes.NewReader(look.Icon))
			if err != nil {
				t.Fatalf("%s: %v", id, err)
			}
			got[id] = fmt.Sprintf("%s/%d", look.Maker, color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA).R)
		}
	}
	return got
}

// The manifest says what a computer must have. What an app looks like is beside it, so it
// changes neither the manifest nor its hash.
func TestASaveHoldsItsLooksBesideTheManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"saved","apps":[{"id":"studio","refs":{"windows":"Example.Studio"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	save := func(looks map[string]Look) (string, []byte) {
		out := filepath.Join(t.TempDir(), "saved.endstate")
		if _, err := CreateCaptureBundle(CaptureBundleRequest{ManifestPath: path, OutputPath: out, Looks: looks}); err != nil {
			t.Fatal(err)
		}
		data, err := manifest.ReadBundleManifest(out)
		if err != nil {
			t.Fatal(err)
		}
		return out, data
	}
	without, plain := save(map[string]Look{"studio": {}})
	with, same := save(map[string]Look{
		"studio":    {Maker: "Example Studio", Icon: []byte(lookIcon(t, 7, 48))},
		"../../nas": {Icon: []byte(lookIcon(t, 9, 128))},
		"notes":     {Maker: "Vendor"},
		"cards":     {Maker: strings.Repeat("x", 300) + "\n"},
	})
	if !bytes.Equal(plain, same) {
		t.Errorf("manifest = %s\nwithout looks %s", same, plain)
	}
	if names := rawNames(t, without); slices.ContainsFunc(names, func(name string) bool { return strings.Contains(name, "look") }) {
		t.Errorf("a save without looks holds %q", names)
	}
	if names := rawNames(t, with); !slices.Equal(names, []string{"app-looks/", "app-looks/1.png", "app-looks/2.png", "app-looks/index.json", "manifest.jsonc", "metadata.json"}) {
		t.Errorf("a save holds %q", names)
	}
	ids := []string{"studio", "../../nas", "notes", "cards", "not there"}
	if got, want := shades(t, ReadLooks(with, ids, true)), map[string]string{"studio": "Example Studio/7", "../../nas": "/9", "notes": "Vendor/-"}; !maps.Equal(got, want) {
		t.Errorf("looks = %q, want %q", got, want)
	}
	if got, want := shades(t, ReadLooks(with, ids[:1], false)), map[string]string{"studio": "Example Studio/-"}; !maps.Equal(got, want) {
		t.Errorf("without icons = %q, want %q", got, want)
	}
	if got := ReadLooks(without, ids, true); len(got) != 0 {
		t.Errorf("a save without looks gives %q", got)
	}
}

func rawNames(t *testing.T, path string) (names []string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	slices.Sort(names)
	return names
}

const twoLooks = `{"apps":{"good":{"maker":"Vendor","icon":"1.png"},"bad":{"maker":"Other","icon":"2.png"}}}`

// strangerSave gives a save with two looks, of which each test spoils one.
func strangerSave(t *testing.T, more ...[2]string) string {
	t.Helper()
	return writeArchive(t, append([][2]string{
		{"manifest.jsonc", `{"version":1,"name":"saved","apps":[]}`},
		{"app-looks/1.png", lookIcon(t, 1, 32)},
	}, more...)...)
}

// unpacked gives the manifest of the save as the desktop app unpacks it.
func unpacked(t *testing.T, path string) string {
	t.Helper()
	dir := t.TempDir()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if err := os.CopyFS(dir, archive); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "manifest.jsonc")
}

func TestALookOfAStrangerCostsOnlyItself(t *testing.T) {
	ids, onlyGood := []string{"good", "bad"}, map[string]string{"good": "Vendor/1", "bad": "Other/-"}
	index := func(icon string) [2]string {
		return [2]string{"app-looks/index.json", strings.Replace(twoLooks, "2.png", icon, 1)}
	}
	for name, entries := range map[string][][2]string{
		"missing":              {index("2.png")},
		"text":                 {index("2.png"), {"app-looks/2.png", "text"}},
		"cut":                  {index("2.png"), {"app-looks/2.png", lookIcon(t, 2, 32)[:80]}},
		"too many pixels":      {index("2.png"), {"app-looks/2.png", lookIcon(t, 2, 129)}},
		"too many bytes":       {index("2.png"), {"app-looks/2.png", lookIcon(t, 2, 32) + strings.Repeat("\x00", 1<<20)}},
		"a folder":             {index("2.png"), {"app-looks/2.png/a", "text"}},
		"beside the folder":    {index("../2.png"), {"2.png", lookIcon(t, 2, 32)}},
		"a name of its own":    {index("photo.png"), {"app-looks/photo.png", lookIcon(t, 2, 32)}},
		"below the folder":     {index("a/2.png"), {"app-looks/a/2.png", lookIcon(t, 2, 32)}},
		"another kind of name": {index("2.png\\n"), {"app-looks/2.png", lookIcon(t, 2, 32)}},
	} {
		save := strangerSave(t, entries...)
		for _, path := range []string{save, unpacked(t, save)} {
			if got := shades(t, ReadLooks(path, ids, true)); !maps.Equal(got, onlyGood) {
				t.Errorf("%s, %s: looks = %q, want %q", name, filepath.Base(path), got, onlyGood)
			}
		}
	}

	// A picture is given anew, without what else its file holds.
	extra := lookIcon(t, 2, 32) + "text of a stranger"
	look := ReadLooks(strangerSave(t, index("2.png"), [2]string{"app-looks/2.png", extra}), ids, true)["bad"]
	if look.Icon == nil || bytes.Contains(look.Icon, []byte("stranger")) {
		t.Errorf("icon = %q", look.Icon)
	}

	for name, maker := range map[string]string{"long": strings.Repeat("x", 257), "control characters": "a\\u001b[2J", "no text": " "} {
		save := strangerSave(t, [2]string{"app-looks/index.json", strings.Replace(twoLooks, "Other", maker, 1)}, [2]string{"app-looks/2.png", lookIcon(t, 2, 32)})
		if got, want := shades(t, ReadLooks(save, ids, true)), map[string]string{"good": "Vendor/1", "bad": "/2"}; !maps.Equal(got, want) {
			t.Errorf("maker %s: looks = %q, want %q", name, got, want)
		}
	}

	for name, entries := range map[string][][2]string{
		"no index":              nil,
		"no JSON":               {{"app-looks/index.json", "text"}},
		"a list":                {{"app-looks/index.json", "[]"}},
		"two indexes":           {index("1.png"), {"app-looks//index.json", twoLooks}},
		"an index that is long": {{"app-looks/index.json", twoLooks + strings.Repeat(" ", 1<<20)}},
	} {
		if got := ReadLooks(strangerSave(t, entries...), ids, true); len(got) != 0 {
			t.Errorf("%s: looks = %q", name, got)
		}
	}
	if got := ReadLooks(filepath.Join(t.TempDir(), "missing.endstate"), ids, true); len(got) != 0 {
		t.Errorf("no save: looks = %q", got)
	}
}

// An entry that is there twice says two things, and a link says where to read. The engine
// follows neither.
func TestALookThatIsALinkOrThereTwiceIsNotRead(t *testing.T) {
	ids, onlyGood := []string{"good", "bad"}, map[string]string{"good": "Vendor/1", "bad": "Other/-"}
	index := [2]string{"app-looks/index.json", twoLooks}
	for _, second := range []string{"app-looks/2.png", "app-looks//2.png", `app-looks\2.png`} {
		save := strangerSave(t, index, [2]string{"app-looks/2.png", lookIcon(t, 2, 32)}, [2]string{second, lookIcon(t, 3, 32)})
		if got := shades(t, ReadLooks(save, ids, true)); !maps.Equal(got, onlyGood) {
			t.Errorf("%s twice: looks = %q, want %q", second, got, onlyGood)
		}
	}

	path := strangerSave(t, index, [2]string{"app-looks/2.png", lookIcon(t, 2, 32)})
	linked := filepath.Join(t.TempDir(), "linked.endstate")
	rewriteArchive(t, path, linked, func(header *zip.FileHeader) {
		if header.Name == "app-looks/2.png" {
			header.SetMode(fs.ModeSymlink | 0o777)
		}
	})
	if got := shades(t, ReadLooks(linked, ids, true)); !maps.Equal(got, onlyGood) {
		t.Errorf("a link in the save: looks = %q, want %q", got, onlyGood)
	}

	folder := filepath.Join(filepath.Dir(unpacked(t, path)), "app-looks")
	secret := filepath.Join(t.TempDir(), "private.png")
	if err := os.WriteFile(secret, []byte(lookIcon(t, 9, 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{secret, "1.png"} {
		if err := os.Remove(filepath.Join(folder, "2.png")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(folder, "2.png")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if got := shades(t, ReadLooks(filepath.Join(filepath.Dir(folder), "manifest.jsonc"), ids, true)); !maps.Equal(got, onlyGood) {
			t.Errorf("a link to %s: looks = %q, want %q", filepath.Base(target), got, onlyGood)
		}
	}
	elsewhere := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := os.Symlink(folder, filepath.Join(filepath.Dir(elsewhere), "app-looks")); err != nil {
		t.Fatal(err)
	}
	if got := ReadLooks(elsewhere, ids, true); len(got) != 0 {
		t.Errorf("a folder that is a link: looks = %q", got)
	}
}

func rewriteArchive(t *testing.T, from, to string, change func(*zip.FileHeader)) {
	t.Helper()
	archive, err := zip.OpenReader(from)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, file := range archive.File {
		change(&file.FileHeader)
		if err := writer.Copy(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Every app can name the same large icon, so a small save could ask for a large answer.
func TestTheIconsOfASaveHaveOneLimit(t *testing.T) {
	img, random := image.NewNRGBA(image.Rect(0, 0, 120, 120)), rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Uint32())
	}
	var ids, rows []string
	for i := range 200 {
		ids = append(ids, fmt.Sprintf("app-%03d", i))
		rows = append(rows, fmt.Sprintf(`"app-%03d":{"maker":"Vendor","icon":"2.png"}`, i))
	}
	save := strangerSave(t, [2]string{"app-looks/index.json", `{"apps":{` + strings.Join(rows, ",") + `}}`}, [2]string{"app-looks/2.png", pngOf(t, img)})
	total, icons := 0, 0
	looks := ReadLooks(save, ids, true)
	for _, look := range looks {
		if total += len(look.Icon); look.Icon != nil {
			icons++
		}
	}
	if len(looks) != 200 || icons == 0 || icons == 200 || total > MaxIconBytes || total < MaxIconBytes-appicon.MaxBytes {
		t.Errorf("%d looks, %d icons with %d bytes", len(looks), icons, total)
	}
}

// The looks are for a screen, so an apply does not unpack them, and a damaged one cannot
// stop it.
func TestAnExtractionLeavesTheLooksOut(t *testing.T) {
	path := strangerSave(t, [2]string{"app-looks/index.json", twoLooks}, [2]string{"configs/studio/settings.ini", "size=2"}, [2]string{"app-looks.txt", "notes"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Replace(data, []byte(lookIcon(t, 1, 32)), bytes.Repeat([]byte{0xff}, len(lookIcon(t, 1, 32))), 1)
	if bytes.Equal(damaged, data) {
		// The archive packs its entries, so the first bytes after the name are changed.
		at := bytes.Index(data, []byte("app-looks/1.png")) + len("app-looks/1.png")
		damaged = bytes.Clone(data)
		copy(damaged[at:], bytes.Repeat([]byte{0xff}, 16))
	}
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(extractCaptureBundle(t, path))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"app-looks.txt", "configs", "manifest.jsonc"}) {
		t.Errorf("extracted %q", names)
	}
}

// A save whose apps change keeps the looks of those that stay, gets those of the new ones, and
// holds nothing of an app that went. Each icon is written anew, also a wrong one of the base.
func TestReplaceAppsMovesTheLooksWithTheirApps(t *testing.T) {
	base := writeArchive(t,
		[2]string{"manifest.jsonc", `{"version":1,"name":"saved","apps":[{"id":"good","refs":{"windows":"a"}},{"id":"bad","refs":{"windows":"b"}}]}`},
		[2]string{"app-looks/index.json", twoLooks}, [2]string{"app-looks/1.png", lookIcon(t, 1, 32) + "a text behind it"}, [2]string{"app-looks/2.png", lookIcon(t, 2, 32)},
		[2]string{"configs/tool/settings.json", "{}"})
	entry := []json.RawMessage{json.RawMessage(`{"id":"new","refs":{"windows":"c"}}`)}
	for name, tc := range map[string]struct {
		changes AppChanges
		want    map[string]string
		files   int
	}{
		"one goes":  {AppChanges{Remove: []string{"bad"}}, map[string]string{"good": "Vendor/1"}, 2},
		"both go":   {AppChanges{Remove: []string{"bad", "good"}, Add: entry}, map[string]string{}, 0},
		"one comes": {AppChanges{Add: entry, Looks: map[string]Look{"new": {"New", []byte(lookIcon(t, 3, 16))}}}, map[string]string{"good": "Vendor/1", "bad": "Other/2", "new": "New/3"}, 4},
		"another one with the ID of one that goes": {AppChanges{Remove: []string{"good"}, Add: []json.RawMessage{json.RawMessage(`{"id":"good","refs":{"windows":"d"}}`)}}, map[string]string{"bad": "Other/2"}, 2},
		"the same with a look": {AppChanges{Remove: []string{"good"}, Add: []json.RawMessage{json.RawMessage(`{"id":"good","refs":{"windows":"d"}}`)}, Looks: map[string]Look{"good": {Maker: "New"}}},
			map[string]string{"good": "New/-", "bad": "Other/2"}, 2},
		"another version": {AppChanges{Patch: []AppPatch{{"good", json.RawMessage(`{"version":"2"}`)}}},
			map[string]string{"good": "Vendor/1", "bad": "Other/2"}, 3},
	} {
		output := filepath.Join(t.TempDir(), "next.endstate")
		if err := ReplaceApps(base, output, tc.changes); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := shades(t, ReadLooks(output, []string{"good", "bad", "new"}, true)); !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
		names := rawNames(t, output)
		folder := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !IsLookEntry(name) })
		if len(folder) != tc.files || !slices.Contains(names, "configs/tool/settings.json") {
			t.Errorf("%s: the save holds %q, want %d files of looks", name, names, tc.files)
		}
	}
}

// The writer keeps to the limits too, so that a reader finds every icon of the save.
func TestASaveTakesNoIconBeyondTheLimits(t *testing.T) {
	looks := map[string]Look{"0": {"Large", make([]byte, appicon.MaxBytes+1)}}
	for i := 1; i <= 2*MaxIconBytes/appicon.MaxBytes; i++ {
		looks[fmt.Sprint(i)] = Look{"Some", make([]byte, appicon.MaxBytes)}
	}
	files, err := lookFiles(looks)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for name, data := range files {
		if name != lookIndex {
			total += len(data)
		}
	}
	if total != MaxIconBytes {
		t.Errorf("the icons have %d bytes, want %d", total, MaxIconBytes)
	}
}

// A reader takes no larger index, so a save that would write one would have no look at all.
func TestTheIndexOfLooksKeepsToItsLimit(t *testing.T) {
	looks, ids := map[string]Look{}, []string{}
	for i := range 4000 {
		id := fmt.Sprintf("app-%04d", i)
		ids = append(ids, id)
		looks[id] = Look{Maker: strings.Repeat("&", maxMaker), Icon: []byte("icon")}
	}
	files, err := lookFiles(looks)
	if err != nil {
		t.Fatal(err)
	}
	rows, limit := len(files)-1, int(maxLookIndex)
	if size := len(files[lookIndex]); size > limit || size < limit*99/100 {
		t.Errorf("the index has %d bytes, want nearly %d and no more", size, limit)
	}
	path := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := writeLooks(filepath.Dir(path), looks); err != nil {
		t.Fatal(err)
	}
	if read := ReadLooks(path, ids, false); len(read) != rows || read[ids[0]].Maker != looks[ids[0]].Maker {
		t.Errorf("%d looks are read, and the save has %d icons", len(read), rows)
	}
}

// The time of an answer has an end too, and what is there twice is not read.
func TestTheIconsOfASaveAreReadForALimitedTime(t *testing.T) {
	save := strangerSave(t, [2]string{"app-looks/index.json", twoLooks}, [2]string{"app-looks/2.png", lookIcon(t, 2, 32)})
	ids, all := []string{"good", "bad"}, map[string]string{"good": "Vendor/1", "bad": "Other/2"}
	if got := shades(t, ReadLooks(save, ids, true)); !maps.Equal(got, all) {
		t.Errorf("before the end: %q, want %q", got, all)
	}
	limit := MaxIconTime
	t.Cleanup(func() { MaxIconTime = limit })
	MaxIconTime = 0
	if got, want := shades(t, ReadLooks(save, ids, true)), map[string]string{"good": "Vendor/-", "bad": "Other/-"}; !maps.Equal(got, want) {
		t.Errorf("after the end: %q, want %q", got, want)
	}

	// A slow computer must not lose for good what a save has, so a new save takes over all of it.
	if got := shades(t, ReadLooksToKeep(save, ids)); !maps.Equal(got, all) {
		t.Errorf("for a new save: %q, want %q", got, all)
	}
	base, output := writeArchive(t,
		[2]string{"manifest.jsonc", `{"version":1,"name":"saved","apps":[{"id":"good","refs":{"windows":"a"}},{"id":"goes","refs":{"windows":"b"}}]}`},
		[2]string{"app-looks/index.json", twoLooks}, [2]string{"app-looks/1.png", lookIcon(t, 1, 32)}), filepath.Join(t.TempDir(), "next.endstate")
	if err := ReplaceApps(base, output, AppChanges{Remove: []string{"goes"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := shades(t, ReadLooksToKeep(output, ids)), map[string]string{"good": "Vendor/1"}; !maps.Equal(got, want) {
		t.Errorf("the changed save: %q, want %q", got, want)
	}
}

func TestAnAppThatIsInTheIndexTwiceHasNoLook(t *testing.T) {
	const good, bad = `"good":{"maker":"Vendor","icon":"1.png"}`, `"bad":{"maker":"Other","icon":"1.png"}`
	for name, index := range map[string]string{
		"twice":              `{"apps":{` + bad + `,` + good + `,` + bad + `}}`,
		"three times":        `{"apps":{` + bad + `,` + bad + `,` + good + `,` + bad + `}}`,
		"written with codes": `{"apps":{` + bad + `,` + good + `,"\u0062ad":{"maker":"Third"}}}`,
		"in two lists":       `{"apps":{` + bad + `},"apps":{` + good + `,` + bad + `}}`,
	} {
		save := strangerSave(t, [2]string{"app-looks/index.json", index})
		if got, want := shades(t, ReadLooks(save, []string{"good", "bad"}, true)), map[string]string{"good": "Vendor/1"}; !maps.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// The limit counts what the save holds, also when the icon that is written anew is smaller. So many
// small icons in large files cannot make the engine read without an end.
func TestTheLimitCountsTheFilesOfTheSave(t *testing.T) {
	icon := lookIcon(t, 5, 16)
	icon += strings.Repeat("x", appicon.MaxBytes-len(icon))
	var ids, rows []string
	for i := range 2 * MaxIconBytes / appicon.MaxBytes {
		ids = append(ids, fmt.Sprintf("app-%03d", i))
		rows = append(rows, fmt.Sprintf(`"app-%03d":{"icon":"2.png"}`, i))
	}
	save := strangerSave(t, [2]string{"app-looks/index.json", `{"apps":{` + strings.Join(rows, ",") + `}}`}, [2]string{"app-looks/2.png", icon})
	if got, want := len(ReadLooks(save, ids, true)), MaxIconBytes/appicon.MaxBytes; got != want {
		t.Errorf("%d icons were read, want %d", got, want)
	}
}

// A small file that names one ID or one icon many times takes no longer than what it names.
func TestWhatASaveNamesManyTimesIsReadOnce(t *testing.T) {
	const times = 20_000
	quick := func(t *testing.T, save string, ids []string) map[string]Look {
		t.Helper()
		done := make(chan map[string]Look, 1)
		go func() { done <- ReadLooks(save, ids, true) }()
		select {
		case looks := <-done:
			return looks
		case <-time.After(5 * time.Second):
			t.Fatal("the reading takes too long")
			return nil
		}
	}
	t.Run("a long row that gives nothing", func(t *testing.T) {
		row := `{"note":"` + strings.Repeat("x", 900_000) + `"}`
		save := strangerSave(t, [2]string{"app-looks/index.json", `{"apps":{"bad":` + row + `,"good":{"maker":"Vendor","icon":"1.png"}}}`})
		got := shades(t, quick(t, save, append(slices.Repeat([]string{"bad"}, times), "good")))
		if want := map[string]string{"good": "Vendor/1"}; !maps.Equal(got, want) {
			t.Errorf("looks = %q, want %q", got, want)
		}
	})
	t.Run("a small icon of many apps", func(t *testing.T) {
		var rows, ids []string
		for i := range times {
			ids = append(ids, fmt.Sprint(i))
			rows = append(rows, fmt.Sprintf(`"%d":{"icon":"2.png"}`, i))
		}
		save := strangerSave(t, [2]string{"app-looks/index.json", `{"apps":{` + strings.Join(rows, ",") + `}}`}, [2]string{"app-looks/2.png", lookIcon(t, 7, 128)})
		looks := quick(t, save, ids)
		if got := shades(t, map[string]Look{"last": looks[ids[times-1]]}); len(looks) != times || got["last"] != "/7" {
			t.Errorf("%d looks, the last is %q", len(looks), got["last"])
		}
	})
}

// A file that is refused counts too, or a save could have any number of them.
func TestTheLimitCountsTheFilesThatAreRefused(t *testing.T) {
	entries, rows, ids := [][2]string{}, []string{}, []string{}
	for i := range 2 * MaxIconBytes / appicon.MaxBytes {
		ids = append(ids, fmt.Sprintf("app-%03d", i))
		rows = append(rows, fmt.Sprintf(`"app-%03d":{"icon":"%d.png"}`, i, i+2))
		entries = append(entries, [2]string{fmt.Sprintf("app-looks/%d.png", i+2), strings.Repeat("\x00", appicon.MaxBytes+1)})
	}
	rows, ids = append(rows, `"last":{"maker":"Vendor","icon":"1.png"}`), append(ids, "last")
	save := strangerSave(t, append(entries, [2]string{"app-looks/index.json", `{"apps":{` + strings.Join(rows, ",") + `}}`})...)
	if got, want := shades(t, ReadLooks(save, ids, true)), map[string]string{"last": "Vendor/-"}; !maps.Equal(got, want) {
		t.Errorf("looks = %q, want %q", got, want)
	}
}

// The caller can read the looks until everything else of the save is staged.
func TestASaveAsksForTheLooksAtItsEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := os.WriteFile(path, []byte(`{"version":1,"name":"saved","apps":[{"id":"studio","refs":{"windows":"Example.Studio"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(`{"size":12}`), 0o600); err != nil {
		t.Fatal(err)
	}
	studio := &modules.Module{ID: "apps.studio", DisplayName: "Studio", Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: settings, Dest: "apps/studio/settings.json"}}}}
	var steps []string
	out := filepath.Join(t.TempDir(), "saved.endstate")
	if _, err := CreateCaptureBundle(CaptureBundleRequest{
		ManifestPath: path, OutputPath: out, Modules: []*modules.Module{studio},
		OnStage: func(stage Stage) { steps = append(steps, string(stage)) },
		LooksAtEnd: func() map[string]Look {
			steps = append(steps, "looks")
			_ = os.Remove(settings) // the save has them by now
			return map[string]Look{"studio": {Maker: "Example Studio"}}
		},
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{string(StageSettings), "looks", string(StagePackaging)}; !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}
	if got := ReadLooks(out, []string{"studio"}, true)["studio"].Maker; got != "Example Studio" {
		t.Errorf("the save holds the maker %q", got)
	}
	if names := rawNames(t, out); !slices.Contains(names, "configs/studio/settings.json") {
		t.Errorf("the save holds %q", names)
	}
	_ = os.Remove(path)
	if _, err := CreateCaptureBundle(CaptureBundleRequest{ManifestPath: path, OutputPath: out, LooksAtEnd: func() map[string]Look {
		t.Error("a save that failed asks for the looks")
		return nil
	}}); err == nil {
		t.Error("a save without a manifest")
	}
}
