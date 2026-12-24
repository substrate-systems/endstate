// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package saves keeps the last saves of one computer in one folder: a list and
// the files that it names. A stop at any moment leaves the old or the new list.
package saves

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/keep"
)

type Kind string

const (
	ByHand    Kind = "by_hand"
	Update    Kind = "update"
	Answer    Kind = "answer"
	Automatic Kind = "automatic"
)

const (
	schemaVersion = 1
	maxSaves      = 50
	maxChosen     = 3
	maxOfKind     = 5
)

var (
	ErrDamaged   = errors.New("saves: the list or a kept file is damaged")
	ErrNewer     = errors.New("saves: the list was written by a newer version")
	ErrChanged   = errors.New("saves: the list was changed by another writer")
	ErrNotNewest = errors.New("saves: this save cannot be undone")
	ErrNotKept   = errors.New("saves: the list does not offer to go back to this save")
)

// Change is one difference that a save brought in.
type Change = keep.Change

// File is one kept file in the folder.
type File struct {
	Name   string `json:"name"`   // base name, never a path
	SHA256 string `json:"sha256"` // lowercase hex
}

type Save struct {
	ID         string          `json:"id"`
	Kind       Kind            `json:"kind"`
	MadeAt     time.Time       `json:"madeAt"` // UTC, whole seconds
	Apps       int             `json:"apps"`
	Changes    []Change        `json:"changes"`            // never null
	Unanswered []Change        `json:"unanswered"`         // never null; what File has beyond Answered
	Answers    []Change        `json:"answers,omitempty"`  // only for Answer: what the person accepted with it
	Before     string          `json:"before,omitempty"`   // ID of the save that this one was built on
	Keeps      []string        `json:"keeps,omitempty"`    // IDs of older saves with settings that this one lacks
	File       *File           `json:"file,omitempty"`     // absent when the file is no longer kept
	Answered   *File           `json:"answered,omitempty"` // the same rule
	AnsweredAt time.Time       `json:"answeredAt"`
	PersonFile string          `json:"personFile,omitempty"` // where the person saved it; never opened here
	PersonHash string          `json:"personHash,omitempty"` // SHA-256 of that file, which File can differ from
	UndoneAt   *time.Time      `json:"undoneAt,omitempty"`   // also when the person went back from it
	NotChecked json.RawMessage `json:"notChecked,omitempty"` // opaque here
}

// Block names an app whose change the person undid. No automatic save brings it back. Key,
// Publisher and Title are those of its entry in the uninstall list, and find it again when its source
// does not answer or a new installer gives it another key.
type Block struct {
	Source    string    `json:"source,omitempty"`
	Ref       string    `json:"ref,omitempty"`
	Key       string    `json:"key,omitempty"`
	Publisher string    `json:"publisher,omitempty"`
	Title     string    `json:"title,omitempty"` // the name without the version
	Since     time.Time `json:"since"`
}

// App gives the blocked app as the rules for a look take it.
func (b Block) App() keep.App {
	return keep.App{Source: b.Source, Ref: b.Ref, Key: b.Key, Publisher: b.Publisher, Title: b.Title}
}

// Entry is an entry of the uninstall list of Windows.
type Entry struct {
	Key       string `json:"key"`
	Publisher string `json:"publisher,omitempty"`
}

// Notes is what the program remembers between two looks. It is never part of a save.
type Notes struct {
	LastLook json.RawMessage `json:"lastLook,omitempty"` // opaque here
	Blocked  []Block         `json:"blocked,omitempty"`
	Seen     []Entry         `json:"seen,omitempty"` // what the last full look saw and did not save
}

type List struct {
	SchemaVersion int    `json:"schemaVersion"` // 1
	Revision      int64  `json:"revision"`      // goes up by one with each write
	Current       string `json:"current,omitempty"`
	Left          string `json:"left,omitempty"` // ID of the save that was current before the last GoBack
	Saves         []Save `json:"saves"`          // the newest first
	// Chosen has the IDs of the last three saves by hand, in the order in which the person made them or
	// went back to them, the last first. In that order it also has the last other save that they went
	// back to.
	Chosen []string     `json:"chosen,omitempty"`
	Last   keep.Content `json:"last"` // of the last save by hand
	Notes  Notes        `json:"notes"`
}

