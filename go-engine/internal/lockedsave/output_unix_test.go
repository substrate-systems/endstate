// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

func TestOnlyThePersonReadsTheUnlockedFile(t *testing.T) { onEachDisk(t, onlyThePersonReads) }

func onlyThePersonReads(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	defer unix.Umask(unix.Umask(0)) // the system takes no rights away by itself
	looks := 0
	defer checkpoint.Observe(func(step, path string) {
		if step == "work" {
			return // there is no file yet
		}
		looks++
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", step, info, err)
		}
		if vanishing || step == "named" {
			return
		}
		if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o700 || filepath.Dir(filepath.Dir(path)) != folder {
			t.Errorf("%s: the folder of %s: %v, %v", step, path, info, err)
		}
	})()
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil || looks != 4 {
		t.Errorf("%v after %d looks", err, looks)
	}
}

func TestALinkIsATakenName(t *testing.T) {
	link := filepath.Join(t.TempDir(), "out.endstate")
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	if err := Unlock(lockedFile(t, []byte("content")), link, password, anySave, nil); !errors.Is(err, ErrOutputExists) {
		t.Error(err)
	}
}

// The folder has another name at the end. The run finds no place for the last name, and still removes its
// file. On a disk that went away the removal answers "not found" too, and the whole save can be read there.
func TestADiskThatGoesAwayKeepsAReadableCopy(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, parent := lockedFile(t, []byte("content")), t.TempDir()
	folder, away := filepath.Join(parent, "disk"), filepath.Join(parent, "away")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	defer checkpoint.Observe(func(step, _ string) {
		if step == "written" {
			if err := os.Rename(folder, away); err != nil {
				t.Fatal(err)
			}
		}
	})()
	err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil)
	var told *LeftError
	for _, name := range names(t, away) { // the empty folder of the file can stay
		if inside := names(t, filepath.Join(away, name)); len(inside) != 0 {
			t.Errorf("left %v", inside)
		}
	}
	if !errors.Is(err, os.ErrNotExist) || errors.As(err, &told) {
		t.Errorf("a folder that was moved: %v", err)
	}

	if err := errors.Join(os.RemoveAll(away), os.Mkdir(folder, 0o755)); err != nil {
		t.Fatal(err)
	}
	remove := removeFile
	defer func() { removeFile = remove }()
	removeFile = func(_ *held, path string) error { return &os.PathError{Op: "remove", Path: path, Err: os.ErrNotExist} }
	err = Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil)
	left := names(t, away)
	if len(left) != 1 || string(read(t, filepath.Join(away, left[0], unfinished))) != "content" {
		t.Fatalf("this test shows nothing: %v", left)
	}
	// The disk can also have given the last name before it went away.
	tellsWhatIsLeft(t, err, filepath.Join(folder, left[0], unfinished), filepath.Join(folder, "out.endstate"))
}

