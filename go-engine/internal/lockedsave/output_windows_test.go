// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestOnlyThePersonReadsTheUnlockedFile(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	open, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	everybody, _, err := open.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, everybody, nil); err != nil {
		t.Fatal(err)
	}
	rights := func(path string) string {
		descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return descriptor.String()
	}
	write(t, filepath.Join(folder, "ordinary"), nil)
	if control := rights(filepath.Join(folder, "ordinary")); !strings.Contains(control, ";WD)") {
		t.Fatalf("the folder gives everybody no rights, so this test shows nothing: %s", control)
	}

	out := filepath.Join(folder, "out.endstate")
	if err := Unlock(locked, out, password, anySave, nil); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	got := rights(out)
	person := strings.Contains(got, user.User.Sid.String()) || strings.Contains(got, ";LA)") // a short form for one account
	if !strings.HasPrefix(got, "D:P") || strings.Count(got, "(") != 3 || !strings.Contains(got, ";SY)") || !strings.Contains(got, ";BA)") || !person {
		t.Errorf("the rights are %s", got)
	}
}

// Such a place is refused before the person types a password, and nothing stays. A locked copy can go there.
func TestADiskWithoutRights(t *testing.T) { onEachDisk(t, aDiskWithoutRights) }

func aDiskWithoutRights(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	t.Cleanup(func() { diskKeeps = keepsRights })
	diskKeeps = func(windows.Handle) error { return errDisk }
	out := filepath.Join(folder, "out.endstate")
	for _, err := range []error{CanUnlock(locked, out), Unlock(locked, out, password, anySave, nil)} {
		if !errors.Is(err, ErrNotPrivate) || len(names(t, folder)) != 0 {
			t.Errorf("%v, left %v", err, names(t, folder))
		}
	}
	plain := filepath.Join(filepath.Dir(locked), "a.endstate")
	if err := lock(plain, out, password, lowCost, anySave); err != nil {
		t.Errorf("lock: %v", err)
	}
}

func TestALongPath(t *testing.T) {
	folder := filepath.Join(t.TempDir(), strings.Repeat("a", 120), strings.Repeat("b", 120))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(folder, "out.endstate")
	if err := Unlock(lockedFile(t, []byte("content")), out, password, anySave, nil); err != nil || string(read(t, out)) != "content" {
		t.Error(err)
	}
}

// A command with more than one file keeps its folder in the same way, and a folder of another account is refused.
func TestKeepFolderAndOwners(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for sid, want := range map[string]bool{user.User.Sid.String(): true, "S-1-5-18": true, "S-1-5-32-544": true, "S-1-5-32-545": false, "S-1-5-21-1-2-3-1001": false} {
		owner, err := windows.StringToSid(sid)
		if err != nil {
			t.Fatal(err)
		}
		if got := mayOwn(owner, user.User.Sid); got != want {
			t.Errorf("%s may own the folder: %v", sid, got)
		}
	}
	for _, made := range []bool{false, true} {
		folder := t.TempDir()
		rights := func() string {
			descriptor, err := windows.GetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
			if err != nil {
				t.Fatal(err)
			}
			_, list, _ := strings.Cut(descriptor.String(), "D:") // some answers also have the owner
			return strings.TrimPrefix(list, "AI")                // which says only how the list was made
		}
		before := rights()
		undo, err := KeepFolder(folder, made)
		if err != nil {
			t.Fatal(err)
		}
		if kept := rights(); kept == before {
			t.Fatalf("the rights are as before, so this test shows nothing: %s", kept)
		}
		inside := filepath.Join(folder, "file")
		write(t, inside, nil)
		for _, path := range []string{folder, inside} {
			descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
			if err != nil {
				t.Fatal(err)
			}
			if got := descriptor.String(); strings.Count(got, "(") != 3 || !strings.Contains(got, ";SY)") || !strings.Contains(got, ";BA)") {
				t.Errorf("the rights of %s are %s", path, got)
			}
		}
		if undo(); !made && rights() != before {
			t.Errorf("the rights were %s, and are %s", before, rights())
		}
	}
}
