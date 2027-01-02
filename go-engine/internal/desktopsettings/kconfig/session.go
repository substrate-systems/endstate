// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

const (
	systemdName     = "org.freedesktop.systemd1"
	plasmaShellName = "org.kde.plasmashell"
)

// reader is the program that reads a file: its name on the session bus, and the
// name a result shows to the user.
type reader struct{ busName, label string }

var (
	kwin       = reader{"org.kde.KWin", "KWin"}
	powerDevil = reader{"org.kde.Solid.PowerManagement", "PowerDevil"}
)

// readers names the program that reads each supported file. The reader is a
// fact about that file: kwinrc, kscreenlockerrc and kdeglobals share the KWin
// session proof by decision 31, and powerdevilrc has PowerDevil's own. KWin reads
// kcminputrc on Wayland. Task 10.14 confirms each binding, and PowerDevil's bus name,
// on a live session, while plasmarc has another reader. A file without an entry has
// no proven reader, so the backend refuses it until its own binding is reviewed.
var readers = map[string]reader{"kwinrc": kwin, "kscreenlockerrc": kwin, "kdeglobals": kwin, keyboardFile: kwin, "powerdevilrc": powerDevil}

// keyboardFile holds the repeat of keys. KWin watches it on Wayland and takes a change
// at once, but only from a writer that announces it. Under X11 only the next sign-in
// reads it.
const keyboardFile = "kcminputrc"

// AnnouncesChange reports whether a write of file tells its reader at once, so that the value
// waits only where Observation.NextSignIn says so.
func AnnouncesChange(file string) bool { return file == keyboardFile }

// ReaderLabel names the program that reads file, for a result that says when a
// written value takes effect. An unreviewed file has no reader to name.
func ReaderLabel(file string) (string, bool) {
	r, ok := readers[file]
	return r.label, ok
}

// tierInfo is what the proven Plasma major decides: which writer tool runs and
// how Qt treats a relative path in the session's environment.
type tierInfo struct {
	major int
	// tool is the writer command's name; a write looks it up.
	tool string
	// ignoresRelative is true when Qt ignores a relative XDG_CONFIG_HOME and
	// skips a relative XDG_CONFIG_DIRS entry, as the engine's own rule does.
	ignoresRelative bool
	// full is true when the tier serves every reviewed target. An integer, a
	// string and a nested group need kwriteconfig6's "--" and repeated --group,
	// and the write policy of kdeglobals and kcminputrc rests on how kwriteconfig6
	// writes a deletion marker. Nothing proves either for kwriteconfig5, so the Plasma 5
	// tier serves only a top-level boolean outside these two files.
	full bool
}

// serves reports whether the tier can read and write the target.
func (t tierInfo) serves(target desktopsettings.Target) bool {
	return t.full || (target.Type == "boolean" && len(target.Subgroups) == 0 && target.File != "kdeglobals" && target.File != keyboardFile)
}

// tiers holds the Plasma majors this boundary supports, keyed by the text of
// KDE_SESSION_VERSION. Qt 6 is checked against qtbase 6.8; Qt 5 is not, so
// that tier refuses a relative path instead of guessing how Qt reads it.
var tiers = map[string]tierInfo{
	"5": {major: 5, tool: "kwriteconfig5"},
	"6": {major: 6, tool: "kwriteconfig6", ignoresRelative: true, full: true},
}

// session is one proven view of the desktop: the bus connection, the program
// that reads the target file, and the paths and tool that follow from it.
// Every Read and Write opens its own, so nothing is trusted across calls.
type session struct {
	host       Host
	target     desktopsettings.Target
	conn       Conn
	bus        string // the address of conn
	owner      string
	reader     string
	tier       int
	tool       string
	version    string
	scope      string
	home       string
	configRoot string
	userPath   string
	systemDirs []string
	skipKderc  bool
	undo       bool
	nextSignIn bool // as Observation.NextSignIn
}

