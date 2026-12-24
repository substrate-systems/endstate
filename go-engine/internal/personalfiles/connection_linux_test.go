// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheNumberOfAConnection(t *testing.T) {
	sys, boot := t.TempDir(), filepath.Join(t.TempDir(), "boot_id")
	disk := filepath.Join(sys, "devices", "usb1", "sdb")
	write := func(path, content string) {
		t.Helper()
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write(boot, "00000000-0000-4000-8000-000000000001\n")
	write(filepath.Join(disk, "diskseq"), "7\n")
	write(filepath.Join(disk, "sdb1", "partition"), "1\n")
	must(t, os.MkdirAll(filepath.Join(sys, "dev", "block"), 0o755))
	must(t, os.Symlink("../../devices/usb1/sdb", filepath.Join(sys, "dev", "block", "8:16")))
	must(t, os.Symlink("../../devices/usb1/sdb/sdb1", filepath.Join(sys, "dev", "block", "8:17")))

	first := connectionIn(sys, boot, 8, 17)
	if first == "" || first != connectionIn(sys, boot, 8, 16) {
		t.Fatalf("the partition gives %q, the disk %q", first, connectionIn(sys, boot, 8, 16))
	}
	write(filepath.Join(disk, "diskseq"), "8\n")
	second := connectionIn(sys, boot, 8, 17)
	write(boot, "00000000-0000-4000-8000-000000000002\n")
	write(filepath.Join(disk, "diskseq"), "7\n")
	third := connectionIn(sys, boot, 8, 17)
	if first == second || first == third || second == third || second == "" || third == "" {
		t.Errorf("first %q, connected again %q, after a start %q", first, second, third)
	}
	// Whatever is not certain gives no number at all.
	if got := connectionIn(sys, boot, 0, 44); got != "" {
		t.Errorf("a file system without a disk = %q", got)
	}
	must(t, os.Remove(filepath.Join(disk, "diskseq")))
	if got := connectionIn(sys, boot, 8, 17); got != "" {
		t.Errorf("a system without the number = %q", got)
	}
	write(filepath.Join(disk, "diskseq"), "7\n")
	must(t, os.Remove(boot))
	if got := connectionIn(sys, boot, 8, 17); got != "" {
		t.Errorf("without the number of the start = %q", got)
	}
}
