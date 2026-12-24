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

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// output is a new file that has a temporary name until it is complete. The file is made with the
// first byte, or with open. While it is open, no other run of Endstate removes it.
type output struct {
	destination string
	prefix      string
	private     bool
	file        *os.File
	path        string
}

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
		o.file, o.path = file, path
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

// publish gives the complete file its name in one step. It never takes the name of another file.
func (o *output) publish() error {
	if err := checkpoint.Flush(o.file.Sync); err != nil {
		return err
	}
	checkpoint.Reached("written", o.path)
	err := giveName(o.file, o.path, o.destination)
	if errors.Is(err, fs.ErrExist) {
		return ErrOutputExists
	}
	if err != nil {
		return err
	}
	o.path = ""
	checkpoint.Reached("named", o.destination)
	return nil
}

// discard closes the file, and removes it when it has no name yet.
func (o *output) discard() {
	if o.file == nil {
		return
	}
	_ = o.file.Close() // Windows removes no open file
	if o.path != "" {
		_ = os.Remove(o.path)
	}
}
