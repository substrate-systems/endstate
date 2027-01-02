// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// held is a new file while it is not complete. No other run of Endstate removes it as long as it is open.
type held struct {
	file *os.File
	path string // where it is
	// nameless: the file is in no folder. Nobody finds it, and it is gone with the program and after
	// a loss of power.
	nameless bool
	// dies: the system removes the file when the program ends, whatever ends it.
	dies   bool
	folder string   // made for this file alone
	inside *os.File // that folder, open until the end. What its path leads to can change
}

// output is a new file that gets its name when it is complete. It is made with the first byte, or with
// open.
type output struct {
	destination string
	prefix      string
	private     bool
	tell        func(path string) error // hears where a private file can stay after a sudden end
	named       bool                    // the disk gives no name to a nameless file
	around      *os.File                // the folder of a private file, see holdPlace

	release func()     // see holding
	held               // only the run itself changes this and what follows, and only with lock
	lock    sync.Mutex // taken by a signal too
	// names are the names that the file has while it is not complete, and that only a removal ends.
	names []string
	// unsure is the destination when the disk gave no clear answer about the last name: a network
	// disk can give it and go away before it says so.
	unsure   string
	heard    bool // a signal
	stopped  bool // by a signal
	finished bool // the file is complete and has its name
	ended    bool // the run goes no further, and nothing more is removed
}

// The calls to the disk that a test lets fail.
var (
	syncFile   = (*os.File).Sync
	removeFile = (*held).remove
	// vanishing lets the system remove an unfinished file by itself, where it can.
	vanishing = true
)

// unfinished is the name of the file in a folder that was made for it.
const unfinished = "unfinished-copy"

// newOutput refuses a name that is taken, and for a private file a folder of somebody else. It removes what
// an interrupted run of the same kind left in the folder.
func newOutput(destination, kind string, private bool, tell func(path string) error) (*output, error) {
	if err := exists(destination); err != nil {
		return nil, err
	}
	o := &output{destination: destination, prefix: ".endstate-" + kind + "-", private: private, tell: tell, release: func() {}}
	if private {
		around, err := holdPlace(filepath.Dir(destination))
		if err != nil {
			return nil, err
		}
		o.around = around
	}
	if err := o.removeLeftovers(); err != nil {
		_ = o.around.Close() // also when there is none
		return nil, err
	}
	return o, nil
}

func (o *output) removeLeftovers() error {
	folder := filepath.Dir(o.destination)
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrPermission) {
		return nil // a folder can take new files and list none
	}
	if err != nil {
		return err
	}
	ours := regexp.MustCompile("^" + regexp.QuoteMeta(o.prefix) + `[0-9a-f]{32}\.tmp$`)
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		switch {
		case !ours.MatchString(entry.Name()):
		case entry.Type().IsRegular():
			removeUnused(path)
		case entry.IsDir():
			removeUnusedFolder(path)
		}
	}
	return nil
}

// errTaken says that another run removed the new file before this one could hold it.
var errTaken = errors.New("the temporary file was removed")

// errDisk says that the rights of a file there do not count, or that another computer keeps them.
var errDisk = fmt.Errorf("%w: its disk keeps no rights of files, or is not one of this computer", ErrNotPrivate)

// errNoLink says that the disk gives no name to a file that was made without one.
var errNoLink = errors.New("a nameless file gets no name here")

func (o *output) open() error {
	if o.file != nil {
		return nil
	}
	if !o.named {
		o.release = holding(o.stop)
	}
	made, err := o.makeFile()
	if err != nil {
		return err
	}
	o.lock.Lock()
	o.held = made
	if !made.nameless && !made.dies {
		o.names = []string{made.path}
	}
	stopped := o.stopped
	o.lock.Unlock()
	if stopped {
		return ErrStopped
	}
	if o.private && !o.nameless && o.tell != nil {
		if err := o.tell(o.path); err != nil {
			return fmt.Errorf("%w: %w", ErrNotTold, err)
		}
	}
	checkpoint.Reached("opened", o.path)
	return nil
}

// makeFile makes it under a free name. A private one comes back only when others cannot read it.
func (o *output) makeFile() (held, error) {
	for attempt := 0; ; attempt++ {
		random := make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			return held{}, err
		}
		path := filepath.Join(filepath.Dir(o.destination), o.prefix+hex.EncodeToString(random)+".tmp")
		made, err := createHeld(o.around, path, o.private, vanishing && !o.named)
		if !errors.Is(err, errTaken) || attempt == 10 {
			return made, err
		}
	}
}

