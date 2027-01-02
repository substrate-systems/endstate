// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"archive/zip"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Installer installs apps from links on this computer. Who uses one holds the lock of the machine state
// from before the first call until after the last.
type Installer struct {
	root, stateFolder string
	startMenu         string // the entries of the person
	commonMenu        string // the entries for everybody who uses this computer

	run     string // that the new apps belong to
	entries int    // the limit of an archive
	bytes   uint64 // the same, for what it holds
	system

	// Announce is called when the files of an app are complete, before they get their place. After an error
	// the app is not installed.
	Announce func() error
}

// system is what only Windows has, and what a test replaces.
type system struct {
	free      func(folder string) (uint64, error)
	mark      func(path, address string) error // as a file from the internet
	marked    func(path string) error
	signature func(program *os.File, signer string) Signature
	shortcut  func(path, program string) error
}

// NewInstaller gives the one for this computer. root is the folder of the apps, startMenu the one of the
// entries of the person, and commonMenu the one of the entries for everybody.
func NewInstaller(root, stateFolder, startMenu, commonMenu, run string) Installer {
	return Installer{root: root, stateFolder: stateFolder, startMenu: startMenu, commonMenu: commonMenu, run: run,
		entries: maxEntries, bytes: maxUnpacked, system: thisSystem()}
}

// The names below the folder of the apps that no app has.
const (
	removedFolder = "Removed"
	workingPrefix = "." // folderName never gives one
)

func newWorkingName(what string) string { return workingPrefix + what + "-" + rand.Text()[:8] }

func isWorkingName(name string) bool {
	return strings.HasPrefix(name, workingPrefix) && filepath.Base(name) == name && name != "." && name != ".."
}

// working is the folder of an installation until it is complete.
func (i Installation) working() string { return filepath.Join(filepath.Dir(i.Place), i.Working) }

// written is a file that this command has just written.
type written struct {
	File
	id Identity
}

// isIn reports that an open file is this one, with the content that it got.
func (w written) isIn(file *os.File) bool {
	id, _, err := safepath.Identity(file)
	if err != nil || identity(id) != w.id {
		return false
	}
	sum := sha256.New()
	size, err := io.Copy(sum, io.NewSectionReader(file, 0, w.Size+1))
	return err == nil && size == w.Size && hex.EncodeToString(sum.Sum(nil)) == w.SHA256
}

