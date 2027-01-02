// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// A sequence is a random life of two computers and a disk. After each step of the engine it
// compares everything with what must hold, also when the step was killed in its middle.
type sequence struct {
	w       *world
	random  *rand.Rand
	count   int
	written map[string]bool // every content that somebody wrote as a whole
	log     []string
	// sabotage plays a broken engine at a step.
	sabotage func(s *sequence, step, path string)
	outside  map[string]string
	brought  map[string]string // what the newest restores put on the new computer
	undone   int
}

func (s *sequence) content() string {
	s.count++
	content := fmt.Sprintf("content %d %s", s.count, strings.Repeat("x", s.random.IntN(40)))
	s.written[content] = true
	return content
}

var sequencePaths = []string{"Documents/a.txt", "Documents/b.txt", "Documents/sub/a.txt", "Documents/sub/deep/c.txt", "Pictures/a.jpg", "Pictures/2019/a.jpg",
	"Pictures/2020/a.jpg", "Videos/Film.mp4", "Documents/Letter (old computer).txt", "Documents/Letter.txt"}

func (s *sequence) path() string { return sequencePaths[s.random.IntN(len(sequencePaths))] }

func (s *sequence) edit(c *Computer) string {
	path := s.path()
	full := filepath.Join(c.Home, filepath.FromSlash(path))
	if s.random.IntN(6) == 0 {
		_ = os.Remove(full)
		return "delete " + path
	}
	s.w.write(c, path, s.content())
	return "write " + path
}

// damage changes the disk behind the back of the engine.
func (s *sequence) damage() string {
	var files []string
	for path := range tree(s.w.t, s.w.disk) {
		files = append(files, path)
	}
	if len(files) == 0 {
		return "no damage"
	}
	slices.Sort(files)
	path := files[s.random.IntN(len(files))]
	full := filepath.Join(s.w.disk, path)
	data, _ := os.ReadFile(full)
	if len(data) == 0 {
		return "no damage"
	}
	if s.random.IntN(2) == 0 {
		data = data[:s.random.IntN(len(data))]
	} else {
		data[s.random.IntN(len(data))] ^= 1 << s.random.IntN(8)
	}
	_ = os.WriteFile(full, data, 0o644)
	return "damage " + path
}

// hostile puts entries into the newest list that lead out of the folders.
func (s *sequence) hostile() string {
	folder := s.w.folder()
	numbers, err := listNumbers(folder)
	if err != nil || len(numbers) == 0 {
		return "nothing to attack"
	}
	list, err := continueLines(filepath.Join(folder, listName(numbers[len(numbers)-1])))
	if err != nil {
		return "nothing to attack"
	}
	defer list.file.Close()
	content := s.content()
	writeFile(s.w.t, filepath.Join(folder, filesFolder, "Documents", "evil.txt"), content)
	for _, path := range []string{"../../evil", "Documents/../../../evil", "/evil", "Documents/./evil", `Other folders/../evil`, "Elsewhere/evil"} {
		v := version{stored: "Documents/evil.txt", size: int64(len(content)), modified: testTime, sha256: sumOf(content)}
		_ = list.add(v.record(path, resultCopied))
	}
	return "attack"
}

// mostly gives the files outside of the folders that a step may change.
func (s *sequence) elsewhere() map[string]string {
	files := map[string]string{}
	for path, content := range tree(s.w.t, s.w.root) {
		if !strings.HasPrefix(path, "old/") && !strings.HasPrefix(path, "new/") && !strings.HasPrefix(path, "media/Backup/") {
			files[path] = content
		}
	}
	return files
}

func (s *sequence) guarded(what string, kill bool, fn func()) {
	at := 1 << 30
	if kill {
		at = 1 + s.random.IntN(40)
	}
	count := 0
	stop := checkpoint.Observe(func(step, path string) {
		if s.sabotage != nil {
			s.sabotage(s, step, path)
		}
		if count++; count == at {
			panic(killed{step})
		}
	})
	defer stop()
	defer func() {
		if r := recover(); r != nil {
			if k, ok := r.(killed); ok {
				what += " killed at " + k.step
			} else {
				panic(r)
			}
		}
		s.log = append(s.log, what)
	}()
	fn()
}

var errBroken = errors.New("broken")

func broken(format string, values ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errBroken}, values...)...)
}

