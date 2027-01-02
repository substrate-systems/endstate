// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package applinks has the apps that Endstate installs from a link on Windows: their record, the
// state of a row of a setup, and the download of the file.
package applinks

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	recordFile    = "links.json"
	recordVersion = 1
	// Each app can have 50,000 files with a path of 259 characters.
	maxRecordBytes = 256 << 20
)

// The steps of an installation. Only the ones before Removed have a folder of Endstate.
const (
	StepFilling   = "filling"
	StepReady     = "ready"
	StepInstalled = "installed"
	StepRemoving  = "removing"

	StepNotFinished = "not_finished"
	StepRemoved     = "removed"
	StepGone        = "gone"
	StepForgotten   = "forgotten"
)

// The answers to "Did it start?".
const (
	StartedYes = "yes"
	StartedNo  = "no"
)

// The states of the entry in the start menu.
const (
	EntryPending = "pending"
	EntryMade    = "made"
	EntryNone    = "none"
)

// Record is links.json in the state folder.
type Record struct {
	Version       int            `json:"version"`
	Installations []Installation `json:"installations"`

	root string // the folder of these apps
}

// Installation is one app from a link. A removed app that comes back gets a new number.
type Installation struct {
	Number   int               `json:"number"`
	Run      string            `json:"run"` // that made it
	Step     string            `json:"step"`
	ID       string            `json:"id"` // in the setup
	Name     string            `json:"name"`
	Page     string            `json:"page"` // that the setup names
	Download manifest.Download `json:"download"`
	Place    string            `json:"place"`
	Working  string            `json:"working"` // the name that the folder has beside the place until it is complete
	Folder   Identity          `json:"folder"`
	Files    []File            `json:"files"` // of the archive
	Entry    Entry             `json:"entry"`
	Started  string            `json:"started,omitempty"` // the answer to "Did it start?", or nothing

	// misplaced says that the place is not the one of this app. Then nothing moves or looks at the folder, and
	// the person can let Endstate forget the entry.
	misplaced bool
}

// Identity tells a folder or a file from every other one on this computer, whatever its name is.
type Identity struct {
	Volume uint64 `json:"volume"`
	File   uint64 `json:"file"`
}

// File is one file of the archive, below the folder and with slashes.
type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Entry is the entry in the start menu.
type Entry struct {
	Path     string   `json:"path,omitempty"`
	Identity Identity `json:"identity"`
	State    string   `json:"state"`
}

// RecordPath is the place of the record in the state folder.
func RecordPath(stateFolder string) string { return filepath.Join(stateFolder, recordFile) }

// ReadRecord reads the record of the apps below root. Without a file nothing was installed. An error stops
// every installation and every removal, because the engine then does not know which folder is its own.
func ReadRecord(root, stateFolder string) (*Record, error) {
	name := RecordPath(stateFolder)
	data, err := safepath.ReadOrdinaryFile(name, maxRecordBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return &Record{Version: recordVersion, root: root}, nil
	}
	var record *Record
	if err == nil {
		record, err = parseRecord(data, root)
	}
	if err != nil {
		return nil, fmt.Errorf("the record of the apps from links cannot be read: %s: %w", name, err)
	}
	return record, nil
}

func parseRecord(data []byte, root string) (*Record, error) {
	var version struct{ Version int }
	if err := json.Unmarshal(data, &version); err != nil {
		return nil, err
	}
	if version.Version != recordVersion {
		return nil, fmt.Errorf("this version of Endstate does not know version %d of it", version.Version)
	}
	// The next change writes the whole record, so a field that this engine does not know would be lost.
	record := &Record{root: root}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(record); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("trailing data")
	}
	for at := range record.Installations {
		i := &record.Installations[at]
		if fault := i.fault(); fault != "" {
			return nil, fmt.Errorf("entry %d has %s", at+1, fault)
		}
		i.misplaced = !strings.EqualFold(i.Place, Place(root, cmp.Or(i.Name, i.ID), i.Download.SHA256))
	}
	return record, nil
}

