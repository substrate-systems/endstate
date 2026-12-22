// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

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
	// LookPath resolves one command name to the path that Exec receives.
	LookPath func(name string) (string, error)
	// Exec runs one fixed argument vector with exactly the given environment.
	// A non-zero exit is an Output, not an error.
	Exec func(ctx context.Context, argv, env []string) (Output, error)
	// Connect dials an explicit session bus address; it never launches a bus.
	Connect func(ctx context.Context, address string) (Conn, error)
	// Process reads one process's status and initial environment.
	Process func(pid uint32) (Process, error)
	// SystemKderc is the machine-wide KConfig file that every KConfig reads
	// first. Empty means there is none.
	SystemKderc string
	// SystemConfigDir is the system directory Qt reads when XDG_CONFIG_DIRS
	// leaves no usable entry. Empty means there is none, so the cascade scan
	// never resolves file names against the working directory.
	SystemConfigDir string
	// SystemDataDirs are the directories Qt reads when XDG_DATA_DIRS leaves no
	// usable entry.
	SystemDataDirs []string
	// Schemas names the KConfigXT description of each file that a target can be in. An
	// empty name states that the reader installs none, so nothing is checked.
	Schemas map[string]string
}

// The command, process and credential types are shared with every desktop
// adapter. These names keep this package's callers unchanged.
type (
	Output      = desktopsettings.Output
	Credentials = sessionbus.Credentials
	Process     = sessionbus.Process
)

// ErrNoOwner is the bus's answer for a name that nobody owns.
var ErrNoOwner = sessionbus.ErrNoOwner

// Conn is the slice of the session bus that the session proof needs. It has no
// activation call: asking for a session's KWin must never start one.
type Conn interface {
	NameOwner(ctx context.Context, name string) (string, error)
	Credentials(ctx context.Context, owner string) (Credentials, error)
	TextCall(ctx context.Context, owner, object, method string) (string, error)
	Close() error
}

const (
	// maxStdoutBytes bounds a reply that no caller reads. The writer tool prints
	// nothing on success, so more than this is not the tool the proof found.
	maxStdoutBytes = 1 << 20
	// commandTimeout exceeds KConfig's 45 s wait for its file lock, so a lock
	// held by another program ends in the tool's own failure, not in a kill.
	commandTimeout = 60 * time.Second
	// busTimeout bounds the bus handshake and each bus call, because capture
	// detection passes a context without a deadline.
	busTimeout = 30 * time.Second
)

func systemHost() Host {
	dial := sessionbus.Dial(busTimeout)
	return Host{
		UID:      os.Getuid(),
		Environ:  os.Environ,
		LookPath: desktopsettings.LookTool,
		Exec: func(ctx context.Context, argv, env []string) (Output, error) {
			return desktopsettings.RunCommand(ctx, commandTimeout, maxStdoutBytes, argv, env)
		},
		Connect: func(ctx context.Context, address string) (Conn, error) {
			conn, err := dial(ctx, address)
			if err != nil {
				return nil, err
			}
			return conn, nil
		},
		Process:         sessionbus.ReadProcess,
		SystemKderc:     "/etc/kde5rc",
		SystemConfigDir: "/etc/xdg",
		SystemDataDirs:  []string{"/usr/local/share", "/usr/share"},
		Schemas:         schemas,
	}
}
