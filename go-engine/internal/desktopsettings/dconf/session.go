// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

// session is one proven view of the desktop: the bus connection, the writer
// that owns ca.desrt.dconf, and the pinned environment for the child commands.
// Every Read and Write opens its own, so nothing is trusted across calls.
type session struct {
	host             Host
	target           desktopsettings.Target
	dconf, gsettings string
	conn             Conn
	address, owner   string
	scope, version   string
	undo             bool
	reader, writer   namespace
	env              []string
}

func (s *session) close() { _ = s.conn.Close() }

// key is the dconf key path; Target.Validate fixes Path as a "/"-terminated directory.
func (s *session) key() string { return s.target.Path + s.target.Key }

func (s *session) run(ctx context.Context, argv []string, extraEnv ...string) (Output, error) {
	return s.host.Run(ctx, argv, slices.Concat(s.env, extraEnv))
}

// connect opens the session bus. It runs no command and starts no service.
func (b *Backend) connect(ctx context.Context, target desktopsettings.Target) (*session, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	// A leading dash would make a positional argument a command option.
	if strings.HasPrefix(target.Schema, "-") || strings.HasPrefix(target.Key, "-") {
		return nil, fmt.Errorf("invalid boolean GSettings target")
	}
	s := &session{host: b.host, target: target, undo: b.undo}
	var err error
	if s.address, err = sessionbus.Address(b.host.Environ()); err != nil {
		return nil, noSession("no existing user session bus", err)
	}
	if s.conn, err = b.host.Connect(ctx, s.address); errors.Is(err, sessionbus.ErrNoSessionBus) {
		return nil, noSession("no existing user session bus", err)
	} else if err != nil {
		return nil, refuse(ReasonRuntimeUnavailable, "the user session bus exists but does not work: "+err.Error()).Because(err).Fix("log out and in again")
	}
	return s, nil
}

// open finds the GNOME session, unless it opens for an undo, and the commands. It
// then proves that the dconf writer is this user's and resolves this process's
// database.
func (b *Backend) open(ctx context.Context, target desktopsettings.Target) (_ *session, err error) {
	s, err := b.connect(ctx, target)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	if !s.undo {
		if err = s.proveShell(ctx); err != nil {
			return nil, err
		}
	}
	h, environ := b.host, b.host.Environ()
	if s.reader, err = resolveNamespace(sessionbus.ParseEnvironment(environ), "this process"); err != nil {
		return nil, err
	}
	if s.dconf, err = h.LookPath(dconfCommand); err != nil {
		return nil, missingCommand(dconfCommand, err)
	}
	if !s.undo {
		if s.gsettings, err = h.LookPath(gsettingsCommand); err != nil {
			return nil, missingCommand(gsettingsCommand, err)
		}
	}
	if err = s.proveWriter(ctx); err != nil {
		return nil, err
	}
	s.scope = fmt.Sprintf("dconf:user-db:user;uid=%d;db=%s", h.UID, s.reader.database)
	s.env = s.childEnvironment()
	return s, nil
}

// proveShell requires a running GNOME Shell on this bus and takes the release from
// it. The bus alone proves no session: it also exists for a remote login, and the
// dconf writer starts on it whether or not a GNOME session ever reads the value.
// Other desktops own the same name to offer a part of its interface, so an owner
// that states no version is not GNOME Shell. A pre-release such as "51.rc" counts as
// its major, because version ranges compare numbers.
func (s *session) proveShell(ctx context.Context) error {
	owner, err := s.conn.NameOwner(ctx, shellName)
	if errors.Is(err, sessionbus.ErrNoOwner) {
		return noSession("GNOME Shell does not run on the session bus", err)
	}
	if err == nil {
		s.version, err = s.conn.TextProperty(ctx, owner, "/org/gnome/Shell", shellName, "ShellVersion")
		if errors.Is(err, sessionbus.ErrNotProvided) || err == nil && s.version == "" {
			return noSession("the desktop that runs is not GNOME", err)
		}
	}
	if err != nil {
		return refuse(ReasonRuntimeUnavailable, "GNOME Shell did not report its version").Because(err).Fix("log out and in again")
	}
	if match := preRelease.FindStringSubmatch(s.version); match != nil {
		s.version = match[1]
	}
	return nil
}

