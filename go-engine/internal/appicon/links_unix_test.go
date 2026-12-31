//go:build unix

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// These folders exist only outside Windows, where the engine follows no link.

const paint = "org.example.Paint"

func file(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func relative(t *testing.T, from, to string) string {
	t.Helper()
	path, err := filepath.Rel(from, to)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// flatpakApp makes an empty app as Flatpak lays it out, and gives the folder of
// Flatpak and the one of the installed version.
func flatpakApp(t *testing.T) (root, app string) {
	t.Helper()
	root = t.TempDir()
	link(t, "x86_64/stable", filepath.Join(root, "app", paint, "current"))
	link(t, "0a1b", filepath.Join(root, "app", paint, "x86_64/stable/active"))
	return root, filepath.Join(root, "app", paint, "x86_64/stable/0a1b")
}

const (
	appStreamIcon = "files/share/app-info/icons/flatpak/128x128/" + paint + ".png"
	exportedIcon  = "export/share/icons/hicolor/256x256/apps/" + paint + ".png"
	appStreamData = "files/share/app-info/xmls/" + paint + ".xml.gz"
)

func TestFlatpakIconPrefersTheAppStreamData(t *testing.T) {
	root, app := flatpakApp(t)
	file(t, filepath.Join(app, exportedIcon), pngBytes(t, drawn(64, 64)))
	got, err := flatpakIcon(root, paint)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 64, 64)

	file(t, filepath.Join(app, appStreamIcon), pngBytes(t, drawn(32, 32)))
	if got, err = flatpakIcon(root, paint); err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 32, 32)
}

func TestFlatpakIconFollowsNoLinkOutOfItsFolder(t *testing.T) {
	home := filepath.Join(t.TempDir(), "private.png")
	file(t, home, pngBytes(t, drawn(32, 32)))
	for name, target := range map[string]func(root, app string) string{
		"absolute": func(string, string) string { return home },
		"relative": func(_, app string) string {
			return relative(t, filepath.Dir(filepath.Join(app, exportedIcon)), home)
		},
		"in and out again": func(root, _ string) string { return root + "/app/../" + relative(t, root, home) },
		"to itself":        func(string, string) string { return paint + ".png" },
		"to a ring":        func(root, _ string) string { return root + "/ring" },
	} {
		t.Run(name, func(t *testing.T) {
			root, app := flatpakApp(t)
			link(t, root+"/ring/x", filepath.Join(root, "ring"))
			link(t, target(root, app), filepath.Join(app, exportedIcon))
			if got, err := flatpakIcon(root, paint); err == nil {
				t.Errorf("an icon of %d bytes from outside", len(got))
			}
		})
	}
}

// The exported functions look in the folder of the user.
func TestFlatpakOfTheUser(t *testing.T) {
	root, app := flatpakApp(t)
	file(t, filepath.Join(app, appStreamIcon), pngBytes(t, drawn(32, 32)))
	file(t, filepath.Join(app, appStreamData), zipped(t, appStream("<developer><name>Example</name></developer>")))
	data := t.TempDir()
	if err := os.Rename(root, filepath.Join(data, "flatpak")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", data)
	got, err := FromFlatpak(paint)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 32, 32)
	if maker, err := FlatpakMaker(paint); maker != "Example" {
		t.Errorf("maker = %q, %v", maker, err)
	}
	if got, err := FromFlatpak("org.example.Absent"); err == nil {
		t.Errorf("an app that is not there has an icon of %d bytes", len(got))
	}
}

func zipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func appStream(inside string) []byte {
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="utf-8"?>
<components version="1.0"><component type="desktop-application"><id>%s</id><name>Paint</name>
<url>https://example.org</url>%s</component></components>`, paint, inside)
}

func TestFlatpakMakerReadsTheAppStreamData(t *testing.T) {
	for name, test := range map[string]struct{ inside, want string }{
		"developer":         {`<developer id="org.example"><name>Example &amp; Sons</name></developer>`, "Example & Sons"},
		"translations":      {`<developer><name xml:lang="et">Näide</name><name>Example</name></developer>`, "Example"},
		"older name":        {"<developer_name>\n  Example\n Studio </developer_name>", "Example Studio"},
		"older translation": {`<developer_name xml:lang="et">Näide</developer_name><developer_name>Example</developer_name>`, "Example"},
		"none":              {``, ""},
		"an empty one":      {`<developer><name> </name></developer>`, ""},
		"one without end":   {`<developer><name>Example`, ""},
		"too long a name":   {`<developer><name>` + string(bytes.Repeat([]byte("x"), 300)) + `</name></developer>`, ""},
		"an entity":         {`<developer><name>&maker;</name></developer>`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root, app := flatpakApp(t)
			file(t, filepath.Join(app, appStreamData), zipped(t, appStream(test.inside)))
			got, err := flatpakDeveloper(root, paint)
			if got != test.want || (err == nil) != (test.want != "") {
				t.Errorf("maker = %q, %v, want %q", got, err, test.want)
			}
		})
	}
}

