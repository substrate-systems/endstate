// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The reasons of an app that stays.
const (
	ReasonNoSuchNumber = "link_not_found"
	ReasonNotInstalled = "link_not_installed"
	ReasonFolderGone   = "link_folder_gone"
	ReasonUnfinished   = "link_unfinished"
	ReasonFilesChanged = "link_files_changed"
	ReasonNotMoved     = "link_not_moved"
	ReasonRecord       = "link_record_unusable"
	ReasonRuns         = "app_running"
	ReasonCannotTell   = "process_observation_failed" // whether it runs
)

// What became of an app that a run installed and rollback looked at, besides StepRemoved.
const (
	Planned = "planned" // a preview: it would go
	Kept    = "kept"    // it stays, and that is final for the run
	Failed  = "failed"  // it stays, and the run can be taken back again
	Absent  = "absent"  // there is nothing to take away
)

// App is an installation in an answer of Endstate.
type App struct {
	Number  int    `json:"number,omitempty"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
	Folder  string `json:"folder,omitempty"`  // where its files are now
	Size    int64  `json:"size,omitempty"`    // of its files together
	Started string `json:"started,omitempty"` // the answer of the person to "Did it start?"

	// Program is the whole path of the program, and only of one that is as Endstate installed it.
	Program string  `json:"program,omitempty"`
	URL     string  `json:"url,omitempty"`
	Page    string  `json:"page,omitempty"`
	Version string  `json:"version,omitempty"`
	Signer  *string `json:"signer,omitempty"` // empty means not signed
}

const finishesLater = "The next installation or removal of an app from a link finishes this."

// away is the folder of the installation among the removed ones.
func (i Installation) away() string {
	return filepath.Join(filepath.Dir(i.Place), removedFolder, fmt.Sprintf("%s-%d", folderName(cmp.Or(i.Name, i.ID)), i.Number))
}

// where gives the place at which its folder is now, or nothing. After an error nobody knows it.
func (i Installation) where() (string, error) {
	if i.misplaced {
		return "", nil
	}
	var unread error
	for _, place := range []string{i.Place, i.away(), i.working()} {
		id, err := safepath.IdentityOf(place)
		if err == nil && identity(id) == i.Folder {
			return place, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unread = fmt.Errorf("a folder cannot be read: %w", err)
		}
	}
	return "", unread
}

// now says of an active installation whether it is there as Endstate made it, in a word and in a sentence.
func (i Installation) now() (status, text string) {
	switch place := Shown(i.Place); {
	case i.misplaced:
		return "changed", fmt.Sprintf("The record of Endstate names the folder %s for this app, and that is no place for it. So Endstate leaves the folder as it is. To install the app again, let Endstate forget this one first. That deletes and moves nothing: endstate links forget %d", place, i.Number)
	case i.Step != StepInstalled:
		return "unfinished", i.unfinished()
	case !i.Folder.isAt(i.Place):
		return "changed", fmt.Sprintf("Endstate installed this app at %s, and that folder is gone or is another one now. To install the app again, let Endstate forget this one first. That deletes and moves nothing: endstate links forget %d", place, i.Number)
	case !i.Unchanged():
		return "changed", fmt.Sprintf("Endstate installed this app, and its program files are no longer the same or are gone. Its folder is %s. To take it away with all that is in it: endstate links remove %d", place, i.Number)
	default:
		return StepInstalled, "Installed at " + place + "."
	}
}

func (i Installation) app() App {
	a := App{Number: i.Number, ID: i.ID, Name: i.Name, Status: i.Step,
		URL: i.Download.URL, Page: i.Page, Version: i.Download.Version, Signer: &i.Download.Signer}
	a.Folder, _ = i.where()
	switch i.Step {
	case StepNotFinished:
		a.Message = "Its installation was not finished."
	case StepRemoved:
		a.Message = cmp.Or(i.unfinished(), "It was removed before.")
		if i.misplaced {
			a.Message += " Endstate moved its folder to " + Shown(i.away()) + ". The record names a place that is not the one of this app, so Endstate did not look whether the folder is still there."
			if i.Entry.Identity != (Identity{}) && i.Entry.Identity.isAt(i.Entry.Path) {
				a.Message += " Its entry in the start menu is still there: " + Shown(i.Entry.Path) + ". Endstate does not move it, so you can delete it yourself."
			}
		}
	case StepGone:
		a.Message = "Its folder was gone when Endstate wanted to remove it."
	case StepForgotten:
		a.Message = "Endstate was told to forget it."
	default:
		a.Started = i.Started
		if a.Status, a.Message = i.now(); a.Status == StepInstalled {
			a.Message += " " + i.answer()
			a.Program = filepath.Join(i.Place, filepath.FromSlash(i.Download.Program))
		}
		return a
	}
	if a.Folder != "" {
		a.Message += " Its folder is " + Shown(a.Folder) + "."
	}
	return a
}

// answer says what the next save has of an installed app, and why.
func (i Installation) answer() string {
	switch i.Started {
	case StartedYes:
		return "You said that it started, so the next save has its link."
	case StartedNo:
		return "You said that it did not start, so the next save has only its page."
	}
	return fmt.Sprintf("Without an answer whether it started, the next save has only its page. Start it once and then answer with yes or with no: endstate links answer %d yes", i.Number)
}

// Answer writes down whether the program started. It decides only what the next save has of the app.
func (n Installer) Answer(number int, started bool) (App, error) {
	record, i, err := n.installation(number)
	if err != nil {
		return App{}, err
	}
	if i.Step != StepInstalled || i.misplaced {
		return App{}, &Failure{Reason: ReasonNotInstalled, Message: i.app().Message}
	}
	if i.Started = StartedNo; started {
		i.Started = StartedYes
	}
	if err := record.write(n.stateFolder); err != nil {
		return App{}, failure(ReasonRecord, "Nothing was changed, because %v.", err)
	}
	return i.app(), nil
}

// Apps gives the apps from links that Endstate installed here, except the ones that it was told to forget.
func (c Computer) Apps() ([]App, error) {
	if c.err != nil {
		return nil, c.err
	}
	apps := []App{}
	for _, i := range c.record.Installations {
		if i.Step != StepForgotten {
			apps = append(apps, i.app())
		}
	}
	return apps, nil
}

// Programs tells which programs run, and gives the file of one, or nothing when the system does not say it.
type Programs struct {
	List func() ([]proclist.Process, error)
	File func(id int) string
}

// runsFrom gives a program that runs from the folder, which has files with these names. An error means that
// nobody can tell.
func (p Programs) runsFrom(folder Identity, names map[string]bool) (string, error) {
	list, err := p.List()
	if err != nil {
		//lint:ignore ST1005 the sentence begins with a name
		return "", errors.New("Windows does not list the programs that run")
	}
	for _, process := range list {
		file := p.File(process.ID)
		if file == "" {
			if names[strings.ToLower(process.Name)] {
				err = fmt.Errorf("a program %s runs, and Windows does not say from which folder", Shown(process.Name))
			}
			continue
		}
		if !names[strings.ToLower(filepath.Base(file))] {
			continue
		}
		for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
			if folder.isAt(dir) {
				return filepath.Base(file), nil
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return "", err
}

// contents gives the names of the files in a folder in small letters, and their size together. It leaves out
// what it cannot read.
func contents(folder string) (names map[string]bool, size int64) {
	names = map[string]bool{}
	_ = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		names[strings.ToLower(entry.Name())] = true
		if info, err := entry.Info(); err == nil {
			size += info.Size()
		}
		return nil
	})
	return names, size
}

// canGo says why the folder of an installed app cannot be moved now. A program can still start a moment
// later. Then it runs on without its files at the old place, and nothing is lost.
func (i Installation) canGo(programs Programs) error {
	if i.misplaced || !i.Folder.isAt(i.Place) {
		reason := ReasonFolderGone
		if i.misplaced {
			reason = ReasonRecord
		}
		_, text := i.now()
		return &Failure{Reason: reason, Message: text}
	}
	names, _ := contents(i.Place)
	switch name, err := programs.runsFrom(i.Folder, names); {
	case name != "":
		return failure(ReasonRuns, "The program %s of this app runs. Close the app and try again. Nothing of it was changed.", Shown(name))
	case err != nil:
		return failure(ReasonCannotTell, "Endstate cannot tell whether this app runs: %v. Nothing of it was changed. Close the app, and then remove it with: endstate links remove %d --confirm", err, i.Number)
	}
	return nil
}

// installation reads the record and finds the installation with a number.
func (n Installer) installation(number int) (*Record, *Installation, error) {
	record, err := ReadRecord(n.root, n.stateFolder)
	if err != nil {
		return nil, nil, failure(ReasonRecord, "Nothing was changed, because %v.", err)
	}
	at := slices.IndexFunc(record.Installations, func(i Installation) bool { return i.Number == number })
	if at < 0 {
		return nil, nil, failure(ReasonNoSuchNumber, "Endstate installed no app from a link with the number %d. This lists them: endstate links", number)
	}
	return record, &record.Installations[at], nil
}

// Remove takes an app away: its folder goes to the removed ones as it is, and the entry in the start menu
// after it. Nothing is deleted. sure is the word of a person that the app does not run, for a computer that
// does not say it.
func (n Installer) Remove(number int, programs Programs, sure bool) (App, error) {
	record, i, err := n.installation(number)
	if err != nil {
		return App{}, err
	}
	if i.Step != StepInstalled {
		return App{}, &Failure{Reason: ReasonNotInstalled, Message: i.app().Message}
	}
	var known *Failure
	if err := i.canGo(programs); errors.As(err, &known) && !(sure && known.Reason == ReasonCannotTell) {
		return App{}, err
	}
	return n.remove(record, i)
}

func (n Installer) remove(record *Record, i *Installation) (App, error) {
	i.Step = StepRemoving
	if err := record.write(n.stateFolder); err != nil {
		return App{}, failure(ReasonRecord, "Nothing was changed, because %v.", err)
	}
	checkpoint.Reached("link removing", i.Place)
	if err := n.moveAway(*i, i.Place); err != nil {
		i.Step = StepInstalled
		_ = record.write(n.stateFolder) // else the next command finds the folder at its place, and writes the same
		return App{}, failure(ReasonNotMoved, "The app stays as it was, because %v. Close the programs that use this folder, and try again.", err)
	}
	text, err := n.settleRemoval(record, i)
	if err != nil {
		return App{}, err
	}
	app := i.app()
	if app.Message = text; app.Folder != "" {
		_, app.Size = contents(app.Folder)
		app.Message += fmt.Sprintf(" Its files have %.1f MB together.", float64(app.Size)/(1<<20))
	}
	return app, nil
}

// settleRemoval ends a removal that began. The identity of the folder tells whether it was moved.
func (n Installer) settleRemoval(record *Record, i *Installation) (string, error) {
	at, err := i.where()
	if err != nil {
		return "", err
	}
	switch at {
	case i.Place:
		i.Step = StepInstalled
		return "The app is installed as before. Its folder is " + Shown(i.Place) + ".", record.write(n.stateFolder)
	case i.away():
		i.Step, i.Files = StepRemoved, nil
	default:
		i.Step, i.Files, i.Entry = StepGone, nil, Entry{State: EntryNone}
		return "Its folder is neither at its place nor among the removed ones, so somebody else moved or deleted it.", record.write(n.stateFolder)
	}
	text := "Its folder is now " + Shown(i.away()) + ", with all that was in it. It can hold files of yours too, and Endstate never deletes it."
	if err := record.write(n.stateFolder); err != nil {
		return "", failure(ReasonRecord, "%s But %v. %s", text, err, finishesLater)
	}
	checkpoint.Reached("link removed", i.away())
	entry, err := n.takeEntry(record, i)
	return strings.TrimSpace(text + " " + entry), err
}

// takeEntry moves the entry in the start menu to the folder of a removed app, when it is still the one that
// Endstate made. Until it is done, the record keeps the identity of the entry.
func (n Installer) takeEntry(record *Record, i *Installation) (string, error) {
	if i.Entry.Identity == (Identity{}) {
		return "", nil
	}
	text, err := n.moveEntry(*i)
	if err != nil {
		return say("Its entry in the start menu could not be moved: %v. %s", err, finishesLater), nil
	}
	checkpoint.Reached("link entry removed", i.away())
	i.Entry = Entry{State: EntryNone}
	if err := record.write(n.stateFolder); err != nil {
		return say("%s But %v. %s", text, err, finishesLater), nil
	}
	return text, nil
}

func (n Installer) moveEntry(i Installation) (string, error) {
	if n.startMenu == "" {
		//lint:ignore ST1005 the sentence begins with a name
		return "", errors.New("Windows does not name the folder of the start menu")
	}
	name := filepath.Base(i.Entry.Path)
	from, to := filepath.Join(n.startMenu, name), filepath.Join(i.away(), name)
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return "Its entry is no longer in the start menu.", nil
	}
	file, err := holdNew(holdFile, from)
	if err != nil {
		return "", err
	}
	defer file.Close()
	id, _, err := safepath.Identity(file)
	if err != nil {
		return "", err
	}
	if identity(id) != i.Entry.Identity {
		return "The entry " + Shown(from) + " is not the one that Endstate made, so it stays.", nil
	}
	if err = os.MkdirAll(i.away(), 0o755); err == nil {
		err = moveNew(file, to)
	}
	if errors.Is(err, fs.ErrExist) { // the person can have a copy of it in the folder
		err = moveNew(file, filepath.Join(i.away(), newWorkingName("entry")+".lnk"))
	}
	if err != nil {
		return "", err
	}
	return "Its entry in the start menu is there too.", nil
}

// Forget ends an installation in the record alone. No file is deleted or moved.
func (n Installer) Forget(number int) (App, error) {
	record, i, err := n.installation(number)
	if err != nil {
		return App{}, err
	}
	if !i.Active() && i.Step != StepGone {
		return App{}, &Failure{Reason: ReasonNotInstalled, Message: i.app().Message}
	}
	text := "Endstate no longer knows this app, and no file was deleted or moved."
	if folder, _ := i.where(); folder != "" {
		text += " Its folder is still there: " + Shown(folder) + "."
	} else if i.misplaced {
		text += " The record named this folder for it: " + Shown(i.Place) + "."
	}
	if i.Entry.Identity != (Identity{}) && i.Entry.Identity.isAt(i.Entry.Path) {
		text += " Its entry in the start menu is still there too: " + Shown(i.Entry.Path) + "."
	}
	i.Step, i.Files, i.Entry = StepForgotten, nil, Entry{State: EntryNone}
	if err := record.write(n.stateFolder); err != nil {
		return App{}, failure(ReasonRecord, "Nothing was changed, because %v.", err)
	}
	app := i.app()
	app.Message = text
	return app, nil
}

// TakeBack takes away the app that a run installed, and only while it is as the run left it: every file is
// the one of the archive, and no other one is there. A preview says what it would do.
func (n Installer) TakeBack(run, id string, programs Programs, preview bool) App {
	record, err := ReadRecord(n.root, n.stateFolder)
	if err != nil {
		return App{ID: id, Status: Failed, Reason: ReasonRecord, Message: say("The app stays, because %v.", err)}
	}
	at := slices.IndexFunc(record.Installations, func(i Installation) bool { return i.Run == run && i.ID == id })
	if at < 0 {
		return App{ID: id, Status: Absent, Reason: ReasonNotInstalled, Message: "The run did not install it in the end."}
	}
	i := &record.Installations[at]
	app := i.app()
	app.Program = "" // the undo is about to take it away
	is := func(status, reason, text string) App {
		app.Status, app.Reason, app.Message = status, reason, text
		return app
	}
	switch {
	case !i.Active():
		return is(Absent, "link_"+i.Step, app.Message)
	case i.misplaced:
		return is(Failed, ReasonRecord, app.Message)
	case i.Step != StepInstalled && preview: // the run itself ends that first
		return is(Planned, ReasonUnfinished, app.Message)
	case i.Step != StepInstalled:
		return is(Failed, ReasonUnfinished, app.Message)
	}
	if place, err := i.where(); err != nil {
		return is(Failed, ReasonNotMoved, say("The app stays, because %v.", err))
	} else if place != i.Place {
		return is(Absent, ReasonFolderGone, app.Message)
	}
	if err := i.hasOnlyItsFiles(func(string) error { return nil }); err != nil {
		return is(Kept, ReasonFilesChanged, say("The app stays, because %v. Its folder is %s. To take it away with all that is in it: endstate links remove %d", err, Shown(i.Place), i.Number))
	}
	if err = i.canGo(programs); err == nil && preview {
		return is(Planned, "", "Its folder would go to "+Shown(i.away())+", and nothing in it would be deleted.")
	}
	if err == nil {
		var gone App
		if gone, err = n.remove(record, i); err == nil && gone.Status == StepRemoved {
			return gone
		} else if err == nil { // somebody else moved it in this moment
			return is(Absent, ReasonFolderGone, gone.Message)
		}
	}
	known := AsFailure(ReasonNotMoved, err)
	return is(Failed, known.Reason, known.Message)
}
