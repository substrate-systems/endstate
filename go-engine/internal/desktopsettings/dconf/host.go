// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"context"
	"os"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

// Host holds every effect and ambient fact the backend uses, so tests replace
// them without a desktop session.
type Host struct {
	// UID is this process's user ID.
	UID int
	// Environ returns this process's environment as KEY=VALUE entries.
	Environ func() []string
	// LookPath resolves one command name to the path that Run receives.
	LookPath func(name string) (string, error)
	// SystemToolDir is the directory of the distribution's own tools. A dconf from
	// elsewhere may be built to read another /etc.
	SystemToolDir string
	// Run executes one fixed argument vector with exactly the given environment.
	// A non-zero exit is an Output, not an error.
	Run func(ctx context.Context, argv, env []string) (Output, error)
	// Connect dials an explicit session bus address; it never launches a bus.
	Connect func(ctx context.Context, address string) (Conn, error)
	// Process reads one process's effective user ID and initial environment.
	Process func(pid uint32) (Process, error)
	// RuntimeProfileDir holds per-user dconf profile overrides, one file per
	// user ID. SystemProfile is the system-wide "user" profile.
	RuntimeProfileDir, SystemProfile string
}

// The command, process and credential types are shared with every desktop
// adapter. These names keep this package's callers unchanged.
type (
	Output      = desktopsettings.Output
	Credentials = sessionbus.Credentials
	Process     = sessionbus.Process
)

// Conn is the slice of the session bus that the session and writer proofs need.
// The writer is started by name, so this one has an activation call.
type Conn interface {
	StartServiceByName(ctx context.Context, name string) error
	NameOwner(ctx context.Context, name string) (string, error)
	Credentials(ctx context.Context, owner string) (Credentials, error)
	TextProperty(ctx context.Context, owner, object, iface, name string) (string, error)
	Close() error
}

const (
	// maxStdoutBytes bounds a reply that the backend parses, so a longer one is an error.
	maxStdoutBytes = 4 << 20
	commandTimeout = 60 * time.Second
	// busTimeout bounds the bus handshake and each bus call, because capture
	// detection passes a context without a deadline. It exceeds dbus-daemon's
	// 25 s service-activation limit, which StartServiceByName can reach.
	busTimeout = 30 * time.Second
)

func systemHost() Host {
	dial := sessionbus.Dial(busTimeout)
	return Host{
		UID:      os.Getuid(),
		Environ:  os.Environ,
		LookPath: desktopsettings.LookTool, SystemToolDir: desktopsettings.SystemToolDir,
		Run: func(ctx context.Context, argv, env []string) (Output, error) {
			return desktopsettings.RunCommand(ctx, commandTimeout, maxStdoutBytes, argv, env)
		},
		Connect: func(ctx context.Context, address string) (Conn, error) {
			conn, err := dial(ctx, address)
			if err != nil {
				return nil, err
			}
			return conn, nil
		},
		Process:           sessionbus.ReadProcess,
		RuntimeProfileDir: "/run/dconf/user",
		SystemProfile:     "/etc/dconf/profile/user",
	}
}
