// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package saves

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/keep"
)

var start = time.Date(2031, 5, 5, 9, 0, 20, 0, time.UTC)

func minute(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %+v, want %+v", what, got, want)
	}
}

func put(t *testing.T, path, text string) string {
	t.Helper()
	ok(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func source(t *testing.T, text string) string {
	t.Helper()
	return put(t, filepath.Join(t.TempDir(), "made.endstate"), text)
}

func sha(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "saves"))
}

// add puts a save with the given bytes on top of the list as it is now.
func add(t *testing.T, s *Store, kind Kind, n int, text string) List {
	t.Helper()
	list, err := s.Add(read(t, s), NewSave{Kind: kind, At: minute(n), File: source(t, text)}, Notes{})
	ok(t, err)
	return list
}

func read(t *testing.T, s *Store) List {
	t.Helper()
	list, err := s.Read()
	ok(t, err)
	return list
}

// snapshot maps each path below dir to its bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	ok(t, filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil || entry.IsDir() {
			all[name] = "folder"
			return err
		}
		data, err := os.ReadFile(path)
		all[name] = string(data)
		return err
	}))
	return all
}

// whole checks that the kept files are the ones that the list names, with the right bytes.
func whole(t *testing.T, s *Store, list List) {
	t.Helper()
	named := map[string]bool{}
	for _, save := range list.Saves {
		if (save.File == nil) != (save.Answered == nil) {
			t.Fatalf("%s has only one of its files", save.ID)
		}
		for _, file := range []*File{save.File, save.Answered} {
			if file == nil {
				continue
			}
			named[file.Name] = true
			data, err := os.ReadFile(s.Path(*file))
			ok(t, err)
			equal(t, "hash of "+file.Name, file.SHA256, sha(string(data)))
		}
	}
	for _, name := range s.files() {
		if (keptName.MatchString(name) || strings.HasPrefix(name, temporaryPrefix)) && !named[name] {
			t.Fatalf("leftover %s", name)
		}
	}
}

func onlyOnUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such mode bits")
	}
}

func notAsRoot(t *testing.T) {
	t.Helper()
	onlyOnUnix(t)
	if os.Geteuid() == 0 {
		t.Skip("root may write everywhere")
	}
}

// Rule 1.
func TestFolderIsPrivate(t *testing.T) {
	onlyOnUnix(t)
	s := newStore(t)
	mode := func(path string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		ok(t, err)
		equal(t, "mode of "+filepath.Base(path), info.Mode().Perm(), want)
	}
	check := func(list List) {
		t.Helper()
		mode(s.dir, 0o700)
		mode(filepath.Join(s.dir, indexName), 0o600)
		mode(s.Path(*list.Saves[0].File), 0o600)
	}
	list := add(t, s, ByHand, 0, "one")
	check(list)

	ok(t, os.Chmod(s.dir, 0o755))
	ok(t, os.Chmod(filepath.Join(s.dir, indexName), 0o644))
	ok(t, os.Chmod(s.Path(*list.Saves[0].File), 0o644))
	list, err := s.Note(list, Notes{})
	ok(t, err)
	check(list)
}

// Rule 1.
func TestFolderThatIsALinkIsRefused(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "saves")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("no right to make a link: %v", err)
		}
		t.Fatal(err)
	}
	for _, dir := range []string{link, link + string(filepath.Separator)} {
		s := New(dir)
		if _, err := s.Read(); err == nil {
			t.Fatal("Read followed a link")
		}
		if _, err := s.Add(emptyList(), NewSave{Kind: ByHand, At: start, File: source(t, "one")}, Notes{}); err == nil {
			t.Fatal("Add followed a link")
		}
	}
	equal(t, "target", len(snapshot(t, target)), 1)
}

// Rule 2.
func TestIDAndFileNames(t *testing.T) {
	s := newStore(t)
	local := time.FixedZone("east", 2*60*60)
	list, err := s.Add(emptyList(), NewSave{Kind: ByHand, At: start.In(local).Add(5 * time.Millisecond), File: source(t, "one")}, Notes{})
	ok(t, err)
	id := "20310505-090020-by-hand-" + sha("one")[:8]
	equal(t, "ID", list.Current, id)
	equal(t, "MadeAt", list.Saves[0].MadeAt, start)
	equal(t, "file", *list.Saves[0].File, File{Name: id + ".endstate", SHA256: sha("one")})

	for _, want := range []string{id + "-2", id + "-3"} {
		list = add(t, s, ByHand, 0, "one")
		equal(t, "ID", list.Current, want)
		equal(t, "file name", list.Saves[0].File.Name, id+".endstate")
	}
	list, err = s.Add(list, NewSave{Kind: Update, At: start, File: source(t, "two"), Answered: source(t, "three")}, Notes{})
	ok(t, err)
	id = "20310505-090020-update-" + sha("two")[:8]
	equal(t, "ID", list.Current, id)
	equal(t, "answered", *list.Saves[0].Answered, File{Name: id + "-answered.endstate", SHA256: sha("three")})
	whole(t, s, list)
}

// Rule 2: the entry of the first save is gone, but its file is still the answered one of a later save.
func TestIDAvoidsAFileThatIsStillNamed(t *testing.T) {
	id := "20310505-090020-by-hand-" + sha("one")[:8]
	shared := &File{Name: id + ending}
	list := List{Saves: []Save{{ID: "later", File: shared, Answered: shared}}}
	equal(t, "ID", list.newID(ByHand, start, sha("one")), id+"-2")
}

// Rule 3.
func TestReadOfNothing(t *testing.T) {
	parent := t.TempDir()
	s := New(filepath.Join(parent, "saves"))
	equal(t, "list", read(t, s), List{SchemaVersion: 1, Saves: []Save{}})
	equal(t, "folder", len(snapshot(t, parent)), 1)
	ok(t, os.Mkdir(s.dir, 0o755))
	equal(t, "list", read(t, s), List{SchemaVersion: 1, Saves: []Save{}})
	equal(t, "folder", len(snapshot(t, s.dir)), 1)
}

func index(current string, saves ...string) string {
	return fmt.Sprintf(`{"schemaVersion":1,"revision":7,"current":%q,"saves":[%s],"notes":{}}`, current, strings.Join(saves, ","))
}

func entry(id, file, answered string) string {
	return fmt.Sprintf(`{"id":%q,"kind":"by_hand","madeAt":"2031-05-05T09:00:20Z","apps":1,"changes":[],"unanswered":[],"file":{"name":%q,"sha256":"00"},"answered":{"name":%q,"sha256":"00"},"answeredAt":"2031-05-05T09:00:20Z"}`, id, file, answered)
}