// Install unpacks the downloaded file of an app into its place, and gives a text with what it did. The
// checksum of the file was compared. After an error nothing of the app is at its place, and what has to stay
// elsewhere is named.
func (n Installer) Install(app manifest.App, file *os.File) (string, error) {
	record, err := ReadRecord(n.root, n.stateFolder)
	if err != nil {
		return "", err
	}
	name, d := cmp.Or(app.DisplayName, app.ID), *app.Download
	i := Installation{Run: n.run, Step: StepFilling, ID: app.ID, Name: app.DisplayName, Page: app.Page(), Download: d,
		Place: Place(n.root, name, d.SHA256), Working: newWorkingName("new"), Entry: Entry{State: EntryNone}}
	if i.Number, err = nextNumber(record, i); err != nil {
		return "", err
	}
	// A removal moves the folder with everything in it, and the person has to be able to open it there too.
	content, err := readArchive(file, d.Program, max(length(i.Place), length(i.working()), length(i.away())), n.entries)
	if err != nil {
		return "", err
	}
	if content.size > n.bytes { // the files are counted again while they are written
		return "", refused("its files have more than %d GiB together", n.bytes>>30)
	}
	if err := os.MkdirAll(n.root, 0o755); err != nil {
		return "", failure(ReasonFailed, "The folder of the apps from links cannot be made: %v.", err)
	}
	if err := n.room(content.size); err != nil {
		return "", err
	}

	folder, err := newFolder(i.working())
	if err != nil {
		return "", failure(ReasonFailed, "A new folder for the app cannot be made: %v.", err)
	}
	defer folder.Close()
	checkpoint.Reached("link folder made", i.working())
	id, _, err := safepath.Identity(folder)
	if err == nil {
		i.Folder = identity(id)
		record.Installations = append(record.Installations, i)
		err = record.write(n.stateFolder)
	}
	if err != nil { // the folder is empty, or it has something of somebody else
		if deleteHeld(folder) != nil {
			err = fmt.Errorf("%w. This folder stays: %s", err, Shown(i.working()))
		}
		return "", err
	}
	checkpoint.Reached("link filling", i.working())

	now := &record.Installations[len(record.Installations)-1]
	done, signature, err := n.fill(now, content)
	if err == nil {
		now.Step, now.Files = StepReady, filesOf(done)
		err = record.write(n.stateFolder)
	}
	if err == nil {
		checkpoint.Reached("link ready", i.working())
		if n.Announce != nil {
			if err = n.Announce(); err != nil {
				err = failure(ReasonFailed, "Nothing of the app was installed, because Endstate cannot write it into its history: %v.", err)
			}
		}
	}
	if err == nil {
		if err = moveNew(folder, i.Place); errors.Is(err, fs.ErrExist) {
			err = failure(ReasonFolderExists, "Another folder is now at the place for this app, and it stays as it is: %s.", Shown(i.Place))
		}
	}
	if err != nil {
		return "", n.takeBack(record, now, folder, content, done, err)
	}
	folder.Close()
	checkpoint.Reached("link placed", i.Place)

	if err := n.complete(*now); err != nil {
		text, awayErr := n.takeAway(record, now, i.Place)
		return "", failure(ReasonFailed, "The files of the app changed while Endstate installed it: %v. %s", err, cmp.Or(text, fmt.Sprint(awayErr)))
	}
	entry, err := n.finish(record, now)
	if err != nil {
		return "", failure(ReasonFailed, "The app is at %s, but %v. %s", Shown(i.Place), err, finishesLater)
	}
	return fmt.Sprintf("Its folder is %s. %s %s %s", Shown(i.Place), signature, entry, now.answer()), nil
}

func length(path string) int { return len(utf16.Encode([]rune(path))) }

// nextNumber gives a number that no installation had, also when the record is a new one and Removed has
// folders of an older one.
func nextNumber(record *Record, next Installation) (int, error) {
	next.Number = 1
	for _, i := range record.Installations {
		next.Number = max(next.Number, i.Number+1)
	}
	for ; ; next.Number++ {
		if _, err := os.Lstat(next.away()); errors.Is(err, fs.ErrNotExist) {
			return next.Number, nil
		} else if err != nil {
			return 0, failure(ReasonFailed, "The folder of the removed apps cannot be read: %v.", err)
		}
	}
}

// newFolder makes an empty folder and holds it.
func newFolder(path string) (*os.File, error) {
	if err := os.Mkdir(path, 0o755); err != nil {
		return nil, err
	}
	folder, err := holdFolder(path)
	if err != nil {
		return nil, err
	}
	// Another program can have put a folder of its own at the path since then.
	if names, err := folder.Readdirnames(1); len(names) != 0 || err != io.EOF {
		folder.Close()
		return nil, fmt.Errorf("%s is not empty", Shown(path))
	}
	return folder, nil
}

// holdNew opens a new file with holdFile or holdToRead. A virus scanner can hold it for a moment.
func holdNew(hold func(path string) (*os.File, error), path string) (file *os.File, err error) {
	err = safepath.Insist(func() error {
		file, err = hold(path)
		return err
	})
	return file, err
}

// moveNew is moveHeld for a new folder or file, with the same patience.
func moveNew(held *os.File, to string) error {
	var taken error
	err := safepath.Insist(func() error {
		err := moveHeld(held, to)
		if errors.Is(err, fs.ErrExist) {
			taken = err
			return nil
		}
		return err
	})
	return cmp.Or(taken, err)
}

