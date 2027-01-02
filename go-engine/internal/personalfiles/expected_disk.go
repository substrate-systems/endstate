// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"errors"
	"os"
)

// ErrOtherDisk says that the path leads to another disk than the one that the caller chose.
var ErrOtherDisk = errors.New("this is not the disk that was chosen")

// expectedDisk is the folder that the caller chose, with the ID of the disk that it saw there.
// The folder stays open for the run. While it is open, the system gives its numbers to no
// other folder, so a look at the path says whether it still leads to the same disk.
//
// A nil one stands for a caller that knows no ID. It agrees with every disk.
type expectedDisk struct {
	id, path string
	folder   *os.File
	info     os.FileInfo
	gone     error // for a path that leads nowhere any more
}

// expectDisk opens path. It comes before the list of the disks, so that the ID in that list is
// the one of the open folder.
func expectDisk(path, id string, gone error) (*expectedDisk, error) {
	if id == "" {
		return nil, nil
	}
	folder, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := folder.Stat()
	if err != nil {
		_ = folder.Close()
		return nil, err
	}
	return &expectedDisk{id: id, path: path, folder: folder, info: info, gone: gone}, nil
}

// is compares the disk that the list has for the path. found is nil when it has none.
func (e *expectedDisk) is(found *Disk) error {
	if e == nil {
		return nil
	}
	if found == nil || found.ID != e.id {
		return ErrOtherDisk
	}
	return e.still()
}

// still says whether the path leads to the open folder. It costs one look at one folder, so a
// run asks right before it writes.
func (e *expectedDisk) still() error {
	if e == nil {
		return nil
	}
	info, err := os.Stat(e.path)
	if err != nil {
		return e.gone
	}
	if !os.SameFile(e.info, info) {
		return ErrOtherDisk
	}
	return nil
}

func (e *expectedDisk) close() {
	if e != nil {
		_ = e.folder.Close()
	}
}