var preRelease = regexp.MustCompile(`^([0-9]+)\.(?:alpha|beta|rc)(?:\.[0-9]+)?$`)

// proveWriter starts the writer by name, then requires that its user and
// resolved configuration directory equal this process's. dconf offers no way
// to ask the writer for its directory, so its initial environment stands in.
func (s *session) proveWriter(ctx context.Context) error {
	if err := s.conn.StartServiceByName(ctx, writerName); err != nil {
		return refuse(ReasonRuntimeUnavailable, "the dconf writer is not available on the session bus").Because(err).Fix("install the dconf service and log in to a GNOME session")
	}
	owner, err := s.conn.NameOwner(ctx, writerName)
	if err != nil {
		return refuse(ReasonRuntimeUnavailable, "the dconf writer has no owner on the session bus").Because(err)
	}
	credentials, err := s.conn.Credentials(ctx, owner)
	if err != nil {
		return refuse(ReasonScopeUnproven, "the bus did not identify the dconf writer").Because(err)
	}
	if int64(credentials.UID) != int64(s.host.UID) {
		return refuse(ReasonScopeUnproven, "the dconf writer runs as another user")
	}
	process, err := s.host.Process(credentials.PID)
	if err != nil {
		return refuse(ReasonScopeUnproven, "cannot read the dconf writer's process").Because(err)
	}
	// A refused or truncated environment may hide the variable that moves its directory.
	if process.EnvironDenied || process.Truncated || process.UID != credentials.UID {
		return refuse(ReasonScopeUnproven, "the dconf writer's environment is incomplete or belongs to another process")
	}
	// The process ID may have been reused while its environment was read.
	if again, err := s.conn.NameOwner(ctx, writerName); err != nil || again != owner {
		return refuse(ReasonScopeUnproven, "the dconf writer changed while it was inspected")
	}
	if s.writer, err = resolveNamespace(sessionbus.ParseEnvironment(strings.Split(string(process.Environ), "\x00")), "the dconf writer"); err != nil {
		return err
	}
	if !sessionbus.SameDirectory(s.reader.configRoot, s.writer.configRoot) {
		return refuse(ReasonScopeUnproven, "the dconf writer and this process use different configuration directories").
			Fix("run the command from the desktop session's own environment")
	}
	s.owner = owner
	return nil
}