func (s *session) close() {
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

// session starts an unproven session for a target whose reader is reviewed.
func (b *Backend) session(target desktopsettings.Target) (*session, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	// A leading dash would make a positional argument a command option.
	if target.File == "" || strings.HasPrefix(target.Key, "-") || slices.ContainsFunc(target.Groups(), func(group string) bool { return strings.HasPrefix(group, "-") }) {
		return nil, fmt.Errorf("invalid KConfig target")
	}
	reviewed, ok := readers[target.File]
	if !ok {
		return nil, refuse(desktopsettings.ReasonProfileUnsupported, target.File+" has no reviewed reader process, so its session cannot be proven")
	}
	return &session{host: b.host, target: target, reader: reviewed.busName, undo: b.undo}, nil
}

// connect opens the session bus, which the caller closes with the session.
func (s *session) connect(ctx context.Context) error {
	address, err := sessionbus.Address(s.host.Environ())
	if err != nil {
		return noSession("no existing user session bus", err)
	}
	conn, err := s.host.Connect(ctx, address)
	if errors.Is(err, sessionbus.ErrNoSessionBus) {
		return noSession("no existing user session bus", err)
	}
	if err != nil {
		return refuse(desktopsettings.ReasonRuntimeUnavailable, "the user session bus exists but does not work: "+err.Error()).Because(err).Fix("log out and in again")
	}
	s.conn, s.bus = conn, address
	return nil
}

// live returns the environment and the tier of the Plasma session that runs.
func (s *session) live(ctx context.Context) (map[string]string, tierInfo, error) {
	if err := s.connect(ctx); err != nil {
		return nil, tierInfo{}, err
	}
	major, version, err := s.kwinRelease(ctx)
	if err != nil {
		return nil, tierInfo{}, err
	}
	s.version = version
	return s.provePlasma(ctx, major, version)
}

// open proves that the program which reads the target file uses the same
// configuration directory as this process, and finds the writer tool for its
// Plasma major. It never starts a program or a session. An undo without a Plasma
// session proves the directory of this process instead, with the Plasma 6 tool.
func (b *Backend) open(ctx context.Context, target desktopsettings.Target) (_ *session, err error) {
	s, err := b.session(target)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	own := sessionbus.ParseEnvironment(b.host.Environ())
	source, tier, err := s.live(ctx)
	if s.undo && errors.Is(err, desktopsettings.ErrNoSession) {
		source, tier, err = own, tiers["6"], nil
		s.reader, s.owner = "this process", ""
	}
	if err != nil {
		var refusal *desktopsettings.Error
		if s.undo && errors.As(err, &refusal) && refusal.Remediation == "" {
			// An undo needs no session, so it can go on without the one that proves nothing.
			refusal.Fix("log out of Plasma, then run the command from a text login or over ssh")
		}
		return nil, err
	}
	s.tier, s.tool = tier.major, tier.tool
	// Refused before any command runs, for a read as for a write: a target that
	// cannot be changed here must not be captured as if it could be restored.
	if !tier.serves(target) {
		return nil, refuse(desktopsettings.ReasonProfileUnsupported, fmt.Sprintf("the Plasma %d session supports only top-level boolean KConfig targets outside kdeglobals and kcminputrc, and %s is not one", tier.major, target.Identity())).
			Fix("use a Plasma 6 session")
	}
	if s.home, s.configRoot, err = resolveRoot(own, "this process"); err != nil {
		return nil, err
	}
	s.userPath = filepath.Join(s.configRoot, target.File)
	if err = s.proveNamespace(source, tier); err != nil {
		return nil, err
	}
	if !s.undo {
		if err = s.proveSchema(source["XDG_DATA_DIRS"]); err != nil {
			return nil, err
		}
	}
	s.nextSignIn = target.File == keyboardFile && source["XDG_SESSION_TYPE"] != "wayland"
	s.scope = fmt.Sprintf("kconfig:user;uid=%d;config=%s", b.host.UID, s.configRoot)
	return s, nil
}

// provePlasma requires that the program which reads the target file belongs to a
// Plasma session of the major that KWin states, and returns its environment.
func (s *session) provePlasma(ctx context.Context, major, version string) (map[string]string, tierInfo, error) {
	source, err := s.proveReader(ctx)
	if err != nil {
		return nil, tierInfo{}, err
	}
	text := source["KDE_SESSION_VERSION"]
	if text == "" {
		return nil, tierInfo{}, noSession("the session is not a Plasma session (KDE_SESSION_VERSION is unset)", nil)
	}
	if major != text {
		return nil, tierInfo{}, refuse(desktopsettings.ReasonScopeUnproven, "KWin "+version+" runs in a session that states Plasma "+text)
	}
	tier, supported := tiers[text]
	// An undo follows no release range, so an upgrade does not strand a value.
	if !supported && s.undo {
		tier, supported = tiers["6"], true
	}
	if !supported {
		return nil, tierInfo{}, refuse(desktopsettings.ReasonProfileUnsupported, "this is a Plasma "+major+" session, and Endstate supports Plasma 5 and 6").Fix("update Endstate")
	}
	return source, tier, nil
}

func noSession(detail string, err error) *desktopsettings.Error {
	return refuse(desktopsettings.ReasonRuntimeUnavailable, detail).NoSession(err).Fix("log in to a Plasma session")
}

// proveReader finds the program that reads the target file and returns its
// initial environment. The owner is looked up without activation, because a
// session that is not running must not be started to be read.
func (s *session) proveReader(ctx context.Context) (map[string]string, error) {
	owner, err := s.conn.NameOwner(ctx, s.reader)
	if errors.Is(err, ErrNoOwner) {
		return nil, noSession("no program owns "+s.reader+" on the session bus", err)
	}
	if err != nil {
		return nil, refuse(desktopsettings.ReasonRuntimeUnavailable, "the bus did not name the owner of "+s.reader).Because(err).Fix("log in to a Plasma session")
	}
	credentials, err := s.conn.Credentials(ctx, owner)
	if err != nil {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, "the bus did not identify "+s.reader).Because(err)
	}
	if int64(credentials.UID) != int64(s.host.UID) {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, s.reader+" runs as another user")
	}
	process, err := s.host.Process(credentials.PID)
	if err != nil {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, "cannot read the process of "+s.reader).Because(err)
	}
	if process.UID != credentials.UID {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, "the process of "+s.reader+" belongs to another user than the bus reports")
	}
	source := process
	if process.EnvironDenied {
		if source, err = s.parentEnvironment(ctx, credentials, process); err != nil {
			return nil, err
		}
	}
	// A truncated environment may hide the variable that moves a directory.
	if source.Truncated {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, "the environment of "+s.reader+" is incomplete")
	}
	// The process ID may have been reused while its environment was read.
	if again, err := s.conn.NameOwner(ctx, s.reader); err != nil || again != owner {
		return nil, refuse(desktopsettings.ReasonScopeUnproven, s.reader+" changed while it was inspected")
	}
	s.owner = owner
	return sessionbus.ParseEnvironment(strings.Split(string(source.Environ), "\x00")), nil
}

