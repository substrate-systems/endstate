// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

const powerKey = "TurnOffDisplayIdleTimeoutSec"

var screenOff = desktopsettings.Target{File: "powerdevilrc", Group: "AC", Subgroups: []string{"Display"}, Key: powerKey, Type: "integer", Min: ptr(0), Max: ptr(3600)}

func readTarget(s *kconfigtest.Session, target desktopsettings.Target) (desktopsettings.Observation, error) {
	return kconfig.New(s.Host()).Read(context.Background(), target)
}

func writeTarget(s *kconfigtest.Session, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	return kconfig.New(s.Host()).Write(context.Background(), target, scope, value)
}

func scopeFor(t *testing.T, s *kconfigtest.Session, target desktopsettings.Target) string {
	t.Helper()
	observed, err := readTarget(s, target)
	if err != nil {
		t.Fatalf("healthy session: %v", err)
	}
	return observed.Scope
}

// The writer takes one --group per segment, so a nested value lands in
// [AC][Display] and the parent group's key of the same name is never touched.
func TestKConfigWritesOneGroupArgumentPerSegment(t *testing.T) {
	for _, test := range []struct {
		name   string
		value  desktopsettings.Value
		tail   string
		stored string
	}{
		{"value", integerValue(300), "-- 300", powerKey + "=300\n"},
		{"zero", integerValue(0), "-- 0", powerKey + "=0\n"},
		{"absence", desktopsettings.Value{Type: "integer"}, "--delete", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			s.Write("powerdevilrc", "[AC]\n"+powerKey+"=7\n[AC][Display]\n"+powerKey+"=9\nOther=1\n[Battery][Display]\n"+powerKey+"=11\n")
			observed, err := readTarget(s, screenOff)
			if err != nil || !observed.User.Equal(integerValue(9)) {
				t.Fatalf("read of the nested group: %+v %v", observed, err)
			}
			if err := writeTarget(s, screenOff, observed.Scope, test.value); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("/fake/bin/kwriteconfig6 --file %s --group AC --group Display --key %s %s", s.Path("powerdevilrc"), powerKey, test.tail)
			if len(s.Execs) != 1 || strings.Join(s.Execs[0].Argv, " ") != want {
				t.Fatalf("tool run %+v, want %q", s.Execs, want)
			}
			if again, err := readTarget(s, screenOff); err != nil || !again.User.Equal(test.value) {
				t.Fatalf("fresh read after the write: %+v %v", again, err)
			}
			wantFile := "[AC]\n" + powerKey + "=7\n[AC][Display]\n" + test.stored + "Other=1\n[Battery][Display]\n" + powerKey + "=11\n"
			if got := s.Content("powerdevilrc"); got != wantFile {
				t.Fatalf("file %q, want %q", got, wantFile)
			}
		})
	}
}

// A lock on the target's own nested group makes KDE ignore the value, so it
// refuses every read and write. A lock on an ancestor does not, so it refuses nothing.
func TestKConfigNestedGroupLocks(t *testing.T) {
	for _, test := range []struct {
		name    string
		setup   func(*kconfigtest.Session)
		refused bool
	}{
		{"own group in the user file", func(s *kconfigtest.Session) { s.Write("powerdevilrc", "[AC][Display][$i]\n") }, true},
		{"own group in a system copy", func(s *kconfigtest.Session) { s.WriteSystem("powerdevilrc", "[AC][Display][$i]\n") }, true},
		{"own group in the system kdeglobals", func(s *kconfigtest.Session) { s.WriteSystem("kdeglobals", "[AC][Display][$i]\n") }, true},
		{"key in the own group", func(s *kconfigtest.Session) {
			s.WriteSystem("powerdevilrc", "[AC][Display]\n"+powerKey+"[$i]=60\n")
		}, true},
		{"parent group in the user file", func(s *kconfigtest.Session) { s.Write("powerdevilrc", "[AC][$i]\n") }, false},
		{"parent group in a system copy", func(s *kconfigtest.Session) { s.WriteSystem("powerdevilrc", "[AC][$i]\n") }, false},
		{"deeper group in a system copy", func(s *kconfigtest.Session) { s.WriteSystem("powerdevilrc", "[AC][Display][Deep][$i]\n") }, false},
		{"same nested group under another parent", func(s *kconfigtest.Session) { s.WriteSystem("powerdevilrc", "[Battery][Display][$i]\n") }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeFor(t, s, screenOff)
			test.setup(s)
			_, readErr := readTarget(s, screenOff)
			writeErr := writeTarget(s, screenOff, scope, integerValue(300))
			if test.refused {
				refused(t, s, readErr, desktopsettings.ReasonProfileUnsupported)
				refused(t, s, writeErr, desktopsettings.ReasonProfileUnsupported)
				return
			}
			if readErr != nil || writeErr != nil || len(s.Execs) != 1 {
				t.Fatalf("an ancestor lock refused: read %v, write %v, runs %d", readErr, writeErr, len(s.Execs))
			}
		})
	}
}