// A few kilobytes can unpack to gigabytes. Here they unpack to 64 MiB.
func TestFlatpakMakerUnpacksOnlyUpToTheLimit(t *testing.T) {
	maker := `<developer><name>Example</name></developer>`
	for name, data := range map[string][]byte{
		"space before the maker": zipped(t, appStream(string(bytes.Repeat([]byte(" "), 64<<20))+maker)),
		"folders without an end": zipped(t, appStream(string(bytes.Repeat([]byte("<a>"), 64<<20/3))+maker)),
		"many empty parts":       append(bytes.Repeat(zipped(t, nil), 1<<20/20), zipped(t, appStream(maker))...),
	} {
		t.Run(name, func(t *testing.T) {
			root, app := flatpakApp(t)
			file(t, filepath.Join(app, appStreamData), data)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			if got, err := flatpakDeveloper(root, paint); err == nil {
				t.Errorf("maker = %q, want an error", got)
			}
			runtime.ReadMemStats(&after)
			if used := after.TotalAlloc - before.TotalAlloc; used > 128<<20 {
				t.Errorf("it took %d MiB of memory", used>>20)
			}
		})
	}
}

const (
	nixPackage = "0123456789abcdfghijklmnpqrsvwxyz-paint-3.1"
	nixIcons   = "share/icons/hicolor/"
)

func TestNixIconTakesTheOnlyName(t *testing.T) {
	store := t.TempDir()
	app, unwrapped := filepath.Join(store, nixPackage), filepath.Join(store, "1"+nixPackage[1:]+"-unwrapped")
	file(t, filepath.Join(unwrapped, nixIcons, "48x48/apps/paint.png"), pngBytes(t, drawn(48, 48)))
	file(t, filepath.Join(unwrapped, nixIcons, "128x128/apps/paint.png"), pngBytes(t, drawn(100, 100)))
	file(t, filepath.Join(unwrapped, nixIcons, "scalable/apps/other.svg"), []byte("<svg/>"))
	file(t, filepath.Join(unwrapped, nixIcons, "128x128/apps/other.svg"), []byte("<svg/>"))
	link(t, filepath.Join(unwrapped, "share"), filepath.Join(app, "share")) // a wrapped package holds absolute links
	got, err := nixIcon(store, app)
	if err != nil {
		t.Fatal(err)
	}
	wantDrawn(t, got, 100, 100)
}

func TestNixIconGivesNoneInDoubt(t *testing.T) {
	icon, outside := pngBytes(t, drawn(48, 48)), t.TempDir()
	file(t, filepath.Join(outside, nixIcons, "48x48/apps/paint.png"), icon)
	for name, lay := range map[string]func(store, app string) string{
		"two names": func(store, app string) string {
			file(t, filepath.Join(app, nixIcons, "48x48/apps/paint.png"), icon)
			file(t, filepath.Join(app, nixIcons, "48x48/apps/paint-help.png"), icon)
			return app
		},
		"two names in two sizes": func(store, app string) string {
			file(t, filepath.Join(app, nixIcons, "128x128/apps/paint.png"), icon)
			file(t, filepath.Join(app, nixIcons, "48x48/apps/paint-help.png"), icon)
			return app
		},
		"a folder with too many files": func(store, app string) string {
			for i := range 257 {
				file(t, filepath.Join(app, nixIcons, "48x48/apps", fmt.Sprint(i)), nil)
			}
			file(t, filepath.Join(app, nixIcons, "48x48/apps/paint.png"), icon)
			return app
		},
		"no icon": func(store, app string) string { return app },
		"a file where the folder should be": func(store, app string) string {
			file(t, filepath.Join(app, nixIcons, "48x48/apps"), icon)
			return app
		},
		"a link out of the store": func(store, app string) string {
			link(t, filepath.Join(outside, "share"), filepath.Join(app, "share"))
			return app
		},
		"a package outside the store": func(store, app string) string { return outside },
		"a path that leaves the store": func(store, app string) string {
			return store + "/" + relative(t, store, outside)
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := t.TempDir()
			if got, err := nixIcon(store, lay(store, filepath.Join(store, nixPackage))); err == nil {
				t.Errorf("an icon of %d bytes, want none", len(got))
			}
		})
	}
	if got, err := FromNix([]string{outside}); err == nil {
		t.Errorf("a folder outside the store gives an icon of %d bytes", len(got))
	}
}

func TestFromMacAppFollowsNoLinkOutOfTheApp(t *testing.T) {
	picture := icns(icnsEntry{"icp5", pngBytes(t, drawn(32, 32))})
	other := macApp(t, "a.icns", picture)
	for _, part := range []string{"Contents", "Contents/Resources", "Contents/Resources/a.icns"} {
		app := filepath.Join(t.TempDir(), "Tile.app")
		link(t, filepath.Join(other, part), filepath.Join(app, part))
		if _, err := FromMacApp(app, "a"); err == nil {
			t.Errorf("%s leads to another app", part)
		}
	}
	app := macApp(t, "real.icns", picture)
	link(t, "real.icns", filepath.Join(app, "Contents/Resources/a.icns"))
	if _, err := FromMacApp(app, "a"); err != nil {
		t.Errorf("a link inside the app: %v", err)
	}
}
