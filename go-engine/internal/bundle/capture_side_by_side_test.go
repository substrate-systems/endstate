// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The settings of the modules are read side by side. What the save holds and says is the same as when
// they are read one after the other, also with modules that fail, and nothing stays behind.
func TestSettingsReadSideBySideGiveTheSameSave(t *testing.T) {
	fakeRegistry(t, func(name string) (string, bool, error) {
		if strings.HasPrefix(name, "bad") {
			return "", false, errors.New("access denied")
		}
		return "value of " + name, true, nil
	})
	dir, work := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", work)
	t.Setenv("TMP", work)
	t.Setenv("TEMP", work)
	var mods []*modules.Module
	for i := range 12 {
		mods = append(mods, testLegacyCaptureModule(t, dir, fmt.Sprintf("apps.files%02d", i), fmt.Sprintf("leaf%02d", i)))
		missing := testLegacyCaptureModule(t, dir, fmt.Sprintf("apps.missing%02d", i), fmt.Sprintf("gone%02d", i))
		if err := os.Remove(missing.Capture.Files[0].Source); err != nil {
			t.Fatal(err)
		}
		mods = append(mods, missing, registryModule(fmt.Sprintf("apps.values%02d", i), false, fmt.Sprintf("good%02d", i), fmt.Sprintf([]string{"fine%02d", "bad%02d"}[i%2], i)))
	}
	var plans []ConfigSetCapturePlan
	for i := range 6 {
		root := filepath.Join(dir, fmt.Sprintf("v2-%d", i))
		if i != 2 {
			writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte(root))
		}
		plan := testGenerationCapturePlan(t, fmt.Sprintf("apps.v2-%d", i), "instance-a", root, false, false)
		plans, mods = append(plans, plan), append(mods, plan.Module)
	}

	save := func(atOnce int, plans []ConfigSetCapturePlan) (*CaptureBundleResult, map[string]string) {
		defer func(n int) { maxModulesAtOnce = n }(maxModulesAtOnce)
		maxModulesAtOnce = atOnce
		request := testCaptureBundleRequest(t, dir, mods, plans)
		result, err := CreateCaptureBundle(request)
		if err != nil {
			t.Fatal(err)
		}
		held := map[string]string{}
		root := filepath.Dir(extractCaptureBundle(t, request.OutputPath))
		for _, name := range zipEntryNames(t, request.OutputPath) {
			if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err == nil && name != "metadata.json" { // which has the time
				held[name] = string(data)
			}
		}
		return result, held
	}
	for name, plans := range map[string][]ConfigSetCapturePlan{"only the first schema": nil, "both schemas": plans} {
		t.Run(name, func(t *testing.T) {
			want, wantHeld := save(1, plans)
			if len(want.LegacyModules) < 36 || len(wantHeld) < 12+6 || len(want.CaptureWarnings) == 0 || len(want.ConfigCaptures) != len(plans)*5/6 {
				t.Fatalf("the save proves too little: %d modules, files %v, %d warnings, %d sets", len(want.LegacyModules), slices.Sorted(maps.Keys(wantHeld)), len(want.CaptureWarnings), len(want.ConfigCaptures))
			}
			got, gotHeld := save(6, plans)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("answer = %+v\nwant     %+v", got, want)
			}
			if !reflect.DeepEqual(gotHeld, wantHeld) {
				t.Errorf("the saves hold different files:\n%v\n%v", gotHeld, wantHeld)
			}
		})
	}
	place, err := UnpackFolder()
	if err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(place)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range left {
		if !strings.HasPrefix(folder.Name(), UnpackedPrefix) { // these are the ones that this test unpacked
			t.Errorf("a work folder stayed: %s", folder.Name())
		}
	}
}

func readFilesAtOnce(t *testing.T, limit int) {
	t.Helper()
	before := safepath.FilesAtOnce
	t.Cleanup(func() { safepath.FilesAtOnce = before })
	safepath.FilesAtOnce = limit
}