func (n Installer) room(rest uint64) error { return room(n.free, n.root, rest, "for the app") }

func filesOf(done []written) []File {
	files := make([]File, len(done))
	for i, w := range done {
		files[i] = w.File
	}
	return files
}

// fill unpacks the archive into the folder with the working name and looks at the program. It gives each
// file that it made, also after an error, and a sentence about the signature.
func (n Installer) fill(i *Installation, content *archive) (done []written, signature string, err error) {
	for _, name := range content.folders {
		if err := os.Mkdir(filepath.Join(i.working(), filepath.FromSlash(name)), 0o755); err != nil {
			return nil, "", failure(ReasonFailed, "A folder of the app cannot be made: %v.", err)
		}
	}
	left, looked := n.bytes, uint64(0)
	for at, entry := range content.files {
		path := filepath.Join(i.working(), filepath.FromSlash(content.names[at]))
		w, err := n.unpack(path, content.names[at], i.Download.URL, entry, &left, &looked)
		if w.Path != "" {
			done = append(done, w)
		}
		if err != nil {
			return done, "", err
		}
		checkpoint.Reached("link file", path)
	}
	program := done[slices.Index(content.names, i.Download.Program)]
	file, err := program.open(filepath.Join(i.working(), filepath.FromSlash(program.Path)))
	if err != nil {
		return done, "", err
	}
	defer file.Close()
	signature, err = n.signatureOf(file, i.Download.Signer).fits(program.Path, i.Download.Signer)
	return done, signature, err
}

// unpack writes one entry of an archive into a new file. What it gives has a path when there is a file, also
// after an error.
func (n Installer) unpack(path, name, address string, entry *zip.File, left, looked *uint64) (w written, err error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return w, failure(ReasonFailed, "A file of the app cannot be made: %v.", err)
	}
	w, err = n.writeFile(file, path, address, entry, left, looked)
	w.Path = name
	if err = cmp.Or(err, file.Close()); err == nil {
		return w, nil
	}
	var known *Failure
	switch {
	case errors.As(err, &known):
		return w, err
	case errors.Is(err, manifest.ErrBundleDamaged):
		return w, refused("%.200q is damaged, or the files have more than %d GiB together", w.Path, n.bytes>>30)
	}
	return w, failure(ReasonFailed, "A file of the app cannot be written: %v.", err)
}

// open opens a program that this command has just written, so that nobody changes it during the look at its
// signature. It refuses a file that is no program for Windows.
func (w written) open(path string) (*os.File, error) {
	file, err := holdNew(holdToRead, path)
	if err == nil && !w.isIn(file) {
		file.Close()
		err = errors.New("another program changed it")
	}
	if err != nil {
		return nil, failure(ReasonFailed, "The program %q cannot be checked: %v.", w.Path, err)
	}
	if ok, _ := windowsProgram(file); !ok {
		file.Close()
		return nil, refused("%.200q is no program for Windows", w.Path)
	}
	return file, nil
}

// writeFile gives a new file its mark first, so that no whole program is ever there without one. The file is
// flushed, because the record says next that it is complete.
func (n Installer) writeFile(file *os.File, path, address string, entry *zip.File, left, looked *uint64) (w written, err error) {
	out := &output{file: file, sum: sha256.New(), space: func(size int) error {
		if *looked += uint64(size); *looked < checkSpace {
			return nil
		}
		*looked = 0
		return n.room(0)
	}}
	id, _, err := safepath.Identity(file)
	if err == nil {
		w.id = identity(id)
		if err = n.mark(path, address); err != nil {
			err = failure(ReasonNoMark, "The drive cannot mark a file as one from the internet: %v.", err)
		}
	}
	if err == nil {
		err = manifest.CopyBundleEntry(out, entry, left)
	}
	if err == nil {
		err = checkpoint.Flush(file.Sync)
	}
	w.SHA256, w.Size = hex.EncodeToString(out.sum.Sum(nil)), out.size
	return w, err
}

