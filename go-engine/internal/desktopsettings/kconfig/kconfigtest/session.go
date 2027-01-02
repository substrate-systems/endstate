// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package kconfigtest is a fake Plasma session for tests of the kconfig backend.
// It models the session bus owners, their /proc entries and the writer tool's
// argument vector. The files are real files in temporary directories.
//
// The writer stand-in is a small line merge that only drives the transaction
// under test. It is no evidence of how kwriteconfig6 or kwriteconfig5 merge a
// file; the native-isolated run (task 10.9) owns that.
package kconfigtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

// Process IDs of the fake session. They are plain labels for the fake /proc.
const (
	kwinPID    = 500
	parentPID  = 400
	systemdPID = 300
)

// Session is one fake Plasma session. Fields are public so a test states its
// scenario directly; a zero value of a failure switch means "healthy".
type Session struct {
	t testing.TB

	UID, KWinUID uint32
	Owner        string

	// Home and Runtime are real directories. Config is the user configuration
	// directory and SystemDir the one entry of XDG_CONFIG_DIRS.
	Home, Runtime, Config, SystemDir string
	// Kderc is the path the backend reads as the machine-wide kderc; no file
	// exists there until a test creates one. DataDir holds the description of KWin's
	// settings.
	Kderc, DataDir string

	// Reader is this process's environment; KWin is the reader program's initial
	// environment and Parent its parent's. With EnvironDenied the kernel refuses
	// KWin's environment, as it does for a process with a file capability.
	Reader, KWin, Parent map[string]string
	EnvironDenied        bool

	MissingTool map[string]bool
	NoBus       bool
	// BusErr makes the connection to the existing bus fail.
	BusErr error
	// NoReader leaves every reader name unowned. ParentIsSystemd makes the
	// parent own org.freedesktop.systemd1.
	NoReader, ParentIsSystemd bool
	KWinProcessUID, ParentUID *uint32
	// NoKWin leaves only KWin's name unowned, as in a session whose window manager is
	// another one. NoPlasmaShell does that for Plasma Shell.
	NoKWin, NoPlasmaShell bool
	// KWinSupport replaces the support text of a KWin that matches the session.
	// KWinErr answers the question for the text instead.
	KWinSupport string
	KWinErr     error
	// ReparentAfterRead gives KWin another parent from its second /proc read of
	// a connection on, as when the parent exits while the engine inspects it.
	ReparentAfterRead bool
	TruncatedEnviron  bool
	ProcessErr        error
	OnProcess, OnExec func()

	// FailExec makes the tool exit 1. SilentExec makes it exit 0 without
	// changing the file, as kwriteconfig does when its sync fails.
	FailExec, SilentExec bool

	// Execs holds every accepted argument vector with its environment; Rejected
	// holds every vector outside the fixed shapes.
	Execs    []Exec
	Rejected [][]string

	kwinReads int
}

// Exec is one run of the writer tool.
type Exec struct{ Argv, Env []string }