// Rule 4.
func TestDamagedAndNewerLists(t *testing.T) {
	const good = "20310505-090020-by-hand-468933fd.endstate"
	tests := []struct {
		name, text string
		want       error
	}{
		{"good", index("a", entry("a", good, good)), nil},
		{"empty file", "", ErrDamaged},
		{"half a list", `{"schemaVersion":1,"saves":[`, ErrDamaged},
		{"null", "null", ErrDamaged},
		{"wrong type", `{"schemaVersion":1,"saves":{}}`, ErrDamaged},
		{"unknown current", index("b", entry("a", good, good)), ErrDamaged},
		{"no current", index("", entry("a", good, good)), ErrDamaged},
		{"same ID", index("a", entry("a", good, good), entry("a", good, good)), ErrDamaged},
		{"newer", `{"schemaVersion":2,"saves":{"other":"form"}}`, ErrNewer},
		{"newer, file outside", strings.Replace(index("a", entry("a", "../x.endstate", good)), `:1,`, `:2,`, 1), ErrNewer},
		{"newer, unknown current", strings.Replace(index("b", entry("a", good, good)), `:1,`, `:2,`, 1), ErrNewer},
	}
	for _, name := range []string{
		"../x.endstate", `C:\x.endstate`, "a/b.endstate", `..\x.endstate`, "C:x.endstate", "", "..", "index.json",
		"/x.endstate", "../" + good, good + "/..", good + "\n", "x" + good, strings.ToUpper(good),
	} {
		tests = append(tests,
			struct {
				name, text string
				want       error
			}{fmt.Sprintf("file %q", name), index("a", entry("a", name, good)), ErrDamaged},
			struct {
				name, text string
				want       error
			}{fmt.Sprintf("answered %q", name), index("a", entry("a", good, name)), ErrDamaged})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parent := t.TempDir()
			put(t, filepath.Join(parent, "x.endstate"), "outside")
			s := New(filepath.Join(parent, "saves"))
			ok(t, os.Mkdir(s.dir, 0o700))
			put(t, filepath.Join(s.dir, indexName), test.text)
			put(t, filepath.Join(s.dir, "20300101-000000-update-00000000.endstate"), "leftover")
			list, err := s.Read()
			is(t, err, test.want)
			if test.want == nil {
				equal(t, "current", list.Current, "a")
				return
			}
			before := snapshot(t, parent)
			from := List{Revision: 7}
			save := NewSave{Kind: ByHand, At: start, File: source(t, "one")}
			_, err = s.Add(from, save, Notes{})
			is(t, err, test.want)
			_, err = s.Undo(from, "a", start)
			is(t, err, test.want)
			_, err = s.Note(from, Notes{})
			is(t, err, test.want)
			if test.want == ErrNewer {
				_, err = s.StartOver(save, Notes{})
				is(t, err, ErrNewer)
			}
			equal(t, "folder", snapshot(t, parent), before)

			if test.want == ErrDamaged {
				_, err = s.StartOver(save, Notes{})
				ok(t, err)
				data, err := os.ReadFile(filepath.Join(parent, "x.endstate"))
				ok(t, err)
				equal(t, "file outside", string(data), "outside")
			}
		})
	}
}

// Rule 4.
func TestNewerListIsOnlyRead(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "one")
	want := add(t, s, Automatic, 1, "two")
	path := filepath.Join(s.dir, indexName)
	data, err := os.ReadFile(path)
	ok(t, err)
	text := strings.Replace(string(data), `{"schemaVersion":1,`, `{"schemaVersion":2,"unknown":{"a":[1]},`, 1)
	text = strings.Replace(text, `"kind":"automatic"`, `"kind":"automatic","color":"red"`, 1)
	put(t, path, text)
	put(t, filepath.Join(s.dir, "20300101-000000-update-00000000.endstate"), "of the newer version")
	before := snapshot(t, s.dir)

	list := read(t, s)
	equal(t, "ReadOnly", list.ReadOnly(), true)
	equal(t, "ReadOnly of this version", want.ReadOnly(), false)
	want.SchemaVersion = 2
	equal(t, "list", list, want)

	for _, from := range []List{list, {}} {
		for _, kind := range []Kind{ByHand, Update, Answer, Automatic} {
			_, err = s.Add(from, NewSave{Kind: kind, At: minute(2), File: source(t, "three")}, Notes{})
			is(t, err, ErrNewer)
		}
		_, err = s.Undo(from, list.Current, minute(2))
		is(t, err, ErrNewer)
		_, err = s.Note(from, Notes{})
		is(t, err, ErrNewer)
	}
	_, err = s.StartOver(NewSave{Kind: ByHand, At: minute(2), File: source(t, "three")}, Notes{})
	is(t, err, ErrNewer)
	equal(t, "folder", snapshot(t, s.dir), before)
}

// Rule 6: what goes and what stays.
func TestLeftoversGoAndForeignFilesStay(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "one")
	stay := []string{
		"letter.txt", "mine.endstate", "20310505-090020-by-hand-468933fd.endstate.bak",
		"20310505-090020-other-468933fd.endstate", "endstate-write-1", "index.json.old",
	}
	gone := []string{
		"20310505-090020-automatic-468933fd.endstate", "20310505-090020-update-468933fd-2-answered.endstate",
		".endstate-write-123",
	}
	for _, name := range slices.Concat(stay, gone) {
		put(t, filepath.Join(s.dir, name), "x")
	}
	folder := "20310505-090020-automatic-00000000.endstate"
	ok(t, os.Mkdir(filepath.Join(s.dir, folder), 0o700))
	list, err := s.Note(read(t, s), Notes{})
	ok(t, err)
	whole(t, s, list)
	files := snapshot(t, s.dir)
	for _, name := range append(stay, folder) {
		if _, there := files[name]; !there {
			t.Errorf("%s was deleted", name)
		}
	}
	for _, name := range gone {
		if _, there := files[name]; there {
			t.Errorf("%s is still there", name)
		}
	}
}

// Rule 7.
func TestFileThatCannotBeDeletedWaitsForTheNextWrite(t *testing.T) {
	notAsRoot(t)
	s := newStore(t)
	add(t, s, ByHand, 0, "one")
	leftover := put(t, filepath.Join(s.dir, "20310505-090020-update-468933fd.endstate"), "x")
	s.hook = func(step string) {
		if step == "after the new list" {
			ok(t, os.Chmod(s.dir, 0o500))
		}
	}
	list, err := s.Note(read(t, s), Notes{})
	ok(t, os.Chmod(s.dir, 0o700))
	ok(t, err)
	_, err = os.Stat(leftover)
	ok(t, err)
	s.hook = nil
	list, err = s.Note(list, Notes{})
	ok(t, err)
	whole(t, s, list)
}

// Rule 8.
func TestSecondWriterGetsErrChanged(t *testing.T) {
	s := newStore(t)
	from := add(t, s, ByHand, 0, "one")
	save := NewSave{Kind: Automatic, At: minute(1), File: source(t, "two")}
	_, err := s.Add(from, save, Notes{})
	ok(t, err)
	before := snapshot(t, s.dir)

	second := New(s.dir)
	save = NewSave{Kind: Automatic, At: minute(2), File: source(t, "three")}
	_, err = second.Add(from, save, Notes{})
	is(t, err, ErrChanged)
	_, err = second.Undo(from, from.Current, start)
	is(t, err, ErrChanged)
	_, err = second.Note(from, Notes{})
	is(t, err, ErrChanged)
	equal(t, "folder", snapshot(t, s.dir), before)

	list, err := second.Add(read(t, second), save, Notes{})
	ok(t, err)
	equal(t, "saves", len(list.Saves), 3)
	whole(t, s, list)
}

// Rule 8: the other process writes between the copy and the list, once with another save and once with the same one.
func TestWriterThatIsOvertaken(t *testing.T) {
	for _, step := range []string{"before the copy", "after the first copy", "before the new list"} {
		for _, text := range []string{"other", "two"} {
			t.Run(step+", "+text, func(t *testing.T) {
				s := newStore(t)
				from := add(t, s, ByHand, 0, "one")
				var before map[string]string
				s.hook = func(now string) {
					if now == step {
						child(t, s.dir, "add", "", source(t, text), 0)
						before = snapshot(t, s.dir)
					}
				}
				_, err := s.Add(from, NewSave{Kind: Update, At: minute(1), File: source(t, "two")}, Notes{})
				is(t, err, ErrChanged)
				list := read(t, s)
				equal(t, "saves", len(list.Saves), 2)
				whole(t, s, list)
				if step == "before the new list" && !reflect.DeepEqual(snapshot(t, s.dir), before) {
					t.Fatal("the slower writer changed the folder")
				}
			})
		}
	}
}

