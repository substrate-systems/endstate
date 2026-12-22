// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package dconf reads, writes, and resets one boolean GSettings user value
// through the maintained dconf command. Go owns every probe and authorization:
// the commands only move the value, and `gsettings` only describes schemas.
// The engine stays CGO-free; both commands are runtime dependencies.
//
// The backend manages the user database only. It accepts dconf's fallback profile
// and a system profile that adds system databases after the user's; a value from
// those is inheritance and reads as absence. It refuses a setting that a system
// database locks, any other profile, any database the dconf writer would rename,
// and any session whose writer resolves a different configuration directory than
// this process.
package dconf

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// Command argument vectors are fixed. Only the target's own schema, key, path,
// and the literal boolean text vary.
const (
	dconfCommand     = "dconf"
	gsettingsCommand = "gsettings"
	writerName       = "ca.desrt.dconf"
	shellName        = "org.gnome.Shell"
)

// Backend implements desktopsettings.Mutator for one boolean GSettings key.
// It never calls `dconf` Init, which can rename a database.
type Backend struct {
	host Host
	// undo marks the backend that Undo returns.
	undo bool
}

var (
	_ desktopsettings.Mutator  = (*Backend)(nil)
	_ desktopsettings.Releaser = (*Backend)(nil)
	_ desktopsettings.Undoer   = (*Backend)(nil)
)

// New returns a backend over injected host ports.
func New(host Host) *Backend { return &Backend{host: host} }

// Undo returns the backend for revert and recovery. It asks for no GNOME Shell and
// no schema: dconf reads the database file itself, and a write needs only the dconf
// writer, which the session bus starts for a user without a GNOME session too. The
// writer proof, the profile, the database and the locks stay as they are.
func (b *Backend) Undo() desktopsettings.Mutator { return &Backend{host: b.host, undo: true} }

// NewSystem returns a backend over the real commands, session bus, and /proc.
func NewSystem() *Backend { return New(systemHost()) }

// Release states the GNOME release that the running GNOME Shell reports.
func (b *Backend) Release(ctx context.Context, target desktopsettings.Target) (string, error) {
	s, err := b.connect(ctx, target)
	if err != nil {
		return "", err
	}
	defer s.close()
	if err := s.proveShell(ctx); err != nil {
		return "", err
	}
	return s.version, nil
}

// Read returns the user override for target, or absence when the user database
// has no value. It proves the writer's namespace, the profile and the locks first,
// so an empty answer always means inheritance in the session's own database.
func (b *Backend) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	s, err := b.open(ctx, target)
	if err != nil {
		return desktopsettings.Observation{}, err
	}
	defer s.close()
	if err := s.prove(ctx); err != nil {
		return desktopsettings.Observation{}, err
	}
	value, err := s.readValue(ctx)
	if err != nil {
		return desktopsettings.Observation{Scope: s.scope}, err
	}
	return desktopsettings.Observation{User: value, Scope: s.scope, Version: s.version}, nil
}

// Write sets the override, or resets it for absence, after proving the same
// namespace as Read. A writer change during the command fails the write; the
// accepted transaction then rolls back through a fresh classification.
func (b *Backend) Write(ctx context.Context, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	if err := target.RequireType(value); err != nil {
		return err
	}
	s, err := b.open(ctx, target)
	if err != nil {
		return err
	}
	defer s.close()
	if s.scope != scope {
		return fmt.Errorf("%w: runtime scope differs from the snapshot", desktopsettings.ErrConflict)
	}
	if err := s.prove(ctx); err != nil {
		return err
	}
	argv := []string{s.dconf, "reset", s.key()}
	if value.Present {
		argv = []string{s.dconf, "write", s.key(), strconv.FormatBool(*value.Value)}
	}
	out, err := s.run(ctx, argv)
	if err != nil {
		return fmt.Errorf("dconf %s: %w", argv[1], err)
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("dconf %s failed with exit code %d", argv[1], out.ExitCode)
	}
	// The command reports the writer it reached; a different owner than the
	// proven one may have received the change outside the proven namespace.
	owner, err := s.conn.NameOwner(ctx, writerName)
	if err != nil {
		return fmt.Errorf("dconf writer owner after %s: %w", argv[1], err)
	}
	if owner != s.owner {
		return fmt.Errorf("dconf writer changed during %s", argv[1])
	}
	return nil
}