// childEnvironment is everything that the commands see. It holds only what they
// resolve their database, schemas and bus from, so a loader, module or debug
// variable of this process cannot change what they load or print. The data
// directories are the writer's, because a schema in this process's own could
// answer for the session's.
func (s *session) childEnvironment() []string {
	env := []string{
		"LC_ALL=C", "DBUS_SESSION_BUS_ADDRESS=" + s.address, "HOME=" + s.reader.home,
		"XDG_CONFIG_HOME=" + s.reader.configRoot, "XDG_RUNTIME_DIR=" + s.reader.runtimeDir,
	}
	for _, name := range []string{"XDG_DATA_HOME", "XDG_DATA_DIRS"} {
		if value := s.writer.env[name]; value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// prove checks the profile, the database, the schema and the locks. Read and
// Write both call it, so a write never relies on what an earlier read proved.
func (s *session) prove(ctx context.Context) error {
	if err := s.proveProfile(); err != nil {
		return err
	}
	if err := checkDatabase(s.reader.database); err != nil {
		return err
	}
	if !s.undo {
		if err := s.proveSchema(ctx); err != nil {
			return err
		}
	}
	return s.proveUnlocked(ctx)
}

// proveUnlocked refuses a target that a system database locks. dconf then hides
// the user's entry from the session and refuses a write of it. `list-locks DIR`
// omits a lock on a directory above DIR, so the list starts at the root. dconf 51
// lists a lock on a directory but does not enforce it; the engine still honours it.
func (s *session) proveUnlocked(ctx context.Context) error {
	out, err := s.run(ctx, []string{s.dconf, "list-locks", "/"})
	if err != nil || out.ExitCode != 0 {
		return commandFailed("list-locks", out, err)
	}
	for _, lock := range strings.Split(string(out.Stdout), "\n") {
		if lock == s.key() || strings.HasSuffix(lock, "/") && strings.HasPrefix(s.key(), lock) {
			return refuse(ReasonProfileUnsupported, fmt.Sprintf("the administrator locked %s %s with the dconf lock %s", s.target.Schema, s.target.Key, lock)).
				Fix("ask the administrator to remove the lock").Or("keep the current value")
		}
	}
	return nil
}

// proveProfile requires that the session uses the system profile, in the shape
// that checkSystemProfile accepts, or dconf's fallback. No other profile may exist
// for the reader or the writer. The writer ignores profiles; its environment
// stands in for the session clients that read through one. Every command runs with
// the writer's XDG_DATA_DIRS, so only the writer's data directories can hold one.
func (s *session) proveProfile() error {
	candidates := []string{filepath.Join(s.host.RuntimeProfileDir, strconv.Itoa(s.host.UID))}
	for _, ns := range []namespace{s.reader, s.writer} {
		if _, set := ns.env["DCONF_PROFILE"]; set {
			return refuse(ReasonProfileUnsupported, "DCONF_PROFILE is set for "+ns.who).Fix("unset DCONF_PROFILE and log in again")
		}
		candidates = append(candidates, filepath.Join(ns.runtimeDir, "dconf", "profile"))
	}
	dataDirProfiles, err := s.writer.dataDirProfiles()
	if err != nil {
		return err
	}
	candidates = append(candidates, dataDirProfiles...)
	for _, candidate := range candidates {
		_, err := os.Lstat(candidate)
		if err == nil {
			return refuse(ReasonProfileUnsupported, "a custom dconf profile exists, and only the system profile "+s.host.SystemProfile+" is supported").Fix("remove the custom profile")
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return refuse(ReasonScopeUnproven, "cannot rule out a custom dconf profile").Because(err)
		}
	}
	return s.checkSystemProfile()
}

// maxProfileBytes is far above a profile that a distribution ships.
const maxProfileBytes = 64 << 10

var systemDatabase = regexp.MustCompile(`^system-db:[A-Za-z0-9._-]+$`)

// checkSystemProfile accepts a missing file, or one that names the user database
// "user" first and then only system databases. The session then writes the
// database that the engine manages. dconf resolves the rest: it reports the locks,
// and readValue leaves the system databases out. Only the distribution's own dconf
// can report the locks: a build with another prefix can look for the databases
// elsewhere, and its empty list would hide an administrator's lock.
func (s *session) checkSystemProfile() error {
	name := s.host.SystemProfile
	file, err := openRegular(name, "the dconf profile "+name, ReasonProfileUnsupported)
	if err != nil || file == nil {
		return err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxProfileBytes+1))
	if err != nil {
		return refuse(ReasonProfileUnsupported, "cannot read the dconf profile "+name).Because(err)
	}
	unsupported := refuse(ReasonProfileUnsupported, "the dconf profile "+name+" has another form than user-db:user followed by system databases").
		Fix("change the profile to that form")
	if len(content) > maxProfileBytes {
		return unsupported
	}
	userFirst, systemDatabases := false, false
	for _, line := range strings.Split(string(content), "\n") {
		line, _, _ = strings.Cut(line, "#")
		// Exactly the white space that dconf trims; TrimSpace trims more.
		line = strings.Trim(line, " \t\r\f")
		switch {
		case line == "":
		case !userFirst && line == "user-db:user":
			userFirst = true
		case !userFirst || !systemDatabase.MatchString(line):
			return unsupported
		default:
			systemDatabases = true
		}
	}
	if !userFirst {
		return unsupported
	}
	if systemDatabases && filepath.Dir(s.dconf) != s.host.SystemToolDir {
		return refuse(ReasonScopeUnproven, "the dconf command is not the distribution's own, so it cannot report the locks of the system databases").
			Fix("install the distribution's dconf package")
	}
	return nil
}

func (s *session) proveSchema(ctx context.Context) error {
	out, err := s.run(ctx, []string{s.gsettings, "range", s.target.Schema, s.target.Key})
	if err != nil {
		return commandFailed("range", out, err)
	}
	if out.ExitCode != 0 || string(out.Stdout) != "type b\n" {
		return refuse(ReasonSchemaUnavailable, fmt.Sprintf("%s %s is not an installed boolean key", s.target.Schema, s.target.Key))
	}
	out, err = s.run(ctx, []string{s.gsettings, "list-schemas", "--print-paths"})
	if err != nil || out.ExitCode != 0 {
		return commandFailed("list-schemas", out, err)
	}
	for _, line := range strings.Split(string(out.Stdout), "\n") {
		if line == s.target.Schema+" "+s.target.Path {
			return nil
		}
	}
	return refuse(ReasonSchemaUnavailable, fmt.Sprintf("%s is not installed at %s", s.target.Schema, s.target.Path))
}

// readUserEntry returns what `dconf read` prints for the user's own entry. Under
// the session's profile the command prints the effective value, which a system
// database can supply, and it has no option for the user's entry. So this one
// read uses a private profile that names only the user database.
func (s *session) readUserEntry(ctx context.Context) (string, error) {
	profile, err := os.CreateTemp(s.reader.runtimeDir, "endstate-dconf-profile-*")
	if err != nil {
		return "", refuse(ReasonRuntimeUnavailable, "cannot create a file in the user runtime directory").Because(err)
	}
	defer os.Remove(profile.Name())
	_, err = profile.WriteString("user-db:user\n")
	if err := errors.Join(err, profile.Close()); err != nil {
		return "", refuse(ReasonRuntimeUnavailable, "cannot write a file in the user runtime directory").Because(err)
	}
	userOnly := "DCONF_PROFILE=" + profile.Name()
	// dconf ignores a profile that it cannot open and then reads no database, with
	// exit code 0. Every directory is locked in that state, so an empty list proves
	// that an empty read comes from the user database.
	out, err := s.run(ctx, []string{s.dconf, "list-locks", "/"}, userOnly)
	if err != nil || out.ExitCode != 0 {
		return "", commandFailed("list-locks", out, err)
	}
	if len(out.Stdout) != 0 {
		return "", refuse(ReasonScopeUnproven, "dconf did not open the user database on its own")
	}
	out, err = s.run(ctx, []string{s.dconf, "read", s.key()}, userOnly)
	if err != nil || out.ExitCode != 0 {
		return "", commandFailed("read", out, err)
	}
	return string(out.Stdout), nil
}

// readValue accepts exactly the three outputs a boolean key can produce.
// Anything else is a raw value of another type and never becomes absence.
func (s *session) readValue(ctx context.Context) (desktopsettings.Value, error) {
	entry, err := s.readUserEntry(ctx)
	if err != nil {
		return desktopsettings.Value{}, err
	}
	switch entry {
	case "":
		return desktopsettings.Value{Type: "boolean"}, nil
	case "true\n", "false\n":
		value := entry == "true\n"
		return desktopsettings.Value{Type: "boolean", Present: true, Value: &value}, nil
	}
	return desktopsettings.Value{}, refuse(ReasonValueUnsupported, fmt.Sprintf("%s %s holds a value that is not a boolean", s.target.Schema, s.target.Key))
}

func noSession(detail string, err error) *Error {
	return refuse(ReasonRuntimeUnavailable, detail).NoSession(err).Fix("log in to a GNOME session")
}

func missingCommand(name string, err error) *Error {
	return refuse(ReasonRuntimeUnavailable, "the "+name+" command is not installed").Because(err).Fix("install the dconf command line tools and GLib's gsettings")
}

func commandFailed(subcommand string, out Output, err error) *Error {
	if err != nil {
		return refuse(ReasonRuntimeUnavailable, "cannot run "+subcommand).Because(err)
	}
	return refuse(ReasonRuntimeUnavailable, fmt.Sprintf("%s failed with exit code %d", subcommand, out.ExitCode))
}

// checkDatabase gates every empty read. Only a missing database means absence.
// The writer renames a database whose first 24 bytes it rejects and continues
// with an empty one, and it replaces a symbolic link instead of writing through
// it, so Endstate refuses both before any command runs. Tables behind an
// accepted header are not parsed: dconf and its session clients share one reader.
func checkDatabase(database string) error {
	file, err := openRegular(database, "the dconf user database", ReasonDatabaseUnavailable)
	if err != nil || file == nil {
		return err
	}
	defer file.Close()
	// gvdb header: 8 signature bytes (either byte order), then a zero version word.
	var header [24]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return refuse(ReasonDatabaseUnavailable, "the dconf user database header is unreadable or short").Because(err)
	}
	signature := string(header[:8])
	if (signature != "GVariant" && signature != "raVGtnai") || !bytes.Equal(header[8:12], []byte{0, 0, 0, 0}) {
		return refuse(ReasonDatabaseUnavailable, "the dconf writer would reject the user database header")
	}
	return nil
}