func (s *sequence) step() error {
	w := s.w
	kill := s.random.IntN(3) == 0
	oldBefore, newBefore := tree(w.t, w.old.Home), tree(w.t, w.new.Home)
	switch action := s.random.IntN(12); {
	case action < 3:
		s.log = append(s.log, "old: "+s.edit(w.old))
		return nil
	case action == 3:
		s.log = append(s.log, "new: "+s.edit(w.new))
		return nil
	case action == 4:
		s.log = append(s.log, s.damage())
		return nil
	case action == 5:
		s.log = append(s.log, s.hostile())
		return nil
	case action < 9:
		var result *CopyResult
		options := CopyOptions{Disk: w.disk}
		if s.random.IntN(3) == 0 {
			options.Places = []string{"pictures"}
		}
		s.guarded("copy", kill, func() { result, _ = w.old.Copy(context.Background(), options) })
		if result != nil && result.State == StateComplete {
			if err := s.copyIsComplete(result, oldBefore, options.Places != nil); err != nil {
				return err
			}
		}
	case action < 11:
		folders, _ := copyFolders(filepath.Join(w.disk, diskFolder))
		if len(folders) == 0 {
			return nil
		}
		from := folders[s.random.IntN(len(folders))]
		var result *RestoreResult
		s.guarded("restore", kill, func() { result, _ = w.new.Restore(context.Background(), RestoreOptions{From: from}) })
		after := tree(w.t, w.new.Home)
		for path, content := range newBefore {
			if !strings.Contains(path, incomingFolder) && after[path] != content {
				return broken("the new computer: %q was %q and is %q", path, content, after[path])
			}
		}
		for path, content := range after {
			if _, there := newBefore[path]; !there && !strings.Contains(path, incomingFolder) {
				s.brought[path] = content
			}
		}
		if result != nil && result.State == StateComplete {
			if err := s.restoreIsComplete(result, from, after); err != nil {
				return err
			}
		}
	default:
		s.guarded("undo", kill, func() { _, _ = w.new.Undo(context.Background(), UndoOptions{}) })
		if err := s.undoTookOnlyItsOwn(newBefore, tree(w.t, w.new.Home)); err != nil {
			return err
		}
	}
	if now := tree(w.t, w.old.Home); !maps.Equal(now, oldBefore) {
		return broken("the old computer changed")
	}
	for path, content := range tree(w.t, w.new.Home) {
		if !strings.Contains(path, incomingFolder) && !s.written[content] {
			return broken("the new computer has %q with %q, which nobody wrote", path, content)
		}
		if strings.Contains(path, "evil") {
			return broken("the attack made %q", path)
		}
	}
	if now := s.elsewhere(); !maps.Equal(now, s.outside) {
		return broken("something changed outside: %v", now)
	}
	return nil
}

// copyIsComplete reads the list like the new computer does.
func (s *sequence) copyIsComplete(result *CopyResult, original map[string]string, pictures bool) error {
	x, err := readCopy(context.Background(), result.Path, nil)
	if err != nil {
		return broken("a complete copy cannot be read: %v", err)
	}
	for path, content := range original {
		if pictures && !strings.HasPrefix(path, "Pictures/") {
			continue
		}
		versions := x.files[path]
		if len(versions) == 0 {
			return broken("%q is not in the list of a complete copy", path)
		}
		data, err := os.ReadFile(filepath.Join(result.Path, filesFolder, filepath.FromSlash(versions[0].stored)))
		if err != nil || string(data) != content {
			return broken("a complete copy holds %q with %q, not %q", path, data, content)
		}
	}
	return nil
}

func (s *sequence) restoreIsComplete(result *RestoreResult, from string, after map[string]string) error {
	x, err := readCopy(context.Background(), from, nil)
	if err != nil {
		return broken("%v", err)
	}
	for path, versions := range x.files {
		found := false
		for try := range maxTries {
			name := nameHere(filepath.Base(path), try)
			if content, ok := after[filepath.ToSlash(filepath.Join(filepath.Dir(path), name))]; !ok {
				break
			} else if sumOf(content) == versions[0].sha256 {
				found = true
				break
			}
		}
		if !found {
			return broken("a complete restore did not bring %q", path)
		}
	}
	return nil
}

const takenBack = "Endstate taken back"