// write puts the record in the place of the old one, which stays whole when that fails. Only who read the
// record without an error may do it, and who holds the lock of the machine state since then. What is written
// can be read again: one entry that cannot would take every app away from Endstate.
func (r *Record) write(stateFolder string) error {
	data, err := json.Marshal(r)
	if err == nil && len(data) > maxRecordBytes {
		err = errors.New("it is too large")
	}
	if err == nil {
		err = r.sameAs(data)
	}
	if err == nil {
		err = os.MkdirAll(stateFolder, 0o700)
	}
	if err == nil {
		err = safepath.Insist(func() error { return safepath.AtomicWriteFile(RecordPath(stateFolder), data, 0o600) })
	}
	if err != nil {
		return fmt.Errorf("the record of the apps from links cannot be written: %w", err)
	}
	return nil
}

// sameAs reports an entry that could not be read again from data, or not with its place.
func (r *Record) sameAs(data []byte) error {
	again, err := parseRecord(data, r.root)
	for at := 0; err == nil && at < len(again.Installations); at++ {
		if again.Installations[at].misplaced && !r.Installations[at].misplaced {
			err = fmt.Errorf("entry %d has a folder that is no place for its app: %s", at+1, Shown(again.Installations[at].Place))
		}
	}
	return err
}

// fault says what is wrong with an entry that Endstate cannot have written. A place that does not fit is no
// such fault, because Windows can name the folder for the programs in another way later.
func (i Installation) fault() string {
	steps := []string{StepFilling, StepReady, StepInstalled, StepRemoving, StepNotFinished, StepRemoved, StepGone, StepForgotten}
	switch {
	case i.Number < 1 || i.ID == "":
		return "no number or no id"
	case !slices.Contains(steps, i.Step):
		return fmt.Sprintf("the unknown step %q", i.Step)
	case i.Download.Problem != "" || i.Download.SHA256 == "" || i.Download.Program == "":
		return "no complete download"
	case i.Folder == Identity{}:
		return "no folder"
	case (i.Step == StepFilling || i.Step == StepReady) && !isWorkingName(i.Working):
		return "no working name"
	case i.Entry.State != "" && !slices.Contains([]string{EntryPending, EntryMade, EntryNone}, i.Entry.State):
		return fmt.Sprintf("the unknown state %q of the start menu", i.Entry.State)
	case i.Started != "" && i.Started != StartedYes && i.Started != StartedNo:
		return fmt.Sprintf("the unknown answer %q", i.Started)
	}
	return ""
}

// Active reports an installation whose folder is on this computer as far as Endstate knows.
func (i Installation) Active() bool {
	return slices.Contains([]string{StepFilling, StepReady, StepInstalled, StepRemoving}, i.Step)
}

// Unchanged is the program check: the folder is the one that Endstate made, and each file of the
// archive is as it was. Settings and texts may differ or be gone, and a new file does not matter.
func (i Installation) Unchanged() bool {
	if !i.Folder.isAt(i.Place) {
		return false
	}
	program, folders := false, map[string]bool{".": true}
	for _, file := range i.Files {
		program = program || file.Path == i.Download.Program
		if mayChange(file.Path) {
			continue
		}
		if name, err := entryPath(file.Path); err != nil || name != file.Path {
			return false
		}
		// A link in the place of a folder leads to files that anybody can change later.
		for folder := path.Dir(file.Path); !folders[folder]; folder = path.Dir(folder) {
			info, err := os.Lstat(filepath.Join(i.Place, filepath.FromSlash(folder)))
			if err != nil || info.Mode().Type() != fs.ModeDir {
				return false
			}
			folders[folder] = true
		}
		if !file.isAt(filepath.Join(i.Place, filepath.FromSlash(file.Path))) {
			return false
		}
	}
	return program
}

// isAt reports that path leads to this folder or file and to no other one.
func (i Identity) isAt(path string) bool {
	id, err := safepath.IdentityOf(path)
	return err == nil && i == identity(id)
}

func identity(id safepath.FileID) Identity { return Identity{Volume: id.Volume, File: id.Index} }

// isAt reports that the file at path has the content of this one.
func (f File) isAt(path string) bool {
	sum, size, err := safepath.HashRegularFile(path, f.Size)
	return err == nil && size == f.Size && strings.EqualFold(hex.EncodeToString(sum[:]), f.SHA256)
}

func mayChange(file string) bool {
	return slices.Contains([]string{".ini", ".cfg", ".conf", ".log", ".txt", ".md"}, strings.ToLower(path.Ext(file)))
}