// A network disk gives the file its second name, and says that the name is taken.
func TestANameThatTheDiskGaveWithoutSayingSo(t *testing.T) {
	onADiskThatKeepsNames(t)
	noRenameWithoutReplace(t, true)
	link := linkFile
	linkFile = func(in int, from string, target int, to string) error {
		if err := link(in, from, target, to); err != nil {
			return err
		}
		return link(in, from, target, to)
	}
	folder := t.TempDir()
	if err := Unlock(lockedFile(t, []byte("content")), filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil {
		t.Fatal(err)
	}
	if left := names(t, folder); !slices.Equal(left, []string{"out.endstate"}) {
		t.Errorf("%v", left)
	}
}

// noRenameWithoutReplace makes the disk one that has no such rename, and no second name for a file
// when links is false.
func noRenameWithoutReplace(t *testing.T, links bool) {
	t.Helper()
	rename, link := renameNew, linkFile
	t.Cleanup(func() { renameNew, linkFile = rename, link })
	renameNew = func(int, string, int, string) error { return unix.EINVAL }
	if !links {
		linkFile = func(int, string, int, string) error { return unix.EPERM }
	}
}

func TestADiskWithoutARenameThatRefusesATakenName(t *testing.T) {
	onADiskThatKeepsNames(t)
	for name, links := range map[string]bool{"a second name": true, "only an ordinary rename": false} {
		t.Run(name, func(t *testing.T) {
			noRenameWithoutReplace(t, links)
			noFileIsReplaced(t)
			aFlushThatFails(t)
			folder := t.TempDir()
			if err := Unlock(lockedFile(t, []byte("content")), filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil {
				t.Fatal(err)
			}
			if left := names(t, folder); !slices.Equal(left, []string{"out.endstate"}) || string(read(t, filepath.Join(folder, left[0]))) != "content" {
				t.Errorf("%v", left)
			}
		})
	}

	// Another program takes the name between the look and the rename. A second name still refuses it.
	noRenameWithoutReplace(t, true)
	out := filepath.Join(t.TempDir(), "out.endstate")
	link := linkFile
	linkFile = func(in int, from string, target int, to string) error {
		write(t, out, []byte("of another program"))
		return link(in, from, target, to)
	}
	if err := Unlock(lockedFile(t, []byte("content")), out, password, anySave, nil); !errors.Is(err, ErrOutputExists) || string(read(t, out)) != "of another program" {
		t.Errorf("%v, %q", err, read(t, out))
	}
	linkFile = link

	// The first name cannot be removed, so the file has two.
	folder, opened := t.TempDir(), watch(t)
	out = filepath.Join(folder, "out.endstate")
	locked := lockedFile(t, []byte("content"))
	noRemoval(t)
	err := Unlock(locked, out, password, anySave, nil)
	tellsWhatIsLeft(t, err, opened()[len(opened())-1], out)
}

// On macOS the access list takes a moment. The empty folder can go in it, as a leftover of another run.
func TestAnEmptyFolderThatAnotherRunRemoves(t *testing.T) {
	onADiskThatKeepsNames(t)
	before, failed := dropAccess, errors.New("no answer about the folder")
	t.Cleanup(func() { dropAccess = before })
	locked := lockedFile(t, []byte("content"))
	for _, gone := range []int{1, 2} { // the run looks at each folder twice
		folder, calls := t.TempDir(), 0
		dropAccess = func(inside *os.File, name string) error {
			if name == "." {
				if calls++; calls == gone {
					return errors.Join(os.Remove(inside.Name()), failed)
				}
			}
			return before(inside, name)
		}
		if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil || calls != gone+2 || !slices.Equal(names(t, folder), []string{"out.endstate"}) {
			t.Errorf("gone at look %d: %v after %d looks, left %v", gone, err, calls, names(t, folder))
		}
	}

	// Any other failure is one of the run, for the folder and for the file in it.
	for _, fails := range []string{".", unfinished} {
		folder := t.TempDir()
		dropAccess = func(inside *os.File, name string) error {
			if name == fails {
				return failed
			}
			return before(inside, name)
		}
		if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); !errors.Is(err, failed) || len(names(t, folder)) != 0 {
			t.Errorf("%s: %v, left %v", fails, err, names(t, folder))
		}
	}
}

// swap does what another account can do that may rename in the folder of the new file: it takes the
// temporary folder away and puts a link to other in its place. It returns where the folder is then.
func swap(t *testing.T, path, other string) (away string) {
	t.Helper()
	away = filepath.Join(t.TempDir(), "away")
	if err := errors.Join(os.Rename(path, away), os.Symlink(other, path)); err != nil {
		t.Fatal(err)
	}
	return away
}

func TestAnotherFolderInThePlaceOfTheTemporaryOne(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, before := lockedFile(t, []byte("content")), dropAccess
	t.Cleanup(func() { dropAccess = before })

	// Between the two looks at the folder, and between the last one and the making of the file.
	for _, after := range []int{1, 2} {
		folder, other, away, looks := t.TempDir(), t.TempDir(), "", 0
		out := filepath.Join(folder, "out.endstate")
		dropAccess = func(inside *os.File, name string) error {
			err := before(inside, name)
			if name == "." {
				if looks++; looks == after {
					away = swap(t, inside.Name(), other)
				}
			}
			return err
		}
		stop := checkpoint.Observe(func(step, _ string) {
			if in := names(t, other); len(in) != 0 {
				t.Errorf("%s: the other folder holds %v", step, in)
			}
		})
		err := Unlock(locked, out, password, anySave, nil)
		stop()
		// macOS looks at the rights once more, and does not find the folder then.
		if err == nil && string(read(t, out)) != "content" || err != nil && (!errors.Is(err, errNotOwn) || !absent(out)) {
			t.Errorf("after look %d: %v", after, err)
		}
		if away == "" || len(names(t, away)) != 0 {
			t.Errorf("after look %d: left %v in %q", after, names(t, away), away)
		}
	}
	dropAccess = before

	// Between the last byte and the name.
	folder, other := t.TempDir(), t.TempDir()
	out := filepath.Join(folder, "out.endstate")
	write(t, filepath.Join(other, unfinished), []byte("of another account"))
	defer checkpoint.Observe(func(step, path string) {
		if step == "written" {
			swap(t, filepath.Dir(path), other)
		}
	})()
	if err := Unlock(locked, out, password, anySave, nil); err != nil || string(read(t, out)) != "content" || len(names(t, other)) != 1 {
		t.Errorf("%v, and the other folder holds %v", err, names(t, other))
	}
}

// Before this run holds its folder, something else can be at its path: a link, another disk over it, or a
// folder of the person that is in use.
func TestWhatIsNotTheTemporaryFolder(t *testing.T) {
	own := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(own, link); err != nil {
		t.Fatal(err)
	}
	if folder, err := openFolder(unix.AT_FDCWD, link, link); err == nil {
		_ = folder.Close()
		t.Error("a link was followed")
	}

	around, err := holdPlace(filepath.Dir(own))
	if err != nil {
		t.Fatal(err)
	}
	defer around.Close()
	disk, err := diskNumber(around)
	if err != nil {
		t.Fatal(err)
	}
	keep := func(disk uint64) error {
		folder, err := openFolder(unix.AT_FDCWD, own, own)
		if err != nil {
			t.Fatal(err)
		}
		defer folder.Close()
		return keepFolder(folder, disk)
	}
	if err := keep(disk); err != nil {
		t.Error(err)
	}
	// A disk that another account puts there can say that it knows no owners.
	ownersCount(t, false)
	if err := keep(disk + 1); !errors.Is(err, errNotOwn) {
		t.Errorf("a folder on another disk: %v", err)
	}
	write(t, filepath.Join(own, "file"), nil)
	if err := os.Chmod(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := keep(disk); !errors.Is(err, errNotOwn) {
		t.Errorf("a folder in use: %v", err)
	}
	if info, err := os.Stat(own); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("a folder in use got other rights: %v, %v", info, err)
	}
}

// The folder for the file is of the person or of the system, and so is the disk that it is on. Else nothing
// is made there, and the person types no password. A locked copy can go everywhere.
func TestAFolderOfAnotherAccount(t *testing.T) { onEachDisk(t, aFolderOfAnotherAccount) }

func aFolderOfAnotherAccount(t *testing.T) {
	locked, me := lockedFile(t, []byte("content")), os.Geteuid()
	plain := filepath.Join(t.TempDir(), "plain")
	write(t, plain, []byte("content"))
	t.Cleanup(func() { account, mountedBy = os.Geteuid, mounter })
	silent := errors.New("no answer about the disk")
	for name, place := range map[string]struct {
		account, mounter int
		answer           error
		owners           bool
		want             error
	}{
		"of the person, on a disk of the system":     {me, 0, nil, true, nil},
		"of the person, on a disk of the person":     {me, me, nil, true, nil},
		"on a stick without owners":                  {me, 0, nil, false, nil},
		"of somebody else":                           {me + 1, 0, nil, true, errOtherPlace},
		"of a person, for root":                      {0, 0, nil, true, errOtherPlace},
		"on a disk of somebody else":                 {me, me + 1, nil, true, errOtherDisk},
		"on a disk of somebody else, without owners": {me, me + 1, nil, false, errOtherDisk},
		"on a disk that nobody answers for":          {me, 0, silent, true, silent},
	} {
		if me == 0 && errors.Is(place.want, errOtherPlace) {
			continue // the folder of this test is one of the system
		}
		t.Run(name, func(t *testing.T) {
			ownersCount(t, place.owners)
			account = func() int { return place.account }
			mountedBy = func(*os.File) (int, error) { return place.mounter, place.answer }
			folder, made := t.TempDir(), false
			defer checkpoint.Observe(func(step, _ string) { made = made || step == "created" })()
			out := filepath.Join(folder, "out.endstate")
			for _, err := range []error{CanUnlock(locked, out), Unlock(locked, out, password, anySave, nil)} {
				if !errors.Is(err, place.want) || err != nil && !errors.Is(err, ErrNotPrivate) {
					t.Errorf("%v, want %v", err, place.want)
				}
			}
			if left := len(names(t, folder)); made != (place.want == nil) || (left == 1) != made {
				t.Errorf("a file was made: %v, and %d are left", made, left)
			}
			if err := lock(plain, filepath.Join(folder, "locked.endstate"), password, lowCost, anySave); err != nil {
				t.Errorf("lock: %v", err)
			}
		})
	}
}

// The system itself owns folders in which everybody can put a file.
func TestAFolderOfTheSystem(t *testing.T) {
	info, err := os.Stat("/")
	if err != nil {
		t.Fatal(err)
	}
	if info.Sys().(*syscall.Stat_t).Uid != 0 {
		t.Skip("another account owns the first folder of this machine")
	}
	place, err := holdPlace("/")
	if err != nil {
		t.Fatal(err)
	}
	_ = place.Close()
}

// The path of the folder can have a link in it, and the link can change. The file stays in the folder that
// the run looked at, and the person hears of no file that is not at the path.
func TestThePathOfTheFolderChanges(t *testing.T) { onEachDisk(t, thePathOfTheFolderChanges) }

func thePathOfTheFolderChanges(t *testing.T) {
	locked := lockedFile(t, []byte("content"))
	for _, at := range []string{"", "work", "created", "written"} {
		folder, other, link := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(folder, link); err != nil {
			t.Fatal(err)
		}
		stop := checkpoint.Observe(func(step, _ string) {
			if step == at {
				if err := errors.Join(os.Remove(link), os.Symlink(other, link)); err != nil {
					t.Fatal(err)
				}
			}
			if in := names(t, other); len(in) != 0 {
				t.Errorf("%s: the other folder holds %v", step, in)
			}
		})
		err := Unlock(locked, filepath.Join(link, "out.endstate"), password, anySave, nil)
		stop()
		if at == "" {
			if err != nil || string(read(t, filepath.Join(folder, "out.endstate"))) != "content" {
				t.Errorf("a folder behind a link: %v", err)
			}
			continue
		}
		if !errors.Is(err, ErrNotPrivate) || len(names(t, folder)) != 0 || len(names(t, other)) != 0 {
			t.Errorf("another folder at %q: %v, left %v and %v", at, err, names(t, folder), names(t, other))
		}
	}
}

// ownersCount makes the disk one that knows owners, or one that gives everything one owner.
func ownersCount(t *testing.T, known bool) {
	t.Helper()
	before := oneOwner
	t.Cleanup(func() { oneOwner = before })
	oneOwner = func(*unix.Statfs_t) bool { return !known }
}

// The test has one account. So the run hears that it is another one, for which the folder, or only the file
// in it, belongs to somebody else. Root is such a one where a network folder gives its files to another
// account.
func TestWhatBelongsToAnotherAccount(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, me := lockedFile(t, []byte("content")), os.Geteuid()
	t.Cleanup(func() { account = os.Geteuid })
	for _, other := range []int{me + 1, 0} {
		if other == me {
			continue
		}
		for _, what := range []string{"folder", "file"} {
			for _, known := range []bool{true, false} {
				ownersCount(t, known)
				folder, now, made := t.TempDir(), me, false
				account = func() int { return now }
				stop := checkpoint.Observe(func(step, _ string) {
					made = made || step == "created"
					if step == map[string]string{"folder": "work", "file": "created"}[what] {
						now = other // the folder around it is of this account
					}
				})
				out := filepath.Join(folder, "out.endstate")
				err := Unlock(locked, out, password, anySave, nil)
				stop()
				if !known {
					if err != nil || string(read(t, out)) != "content" {
						t.Errorf("%d, %s, a disk without owners: %v", other, what, err)
					}
					continue
				}
				if !errors.Is(err, errOwner) || !errors.Is(err, ErrNotPrivate) || made != (what == "file") || len(names(t, folder)) != 0 {
					t.Errorf("%d, %s: %v, the file was made: %v, left %v", other, what, err, made, names(t, folder))
				}
			}
		}
	}
}

// Who got rights on the new folder can open its mode before the file is there. The refusal of a mode counts
// only on a disk that sets modes.
func TestTheModeOfTheTemporaryFolder(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, drop, shut := lockedFile(t, []byte("content")), dropAccess, closeToOthers
	t.Cleanup(func() { dropAccess, closeToOthers = drop, shut })
	for name, disk := range map[string]struct {
		answer error
		modes  bool
		works  bool
	}{
		"sets it":                       {nil, true, true},
		"refuses":                       {unix.EPERM, true, false},
		"has no such call":              {unix.ENOTSUP, true, true},
		"refuses and sets none":         {unix.EPERM, false, true},
		"denies and sets none":          {unix.EACCES, false, true},
		"breaks, and would set none":    {unix.EIO, false, false},
		"takes it, and would set none":  {nil, false, true},
		"has no such call and no modes": {unix.ENOSYS, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			before := noModes
			t.Cleanup(func() { noModes = before })
			noModes = func(*unix.Statfs_t) bool { return !disk.modes }
			opened := false
			dropAccess = func(inside *os.File, name string) error {
				err := drop(inside, name)
				if !opened {
					opened = true
					err = errors.Join(err, os.Chmod(inside.Name(), 0o777))
				}
				return err
			}
			closeToOthers = func(folder *os.File) error {
				if disk.answer != nil {
					return disk.answer
				}
				return shut(folder)
			}
			defer checkpoint.Observe(func(step, path string) {
				if step != "created" || disk.answer != nil {
					return
				}
				if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o700 {
					t.Errorf("the file came into %v, %v", info, err)
				}
			})()
			folder := t.TempDir()
			err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil)
			if !opened || (err == nil) != disk.works || !disk.works && (!errors.Is(err, disk.answer) || len(names(t, folder)) != 0) {
				t.Errorf("%v, left %v", err, names(t, folder))
			}
		})
	}
}

