// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// temporaryPrefix starts the name of each unfinished file, as elsewhere in the engine.
const temporaryPrefix = safepath.TemporaryPrefix

// The states of a check.
const (
	checkNotRun = "not_run"
	checkPassed = "passed"
	checkFailed = "failed"
)

func newRunID() string {
	var id [16]byte
	_, _ = rand.Read(id[:]) // it never fails
	return hex.EncodeToString(id[:])
}

func validRunID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ownerOf gives the run ID in the name of an unfinished file.
func ownerOf(name string) string {
	rest, ok := strings.CutPrefix(name, temporaryPrefix)
	if id, _, found := strings.Cut(rest, "-"); ok && found && validRunID(id) {
		return id
	}
	return ""
}

func temporaryName(run string, number int64) string {
	return fmt.Sprintf("%s%d", safepath.OwnedTemporaryPrefix(run), number)
}

// The files for runs in the state folder. One small file for each run means that a stop never
// damages what is known about another one.
func (c *Computer) copiesFolder() string   { return filepath.Join(c.StateDir, "files", "copies") }
func (c *Computer) restoresFolder() string { return filepath.Join(c.StateDir, "files", "restores") }

type knownRun struct {
	Run    string `json:"run"`
	Folder string `json:"folder"`
	Date   string `json:"date"`
}

// stateFolder makes a folder below the state folder, and brings the names of all on the way to
// the disk, also of one that a stopped run made.
func (c *Computer) stateFolder(sync *flushes, folder string) error {
	if err := newFolders(sync, c.StateDir); err != nil {
		return err
	}
	// The parent can be one that this person cannot open.
	if err := sync.name(c.StateDir); err != nil && !os.IsPermission(err) {
		return err
	}
	below, err := filepath.Rel(c.StateDir, folder)
	if err != nil {
		return err
	}
	path := c.StateDir
	for _, name := range strings.Split(below, string(filepath.Separator)) {
		path = filepath.Join(path, name)
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := sync.name(path); err != nil {
			return err
		}
	}
	return nil
}

// newFolders makes folder with its missing parents, and brings the name of each new one to
// the disk.
func newFolders(sync *flushes, folder string) error {
	info, err := os.Stat(folder)
	switch {
	case err == nil && !info.IsDir():
		return &os.PathError{Op: "mkdir", Path: folder, Err: os.ErrExist}
	case err == nil:
		return nil
	case !os.IsNotExist(err) || filepath.Dir(folder) == folder:
		return err
	}
	if err := newFolders(sync, filepath.Dir(folder)); err != nil {
		return err
	}
	if err := os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return sync.name(folder)
}

