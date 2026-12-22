// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package sessionbus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

// ErrNoOwner is the bus's answer for a name that nobody owns.
var ErrNoOwner = errors.New("bus name has no owner")

// Credentials are the bus-reported identity of a connection's process.
type Credentials struct{ UID, PID uint32 }

// Conn is a session bus connection whose every call is bounded in time.
type Conn struct {
	conn    *dbus.Conn
	timeout time.Duration
	// release ends the connection's context, which godbus ties to its lifetime.
	release context.CancelFunc
}

// Dial returns a function that dials an explicit address and bounds the
// handshake and every later call by timeout. godbus's handshake takes no
// deadline of its own, and callers such as capture detection pass a context
// without one. The handshake runs under a timer that cancels the connection's
// context, and a connection that survives it lives until Close.
func Dial(timeout time.Duration) func(context.Context, string) (*Conn, error) {
	return func(ctx context.Context, address string) (*Conn, error) {
		ctx, release := context.WithCancel(ctx)
		timer := time.AfterFunc(timeout, release)
		conn, err := Connect(ctx, address)
		if !timer.Stop() && err == nil {
			err = fmt.Errorf("session bus handshake exceeded %s", timeout)
		}
		if err != nil {
			release()
			return nil, err
		}
		return &Conn{conn: conn, timeout: timeout, release: release}, nil
	}
}

func (c *Conn) Close() error {
	defer c.release()
	return c.conn.Close()
}

// call runs one bus-daemon method under the per-call bound and stores its reply.
func (c *Conn) call(ctx context.Context, method string, reply any, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	return c.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus."+method, 0, args...).Store(reply)
}

// StartServiceByName activates the named service.
func (c *Conn) StartServiceByName(ctx context.Context, name string) error {
	var reply uint32
	err := c.call(ctx, "StartServiceByName", &reply, name, uint32(0))
	// The bus reports 1 for a service it started and 2 for one already running.
	if err == nil && reply != 1 && reply != 2 {
		err = fmt.Errorf("unexpected start reply %d", reply)
	}
	return err
}

// NameOwner returns the unique name that owns name, or ErrNoOwner. It never
// activates a service.
func (c *Conn) NameOwner(ctx context.Context, name string) (string, error) {
	var owner string
	err := c.call(ctx, "GetNameOwner", &owner, name)
	var busErr dbus.Error
	if errors.As(err, &busErr) && busErr.Name == "org.freedesktop.DBus.Error.NameHasNoOwner" {
		return "", ErrNoOwner
	}
	return owner, err
}

// Credentials returns the user and process ID of the connection owner.
func (c *Conn) Credentials(ctx context.Context, owner string) (Credentials, error) {
	var values map[string]dbus.Variant
	if err := c.call(ctx, "GetConnectionCredentials", &values, owner); err != nil {
		return Credentials{}, err
	}
	uid, uidOK := values["UnixUserID"].Value().(uint32)
	pid, pidOK := values["ProcessID"].Value().(uint32)
	if !uidOK || !pidOK {
		return Credentials{}, errors.New("bus reported no user or process ID")
	}
	return Credentials{UID: uid, PID: pid}, nil
}

// TextCall calls one method that takes no argument and returns one string. The
// call goes to a unique name, so it never activates a service.
func (c *Conn) TextCall(ctx context.Context, owner, object, method string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var text string
	err := c.conn.Object(owner, dbus.ObjectPath(object)).CallWithContext(ctx, method, dbus.FlagNoAutoStart).Store(&text)
	return text, err
}

// TextProperty reads one string property of an object that the connection owner
// exports. The call goes to a unique name, so it never activates a service.
func (c *Conn) TextProperty(ctx context.Context, owner, object, iface, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var value dbus.Variant
	call := c.conn.Object(owner, dbus.ObjectPath(object)).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart, iface, name)
	if err := call.Store(&value); err != nil {
		return "", err
	}
	text, ok := value.Value().(string)
	if !ok {
		return "", errors.New("the property is not text")
	}
	return text, nil
}