// New returns a healthy Plasma 6 session whose KWin runs as the user. The user
// is the test process's own, because the backend requires its files to be owned
// by the host UID and a test cannot create files for another user.
func New(t testing.TB) *Session {
	t.Helper()
	base := t.TempDir()
	s := &Session{
		t: t, UID: uint32(os.Getuid()), KWinUID: uint32(os.Getuid()), Owner: ":1.42",
		Home: filepath.Join(base, "home"), Runtime: filepath.Join(base, "run"), SystemDir: filepath.Join(base, "etc-xdg"),
		Kderc: filepath.Join(base, "etc", "kde5rc"), DataDir: filepath.Join(base, "share"), MissingTool: map[string]bool{},
	}
	s.Config = filepath.Join(s.Home, ".config")
	for _, dir := range []string{s.Config, s.Runtime, s.SystemDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.WriteSchema(kwinSchema)
	s.Reader = map[string]string{"HOME": s.Home, "XDG_RUNTIME_DIR": s.Runtime, "DBUS_SESSION_BUS_ADDRESS": s.BusAddress()}
	s.KWin = map[string]string{"HOME": s.Home, "XDG_RUNTIME_DIR": s.Runtime, "KDE_SESSION_VERSION": "6", "XDG_CONFIG_DIRS": s.SystemDir}
	s.Parent = map[string]string{"HOME": s.Home, "XDG_RUNTIME_DIR": s.Runtime, "KDE_SESSION_VERSION": "6", "XDG_CONFIG_DIRS": s.SystemDir}
	return s
}

func (s *Session) BusAddress() string { return "unix:path=" + filepath.Join(s.Runtime, "bus") }

// Path returns where the user's copy of a file lives.
func (s *Session) Path(name string) string { return filepath.Join(s.Config, name) }

// Write creates or replaces the user's copy of a file.
func (s *Session) Write(name, content string) { s.write(s.Path(name), content) }

// WriteSystem creates or replaces a file in the system configuration directory.
func (s *Session) WriteSystem(name, content string) {
	s.write(filepath.Join(s.SystemDir, name), content)
}

// WriteSchema replaces the description of KWin's settings.
func (s *Session) WriteSchema(content string) { s.WriteDescription("kwin.kcfg", content) }

// WriteDescription creates or replaces one description of settings.
func (s *Session) WriteDescription(name, content string) {
	s.write(filepath.Join(s.DataDir, "config.kcfg", name), content)
}

// kwinSchema follows the shape of KWin's own file.
const kwinSchema = `<?xml version="1.0" encoding="UTF-8"?>
<kcfg xmlns="http://www.kde.org/standards/kcfg/1.0">
  <kcfgfile arg="true" />
  <group name="Windows">
    <entry name="ElectricBorderMaximize" type="Bool"><default>true</default></entry>
    <entry name="Renamed" key="Show" type="Bool"/>
    <entry name="ElectricBorderDelay" type="Int"/>
  </group>
</kcfg>
`

func (s *Session) write(path, content string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// Content returns the user's copy of a file, or "(missing)".
func (s *Session) Content(name string) string {
	s.t.Helper()
	data, err := os.ReadFile(s.Path(name))
	if errors.Is(err, os.ErrNotExist) {
		return "(missing)"
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

// Host returns the injected ports for this session.
func (s *Session) Host() kconfig.Host {
	return kconfig.Host{
		UID:         int(s.UID),
		Environ:     func() []string { return list(s.Reader) },
		LookPath:    s.lookPath,
		Exec:        s.exec,
		Connect:     s.connect,
		Process:     s.process,
		SystemKderc: s.Kderc,
		// An empty XDG_CONFIG_DIRS means the same directory the session already uses.
		SystemConfigDir: s.SystemDir,
		SystemDataDirs:  []string{s.DataDir},
		// No shipped module reaches the other files, and their descriptions are not reviewed.
		Schemas: map[string]string{"kwinrc": "kwin.kcfg", "kcminputrc": "keyboardmiscsettings.kcfg", "kscreenlockerrc": "", "powerdevilrc": "", "kdeglobals": ""},
	}
}

func list(env map[string]string) []string {
	entries := make([]string, 0, len(env))
	for key, value := range env {
		entries = append(entries, key+"="+value)
	}
	sort.Strings(entries)
	return entries
}

func (s *Session) lookPath(name string) (string, error) {
	if s.MissingTool[name] {
		return "", fmt.Errorf("%s: not found in PATH", name)
	}
	return "/fake/bin/" + name, nil
}

func (s *Session) connect(_ context.Context, address string) (kconfig.Conn, error) {
	if s.NoBus || address != s.BusAddress() {
		return nil, sessionbus.ErrNoSessionBus
	}
	if s.BusErr != nil {
		return nil, s.BusErr
	}
	s.kwinReads = 0
	return connection{s}, nil
}

func (s *Session) process(pid uint32) (kconfig.Process, error) {
	if s.OnProcess != nil {
		s.OnProcess()
	}
	if s.ProcessErr != nil {
		return kconfig.Process{}, errors.Join(errors.New("cannot read process"), s.ProcessErr)
	}
	switch pid {
	case kwinPID:
		uid, parent := s.KWinUID, uint32(parentPID)
		if s.KWinProcessUID != nil {
			uid = *s.KWinProcessUID
		}
		if s.kwinReads++; s.ReparentAfterRead && s.kwinReads > 1 {
			parent++
		}
		if s.EnvironDenied {
			return kconfig.Process{UID: uid, Parent: parent, EnvironDenied: true}, nil
		}
		return kconfig.Process{UID: uid, Parent: parent, Environ: environ(s.KWin), Truncated: s.TruncatedEnviron}, nil
	case parentPID:
		uid := s.KWinUID
		if s.ParentUID != nil {
			uid = *s.ParentUID
		}
		return kconfig.Process{UID: uid, Parent: 1, Environ: environ(s.Parent)}, nil
	}
	return kconfig.Process{}, errors.New("no such process")
}

func environ(env map[string]string) []byte { return []byte(strings.Join(list(env), "\x00") + "\x00") }

type connection struct{ s *Session }

func (connection) Close() error { return nil }
func (c connection) NameOwner(_ context.Context, name string) (string, error) {
	switch {
	// One fake reader process answers for KWin and for PowerDevil: a test states
	// the environment of whichever program reads the file it targets.
	case name == "org.kde.KWin" && c.s.NoKWin:
	case name == "org.kde.plasmashell" && !c.s.NoPlasmaShell:
		return ":1.43", nil
	case (name == "org.kde.KWin" || name == "org.kde.Solid.PowerManagement") && !c.s.NoReader:
		return c.s.Owner, nil
	case name == "org.freedesktop.systemd1" && c.s.ParentIsSystemd:
		return ":1.1", nil
	}
	return "", kconfig.ErrNoOwner
}
func (c connection) TextCall(_ context.Context, owner, object, method string) (string, error) {
	if owner != c.s.Owner || object != "/KWin" || method != "org.kde.KWin.supportInformation" {
		return "", fmt.Errorf("fake session: unexpected call %s on %s of %s", method, object, owner)
	}
	if c.s.KWinErr != nil {
		return "", c.s.KWinErr
	}
	version := "6.8.4"
	if c.s.KWin["KDE_SESSION_VERSION"] == "5" || c.s.EnvironDenied && c.s.Parent["KDE_SESSION_VERSION"] == "5" {
		version = "5.27.11"
	}
	if c.s.KWinSupport != "" {
		return c.s.KWinSupport, nil
	}
	return "KWin Support Information:\n\nVersion\n=======\nKWin version: " + version + "\nQt Version: 6.12.0\n", nil
}
func (c connection) Credentials(_ context.Context, owner string) (kconfig.Credentials, error) {
	if owner == ":1.1" {
		return kconfig.Credentials{UID: c.s.KWinUID, PID: parentPID}, nil
	}
	return kconfig.Credentials{UID: c.s.KWinUID, PID: kwinPID}, nil
}

// exec accepts only the fixed argument vectors, each with its exact environment, and
// records anything else as rejected.
func (s *Session) exec(_ context.Context, argv, env []string) (kconfig.Output, error) {
	if s.OnExec != nil {
		s.OnExec()
	}
	given := argv
	reject := func() (kconfig.Output, error) {
		s.Rejected = append(s.Rejected, append([]string(nil), given...))
		return kconfig.Output{}, fmt.Errorf("fake session: unexpected command %q with environment %q", given, env)
	}
	// With --notify the file has its bare name, and the environment says where it is and
	// on which bus the change is announced.
	want := []string{"HOME=" + s.Home, "LC_ALL=C"}
	notify := len(argv) > 1 && argv[1] == "--notify"
	if notify {
		argv = append([]string{argv[0]}, argv[2:]...)
		want = append(want, "XDG_CONFIG_HOME="+s.Config, "DBUS_SESSION_BUS_ADDRESS="+s.BusAddress())
	}
	if !slices.Equal(env, want) || len(argv) < 8 || filepath.Base(argv[0]) != "kwriteconfig6" && filepath.Base(argv[0]) != "kwriteconfig5" {
		return reject()
	}
	// The vector is --file F, one --group per segment, --key K, then the value.
	file := argv[2]
	if argv[1] != "--file" || notify && file != filepath.Base(file) || !notify && !filepath.IsAbs(file) {
		return reject()
	}
	if notify {
		file = s.Path(file)
	}
	var groups []string
	rest := argv[3:]
	for len(rest) >= 2 && rest[0] == "--group" {
		groups, rest = append(groups, rest[1]), rest[2:]
	}
	if len(groups) == 0 || len(rest) < 3 || rest[0] != "--key" {
		return reject()
	}
	key, tail := rest[1], rest[2:]
	var line string // "" deletes the entry
	switch {
	case len(tail) == 1 && tail[0] == "--delete":
	case len(tail) == 3 && tail[0] == "--type" && tail[1] == "bool" && (tail[2] == "true" || tail[2] == "false"):
		line = key + "=" + tail[2]
	// An integer or a string is untyped: the value follows "--", in the stored grammar.
	case len(tail) == 2 && tail[0] == "--" && desktopsettings.ValidString(tail[1]):
		line = key + "=" + tail[1]
	default:
		return reject()
	}
	s.Execs = append(s.Execs, Exec{Argv: append([]string(nil), given...), Env: append([]string(nil), env...)})
	if s.FailExec {
		return kconfig.Output{ExitCode: 1, Stderr: "cannot write"}, nil
	}
	if !s.SilentExec {
		s.merge(file, groups, key, line)
	}
	return kconfig.Output{}, nil
}

// merge sets or removes one line in one group and leaves every other line alone.
// A nested group is one header with a bracket pair per segment, as KConfig writes it.
func (s *Session) merge(file string, groups []string, key, line string) {
	var lines []string
	if data, err := os.ReadFile(file); err == nil {
		lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	header, inGroup, found, out := "["+strings.Join(groups, "][")+"]", false, false, []string{}
	for _, text := range lines {
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "[") {
			if inGroup && !found && line != "" {
				out, found = append(out, line), true
			}
			inGroup = trimmed == header
		}
		if inGroup && strings.HasPrefix(trimmed, key+"=") {
			if line != "" && !found {
				out = append(out, line)
			}
			found = true
			continue
		}
		out = append(out, text)
	}
	if !found && line != "" {
		if !inGroup {
			out = append(out, header)
		}
		out = append(out, line)
	}
	s.write(file, strings.Join(out, "\n")+"\n")
}