func TestOneOfManyGoroutinesWins(t *testing.T) {
	s := newStore(t)
	from := add(t, s, ByHand, 0, "one")
	for round := range 20 {
		file := source(t, fmt.Sprint("round ", round))
		begin, errs := make(chan bool), make(chan error)
		for range 8 {
			go func() {
				<-begin
				_, err := New(s.dir).Add(from, NewSave{Kind: Automatic, At: minute(round), File: file}, Notes{})
				errs <- err
			}()
		}
		close(begin)
		won := 0
		for range 8 {
			if err := <-errs; err == nil {
				won++
			} else if !errors.Is(err, ErrChanged) {
				t.Error(err)
			}
		}
		equal(t, "winners", won, 1)
		from = read(t, s)
		whole(t, s, from)
	}
}

func TestReadDuringWrites(t *testing.T) {
	onlyOnUnix(t) // on Windows an open reader can make the writer fail instead
	s := newStore(t)
	list := add(t, s, ByHand, 0, "one")
	done := make(chan error, 1)
	go func() {
		var err error
		for range 100 {
			if list, err = s.Note(list, Notes{}); err != nil {
				break
			}
		}
		done <- err
	}()
	for {
		select {
		case err := <-done:
			ok(t, err)
			return
		default:
			read(t, s)
		}
	}
}

// Rule 9.
func TestKinds(t *testing.T) {
	s := newStore(t)
	for _, kind := range []Kind{Update, Answer, Automatic, "other"} {
		if _, err := s.Add(emptyList(), NewSave{Kind: kind, At: start, File: source(t, "one")}, Notes{}); err == nil {
			t.Fatalf("%s without a save before", kind)
		}
	}
	if _, err := os.Lstat(s.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused save made the folder")
	}

	change := []Change{{Source: "winget", Ref: "Example.Paint", Change: "new"}}
	blocked := Notes{Blocked: []Block{{Source: "winget", Ref: "Example.Paint", Since: start}}}
	hand, err := s.Add(emptyList(), NewSave{
		Kind: ByHand, At: start, File: source(t, "one"), Apps: 3, Changes: change, Unanswered: change, PersonFile: "mine",
		NotChecked: json.RawMessage(`{"big":12345678901234567890}`),
	}, blocked)
	ok(t, err)
	first := hand.Saves[0]
	file := &File{Name: first.ID + ending, SHA256: sha("one")}
	equal(t, "save by hand", first, Save{
		ID: first.ID, Kind: ByHand, MadeAt: start, Apps: 3, Changes: change, Unanswered: []Change{},
		File: file, Answered: file, AnsweredAt: start, PersonFile: "mine",
		NotChecked: json.RawMessage(`{"big":12345678901234567890}`),
	})
	equal(t, "blocks", len(hand.Notes.Blocked), 0)

	for _, kind := range []Kind{ByHand, Update, Automatic} {
		if _, err := s.Add(hand, NewSave{Kind: kind, At: start, File: source(t, "x"), Answers: change}, Notes{}); err == nil {
			t.Fatalf("%s took answers", kind)
		}
	}
	for _, kind := range []Kind{ByHand, Answer, Automatic} {
		if _, err := s.Add(hand, NewSave{Kind: kind, At: start, File: source(t, "x"), Answered: source(t, "y")}, Notes{}); err == nil {
			t.Fatalf("%s took an answered file", kind)
		}
	}

	auto, err := s.Add(hand, NewSave{Kind: Automatic, At: minute(1), File: source(t, "two"), Unanswered: change}, blocked)
	ok(t, err)
	second := auto.Saves[0]
	equal(t, "answered", second.Answered, first.Answered)
	equal(t, "AnsweredAt", second.AnsweredAt, start)
	equal(t, "unanswered", second.Unanswered, change)
	equal(t, "changes", second.Changes, []Change{})
	equal(t, "before", second.Before, first.ID)
	equal(t, "blocks", auto.Notes.Blocked, blocked.Blocked)

	for i, kind := range []Kind{Update, Answer} {
		list := add(t, s, kind, 2+2*i, fmt.Sprint(kind))
		equal(t, "answered", list.Saves[0].Answered, list.Saves[0].File)
		equal(t, "AnsweredAt", list.Saves[0].AnsweredAt, minute(2+2*i))
	}
	list, err := s.Add(read(t, s), NewSave{
		Kind: Update, At: minute(5), File: source(t, "all"), Answered: source(t, "part"), Unanswered: change,
	}, Notes{})
	ok(t, err)
	equal(t, "answered", list.Saves[0].Answered.SHA256, sha("part"))
	equal(t, "AnsweredAt", list.Saves[0].AnsweredAt, minute(5))
	equal(t, "unanswered", list.Saves[0].Unanswered, change)
	list, err = s.Add(list, NewSave{Kind: Answer, At: minute(6), File: source(t, "more"), Unanswered: change, Answers: change}, Notes{})
	ok(t, err)
	equal(t, "unanswered", list.Saves[0].Unanswered, []Change{})
	equal(t, "answers", list.Saves[0].Answers, change)
	whole(t, s, list)
	equal(t, "Read", read(t, s).Saves[len(read(t, s).Saves)-1], first)
}

// Rule 10.
func TestEqualBytesAreKeptOnce(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "one")
	list := add(t, s, Automatic, 1, "one")
	equal(t, "file", list.Saves[0].File, hand.Saves[0].File)
	equal(t, "answered", list.Saves[0].Answered, hand.Saves[0].File)
	whole(t, s, list)

	list, err := s.Add(list, NewSave{Kind: Update, At: minute(2), File: source(t, "two"), Answered: source(t, "two")}, Notes{})
	ok(t, err)
	equal(t, "answered", list.Saves[0].Answered, list.Saves[0].File)
	equal(t, "file name", list.Saves[0].File.Name, list.Current+ending)
	whole(t, s, list)

	// Both files are there already, one as a file and one as an answered file of other saves.
	files := s.files()
	list, err = s.Add(list, NewSave{Kind: Update, At: minute(3), File: source(t, "one"), Answered: source(t, "two")}, Notes{})
	ok(t, err)
	equal(t, "file", list.Saves[0].File, hand.Saves[0].File)
	equal(t, "answered", list.Saves[0].Answered, list.Saves[1].File)
	equal(t, "files", s.files(), files)
}

// Rule 10: a kept file that is damaged is no reason to drop the good bytes.
func TestDamagedFileIsNotUsedAgain(t *testing.T) {
	s := newStore(t)
	list := add(t, s, ByHand, 0, "one")
	put(t, s.Path(*list.Saves[0].File), "bad")
	list = add(t, s, ByHand, 0, "one")
	ok(t, s.verify(list.Saves[0]))
	add(t, s, Automatic, 1, "two")
}

// Rule 10: the person only accepted what was saved already.
func TestAnswerWithTheBytesOfTheCurrentFile(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "one")
	auto := add(t, s, Automatic, 1, "two")
	files := s.files()
	list := add(t, s, Answer, 2, "two")
	equal(t, "saves", len(list.Saves), 3)
	equal(t, "files", s.files(), files)
	equal(t, "file", list.Saves[0].File, auto.Saves[0].File)
	equal(t, "answered", list.Saves[0].Answered, auto.Saves[0].File)
	list, err := s.Undo(list, list.Current, minute(3))
	ok(t, err)
	current, _ := list.CurrentSave()
	equal(t, "answered after undo", current.Answered, hand.Saves[0].File)
	whole(t, s, list)
	whole(t, s, add(t, s, Automatic, 4, "three"))
}

