// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package sessionbus

import (
	"context"
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

// Only the owner's own answer tells that it is another program. Taking a timeout or a
// refusal for that would hide a broken desktop.
func TestOnlyAnAnswerMeansThatTheOwnerLacksTheMethod(t *testing.T) {
	for name, want := range map[string]bool{
		"org.freedesktop.DBus.Error.UnknownMethod": true, "org.freedesktop.DBus.Error.UnknownProperty": true,
		"org.freedesktop.DBus.Error.UnknownInterface": true, "org.freedesktop.DBus.Error.UnknownObject": true,
		"org.freedesktop.DBus.Error.InvalidArgs": true, "org.freedesktop.DBus.Error.NoReply": false,
		"org.freedesktop.DBus.Error.AccessDenied": false, "org.freedesktop.DBus.Error.ServiceUnknown": false,
	} {
		if got := errors.Is(notProvided(dbus.Error{Name: name}), ErrNotProvided); got != want {
			t.Errorf("%s: not provided = %v, want %v", name, got, want)
		}
	}
	if err := notProvided(context.DeadlineExceeded); errors.Is(err, ErrNotProvided) || !errors.Is(err, context.DeadlineExceeded) || notProvided(nil) != nil {
		t.Fatalf("a timeout was changed: %v", err)
	}
}
