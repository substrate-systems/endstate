// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// An open file keeps its identity, and says where it lies now.
func TestAnOpenFileSaysWhichOneItIs(t *testing.T) {
	base, err := PlaceOf(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, other := filepath.Join(base, "first"), filepath.Join(base, "other")
	for _, path := range []string{first, other} {
		if err := os.WriteFile(path, []byte("same"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := OpenToRead(first)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if place, err := RealPath(file); err != nil || place != first {
		t.Errorf("place = %q, %v, want %q", place, err, first)
	}
	id, names, err := Identity(file)
	if err != nil || names != 1 {
		t.Fatalf("identity %v, %d names, %v", id, names, err)
	}
	if again, err := IdentityOf(first); err != nil || again != id {
		t.Errorf("by its path the file is %v, %v, want %v", again, err, id)
	}
	if second, err := IdentityOf(other); err != nil || second == id {
		t.Errorf("another file with the same content is %v, %v too", second, err)
	}
	if _, err := IdentityOf(filepath.Join(base, "nothing")); !os.IsNotExist(err) {
		t.Errorf("nothing: %v", err)
	}

	linked := filepath.Join(base, "linked")
	if err := os.Link(first, linked); err != nil {
		t.Skipf("no second name here: %v", err)
	}
	if again, err := IdentityOf(linked); err != nil || again != id {
		t.Errorf("under its second name the file is %v, %v, want %v", again, err, id)
	}
	if _, names, err := Identity(file); err != nil || names != 2 {
		t.Errorf("%d names, %v, want 2", names, err)
	}
}

func TestPlaceOfALink(t *testing.T) {
	base, err := PlaceOf(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "folder", "file")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink("folder", link); err != nil {
		t.Skipf("this account cannot make a link: %v", err)
	}
	if place, err := PlaceOf(filepath.Join(link, "file")); err != nil || place != file {
		t.Errorf("place = %q, %v, want %q", place, err, file)
	}
	if _, err := PlaceOf(filepath.Join(link, "nothing")); err == nil {
		t.Error("a name that leads to nothing has a place")
	}
}

// However late a failure comes, all work before it in the order is done, so the first failure by index is
// the one that a plain loop meets. After it the work ends soon, and never more than limit run at once.
func TestSideBySideDoesAllBeforeTheFirstFailure(t *testing.T) {
	for _, limit := range []int{0, 1, 3, 8, 500} {
		const n, failing = 400, 20
		var done [n]atomic.Bool
		var running, most atomic.Int32
		SideBySide(limit, n, func(i int) bool {
			now := running.Add(1)
			defer running.Add(-1)
			for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
			}
			if i < failing && i%7 == 0 {
				time.Sleep(5 * time.Millisecond)
			}
			done[i].Store(true)
			return i != failing && i != failing+1
		})
		if most.Load() > int32(max(limit, 1)) {
			t.Errorf("limit %d: %d ran at once", limit, most.Load())
		}
		count := 0
		for i := range done {
			if done[i].Load() {
				count++
			} else if i <= failing {
				t.Errorf("limit %d: %d was not done, and %d failed", limit, i, failing)
			}
		}
		if limit <= 1 && count != failing+1 {
			t.Errorf("limit %d: %d done, want %d", limit, count, failing+1)
		}
	}
	SideBySide(8, 0, func(int) bool { t.Error("work without anything to do"); return true })
}