// NewSave is what a caller hands over. The files are finished and stay where they are: the store copies them.
type NewSave struct {
	Kind       Kind
	At         time.Time // for ByHand when the person's file was made, which can be long ago
	File       string    // path
	Answered   string    // path; only for Update; empty means the same as File
	Apps       int
	Changes    []Change
	Unanswered []Change // ignored for ByHand and Answer, where it is always empty
	Answers    []Change // only for Answer
	PersonFile string
	PersonHash string
	NotChecked json.RawMessage
	Keeps      []string     // only for ByHand; each later save takes them over
	Content    keep.Content // only for ByHand: what File says about apps
}

// Store is the folder. It holds no state of its own between two calls.
type Store struct {
	dir  string
	hook func(step string) // tests stop the program here
}

// writing lets one goroutine write at a time. Another process is found by the revision only.
var writing sync.Mutex

func New(dir string) *Store {
	// Clean also takes off a final slash, with which Lstat would follow a link.
	return &Store{dir: filepath.Clean(dir)}
}

// CurrentSave returns the save that counts now.
func (l List) CurrentSave() (Save, bool) { return l.find(l.Current) }

// ReadOnly reports whether a newer version wrote the list. This version shows what it knows of it and writes nothing.
func (l List) ReadOnly() bool { return l.SchemaVersion > schemaVersion }

// CanUndo reports whether Undo can take back the current save: it is none by hand, and the one
// that it was built on still has its files.
func (l List) CanUndo() bool {
	current, ok := l.CurrentSave()
	before, _ := l.find(current.Before)
	return ok && current.Kind != ByHand && before.hasFiles()
}

// CanGoBack reports whether GoBack takes this save, which still has its files: one by hand, one that
// the person went back to before, or the one that was current before the last GoBack.
func (l List) CanGoBack(id string) bool {
	save, ok := l.find(id)
	return ok && id != l.Current && save.hasFiles() && (save.Kind == ByHand || id == l.Left || slices.Contains(l.Chosen, id))
}

// ByChoice gives the saves in the order in which to look for settings: first the ones that the person
// chose last, then the others, the newest first.
func (l List) ByChoice() []Save {
	ordered := make([]Save, 0, len(l.Saves))
	for _, id := range l.Chosen {
		if save, ok := l.find(id); ok {
			ordered = append(ordered, save)
		}
	}
	for _, save := range l.Saves {
		if !slices.Contains(l.Chosen, save.ID) {
			ordered = append(ordered, save)
		}
	}
	return ordered
}

func (l List) byHand(id string) bool {
	save, _ := l.find(id)
	return save.Kind == ByHand
}

// choose puts id first in Chosen, or directly behind the last save by hand when it is an older one.
func (l *List) choose(id string, older bool) {
	rest := slices.DeleteFunc(slices.Clone(l.Chosen), func(other string) bool { return other == id })
	at := 0
	if older {
		at = slices.IndexFunc(rest, l.byHand) + 1
	}
	byHand, other := 0, 0
	l.Chosen = slices.DeleteFunc(slices.Insert(rest, at, id), func(id string) bool {
		if l.byHand(id) {
			byHand++
			return byHand > maxChosen
		}
		other++ // it never takes the place of a save by hand
		return other > 1
	})
}

// Older reports whether the person has a save by hand that is newer than at. A save by hand from at
// then goes into the history, and the current one stays.
func (l List) Older(at time.Time) bool {
	return slices.ContainsFunc(l.Saves, func(s Save) bool { return s.Kind == ByHand && s.MadeAt.After(wholeSeconds(at)) })
}

// CurrentAt gives the save that a file from at was made after: the current one, or the one that it
// goes back to over the saves since then.
func (l List) CurrentAt(at time.Time) (Save, bool) {
	id := l.Current
	for range l.Saves { // an edited list can name saves in a circle
		save, ok := l.find(id)
		if !ok {
			break
		}
		if save.File != nil && !save.MadeAt.After(wholeSeconds(at)) {
			return save, true
		}
		id = save.Before
	}
	return Save{}, false
}

