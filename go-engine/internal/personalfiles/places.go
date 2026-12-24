// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// diskFolder is the folder at the top of a disk that holds the copies.
const diskFolder = "Endstate"

// CopyReport is one copy on a disk.
type CopyReport struct {
	Path     string `json:"path"`
	Folder   string `json:"folder"`
	Computer string `json:"computer"`
	Account  string `json:"account"`
	System   string `json:"system"`
	// Date is what the clock of the old computer said at the newest run.
	Date  string `json:"date"`
	RunID string `json:"runId"`
	Runs  int    `json:"runs"`
	// Chosen is what the newest run was asked to copy. Offered is what all runs together brought
	// to the disk, as the newest run says at its end; it is nil when that run stopped before.
	Chosen  Count  `json:"chosen"`
	Offered *Count `json:"offered,omitempty"`
	Check   string `json:"check"` // of the newest run: passed, failed, not_run
	Setup   string `json:"setup,omitempty"`
	// ThisComputer says that a new run of this computer continues here.
	ThisComputer bool `json:"thisComputer"`
	// Readable is false when nobody can read the first line of the newest list.
	Readable bool `json:"readable"`
}

// DiskReport is one disk with the copies on it.
type DiskReport struct {
	Disk
	EarlierCopy bool `json:"earlierCopy"` // of this computer
	// RoomBytes is the free space with what this computer's stopped runs left on the disk.
	RoomBytes int64        `json:"roomBytes"`
	Copies    []CopyReport `json:"copies"`
	// CopiesState is ok, none, or not_readable.
	CopiesState string `json:"copiesState"`
}

func (d DiskReport) room() int64 { return max(d.RoomBytes, d.FreeBytes) }

// PlacesResult is the answer of files places.
type PlacesResult struct {
	Disks []DiskReport `json:"disks"`
	// Proposed is the path of the disk for a new copy, or empty.
	Proposed string `json:"proposed"`
	// Chosen are the copies in the folder that the person chose.
	Chosen []CopyReport `json:"chosen"`
}