// Rule 11.
func TestDamagedKeptFiles(t *testing.T) {
	harm := map[string]func(*testing.T, string){
		"changed": func(t *testing.T, path string) { put(t, path, "bad") },
		"missing": func(t *testing.T, path string) { ok(t, os.Remove(path)) },
		"folder": func(t *testing.T, path string) {
			ok(t, os.Remove(path))
			ok(t, os.Mkdir(path, 0o700))
		},
	}
	for name, harm := range harm {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			add(t, s, ByHand, 0, "one")
			list := add(t, s, Automatic, 1, "two")
			harm(t, s.Path(*list.Saves[0].Answered))
			before := snapshot(t, s.dir)
			for _, kind := range []Kind{Update, Answer, Automatic} {
				_, err := s.Add(list, NewSave{Kind: kind, At: minute(2), File: source(t, "three")}, Notes{})
				is(t, err, ErrDamaged)
			}
			_, err := s.Undo(list, list.Current, start)
			is(t, err, ErrDamaged)
			equal(t, "folder", snapshot(t, s.dir), before)

			// A save by hand is the way out.
			add(t, s, ByHand, 3, "four")
			add(t, s, Automatic, 4, "five")
		})
	}
}

// Rules 12, 13 and 14.
func TestUndo(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "one")
	if hand.CanUndo() || read(t, newStore(t)).CanUndo() {
		t.Fatal("CanUndo without a save to go back from")
	}
	_, err := s.Undo(hand, hand.Current, start)
	is(t, err, ErrNotNewest)

	old := Block{Source: "winget", Ref: "Example.Old", Since: start.Add(-time.Hour)}
	list, err := s.Add(hand, NewSave{Kind: Automatic, At: minute(1), File: source(t, "two"), Changes: []Change{
		{Source: "winget", Ref: "Example.Paint", Change: "new"},
		{Source: "winget", Ref: "Example.Paint", Change: "moved", From: "1", To: "2"},
		{Source: "winget", Ref: "Example.Old", Change: "moved", From: "1", To: "2"},
		{Source: "brew", Ref: "Example.Paint", Change: "new"},
	}}, Notes{LastLook: json.RawMessage(`{"a":1}`), Blocked: []Block{old}})
	ok(t, err)
	_, err = s.Undo(list, hand.Current, start)
	is(t, err, ErrNotNewest)
	_, err = s.Undo(list, "", start)
	is(t, err, ErrNotNewest)

	files := s.files()
	undone, err := s.Undo(list, list.Current, minute(5))
	ok(t, err)
	at := minute(5)
	equal(t, "current", undone.Current, hand.Current)
	equal(t, "UndoneAt", undone.Saves[0].UndoneAt, &at)
	equal(t, "undone file", undone.Saves[0].File, list.Saves[0].File)
	equal(t, "files", s.files(), files)
	old.Since = at // undone again, so it waits since now
	equal(t, "blocks", undone.Notes.Blocked, []Block{
		old,
		{Source: "winget", Ref: "Example.Paint", Since: at},
		{Source: "brew", Ref: "Example.Paint", Since: at},
	})
	equal(t, "last look", string(undone.Notes.LastLook), `{"a":1}`)
	equal(t, "Read", read(t, s), undone)

	next := add(t, s, Automatic, 6, "three")
	equal(t, "before", next.Saves[0].Before, hand.Current)
}

// The key, the publisher and the name find the app again when a new installer gives it another key.
func TestABlockKnowsTheAppUnderItsOtherNames(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "1")
	change := Change{Source: "winget", Ref: "Example.Paint", Name: "Paint 2", Key: "Paint", Publisher: "Example", Title: "paint", Change: "moved", From: "1", To: "2"}
	list, err := s.Add(read(t, s), NewSave{Kind: Automatic, At: minute(1), File: source(t, "2"), Changes: []Change{change}}, Notes{})
	ok(t, err)
	list, err = s.Undo(list, list.Current, minute(2))
	ok(t, err)
	want := Block{Source: "winget", Ref: "Example.Paint", Key: "Paint", Publisher: "Example", Title: "paint", Since: minute(2)}
	equal(t, "blocks", list.Notes.Blocked, []Block{want})
	equal(t, "app", want.App(), keep.App{Source: "winget", Ref: "Example.Paint", Key: "Paint", Publisher: "Example", Title: "paint"})
}

// Rule 14: a save is built on the one that was current, not on an undone one.
func TestUndoSkipsAnUndoneSave(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "1").Current
	list := add(t, s, Automatic, 1, "2")
	list, err := s.Undo(list, list.Current, minute(2))
	ok(t, err)
	list = add(t, s, Automatic, 3, "3")
	equal(t, "before", list.Saves[0].Before, hand)
	list, err = s.Undo(list, list.Current, minute(4))
	ok(t, err)
	equal(t, "current", list.Current, hand)
	whole(t, s, list)
}

func TestGoBack(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "1").Current
	second := add(t, s, ByHand, 1, "2").Current
	add(t, s, Automatic, 2, "other")
	list, err := s.Undo(read(t, s), read(t, s).Current, minute(3))
	ok(t, err)
	equal(t, "CanUndo of a save by hand", list.CanUndo(), false)
	_, err = s.Undo(list, second, minute(3))
	is(t, err, ErrNotNewest)

	list, err = s.Add(list, NewSave{Kind: Automatic, At: minute(4), File: source(t, "3"), Changes: []Change{{Source: "winget", Ref: "Example.Paint", Change: "new"}}},
		Notes{Blocked: []Block{{Source: "winget", Ref: "Example.Old", Since: start}}})
	ok(t, err)
	third := list.Current
	undone := list.Saves[1].ID
	for id, want := range map[string]bool{first: true, second: true, third: false, undone: false, "": false, "other": false} {
		equal(t, "CanGoBack "+id, list.CanGoBack(id), want)
		if !want {
			_, err := s.GoBack(list, third, id, start)
			is(t, err, ErrNotKept)
		}
	}
	_, err = s.GoBack(list, second, first, start)
	is(t, err, ErrNotNewest)
	_, err = s.GoBack(List{}, third, first, start)
	is(t, err, ErrChanged)

	at, blocks := minute(5), list.Notes.Blocked
	list, err = s.GoBack(list, third, first, at)
	ok(t, err)
	equal(t, "current", list.Current, first)
	equal(t, "blocks", list.Notes.Blocked, blocks)
	equal(t, "UndoneAt", list.Saves[0].UndoneAt, &at)
	equal(t, "Read", read(t, s), list)

	// The automatic save that was the newest stays in reach, also under a new one.
	list = add(t, s, Automatic, 6, "4")
	equal(t, "before", list.Saves[0].Before, first)
	equal(t, "forward", list.CanGoBack(third), true)
	list, err = s.GoBack(list, list.Current, third, minute(7))
	ok(t, err)
	save, _ := list.CurrentSave()
	if save.ID != third || save.UndoneAt != nil {
		t.Errorf("current = %+v", save)
	}
	list = add(t, s, Automatic, 8, "5")
	whole(t, s, list)
	list = add(t, s, ByHand, 9, "6")
	equal(t, "forward after a save by hand", list.CanGoBack(list.Saves[2].ID), false)
	whole(t, s, list)
}

// Rule 14: what the person accepted is not blocked.
func TestUndoDoesNotBlockAnswers(t *testing.T) {
	s := newStore(t)
	paint := Change{Source: "winget", Ref: "Example.Paint", Change: "new"}
	list, err := s.Add(add(t, s, ByHand, 0, "1"), NewSave{
		Kind: Answer, At: minute(1), File: source(t, "2"), Answers: []Change{paint},
		Changes: []Change{{Source: "winget", Ref: "Example.Music", Change: "new"}},
	}, Notes{})
	ok(t, err)
	list, err = s.Undo(list, list.Current, minute(2))
	ok(t, err)
	equal(t, "blocks", list.Notes.Blocked, []Block{{Source: "winget", Ref: "Example.Music", Since: minute(2)}})
}