// OfFile finds the save by hand that was made from the person's file with this hash.
func (l List) OfFile(hash string) (Save, bool) {
	i := slices.IndexFunc(l.Saves, func(s Save) bool { return hash != "" && s.PersonHash == hash })
	if i < 0 {
		return Save{}, false
	}
	return l.Saves[i], l.Saves[i].hasFiles()
}

func (s Save) hasFiles() bool { return s.File != nil && s.Answered != nil }

func (l List) find(id string) (Save, bool) {
	i := slices.IndexFunc(l.Saves, func(s Save) bool { return s.ID == id })
	if id == "" || i < 0 {
		return Save{}, false
	}
	return l.Saves[i], true
}

// Add copies the files of a new save into the folder and makes it the current one. A save by hand
// that is Older only goes into the history.
func (s *Store) Add(from List, save NewSave, notes Notes) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	if err := save.check(notes); err != nil {
		return List{}, err
	}
	list, err := s.same(from.Revision)
	if err != nil {
		return List{}, err
	}
	if save.Kind != ByHand {
		current, ok := list.CurrentSave()
		if !ok {
			return List{}, errors.New("saves: the first save must be one by hand")
		}
		if err := s.verify(current); err != nil {
			return List{}, err
		}
	}
	return s.add(list, save, notes, func() error {
		_, err := s.same(from.Revision)
		return err
	})
}

// Undo makes the save that the current one was built on current again, and blocks what the undone one
// brought in.
func (s *Store) Undo(from List, id string, at time.Time) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	list, err := s.same(from.Revision)
	if err != nil {
		return List{}, err
	}
	if id != list.Current || !list.CanUndo() {
		return List{}, ErrNotNewest
	}
	i := slices.IndexFunc(list.Saves, func(s Save) bool { return s.ID == id })
	undone := &list.Saves[i]
	before, _ := list.find(undone.Before)
	if err := s.verify(before); err != nil {
		return List{}, err
	}
	at = wholeSeconds(at)
	undone.UndoneAt = &at
	list.Current = before.ID
	for _, change := range undone.Changes {
		block := Block{
			Source: change.Source, Ref: change.Ref, Key: change.Key, Publisher: change.Publisher, Title: change.Title,
		}
		known := slices.ContainsFunc(list.Notes.Blocked, func(b Block) bool {
			b.Since = time.Time{}
			return b == block
		})
		if known || block == (Block{}) {
			continue
		}
		block.Since = at
		list.Notes.Blocked = append(list.Notes.Blocked, block)
	}
	// The files of the undone save go with the next Add, not here.
	return s.replace(list, from.Revision)
}

// GoBack makes another save current: one that CanGoBack offers. That counts like making it: the store
// keeps the last saves that the person made or went back to. It blocks nothing and lifts no block.
// The save that was current stays in reach until the next save by hand or the next GoBack.
func (s *Store) GoBack(from List, id, to string, at time.Time) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	list, err := s.same(from.Revision)
	if err != nil {
		return List{}, err
	}
	if id != list.Current {
		return List{}, ErrNotNewest
	}
	if !list.CanGoBack(to) {
		return List{}, ErrNotKept
	}
	target, _ := list.find(to)
	if err := s.verify(target); err != nil {
		return List{}, err
	}
	at = wholeSeconds(at)
	for i := range list.Saves {
		switch list.Saves[i].ID {
		case id:
			list.Saves[i].UndoneAt = &at
		case to:
			list.Saves[i].UndoneAt = nil
		}
	}
	list.Left, list.Current = id, to
	list.choose(to, false)
	return s.replace(list, from.Revision)
}

// Place notes that the person's file of a save is at path now.
func (s *Store) Place(from List, id, path string) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	list, err := s.same(from.Revision)
	if err != nil {
		return List{}, err
	}
	i := slices.IndexFunc(list.Saves, func(s Save) bool { return s.ID == id })
	if i < 0 {
		return List{}, ErrNotKept
	}
	list.Saves[i].PersonFile = path
	return s.replace(list, from.Revision)
}

// Note replaces the notes and nothing else.
func (s *Store) Note(from List, notes Notes) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	list, err := s.same(from.Revision)
	if err != nil {
		return List{}, err
	}
	list.Notes = notes
	return s.replace(list, from.Revision)
}