// The files of one module are read, copied, packed and hashed side by side. The save, its order and all
// that is said about it are the same as with one worker, also with files that stay out for each reason.
func TestFilesReadSideBySideGiveTheSameSave(t *testing.T) {
	dir := t.TempDir()
	app, sets := filepath.Join(dir, "app"), filepath.Join(dir, "sets")
	for i := range 2*filesInTurn + 90 {
		name := fmt.Sprintf("n%d/part%02d/file%03d.json", i%2, i/7, i)
		switch {
		case i%50 == 9:
			name += ".locked"
		case i%70 == 3:
			name = filepath.Dir(name) + "/login.json"
		}
		content := bytes.Repeat([]byte(name+"\n"), 1+i%90)
		if i%120 == 0 {
			content = bytes.Repeat(content, zipBytesAhead/len(content)+1+i%2)
		}
		if i == 121 {
			content = bytes.Repeat([]byte("e"), zipBytesAhead) // it ends where the reading ahead does
		}
		writeCaptureFile(t, filepath.Join(app, name), content)
		if i < filesInTurn+30 && i%50 != 9 {
			writeCaptureFile(t, filepath.Join(sets, name), content)
		}
	}
	for i := range 6 { // a second name of a login is known only once it is open
		folder := filepath.Join(app, "n1", fmt.Sprintf("part%02d", 20+i))
		if err := os.Link(filepath.Join(app, "n1", "part00", "login.json"), filepath.Join(folder, "second.json")); err != nil {
			t.Skipf("no second name here: %v", err)
		}
		linkSettings(t, filepath.Join(dir, "gone"), filepath.Join(folder, "lost.json"))
		linkSettings(t, dir, filepath.Join(folder, "a-folder"))
	}
	open := openSettingsFile
	t.Cleanup(func() { openSettingsFile = open })
	openSettingsFile = func(path string) (*os.File, error) {
		if strings.HasSuffix(path, ".locked") {
			return nil, &os.PathError{Op: "open", Path: path, Err: os.ErrPermission}
		}
		return open(path)
	}
	mod := testLegacyCaptureModule(t, dir, "apps.many", "one")
	mod.Capture.Files = append(mod.Capture.Files, modules.CaptureFile{Source: app, Dest: "apps/many/app"})
	mod.Secrets = &modules.SecretsDef{Files: []string{"**/login.json"}}
	plan := testConfigSetCapturePlanWithSecrets(sets, &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "${instance.root}", Dest: "all"}}}, mod.Secrets)
	plan.Instance.Evidence = modules.InstanceEvidence{Type: "path", Path: sets}

	type packed struct{ name, content string }
	save := func(atOnce int) (*CaptureBundleResult, []packed) {
		readFilesAtOnce(t, atOnce)
		request := testCaptureBundleRequest(t, dir, []*modules.Module{mod, plan.Module}, []ConfigSetCapturePlan{plan})
		result, err := CreateCaptureBundle(request)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := zip.OpenReader(request.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		var held []packed
		for _, entry := range archive.File {
			file, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(file)
			if err != nil {
				t.Fatal(err)
			}
			if entry.Name == "metadata.json" {
				content = regexp.MustCompile(`"capturedAt": *"[^"]*"`).ReplaceAll(content, nil)
			}
			held = append(held, packed{entry.Name, string(content)})
		}
		return result, held
	}
	want, wantHeld := save(1)
	many := want.LegacyModules[0]
	if len(wantHeld) < 3*filesInTurn || len(many.Warnings) != 12+12 || many.SecretsExcluded != 9+6 || want.SensitiveExcluded != 5 || len(want.ConfigCaptures) != 1 {
		t.Fatalf("the save proves too little: %d names, %d and %d withheld, %d sets, warnings %q", len(wantHeld), many.SecretsExcluded, want.SensitiveExcluded, len(want.ConfigCaptures), many.Warnings)
	}
	if !slices.IsSorted(many.Warnings) { // the walk goes through a folder by name
		t.Errorf("the warnings are not in the order of the files: %q", many.Warnings)
	}
	hashes := map[string]string{}
	for _, entry := range want.ConfigCaptures[0].PayloadManifest {
		hashes[want.ConfigCaptures[0].PayloadRoot+"/"+entry.RelativePath] = entry.SHA256
	}
	checked := 0
	for _, one := range wantHeld {
		_, rest, found := strings.Cut(one.name, "/n")
		if !found || strings.HasSuffix(rest, "/") {
			continue
		}
		checked++
		if content, err := os.ReadFile(filepath.Join(app, "n"+rest)); err != nil || string(content) != one.content {
			t.Fatalf("%s is not what the source holds (%v)", one.name, err)
		}
		if hash, ofSet := hashes[one.name]; ofSet && hash != fmt.Sprintf("%x", sha256.Sum256([]byte(one.content))) {
			t.Fatalf("the manifest has another hash for %s", one.name)
		}
		delete(hashes, one.name)
	}
	if checked < 2*filesInTurn || len(hashes) > 0 {
		t.Fatalf("%d files compared, and these hashes have no file: %v", checked, hashes)
	}
	got, gotHeld := save(8)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answer = %+v\nwant     %+v", got, want)
	}
	if !slices.Equal(gotHeld, wantHeld) {
		t.Error("the saves hold different files, or the same ones in another order")
	}
}

// Windows tells the identity of a login only for an open file, so the first worker that needs one looks them
// all up. No other worker may judge a second name of a login before that is done.
func TestEachWorkerKnowsTheLogins(t *testing.T) {
	dir := t.TempDir()
	logins, ids := make([]string, 200), make([]safepath.FileID, 200)
	for i := range logins {
		logins[i] = filepath.Join(dir, fmt.Sprintf("login%03d", i))
		writeCaptureFile(t, logins[i], []byte("secret"))
		var err error
		if ids[i], err = safepath.IdentityOf(logins[i]); err != nil {
			t.Skipf("no identities here: %v", err)
		}
	}
	for range 10 {
		withheld := &withheldFiles{ids: map[safepath.FileID]bool{}, later: slices.Clone(logins)}
		safepath.SideBySide(8, len(ids), func(i int) bool {
			if held, err := withheld.hold(filepath.Join(dir, "second"), ids[i], 2); !held || err != nil {
				t.Errorf("a second name of %s is let through (%v)", logins[i], err)
				return false
			}
			return true
		})
	}
}

