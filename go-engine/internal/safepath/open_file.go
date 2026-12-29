// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
)

// FilesAtOnce bounds the small files that one loop opens side by side. Nearly all the time of such a file is
// a wait for the system, above all where a virus scanner looks at each open file, so more of them than there
// are processors can wait at once.
var FilesAtOnce = min(8, 2*runtime.NumCPU())

// SideBySide calls work for each index below n, at most limit of them at once, and returns when all are done.
// It hands out the indexes in their order, and no more once one gives false. So all before a failed one are
// done too, and the first failure by index is the one that a plain loop meets.
func SideBySide(limit, n int, work func(i int) (goOn bool)) {
	if limit = min(limit, n); limit <= 1 {
		for i := 0; i < n && work(i); i++ {
		}
		return
	}
	var next atomic.Int64
	var ended atomic.Bool
	var all sync.WaitGroup
	for range limit {
		all.Go(func() {
			for !ended.Load() {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if !work(i) {
					ended.Store(true)
				}
			}
		})
	}
	all.Wait()
}

// FileID names a file on this computer, whatever path leads to it: every link to a file has the
// identity of the file.
type FileID struct{ Volume, Index uint64 }

// ErrNoIdentity says that a file or its place cannot be told from the others, also because the
// file moved while something looked.
var ErrNoIdentity = errors.New("the system does not say which file it is")

// TellsFiles reports whether index is the number of one file. A file system without such numbers
// gives 0 for every file, and one whose numbers are too long for the answer gives all ones.
func TellsFiles(index uint64) bool { return index != 0 && index != ^uint64(0) }

// PlaceOf gives the place that path leads to when each link on the way is followed. It contacts
// no other computer: for a path that leads to a network share it gives the text.
func PlaceOf(path string) (string, error) {
	if runtime.GOOS == "windows" {
		if share, err := LeadsToShare("", path); err != nil || share != "" {
			return share, err
		}
	}
	return realPlace(path)
}