// StartOver puts a damaged list and its files aside and begins a new list with a save by hand.
func (s *Store) StartOver(save NewSave, notes Notes) (List, error) {
	writing.Lock()
	defer writing.Unlock()
	if save.Kind != ByHand {
		return List{}, errors.New("saves: only a save by hand can start over")
	}
	if err := save.check(notes); err != nil {
		return List{}, err
	}
	if err := s.stillDamaged(); err != nil {
		return List{}, err
	}
	// Nothing moves for a save that cannot be read.
	if _, err := hashFile(save.File); err != nil {
		return List{}, failed("read the new save", err)
	}
	if err := s.putAside(save.At); err != nil {
		return List{}, err
	}
	return s.add(emptyList(), save, notes, s.stillDamaged)
}

func (s *Store) stillDamaged() error {
	list, err := s.Read()
	if errors.Is(err, ErrDamaged) {
		return nil
	}
	if list.ReadOnly() {
		return ErrNewer
	}
	if err == nil {
		return errors.New("saves: the list is not damaged")
	}
	return err
}

func (n NewSave) check(notes Notes) error {
	switch n.Kind {
	case ByHand, Update, Answer, Automatic:
	default:
		return errors.New("saves: unknown kind of save")
	}
	if n.Answered != "" && n.Kind != Update {
		return fmt.Errorf("saves: a save of kind %s takes no answered file", n.Kind)
	}
	if len(n.Keeps) > 0 && n.Kind != ByHand {
		return fmt.Errorf("saves: a save of kind %s takes over what the save before keeps", n.Kind)
	}
	if len(n.Answers) > 0 && n.Kind != Answer {
		return fmt.Errorf("saves: a save of kind %s takes no answers", n.Kind)
	}
	if len(n.Content.Apps)+len(n.Content.LeftOut) > 0 && n.Kind != ByHand {
		return fmt.Errorf("saves: a save of kind %s decides nothing about apps", n.Kind)
	}
	if _, err := json.Marshal(n.NotChecked); err != nil {
		return errors.New("saves: what was not checked is not valid JSON")
	}
	if _, err := json.Marshal(notes); err != nil {
		return errors.New("saves: the notes are not valid JSON")
	}
	return nil
}

