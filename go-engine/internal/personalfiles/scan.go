// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Progress is where a run stands. Stage is scan, copy, check, restore or undo.
type Progress struct {
	Stage string
	Done  Count
	Total Count
}

// LeftOut is a number of files, links or folders that do not come along for one reason.
type LeftOut struct {
	Reason string `json:"reason"`
	Count
	Examples []string `json:"examples,omitempty"`
}

const maxExamples = 20

// leftOuts collects them by reason.
type leftOuts map[string]*LeftOut

func (l leftOuts) add(reason, path string, size int64) {
	one := l[reason]
	if one == nil {
		one = &LeftOut{Reason: reason}
		l[reason] = one
	}
	one.Count.add(size)
	if len(one.Examples) < maxExamples && path != "" {
		one.Examples = append(one.Examples, validText(path))
	}
}

func (l leftOuts) addCount(reason string, count Count) {
	if count.Files > 0 {
		l.add(reason, "", 0)
		l[reason].Files += count.Files - 1
		l[reason].Bytes += count.Bytes
	}
}

func (l leftOuts) files() (n int64) {
	for _, one := range l {
		n += one.Files
	}
	return n
}

func (l leftOuts) list() []LeftOut {
	out := make([]LeftOut, 0, len(l))
	for _, one := range l {
		out = append(out, *one)
	}
	slices.SortFunc(out, func(a, b LeftOut) int { return strings.Compare(a.Reason, b.Reason) })
	return out
}

func validText(path string) string {
	if utf8.ValidString(path) {
		return path
	}
	return strings.ToValidUTF8(path, "\uFFFD")
}

// PlaceReport is one folder of the person with what comes along from it.
type PlaceReport struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Selected bool   `json:"selected"`
	// State is ok, missing, or incomplete when a part of the folder cannot be read.
	State string `json:"state"`
	// Away says of a missing place that its path leads out of the home folder, or to a drive that
	// the system knows and that is off. The person can have files there that nobody sees now.
	Away bool `json:"away"`
	// Empty says of such a place that its folder is there without a file in it. The folder stays
	// there when a drive that is mounted on it is off.
	Empty bool `json:"empty,omitempty"`
	Count
	LeftOut []LeftOut `json:"leftOut"`
	// Notes are codes: photo_library says that nobody can tell whether every original is here.
	Notes        []string `json:"notes"`
	CloudService string   `json:"cloudService,omitempty"`
}

// Outside is a place that is not included.
type Outside struct {
	// Kind is disk, network_drive, cloud_drive, home_folder, home_file, system_disk_folder,
	// shared_folder, mail, or hidden for all hidden folders and app data together.
	Kind string `json:"kind"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
	// Size is nil when the engine did not look inside.
	Size *Count `json:"size,omitempty"`
	// Complete is false when a part of it cannot be read.
	Complete bool `json:"complete"`
	// Step is a code for the way to save the mail of a program.
	Step string `json:"step,omitempty"`
}

// ScanResult is the answer of files scan.
type ScanResult struct {
	Places   []PlaceReport `json:"places"`
	Selected Count         `json:"selected"`
	Outside  []Outside     `json:"notIncluded"`
	// NamesFile holds a line of JSON for each file, with the reason when it does not come along.
	NamesFile string `json:"namesFile"`
}

// NotePhotoLibrary marks a place with a library of the Photos app.
const NotePhotoLibrary = "photo_library"

type nameLine struct {
	Place  string `json:"place"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Reason string `json:"reason,omitempty"`
}

// ScanOptions select what files scan counts as selected.
type ScanOptions struct {
	Places   []string // nil selects all but Downloads
	Added    []string
	Progress func(Progress)
}

