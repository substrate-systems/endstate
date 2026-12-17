// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

var target = desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}

const entry = "ElectricBorderMaximize"

func boolean(present bool, value bool) desktopsettings.Value {
	v := desktopsettings.Value{Type: "boolean", Present: present}
	if present {
		v.Value = &value
	}
	return v
}

func read(s *kconfigtest.Session) (desktopsettings.Observation, error) {
	return kconfig.New(s.Host()).Read(context.Background(), target)
}

func write(s *kconfigtest.Session, scope string, value desktopsettings.Value) error {
	return kconfig.New(s.Host()).Write(context.Background(), target, scope, value)
}

// scopeOf is the scope a healthy session reports.
func scopeOf(t *testing.T, s *kconfigtest.Session) string {
	t.Helper()
	observed, err := read(s)
	if err != nil {
		t.Fatalf("healthy session: %v", err)
	}
	return observed.Scope
}

// refused fails unless err is a refusal with this reason that left the
// desktop alone.
func refused(t *testing.T, s *kconfigtest.Session, err error, reason desktopsettings.Reason) {
	t.Helper()
	var refusal *desktopsettings.Error
	want := desktopsettings.ErrUnavailable
	if reason == desktopsettings.ReasonValueUnsupported {
		want = desktopsettings.ErrUnsupported
	}
	if !errors.As(err, &refusal) || refusal.Reason != reason || !errors.Is(err, want) {
		t.Fatalf("want %s, got %v", reason, err)
	}
	if strings.Contains(err.Error(), s.Home) || strings.Contains(err.Error(), s.Runtime) {
		t.Fatal("desktop refusal disclosed the private session directory")
	}
	if len(s.Rejected) != 0 || len(s.Execs) != 0 {
		t.Fatalf("a refusal still ran the tool: %q %q", s.Execs, s.Rejected)
	}
}

// refusesReadAndWrite proves a refusal blocks inspection and every mutation.
func refusesReadAndWrite(t *testing.T, s *kconfigtest.Session, scope string, reason desktopsettings.Reason) {
	t.Helper()
	_, err := read(s)
	refused(t, s, err, reason)
	refused(t, s, write(s, scope, boolean(true, false)), reason)
}

// A read returns the user's own value, and the scope that the snapshot binds
// holds the user, directory and Plasma major but no PID.
func TestKConfigReadReportsTheUserValueAndAScopeWithoutAPID(t *testing.T) {
	s := kconfigtest.New(t)
	s.Write("kwinrc", "[Windows]\n"+entry+"=false\n")
	observed, err := read(s)
	if err != nil || !observed.User.Equal(boolean(true, false)) {
		t.Fatalf("observed %+v, %v", observed, err)
	}
	if want := fmt.Sprintf("kconfig:user;uid=%d;config=%s", s.UID, s.Config); observed.Scope != want || observed.Version != "6" {
		t.Fatalf("scope %q version %q, want %q and 6", observed.Scope, observed.Version, want)
	}
}

// KDE ignores the user's value when any file it reads locks the key, and an
// unreadable file leaves the question open.
func TestKConfigCascadeLockMakesTheProfileUnsupported(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*kconfigtest.Session)
	}{
		{"group lock in a system copy", func(s *kconfigtest.Session) { s.WriteSystem("kwinrc", "[Windows][$i]\n") }},
		{"file lock in a system copy", func(s *kconfigtest.Session) { s.WriteSystem("kwinrc", "[$i]\n") }},
		{"key lock in the system kdeglobals", func(s *kconfigtest.Session) {
			s.WriteSystem("system.kdeglobals", "[Windows]\n"+entry+"[$i]=true\n")
		}},
		{"localized key in a system copy", func(s *kconfigtest.Session) {
			s.WriteSystem("kwinrc", "[Windows]\n"+entry+"[de]=true\n")
		}},
		{"lock in the user's kdeglobals", func(s *kconfigtest.Session) { s.Write("kdeglobals", "[Windows][$i]\n") }},
		{"lock in the user's system.kdeglobals", func(s *kconfigtest.Session) { s.Write("system.kdeglobals", "[Windows][$i]\n") }},
		{"lock in the user's own file", func(s *kconfigtest.Session) { s.Write("kwinrc", "[Windows][$i]\n"+entry+"=false\n") }},
		{"lock in the machine-wide kderc", func(s *kconfigtest.Session) {
			s.Kderc = filepath.Join(s.Home, "kde5rc")
			if err := os.WriteFile(s.Kderc, []byte("[Windows][$i]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeOf(t, s)
			test.setup(s)
			refusesReadAndWrite(t, s, scope, desktopsettings.ReasonProfileUnsupported)
		})
	}
	t.Run("kderc is not read when KDE_SKIP_KDERC is set, even empty", func(t *testing.T) {
		s := kconfigtest.New(t)
		s.Kderc = filepath.Join(s.Home, "kde5rc")
		if err := os.WriteFile(s.Kderc, []byte("[Windows][$i]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.KWin["KDE_SKIP_KDERC"] = ""
		if _, err := read(s); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unreadable cascade file", func(t *testing.T) {
		s := kconfigtest.New(t)
		scope := scopeOf(t, s)
		if err := os.Mkdir(filepath.Join(s.SystemDir, "kwinrc"), 0o700); err != nil {
			t.Fatal(err)
		}
		refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)
	})
}

// Plasma 6 skips a relative XDG_CONFIG_DIRS entry, so the absolute entry after
// it must still be scanned; Plasma 5 is not verified and refuses the entry.
func TestKConfigRelativeSystemDirectoriesFollowTheQtTier(t *testing.T) {
	t.Run("Plasma 6 skips them and scans the absolute entry", func(t *testing.T) {
		s := kconfigtest.New(t)
		s.KWin["XDG_CONFIG_DIRS"] = "relative:" + s.SystemDir
		s.KWin["XDG_CONFIG_HOME"] = "relative-home"
		scope := scopeOf(t, s)
		s.WriteSystem("kwinrc", "[Windows][$i]\n")
		refusesReadAndWrite(t, s, scope, desktopsettings.ReasonProfileUnsupported)
	})
	// Qt falls back to its default directory, which here is the fake's system
	// directory, when no entry is left after the relative ones are skipped.
	for _, dirs := range []string{"relative", ""} {
		t.Run(fmt.Sprintf("Plasma 6 scans the default directory when XDG_CONFIG_DIRS is %q", dirs), func(t *testing.T) {
			s := kconfigtest.New(t)
			s.KWin["XDG_CONFIG_DIRS"] = dirs
			scope := scopeOf(t, s)
			s.WriteSystem("kwinrc", "[Windows][$i]\n")
			refusesReadAndWrite(t, s, scope, desktopsettings.ReasonProfileUnsupported)
		})
	}
	for _, variable := range []string{"XDG_CONFIG_DIRS", "XDG_CONFIG_HOME"} {
		t.Run("Plasma 5 refuses a relative "+variable, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeOf(t, s)
			s.KWin["KDE_SESSION_VERSION"] = "5"
			s.KWin[variable] = "relative"
			refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)
		})
	}
}