// output counts what it writes, and looks at the free space on the way.
type output struct {
	file  *os.File
	sum   hash.Hash
	size  int64
	space func(size int) error
}

func (o *output) Write(data []byte) (int, error) {
	if err := o.space(len(data)); err != nil {
		return 0, err
	}
	written, err := o.file.Write(data)
	o.sum.Write(data[:written])
	o.size += int64(written)
	return written, err
}

// takeBack deletes what this command has just written after a refusal, and adds what has to stay to the
// error. This is the only place that deletes files of an app.
func (n Installer) takeBack(record *Record, i *Installation, folder *os.File, content *archive, done []written, cause error) error {
	held := slices.Clone(done)
	_ = safepath.Insist(func() error { // a virus scanner can hold one for a moment
		held = slices.DeleteFunc(held, func(w written) bool {
			return w.delete(filepath.Join(i.working(), filepath.FromSlash(w.Path)))
		})
		if len(held) > 0 {
			return errors.New("somebody holds a file")
		}
		return nil
	})
	err := safepath.Insist(func() error {
		for _, name := range slices.Backward(content.folders) {
			_ = deleteEmpty(filepath.Join(i.working(), filepath.FromSlash(name)))
		}
		return deleteHeld(folder)
	})
	folder.Close()
	if err == nil {
		i.Step, i.Files = StepNotFinished, nil
		_ = record.write(n.stateFolder) // the next command finds no folder, and writes the same
		return cause
	}
	// The step stays, so the next command that changes these apps takes the folder away.
	failed := AsFailure(ReasonFailed, cause)
	return failure(failed.Reason, "%s. This could not be taken away and stays: %s.", failed, whatIsIn(i.working()))
}

// delete deletes the file at path when it is still this one. It reports false while somebody else holds it.
func (w written) delete(path string) bool {
	file, err := holdFile(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	defer file.Close()
	return !w.isIn(file) || deleteHeld(file) == nil
}

// whatIsIn names some of the files in a folder, or the folder when it has none.
func whatIsIn(folder string) string {
	const most = 5
	names := []string{}
	_ = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, Shown(path))
		}
		if len(names) > most {
			return fs.SkipAll
		}
		return nil
	})
	switch {
	case len(names) == 0:
		return Shown(folder)
	case len(names) > most:
		return strings.Join(names[:most], ", ") + " and more in " + Shown(folder)
	}
	return strings.Join(names, ", ")
}

// complete is the full check of a new installation: hasOnlyItsFiles, the program is one of them, and each
// file has its mark.
func (n Installer) complete(i Installation) error {
	if !slices.ContainsFunc(i.Files, func(file File) bool { return file.Path == i.Download.Program }) {
		return fmt.Errorf("the program %s is none of its files", Shown(i.Download.Program))
	}
	return i.hasOnlyItsFiles(func(path string) error {
		if err := n.marked(path); err != nil {
			return fmt.Errorf("%s has no mark of a file from the internet: %w", Shown(filepath.Base(path)), err)
		}
		return nil
	})
}

// hasOnlyItsFiles reports that the folder at the place is the recorded one, and that it has exactly the files
// of the archive, each as it was. more looks at each file too.
func (i Installation) hasOnlyItsFiles(more func(path string) error) error {
	if !i.Folder.isAt(i.Place) {
		return errors.New("another folder is there")
	}
	missing := make(map[string]File, len(i.Files))
	for _, file := range i.Files {
		missing[file.Path] = file
	}
	err := filepath.WalkDir(i.Place, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type() == fs.ModeDir {
			return err
		}
		below, err := filepath.Rel(i.Place, path)
		if err != nil {
			return err
		}
		file, ok := missing[filepath.ToSlash(below)]
		switch {
		case !ok:
			return fmt.Errorf("%s is not of the archive", Shown(below))
		case !file.isAt(path):
			return fmt.Errorf("%s is another one now", Shown(below))
		}
		delete(missing, file.Path)
		return more(path)
	})
	for path := range missing {
		if err == nil {
			err = fmt.Errorf("%s is not there", Shown(filepath.FromSlash(path)))
		}
	}
	return err
}