// Rule 15.
func TestSixAutomaticSavesAndUndo(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "hand")
	var list List
	for i := 1; i <= 6; i++ {
		list = add(t, s, Automatic, i, fmt.Sprint(i))
	}
	whole(t, s, list)
	equal(t, "saves", len(list.Saves), 7)
	first, byHand := list.Saves[5], list.Saves[6]
	if first.File != nil || first.Answered != nil {
		t.Fatal("the first automatic save still has files")
	}
	equal(t, "save by hand", byHand, hand.Saves[0])

	undone := 0
	for list.CanUndo() {
		var err error
		list, err = s.Undo(list, list.Current, minute(10+undone))
		ok(t, err)
		whole(t, s, list)
		undone++
	}
	equal(t, "undone", undone, 4)
	equal(t, "current", list.Current, list.Saves[4].ID)
	_, err := s.Undo(list, list.Current, start)
	is(t, err, ErrNotNewest)
	list, err = s.GoBack(list, list.Current, hand.Current, minute(20))
	ok(t, err)
	equal(t, "current", list.Current, hand.Current)
}

func keptPattern(list List) string {
	kept := ""
	for _, save := range list.Saves {
		if save.File != nil {
			kept += "x"
		} else {
			kept += "."
		}
	}
	return kept
}

// Rule 15: the files of an undone save stay until the next Add and do not take one of the five places.
func TestUndoneSaveDoesNotCount(t *testing.T) {
	for _, kind := range []Kind{Automatic, Update, Answer} {
		t.Run(string(kind), func(t *testing.T) {
			s := newStore(t)
			var list List
			add(t, s, ByHand, 0, "hand")
			for i := 1; i <= 5; i++ {
				list = add(t, s, kind, i, fmt.Sprint(i))
			}
			list, err := s.Undo(list, list.Current, minute(6))
			ok(t, err)
			list, err = s.Note(list, Notes{})
			ok(t, err)
			equal(t, "kept after undo", keptPattern(list), "xxxxxx")
			list = add(t, s, kind, 7, "7")
			equal(t, "kept after Add", keptPattern(list), "x.xxxxx")
			whole(t, s, list)
			list = add(t, s, kind, 8, "8")
			equal(t, "kept after one more", keptPattern(list), "xx.xxx.x")
			whole(t, s, list)
		})
	}
}

// Rule 15.
func TestFourSavesByHand(t *testing.T) {
	s := newStore(t)
	var list List
	for i := range 4 {
		list = add(t, s, ByHand, i, fmt.Sprint(i))
	}
	equal(t, "kept", keptPattern(list), "xxx.")
	whole(t, s, list)
	list, err := s.GoBack(list, list.Current, list.Saves[1].ID, minute(5))
	ok(t, err)
	// The one that the person left still counts: of the four newest, the oldest goes.
	list = add(t, s, ByHand, 6, "6")
	equal(t, "kept", keptPattern(list), "xxx..")
	whole(t, s, list)
}

// Rule 15: updates and answers are counted together, and the save before stays although it is older than those that count.
func TestWhatIsKept(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "a")
	add(t, s, ByHand, 1, "b")
	list := add(t, s, ByHand, 2, "c")
	equal(t, "kept", keptPattern(list), "xxx")
	for i := range 6 {
		list = add(t, s, []Kind{Update, Answer}[i%2], 3+i, fmt.Sprint(i))
	}
	equal(t, "kept", keptPattern(list), "xxxxx.xxx")
	whole(t, s, list)

	// Going back counts like making the save, so it stays under any number of later ones.
	s = newStore(t)
	old := add(t, s, ByHand, 0, "old").Current
	for i := range 4 {
		list = add(t, s, ByHand, 1+i, fmt.Sprint(i))
		equal(t, "kept", keptPattern(list), []string{"xx", "xxx", "xx.x", "xx..x"}[i])
		equal(t, "CanGoBack", list.CanGoBack(old), true)
		var err error
		list, err = s.GoBack(list, list.Current, old, minute(9))
		ok(t, err)
		whole(t, s, list)
	}
}

// The last save that the person made by hand stays, also when they chose three others since.
func TestTheLastSaveByHandStays(t *testing.T) {
	s := newStore(t)
	var ids []string
	for i := range 3 {
		ids = append(ids, add(t, s, ByHand, 5+i, fmt.Sprint(i)).Current)
	}
	list := read(t, s)
	for i, to := range []string{ids[0], ids[1]} {
		var err error
		list, err = s.GoBack(list, list.Current, to, minute(10+i))
		ok(t, err)
	}
	list = add(t, s, ByHand, 3, "a file from before")
	equal(t, "order", list.Chosen, []string{ids[1], list.Saves[3].ID, ids[0]})
	equal(t, "CanGoBack", list.CanGoBack(ids[2]), true)
	whole(t, s, list)
}

// Going back to automatic saves takes no place of a save by hand. Only the last such save stays for it.
func TestAChosenAutomaticSaveTakesNoPlace(t *testing.T) {
	s := newStore(t)
	var byHand []string
	for i := range 3 {
		byHand = append(byHand, add(t, s, ByHand, i, fmt.Sprint(i)).Current)
	}
	thereAndBack := func(at int) (string, List) {
		auto := add(t, s, Automatic, at, fmt.Sprint(at))
		list, err := s.GoBack(auto, auto.Current, byHand[2], minute(at+1))
		ok(t, err)
		list, err = s.GoBack(list, byHand[2], auto.Current, minute(at+2))
		ok(t, err)
		return auto.Current, list
	}
	one, _ := thereAndBack(3)
	two, list := thereAndBack(6)
	equal(t, "order", list.Chosen, []string{two, byHand[2], byHand[1], byHand[0]})
	for i := range 7 {
		list = add(t, s, Automatic, 20+i, fmt.Sprint("a", i))
	}
	for _, id := range byHand {
		equal(t, "CanGoBack "+id, list.CanGoBack(id), true)
	}
	equal(t, "CanGoBack to the last automatic one", list.CanGoBack(two), true)
	equal(t, "CanGoBack to the one before", list.CanGoBack(one), false)
	whole(t, s, list)
}

// A file of the person can be older than their last save by hand.
func TestAnOlderFile(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "first").Current
	auto := add(t, s, Automatic, 2, "auto").Current
	last := add(t, s, ByHand, 6, "last")
	equal(t, "Older", []bool{last.Older(minute(5), time.Time{}), last.Older(minute(6), time.Time{}), last.Older(minute(7), time.Time{})}, []bool{true, false, false})
	at := func(m int) string {
		save, _ := last.CurrentAt(minute(m), time.Time{})
		return save.ID
	}
	equal(t, "CurrentAt", []string{at(0), at(1), at(3), at(6), at(9)}, []string{first, first, auto, last.Current, last.Current})
	_, there := last.CurrentAt(minute(-1), time.Time{})
	equal(t, "CurrentAt before the first", there, false)
	notes := Notes{Blocked: []Block{{Source: "winget", Ref: "Example.Paint", Since: minute(4)}}}
	list, err := s.Note(last, notes)
	ok(t, err)

	hand := NewSave{Kind: ByHand, At: minute(3), File: source(t, "older"), PersonFile: "one", PersonHash: "hash", Content: keep.Content{Apps: []keep.App{{Ref: "x"}}}}
	list, err = s.Add(list, hand, Notes{})
	ok(t, err)
	older, has := list.OfFile("hash")
	equal(t, "OfFile", has, true)
	equal(t, "current", list.Current, last.Current)
	equal(t, "built on", older.Before, auto)
	equal(t, "place", list.Saves[1].ID, older.ID)
	equal(t, "order", list.Chosen, []string{last.Current, older.ID, first})
	equal(t, "content of the last one", len(list.Last.Apps), 0)
	equal(t, "blocks", list.Notes, notes)
	whole(t, s, list)

	list, err = s.Place(list, older.ID, "two")
	ok(t, err)
	older, _ = list.OfFile("hash")
	equal(t, "path", older.PersonFile, "two")
	_, err = s.Place(list, "none", "two")
	is(t, err, ErrNotKept)

	// Its file goes with the next saves. The same file then gives the same save again.
	for i := range 3 {
		list = add(t, s, ByHand, 10+i, fmt.Sprint("new", i))
	}
	_, has = list.OfFile("hash")
	equal(t, "OfFile without its files", has, false)
	list, err = s.Add(list, hand, list.Notes)
	ok(t, err)
	again, has := list.OfFile("hash")
	equal(t, "OfFile again", has, true)
	equal(t, "ID", again.ID, older.ID)
	equal(t, "saves", len(list.Saves), 7)
	whole(t, s, list)
	_, has = list.OfFile("")
	equal(t, "OfFile without a hash", has, false)
}