// A file that the engine cannot prove it read exactly is unavailable, never absence.
func TestKConfigUserFileProblemsAreUnavailableNotAbsent(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*testing.T, *kconfigtest.Session)
	}{
		{"directory", func(t *testing.T, s *kconfigtest.Session) {
			if err := os.Mkdir(s.Path("kwinrc"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"named pipe", func(t *testing.T, s *kconfigtest.Session) {
			if err := syscall.Mkfifo(s.Path("kwinrc"), 0o600); err != nil {
				t.Skipf("no named pipes: %v", err)
			}
		}},
		{"dangling link", func(t *testing.T, s *kconfigtest.Session) {
			if err := os.Symlink(filepath.Join(s.Home, "missing"), s.Path("kwinrc")); err != nil {
				t.Fatal(err)
			}
		}},
		{"file past the size bound", func(t *testing.T, s *kconfigtest.Session) {
			s.Write("kwinrc", "[Windows]\n"+strings.Repeat("# padding\n", 120000)+entry+"=false\n")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeOf(t, s)
			test.setup(t, s)
			refusesReadAndWrite(t, s, scope, desktopsettings.ReasonDatabaseUnavailable)
		})
	}
}

// The test process owns the files it creates, so a host user that differs from
// it stands for a file that another user owns.
func TestKConfigRefusesAFileThatAnotherUserOwns(t *testing.T) {
	s := kconfigtest.New(t)
	s.UID, s.KWinUID = s.UID+1, s.KWinUID+1
	scope := scopeOf(t, s)
	s.Write("kwinrc", "[Windows]\n"+entry+"=false\n")
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonDatabaseUnavailable)
}

// Capture and verify may read through a link; a write would replace the link
// and strand the file it points to.
func TestKConfigReadsButNeverWritesThroughALink(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	real := filepath.Join(s.Home, "dotfiles-kwinrc")
	if err := os.WriteFile(real, []byte("[Windows]\n"+entry+"=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, s.Path("kwinrc")); err != nil {
		t.Fatal(err)
	}
	if observed, err := read(s); err != nil || !observed.User.Equal(boolean(true, false)) {
		t.Fatalf("read through a link: %+v %v", observed, err)
	}
	refused(t, s, write(s, scope, boolean(true, true)), desktopsettings.ReasonDatabaseUnavailable)
}

// Entries that KDE reads differently from the engine's simple view are refused
// for a write as well as a read, so the unreadable state is never overwritten.
func TestKConfigRefusesWritesOverUnsupportedState(t *testing.T) {
	broken := strings.Repeat("no equals sign\n", 100)
	for _, test := range []struct {
		name, content string
		readable      bool
	}{
		{"empty value", "[Windows]\n" + entry + "=\n", false},
		{"entry past the KF6 parse limit", "[Windows]\n" + entry + "=false\n" + broken, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeOf(t, s)
			s.Write("kwinrc", test.content)
			_, err := read(s)
			if test.readable != (err == nil) {
				t.Fatalf("read: %v", err)
			}
			refused(t, s, write(s, scope, boolean(true, true)), desktopsettings.ReasonValueUnsupported)
			if s.Content("kwinrc") != test.content {
				t.Fatalf("file changed: %q", s.Content("kwinrc"))
			}
		})
	}
}

// The session must be the user's own Plasma session, and its program must
// resolve the engine's configuration directory, or a write lands where no
// program reads.
func TestKConfigSessionProofRefusals(t *testing.T) {
	other := uint32(9999)
	for _, test := range []struct {
		name   string
		change func(*kconfigtest.Session)
		reason desktopsettings.Reason
	}{
		{"no session bus", func(s *kconfigtest.Session) { s.NoBus = true }, desktopsettings.ReasonRuntimeUnavailable},
		{"no KWin on the bus", func(s *kconfigtest.Session) { s.NoReader = true }, desktopsettings.ReasonRuntimeUnavailable},
		{"KWin runs as another user", func(s *kconfigtest.Session) { s.KWinUID = other }, desktopsettings.ReasonScopeUnproven},
		{"/proc names another user than the bus", func(s *kconfigtest.Session) { s.KWinProcessUID = &other }, desktopsettings.ReasonScopeUnproven},
		{"truncated environment", func(s *kconfigtest.Session) { s.TruncatedEnviron = true }, desktopsettings.ReasonScopeUnproven},
		{"process unreadable", func(s *kconfigtest.Session) { s.ProcessErr = errors.New("gone") }, desktopsettings.ReasonScopeUnproven},
		{"no session version", func(s *kconfigtest.Session) { delete(s.KWin, "KDE_SESSION_VERSION") }, desktopsettings.ReasonRuntimeUnavailable},
		{"unsupported session version", func(s *kconfigtest.Session) { s.KWin["KDE_SESSION_VERSION"] = "4" }, desktopsettings.ReasonRuntimeUnavailable},
		{"HOME relative for KWin", func(s *kconfigtest.Session) { s.KWin["HOME"] = "home" }, desktopsettings.ReasonScopeUnproven},
		{"KWin uses another configuration directory", func(s *kconfigtest.Session) {
			s.KWin["XDG_CONFIG_HOME"] = filepath.Join(s.Home, "validation-config")
		}, desktopsettings.ReasonScopeUnproven},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeOf(t, s)
			test.change(s)
			refusesReadAndWrite(t, s, scope, test.reason)
		})
	}
	t.Run("a file with no reviewed reader", func(t *testing.T) {
		s := kconfigtest.New(t)
		_, err := kconfig.New(s.Host()).Read(context.Background(), desktopsettings.Target{File: "plasmarc", Group: "Windows", Key: entry, Type: "boolean"})
		refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
	})
	t.Run("argument that starts with a dash", func(t *testing.T) {
		s := kconfigtest.New(t)
		dashed := target
		dashed.Group = "-Windows"
		if _, err := kconfig.New(s.Host()).Read(context.Background(), dashed); err == nil || len(s.Rejected) != 0 {
			t.Fatalf("accepted a dash group: %v", err)
		}
	})
}

// KWin carries a file capability, so the kernel refuses its environment to its
// own user and the engine reads the parent's. That stand-in is unsafe when the
// parent is the systemd user manager, whose copy can be stale.
func TestKConfigReadsTheParentEnvironmentWhenKWinsIsRefused(t *testing.T) {
	s := kconfigtest.New(t)
	s.EnvironDenied = true
	scope := scopeOf(t, s)
	observed, err := read(s)
	if err != nil || observed.Version != "6" {
		t.Fatalf("parent fallback: %+v %v", observed, err)
	}

	s.Parent["XDG_CONFIG_HOME"] = filepath.Join(s.Home, "elsewhere")
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)

	s.Parent["XDG_CONFIG_HOME"] = ""
	s.ParentIsSystemd = true
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)

	s.ParentIsSystemd = false
	other := uint32(9999)
	s.ParentUID = &other
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)

	s.ParentUID = nil
	s.ReparentAfterRead = true
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)

	s.ReparentAfterRead = false
	changes := 0
	s.OnProcess = func() { changes++; s.Owner = fmt.Sprintf(":1.%d", 100+changes) }
	refusesReadAndWrite(t, s, scope, desktopsettings.ReasonScopeUnproven)
}

// The tool runs with fixed arguments, the proven HOME and a fixed locale, and
// for Plasma 5 it is the Plasma 5 tool. The commands workflow covers Plasma 6.
func TestKConfigWriteRunsThePlasma5ToolWithFixedArguments(t *testing.T) {
	s := kconfigtest.New(t)
	s.KWin["KDE_SESSION_VERSION"] = "5"
	scope := scopeOf(t, s)
	if err := write(s, scope, boolean(true, false)); err != nil {
		t.Fatal(err)
	}
	wantArgv := fmt.Sprintf("/fake/bin/kwriteconfig5 --file %s --group Windows --key %s --type bool false", s.Path("kwinrc"), entry)
	if len(s.Execs) != 1 || strings.Join(s.Execs[0].Argv, " ") != wantArgv || strings.Join(s.Execs[0].Env, " ") != "HOME="+s.Home+" LC_ALL=C" {
		t.Fatalf("tool run: %+v, want %q", s.Execs, wantArgv)
	}
	if observed, err := read(s); err != nil || !observed.User.Equal(boolean(true, false)) {
		t.Fatalf("fresh read after the write: %+v %v", observed, err)
	}
}

// Only a write needs the writer tool, so a machine without it still captures
// and verifies, and the refusal names what to install.
func TestKConfigNeedsTheWriterToolOnlyToWrite(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	s.MissingTool["kwriteconfig6"] = true
	if _, err := read(s); err != nil {
		t.Fatalf("read without the tool: %v", err)
	}
	err := write(s, scope, boolean(true, false))
	refused(t, s, err, desktopsettings.ReasonRuntimeUnavailable)
	if !strings.Contains(err.Error(), "install the package that provides kwriteconfig6") {
		t.Fatalf("remediation: %v", err)
	}
}

// A write that cannot change anything must not rewrite the user's file.
func TestKConfigWriteSkipsTheToolWhenTheValueAlreadyHolds(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	if err := write(s, scope, boolean(false, false)); err != nil {
		t.Fatal(err)
	}
	s.Write("kwinrc", "[Windows]\n"+entry+"=false\n")
	if err := write(s, scope, boolean(true, false)); err != nil || len(s.Execs) != 0 {
		t.Fatalf("tool ran %d times: %v", len(s.Execs), err)
	}
}

// Recovery must not write over a session whose scope differs from the snapshot.
func TestKConfigWriteRefusesAChangedScope(t *testing.T) {
	s := kconfigtest.New(t)
	err := write(s, "kconfig:user;uid=4242;config=/somewhere/else", boolean(true, false))
	if !errors.Is(err, desktopsettings.ErrConflict) || len(s.Execs) != 0 {
		t.Fatalf("changed scope: %v, %d runs", err, len(s.Execs))
	}
}

// A tool failure and a reader that changed during the write both fail the
// mutation, so the transaction rolls back from a fresh read.
func TestKConfigWriteFailsWhenTheToolOrTheReaderFails(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	s.FailExec = true
	if err := write(s, scope, boolean(true, false)); err == nil || !strings.Contains(err.Error(), "exit code 1") {
		t.Fatalf("tool failure: %v", err)
	}
	s.FailExec = false
	s.OnExec = func() { s.Owner = ":1.77" }
	if err := write(s, scope, boolean(true, false)); err == nil || !strings.Contains(err.Error(), "changed during the write") {
		t.Fatalf("reader change: %v", err)
	}
}
