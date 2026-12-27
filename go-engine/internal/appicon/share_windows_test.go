// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// share is a network path on this computer that tells when it is contacted: the
// share "pipe" of every Windows computer, with a pipe of the test in it. To
// open the pipe, Windows must go to the network client first.
type share struct {
	name    string
	waiting windows.Overlapped // Windows writes to it until the wait is over
}

const shareFolder = `\\127.0.0.1\pipe`

func newShare(t *testing.T) *share {
	t.Helper()
	name := "endstate-icon-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + ".ico"
	pipe, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(`\\.\pipe\`+name),
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED, windows.PIPE_TYPE_BYTE, 1, 512, 512, 0, nil)
	if err != nil {
		t.Fatalf("make a pipe: %v", err)
	}
	t.Cleanup(func() { windows.CloseHandle(pipe) })
	contacted, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(contacted) })
	s := &share{name: name, waiting: windows.Overlapped{HEvent: contacted}}
	if err := windows.ConnectNamedPipe(pipe, &s.waiting); !errors.Is(err, windows.ERROR_IO_PENDING) {
		t.Fatalf("wait at the pipe: %v", err)
	}
	t.Cleanup(func() {
		windows.CancelIoEx(pipe, &s.waiting)
		var n uint32
		windows.GetOverlappedResult(pipe, &s.waiting, &n, true)
	})
	return s
}

func (s *share) wasContacted(t *testing.T, wait time.Duration) bool {
	t.Helper()
	event, err := windows.WaitForSingleObject(s.waiting.HEvent, uint32(wait.Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	return event == windows.WAIT_OBJECT_0
}

// letterFor stands a free drive letter for target until the test ends.
func letterFor(t *testing.T, target string) string {
	t.Helper()
	const rawTarget, remove, exact = 0x1, 0x2, 0x4
	for letter := 'Z'; letter > 'C'; letter-- {
		drive := string(letter) + ":"
		var found [windows.MAX_PATH]uint16
		if _, err := windows.QueryDosDevice(windows.StringToUTF16Ptr(drive), &found[0], windows.MAX_PATH); err == nil {
			continue
		}
		name, value := windows.StringToUTF16Ptr(drive), windows.StringToUTF16Ptr(target)
		if err := windows.DefineDosDevice(rawTarget, name, value); err != nil {
			t.Fatalf("stand %s for %s: %v", drive, target, err)
		}
		t.Cleanup(func() { windows.DefineDosDevice(rawTarget|remove|exact, name, value) })
		return drive
	}
	t.Fatal("no free drive letter")
	return ""
}

// Each path leads to the share. The icon must be refused before the share hears
// of it, and an ordinary open must reach the share, or the test proves nothing.
func TestFromDisplayIconNeverContactsAShare(t *testing.T) {
	for name, path := range map[string]func(t *testing.T, s *share) string{
		"network path": func(_ *testing.T, s *share) string { return shareFolder + `\` + s.name },
		"device path":  func(_ *testing.T, s *share) string { return `\\?\UNC\127.0.0.1\pipe\` + s.name },
		"mapped drive": func(t *testing.T, s *share) string {
			return letterFor(t, `\Device\Mup\127.0.0.1\pipe`) + `\` + s.name
		},
		"drive of SUBST": func(t *testing.T, s *share) string {
			return letterFor(t, `\??\UNC\127.0.0.1\pipe`) + `\` + s.name
		},
		"link to a file": func(t *testing.T, s *share) string {
			path := filepath.Join(t.TempDir(), "app.ico")
			// os.Symlink opens the target first, and that contacts the share.
			const unprivileged = 0x2
			if err := windows.CreateSymbolicLink(windows.StringToUTF16Ptr(path), windows.StringToUTF16Ptr(shareFolder+`\`+s.name), unprivileged); err != nil {
				t.Skipf("this user may not make links: %v", err)
			}
			return path
		},
		"link to a folder": func(t *testing.T, s *share) string {
			path := filepath.Join(t.TempDir(), "app")
			if err := os.Symlink(shareFolder, path); err != nil {
				t.Skipf("this user may not make links: %v", err)
			}
			return filepath.Join(path, s.name)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newShare(t)
			file := path(t, s)
			if _, err := FromDisplayIcon(file); err == nil {
				t.Error("it gives an icon")
			}
			if s.wasContacted(t, 200*time.Millisecond) {
				t.Fatal("the share was contacted")
			}
			go func() { // it can wait at the pipe
				if f, err := os.Open(file); err == nil {
					f.Close()
				}
			}()
			if !s.wasContacted(t, 30*time.Second) {
				t.Fatal("an ordinary open does not reach the share, so this proves nothing")
			}
		})
	}
}

// A junction cannot be made for a share with the tools of Windows. No junction
// is followed at all, so one to a folder of this computer proves the same.
func TestFromDisplayIconFollowsNoJunction(t *testing.T) {
	icon := written(t, "app.ico", ico(picture{32, 32, bitmap(32, 32, true)}))
	junction := filepath.Join(t.TempDir(), "junction")
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", junction, filepath.Dir(icon)).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, output)
	}
	path := filepath.Join(junction, "app.ico")
	if _, err := os.ReadFile(path); err != nil {
		t.Fatalf("the junction does not work, so this proves nothing: %v", err)
	}
	if _, err := FromDisplayIcon(path); !errors.Is(err, errPlace) {
		t.Errorf("err = %v, want %v", err, errPlace)
	}
}

// Reading a file that only a cloud service holds would fetch it.
func TestFromDisplayIconFetchesNothingFromACloud(t *testing.T) {
	icon := written(t, "app.ico", ico(picture{32, 32, bitmap(32, 32, true)}))
	if _, err := FromDisplayIcon(icon); err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(windows.StringToUTF16Ptr(icon), windows.FILE_ATTRIBUTE_OFFLINE); err != nil {
		t.Fatal(err)
	}
	if _, err := FromDisplayIcon(icon); !errors.Is(err, errPlace) {
		t.Errorf("err = %v, want %v", err, errPlace)
	}
}
