// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

// The calls to the disk that a test lets fail.
var (
	renameNew = renameNoReplace
	linkFile  = func(folder int, from string, target int, to string) error {
		return unix.Linkat(folder, from, target, to, 0)
	}
	linkNameless  = giveNameless
	dropAccess    = dropAccessList
	closeToOthers = func(folder *os.File) error {
		return again(func() error { return unix.Fchmod(int(folder.Fd()), 0o700) })
	}
)

// What a test cannot have: another account, and a disk of another kind.
var (
	account   = os.Geteuid
	oneOwner  = givesOneOwner
	noModes   = givesNoModes
	mountedBy = mounter
)

// canMakeFile says before the question for a password why no file can come into folder.
func canMakeFile(folder string) error {
	if err := unix.Access(folder, unix.W_OK|unix.X_OK); err != nil {
		return &os.PathError{Op: "write", Path: folder, Err: err}
	}
	return nil
}

var (
	errOtherPlace = fmt.Errorf("%w: the folder belongs to another account", ErrNotPrivate)
	errOtherDisk  = fmt.Errorf("%w: another account connected the disk of this folder", ErrNotPrivate)
	errOtherPath  = fmt.Errorf("%w: its path leads to another folder now", ErrNotPrivate)
)

// holdPlace opens the folder for a private file, and refuses one that is not of this account or of root, or
// that is on a disk which another account mounted. Whoever owns such a place can take all that comes into
// it, and a disk of another account tells about owners what that account wants. Every later step starts at
// the open folder. So a link, a mount or another folder that comes to its path later changes nothing.
func holdPlace(folder string) (*os.File, error) {
	number, path := -1, folder+"/." // the dot brings in a disk that the system mounts only when somebody uses it
	open := func(how int) error {
		return again(func() (err error) {
			number, err = unix.Open(path, how|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
			return err
		})
	}
	err := open(unix.O_RDONLY)
	if errors.Is(err, unix.EACCES) {
		err = open(searchOnly) // a folder can take new files and list none
	}
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: folder, Err: err}
	}
	place := os.NewFile(uintptr(number), folder)
	if err := mustBeOurs(place); err != nil {
		_ = place.Close()
		return nil, &os.PathError{Op: "protect", Path: folder, Err: err}
	}
	return place, nil
}

func mustBeOurs(place *os.File) error {
	ours := func(user int) bool { return user == 0 || user == account() }
	var own unix.Stat_t
	if err := again(func() error { return unix.Fstat(int(place.Fd()), &own) }); err != nil {
		return err
	}
	if !ours(int(own.Uid)) {
		return errOtherPlace
	}
	// A disk that ignores owners can name the account that asks. Who mounted it is the only answer then.
	if by, err := mountedBy(place); err != nil {
		return fmt.Errorf("%w: %w", ErrNotPrivate, err)
	} else if !ours(by) {
		return errOtherDisk
	}
	return nil
}

// from is where path is for a call that starts in around, the open folder that it is in.
func from(around *os.File, path string) (folder int, name string) {
	if around == nil {
		return unix.AT_FDCWD, path
	}
	return int(around.Fd()), filepath.Base(path)
}

// createHeld makes a new file: without a name when mayVanish and the disk can do that, else at path with
// a lock on it until it is closed. A private one comes into around, the folder that holdPlace opened, and
// has then a folder of its own at path. Nobody else ever gets into that one, also not when the folder around
// it passes on rights to new files, or when another account puts something else at path.
func createHeld(around *os.File, path string, private, mayVanish bool) (held, error) {
	mode := os.FileMode(0o666)
	if private {
		mode = 0o600
	}
	folder, name := from(around, path)
	if mayVanish {
		if file := createNameless(folder, filepath.Dir(name), mode); file != nil {
			made := held{file: file, path: pathOf(file), nameless: true, dies: true}
			checkpoint.Reached("created", made.path)
			return made, nil
		}
	}
	made := held{path: path}
	if private {
		if err := again(func() error { return unix.Mkdirat(folder, name, 0o700) }); err != nil {
			return held{}, &os.PathError{Op: "mkdir", Path: path, Err: err}
		}
		made = held{path: filepath.Join(path, unfinished), folder: path}
	}
	if err := made.create(around, mode); err != nil {
		if made.file != nil {
			_ = made.file.Close()
			_ = made.remove(made.path)
		}
		if made.folder != "" {
			_ = made.inside.Close()
			_ = unix.Unlinkat(folder, name, unix.AT_REMOVEDIR) // only an empty one
		}
		return held{}, err
	}
	return made, nil
}

var (
	// errNotOwn says that the folder at the path of the new one is none that this run made.
	errNotOwn = fmt.Errorf("%w: another program changed the temporary folder", ErrNotPrivate)
	errOwner  = fmt.Errorf("%w: what this account makes there belongs to another one", ErrNotPrivate)
)