// kwinVersion is the line of KWin's support information that states its release.
// KWin prints the line untranslated.
var kwinVersion = regexp.MustCompile(`(?m)^KWin version: ([0-9]+)((?:\.[0-9]+)+)$`)

// kwinRelease asks the running KWin for its release and its major, which are those of
// the Plasma session. KDE_SESSION_VERSION names only the major. The rest of the
// support information describes the machine, so nothing else of it is kept. A session
// without KWin, or whose owner of the name offers no support information, is no
// Plasma session that states a release, whichever program reads the file.
func (s *session) kwinRelease(ctx context.Context) (major, version string, err error) {
	owner, err := s.conn.NameOwner(ctx, kwin.busName)
	if errors.Is(err, ErrNoOwner) {
		return "", "", noSession("KWin does not run on the session bus", err)
	}
	if err != nil {
		return "", "", refuse(desktopsettings.ReasonRuntimeUnavailable, "the bus did not name the owner of "+kwin.busName).Because(err).Fix("log in to a Plasma session")
	}
	text, err := s.conn.TextCall(ctx, owner, "/KWin", kwin.busName+".supportInformation")
	if errors.Is(err, sessionbus.ErrNotProvided) {
		return "", "", noSession("the window manager that runs is not KWin", err)
	}
	if err != nil {
		return "", "", refuse(desktopsettings.ReasonScopeUnproven, "KWin did not state its version").Because(err)
	}
	match := kwinVersion.FindStringSubmatch(text)
	if match == nil {
		return "", "", refuse(desktopsettings.ReasonScopeUnproven, "KWin did not state a release version")
	}
	return match[1], match[1] + match[2], nil
}

