// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestScanSaysWhichPlaceIsOnADriveThatIsOff(t *testing.T) {
	w := newWorld(t)
	for i, place := range w.old.Places {
		if place.ID == "documents" {
			w.old.Places[i].Path = filepath.Join(w.root, "D", "Documents")
		}
	}
	away := func() (ids []string) {
		result, err := w.old.Scan(context.Background(), ScanOptions{})
		must(t, err)
		for _, place := range result.Places {
			if place.Away {
				ids = append(ids, place.ID+" "+place.State)
			}
		}
		return ids
	}
	if got := away(); !slices.Equal(got, []string{"documents missing"}) {
		t.Errorf("away = %q", got) // the missing folders of the home folder are not
	}
	writeFile(t, filepath.Join(w.root, "D", "Documents", "a.txt"), "a")
	if got := away(); len(got) != 0 {
		t.Errorf("away with the drive on = %q", got)
	}
}

func TestScanNamesWhatComesAndWhatNot(t *testing.T) {
	w := newWorld(t)
	c := w.old
	c.System = "darwin" // for the photo library
	w.write(c, "Documents/a.txt", "1234")
	cloud := w.write(c, "Documents/cloud.txt", "in the cloud")
	w.write(c, "Downloads/big.iso", "12345678")
	w.write(c, "Pictures/Photos Library.photoslibrary/originals/1.jpg", "123")
	w.write(c, "Projects/plan.txt", "12345")
	w.write(c, "note.txt", "12")
	w.write(c, ".config/program", "x")
	w.write(c, "Empty/desktop.ini", "x")
	writeFile(t, filepath.Join(c.SystemFolder, "Photos", "1.jpg"), "123456")
	writeFile(t, filepath.Join(c.SystemFolder, "Shared", "s.txt"), "1")
	c.SystemOwn = append(c.SystemOwn, "shared", "mail")
	c.Shared = filepath.Join(c.SystemFolder, "Shared")
	writeFile(t, filepath.Join(c.SystemFolder, "mail", "inbox"), "1234567")
	c.Mail = []MailStore{{Program: "Thunderbird", Path: filepath.Join(c.SystemFolder, "mail"), Step: "copy_profile"}, {Program: "Other", Path: filepath.Join(c.SystemFolder, "no")}}
	c.cloudy = func(path string, _ os.FileInfo) bool { return path == cloud }
	drive := filepath.Join(w.root, "G")
	writeFile(t, filepath.Join(drive, "never"), "x")
	disks := c.Disks
	c.Disks = func() ([]Disk, error) {
		found, err := disks()
		return append(found, Disk{Name: "Cloud", Path: drive, Connection: ConnectionCloud}, Disk{Name: "Net", Path: filepath.Join(w.root, "N"), Connection: ConnectionNetwork}), err
	}
	before := tree(t, w.root)
	result, err := c.Scan(context.Background(), ScanOptions{})
	must(t, err)
	after := tree(t, w.root)
	names := after["old/state/files/scan.jsonl"]
	delete(after, "old/state/files/scan.jsonl")
	if !maps.Equal(before, after) {
		t.Error("the look changed a file")
	}
	places := map[string]PlaceReport{}
	for _, place := range result.Places {
		places[place.ID] = place
	}
	if d := places["documents"]; d.Files != 1 || d.Bytes != 4 || !d.Selected {
		t.Errorf("documents = %+v", d)
	}
	wantReasons(t, "documents", places["documents"].LeftOut, map[string]int64{ReasonCloudOnly: 1})
	if d := places["downloads"]; d.Selected || d.Files != 1 {
		t.Errorf("downloads = %+v", d)
	}
	if !slices.Equal(places["pictures"].Notes, []string{NotePhotoLibrary}) || places["pictures"].Files != 1 || places["music"].State != "missing" {
		t.Errorf("places = %+v", places)
	}
	if result.Selected.Files != 2 || result.Selected.Bytes != 7 {
		t.Errorf("selected = %+v", result.Selected)
	}
	var got []string
	for _, one := range result.Outside {
		size := "?"
		if one.Size != nil {
			size = fmt.Sprint(one.Size.Bytes)
		}
		got = append(got, one.Kind+" "+one.Name+" "+size+one.Step)
	}
	slices.Sort(got)
	want := []string{"cloud_drive Cloud ?", "disk Backup 0", "hidden  ?", "home_file note.txt 2", "home_folder Projects 5",
		"mail Thunderbird 7copy_profile", "network_drive Net ?", "shared_folder Shared 1", "system_disk_folder Photos 6"}
	if !slices.Equal(got, want) {
		t.Errorf("not included:\n%q, want\n%q", got, want)
	}
	if strings.Count(names, "\n") != 4 || !strings.Contains(names, `"reason":"cloud_only"`) {
		t.Errorf("names = %s", names)
	}
	// An added folder is no longer outside.
	result, err = c.Scan(context.Background(), ScanOptions{Places: []string{"added"}, Added: []string{filepath.Join(c.Home, "Projects")}})
	must(t, err)
	if result.Selected.Files != 1 || slices.ContainsFunc(result.Outside, func(o Outside) bool { return o.Name == "Projects" }) {
		t.Errorf("result = %+v", result)
	}
	if _, err := c.Scan(context.Background(), ScanOptions{Places: []string{"elsewhere"}}); !errors.Is(err, ErrUnknownPlace) {
		t.Errorf("err = %v", err)
	}
}

// Names go to a file, not into memory.
func TestScanOfManyFiles(t *testing.T) {
	files := 500_000
	if testing.Short() || runtime.GOOS != "linux" {
		files = 20_000
	}
	w := newWorld(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	folder := ""
	for i := range files {
		if i%1000 == 0 {
			folder = filepath.Join(w.old.Home, "Documents", fmt.Sprintf("folder %d", i/1000))
			must(t, os.MkdirAll(folder, 0o755))
		}
		file, err := os.Create(filepath.Join(folder, fmt.Sprintf("a photograph of the summer %d.jpg", i)))
		must(t, err)
		file.Close()
	}
	var peak uint64
	result, err := w.old.Scan(context.Background(), ScanOptions{Progress: func(p Progress) {
		if p.Done.Files%50_000 == 0 {
			runtime.GC()
			runtime.ReadMemStats(&after)
			peak = max(peak, after.HeapAlloc)
		}
	}})
	must(t, err)
	if result.Selected.Files != int64(files) {
		t.Errorf("selected = %+v", result.Selected)
	}
	if peak > before.HeapAlloc+32<<20 {
		t.Errorf("the look held %d MB", (peak-before.HeapAlloc)>>20)
	}
}