// add writes a save on top of list. unchanged says whether list still is what the folder holds.
func (s *Store) add(list List, n NewSave, notes Notes, unchanged func() error) (_ List, err error) {
	var copied []string
	defer func() {
		if err != nil {
			err = s.takeBack(copied, unchanged, err)
		}
	}()

	for _, id := range n.Keeps {
		if older, _ := list.find(id); older.File == nil {
			return List{}, errors.New("saves: a save to keep has no file")
		}
	}
	// The ID needs the hash before the copy has its name.
	sum, err := hashFile(n.File)
	if err != nil {
		return List{}, failed("read the new save", err)
	}
	if err := s.prepare(); err != nil {
		return List{}, err
	}
	at := wholeSeconds(n.At)
	if len(list.Saves) == 0 {
		// Files without a list would look like a damaged one after a stop.
		if err := s.firstList(emptyList(), unchanged); err != nil {
			return List{}, err
		}
	}
	// The list drops an earlier entry of the same file that has lost its files, and the new one takes its ID.
	id, older := "", n.Kind == ByHand && list.Older(at)
	before, _ := list.CurrentSave()
	if n.Kind == ByHand {
		before, _ = list.CurrentAt(at)
	}
	if again, kept := list.OfFile(n.PersonHash); again.ID != "" && !kept {
		list.Saves = slices.DeleteFunc(slices.Clone(list.Saves), func(s Save) bool { return s.ID == again.ID })
		if !list.uses(again.ID) {
			id = again.ID
		}
	}
	if id == "" {
		id = list.newID(n.Kind, at, sum)
	}
	save := Save{
		ID: id, Kind: n.Kind, MadeAt: at, Apps: n.Apps,
		Changes: n.Changes, Unanswered: n.Unanswered, Answers: n.Answers, Before: before.ID,
		AnsweredAt: at, PersonFile: n.PersonFile, PersonHash: n.PersonHash, NotChecked: n.NotChecked, Keeps: n.Keeps,
	}
	if n.Kind != ByHand {
		save.Keeps = before.Keeps
	}

	// store returns a kept file with the bytes of source, and copies source only when there is none.
	store := func(source, sum, name string) (*File, error) {
		if file := s.kept(list, sum); file != nil {
			return file, nil
		}
		copied = append(copied, name)
		file, err := s.copyIn(source, name)
		if err == nil && file.SHA256 != sum {
			err = errors.New("saves: the new save changed while it was copied")
		}
		return file, err
	}

	s.step("before the copy")
	if save.File, err = store(n.File, sum, save.ID+ending); err != nil {
		return List{}, err
	}
	s.step("after the first copy")

	save.Answered = save.File
	switch n.Kind {
	case ByHand:
		save.Unanswered = nil
		if older {
			notes = list.Notes
			break
		}
		// What the person undid after they made their file still waits.
		notes.Blocked = slices.DeleteFunc(slices.Clone(notes.Blocked), func(b Block) bool { return !b.Since.After(at) })
		list.Left, list.Last = "", n.Content
	case Answer:
		save.Unanswered = nil
	case Automatic:
		save.Answered, save.AnsweredAt = before.Answered, before.AnsweredAt
	case Update:
		if n.Answered == "" {
			break
		}
		answeredSum, err := hashFile(n.Answered)
		if err != nil {
			return List{}, failed("read the answered file", err)
		}
		if answeredSum == sum {
			break
		}
		if save.Answered, err = store(n.Answered, answeredSum, save.ID+answeredEnding); err != nil {
			return List{}, err
		}
		s.step("after the second copy")
	}

	place := slices.IndexFunc(list.Saves, func(s Save) bool { return n.Kind != ByHand || !s.MadeAt.After(at) })
	if place < 0 {
		place = len(list.Saves)
	}
	list.Saves = slices.Insert(slices.Clone(list.Saves), place, save)
	if n.Kind == ByHand {
		list.choose(save.ID, older)
	}
	if !older {
		list.Current = save.ID
	}
	list.Notes = notes
	list.trim()
	return s.write(list, unchanged)
}

func (l List) newID(kind Kind, at time.Time, sum string) string {
	base := at.Format(stamp) + "-" + strings.ReplaceAll(string(kind), "_", "-") + "-" + sum[:8]
	id := base
	for n := 2; l.uses(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// uses also looks at the file names: a file can stay for a later save when its own entry is gone.
func (l List) uses(id string) bool {
	names := l.fileNames()
	_, listed := l.find(id)
	return listed || names[id+ending] || names[id+answeredEnding]
}

func (l List) fileNames() map[string]bool {
	names := map[string]bool{}
	for _, save := range l.Saves {
		for _, file := range []*File{save.File, save.Answered} {
			if file != nil {
				names[file.Name] = true
			}
		}
	}
	return names
}

// trim drops the files and then the entries that are not kept any longer.
func (l *List) trim() {
	kept := map[string]bool{}
	hold := func(id string) {
		save, _ := l.find(id)
		kept[save.ID] = true
		for _, named := range save.Keeps {
			kept[named] = true
		}
	}
	hold(l.Current)
	hold(l.Left)
	for _, id := range l.Chosen {
		hold(id)
	}
	if current, _ := l.CurrentSave(); current.Kind != ByHand {
		kept[current.Before] = true
	}
	// Whoever goes back several times still has the newest save that they made.
	if i := slices.IndexFunc(l.Saves, func(s Save) bool { return s.Kind == ByHand }); i >= 0 {
		hold(l.Saves[i].ID)
	}
	count := map[Kind]int{}
	for _, save := range l.Saves {
		group := save.Kind
		switch save.Kind {
		case ByHand:
			continue
		case Answer:
			group = Update
		}
		if save.UndoneAt != nil {
			continue
		}
		if count[group]++; count[group] <= maxOfKind {
			kept[save.ID] = true
		}
	}
	for i := len(l.Saves) - 1; i >= 0; i-- {
		if kept[l.Saves[i].ID] {
			continue
		}
		l.Saves[i].File, l.Saves[i].Answered = nil, nil
		if len(l.Saves) > maxSaves {
			l.Saves = slices.Delete(l.Saves, i, i+1)
		}
	}
}

func wholeSeconds(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }
