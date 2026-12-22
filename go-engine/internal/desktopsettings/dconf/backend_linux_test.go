// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf/dconftest"
	"github.com/Artexis10/endstate/go-engine/internal/sessionbus"
)

var clockTarget = desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"}

const clockKey = "/org/gnome/desktop/interface/clock-show-date"

func boolean(present bool, value bool) desktopsettings.Value {
	v := desktopsettings.Value{Type: "boolean", Present: present}
	if present {
		v.Value = &value
	}
	return v
}

func read(s *dconftest.Session) (desktopsettings.Observation, error) {
	return dconf.New(s.Host()).Read(context.Background(), clockTarget)
}

func write(s *dconftest.Session, scope string, value desktopsettings.Value) error {
	return dconf.New(s.Host()).Write(context.Background(), clockTarget, scope, value)
}

// refused fails unless err is the scoped unavailable refusal with this reason
// and the fake session saw no command outside the fixed argument vectors.
func refused(t *testing.T, s *dconftest.Session, err error, reason dconf.Reason) {
	t.Helper()
	var refusal *dconf.Error
	if !errors.As(err, &refusal) || refusal.Reason != reason || !errors.Is(err, desktopsettings.ErrUnavailable) {
		t.Fatalf("want unavailable %s, got %v", reason, err)
	}
	if strings.Contains(err.Error(), s.Home) || strings.Contains(err.Error(), s.Runtime) {
		t.Fatal("desktop refusal disclosed the private session directory")
	}
	if len(s.Rejected) != 0 {
		t.Fatalf("unexpected commands: %q", s.Rejected)
	}
}

// refusesReadAndWrite proves a refusal blocks inspection and also every mutation.
func refusesReadAndWrite(t *testing.T, s *dconftest.Session, scope string, reason dconf.Reason) {
	t.Helper()
	_, err := read(s)
	refused(t, s, err, reason)
	refused(t, s, write(s, scope, boolean(true, false)), reason)
	if s.Writes != 0 {
		t.Fatalf("refused session still wrote %d times", s.Writes)
	}
}

// An empty read is inheritance only when the user database is missing or sound,
// and an explicit false must stay distinct from it.
func TestGSettingsUserOverrideVersusDefault(t *testing.T) {
	s := dconftest.New(t)
	absentWithoutDatabase, err := read(s)
	if err != nil || absentWithoutDatabase.User.Present || absentWithoutDatabase.Version != "51.2" {
		t.Fatalf("missing database: %+v %v", absentWithoutDatabase, err)
	}
	s.WriteDatabase(dconftest.ValidHeader())
	for _, test := range []struct {
		stored string
		want   desktopsettings.Value
	}{
		{"", boolean(false, false)},
		{"false", boolean(true, false)},
		{"true", boolean(true, true)},
	} {
		delete(s.Values, clockKey)
		if test.stored != "" {
			s.Values[clockKey] = test.stored
		}
		observed, err := read(s)
		if err != nil || !observed.User.Equal(test.want) || observed.Scope != absentWithoutDatabase.Scope {
			t.Fatalf("stored %q: %+v %v", test.stored, observed, err)
		}
	}
}

// Absence must reset the override: writing false would turn inheritance into a pin.
func TestGSettingsRevertRestoresAbsence(t *testing.T) {
	s := dconftest.New(t)
	scope := mustScope(t, s)
	if err := write(s, scope, boolean(true, false)); err != nil || s.Values[clockKey] != "false" {
		t.Fatalf("write false: %v %v", err, s.Values)
	}
	if err := write(s, scope, boolean(false, false)); err != nil {
		t.Fatal(err)
	}
	if _, stillSet := s.Values[clockKey]; stillSet || s.Writes != 2 {
		t.Fatalf("absence left the override: %v writes=%d", s.Values, s.Writes)
	}
	if err := write(s, "another-scope", boolean(true, true)); !errors.Is(err, desktopsettings.ErrConflict) || s.Writes != 2 {
		t.Fatalf("write under a foreign scope: %v writes=%d", err, s.Writes)
	}
}

func mustScope(t *testing.T, s *dconftest.Session) string {
	t.Helper()
	observed, err := read(s)
	if err != nil {
		t.Fatal(err)
	}
	return observed.Scope
}

// GSettings stays boolean-only: an integer must be refused before any command
// runs, not dereferenced as a boolean.
func TestDconfWriteRefusesAnIntegerValue(t *testing.T) {
	s := dconftest.New(t)
	scope := mustScope(t, s)
	n := int64(5)
	if err := write(s, scope, desktopsettings.Value{Type: "integer", Present: true, Integer: &n}); err == nil || s.Writes != 0 {
		t.Fatalf("an integer reached the dconf writer: %v writes=%d", err, s.Writes)
	}
}

// A raw value of another type must never be read as absence, or apply would overwrite it.
func TestDconfReportsStoredValueOfAnotherTypeAsUnsupported(t *testing.T) {
	s := dconftest.New(t)
	s.Values[clockKey] = "'yes'"
	_, err := read(s)
	var refusal *dconf.Error
	if !errors.Is(err, desktopsettings.ErrUnsupported) || !errors.As(err, &refusal) || refusal.Reason != dconf.ReasonValueUnsupported || errors.Is(err, desktopsettings.ErrUnavailable) {
		t.Fatalf("want unsupported value, got %v", err)
	}
}

// The dconf writer renames a rejected database and replaces a symbolic link, so
// both must stop a write before it runs. A byte-swapped signature is accepted.
func TestDconfChecksDatabaseHeaderBeforeTrustingAnEmptyRead(t *testing.T) {
	header := func(signature string, version byte) []byte {
		return append(append([]byte(signature), version, 0, 0, 0), make([]byte, 12)...)
	}
	for _, test := range []struct {
		name    string
		content []byte
		ok      bool
	}{
		{"valid", header("GVariant", 0), true},
		{"valid byte swapped", header("raVGtnai", 0), true},
		{"short", header("GVariant", 0)[:23], false},
		{"unknown signature", header("NotGvdb!", 0), false},
		{"nonzero version", header("GVariant", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			s.WriteDatabase(test.content)
			if test.ok {
				if _, err := read(s); err != nil {
					t.Fatal(err)
				}
				return
			}
			refusesReadAndWrite(t, s, scope, dconf.ReasonDatabaseUnavailable)
		})
	}
	t.Run("symbolic link", func(t *testing.T) {
		s := dconftest.New(t)
		scope := mustScope(t, s)
		real := filepath.Join(t.TempDir(), "managed-user-db")
		if err := os.WriteFile(real, dconftest.ValidHeader(), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(s.Database()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, s.Database()); err != nil {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		refusesReadAndWrite(t, s, scope, dconf.ReasonDatabaseUnavailable)
	})
	t.Run("unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads any file")
		}
		s := dconftest.New(t)
		scope := mustScope(t, s)
		s.WriteDatabase(dconftest.ValidHeader())
		if err := os.Chmod(s.Database(), 0); err != nil {
			t.Fatal(err)
		}
		refusesReadAndWrite(t, s, scope, dconf.ReasonDatabaseUnavailable)
	})
}

// Validation mode moves XDG_CONFIG_HOME but leaves the session bus, so the
// session's writer would change the operator's real database.
func TestDconfRefusesWriterThatResolvesAnotherConfigDirectory(t *testing.T) {
	s := dconftest.New(t)
	scope := mustScope(t, s)
	sandbox := filepath.Join(t.TempDir(), "sandbox-xdg-config")
	for _, dir := range []string{sandbox, filepath.Join(s.Home, ".config")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.Reader["XDG_CONFIG_HOME"] = sandbox
	refusesReadAndWrite(t, s, scope, dconf.ReasonScopeUnproven)

	// A terminal that spells the default out is the same directory, not a mismatch.
	s.Reader["XDG_CONFIG_HOME"] = filepath.Join(s.Home, ".config") + "/"
	if _, err := read(s); err != nil {
		t.Fatalf("same directory spelled differently: %v", err)
	}
}

// Each row is one way the writer's identity or environment cannot be proven.
func TestDconfRefusesWhenWriterScopeCannotBeProven(t *testing.T) {
	other := uint32(1)
	for _, test := range []struct {
		name   string
		change func(*dconftest.Session)
	}{
		{"writer runs as another user", func(s *dconftest.Session) { s.WriterUID = 1000 }},
		{"process belongs to another user than the bus reported", func(s *dconftest.Session) { s.ProcessUID = &other }},
		{"environment truncated at the read bound", func(s *dconftest.Session) { s.TruncatedEnviron = true }},
		{"process unreadable", func(s *dconftest.Session) { s.ProcessErr = os.ErrPermission }},
		{"writer replaced while inspected", func(s *dconftest.Session) {
			inspections := 0
			s.OnProcess = func() { inspections++; s.Owner = fmt.Sprintf(":1.%d", 100+inspections) }
		}},
		{"relative XDG_CONFIG_HOME here", func(s *dconftest.Session) { s.Reader["XDG_CONFIG_HOME"] = "relative/config" }},
		{"relative XDG_CONFIG_HOME in the writer", func(s *dconftest.Session) { s.Writer["XDG_CONFIG_HOME"] = "relative/config" }},
		{"HOME unset here", func(s *dconftest.Session) { delete(s.Reader, "HOME") }},
		{"HOME unset in the writer", func(s *dconftest.Session) { delete(s.Writer, "HOME") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			test.change(s)
			refusesReadAndWrite(t, s, scope, dconf.ReasonScopeUnproven)
		})
	}
}

// A missing dependency or session scopes only the desktop lane and says how to fix it.
func TestDconfReportsMissingRuntimeWithRemediation(t *testing.T) {
	for _, test := range []struct {
		name string
		// noSession says that the refusal means "GNOME does not run here", which an
		// ordinary capture passes over, and not "GNOME runs but cannot be read".
		noSession bool
		change    func(*dconftest.Session)
	}{
		{"no dconf command", false, func(s *dconftest.Session) { s.MissingCommand["dconf"] = true }},
		{"no gsettings command", false, func(s *dconftest.Session) { s.MissingCommand["gsettings"] = true }},
		{"no session bus address", true, func(s *dconftest.Session) {
			delete(s.Reader, "DBUS_SESSION_BUS_ADDRESS")
			delete(s.Reader, "XDG_RUNTIME_DIR")
		}},
		{"no session bus", true, func(s *dconftest.Session) { s.NoBus = true }},
		{"a session bus that does not answer", false, func(s *dconftest.Session) { s.BusErr = context.DeadlineExceeded }},
		{"a remote login without a GNOME session", true, func(s *dconftest.Session) { s.ShellVersion = "" }},
		{"another desktop that owns the name of GNOME Shell", true, func(s *dconftest.Session) { s.ShellErr = sessionbus.ErrNotProvided }},
		{"a GNOME Shell that does not answer", false, func(s *dconftest.Session) { s.ShellErr = context.DeadlineExceeded }},
		{"no dconf service to activate", false, func(s *dconftest.Session) { s.NoService = true }},
		{"writer without a runtime directory", false, func(s *dconftest.Session) { delete(s.Writer, "XDG_RUNTIME_DIR") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			test.change(s)
			_, err := read(s)
			var refusal *dconf.Error
			if !errors.As(err, &refusal) || !errors.Is(err, desktopsettings.ErrUnavailable) || refusal.Reason != dconf.ReasonRuntimeUnavailable {
				t.Fatalf("want scoped runtime refusal, got %v", err)
			}
			if refusal.Remediation == "" {
				t.Fatalf("no remediation: %v", err)
			}
			if errors.Is(err, desktopsettings.ErrNoSession) != test.noSession {
				t.Fatalf("no session = %v, want %v: %v", !test.noSession, test.noSession, err)
			}
			if test.noSession && s.Starts != 0 {
				t.Fatal("started the dconf writer without a GNOME session")
			}
		})
	}
}

// The version range of a module decides before any other proof, so the release must
// not depend on one: no command runs, no service starts, no profile is read.
func TestDconfStatesTheReleaseWithoutAnyOtherProof(t *testing.T) {
	s := dconftest.New(t)
	s.ShellVersion, s.NoService, s.ProcessErr = "46.10", true, os.ErrPermission
	s.MissingCommand["dconf"], s.MissingCommand["gsettings"] = true, true
	s.Reader["DCONF_PROFILE"] = "custom"
	writeSystemProfile(t, s, "service-db:keyfile/user\n")
	version, err := desktopsettings.Release(context.Background(), dconf.New(s.Host()), clockTarget)
	if err != nil || version != "46.10" || s.Starts != 0 || len(s.Rejected) != 0 {
		t.Fatalf("Release = %q, %v after %d starts", version, err, s.Starts)
	}
	// A range compares numbers, so a pre-release counts as its major.
	s.ShellVersion = "51.rc"
	if version, err := desktopsettings.Release(context.Background(), dconf.New(s.Host()), clockTarget); err != nil || version != "51" {
		t.Fatalf("pre-release = %q, %v", version, err)
	}
	s.ShellErr = sessionbus.ErrNotProvided
	if _, err := desktopsettings.Release(context.Background(), dconf.New(s.Host()), clockTarget); !errors.Is(err, desktopsettings.ErrNoSession) {
		t.Fatalf("another desktop was taken for GNOME: %v", err)
	}
	s.ShellVersion, s.ShellErr, s.EmptyVersion = "", nil, true
	if _, err := desktopsettings.Release(context.Background(), dconf.New(s.Host()), clockTarget); !errors.Is(err, desktopsettings.ErrNoSession) {
		t.Fatalf("an owner with an empty version was taken for GNOME: %v", err)
	}
}

// Undo needs no GNOME session: dconf reads the database file and the bus starts its
// writer. The writer's scope and an administrator lock still decide.
func TestDconfUndoesAValueWithoutAGnomeSession(t *testing.T) {
	s := dconftest.New(t)
	scope := mustScope(t, s)
	if err := write(s, scope, boolean(true, true)); err != nil {
		t.Fatal(err)
	}
	s.ShellVersion, s.Schemas, s.KeyTypes = "", nil, nil
	s.MissingCommand["gsettings"] = true
	undo := desktopsettings.Undo(dconf.New(s.Host()))
	if observed, err := undo.Read(context.Background(), clockTarget); err != nil || observed.Scope != scope || !observed.User.Equal(boolean(true, true)) {
		t.Fatalf("read at rest: %+v %v", observed, err)
	}
	if err := undo.Write(context.Background(), clockTarget, scope, boolean(false, false)); err != nil || s.Values[clockKey] != "" {
		t.Fatalf("undo at rest: %v, value %q", err, s.Values[clockKey])
	}
	for name, test := range map[string]struct {
		change func(*dconftest.Session)
		reason dconf.Reason
	}{
		"administrator lock": {func(s *dconftest.Session) {
			writeSystemProfile(t, s, distributionProfile)
			s.Locks = []string{clockKey}
		}, dconf.ReasonProfileUnsupported},
		"writer with another configuration directory": {func(s *dconftest.Session) {
			s.Writer["XDG_CONFIG_HOME"] = filepath.Join(s.Home, "elsewhere")
		}, dconf.ReasonScopeUnproven},
	} {
		t.Run(name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			s.ShellVersion = ""
			test.change(s)
			refused(t, s, desktopsettings.Undo(dconf.New(s.Host())).Write(context.Background(), clockTarget, scope, boolean(true, true)), test.reason)
		})
	}
}

// A dconf from elsewhere can look for the system databases under another prefix, so
// its empty list of locks proves nothing. Without a system database there is none.
func TestDconfRefusesAForeignCommandUnderSystemDatabases(t *testing.T) {
	s := dconftest.New(t)
	s.ToolDir = "/opt/other/bin"
	scope := mustScope(t, s)
	writeSystemProfile(t, s, "user-db:user\n")
	if _, err := read(s); err != nil {
		t.Fatalf("refused a profile without a system database: %v", err)
	}
	writeSystemProfile(t, s, distributionProfile)
	refusesReadAndWrite(t, s, scope, dconf.ReasonScopeUnproven)
}

func writeSystemProfile(t *testing.T, s *dconftest.Session, content string) {
	t.Helper()
	if err := os.WriteFile(s.SystemProfile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// distributionProfile is the shape that a distribution ships in /etc.
const distributionProfile = "# system databases\n\nuser-db:user\nsystem-db:local\n  system-db:site # per site\nsystem-db:distro\n"

// A value from a system database is inheritance. Reading it as the user's would
// make capture pin it and revert write it instead of resetting.
func TestDconfReadsOnlyTheUserEntryUnderADistributionProfile(t *testing.T) {
	s := dconftest.New(t)
	writeSystemProfile(t, s, distributionProfile)
	s.Defaults[clockKey] = "true"
	inherited, err := read(s)
	if err != nil || inherited.User.Present {
		t.Fatalf("system default read as a user value: %+v %v", inherited, err)
	}
	for _, want := range []desktopsettings.Value{boolean(true, true), boolean(true, false), boolean(false, false)} {
		if err := write(s, inherited.Scope, want); err != nil {
			t.Fatal(err)
		}
		if observed, err := read(s); err != nil || !observed.User.Equal(want) {
			t.Fatalf("wrote %+v, read %+v %v", want, observed.User, err)
		}
	}
	if left, err := os.ReadDir(s.Runtime); err != nil || len(left) != 0 {
		t.Fatalf("files left in the runtime directory: %v %v", left, err)
	}
}

// Without the user database an empty read says nothing. Taking it as absence
// would make a rollback reset the value that the user had.
func TestDconfRefusesAnEmptyReadWhenDconfCannotOpenTheUserDatabase(t *testing.T) {
	s := dconftest.New(t)
	s.Values[clockKey] = "true"
	s.NamedProfileDenied = true
	_, err := read(s)
	refused(t, s, err, dconf.ReasonScopeUnproven)
}

// dconf refuses a write to a locked key and hides the user's entry, so the
// engine must stop before it and say who can change that.
func TestDconfRefusesASettingThatTheAdministratorLocked(t *testing.T) {
	for _, test := range []struct {
		lock   string
		refuse bool
	}{
		{clockKey, true},
		{clockTarget.Path, true},
		{"/org/gnome/desktop/", true},
		{clockKey + "-format", false},
		{clockTarget.Path + "clock/", false},
		{"/org/gnome/login-screen/enable-smartcard-authentication", false},
	} {
		t.Run(test.lock, func(t *testing.T) {
			s := dconftest.New(t)
			writeSystemProfile(t, s, distributionProfile)
			scope := mustScope(t, s)
			s.Locks = []string{"/org/example/first", test.lock}
			if !test.refuse {
				if err := write(s, scope, boolean(true, false)); err != nil || s.Values[clockKey] != "false" {
					t.Fatalf("a lock elsewhere stopped the write: %v %v", err, s.Values)
				}
				return
			}
			refusesReadAndWrite(t, s, scope, dconf.ReasonProfileUnsupported)
			_, err := read(s)
			var refusal *dconf.Error
			if !errors.As(err, &refusal) || !strings.Contains(refusal.Detail, "administrator locked") || refusal.Remediation == "" {
				t.Fatalf("refusal does not name the lock and a next step: %v", err)
			}
		})
	}
}

// Any other shape can change which database the session writes, so it stops the lane.
func TestDconfRefusesASystemProfileOfAnotherShape(t *testing.T) {
	content := func(text string) func(*testing.T, *dconftest.Session) {
		return func(t *testing.T, s *dconftest.Session) { writeSystemProfile(t, s, text) }
	}
	for _, test := range []struct {
		name  string
		place func(*testing.T, *dconftest.Session)
	}{
		{"empty", content("")},
		{"comments only", content("# user-db:user\n")},
		{"no user database", content("system-db:local\n")},
		{"user database not first", content("system-db:local\nuser-db:user\n")},
		{"another user database", content("user-db:work\nsystem-db:local\n")},
		{"second user database", content("user-db:user\nuser-db:work\n")},
		{"service database", content("user-db:user\nservice-db:keyfile/user\n")},
		{"file database", content("user-db:user\nfile-db:/opt/defaults\n")},
		{"unknown line", content("user-db:user\nlocal\n")},
		{"system database without a name", content("user-db:user\nsystem-db:\n")},
		{"system database outside the directory", content("user-db:user\nsystem-db:../site\n")},
		// dconf keeps a vertical tab, so this names a user database "user\v".
		{"white space that dconf keeps", content("user-db:user\v\n")},
		{"oversized", content("user-db:user\n" + strings.Repeat("#", 1<<20))},
		{"directory", func(t *testing.T, s *dconftest.Session) {
			if err := os.Mkdir(s.SystemProfile, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"symbolic link", func(t *testing.T, s *dconftest.Session) {
			real := filepath.Join(t.TempDir(), "profile")
			if err := os.WriteFile(real, []byte(distributionProfile), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, s.SystemProfile); err != nil {
				t.Skipf("symbolic links unavailable: %v", err)
			}
		}},
		{"unreadable", func(t *testing.T, s *dconftest.Session) {
			if os.Geteuid() == 0 {
				t.Skip("root reads any file")
			}
			writeSystemProfile(t, s, distributionProfile)
			if err := os.Chmod(s.SystemProfile, 0); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			test.place(t, s)
			refusesReadAndWrite(t, s, scope, dconf.ReasonProfileUnsupported)
		})
	}
}

// Every profile that takes precedence over the system one stops the lane, whatever it holds.
func TestDconfRefusesEveryOtherProfileSource(t *testing.T) {
	touch := func(path string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("user-db:user\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name   string
		change func(*dconftest.Session)
		reason dconf.Reason
	}{
		{"per-user runtime profile", func(s *dconftest.Session) { touch(filepath.Join(s.RuntimeProfileDir, "4242")) }, dconf.ReasonProfileUnsupported},
		{"profile in the runtime directory", func(s *dconftest.Session) { touch(filepath.Join(s.Runtime, "dconf", "profile")) }, dconf.ReasonProfileUnsupported},
		{"profile named by this process", func(s *dconftest.Session) { s.Reader["DCONF_PROFILE"] = "work" }, dconf.ReasonProfileUnsupported},
		{"profile named by the writer", func(s *dconftest.Session) { s.Writer["DCONF_PROFILE"] = "work" }, dconf.ReasonProfileUnsupported},
		{"profile in the writer's data directory", func(s *dconftest.Session) {
			dir := filepath.Join(t.TempDir(), "share")
			touch(filepath.Join(dir, "dconf", "profile", "user"))
			s.Writer["XDG_DATA_DIRS"] = dir + ":" + s.DataDir
		}, dconf.ReasonProfileUnsupported},
		{"relative data directory", func(s *dconftest.Session) { s.Writer["XDG_DATA_DIRS"] = "share:" + s.DataDir }, dconf.ReasonScopeUnproven},
		// GLib keeps the empty entry from a stray colon, and dconf then reads ./dconf/profile/user.
		{"empty data directory entry", func(s *dconftest.Session) { s.Writer["XDG_DATA_DIRS"] = s.DataDir + ":" }, dconf.ReasonScopeUnproven},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			test.change(s)
			refusesReadAndWrite(t, s, scope, test.reason)
		})
	}
}

// The reviewed key must exist as a boolean at the declared path in the installed schemas.
func TestDconfRefusesSchemaThatDoesNotDescribeTheKey(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*dconftest.Session)
	}{
		{"schema not installed", func(s *dconftest.Session) { delete(s.KeyTypes, "org.gnome.desktop.interface clock-show-date") }},
		{"key is not boolean", func(s *dconftest.Session) { s.KeyTypes["org.gnome.desktop.interface clock-show-date"] = "s" }},
		{"schema lives at another path", func(s *dconftest.Session) { s.Schemas["org.gnome.desktop.interface"] = "/org/example/interface/" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := dconftest.New(t)
			scope := mustScope(t, s)
			test.change(s)
			refusesReadAndWrite(t, s, scope, dconf.ReasonSchemaUnavailable)
		})
	}
}

// gsettings would read a schema or key that starts with "-" as an option, so the
// target must stop before any command runs. A refusal from the session means one ran.
func TestDconfRefusesTargetThatCommandsWouldReadAsAnOption(t *testing.T) {
	for _, target := range []desktopsettings.Target{
		{Schema: "-h", Path: clockTarget.Path, Key: "clock-show-date", Type: "boolean"},
		{Schema: clockTarget.Schema, Path: clockTarget.Path, Key: "--help", Type: "boolean"},
	} {
		s := dconftest.New(t)
		backend := dconf.New(s.Host())
		_, readErr := backend.Read(context.Background(), target)
		writeErr := backend.Write(context.Background(), target, "scope", boolean(true, true))
		for _, err := range []error{readErr, writeErr} {
			var refusal *dconf.Error
			if err == nil || errors.As(err, &refusal) || s.Writes != 0 {
				t.Fatalf("target %+v reached the commands: %v writes=%d", target, err, s.Writes)
			}
		}
	}
}

// An AppImage-style environment must not change what the commands load or report.
// Each command gets a closed environment, so no loader, module or schema variable
// of this process reaches it, whatever its name.
func TestDconfPinsChildEnvironmentToTheSessionsView(t *testing.T) {
	s := dconftest.New(t)
	sessionDirs := s.DataDir
	s.SchemaDataDirs = &sessionDirs
	// An empty and a relative entry are harmless here: the commands never see this value.
	s.Reader["XDG_DATA_DIRS"] = "/tmp/.mount_endstate/usr/share::share:" + s.DataDir
	for _, name := range []string{
		"G_MESSAGES_DEBUG", "GSETTINGS_SCHEMA_DIR", "GSETTINGS_BACKEND", "GIO_EXTRA_MODULES", "GIO_MODULE_DIR",
		"XDG_DATA_HOME", "PATH", "LD_LIBRARY_PATH", "LD_PRELOAD",
	} {
		s.Reader[name] = "/tmp/.mount_endstate/" + name
	}
	s.Writer["XDG_DATA_HOME"] = "/session/data"
	s.Values[clockKey] = "true"
	want := []string{
		"DBUS_SESSION_BUS_ADDRESS=" + s.BusAddress(), "HOME=" + s.Home, "LC_ALL=C", "XDG_CONFIG_HOME=" + filepath.Join(s.Home, ".config"),
		"XDG_DATA_DIRS=" + sessionDirs, "XDG_DATA_HOME=/session/data", "XDG_RUNTIME_DIR=" + s.Runtime,
	}
	host, commands := s.Host(), 0
	run := host.Run
	host.Run = func(ctx context.Context, argv, env []string) (dconf.Output, error) {
		commands++
		got := slices.DeleteFunc(slices.Clone(env), func(entry string) bool { return strings.HasPrefix(entry, "DCONF_PROFILE=") })
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%q ran with\n%q, want\n%q", argv, got, want)
		}
		return run(ctx, argv, env)
	}
	backend := dconf.New(host)
	observed, err := backend.Read(context.Background(), clockTarget)
	if err != nil || !observed.User.Equal(boolean(true, true)) {
		t.Fatalf("the ambient environment changed the read: %+v %v", observed, err)
	}
	if err := backend.Write(context.Background(), clockTarget, observed.Scope, boolean(true, false)); err != nil || commands == 0 {
		t.Fatalf("write after %d commands: %v", commands, err)
	}
}

// A failed command and a replaced writer both fail the write; the accepted
// executor then rolls back through a fresh classification.
func TestDconfWriteFailsWhenCommandFailsOrWriterChanges(t *testing.T) {
	s := dconftest.New(t)
	scope := mustScope(t, s)
	s.FailMutation = true
	if err := write(s, scope, boolean(true, true)); err == nil || len(s.Values) != 0 {
		t.Fatalf("failed command reported success: %v %v", err, s.Values)
	}
	s.FailMutation = false
	s.OnMutate = func() { s.Owner = ":1.99" }
	if err := write(s, scope, boolean(true, true)); err == nil {
		t.Fatal("write passed although the dconf writer changed during it")
	}
}