// Of several files that fail, the first by order is named, however late its failure comes.
func TestTheFirstFileThatFailsIsNamed(t *testing.T) {
	late := func(path string) {
		if strings.HasSuffix(path, "file040") {
			time.Sleep(30 * time.Millisecond)
		}
	}
	fails := func(path string) bool {
		return strings.HasSuffix(path, "file040") || strings.HasSuffix(path, "file043")
	}
	src := t.TempDir()
	for i := range 80 {
		name := fmt.Sprintf("file%03d", i)
		if i == 5 || i == 60 {
			name = fmt.Sprintf("file%03d-login", i)
		}
		writeCaptureFile(t, filepath.Join(src, name), []byte("settings"))
	}
	readFilesAtOnce(t, 8)

	t.Run("copied", func(t *testing.T) {
		dst := t.TempDir()
		open := openSettingsFile
		t.Cleanup(func() { openSettingsFile = open })
		openSettingsFile = func(path string) (*os.File, error) {
			late(path)
			if fails(path) {
				_ = os.MkdirAll(filepath.Join(dst, filepath.Base(path)), 0o755) // so the copy cannot be written
			}
			return open(path)
		}
		withheld, err := copyDir(src, dst, nil, []string{"**/*-login"})
		if err == nil || !strings.Contains(err.Error(), "file040") || withheld != 1 {
			t.Errorf("error = %v with %d withheld, want one about file040 and 1", err, withheld)
		}
	})
	t.Run("copied from a set", func(t *testing.T) {
		open := openConfigCaptureSource
		t.Cleanup(func() { openConfigCaptureSource = open })
		openConfigCaptureSource = func(path string) (*os.File, error) {
			late(path)
			if fails(path) {
				return nil, &os.PathError{Op: "open", Path: path, Err: os.ErrPermission}
			}
			return open(path)
		}
		plan := testConfigSetCapturePlan(src, &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "${instance.root}", Dest: "all"}}})
		staging := t.TempDir()
		if _, err := CollectConfigSet(plan, staging); err == nil || !strings.Contains(err.Error(), "file040") {
			t.Errorf("error = %v, want one about file040", err)
		}
		if left, _ := filepath.Glob(filepath.Join(staging, "configs", "*")); len(left) > 0 {
			t.Errorf("a set that failed stayed in the staging folder: %v", left)
		}
	})
	t.Run("fingerprinted", func(t *testing.T) {
		var items []configCopyItem
		for i := range 40 {
			name := fmt.Sprintf("file%03d", 10+i)
			if i == 20 || i == 23 {
				name += "-gone"
			}
			items = append(items, configCopyItem{source: filepath.Join(src, name), dest: name})
		}
		preflight := &configCopyPreflight{}
		err := addConfigCopyItems(preflight, newLinkedSettings(nil, nil, false, nil), items, nil)
		if err == nil || !strings.Contains(err.Error(), "file030-gone") || len(preflight.items) != 20 {
			t.Errorf("error = %v after %d files, want one about file030-gone after 20", err, len(preflight.items))
		}
	})
	t.Run("packed", func(t *testing.T) {
		info, err := os.Lstat(filepath.Join(src, "file010"))
		if err != nil {
			t.Fatal(err)
		}
		for range 20 { // nothing here makes the first failure late, so chance has to
			var entries []zipEntry
			for i := range 40 {
				name := fmt.Sprintf("file%03d", 10+i)
				if i >= 20 {
					name += "-gone"
				}
				entries = append(entries, zipEntry{path: filepath.Join(src, name), name: name, info: info})
			}
			if err := writeZipEntries(zip.NewWriter(io.Discard), entries); err == nil || !strings.Contains(err.Error(), "file030-gone") {
				t.Fatalf("error = %v, want one about file030-gone", err)
			}
		}
	})
}

// The names of a zip are read ahead of the files, so each file is looked at again when it is opened.
func TestZipTakesNoFileThatBecameALink(t *testing.T) {
	dir := t.TempDir()
	path, outside := filepath.Join(dir, "settings"), filepath.Join(t.TempDir(), "outside")
	writeCaptureFile(t, path, []byte("settings"))
	writeCaptureFile(t, outside, []byte("not captured"))
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	linkSettings(t, outside, path)
	err = writeZipEntries(zip.NewWriter(io.Discard), []zipEntry{{path: path, name: "settings", info: info}})
	if err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("error = %v, want one that says it is a link", err)
	}
}
