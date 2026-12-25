// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package sessionbus

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A relative or missing runtime directory must never turn into a guessed bus path,
// because a wrong guess would make callers talk to another session or none.
func TestAddressUsesOnlyExplicitCoordinates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("session bus paths are POSIX")
	}
	for _, test := range []struct {
		name string
		env  []string
		want string
		err  error
	}{
		{"explicit address wins", []string{"DBUS_SESSION_BUS_ADDRESS=unix:path=/x/bus", "XDG_RUNTIME_DIR=/run/user/1000"}, "unix:path=/x/bus", nil},
		{"runtime directory fallback", []string{"XDG_RUNTIME_DIR=/run/user/1000"}, "unix:path=/run/user/1000/bus", nil},
		{"relative runtime directory", []string{"XDG_RUNTIME_DIR=run/user"}, "", ErrNoSessionBus},
		{"nothing", nil, "", ErrNoSessionBus},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := Address(test.env)
			if got != test.want || !errors.Is(err, test.err) {
				t.Fatalf("Address=%q err=%v want %q %v", got, err, test.want, test.err)
			}
		})
	}
}

// A socket that is gone and one that a dead bus left behind both mean that no session
// bus exists. Any other failure is one of an existing bus, and no error names the path.
func TestConnectTellsAMissingBusFromAFailingOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("session bus paths are POSIX")
	}
	// A socket path has a limit of 104 bytes on macOS, and t.TempDir adds the test's name.
	dir, err := os.MkdirTemp("", "bus")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "bus")
	connect := func() error {
		_, err := Connect(context.Background(), "unix:path="+socket)
		return err
	}
	if err := connect(); !errors.Is(err, ErrNoSessionBus) {
		t.Fatalf("missing socket: %v", err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Skipf("no UNIX sockets: %v", err)
	}
	listener.SetUnlinkOnClose(false)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			_ = conn.Close()
		}
	}()
	if err := connect(); err == nil || errors.Is(err, ErrNoSessionBus) || strings.Contains(err.Error(), dir) {
		t.Fatalf("a bus that hangs up: %v", err)
	}
	_ = listener.Close()
	if err := connect(); !errors.Is(err, ErrNoSessionBus) {
		t.Fatalf("stale socket: %v", err)
	}
}