// finish notes an app whose full check passed as installed, and makes its entry in the start menu.
func (n Installer) finish(record *Record, i *Installation) (string, error) {
	i.Step, i.Entry = StepInstalled, Entry{State: EntryPending}
	if err := record.write(n.stateFolder); err != nil {
		return "", err
	}
	checkpoint.Reached("link installed", i.Place)
	return n.makeEntry(record, i)
}

// makeEntry makes the one entry in the start menu, and says what came of it. The file is made below the
// folder of the apps, and its identity is written before it gets its name in the start menu. So a later
// command knows it, and an entry of the person with the same content is never taken for it.
func (n Installer) makeEntry(record *Record, i *Installation) (string, error) {
	path := filepath.Join(n.startMenu, folderName(cmp.Or(i.Name, i.ID))+".lnk")
	cause := n.noEntryAt(path)
	if cause == "" {
		if err := n.putEntry(record, i, path); errors.Is(err, fs.ErrExist) {
			cause = entryIsTaken(path)
		} else if err != nil {
			cause = say("It cannot be made: %v.", err)
		} else {
			checkpoint.Reached("link entry placed", path)
		}
	}
	text := "It has an entry in the start menu."
	i.Entry.State = EntryMade
	if cause != "" {
		text = "It has no entry in the start menu. " + cause
		i.Entry = Entry{State: EntryNone}
	}
	if err := record.write(n.stateFolder); err != nil {
		return "", err
	}
	checkpoint.Reached("link entry noted", i.Place)
	return text, nil
}

func entryIsTaken(path string) string {
	return fmt.Sprintf("Another one has the name, and it stays as it is: %s.", Shown(path))
}

// noEntryAt says why no entry can come to path, or nothing.
func (n Installer) noEntryAt(path string) string {
	if n.startMenu == "" {
		return "Windows does not name its folder."
	}
	menu, err := safepath.IdentityOf(n.startMenu)
	if err != nil {
		return say("Its folder cannot be read: %v.", err)
	}
	if apps, err := safepath.IdentityOf(n.root); err != nil || apps.Volume != menu.Volume {
		return "The start menu is on another drive than the app."
	}
	// The start menu shows the names of both folders, and the ones of their folders, in one list.
	taken := ""
	for _, menu := range []string{n.startMenu, n.commonMenu} {
		if menu == "" {
			continue
		}
		// With the separator, a start menu that is a link is the folder that it leads to.
		_ = filepath.WalkDir(menu+string(filepath.Separator), func(other string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.EqualFold(entry.Name(), filepath.Base(path)) {
				taken = entryIsTaken(other)
				return fs.SkipAll
			}
			return nil // a folder that cannot be read hides nothing from the rest
		})
		if taken != "" {
			break
		}
	}
	return taken
}

func (n Installer) putEntry(record *Record, i *Installation, path string) error {
	made := filepath.Join(n.root, newWorkingName("entry")+".lnk")
	if err := n.shortcut(made, filepath.Join(i.Place, filepath.FromSlash(i.Download.Program))); err != nil {
		return err
	}
	checkpoint.Reached("link entry made", made)
	file, err := holdNew(holdFile, made)
	if err != nil {
		return err
	}
	defer file.Close()
	id, _, err := safepath.Identity(file)
	if err != nil {
		return err
	}
	i.Entry = Entry{Path: path, Identity: identity(id), State: EntryPending}
	if err := record.write(n.stateFolder); err != nil {
		return err
	}
	checkpoint.Reached("link entry recorded", made)
	return moveNew(file, path)
}