// create makes the file. From the making of its folder on, every step goes through that open folder.
func (h *held) create(around *os.File, mode os.FileMode) error {
	if h.folder != "" {
		place, own := from(around, h.folder)
		disk, err := diskNumber(around)
		if err == nil {
			h.inside, err = openFolder(place, own, h.folder)
		}
		if err == nil {
			err = keepFolder(h.inside, disk)
		}
		if err != nil {
			var there unix.Stat_t
			if unix.Fstatat(place, own, &there, unix.AT_SYMLINK_NOFOLLOW) == unix.ENOENT { // another run took the empty folder for a leftover
				return errTaken
			}
			return err
		}
	}
	folder, name := h.at()
	number := -1
	if err := again(func() (err error) {
		number, err = unix.Openat(folder, name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, uint32(mode))
		return err
	}); err != nil {
		if h.folder != "" && os.IsNotExist(err) { // the same
			return errTaken
		}
		return &os.PathError{Op: "open", Path: h.path, Err: err}
	}
	h.file = os.NewFile(uintptr(number), h.path)
	checkpoint.Reached("created", h.path)
	// Another run can look at the file before the lock is there, take the lock and remove the file.
	// A disk that knows no locks is no reason to stop: there nobody gets a lock, and nothing is removed.
	if err := unix.Flock(number, unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) || !hasName(h.file, folder, name) {
		return errTaken
	}
	if h.folder == "" {
		return nil
	}
	if err := dropAccess(h.inside, name); err != nil {
		return err
	}
	return mustOwn(h.file)
}

// keepFolder makes the open folder one that no other account owns or can change, and that stays so. disk is
// the number of the disk on which this run made it. An account that got rights from the folder around it can
// take this one, and then change its list and its mode at any moment. But it cannot give the folder back. So
// the owner is the last look: when the list was empty before it, and the folder is still of this account,
// nobody else has a right or can get one.
func keepFolder(folder *os.File, disk uint64) error {
	refuse := func(why error) error { return &os.PathError{Op: "protect", Path: folder.Name(), Err: why} }
	if others, _ := folder.Readdirnames(1); len(others) > 0 {
		return refuse(errNotOwn) // the rights of another folder of the person are not ours to change
	}
	// Another account can put a disk of its own over the folder. That disk would name any owner, or none.
	if own, err := diskNumber(folder); err != nil {
		return err
	} else if own != disk {
		return refuse(errNotOwn)
	}
	if err := dropAccess(folder, "."); err != nil {
		return err
	}
	if err := mustOwn(folder); err != nil {
		return err
	}
	// A disk that sets no mode may refuse its owner. It is one that this account or root mounted, and there
	// the server or the system decides who reads, as on a disk that takes the mode and ignores it.
	if err := closeToOthers(folder); err != nil && !noSuchCall(err) && !(errors.Is(err, fs.ErrPermission) && isDisk(folder, noModes)) {
		return refuse(err)
	}
	if err := dropAccess(folder, "."); err != nil {
		return err
	}
	return mustOwn(folder)
}

// mustOwn refuses a folder or a file of another account. What root makes belongs to root, so a run as root
// passes too, but not into a network folder that gives the files of root to another account.
func mustOwn(file *os.File) error {
	var own unix.Stat_t
	err := again(func() error { return unix.Fstat(int(file.Fd()), &own) })
	if err == nil && own.Uid != uint32(account()) && !isDisk(file, oneOwner) {
		err = errOwner
	}
	if err != nil {
		return &os.PathError{Op: "protect", Path: file.Name(), Err: err}
	}
	return nil
}

// isDisk asks the system about the disk. What the folder says is no answer: another account may have
// changed it. A disk about which there is no answer is none of the kind.
func isDisk(file *os.File, ofKind func(*unix.Statfs_t) bool) bool {
	var disk unix.Statfs_t
	err := again(func() error { return unix.Fstatfs(int(file.Fd()), &disk) })
	return err == nil && ofKind(&disk)
}

func diskNumber(folder *os.File) (uint64, error) {
	var at unix.Stat_t
	if err := again(func() error { return unix.Fstat(int(folder.Fd()), &at) }); err != nil {
		return 0, &os.PathError{Op: "protect", Path: folder.Name(), Err: err}
	}
	return uint64(at.Dev), nil
}

// openFolder takes hold of the folder with that name, and not of one that a link there leads to.
func openFolder(in int, name, path string) (*os.File, error) {
	number := -1
	if err := again(func() (err error) {
		number, err = unix.Openat(in, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		return err
	}); err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(number), path), nil
}

// at is where the file is for a call that starts in an open folder.
func (h *held) at() (folder int, name string) {
	if h.inside != nil {
		return int(h.inside.Fd()), unfinished
	}
	return unix.AT_FDCWD, h.path
}

func hasName(file *os.File, folder int, name string) bool {
	var held, named unix.Stat_t
	err := again(func() error { return unix.Fstat(int(file.Fd()), &held) })
	if err == nil {
		err = again(func() error { return unix.Fstatat(folder, name, &named, unix.AT_SYMLINK_NOFOLLOW) })
	}
	return err == nil && held.Dev == named.Dev && held.Ino == named.Ino
}

// again repeats a call that a signal interrupted, as package os does.
func again(call func() error) error {
	for {
		if err := call(); err != unix.EINTR {
			return err
		}
	}
}

// remove takes a name away. The unfinished file goes wherever its folder is by now.
func (h *held) remove(path string) error {
	if h.inside == nil || path != h.path {
		return os.Remove(path)
	}
	if err := again(func() error { return unix.Unlinkat(int(h.inside.Fd()), unfinished, 0) }); err != nil {
		return &os.PathError{Op: "remove", Path: path, Err: err}
	}
	return nil
}

// removeUnused removes the file unless a run still holds it.
func removeUnused(path string) { removeUnusedAt(unix.AT_FDCWD, path) }

// removeUnusedFolder does the same for a file in a folder of its own, and for the folder.
func removeUnusedFolder(path string) {
	if folder, err := openFolder(unix.AT_FDCWD, path, path); err == nil {
		removeUnusedAt(int(folder.Fd()), unfinished)
		_ = folder.Close()
	}
	_ = unix.Rmdir(path) // only when it is empty
}

func removeUnusedAt(folder int, name string) {
	number, err := unix.Openat(folder, name, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer unix.Close(number)
	if unix.Flock(number, unix.LOCK_EX|unix.LOCK_NB) == nil {
		_ = unix.Unlinkat(folder, name, 0)
	}
}

func (o *output) removeFolder() {
	if o.folder != "" {
		folder, name := from(o.around, o.folder)
		_ = unix.Unlinkat(folder, name, unix.AT_REMOVEDIR) // only an empty folder, and no file that is there now
	}
}

// atPath says whether the path that the person gave still leads to the folder that the run holds. The
// answer names that path, and somebody may have moved the folder.
func (o *output) atPath() error {
	if o.around == nil {
		return nil
	}
	now, err := os.Stat(filepath.Dir(o.destination))
	if err != nil {
		return err
	}
	if place, err := o.around.Stat(); err != nil {
		return err
	} else if !os.SameFile(now, place) {
		return errOtherPath
	}
	return nil
}

func (o *output) giveName() error {
	if err := o.atPath(); err != nil {
		return &os.LinkError{Op: "rename", Old: o.path, New: o.destination, Err: err}
	}
	target, last := from(o.around, o.destination)
	if o.nameless {
		// A network disk can say "taken" about the name that it has just given itself.
		err := linkNameless(o.file, target, last)
		if err != nil && !hasName(o.file, unix.AT_FDCWD, o.destination) {
			if !errors.Is(err, fs.ErrExist) && absent(o.destination) {
				err = errors.Join(errNoLink, err)
			}
			return &os.LinkError{Op: "link", Old: o.path, New: o.destination, Err: err}
		}
		o.names = []string{o.destination}
		return checkpoint.Flush(func() error { return flushName(o.file, o.destination) })
	}
	folder, name := o.at()
	err := renameNew(folder, name, target, last)
	if noSuchCall(err) {
		// This disk cannot refuse a taken name in a rename. It can when the file gets a second name.
		// A network disk can say "taken" about the name that it has just given itself.
		if err = linkFile(folder, name, target, last); err == nil || hasName(o.file, unix.AT_FDCWD, o.destination) {
			err = nil
			o.names = append(o.names, o.destination)
			if err := removeFile(&o.held, o.path); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrExist) {
			// It knows no second name either. Another program can still take the name between these two
			// lines, and would lose its file.
			if err := exists(o.destination); err != nil {
				return err
			}
			err = again(func() error { return unix.Renameat(folder, name, target, last) })
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: o.path, New: o.destination, Err: err}
	}
	o.names = []string{o.destination}
	return checkpoint.Flush(func() error { return flushName(o.file, o.destination) })
}

// flushName brings the new name to the disk. Some disks do it with a flush of the file, others with
// one of the folder. A disk that has no such call, or a folder that nobody may open, is no error.
func flushName(file *os.File, destination string) error {
	err := syncFile(file)
	if folder, openErr := os.Open(filepath.Dir(destination)); openErr == nil {
		if folderErr := folder.Sync(); err == nil && !noSuchCall(folderErr) {
			err = folderErr
		}
		_ = folder.Close()
	}
	return err
}

func noSuchCall(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS)
}
