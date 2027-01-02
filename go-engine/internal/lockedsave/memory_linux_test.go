// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !race

// The race detector takes far more memory for itself than these limits leave.

package lockedsave

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

// decomposed is password as macOS can write it.
const decomposed = "Vier Wo\u0308rter ohne Bezug"

// The work on a password needs 256 MiB here, and lock does it twice.
func TestARunWithoutEnoughMemoryLeavesNoFile(t *testing.T) {
	if out := os.Getenv("LOCKEDSAVE_OUT"); out != "" {
		more, err := strconv.ParseUint(os.Getenv("LOCKEDSAVE_MORE"), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		stat, err := os.ReadFile("/proc/self/statm")
		if err != nil {
			t.Fatal(err)
		}
		pages, err := strconv.ParseUint(strings.Fields(string(stat))[0], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		limit := pages*uint64(os.Getpagesize()) + more<<20
		if err := unix.Setrlimit(unix.RLIMIT_AS, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
			t.Fatal(err)
		}
		from := os.Getenv("LOCKEDSAVE_FROM")
		switch os.Getenv("LOCKEDSAVE_KIND") {
		case "lock":
			err = Lock(from, out, password, anySave)
		case "unlock":
			err = Unlock(from, out, password, anySave, nil)
		case "unlock as typed":
			err = Unlock(from, out, decomposed, anySave, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	plain := filepath.Join(t.TempDir(), "a.endstate")
	write(t, plain, []byte("content"))
	// 192 MiB are not enough for one work, and leave room for the 64 MiB that Go takes at once for
	// anything small. Else the run can end before the work.
	for kind, from := range map[string]string{"lock": plain, "unlock": filepath.Join("testdata", "rage-0.13.0.age")} {
		folder := t.TempDir()
		output, err := child(t, "LOCKEDSAVE_MORE=192", "LOCKEDSAVE_KIND="+kind, "LOCKEDSAVE_FROM="+from, "LOCKEDSAVE_OUT="+filepath.Join(folder, "out.endstate"))
		if err == nil || !bytes.Contains(output, []byte("out of memory")) || !bytes.Contains(output, []byte("scrypt.Key(")) {
			t.Errorf("%s: %v\n%.600s", kind, err, output)
		}
		if left := names(t, folder); len(left) != 0 {
			t.Errorf("%s left %v", kind, left)
		}
	}

	// Memory for one work is enough for both: lock opens its own file, and unlock tries two forms of a letter.
	typed := filepath.Join(t.TempDir(), "typed.age")
	var file bytes.Buffer
	recipient, err := age.NewScryptRecipient(decomposed)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := age.Encrypt(&file, recipient)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("content")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, typed, file.Bytes())
	for kind, from := range map[string]string{"lock": plain, "unlock as typed": typed} {
		out := filepath.Join(t.TempDir(), "out.endstate")
		if output, err := child(t, "LOCKEDSAVE_MORE=448", "LOCKEDSAVE_KIND="+kind, "LOCKEDSAVE_FROM="+from, "LOCKEDSAVE_OUT="+out); err != nil {
			t.Errorf("%s with memory for one work: %v\n%.600s", kind, err, output)
		}
	}
}

// A limit of zero is no answer where the system hands the copy of the memory to another program.
func TestTheMemoryIsNotCopied(t *testing.T) {
	Watch()
	if may, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0); err != nil || may != 0 {
		t.Errorf("%d, %v", may, err)
	}
}