// tryPrivate makes the file of Unlock with nothing in it and removes it. So a place that does not keep it
// from others is refused before the question for a password.
func tryPrivate(destination string) error {
	o, err := newOutput(destination, "unlock", true, nil)
	if err != nil {
		return err
	}
	defer func() { _, _ = o.inside.Close(), o.around.Close() }() // also when there is none
	if o.held, err = o.makeFile(); err != nil {
		return err
	}
	_ = o.file.Close()
	if !o.dies {
		err = removeFile(&o.held, o.path)
	}
	o.removeFolder()
	return err
}

// CanKeepPrivate gives the error that Unlock would give for the new file destination, when its folder does
// not keep a file from other accounts.
func CanKeepPrivate(destination string) error { return tryPrivate(destination) }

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
	checkpoint.Reached("written", o.path)
	err := o.place()
	if errors.Is(err, errNoLink) {
		if err = o.copyToNamed(); err == nil {
			err = o.place()
		}
	}
	if errors.Is(err, fs.ErrExist) {
		return ErrOutputExists
	}
	if err != nil {
		return err
	}
	checkpoint.Reached("named", o.destination)
	return nil
}

func (o *output) place() error {
	o.lock.Lock()
	defer o.lock.Unlock()
	if o.stopped {
		return ErrStopped
	}
	if err := o.giveName(); err != nil {
		if !errors.Is(err, fs.ErrExist) && !slices.Contains(o.names, o.destination) && !(o.nameless && absent(o.destination)) {
			o.unsure = o.destination
		}
		return err
	}
	o.names, o.dies, o.finished = nil, false, true
	return nil
}

// copyToNamed goes on with a file that has a name from the start.
func (o *output) copyToNamed() error {
	nameless := o.file
	defer nameless.Close()
	o.lock.Lock()
	o.held, o.named = held{}, true
	o.lock.Unlock()
	if err := o.open(); err != nil {
		return err
	}
	if _, err := io.Copy(o.file, io.NewSectionReader(nameless, 0, math.MaxInt64)); err != nil {
		return err
	}
	return checkpoint.Flush(func() error { return syncFile(o.file) })
}

// stop is what a signal does: the file goes at once, and the run ends with ErrStopped at its next
// step. A file that is complete by then stays. The next signal ends a run that hangs before that step.
// While a removal hangs, for example on a network disk that does not answer, no signal does anything.
func (o *output) stop(by os.Signal) {
	o.lock.Lock()
	defer o.lock.Unlock()
	if !o.finished && !o.stopped {
		stoppedBy.Store(&by)
	}
	if o.ended {
		return // the answer comes now
	}
	if !o.finished {
		o.stopped = true
		_, _ = o.discard()
	}
	if o.heard {
		endBy(by)
	}
	o.heard = true
}

// discard closes the file and removes it. It returns the places where it can still be.
func (o *output) discard() (left []string, failed error) {
	if o.file == nil {
		return nil, nil
	}
	checkpoint.Reached("closing", o.path)
	_ = o.file.Close() // Windows removes no open file
	checkpoint.Reached("removing", o.path)
	for _, name := range o.names {
		if err := removeFile(&o.held, name); err != nil {
			left, failed = append(left, name), errors.Join(failed, err)
		}
	}
	o.names = left
	if o.dies && !o.nameless && !absent(o.path) {
		left, failed = append(left, o.path), errors.New("the system did not remove the file")
	}
	o.removeFolder()
	return left, failed
}

// absent reports whether there is surely no such file. A disk that went away says "not found" too.
func absent(path string) bool {
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return false
	}
	_, err := os.Stat(filepath.Dir(path))
	return err == nil
}

// end closes the file, and removes it when it is not complete. It returns cause, the error that ended
// the run, and adds the place of a private file that it could not remove.
func (o *output) end(cause error) error {
	defer o.release() // last: a signal must not end the program before the removal is done
	o.lock.Lock()
	defer o.lock.Unlock()
	defer func() { _, _ = o.inside.Close(), o.around.Close() }() // also when there is none
	o.ended = true
	if o.finished {
		_ = o.file.Close()
		o.removeFolder()
		return cause
	}
	if o.stopped {
		cause = ErrStopped
	}
	left := &LeftError{Cause: cause}
	left.Paths, left.removal = o.discard()
	if o.unsure != "" && (len(left.Paths) > 0 || o.nameless || o.file == nil) {
		left.Paths = append(left.Paths, o.unsure) // not removed: it can be the file of another program
	}
	if !o.private || len(left.Paths) == 0 {
		return cause
	}
	return left
}