// openRegular opens a regular file without following a link in its last element.
// A missing file is nil without an error.
func openRegular(name, what string, reason Reason) (*os.File, error) {
	info, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, refuse(reason, "cannot inspect "+what).Because(err)
	}
	if !info.Mode().IsRegular() {
		return nil, refuse(reason, what+" is not a regular file")
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, refuse(reason, "cannot read "+what).Because(err)
	}
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		file.Close()
		return nil, refuse(reason, what+" changed while it was opened")
	}
	return file, nil
}

// namespace is one environment's resolved view of the paths that decide which
// dconf database and profile it uses. Paths follow GLib: values are absolute.
type namespace struct {
	who                          string
	env                          map[string]string
	home, configRoot, runtimeDir string
	database                     string
}

// resolveNamespace applies the engine's ${xdg.config} rule. GLib differs from
// it for a relative XDG_CONFIG_HOME (GLib uses it, the rule ignores it) and for
// an unset HOME (GLib asks the password database), so both are refused.
func resolveNamespace(env map[string]string, who string) (namespace, error) {
	ns := namespace{who: who, env: env, home: env["HOME"], runtimeDir: env["XDG_RUNTIME_DIR"]}
	if !path.IsAbs(ns.home) {
		return ns, refuse(ReasonScopeUnproven, "HOME is unset or relative for "+who)
	}
	if raw := env["XDG_CONFIG_HOME"]; raw != "" && !path.IsAbs(raw) {
		return ns, refuse(ReasonScopeUnproven, "XDG_CONFIG_HOME is relative for "+who)
	}
	if !path.IsAbs(ns.runtimeDir) {
		return ns, refuse(ReasonRuntimeUnavailable, "XDG_RUNTIME_DIR is unset or relative for "+who).Fix("log in to a GNOME session")
	}
	environment := config.PathEnvironment{GOOS: "linux", Home: ns.home, Env: map[string]string{"XDG_CONFIG_HOME": env["XDG_CONFIG_HOME"]}}
	var err error
	if ns.configRoot, err = config.ResolveEnginePath("${xdg.config}", environment); err != nil {
		return ns, refuse(ReasonScopeUnproven, "cannot resolve the configuration directory for "+who).Because(err)
	}
	if ns.database, err = config.ResolveEnginePath(desktopsettings.UserDatabaseCoordinate, environment); err != nil {
		return ns, refuse(ReasonScopeUnproven, "cannot resolve the dconf user database for "+who).Because(err)
	}
	return ns, nil
}

// dataDirProfiles lists the profile files dconf may read from the data directories.
func (ns namespace) dataDirProfiles() ([]string, error) {
	var candidates []string
	dataDirs := ns.env["XDG_DATA_DIRS"]
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	for _, dir := range strings.Split(dataDirs, ":") {
		// GLib keeps an empty entry, which dconf then resolves against the working directory.
		if !path.IsAbs(dir) {
			return nil, refuse(ReasonScopeUnproven, "XDG_DATA_DIRS holds an empty or relative entry for "+ns.who).Fix("remove it from XDG_DATA_DIRS")
		}
		candidates = append(candidates, filepath.Join(dir, "dconf", "profile", "user"))
	}
	return candidates, nil
}
