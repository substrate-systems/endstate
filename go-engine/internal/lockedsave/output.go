// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// output is a new file that has a temporary name until it is complete. The file is made with the
// first byte, or with open. While it is open, no other run of Endstate removes it.
type output struct {
	destination string
	prefix      string
	private     bool
	file        *os.File
	// names are the names that the file has while it is not complete.
	names []string
	// unsure is the destination when the disk gave no clear answer about the last name: a network
	// disk can give it and go away before it says so.
	unsure string
}

// The calls to the disk that a test lets fail.
var (
	syncFile   = (*os.File).Sync
	removeFile = os.Remove
)

// newOutput refuses a name that is taken, and removes what an interrupted run of the same kind left
// in the folder.
func newOutput(destination, kind string, private bool) (*output, error) {
	if err := exists(destination); err != nil {
		return nil, err
	}
	o := &output{destination: destination, prefix: ".endstate-" + kind + "-", private: private}
	return o, o.removeLeftovers()
}

func (o *output) removeLeftovers() error {
	folder := filepath.Dir(o.destination)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	ours := regexp.MustCompile("^" + regexp.QuoteMeta(o.prefix) + `[0-9a-f]{32}\.tmp$`)
	for _, entry := range entries {
		if entry.Type().IsRegular() && ours.MatchString(entry.Name()) {
			removeUnused(filepath.Join(folder, entry.Name()))
		}
	}
	return nil
}

// errTaken says that another run removed the new file before this one could hold it.
var errTaken = errors.New("the temporary file was removed")

func (o *output) open() error {
	for attempt := 0; o.file == nil; attempt++ {
		random := make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			return err
		}
		path := filepath.Join(filepath.Dir(o.destination), o.prefix+hex.EncodeToString(random)+".tmp")
		file, err := createHeld(path, o.private)
		if errors.Is(err, errTaken) && attempt < 10 {
			continue
		}
		if err != nil {
			return err
		}
		o.file, o.names = file, []string{path}
		checkpoint.Reached("opened", path)
	}
	return nil
}

func (o *output) Write(p []byte) (int, error) {
	if err := o.open(); err != nil {
		return 0, err
	}
	return o.file.Write(p)
}

// publish gives the complete file its name in one step. The name of another file is never taken
// knowingly: see giveName for the disks that can only look at it before.
func (o *output) publish() error {
	if err := checkpoint.Flush(func() error { return syncFile(o.file) }); err != nil {
		return err
	}
	checkpoint.Reached("written", o.names[0])
	err := o.giveName()
	if errors.Is(err, fs.ErrExist) {
		return ErrOutputExists
	}
	if err != nil {
		if !slices.Contains(o.names, o.destination) {
			o.unsure = o.destination
		}
		return err
	}
	o.names = nil
	checkpoint.Reached("named", o.destination)
	return nil
}

// end closes the file, and removes it when it is not complete. It returns cause, the error that ended
// the run, and adds the place of a private file that it could not remove.
func (o *output) end(cause error) error {
	if o.file == nil {
		return cause
	}
	_ = o.file.Close() // Windows removes no open file
	left := &LeftError{Cause: cause}
	for _, name := range o.names {
		if err := removeFile(name); err != nil {
			left.Paths, left.removal = append(left.Paths, name), errors.Join(left.removal, err)
		}
	}
	if !o.private || len(left.Paths) == 0 {
		return cause
	}
	if o.unsure != "" { // it is not removed: it can be the file of another program
		left.Paths = append(left.Paths, o.unsure)
	}
	return left
}