// Integer, string and nested values need kwriteconfig6's "--" and repeated
// --group, which nothing proves for kwriteconfig5. The Plasma 5 tier refuses
// them before any command runs and names the tier, and still serves a boolean.
func TestKConfigRefusesNonBooleanAndNestedTargetsOnPlasma5(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	s.KWin["KDE_SESSION_VERSION"] = "5"
	s.Parent["KDE_SESSION_VERSION"] = "5"
	if observed, err := read(s); err != nil || observed.Version != "5.27.11" {
		t.Fatalf("a boolean target stopped working on Plasma 5: %+v %v", observed, err)
	}
	for name, test := range map[string]struct {
		target desktopsettings.Target
		value  desktopsettings.Value
	}{
		"integer": {lockGrace, integerValue(1)},
		"nested":  {screenOff, integerValue(1)},
		"string":  {kdeTerminal, textValue("konsole")},
		"nested boolean": {desktopsettings.Target{File: "kwinrc", Group: "Windows", Subgroups: []string{"Edges"}, Key: entry, Type: "boolean"},
			boolean(true, true)},
	} {
		t.Run(name, func(t *testing.T) {
			_, readErr := readTarget(s, test.target)
			writeErr := writeTarget(s, test.target, scope, test.value)
			for _, err := range []error{readErr, writeErr} {
				refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
				if !strings.Contains(err.Error(), "Plasma 5") {
					t.Fatalf("the refusal does not name the tier: %v", err)
				}
			}
		})
	}
	if err := write(s, scope, boolean(true, false)); err != nil || len(s.Execs) != 1 || filepath.Base(s.Execs[0].Argv[0]) != "kwriteconfig5" {
		t.Fatalf("a boolean write on Plasma 5: %v %+v", err, s.Execs)
	}
}

// The kdeglobals write policy rests on how kwriteconfig6 writes a deletion marker,
// and nothing proves it for kwriteconfig5. A boolean target of kdeglobals is
// therefore refused on a Plasma 5 session, for a read and for a write, before any
// command runs, while the same target works on Plasma 6.
func TestKConfigRefusesABooleanKdeglobalsTargetOnPlasma5(t *testing.T) {
	flag := desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "ShowIconsOnPushButtons", Type: "boolean"}
	s := kconfigtest.New(t)
	scope := scopeOf(t, s)
	if _, err := readTarget(s, flag); err != nil {
		t.Fatalf("a boolean kdeglobals target is refused on Plasma 6: %v", err)
	}
	s.KWin["KDE_SESSION_VERSION"] = "5"
	s.Parent["KDE_SESSION_VERSION"] = "5"
	_, readErr := readTarget(s, flag)
	writeErr := writeTarget(s, flag, scope, boolean(true, true))
	for _, err := range []error{readErr, writeErr} {
		refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
		if !strings.Contains(err.Error(), "Plasma 5") {
			t.Fatalf("the refusal does not name the tier: %v", err)
		}
	}
	if len(s.Execs) != 0 {
		t.Fatalf("a refused target ran a command: %+v", s.Execs)
	}
}

// powerdevilrc and kdeglobals have a reviewed reader of their own, and a
// session whose reader is gone leaves them unproven like every other file.
func TestKConfigNewFilesTakeTheReaderProof(t *testing.T) {
	for _, target := range []desktopsettings.Target{screenOff, kdeTerminal} {
		t.Run(target.File, func(t *testing.T) {
			s := kconfigtest.New(t)
			if _, err := readTarget(s, target); err != nil {
				t.Fatalf("healthy read: %v", err)
			}
			s.NoReader = true
			_, err := readTarget(s, target)
			refused(t, s, err, desktopsettings.ReasonRuntimeUnavailable)
		})
	}
	for file, label := range map[string]string{"kwinrc": "KWin", "kscreenlockerrc": "KWin", "kdeglobals": "KWin", "kcminputrc": "KWin", "powerdevilrc": "PowerDevil"} {
		if got, ok := kconfig.ReaderLabel(file); !ok || got != label {
			t.Fatalf("reader of %s = %q, %v, want %q", file, got, ok, label)
		}
	}
	if _, ok := kconfig.ReaderLabel("plasmarc"); ok {
		t.Fatal("an unreviewed file has a reader")
	}
}
