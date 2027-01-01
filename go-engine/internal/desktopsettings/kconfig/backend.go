// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package kconfig reads, writes, and removes one KConfig user value, a boolean,
// a bounded integer or a bounded string, in a group that may be nested.
// The engine reads and classifies the user's file itself, because the
// maintained read tool returns the cascaded value and hides markers, locale
// variants and empty values. It writes through the maintained kwriteconfig6 or
// kwriteconfig5 tool, which takes KConfig's own file lock and merges the entry,
// so co-resident values survive. The tool exits 0 when its write fails, so the
// caller's fresh read, not the exit status, decides success.
//
// A read is exact only when the program that reads the file resolves the same
// configuration directory as this process and no cascade file locks the key.
// The backend proves both before every read and write.
package kconfig

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// Backend implements desktopsettings.Mutator for one KConfig key.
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

// Undo returns the backend for revert and recovery. While Plasma runs, it proves the
// session as every other call does. Without a Plasma session it takes the scope and
// the system directories from this process, because the writer tool needs neither KWin
// nor a session bus. It needs no schema either way.
func (b *Backend) Undo() desktopsettings.Mutator { return &Backend{host: b.host, undo: true} }

// NewSystem returns a backend over the real commands, session bus, and /proc.
func NewSystem() *Backend { return New(systemHost()) }

func refuse(reason desktopsettings.Reason, detail string) *desktopsettings.Error {
	return desktopsettings.Refuse(reason, detail)
}

// read proves the session and the cascade, then classifies the user's file.
func (s *session) read() (userFile, desktopsettings.Value, error) {
	if err := s.proveCascade(); err != nil {
		return userFile{}, desktopsettings.Value{}, err
	}
	file, err := s.readUserFile()
	if err != nil {
		return userFile{}, desktopsettings.Value{}, err
	}
	if file.facts.locks(userCopy) {
		return userFile{}, desktopsettings.Value{}, s.lockedBy(s.target.File)
	}
	value, err := file.facts.value(s.target)
	return file, value, err
}

// Release states the Plasma release that the running KWin reports. KWin can run in
// the session of another desktop, so Plasma Shell on the same bus tells that this is
// Plasma. Without it the reader's environment decides, as for a read.
func (b *Backend) Release(ctx context.Context, target desktopsettings.Target) (string, error) {
	s, err := b.session(target)
	if err != nil {
		return "", err
	}
	defer s.close()
	if err := s.connect(ctx); err != nil {
		return "", err
	}
	major, version, err := s.kwinRelease(ctx)
	if err != nil {
		return "", err
	}
	if _, err := s.conn.NameOwner(ctx, plasmaShellName); err != nil {
		if _, _, err := s.provePlasma(ctx, major, version); err != nil {
			return "", err
		}
	}
	return version, nil
}

// Read returns the user's value for target, or absence when the user's file has
// no such entry. A value that a system file sets is inheritance, not a user
// value, so it reads as absence.
func (b *Backend) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	s, err := b.open(ctx, target)
	if err != nil {
		return desktopsettings.Observation{}, err
	}
	defer s.close()
	_, value, err := s.read()
	if err != nil {
		return desktopsettings.Observation{Scope: s.scope}, err
	}
	return desktopsettings.Observation{User: value, Scope: s.scope, Version: s.version, NextSignIn: s.nextSignIn}, nil
}

// Write sets the entry, or deletes it for absence, after proving the same
// session as Read. The write needs a file the tool can replace and a file the
// tool can read whole: a link or a file past the parse limit would lose data.
func (b *Backend) Write(ctx context.Context, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	// Only the type is checked here: revert writes a prior value that may lie
	// outside the reviewed range, and bounds govern desired values at apply.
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
	file, current, err := s.read()
	if err != nil {
		return err
	}
	if file.symlink {
		return refuse(desktopsettings.ReasonDatabaseUnavailable, target.File+" is a link, which the writer tool would replace").
			Fix("put a copy of the linked file in the place of the link")
	}
	if file.facts.limitReached {
		return refuse(desktopsettings.ReasonValueUnsupported, target.File+" has more parse errors than KConfig reads, and a rewrite would drop the lines after them").
			Fix("correct the lines that KConfig cannot read")
	}
	if current.Equal(value) {
		return nil
	}
	// A lower layer can appear after the plan was checked, so the write checks again.
	if err := s.checkWritePolicy(current, value); err != nil {
		return err
	}
	// Only a write needs the tool, so a read and a capture work without it.
	tool, err := s.host.LookPath(s.tool)
	if err != nil {
		return refuse(desktopsettings.ReasonRuntimeUnavailable, "the "+s.tool+" command is not installed").Because(err).
			Fix("install the package that provides " + s.tool)
	}
	// The tool runs with only the proven HOME and a fixed locale: its locale
	// would otherwise rename a localized key it rewrites.
	argv, env := []string{tool, "--file", s.userPath}, []string{"HOME=" + s.home, "LC_ALL=C"}
	if target.File == keyboardFile && s.owner != "" {
		// KWin takes a change only from a writer that announces it on the session bus, and
		// it knows the file by its bare name, so the tool gets the proven directory.
		argv = []string{tool, "--notify", "--file", target.File}
		env = append(env, "XDG_CONFIG_HOME="+s.configRoot, "DBUS_SESSION_BUS_ADDRESS="+s.bus)
	}
	for _, group := range target.Groups() {
		argv = append(argv, "--group", group)
	}
	argv = append(argv, "--key", target.Key)
	switch {
	case !value.Present:
		argv = append(argv, "--delete")
	case target.Type == "integer":
		// "--" keeps a negative number from being read as an option. A boolean can
		// never look like one, so its argument vector stays as it was.
		argv = append(argv, "--", strconv.FormatInt(*value.Integer, 10))
	case target.Type == "string":
		// The stored grammar admits a leading dash, so "--" guards a string too;
		// without --type the tool stores the text as it is given.
		argv = append(argv, "--", *value.Text)
	default:
		argv = append(argv, "--type", "bool", fmt.Sprint(*value.Value))
	}
	out, err := s.host.Exec(ctx, argv, env)
	if err != nil {
		return fmt.Errorf("%s: %w", target.Identity(), err)
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("%s failed with exit code %d", s.tool, out.ExitCode)
	}
	// A reader that changed during the write may now use another directory. An undo
	// without a Plasma session has no reader.
	if s.owner == "" {
		return nil
	}
	if owner, err := s.conn.NameOwner(ctx, s.reader); err != nil || owner != s.owner {
		return fmt.Errorf("%s changed during the write", s.reader)
	}
	return nil
}
