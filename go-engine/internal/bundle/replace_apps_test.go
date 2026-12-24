// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	paintApp  = `{"id":"example-paint","refs":{"windows":"Example.Paint"},"seenVersion":"3.1","seenSource":"winget","fingerprint":{"key":"ExamplePaint_is1","publisher":"Example","version":"3.1"}}`
	studioApp = `{"id":"example-studio","refs":{},"fingerprint":{"key":"Example Studio","publisher":"Example","version":"5.2"}}`
	notesApp  = `{"id":"example-notes","refs":{"windows":"Example.Notes"}}`
)

func TestReplaceAppsChangesOnlyTheNamedApps(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		changes  AppChanges
		want     string
	}{
		{
			"another version",
			appsManifest(paintApp, studioApp),
			patchApp("example-paint", `{"seenVersion":"3.2","fingerprint":{"version":"3.2","key":"ExamplePaint2_is1"}}`),
			appsManifest(`{"id":"example-paint","refs":{"windows":"Example.Paint"},"seenVersion":"3.2","seenSource":"winget","fingerprint":{"key":"ExamplePaint2_is1","publisher":"Example","version":"3.2"}}`, studioApp),
		},
		{
			"an app gets a package",
			appsManifest(paintApp, studioApp),
			patchApp("example-studio", `{"refs":{"windows":"Example.Studio"},"seenVersion":"5.2","seenSource":"winget"}`),
			appsManifest(paintApp, `{"id":"example-studio","refs":{"windows":"Example.Studio"},"fingerprint":{"key":"Example Studio","publisher":"Example","version":"5.2"},"seenVersion":"5.2","seenSource":"winget"}`),
		},
		{
			"new apps go to the end in their order",
			appsManifest(paintApp),
			AppChanges{Add: []json.RawMessage{json.RawMessage(studioApp), json.RawMessage(notesApp)}},
			appsManifest(paintApp, studioApp, notesApp),
		},
		{
			"unknown members stay",
			`{"future":{"b":[1,{"x":null}],"a":2},"version":1,"apps":[{"id":"a","odd":{"z":1,"y":[]},"fingerprint":{"key":"k","odd":true}},{"id":"b","odd":7}],"leftOut":[{"source":"winget","ref":"Example.Other"}]}`,
			patchApp("a", `{"fingerprint":{"key":"k2"}}`),
			`{"future":{"b":[1,{"x":null}],"a":2},"version":1,"apps":[{"id":"a","odd":{"z":1,"y":[]},"fingerprint":{"key":"k2","odd":true}},{"id":"b","odd":7}],"leftOut":[{"source":"winget","ref":"Example.Other"}]}`,
		},
		{
			"numbers, order and text stay exact",
			`{"zeta":12345678901234567890,"version":1,"alpha":1.0,"apps":[{"z":1.0,"id":"a","o":{"n":12345678901234567890,"m":1.0},"a":1e2}],"t<\u0061>&":"<b>&\u003c\ud800"}`,
			patchApp("a", `{"new2":2.0,"new1":98765432109876543210,"o":{"l":3.0},"html":"<&>"}`),
			`{"zeta":12345678901234567890,"version":1,"alpha":1.0,"apps":[{"z":1.0,"id":"a","o":{"n":12345678901234567890,"m":1.0,"l":3.0},"a":1e2,"new2":2.0,"new1":98765432109876543210,"html":"<&>"}],"t<\u0061>&":"<b>&\u003c\ud800"}`,
		},
		{
			"null removes, also inside a new object, and other values replace",
			`{"version":1,"apps":[{"id":"a","gone":1,"list":[1,2],"text":"x","object":{"k":1}}]}`,
			patchApp("a", ` { "gone" : null , "never" : null , "list":[null,3], "text":{"new":1,"no":null}, "object":"y", "id":"a" } `),
			`{"version":1,"apps":[{"id":"a","list":[null,3],"text":{"new":1},"object":"y"}]}`,
		},
		{
			"two patches for one app apply in their order",
			appsManifest(notesApp),
			AppChanges{Patch: []AppPatch{
				{ID: "example-notes", Patch: json.RawMessage(`{"seenVersion":"1","seenSource":"winget"}`)},
				{ID: "example-notes", Patch: json.RawMessage(`{"seenVersion":"2","seenSource":null}`)},
			}},
			appsManifest(`{"id":"example-notes","refs":{"windows":"Example.Notes"},"seenVersion":"2"}`),
		},
		{
			"comments and CRLF",
			"{\r\n  // the version\r\n  \"version\": 1, /* all\r\n apps */\r\n  \"apps\": [\r\n    {\"id\": \"a\", \"url\": \"https://example.com/*x*/\"} // one\r\n  ]\r\n}\r\n",
			patchApp("a", `{"seenVersion":"2"}`),
			`{"version":1,"apps":[{"id":"a","url":"https://example.com/*x*/","seenVersion":"2"}]}`,
		},
		{
			"an entry goes, and a new one takes its id",
			appsManifest(paintApp, studioApp),
			AppChanges{Remove: []string{"example-paint"}, Add: []json.RawMessage{json.RawMessage(`{"id":"example-paint","seenSource":"winget"}`)}},
			appsManifest(studioApp, `{"id":"example-paint","seenSource":"winget"}`),
		},
		{"the last entry goes", appsManifest(notesApp), AppChanges{Remove: []string{"example-notes"}}, `{"version":1,"apps":[]}`},
		{
			"members beside apps",
			`{"readSources":["winget"],"leftOut":[{"source":"winget","ref":"a"}],"odd":1.0,"version":1,"apps":[]}`,
			AppChanges{Record: map[string]json.RawMessage{"readSources": json.RawMessage(`["chocolatey"]`), "leftOut": json.RawMessage("null"), "none": json.RawMessage("null"), "sourceInventory": json.RawMessage(`{"dnf":["example"]}`)}},
			`{"readSources":["chocolatey"],"odd":1.0,"version":1,"apps":[],"sourceInventory":{"dnf":["example"]}}`,
		},
		{"no changes", appsManifest(paintApp, studioApp), AppChanges{}, appsManifest(paintApp, studioApp)},
		{"no changes and no apps", `{"version":1}`, AppChanges{}, `{"version":1}`},
		{"a new app where apps is missing", `{"version":1}`, AppChanges{Add: []json.RawMessage{json.RawMessage(notesApp)}}, appsManifest(notesApp)},
		{"the last of two equal members counts", `{"version":1,"apps":[{"id":"a","x":1,"x":2}]}`, patchApp("a", `{"x":3}`), `{"version":1,"apps":[{"id":"a","x":1,"x":3}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := writeTestSave(t, tt.manifest)
			before := readTestFile(t, base)
			output := filepath.Join(t.TempDir(), "new.endstate")
			if err := ReplaceApps(base, output, tt.changes); err != nil {
				t.Fatal(err)
			}
			got, err := manifest.ReadBundleManifest(output)
			if err != nil {
				t.Fatal(err)
			}
			// The text is compared, not the value: order, numbers and escapes count.
			var want bytes.Buffer
			if err := json.Indent(&want, []byte(tt.want), "", "  "); err != nil {
				t.Fatal(err)
			}
			if string(got) != want.String() {
				t.Fatalf("manifest:\n%s\nwant:\n%s", got, want.String())
			}
			assertOtherEntriesEqual(t, base, output)
			extractCaptureBundle(t, output)
			if !bytes.Equal(readTestFile(t, base), before) {
				t.Fatal("base changed")
			}
			if info, err := os.Stat(output); err != nil {
				t.Fatal(err)
			} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatalf("mode = %v, want 0600", info.Mode())
			}
			assertNoCaptureBundleTemps(t, output)
		})
	}
}

func TestReplaceAppsKeepsEachFormOfSave(t *testing.T) {
	for _, tt := range []struct {
		name           string
		legacy, plan   bool
		version        int
		restores, sets int
	}{
		{"version 1 without settings", false, false, 1, 0, 0},
		{"version 1 with settings", true, false, 1, 1, 0},
		{"version 2", false, true, 2, 0, 1},
		{"both kinds of settings", true, true, 2, 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCaptureFile(t, filepath.Join(dir, "input.jsonc"), []byte(`{"version":1,"name":"capture","apps":[`+notesApp+`]}`))
			var mods []*modules.Module
			var plans []ConfigSetCapturePlan
			if tt.legacy {
				mods = append(mods, testLegacyCaptureModule(t, dir, "apps.legacy", "legacy"))
			}
			if tt.plan {
				root := filepath.Join(dir, "v2-root")
				writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte("v2"))
				plan := testGenerationCapturePlan(t, "apps.v2", "instance-a", root, false, false)
				mods, plans = append(mods, plan.Module), append(plans, plan)
			}
			request := testCaptureBundleRequest(t, dir, mods, plans)
			if _, err := CreateCaptureBundle(request); err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(dir, "new.endstate")
			changes := patchApp("example-notes", `{"refs":{"windows":"Example.Notes2"}}`)
			changes.Add = []json.RawMessage{json.RawMessage(studioApp)}
			if err := ReplaceApps(request.OutputPath, output, changes); err != nil {
				t.Fatal(err)
			}
			assertOtherEntriesEqual(t, request.OutputPath, output)
			want, wantMetadata := loadCaptureBundle(t, request.OutputPath)
			got, gotMetadata := loadCaptureBundle(t, output)
			if got.Version != tt.version || len(got.Restore) != tt.restores || len(got.ConfigCaptures) != tt.sets {
				t.Fatalf("version %v, %d restores, %d captures", got.Version, len(got.Restore), len(got.ConfigCaptures))
			}
			if len(got.Apps) != 2 || got.Apps[0].Refs["windows"] != "Example.Notes2" || got.Apps[1].ID != "example-studio" {
				t.Fatalf("apps = %+v", got.Apps)
			}
			got.Apps, want.Apps = nil, nil
			got.Hash, want.Hash = "", "" // of the whole manifest
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(gotMetadata, wantMetadata) {
				t.Fatalf("more than apps changed:\n%+v\n%+v", got, want)
			}
		})
	}
}

func TestReplaceAppsWritesOverItsBase(t *testing.T) {
	base := writeTestSave(t, appsManifest(notesApp))
	old := filepath.Join(t.TempDir(), "old.endstate")
	writeCaptureFile(t, old, readTestFile(t, base))
	if err := ReplaceApps(base, base, patchApp("example-notes", `{"seenVersion":"2"}`)); err != nil {
		t.Fatal(err)
	}
	if data, err := manifest.ReadBundleManifest(base); err != nil || !strings.Contains(string(data), `"seenVersion": "2"`) {
		t.Fatalf("manifest = %s, error = %v", data, err)
	}
	assertOtherEntriesEqual(t, old, base)
	assertNoCaptureBundleTemps(t, base)
}

func TestReplaceAppsRefusesBadChanges(t *testing.T) {
	add := func(entries ...string) (changes AppChanges) {
		for _, entry := range entries {
			changes.Add = append(changes.Add, json.RawMessage(entry))
		}
		return changes
	}
	for _, tt := range []struct {
		name    string
		changes AppChanges
		want    error // nil: any error
	}{
		{"unknown id", patchApp("other", `{}`), ErrAppNotFound},
		{"id in another case", patchApp("Example-Notes", `{}`), ErrAppNotFound},
		{"id of a new entry", AppChanges{Patch: patchApp("new", `{}`).Patch, Add: add(`{"id":"new"}`).Add}, ErrAppNotFound},
		{"id of two entries", patchApp("twice", `{}`), ErrAppAmbiguous},
		{"new entry exists", add(notesApp), ErrAppAmbiguous},
		{"two equal new entries", add(`{"id":"new"}`, `{"id":"new"}`), ErrAppAmbiguous},
		{"empty id", patchApp("", `{}`), nil},
		{"an entry that is not there goes", AppChanges{Remove: []string{"other"}}, ErrAppNotFound},
		{"one of two equal entries goes", AppChanges{Remove: []string{"twice"}}, ErrAppAmbiguous},
		{"apps as another member", AppChanges{Record: map[string]json.RawMessage{"apps": json.RawMessage("[]")}}, nil},
		{"another member is no JSON", AppChanges{Record: map[string]json.RawMessage{"leftOut": json.RawMessage("[")}}, nil},
		{"patch is a list", patchApp("example-notes", `[]`), nil},
		{"patch is null", patchApp("example-notes", `null`), nil},
		{"patch is missing", patchApp("example-notes", ``), nil},
		{"patch is no JSON", patchApp("example-notes", `{"a":1} x`), nil},
		{"patch changes id", patchApp("example-notes", `{"id":"other"}`), nil},
		{"patch changes id for the loader", patchApp("example-notes", `{"ID":"other"}`), nil},
		{"patch removes id", patchApp("example-notes", `{"id":null}`), nil},
		{"new entry is a string", add(`"new"`), nil},
		{"new entry is null", add(`null`), nil},
		{"new entry is no JSON", add(`{"id":"new"`), nil},
		{"new entry without id", add(`{"refs":{}}`), nil},
		{"new entry with ID", add(`{"ID":"new"}`), nil},
		{"new entry with an empty id", add(`{"id":""}`), nil},
		{"new entry with a number as id", add(`{"id":5}`), nil},
		{"loader refuses the result", patchApp("example-notes", `{"refs":5}`), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := writeTestSave(t, appsManifest(notesApp, `{"id":"twice"}`, `{"id":"twice"}`))
			assertReplaceAppsFails(t, base, tt.want, func(output string) error {
				return ReplaceApps(base, output, tt.changes)
			})
		})
	}
}

func TestReplaceAppsRefusesBadArchives(t *testing.T) {
	good := appsManifest(notesApp)
	tooLarge := good + strings.Repeat(" ", 64<<20)
	for _, tt := range []struct {
		name  string
		write func(*zip.Writer) error
	}{
		{"two manifests", func(w *zip.Writer) error {
			return errors.Join(addTestEntry(w, "manifest.jsonc", good), addTestEntry(w, `.\manifest.jsonc`, good))
		}},
		{"no manifest at the root", func(w *zip.Writer) error { return addTestEntry(w, "configs/manifest.jsonc", good) }},
		{"manifest too large", func(w *zip.Writer) error { return addTestEntry(w, "manifest.jsonc", tooLarge) }},
		{"manifest larger than its header claims", func(w *zip.Writer) error {
			var packed bytes.Buffer
			deflate, err := flate.NewWriter(&packed, flate.BestSpeed)
			if err != nil {
				return err
			}
			if _, err := io.WriteString(deflate, tooLarge); err != nil {
				return err
			}
			if err := deflate.Close(); err != nil {
				return err
			}
			entry, err := w.CreateRaw(&zip.FileHeader{
				Name: "manifest.jsonc", Method: zip.Deflate, CRC32: crc32.ChecksumIEEE([]byte(good)),
				CompressedSize64: uint64(packed.Len()), UncompressedSize64: uint64(len(good)),
			})
			if err != nil {
				return err
			}
			_, err = entry.Write(packed.Bytes())
			return err
		}},
		{"manifest is a list", func(w *zip.Writer) error { return addTestEntry(w, "manifest.jsonc", `[]`) }},
		{"apps is an object", func(w *zip.Writer) error { return addTestEntry(w, "manifest.jsonc", `{"version":1,"apps":{}}`) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := writeTestZip(t, tt.write)
			assertReplaceAppsFails(t, base, nil, func(output string) error {
				return ReplaceApps(base, output, AppChanges{})
			})
		})
	}
	t.Run("no archive", func(t *testing.T) {
		base := filepath.Join(t.TempDir(), "base.endstate")
		writeCaptureFile(t, base, []byte("no archive"))
		assertReplaceAppsFails(t, base, nil, func(output string) error {
			return ReplaceApps(base, output, AppChanges{})
		})
	})
}

func TestReplaceAppsKeepsTheOldFileOnFailure(t *testing.T) {
	injected := errors.New("injected")
	for _, tt := range []struct {
		name    string
		write   func(*os.File, string, []byte) error
		replace func(string, string) error
		want    error
	}{
		{"replacement", writeSave, func(_, _ string) error { return injected }, injected},
		{"write", func(file *os.File, base string, data []byte) error {
			_ = file.Close()
			return writeSave(file, base, data)
		}, replaceFileAtomically, os.ErrClosed},
		{"broken file", func(file *os.File, base string, data []byte) error {
			return errors.Join(writeSave(file, base, data), os.Truncate(file.Name(), 100))
		}, replaceFileAtomically, zip.ErrFormat},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := writeTestSave(t, appsManifest(notesApp))
			assertReplaceAppsFails(t, base, tt.want, func(output string) error {
				return replaceAppsUsing(base, output, AppChanges{}, tt.write, tt.replace)
			})
		})
	}
}

// The temporary file is checked and in its last state when it goes into place.
func TestReplaceAppsReplacesWithAFinishedSave(t *testing.T) {
	base := writeTestSave(t, appsManifest(notesApp))
	output := filepath.Join(t.TempDir(), "new.zip")
	calls := 0
	err := replaceAppsUsing(base, output, AppChanges{}, writeSave, func(temporary, destination string) error {
		calls++
		if filepath.Dir(temporary) != filepath.Dir(output) || filepath.Ext(temporary) != ".endstate" || destination != output {
			t.Errorf("replace(%q, %q)", temporary, destination)
		}
		if _, err := manifest.LoadManifestOrBundle(temporary); err != nil {
			t.Error(err)
		}
		return replaceFileAtomically(temporary, destination)
	})
	if err != nil || calls != 1 {
		t.Fatalf("error = %v, calls = %d", err, calls)
	}
}

// assertReplaceAppsFails runs call for a new output, an old output and the base itself.
func assertReplaceAppsFails(t *testing.T, base string, want error, call func(output string) error) {
	t.Helper()
	old := filepath.Join(t.TempDir(), "old.endstate")
	writeCaptureFile(t, old, []byte("old file"))
	fresh := filepath.Join(t.TempDir(), "fresh.endstate")
	baseBytes := readTestFile(t, base)
	for _, output := range []string{fresh, old, base} {
		err := call(output)
		if err == nil || want != nil && !errors.Is(err, want) {
			t.Fatalf("error = %v, want %v", err, want)
		}
		assertNoCaptureBundleTemps(t, output)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("a failed call left an output: %v", err)
	}
	if got := readTestFile(t, old); string(got) != "old file" {
		t.Fatalf("old output = %q", got)
	}
	if !bytes.Equal(readTestFile(t, base), baseBytes) {
		t.Fatal("base changed")
	}
}

func assertOtherEntriesEqual(t *testing.T, wantPath, gotPath string) {
	t.Helper()
	want, got := openTestZip(t, wantPath), openTestZip(t, gotPath)
	if got.Comment != want.Comment || len(got.File) != len(want.File) {
		t.Fatalf("comment %q with %d entries, want %q with %d", got.Comment, len(got.File), want.Comment, len(want.File))
	}
	for i, wantFile := range want.File {
		gotFile := got.File[i]
		if gotFile.Name != wantFile.Name || gotFile.Mode() != wantFile.Mode() || !gotFile.Modified.Equal(wantFile.Modified) || gotFile.Comment != wantFile.Comment || !bytes.Equal(gotFile.Extra, wantFile.Extra) {
			t.Fatalf("entry %d = %+v, want %+v", i, gotFile.FileHeader, wantFile.FileHeader)
		}
		if wantFile.Name == manifest.BundleManifestEntry {
			continue
		}
		if !reflect.DeepEqual(gotFile.FileHeader, wantFile.FileHeader) {
			t.Fatalf("entry %d = %+v, want %+v", i, gotFile.FileHeader, wantFile.FileHeader)
		}
		if !bytes.Equal(readRawEntry(t, gotFile), readRawEntry(t, wantFile)) {
			t.Fatalf("raw bytes of %s differ", wantFile.Name)
		}
	}
}

func appsManifest(apps ...string) string {
	return `{"version":1,"apps":[` + strings.Join(apps, ",") + `]}`
}

func patchApp(id, patch string) AppChanges {
	return AppChanges{Patch: []AppPatch{{ID: id, Patch: json.RawMessage(patch)}}}
}

// writeTestSave puts the manifest between entries that this engine does not know.
func writeTestSave(t *testing.T, manifestText string) string {
	t.Helper()
	return writeTestZip(t, func(w *zip.Writer) error {
		if err := w.SetComment("a comment"); err != nil {
			return err
		}
		stored := &zip.FileHeader{Name: "future/data.bin", Method: zip.Store, Modified: time.Date(2021, 2, 3, 4, 5, 6, 0, time.UTC), Comment: "entry"}
		stored.SetMode(0o640)
		entry, err := w.CreateHeader(stored)
		if err != nil {
			return err
		}
		if _, err := entry.Write([]byte{0, 1, 2, 255}); err != nil {
			return err
		}
		if _, err := w.Create("empty/"); err != nil {
			return err
		}
		header := &zip.FileHeader{Name: "manifest.jsonc", Method: zip.Deflate, Modified: time.Date(2022, 2, 3, 4, 5, 6, 0, time.UTC)}
		header.SetMode(0o600)
		if entry, err = w.CreateHeader(header); err != nil {
			return err
		}
		if _, err := io.WriteString(entry, manifestText); err != nil {
			return err
		}
		return errors.Join(addTestEntry(w, "metadata.json", `{}`), addTestEntry(w, "configs/a/manifest.jsonc", "settings"))
	})
}

func addTestEntry(w *zip.Writer, name, content string) error {
	entry, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(entry, content)
	return err
}

func writeTestZip(t *testing.T, write func(*zip.Writer) error) string {
	t.Helper()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	if err := errors.Join(write(w), w.Close()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "base.endstate")
	writeCaptureFile(t, path, data.Bytes())
	return path
}

func openTestZip(t *testing.T, path string) *zip.ReadCloser {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = archive.Close() })
	return archive
}

func readRawEntry(t *testing.T, file *zip.File) []byte {
	t.Helper()
	raw, err := file.OpenRaw()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(raw)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
