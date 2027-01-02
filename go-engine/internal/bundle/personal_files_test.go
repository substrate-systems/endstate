// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func setupFile(t *testing.T, metadata string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Setup.endstate")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, entry := range [][2]string{{"manifest.jsonc", `{"version": 1, "name": "example", "apps": []}`}, {"metadata.json", metadata}, {"configs/example/settings.json", "{}"}} {
		out, err := archive.Create(entry[0])
		if err == nil {
			_, err = out.Write([]byte(entry[1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

func entries(t *testing.T, path string) map[string]string {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	found := map[string]string{}
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		found[entry.Name] = string(data)
	}
	return found
}

func TestSetPersonalFiles(t *testing.T) {
	path := setupFile(t, `{"schemaVersion": "1.0", "capturedAt": "2026-01-02T03:04:05Z", "fromTheFuture": {"a": 1}}`)
	before := entries(t, path)
	for _, files := range []int64{3, 4} { // a second record takes the place of the first
		if err := SetPersonalFiles(path, &PersonalFiles{Disk: "Backup", Folder: "Old laptop", RunID: "run", Files: files, Bytes: 9, Date: "2026-03-04"}); err != nil {
			t.Fatal(err)
		}
		after := entries(t, path)
		if len(after) != len(before) || after["manifest.jsonc"] != before["manifest.jsonc"] || after["configs/example/settings.json"] != "{}" {
			t.Errorf("the setup changed: %v", after)
		}
		var metadata struct {
			BundleMetadata
			Future map[string]int `json:"fromTheFuture"`
		}
		if err := json.Unmarshal([]byte(after["metadata.json"]), &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata.PersonalFiles == nil || metadata.PersonalFiles.Files != files || metadata.CapturedAt != "2026-01-02T03:04:05Z" || metadata.Future["a"] != 1 {
			t.Errorf("metadata = %s", after["metadata.json"])
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

func TestASharedSetupGetsNoRecord(t *testing.T) {
	path := setupFile(t, `{"schemaVersion": "1.0", "share": true}`)
	before, _ := os.ReadFile(path)
	if err := SetPersonalFiles(path, &PersonalFiles{Disk: "Backup"}); !errors.Is(err, ErrSharedSetup) {
		t.Errorf("err = %v", err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("the shared setup changed")
	}
	if err := os.WriteFile(path, []byte("no archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetPersonalFiles(path, &PersonalFiles{}); err == nil {
		t.Error("took a file that is no setup")
	}
}

func TestANewSetupHasNoRecord(t *testing.T) {
	data, err := json.Marshal(BundleMetadata{})
	if err != nil || bytes.Contains(data, []byte("personalFiles")) {
		t.Errorf("metadata = %s, %v", data, err)
	}
}