// A change that the person undid after they made their file still waits when they save it.
func TestASaveByHandAnswersOnlyWhatWasBefore(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "first")
	block := func(ref string, m int) Block { return Block{Source: "winget", Ref: ref, Since: minute(m)} }
	list, err := s.Add(read(t, s), NewSave{Kind: ByHand, At: minute(3), File: source(t, "x")},
		Notes{Blocked: []Block{block("before", 2), block("then", 3), block("after", 4)}})
	ok(t, err)
	equal(t, "blocks", list.Notes.Blocked, []Block{block("after", 4)})
}

// The person undid a change, looked at the computer, and undid the same change once more. The file of
// that look is older than the second undo, so saving it does not answer the change.
func TestAChangeUndoneAgainWaitsSinceThen(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "first")
	change := Change{Source: "winget", Ref: "Example.Paint", Change: "moved", From: "1", To: "2"}
	undo := func(m int, text string) List {
		t.Helper()
		list, err := s.Add(read(t, s), NewSave{Kind: Automatic, At: minute(m), File: source(t, text), Changes: []Change{change}}, Notes{Blocked: read(t, s).Notes.Blocked})
		ok(t, err)
		list, err = s.Undo(list, list.Current, minute(m+1))
		ok(t, err)
		return list
	}
	undo(1, "second")
	list := undo(4, "third")
	list, err := s.Add(list, NewSave{Kind: ByHand, At: minute(3), File: source(t, "the look between")}, list.Notes)
	ok(t, err)
	equal(t, "blocks after the file of the look between", list.Notes.Blocked, []Block{{Source: "winget", Ref: "Example.Paint", Since: minute(5)}})
	list, err = s.Add(list, NewSave{Kind: ByHand, At: minute(6), File: source(t, "a later look")}, list.Notes)
	ok(t, err)
	equal(t, "blocks after a file from after the undo", len(list.Notes.Blocked), 0)
}

// An edited list can name saves in a circle.
func TestCurrentAtEnds(t *testing.T) {
	list := List{Current: "a", Saves: []Save{{ID: "a", Before: "b", MadeAt: minute(5)}, {ID: "b", Before: "a", MadeAt: minute(5)}}}
	_, there := list.CurrentAt(minute(1), time.Time{})
	equal(t, "there", there, false)
}

// The list holds fifty saves. Where the ones between two others left it, the way back still finds the
// older one: for a file from that time, and for what a save says of settings. Undo does not take it.
func TestTheWayBackLeadsOverRemovedSaves(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "first").Current
	chosen := add(t, s, Automatic, 1, "chosen").Current
	list, err := s.GoBack(read(t, s), chosen, hand, minute(2))
	ok(t, err)
	_, err = s.GoBack(list, hand, chosen, minute(2))
	ok(t, err)
	for i := range maxChosen {
		add(t, s, ByHand, 3+i, fmt.Sprint("later", i))
	}
	last := read(t, s).Current
	for i := range maxSaves + 10 {
		list = add(t, s, Automatic, 10+i, fmt.Sprint("look", i))
	}
	equal(t, "saves", len(list.Saves), maxSaves)
	whole(t, s, list)

	current, _ := list.CurrentSave()
	equal(t, "the last one that says something of settings", list.LastOfSettings(current).ID, last)
	then, _ := list.CurrentAt(minute(8), time.Time{})
	equal(t, "the current one at that time", then.ID, last)
	kept, there := list.find(chosen)
	equal(t, "the chosen one is there", there, true)
	equal(t, "what it says of settings", list.LastOfSettings(kept).ID, hand)

	undone := 0
	for ; list.CanUndo(); undone++ {
		list, err = s.Undo(list, list.Current, minute(100+undone))
		ok(t, err)
	}
	equal(t, "undone", undone, maxOfKind-1)
	list = List{Current: "c", Saves: []Save{
		{ID: "c", Kind: Automatic, Before: "b", Past: "a"},
		{ID: "a", Kind: ByHand, File: &File{}, Answered: &File{}},
	}}
	equal(t, "CanUndo over a removed save", list.CanUndo(), false)
}

// The person went back to an automatic save. It stays under later ones, like a save by hand.
func TestAChosenAutomaticSaveStays(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "first").Current
	chosen := add(t, s, Automatic, 1, "chosen").Current
	list, err := s.GoBack(read(t, s), chosen, first, minute(2))
	ok(t, err)
	list, err = s.GoBack(list, first, chosen, minute(3))
	ok(t, err)
	equal(t, "order", list.Chosen, []string{chosen, first})
	for i := range 7 {
		list = add(t, s, Automatic, 4+i, fmt.Sprint(i))
	}
	list = add(t, s, ByHand, 20, "hand")
	equal(t, "CanGoBack", list.CanGoBack(chosen), true)
	var ids []string
	for _, save := range list.ByChoice() {
		ids = append(ids, save.ID)
	}
	equal(t, "ByChoice", ids[:4], []string{list.Current, chosen, first, list.Saves[1].ID})
	equal(t, "ByChoice has", len(ids), len(list.Saves))
	whole(t, s, list)
}

// What the person left out stays in the list until their next save by hand, also when they go back.
func TestLeftOutStaysInTheList(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "1").Current
	out := []keep.App{{Source: "winget", Ref: "Example.Paint", Key: "Paint", Publisher: "Example"}}
	list, err := s.Add(read(t, s), NewSave{Kind: ByHand, At: minute(1), File: source(t, "2"), Content: keep.Content{LeftOut: out}}, Notes{})
	ok(t, err)
	list, err = s.GoBack(list, list.Current, first, minute(2))
	ok(t, err)
	equal(t, "after going back", list.Last.LeftOut, out)
	_, err = s.Add(list, NewSave{Kind: Automatic, At: minute(3), File: source(t, "3"), Content: keep.Content{LeftOut: out}}, Notes{})
	if err == nil {
		t.Error("an automatic save took apps that are left out")
	}
	equal(t, "after an automatic save", add(t, s, Automatic, 4, "4").Last.LeftOut, out)
	equal(t, "after a save by hand", len(add(t, s, ByHand, 5, "5").Last.LeftOut), 0)
}