func (s *sequence) undoTookOnlyItsOwn(before, after map[string]string) error {
	lost := map[string]int{}
	for path, content := range before {
		if after[path] == content {
			continue
		}
		if _, still := after[path]; still {
			return broken("undo changed %q", path)
		}
		if strings.Contains(path, incomingFolder) {
			continue
		}
		if own, ok := s.brought[path]; !ok || own != content {
			return broken("undo took %q with %q, which no restore brought", path, content)
		}
		lost[content]++
	}
	for path, content := range after {
		if _, there := before[path]; !there {
			if !strings.HasPrefix(path, takenBack) {
				return broken("undo made %q", path)
			}
			lost[content]--
		}
	}
	for content, n := range lost {
		if n > 0 {
			return broken("undo lost %q", content)
		}
	}
	return nil
}

func newSequence(t *testing.T, seed uint64) *sequence {
	s := &sequence{w: newWorld(t), random: rand.New(rand.NewPCG(seed, 7)), written: map[string]bool{}, brought: map[string]string{}}
	writeFile(t, filepath.Join(s.w.root, "system", "file"), "of the system")
	writeFile(t, filepath.Join(s.w.root, "media", "other"), "of another disk")
	s.outside = s.elsewhere()
	for range 6 {
		s.edit(s.w.old)
	}
	for range 2 {
		s.edit(s.w.new)
	}
	return s
}

func (s *sequence) run(steps int) error {
	for range steps {
		if err := s.step(); err != nil {
			return fmt.Errorf("%w\nafter: %s", err, strings.Join(s.log, "; "))
		}
	}
	return nil
}

func TestRandomSequences(t *testing.T) {
	seeds, steps := 60, 40
	if runtime.GOOS == "windows" {
		seeds = 30 // files are slow there
	}
	if testing.Short() {
		seeds = 10
	}
	seen := map[string]int{}
	for seed := range uint64(seeds) {
		s := newSequence(t, seed)
		if err := s.run(steps); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		for _, line := range s.log {
			seen[strings.Join(strings.Fields(line)[:1], "")]++
			if strings.Contains(line, "killed") {
				seen["killed "+strings.Fields(line)[0]]++
			}
		}
	}
	for _, action := range []string{"copy", "restore", "undo", "damage", "attack", "killed copy", "killed restore", "killed undo"} {
		if seen[action] < 5 && !testing.Short() {
			t.Errorf("only %d times %q", seen[action], action)
		}
	}
}

// Each break plays an engine with one fault. The sequences must notice every one of them,
// otherwise they prove nothing.
func TestTheSequencesNoticeEachBreak(t *testing.T) {
	for name, sabotage := range map[string]func(s *sequence, step, path string){
		"an original changes": func(s *sequence, step, _ string) {
			if step == "copied" {
				s.w.write(s.w.old, "Documents/a.txt", s.content())
			}
		},
		"an original is deleted": func(s *sequence, step, _ string) {
			if step == "named" {
				_ = os.RemoveAll(filepath.Join(s.w.old.Home, "Documents"))
			}
		},
		"a file on the new computer is replaced": func(s *sequence, step, _ string) {
			if step == "planned" {
				for path := range tree(s.w.t, s.w.new.Home) {
					if !strings.Contains(path, incomingFolder) {
						writeFile(s.w.t, filepath.Join(s.w.new.Home, path), s.content())
						return
					}
				}
			}
		},
		"a cut-off file has a real name": func(s *sequence, step, path string) {
			if step == "arrival-started" {
				writeFile(s.w.t, filepath.Join(s.w.new.Home, "Videos", "cut.mp4"), "cut of")
			}
		},
		"done is said without a check": func(s *sequence, step, path string) {
			if step == "checked" {
				_ = os.WriteFile(path, []byte("damaged after the look"), 0o644)
			}
		},
		"undo takes a file of the person": func(s *sequence, step, _ string) {
			if step == "undo-compared" {
				for path := range tree(s.w.t, s.w.new.Home) {
					if _, brought := s.brought[path]; !brought && !strings.Contains(path, "ndstate") {
						_ = os.Remove(filepath.Join(s.w.new.Home, path))
					}
				}
			}
		},
		"something is written outside": func(s *sequence, step, _ string) {
			if step == "arrived" {
				writeFile(s.w.t, filepath.Join(s.w.root, "evil"), "evil")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			for seed := range uint64(60) {
				s := newSequence(t, seed)
				s.sabotage = sabotage
				if err := s.run(40); errors.Is(err, errBroken) {
					return
				}
			}
			t.Error("no sequence noticed it")
		})
	}
}
