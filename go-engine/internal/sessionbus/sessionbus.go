// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package sessionbus resolves and dials the existing user session bus. It never
// discovers or launches a bus, so availability checks cannot start a session.
package sessionbus

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"path/filepath"
	"syscall"

	"github.com/godbus/dbus/v5"
)

// ErrNoSessionBus reports that there is no session bus: the environment names none,
// or nothing listens at the address that it names.
var ErrNoSessionBus = errors.New("no existing user session bus")

// Address returns DBUS_SESSION_BUS_ADDRESS from env (KEY=VALUE entries), else
// the conventional unix:path=$XDG_RUNTIME_DIR/bus when that directory is absolute.
func Address(env []string) (string, error) {
	values := ParseEnvironment(env)
	if address := values["DBUS_SESSION_BUS_ADDRESS"]; address != "" {
		return address, nil
	}
	if filepath.IsAbs(values["XDG_RUNTIME_DIR"]) {
		return "unix:path=" + dbus.EscapeBusAddressValue(filepath.Join(values["XDG_RUNTIME_DIR"], "bus")), nil
	}
	return "", ErrNoSessionBus
}

// Connect dials an explicit address; an explicit address prevents godbus's
// session-bus autolaunch path. A socket that is gone, or that a dead bus left
// behind, is ErrNoSessionBus. Every other failure is one of an existing bus. No
// error names the socket's path, because a result shows it.
func Connect(ctx context.Context, address string) (*dbus.Conn, error) {
	conn, err := dbus.Connect(address, dbus.WithContext(ctx))
	return conn, connectError(err)
}

func connectError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return ErrNoSessionBus
	}
	var dial *net.OpError
	if errors.As(err, &dial) {
		return dial.Err
	}
	return err
}
