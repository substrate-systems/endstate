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

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Recover ends what a stop left of the installations, and says what it did with each one. An installation
// is finished only when its full check passes. Otherwise its folder is moved aside as it is, with
// everything that the person put into it. A removal is finished when its folder was moved.
func (n Installer) Recover() ([]string, error) {
	record, err := ReadRecord(n.root, n.stateFolder)
	if err != nil {
		return nil, err
	}
	var said []string
	for at := range record.Installations {
		i := &record.Installations[at]
		what, text := "installation", ""
		var err error
		switch {
		case i.misplaced:
			continue
		case i.Step == StepFilling || i.Step == StepReady:
			text, err = n.settle(record, i)
		case i.Step == StepInstalled && i.Entry.State == EntryPending:
			text, err = n.settleEntry(record, i)
		case i.Step == StepRemoving:
			what = "removal"
			text, err = n.settleRemoval(record, i)
		case i.Step == StepRemoved && i.Entry.Identity != (Identity{}):
			what = "removal"
			text, err = n.takeEntry(record, i)
		default:
			continue
		}
		if err != nil {
			text = say("It is still unfinished: %v.", err)
		}
		said = append(said, fmt.Sprintf("The %s of %q was stopped before its end. %s", what, cmp.Or(i.Name, i.ID), text))
	}
	return said, nil
}

// settle ends an installation without the step installed.
func (n Installer) settle(record *Record, i *Installation) (string, error) {
	from := i.working()
	if i.Step == StepReady && i.Folder.isAt(i.Place) {
		from = i.Place
		if n.complete(*i) == nil {
			text, err := n.finish(record, i)
			return "It is finished now. Its folder is " + Shown(i.Place) + ". " + text, err
		}
	}
	return n.takeAway(record, i, from)
}

// settleEntry ends an installation whose entry in the start menu is not noted. The recorded identity finds
// an entry that is there already.
func (n Installer) settleEntry(record *Record, i *Installation) (string, error) {
	if i.Entry.Identity != (Identity{}) && i.Entry.Identity.isAt(i.Entry.Path) {
		i.Entry.State = EntryMade
		return "It is finished now. It has an entry in the start menu.", record.write(n.stateFolder)
	}
	if err := n.complete(*i); err != nil {
		i.Entry = Entry{State: EntryNone}
		return say("It gets no entry in the start menu, because its files changed since: %v. Its folder is %s.", err, Shown(i.Place)), record.write(n.stateFolder)
	}
	text, err := n.makeEntry(record, i)
	return "It is finished now. " + text, err
}

// moveAway moves the folder of an installation to the removed ones. It moves only the folder with the
// recorded identity, through the handle that showed the identity. Without that folder nothing moves.
func (n Installer) moveAway(i Installation, from string) error {
	folder, err := holdFolder(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var id safepath.FileID
	if err == nil {
		defer folder.Close()
		id, _, err = safepath.Identity(folder)
	}
	if err == nil && identity(id) != i.Folder {
		return nil
	}
	removed := filepath.Dir(i.away())
	_, before := os.Lstat(removed)
	if err == nil {
		err = os.MkdirAll(removed, 0o755)
	}
	if err == nil {
		err = moveNew(folder, i.away())
	}
	if err != nil {
		if errors.Is(before, fs.ErrNotExist) {
			_ = deleteEmpty(removed) // this move made it for nothing
		}
		return fmt.Errorf("its folder %s cannot be moved: %w", Shown(from), err)
	}
	checkpoint.Reached("link taken away", i.away())
	return nil
}

// takeAway ends an installation that is not finished, and moves its folder to the removed ones.
func (n Installer) takeAway(record *Record, i *Installation, from string) (string, error) {
	if err := n.moveAway(*i, from); err != nil {
		return "", err
	}
	text := "Its folder is no longer where Endstate made it, so nothing was moved."
	if i.Folder.isAt(i.away()) { // now, or before a stop
		text = "Its folder is now " + Shown(i.away()) + ". It can hold files of yours too."
	}
	i.Step, i.Files, i.Entry = StepNotFinished, nil, Entry{State: EntryNone}
	return text, record.write(n.stateFolder)
}

// Unfinished says of each installation or removal that a stop left what it is. It changes nothing.
func (c Computer) Unfinished() []string {
	if c.record == nil {
		return nil
	}
	var said []string
	for _, i := range c.record.Installations {
		if text := i.unfinished(); text != "" {
			said = append(said, text)
		}
	}
	return said
}

// Strays says of each folder with a working name that no unfinished installation has. A stop leaves one
// before its identity is in the record, so nobody can prove whose it is.
func (c Computer) Strays() []string {
	list, _ := os.ReadDir(c.root) // without the folder there is no stray one
	var said []string
	for _, one := range list {
		if !one.IsDir() || !isWorkingName(one.Name()) || c.record != nil && slices.ContainsFunc(c.record.Installations, func(i Installation) bool {
			return (i.Step == StepFilling || i.Step == StepReady) && i.Working == one.Name()
		}) {
			continue
		}
		said = append(said, "The folder "+Shown(filepath.Join(c.root, one.Name()))+" belongs to no app that Endstate knows. An installation that was stopped can have left it, or one makes it now. Endstate leaves it there.")
	}
	return said
}

func (i Installation) unfinished() string {
	name, place, folder := cmp.Or(i.Name, i.ID), Shown(i.Place), i.Place
	switch {
	case i.misplaced: // only forget ends it
		return ""
	case i.Step == StepFilling, i.Step == StepReady:
		if !i.Folder.isAt(folder) {
			folder = i.working()
		}
		return fmt.Sprintf("The installation of %q was stopped before its end. Its folder is %s. The next installation or removal of an app from a link finishes it or moves the folder aside.", name, Shown(folder))
	case i.Step == StepInstalled && i.Entry.State == EntryPending:
		return fmt.Sprintf("%q is installed at %s, and a stop came before its entry in the start menu was noted. %s", name, place, finishesLater)
	case i.Step == StepRemoving:
		at, _ := i.where()
		if at == "" {
			return fmt.Sprintf("The removal of %q was stopped before its end, and its folder is no longer at %s. %s", name, place, finishesLater)
		}
		return fmt.Sprintf("The removal of %q was stopped before its end. Its folder is %s. %s", name, Shown(at), finishesLater)
	case i.Step == StepRemoved && i.Entry.Identity != (Identity{}):
		return fmt.Sprintf("%q was removed, and its entry in the start menu was not moved yet. %s", name, finishesLater)
	}
	return ""
}
