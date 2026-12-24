// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package saves

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const stopped = 42

// A child process does one write and exits at a named step, as a power cut would stop it.
func TestMain(m *testing.M) {
	if os.Getenv("SAVES_TEST_CHILD") == "" {
		os.Exit(m.Run())
	}
	if err := childWrite(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	os.Exit(0)
}

func childWrite() error {
	s := New(os.Getenv("SAVES_TEST_DIR"))
	stop := os.Getenv("SAVES_TEST_STEP")
	s.hook = func(step string) {
		if step == stop {
			// A stop inside an atomic write leaves its temporary file.
			_ = os.WriteFile(filepath.Join(s.dir, temporaryPrefix+"77"), []byte("half"), 0o600)
			os.Exit(stopped)
		}
	}
	save := NewSave{Kind: Update, At: minute(1), File: os.Getenv("SAVES_TEST_FILE")}
	switch os.Getenv("SAVES_TEST_CHILD") {
	case "over":
		save.Kind = ByHand
		_, err := s.StartOver(save, Notes{})
		return err
	case "first":
		save.Kind = ByHand
	case "add two":
		save.At = minute(20)
		save.Answered = save.File + ".answered"
	}
	list, err := s.Read()
	if err != nil {
		return err
	}
	_, err = s.Add(list, save, Notes{})
	return err
}

func child(t *testing.T, dir, what, step, file string, want int) {
	t.Helper()
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(),
		"SAVES_TEST_CHILD="+what, "SAVES_TEST_DIR="+dir, "SAVES_TEST_STEP="+step, "SAVES_TEST_FILE="+file,
		"GORACE=atexit_sleep_ms=0") // the race detector waits a second at each exit otherwise
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	if got := command.ProcessState.ExitCode(); got != want {
		t.Fatalf("child exit = %d, want %d: %s", got, want, output)
	}
}

func TestStopDuringAdd(t *testing.T) {
	for _, test := range []struct {
		step string
		new  bool
	}{
		{"before the copy", false},
		{"after the first copy", false},
		{"after the second copy", false},
		{"before the new list", false},
		{"after the new list", true},
		{"after a deletion", true},
	} {
		t.Run(test.step, func(t *testing.T) {
			s := newStore(t)
			add(t, s, ByHand, 0, "hand")
			for i := 1; i <= 5; i++ {
				old, err := s.Add(read(t, s), NewSave{
					Kind: Update, At: minute(i), File: source(t, fmt.Sprint(i)), Answered: source(t, fmt.Sprint("answered", i)),
				}, Notes{})
				ok(t, err)
				whole(t, s, old)
			}
			old := read(t, s)
			file := source(t, "new")
			put(t, file+".answered", "new answered")
			child(t, s.dir, "add two", test.step, file, stopped)

			fresh := New(s.dir)
			list := read(t, fresh)
			if test.new {
				equal(t, "revision", list.Revision, old.Revision+1)
				equal(t, "file", list.Saves[0].File.SHA256, sha("new"))
				equal(t, "answered", list.Saves[0].Answered.SHA256, sha("new answered"))
			} else {
				equal(t, "list", list, old)
			}
			filesAreRight(t, fresh, list)
			whole(t, fresh, add(t, fresh, Automatic, 30, "next"))
		})
	}
}

// A stop during the very first save is no damage: nothing is lost.
func TestStopDuringTheFirstSave(t *testing.T) {
	for _, step := range []string{"after the first list", "before the copy", "after the first copy", "before the new list", "after the new list"} {
		t.Run(step, func(t *testing.T) {
			s := newStore(t)
			file := source(t, "new")
			child(t, s.dir, "first", step, file, stopped)
			list := read(t, s)
			equal(t, "saves", len(list.Saves), map[bool]int{true: 1}[step == "after the new list"])
			if len(list.Saves) == 0 {
				list, err := s.Note(list, Notes{}) // deletes what is left over
				ok(t, err)
				whole(t, s, list)
				whole(t, s, add(t, s, ByHand, 2, "new"))
			}
		})
	}
}

func filesAreRight(t *testing.T, s *Store, list List) {
	t.Helper()
	for _, save := range list.Saves {
		if save.File != nil {
			ok(t, s.verify(save))
		}
	}
}

func TestStopDuringStartOver(t *testing.T) {
	for _, test := range []struct {
		step string
		new  bool
	}{
		{"after the damaged folder", false},
		{"after a move", false},
		{"after the damaged list", false},
		{"before the copy", false},
		{"after the first copy", false},
		{"before the new list", false},
		{"after the new list", true},
		{"after a deletion", true},
	} {
		// With "one" the new save gets the name of an old file, which must not be written over.
		for _, text := range []string{"new", "one"} {
			t.Run(test.step+", "+text, func(t *testing.T) {
				s := newStore(t)
				add(t, s, ByHand, 1, "one")
				add(t, s, Automatic, 2, "two")
				for name := range read(t, s).fileNames() {
					put(t, filepath.Join(s.dir, name), "old "+name)
				}
				put(t, filepath.Join(s.dir, indexName), "broken")
				old := snapshot(t, s.dir)
				file := source(t, text)
				put(t, filepath.Join(s.dir, temporaryPrefix+"1"), "half") // so that there is something to delete
				child(t, s.dir, "over", test.step, file, stopped)

				fresh := New(s.dir)
				if !test.new {
					_, err := fresh.Read()
					is(t, err, ErrDamaged)
					_, err = fresh.StartOver(NewSave{Kind: ByHand, At: minute(1), File: file}, Notes{})
					ok(t, err)
				}
				list := read(t, fresh)
				equal(t, "saves", len(list.Saves), 1)
				equal(t, "file", list.Saves[0].File.SHA256, sha(text))
				filesAreRight(t, fresh, list)
				whole(t, fresh, add(t, fresh, Automatic, 30, "next"))

				var aside []string
				for name, text := range snapshot(t, s.dir) {
					if strings.HasPrefix(name, "damaged-") {
						aside = append(aside, text)
					}
				}
				for name, text := range old {
					if text != "folder" && !strings.Contains(strings.Join(aside, "\n"), text) {
						t.Errorf("%s is lost", name)
					}
				}
			})
		}
	}
}