// The newest save lacks settings that only an older one has. That one stays, also under later saves.
func TestTheSaveThatAnotherOneNamesStays(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "settings").Current
	add(t, s, ByHand, 1, "1")
	add(t, s, ByHand, 2, "2")
	list, err := s.Add(read(t, s), NewSave{Kind: ByHand, At: minute(3), File: source(t, "3"), Keeps: []string{first}}, Notes{})
	ok(t, err)
	equal(t, "kept", keptPattern(list), "xxxx")
	for i, kind := range []Kind{Automatic, Update, Answer} {
		list = add(t, s, kind, 4+i, fmt.Sprint("later", i))
		equal(t, "named by "+string(kind), list.Saves[0].Keeps, []string{first})
	}
	equal(t, "kept", keptPattern(list), "xxxxxxx")
	whole(t, s, list)

	list = add(t, s, ByHand, 9, "all settings again")
	equal(t, "kept while the last three saves by hand name it", keptPattern(list), "xxxxxx.x")
	add(t, s, ByHand, 10, "and once more")
	equal(t, "kept", keptPattern(read(t, s)), "xxxxxx..x")
	list = add(t, s, ByHand, 11, "and a third time")
	equal(t, "kept", keptPattern(list), "xxxxxx....")
	whole(t, s, list)
	for _, id := range []string{first, "other"} {
		if _, err := s.Add(list, NewSave{Kind: ByHand, At: minute(12), File: source(t, "x"), Keeps: []string{list.Current, id}}, Notes{}); err == nil {
			t.Fatalf("Keeps took %q, which has no file", id)
		}
	}
}

// Two settings are in two older saves. Both stay as long as one of the last three saves by hand names them.
func TestEachNamedSaveStays(t *testing.T) {
	s := newStore(t)
	first := add(t, s, ByHand, 0, "settings of one").Current
	second := add(t, s, ByHand, 1, "settings of the other").Current
	keeps := []string{first, second}
	var list List
	for i := range 4 {
		var err error
		list, err = s.Add(read(t, s), NewSave{Kind: ByHand, At: minute(2 + i), File: source(t, fmt.Sprint("neither ", i)), Keeps: keeps}, Notes{})
		ok(t, err)
	}
	equal(t, "kept", keptPattern(list), "xxx.xx")
	whole(t, s, list)

	for i, want := range []string{"xxx..xx", "xxx...xx", "xxx......"} {
		list = add(t, s, ByHand, 9+i, fmt.Sprint("both again ", i))
		equal(t, "kept", keptPattern(list), want)
		whole(t, s, list)
	}
}

// A person goes back twice, to a save that five newer ones pushed out. The next save is built on it, and
// can be undone.
func TestTheBaseOfTheCurrentSaveStays(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "hand").Current
	old := add(t, s, Automatic, 1, "old").Current
	list, err := s.GoBack(read(t, s), old, hand, minute(2))
	ok(t, err)
	for i := range 6 {
		list = add(t, s, Automatic, 3+i, fmt.Sprint("new ", i))
	}
	_, err = s.GoBack(list, list.Current, list.Saves[1].ID, minute(9))
	is(t, err, ErrNotKept) // kept, but neither by hand nor the one that was left
	_, err = s.GoBack(list, list.Current, old, minute(9))
	ok(t, err)
	list = add(t, s, Automatic, 10, "on the old one")
	equal(t, "CanUndo", list.CanUndo(), true)
	list, err = s.Undo(list, list.Current, minute(11))
	ok(t, err)
	equal(t, "current", list.Current, old)
	whole(t, s, list)
}

// Only the list is gone. Its files are the only copies of the older saves.
func TestFilesWithoutAListAreADamagedList(t *testing.T) {
	s := newStore(t)
	add(t, s, ByHand, 0, "one")
	add(t, s, Automatic, 1, "two")
	files := snapshot(t, s.dir)
	ok(t, os.Remove(filepath.Join(s.dir, indexName)))
	_, err := s.Read()
	is(t, err, ErrDamaged)
	_, err = s.Note(emptyList(), Notes{})
	is(t, err, ErrDamaged)
	list, err := s.StartOver(NewSave{Kind: ByHand, At: minute(9), File: source(t, "new")}, Notes{})
	ok(t, err)
	equal(t, "saves", len(list.Saves), 1)
	whole(t, s, list)
	all := fmt.Sprint(snapshot(t, s.dir))
	for name, text := range files {
		if keptName.MatchString(name) && !strings.Contains(all, name+":"+text) {
			t.Errorf("%s is lost", name)
		}
	}
}

// Rule 16.
func TestSixtySaves(t *testing.T) {
	s := newStore(t)
	hand := add(t, s, ByHand, 0, "hand")
	var list List
	for i := 1; i < 60; i++ {
		list = add(t, s, Automatic, i, fmt.Sprint(i))
	}
	equal(t, "saves", len(list.Saves), 50)
	equal(t, "oldest", list.Saves[49].ID, hand.Current)
	equal(t, "second oldest", list.Saves[48].MadeAt, minute(11))
	equal(t, "revision", list.Revision, 60)
	whole(t, s, list)

	equal(t, "the save by hand", list.CanGoBack(hand.Current), true)
}

// Rule 17.
func TestStartOver(t *testing.T) {
	s := newStore(t)
	save := NewSave{Kind: ByHand, At: minute(9), File: source(t, "new")}
	if _, err := s.StartOver(save, Notes{}); err == nil {
		t.Fatal("StartOver on an empty store")
	}
	add(t, s, ByHand, 0, "one")
	add(t, s, Automatic, 1, "two")
	good := snapshot(t, s.dir)
	if _, err := s.StartOver(save, Notes{}); err == nil {
		t.Fatal("StartOver on a good list")
	}
	equal(t, "folder", snapshot(t, s.dir), good)

	put(t, filepath.Join(s.dir, indexName), "broken")
	put(t, filepath.Join(s.dir, "letter.txt"), "mine")
	damaged := snapshot(t, s.dir)
	refused := map[string]NewSave{
		"not by hand": {Kind: Automatic, At: minute(9), File: save.File},
		"broken JSON": {Kind: ByHand, At: minute(9), File: save.File, NotChecked: json.RawMessage(`{`)},
		"no file":     {Kind: ByHand, At: minute(9), File: filepath.Join(t.TempDir(), "none")},
	}
	for name, save := range refused {
		if _, err := s.StartOver(save, Notes{}); err == nil {
			t.Fatalf("StartOver with %s", name)
		}
	}
	if _, err := s.StartOver(save, Notes{LastLook: json.RawMessage(`{`)}); err == nil {
		t.Fatal("StartOver with broken notes")
	}
	equal(t, "folder", snapshot(t, s.dir), damaged)

	list, err := s.StartOver(save, Notes{LastLook: json.RawMessage(`1`)})
	ok(t, err)
	equal(t, "saves", len(list.Saves), 1)
	equal(t, "revision", list.Revision, 1)
	equal(t, "before", list.Saves[0].Before, "")
	equal(t, "Read", read(t, s), list)
	whole(t, s, list)
	after := snapshot(t, s.dir)
	equal(t, "foreign file", after["letter.txt"], "mine")
	for name, text := range damaged {
		if name == "." || name == "letter.txt" {
			continue
		}
		equal(t, "old "+name, after[filepath.Join("damaged-20310505-090920", name)], text)
	}
}