// Between the making of the file and the lock on it, another run can take the lock, or remove the file.
func TestAFileThatAnotherRunHoldsIsNotUsed(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked := lockedFile(t, []byte("content"))
	for name, meddle := range map[string]func(path string) error{
		"holds it": func(path string) error {
			other, err := os.Open(path)
			if err != nil {
				return err
			}
			t.Cleanup(func() { _ = other.Close() })
			return unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		},
		"removes it": os.Remove,
		"removes its folder too": func(path string) error {
			return errors.Join(os.Remove(path), os.Remove(filepath.Dir(path)))
		},
	} {
		var made []string
		stop := checkpoint.Observe(func(step, path string) {
			if step == "opened" {
				made = append(made, path)
			}
			if step == "created" {
				if made = append(made, path); len(made) == 1 {
					if err := meddle(path); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
		out := filepath.Join(t.TempDir(), "out.endstate")
		err := Unlock(locked, out, password, anySave, nil)
		stop()
		// Made twice, and only the second one was used.
		if err != nil || len(made) != 3 || made[0] == made[1] || made[1] != made[2] || string(read(t, out)) != "content" {
			t.Errorf("%s: %v, %v", name, err, made)
		}
	}
}

// A folder can take new files and not say what is in it, like a box for letters.
func TestAFolderThatShowsNoNames(t *testing.T) { onEachDisk(t, aFolderThatShowsNoNames) }

func aFolderThatShowsNoNames(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	plain := filepath.Join(t.TempDir(), "plain")
	write(t, plain, []byte("content"))
	if err := os.Chmod(folder, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil {
		t.Errorf("unlock: %v", err)
	}
	if err := lock(plain, filepath.Join(folder, "locked.endstate"), password, lowCost, anySave); err != nil {
		t.Errorf("lock: %v", err)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := names(t, folder); !slices.Equal(got, []string{"locked.endstate", "out.endstate"}) {
		t.Errorf("the folder holds %v", got)
	}
}

// The person does not type a password for nothing.
func TestAFolderThatTakesNoFileIsSeenBeforeThePassword(t *testing.T) {
	folder := t.TempDir()
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	want := os.ErrPermission
	if os.Geteuid() == 0 {
		want = nil // such an account can write everywhere
	}
	if err := CanUnlock(lockedFile(t, []byte("content")), filepath.Join(folder, "out.endstate")); !errors.Is(err, want) {
		t.Errorf("%v, want %v", err, want)
	}
}