// Scan lists the files of the person and what does not come along. It opens no file.
func (c *Computer) Scan(ctx context.Context, options ScanOptions) (*ScanResult, error) {
	selected := options.Places
	if selected == nil {
		selected = defaultPlaces()
	}
	chosen, err := c.sourceRoots(selected, options.Added, nil)
	if err != nil {
		return nil, err
	}
	all, err := c.sourceRoots(PlaceIDs(), nil, nil)
	if err != nil {
		return nil, err
	}
	for _, root := range chosen {
		if !slices.ContainsFunc(all, func(r sourceRoot) bool { return r.path == root.path }) {
			all = append(all, root)
		}
	}
	result := &ScanResult{NamesFile: filepath.Join(c.StateDir, "files", "scan.jsonl")}
	if err := c.stateFolder(&flushes{}, filepath.Dir(result.NamesFile)); err != nil {
		return nil, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(result.NamesFile), temporaryPrefix+"scan-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	names := bufio.NewWriter(temporary)
	lines := json.NewEncoder(names)

	reports := map[string]*PlaceReport{}
	left := map[string]leftOuts{}
	for _, root := range all {
		report := &PlaceReport{ID: root.place, Name: filepath.Base(root.shown), Path: validText(root.shown), State: "ok", Notes: []string{},
			Selected: slices.ContainsFunc(chosen, func(r sourceRoot) bool { return r.path == root.path }), CloudService: c.cloudService(root.shown)}
		if not := c.notThere(root); not.is {
			report.State, report.Away, report.Empty = "missing", not.away, not.empty
		}
		reports[root.folder], left[root.folder] = report, leftOuts{}
	}
	var done Count
	err = c.walkRoots(ctx, all, "", func(f found) error {
		report := reports[f.root.folder]
		if f.reason == ReasonPlaceMissing {
			return nil // State says it
		}
		if f.library {
			if !slices.Contains(report.Notes, NotePhotoLibrary) {
				report.Notes = append(report.Notes, NotePhotoLibrary)
			}
			return nil
		}
		size := int64(0)
		if f.info != nil && !f.info.IsDir() {
			size = f.info.Size()
		}
		switch {
		case f.reason == "":
			report.Count.add(size)
			if report.Selected {
				result.Selected.add(size)
			}
		case f.reason == ReasonNotReadable:
			report.State = "incomplete"
			fallthrough
		default:
			left[f.root.folder].add(f.reason, f.path, size)
		}
		done.add(size)
		if options.Progress != nil {
			options.Progress(Progress{Stage: "scan", Done: done})
		}
		return lines.Encode(nameLine{Place: f.root.place, Path: validText(f.path), Size: size, Reason: f.reason})
	})
	if err != nil {
		return nil, err
	}
	for _, root := range all {
		report := reports[root.folder]
		report.LeftOut = left[root.folder].list()
		result.Places = append(result.Places, *report)
	}
	if result.Outside, err = c.outside(ctx, all); err != nil {
		return nil, err
	}
	if err := errors.Join(names.Flush(), temporary.Close()); err != nil {
		return nil, err
	}
	return result, safepath.AtomicRename(temporary.Name(), result.NamesFile)
}

// outside names the places that no root covers.
func (c *Computer) outside(ctx context.Context, roots []sourceRoot) ([]Outside, error) {
	out := []Outside{}
	covered := func(path string) bool {
		path = resolvedPath(path)
		return slices.ContainsFunc(roots, func(r sourceRoot) bool { return within(r.path, path) })
	}
	disks, err := c.Disks()
	if err != nil {
		disks = nil
		out = append(out, Outside{Kind: "disk", Name: "?"})
	}
	mounted := map[string]bool{}
	for _, disk := range disks {
		mounted[disk.Path] = true
		if disk.system || within(disk.Path, c.Home) || covered(disk.Path) {
			continue
		}
		one := Outside{Kind: "disk", Name: validText(disk.Name), Path: validText(disk.Path)}
		switch disk.Connection {
		case ConnectionNetwork:
			one.Kind = "network_drive"
		case ConnectionCloud:
			one.Kind = "cloud_drive"
		default:
			if used := disk.TotalBytes - disk.FreeBytes; disk.TotalBytes > 0 && used >= 0 {
				one.Size = &Count{Bytes: used} // of the whole disk, without a look inside
			}
		}
		out = append(out, one)
	}
	name := func(kind, path string) error {
		if mounted[path] || covered(path) {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil
		}
		one := Outside{Kind: kind, Name: validText(filepath.Base(path)), Path: validText(path)}
		if !safepath.LeadsElsewhere(path, info) {
			if one.Size, one.Complete, err = c.sizeOf(ctx, path, info, roots); err != nil {
				return err
			}
		}
		if one.Complete && one.Size.Files == 0 {
			return nil // nothing in it, or only what a place holds
		}
		out = append(out, one)
		return nil
	}
	hidden := false
	entries, err := os.ReadDir(c.Home)
	if err != nil {
		out = append(out, Outside{Kind: "home_folder", Name: validText(filepath.Base(c.Home)), Path: validText(c.Home)})
	}
	for _, entry := range entries {
		path := filepath.Join(c.Home, entry.Name())
		if c.hiddenInHome(entry) {
			hidden = true
			continue
		}
		if systemFile(entry.Name()) {
			continue
		}
		kind := "home_file"
		if entry.IsDir() {
			kind = "home_folder"
		}
		if err := name(kind, path); err != nil {
			return nil, err
		}
	}
	if entries, err := os.ReadDir(c.SystemFolder); err == nil {
		for _, entry := range entries {
			own := slices.ContainsFunc(c.SystemOwn, func(name string) bool { return strings.EqualFold(name, entry.Name()) })
			path := filepath.Join(c.SystemFolder, entry.Name())
			if own || !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || within(path, c.Home) {
				continue
			}
			if err := name("system_disk_folder", path); err != nil {
				return nil, err
			}
		}
	}
	if c.Shared != "" {
		if err := name("shared_folder", c.Shared); err != nil {
			return nil, err
		}
	}
	for _, mail := range c.Mail {
		before := len(out)
		if err := name("mail", mail.Path); err != nil {
			return nil, err
		}
		if len(out) > before {
			out[before].Name, out[before].Step = mail.Program, mail.Step
		}
	}
	if hidden {
		out = append(out, Outside{Kind: "hidden", Path: validText(c.Home)})
	}
	return out, nil
}

// hiddenInHome says that an entry of the home folder is a program's, not the person's.
func (c *Computer) hiddenInHome(entry os.DirEntry) bool {
	name := entry.Name()
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch c.System {
	case "windows":
		return strings.EqualFold(name, "AppData") || strings.HasPrefix(strings.ToLower(name), "ntuser.") || hiddenByAttribute(entry)
	case "darwin":
		return name == "Library"
	}
	return false
}

// sizeOf counts the files below path that no place holds. It enters no other volume, no cloud
// folder's file and no link.
func (c *Computer) sizeOf(ctx context.Context, path string, info os.FileInfo, roots []sourceRoot) (*Count, bool, error) {
	size, complete := &Count{}, true
	if !info.IsDir() {
		size.add(info.Size())
		return size, true, nil
	}
	root := sourceRoot{path: path, folder: "outside"}
	stop := map[string]bool{}
	for _, other := range roots {
		stop[other.path] = true
	}
	w := walker{computer: c, ctx: ctx, stop: stop, each: func(f found) error {
		switch {
		case f.reason == ReasonNotReadable:
			complete = false
		case f.info != nil && !f.info.IsDir() && f.reason != ReasonLink && f.reason != ReasonSystemFile && !f.library:
			size.add(f.info.Size())
		}
		return nil
	}}
	return size, complete, w.walk(&root)
}