func TestNotes(t *testing.T) {
	s := newStore(t)
	notes := Notes{
		LastLook: json.RawMessage(`{"big":12345678901234567890,"text":"<a&b>","list":[1,null]}`),
		Blocked:  []Block{{Source: "winget", Ref: "Example.Paint", Since: start}},
		Seen:     []Entry{{Key: "ExampleRuntime", Publisher: "Example"}},
	}
	same := func(list List) {
		t.Helper()
		equal(t, "blocks", list.Notes.Blocked, notes.Blocked)
		equal(t, "seen entries", list.Notes.Seen, notes.Seen)
		// The bytes may change, so compare the values without rounding the number.
		value := func(raw json.RawMessage) (v any) {
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.UseNumber()
			ok(t, decoder.Decode(&v))
			return v
		}
		equal(t, "last look", value(list.Notes.LastLook), value(notes.LastLook))
	}
	list, err := s.Note(emptyList(), notes)
	ok(t, err)
	same(list)
	equal(t, "Read", read(t, s), list)

	hand := add(t, s, ByHand, 0, "one")
	list, err = s.Add(hand, NewSave{Kind: Automatic, At: minute(1), File: source(t, "two")}, notes)
	ok(t, err)
	same(list)
	noted, err := s.Note(list, Notes{})
	ok(t, err)
	equal(t, "saves", noted.Saves, list.Saves)
	equal(t, "current", noted.Current, list.Current)
	equal(t, "revision", noted.Revision, list.Revision+1)
	equal(t, "notes", noted.Notes, Notes{})

	before := snapshot(t, s.dir)
	bad := Notes{LastLook: json.RawMessage(`{`)}
	if _, err := s.Note(noted, bad); err == nil {
		t.Fatal("Note took broken JSON")
	}
	if _, err := s.Add(noted, NewSave{Kind: ByHand, At: start, File: source(t, "x")}, bad); err == nil {
		t.Fatal("Add took broken JSON")
	}
	if _, err := s.Add(noted, NewSave{Kind: ByHand, At: start, File: source(t, "x"), NotChecked: bad.LastLook}, Notes{}); err == nil {
		t.Fatal("Add took broken JSON")
	}
	equal(t, "folder", snapshot(t, s.dir), before)
}

func TestFailedWriteLeavesTheOldList(t *testing.T) {
	t.Run("no right to write", func(t *testing.T) {
		notAsRoot(t)
		s := newStore(t)
		list := add(t, s, ByHand, 0, "one")
		before := snapshot(t, s.dir)
		ok(t, os.Chmod(s.dir, 0o500))
		_, err := s.Add(list, NewSave{Kind: Automatic, At: minute(1), File: source(t, "two")}, Notes{})
		ok(t, os.Chmod(s.dir, 0o700))
		if err == nil || strings.Contains(err.Error(), s.dir) {
			t.Fatalf("error = %v", err)
		}
		equal(t, "folder", snapshot(t, s.dir), before)
	})
	t.Run("no answered file", func(t *testing.T) {
		s := newStore(t)
		list := add(t, s, ByHand, 0, "one")
		before := snapshot(t, s.dir)
		missing := filepath.Join(t.TempDir(), "none")
		for _, save := range []NewSave{
			{Kind: Update, At: minute(1), File: source(t, "two"), Answered: missing},
			{Kind: Update, At: minute(1), File: missing},
		} {
			_, err := s.Add(list, save, Notes{})
			is(t, err, os.ErrNotExist)
			if strings.Contains(err.Error(), "none") {
				t.Fatalf("the error names a path: %v", err)
			}
			equal(t, "folder", snapshot(t, s.dir), before)
		}
	})
	t.Run("list cannot be replaced", func(t *testing.T) {
		notAsRoot(t)
		s := newStore(t)
		list := add(t, s, ByHand, 0, "one")
		s.hook = func(step string) {
			if step == "before the new list" {
				ok(t, os.Chmod(s.dir, 0o500))
			}
		}
		_, err := s.Add(list, NewSave{Kind: Update, At: minute(1), File: source(t, "two")}, Notes{})
		ok(t, os.Chmod(s.dir, 0o700))
		is(t, err, os.ErrPermission)
		equal(t, "list", read(t, s), list)
		s.hook = nil
		whole(t, s, add(t, s, Update, 2, "three"))
	})
	t.Run("source changes", func(t *testing.T) {
		s := newStore(t)
		list := add(t, s, ByHand, 0, "one")
		before := snapshot(t, s.dir)
		file := source(t, "two")
		s.hook = func(step string) {
			if step == "before the copy" {
				put(t, file, "half")
			}
		}
		if _, err := s.Add(list, NewSave{Kind: Update, At: minute(1), File: file}, Notes{}); err == nil {
			t.Fatal("a save whose name has the wrong hash")
		}
		equal(t, "folder", snapshot(t, s.dir), before)
	})
}

// Nobody writes such a list, but a damaged one must not hold the program for ever.
func TestUndoInACircle(t *testing.T) {
	list := List{Current: "b", Saves: []Save{{ID: "b", Before: "a"}, {ID: "a", Before: "b"}}}
	equal(t, "CanUndo", list.CanUndo(), false)
}

func TestSwitches(t *testing.T) {
	s := newStore(t)
	have := func(want Switches) {
		t.Helper()
		got, err := s.Switches()
		ok(t, err)
		equal(t, "switches", got, want)
	}
	have(Switches{})
	on, off := true, false
	ok(t, s.SetSwitches(Switches{SaveChanges: &on, StateRoot: "/example/state"}))
	have(Switches{SaveChanges: &on, StateRoot: "/example/state"})
	equal(t, "saves", len(read(t, s).Saves), 0) // a choice alone is no damaged list
	if switches, _ := s.Switches(); !switches.On() || (Switches{SaveChanges: &off}).On() || (Switches{}).On() {
		t.Error("only a choice of on is on")
	}

	// It belongs to no save, so nothing that happens to the saves takes it away.
	for n := range 12 {
		add(t, s, ByHand, n, "a save")
	}
	put(t, s.Path(File{Name: indexName}), "damaged")
	_, err := s.StartOver(NewSave{Kind: ByHand, At: minute(20), File: source(t, "a new one")}, Notes{})
	ok(t, err)
	have(Switches{SaveChanges: &on, StateRoot: "/example/state"})

	put(t, s.Path(File{Name: switchesName}), "{") // nobody knows what they chose
	have(Switches{})
}

// Windows refuses to replace the list while another program reads it. A folder that nobody may write for
// a moment stands for that.
func TestAWriteThatIsRefusedForAMoment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder has no such mode")
	}
	refuseFor := func(t *testing.T, s *Store, meanwhile func()) {
		t.Helper()
		ok(t, os.Chmod(s.dir, 0o500))
		restoredMode := make(chan error, 1)
		time.AfterFunc(100*time.Millisecond, func() {
			meanwhile()
			restoredMode <- os.Chmod(s.dir, 0o700)
		})
		t.Cleanup(func() { ok(t, <-restoredMode) })
	}
	first := func(t *testing.T) (*Store, List) {
		s := newStore(t)
		return s, add(t, s, ByHand, 1, "one")
	}
	t.Run("the list", func(t *testing.T) {
		s, list := first(t)
		s.hook = func(step string) {
			if step == "before the new list" {
				refuseFor(t, s, func() {})
			}
		}
		_, err := s.Add(list, NewSave{Kind: Update, At: minute(2), File: source(t, "two")}, Notes{})
		ok(t, err)
		equal(t, "saves", len(read(t, s).Saves), 2)
	})
	t.Run("another run was faster", func(t *testing.T) {
		s, list := first(t)
		faster := list
		faster.Revision += 7
		text, err := json.Marshal(faster)
		ok(t, err)
		path := filepath.Join(s.dir, indexName)
		old, err := os.ReadFile(path)
		ok(t, err)
		// One write over the old list, because nobody may read a half one. Spaces cover the rest of it.
		text = append(text, strings.Repeat(" ", max(0, len(old)-len(text)))...)
		s.hook = func(step string) {
			if step == "before the new list" {
				refuseFor(t, s, func() {
					if file, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
						_, _ = file.Write(text)
						_ = file.Close()
					}
				})
			}
		}
		_, err = s.Note(list, Notes{})
		is(t, err, ErrChanged)
		equal(t, "the list", read(t, s), faster)
	})
	t.Run("the switches", func(t *testing.T) {
		s, _ := first(t)
		on := true
		ok(t, s.prepare())
		refuseFor(t, s, func() {})
		data := Switches{SaveChanges: &on}
		ok(t, s.SetSwitches(data))
		switches, err := s.Switches()
		ok(t, err)
		equal(t, "the switches", switches, data)
	})
}