// remember saves the ID of a run and brings it to the disk.
func (c *Computer) remember(run, folder string) error {
	// Where the system refuses to flush a folder, the next run may not know this one. The result
	// speaks only of the disk.
	sync := &flushes{}
	if err := errors.Join(c.stateFolder(sync, c.copiesFolder()), sync.all(c.copiesFolder())); err != nil {
		return err
	}
	data, err := json.Marshal(knownRun{Run: run, Folder: folder, Date: c.time().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	path := filepath.Join(c.copiesFolder(), run+".json")
	if err := safepath.AtomicWriteFile(path, data, 0o600); err != nil {
		return err
	}
	if err := errors.Join(sync.renamed(path), sync.all(c.copiesFolder())); err != nil {
		return err
	}
	checkpoint.Reached("remembered", path)
	return nil
}

// knows says that this computer and account made the run.
func (c *Computer) knows(run string) bool {
	if !validRunID(run) {
		return false
	}
	info, err := os.Lstat(filepath.Join(c.copiesFolder(), run+".json"))
	return err == nil && info.Mode().IsRegular()
}

// lineFile is a file to which a run only adds lines.
type lineFile struct {
	file *os.File
	path string
}

func openLines(path string, flags int) (*lineFile, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|flags, 0o644)
	if err != nil {
		return nil, err
	}
	return &lineFile{file: file, path: path}, nil
}

func (l *lineFile) add(r any) error {
	line, err := encodeRecord(r)
	if err != nil {
		return err
	}
	_, err = l.file.Write(line)
	return err
}

func (l *lineFile) flush() error { return durable.Flush(l.path, l.file.Sync) }

func (l *lineFile) addNow(r any) error {
	if err := l.add(r); err != nil {
		return err
	}
	return l.flush()
}

// step is one line of the journal of a restore.
type step struct {
	Type string `json:"type"` // restore, folder, plan, placed, dropped, finished, undo, taken, tried, undone

	Run      string `json:"run,omitempty"`
	Number   int    `json:"number,omitempty"`
	Origin   string `json:"origin,omitempty"` // the first run of the copy
	Computer string `json:"computer,omitempty"`
	Date     string `json:"date,omitempty"`

	Path      string `json:"path,omitempty"` // on this computer; raw bytes in RawPath
	RawPath   string `json:"rawPath,omitempty"`
	Root      string `json:"root,omitempty"`
	Place     string `json:"place,omitempty"`
	Temporary string `json:"temporary,omitempty"`
	Size      int64  `json:"size,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

func (s *step) setPath(path string) {
	var r record
	r.setPath(path)
	s.Path, s.RawPath = r.Path, r.RawPath
}

func (s *step) path() string {
	path, err := (&record{Path: s.Path, RawPath: s.RawPath}).path()
	if err != nil {
		return ""
	}
	return path
}

// brought is one file that a restore put on this computer.
type brought struct {
	path, root, place, temporary string
	size                         int64
	sha256                       string
	placed                       bool
	open                         bool // nothing says how the plan ended; placed is what the disk shows
	taken                        bool
	order                        int
}

// journal is what the lines of one restore say.
type journal struct {
	file     string
	head     step
	finished bool
	undone   bool
	tried    bool     // an undo came to its end, and could not take everything
	undo     []string // folders that hold what was taken back, one for each volume
	files    map[string]*brought
	folders  []string
}

func readJournal(ctx context.Context, file string) (*journal, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, safepath.ErrLinkUnsupported
	}
	opened, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	j := &journal{file: file, files: map[string]*brought{}}
	err = readLines(ctx, opened, func(line []byte) error {
		var s step
		if line == nil || decodeRecord(line, &s) != nil {
			return nil // a line that a stop cut off; what it says did not happen
		}
		path := s.path()
		switch s.Type {
		case "restore":
			j.head = s
		case "folder":
			j.folders = append(j.folders, path)
		case "plan":
			j.files[path] = &brought{path: path, root: s.Root, place: s.Place, temporary: s.Temporary, size: s.Size, sha256: s.SHA256, order: len(j.files)}
		case "placed":
			if b := j.files[path]; b != nil {
				b.placed = true
			}
		case "dropped":
			delete(j.files, path)
		case "taken":
			if b := j.files[path]; b != nil {
				b.taken = true
			}
		case "finished":
			j.finished = true
		case "undo":
			j.undo = append(j.undo, path)
		case "tried":
			j.tried = true
		case "undone":
			j.undone = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !validRunID(j.head.Run) {
		return nil, fmt.Errorf("%s has no readable first line", filepath.Base(file))
	}
	// A stop can come between the name and the line that says so.
	for _, b := range j.files {
		if !b.placed && b.temporary != "" {
			temporary, tempErr := os.Lstat(b.temporary)
			named, nameErr := os.Lstat(b.path)
			b.open = true
			b.placed = nameErr == nil && (os.IsNotExist(tempErr) || tempErr == nil && os.SameFile(temporary, named))
		}
	}
	return j, nil
}

// journals gives the restores of this computer, from the oldest to the newest.
func (c *Computer) journals() ([]step, error) {
	entries, err := os.ReadDir(c.restoresFolder())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var heads []step
	for _, entry := range entries {
		run, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok || !validRunID(run) || !entry.Type().IsRegular() {
			continue
		}
		file, err := os.Open(filepath.Join(c.restoresFolder(), entry.Name()))
		if err != nil {
			return nil, err
		}
		var head step
		_ = readLines(context.Background(), file, func(line []byte) error {
			if line == nil || decodeRecord(line, &head) != nil {
				head = step{}
			}
			return errStop
		})
		_ = file.Close()
		if head.Type == "restore" && head.Run == run {
			heads = append(heads, head)
		}
	}
	slices.SortFunc(heads, func(a, b step) int { return a.Number - b.Number })
	return heads, nil
}

func (c *Computer) journalFile(run string) string {
	return filepath.Join(c.restoresFolder(), run+".jsonl")
}

// continueLines opens a file that a stop can have cut off in the middle of a line.
func continueLines(path string) (*lineFile, error) {
	lines, err := openLines(path, 0)
	if err != nil {
		return nil, err
	}
	if _, err = lines.file.Write([]byte("\n")); err != nil {
		_ = lines.file.Close()
		return nil, err
	}
	return lines, nil
}