// parentEnvironment returns the parent of a reader whose own environment the
// kernel refuses to its user. KWin's Wayland binary carries a file capability,
// which makes /proc deny that read, so its parent, which started it, stands in.
// The parent must have the same user and stay the parent, and must not be the
// systemd user manager, whose copy of the environment can be stale.
func (s *session) parentEnvironment(ctx context.Context, credentials Credentials, child Process) (Process, error) {
	parent, err := s.host.Process(child.Parent)
	if err != nil {
		return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "cannot read the parent of "+s.reader).Because(err)
	}
	if child.Parent == 0 || parent.UID != credentials.UID || parent.EnvironDenied {
		return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "the environment of "+s.reader+" and of its parent are both unreadable")
	}
	manager, err := s.conn.NameOwner(ctx, systemdName)
	switch {
	case err == nil:
		managerCredentials, credErr := s.conn.Credentials(ctx, manager)
		if credErr != nil {
			return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "the bus did not identify the systemd user manager").Because(credErr)
		}
		if managerCredentials.PID == child.Parent {
			return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "the parent of "+s.reader+" is the systemd user manager, whose environment can be stale")
		}
	case !errors.Is(err, ErrNoOwner):
		return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "cannot tell whether the parent of "+s.reader+" is the systemd user manager").Because(err)
	}
	if again, err := s.host.Process(credentials.PID); err != nil || again.Parent != child.Parent || again.UID != credentials.UID {
		return Process{}, refuse(desktopsettings.ReasonScopeUnproven, "the parent of "+s.reader+" changed while it was inspected")
	}
	return parent, nil
}

// proveNamespace requires that the reader resolves the directory this process
// resolves, and takes the cascade's system directories from the reader.
func (s *session) proveNamespace(source map[string]string, tier tierInfo) error {
	if raw := source["XDG_CONFIG_HOME"]; raw != "" && !path.IsAbs(raw) && !tier.ignoresRelative {
		return refuse(desktopsettings.ReasonScopeUnproven, "XDG_CONFIG_HOME is relative for "+s.reader)
	}
	_, theirs, err := resolveRoot(source, s.reader)
	if err != nil {
		return err
	}
	if !sessionbus.SameDirectory(s.configRoot, theirs) {
		return refuse(desktopsettings.ReasonScopeUnproven, "the desktop and this process use different configuration directories").
			Fix("run the command from the desktop session's own environment")
	}
	if raw := source["XDG_CONFIG_DIRS"]; raw != "" {
		for _, dir := range strings.Split(raw, ":") {
			if path.IsAbs(dir) {
				s.systemDirs = append(s.systemDirs, dir)
			} else if !tier.ignoresRelative {
				return refuse(desktopsettings.ReasonScopeUnproven, "XDG_CONFIG_DIRS holds an empty or relative entry for "+s.reader)
			}
		}
	}
	// Qt falls back to its default when the variable leaves no usable entry,
	// including when Qt 6 skipped every entry for being relative.
	if len(s.systemDirs) == 0 && s.host.SystemConfigDir != "" {
		s.systemDirs = []string{s.host.SystemConfigDir}
	}
	// KConfig tests that the variable is set, not that it has a value.
	_, s.skipKderc = source["KDE_SKIP_KDERC"]
	return nil
}

// resolveRoot applies the engine's ${xdg.config} rule, which ignores a relative
// XDG_CONFIG_HOME as Qt 6 does. An unset HOME is refused, because Qt would
// consult the password database and the rule would not.
func resolveRoot(env map[string]string, who string) (home, root string, err error) {
	home = env["HOME"]
	if !path.IsAbs(home) {
		return "", "", refuse(desktopsettings.ReasonScopeUnproven, "HOME is unset or relative for "+who)
	}
	environment := config.PathEnvironment{GOOS: "linux", Home: home, Env: map[string]string{"XDG_CONFIG_HOME": env["XDG_CONFIG_HOME"]}}
	if root, err = config.ResolveEnginePath(desktopsettings.ConfigCoordinate, environment); err != nil {
		return "", "", refuse(desktopsettings.ReasonScopeUnproven, "cannot resolve the configuration directory for "+who).Because(err)
	}
	return home, root, nil
}
