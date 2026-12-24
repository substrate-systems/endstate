// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// The work on a password needs 256 MiB here, and the process may take 64 MiB more than it has.
func TestARunWithoutEnoughMemoryLeavesNoFile(t *testing.T) {
	if out := os.Getenv("LOCKEDSAVE_OUT"); out != "" {
		stat, err := os.ReadFile("/proc/self/statm")
		if err != nil {
			t.Fatal(err)
		}
		pages, err := strconv.ParseUint(strings.Fields(string(stat))[0], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		limit := pages*uint64(os.Getpagesize()) + 64<<20
		if err := unix.Setrlimit(unix.RLIMIT_AS, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
			t.Fatal(err)
		}
		from := os.Getenv("LOCKEDSAVE_FROM")
		if os.Getenv("LOCKEDSAVE_KIND") == "lock" {
			t.Fatal(Lock(from, out, password))
		}
		t.Fatal(Unlock(from, out, password, anySave))
	}
	plain := filepath.Join(t.TempDir(), "a.endstate")
	write(t, plain, []byte("content"))
	for kind, from := range map[string]string{"lock": plain, "unlock": filepath.Join("testdata", "rage-0.13.0.age")} {
		folder := t.TempDir()
		output, err := child(t, "LOCKEDSAVE_KIND="+kind, "LOCKEDSAVE_FROM="+from, "LOCKEDSAVE_OUT="+filepath.Join(folder, "out.endstate"))
		if err == nil || !bytes.Contains(output, []byte("out of memory")) || !bytes.Contains(output, []byte("scrypt.Key(")) {
			t.Errorf("%s: %v\n%.600s", kind, err, output)
		}
		if left := names(t, folder); len(left) != 0 {
			t.Errorf("%s left %v", kind, left)
		}
	}
}