// Places lists the disks, the copies on them, and the disk for a new copy. With folder it
// also looks into that folder, which can be a copy or hold some.
func (c *Computer) FindPlaces(ctx context.Context, folder string) (*PlacesResult, error) {
	disks, err := c.Disks()
	if err != nil {
		return nil, err
	}
	result := &PlacesResult{Disks: []DiskReport{}, Chosen: []CopyReport{}}
	home := diskOf(disks, resolvedPath(c.Home))
	for i := range disks {
		if &disks[i] == home {
			disks[i].system = true
		}
	}
	for _, disk := range disks {
		report := DiskReport{Disk: disk, RoomBytes: disk.FreeBytes, Copies: []CopyReport{}, CopiesState: "none"}
		if disk.ReadableBy == nil {
			report.ReadableBy = []string{}
		}
		if !disk.system && disk.Connection != ConnectionNetwork && disk.Connection != ConnectionCloud {
			copies, leftovers, err := c.copiesIn(ctx, filepath.Join(disk.Path, diskFolder))
			switch {
			case ctx.Err() != nil:
				return nil, ctx.Err()
			case err == nil && len(copies) > 0:
				report.Copies, report.CopiesState = copies, "ok"
			case err != nil && !os.IsNotExist(err):
				report.CopiesState = "not_readable"
			}
			report.RoomBytes += leftovers
			report.EarlierCopy = slices.ContainsFunc(copies, func(r CopyReport) bool { return r.ThisComputer })
		}
		result.Disks = append(result.Disks, report)
	}
	result.Proposed = bestDisk(result.Disks, 0)
	if folder != "" {
		if !filepath.IsAbs(folder) {
			return nil, ErrNoCopy
		}
		numbers, err := listNumbers(folder)
		if err != nil {
			return nil, err
		}
		if len(numbers) > 0 {
			one, _, err := c.report(ctx, folder, numbers)
			if err != nil {
				return nil, err
			}
			result.Chosen = append(result.Chosen, one)
		} else if result.Chosen, _, err = c.copiesIn(ctx, folder); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ErrNoCopy says that a folder holds no copy.
var ErrNoCopy = errors.New("this folder holds no copy that Endstate made")

// realFolder refuses a link, also one that a disk from elsewhere holds.
func realFolder(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if safepath.LeadsElsewhere(path, info) || !info.IsDir() {
		return safepath.ErrLinkUnsupported
	}
	return nil
}

// copyFolders gives the folders in folder, at most maxFolders.
func copyFolders(folder string) ([]string, error) {
	if err := realFolder(folder); err != nil {
		return nil, err
	}
	var folders []string
	err := eachEntry(folder, func(entry os.DirEntry) error {
		if path := filepath.Join(folder, entry.Name()); entry.IsDir() && realFolder(path) == nil {
			if folders = append(folders, path); len(folders) >= maxFolders {
				return errStop
			}
		}
		return nil
	})
	if err == errStop {
		err = nil
	}
	slices.Sort(folders)
	return folders, err
}

func (c *Computer) copiesIn(ctx context.Context, folder string) ([]CopyReport, int64, error) {
	folders, err := copyFolders(folder)
	if err != nil {
		return nil, 0, err
	}
	copies := []CopyReport{}
	var leftovers int64
	for _, path := range folders {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		numbers, err := listNumbers(path)
		if err != nil || len(numbers) == 0 {
			continue
		}
		one, left, err := c.report(ctx, path, numbers)
		if err != nil {
			one = CopyReport{Path: path, Folder: filepath.Base(path), Check: checkNotRun}
		}
		copies = append(copies, one)
		leftovers += left
	}
	slices.SortStableFunc(copies, func(a, b CopyReport) int { return strings.Compare(b.Date, a.Date) })
	return copies, leftovers, nil
}

// report describes one copy, and says how much room the unfinished files of this computer's
// runs take there.
func (c *Computer) report(ctx context.Context, folder string, numbers []int) (CopyReport, int64, error) {
	one := CopyReport{Path: folder, Folder: filepath.Base(folder), Runs: len(numbers), Check: checkNotRun}
	number := numbers[len(numbers)-1]
	head, err := readHead(ctx, folder, number)
	if err != nil {
		return one, 0, err
	}
	one.Check, one.Offered = lastState(folder, number)
	if one.Readable = head.readable; head.readable {
		one.Computer, one.Account, one.System = shortText(head.Computer), shortText(head.Account), shortText(head.System)
		one.Date, one.RunID, one.Chosen = shortText(head.Date), head.Run, *head.Chosen
		one.ThisComputer = c.continues(&head)
	}
	for ; number > 0 && number > numbers[len(numbers)-1]-100; number-- {
		setup := filepath.Join(folder, setupName(number))
		if info, err := os.Lstat(setup); err == nil && info.Mode().IsRegular() && !safepath.IsLinkOrReparse(info) {
			one.Setup = setup
			break
		}
	}
	var left int64
	if one.ThisComputer {
		_ = c.ownTemporaries(ctx, folder, func(_ string, info os.FileInfo) error {
			left += info.Size()
			return nil
		})
	}
	return one, left, nil
}

// continues says that this computer wrote the newest list of a copy.
func (c *Computer) continues(head *listHead) bool {
	return head != nil && head.readable && head.Account == c.Account && c.knows(head.Run)
}

// shortText keeps a text of a disk from filling a screen.
func shortText(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, validText(text))
	if runes := []rune(text); len(runes) > 100 {
		return string(runes[:100])
	}
	return text
}

// lastState reads the end of a list, without the rest: the state of the check, and what the
// copy offers.
func lastState(folder string, number int) (string, *Count) {
	file, size, err := openList(folder, number)
	if err != nil {
		return checkNotRun, nil
	}
	defer file.Close()
	end := make([]byte, min(size, 4096))
	if _, err := file.ReadAt(end, size-int64(len(end))); err != nil && err != io.EOF {
		return checkNotRun, nil
	}
	lines := strings.Split(strings.TrimSuffix(string(end), "\n"), "\n")
	var r record
	if decodeRecord([]byte(lines[len(lines)-1]), &r) != nil || r.Type != "check" || r.Path != "" {
		return checkNotRun, nil
	}
	if r.State != checkPassed && r.State != checkFailed {
		r.State = checkNotRun
	}
	if r.Count != nil && (r.Count.Files < 0 || r.Count.Bytes < 0) {
		r.Count = nil
	}
	return r.State, r.Count
}

// ownTemporaries calls each for every unfinished file in a copy that a run of this computer
// left there.
func (c *Computer) ownTemporaries(ctx context.Context, folder string, each func(path string, info os.FileInfo) error) error {
	known := map[string]bool{}
	look := func(path string, entry os.DirEntry) error {
		run := ownerOf(entry.Name())
		if run == "" || !entry.Type().IsRegular() {
			return nil
		}
		ours, asked := known[run]
		if !asked {
			ours = c.knows(run)
			known[run] = ours
		}
		info, err := entry.Info()
		if !ours || err != nil {
			return nil
		}
		return each(path, info)
	}
	if err := eachEntry(folder, func(entry os.DirEntry) error { return look(filepath.Join(folder, entry.Name()), entry) }); err != nil {
		return err
	}
	return eachStored(ctx, filepath.Join(folder, filesFolder), func(path, _ string, entry os.DirEntry) error { return look(path, entry) })
}

// filesFolder holds the files of a copy.
const filesFolder = "Files"

// eachStored calls each for every file below top, with its way from there. It enters no link.
func eachStored(ctx context.Context, top string, each func(path, way string, entry os.DirEntry) error) error {
	if err := realFolder(top); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var walk func(folder, way string, depth int) error
	walk = func(folder, way string, depth int) error {
		return eachEntry(folder, func(entry os.DirEntry) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			path, below := filepath.Join(folder, entry.Name()), way+entry.Name()
			if !entry.IsDir() {
				return each(path, below, entry)
			}
			if depth >= maxPathDepth || realFolder(path) != nil {
				return nil
			}
			return walk(path, below+"/", depth+1)
		})
	}
	return walk(top, "", 0)
}
