// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

var repeatRate = desktopsettings.Target{File: "kcminputrc", Group: "Keyboard", Key: "RepeatRate", Type: "integer", Min: ptr(1), Max: ptr(200)}

func absentInteger() desktopsettings.Value { return desktopsettings.Value{Type: "integer"} }

// KWin takes a new repeat only from a writer that announces it, and it knows the file by
// its bare name. An undo in the session announces its value too.
func TestKcminputrcWritesAreAnnouncedToTheSession(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeFor(t, s, repeatRate)
	if err := writeTarget(s, repeatRate, scope, integerValue(17)); err != nil {
		t.Fatal(err)
	}
	if got := s.Content("kcminputrc"); got != "[Keyboard]\nRepeatRate=17\n" {
		t.Fatalf("file %q", got)
	}
	if err := desktopsettings.Undo(kconfig.New(s.Host())).Write(context.Background(), repeatRate, scope, absentInteger()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/fake/bin/kwriteconfig6 --notify --file kcminputrc --group Keyboard --key RepeatRate -- 17",
		"/fake/bin/kwriteconfig6 --notify --file kcminputrc --group Keyboard --key RepeatRate --delete",
	}
	env := []string{"HOME=" + s.Home, "LC_ALL=C", "XDG_CONFIG_HOME=" + s.Config, "DBUS_SESSION_BUS_ADDRESS=" + s.BusAddress()}
	if len(s.Execs) != len(want) {
		t.Fatalf("tool runs %+v", s.Execs)
	}
	for i, run := range s.Execs {
		if strings.Join(run.Argv, " ") != want[i] || !slices.Equal(run.Env, env) {
			t.Fatalf("run %d: %+v, want %q with %q", i, run, want[i], env)
		}
	}
	if observed, err := readTarget(s, repeatRate); err != nil || observed.User.Present {
		t.Fatalf("after the undo: %+v %v", observed, err)
	}
}

// Without a session nobody listens, so the undo names the file by its path.
func TestKcminputrcUndoWithoutASessionNamesTheFile(t *testing.T) {
	s := kconfigtest.New(t)
	s.Write("kcminputrc", "[Keyboard]\nRepeatRate=17\n")
	scope := scopeFor(t, s, repeatRate)
	s.NoBus = true
	if err := desktopsettings.Undo(kconfig.New(s.Host())).Write(context.Background(), repeatRate, scope, integerValue(30)); err != nil {
		t.Fatal(err)
	}
	want := "/fake/bin/kwriteconfig6 --file " + s.Path("kcminputrc") + " --group Keyboard --key RepeatRate -- 30"
	if len(s.Execs) != 1 || strings.Join(s.Execs[0].Argv, " ") != want || len(s.Execs[0].Env) != 2 {
		t.Fatalf("tool run %+v, want %q", s.Execs, want)
	}
}

func TestKcminputrcSaysWhenAChangeWaitsForTheNextSignIn(t *testing.T) {
	for kind, later := range map[string]bool{"wayland": false, "x11": true, "": true} {
		s := kconfigtest.New(t)
		s.KWin["XDG_SESSION_TYPE"] = kind
		if observed, err := readTarget(s, repeatRate); err != nil || observed.NextSignIn != later {
			t.Errorf("session type %q: %+v %v, want %v", kind, observed, err, later)
		}
		if observed, err := read(s); err != nil || observed.NextSignIn {
			t.Errorf("session type %q: kwinrc %+v %v", kind, observed, err)
		}
	}
}

// Plasma's own page stores the speed with a fraction when the person picks one. The
// refusal says so, because the person can change it there.
func TestKcminputrcRefusesAFraction(t *testing.T) {
	s := kconfigtest.New(t)
	scope := scopeFor(t, s, repeatRate)
	s.Write("kcminputrc", "[Keyboard]\nRepeatRate=10.5\n")
	_, readErr := readTarget(s, repeatRate)
	for _, err := range []error{readErr, writeTarget(s, repeatRate, scope, integerValue(17))} {
		refused(t, s, err, desktopsettings.ReasonValueUnsupported)
		if !strings.Contains(err.Error(), "a number with a fraction") {
			t.Fatalf("cause: %v", err)
		}
	}
}

// A return to "not set" cannot be made while a system file sets the key. A change between
// two values of the person can, and so can its undo.
func TestKcminputrcAsksSystemFilesOnlyAboutAbsence(t *testing.T) {
	check := func(s *kconfigtest.Session, from, to desktopsettings.Value) error {
		return kconfig.New(s.Host()).CheckPlan(context.Background(), repeatRate, from, to)
	}
	s := kconfigtest.New(t)
	scope := scopeFor(t, s, repeatRate)
	if err := check(s, absentInteger(), integerValue(17)); err != nil {
		t.Fatalf("no system file: %v", err)
	}
	s.WriteSystem("kcminputrc", "[Keyboard]\nRepeatDelay=300\n[Mouse]\nRepeatRate=40\n")
	if err := check(s, absentInteger(), integerValue(17)); err != nil {
		t.Fatalf("a system file without the key: %v", err)
	}
	s.WriteSystem("kcminputrc", "[Keyboard]\nRepeatRate=40\n")
	for _, err := range []error{
		check(s, absentInteger(), integerValue(17)),
		check(s, integerValue(17), absentInteger()),
		writeTarget(s, repeatRate, scope, integerValue(17)),
	} {
		refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
		if !strings.Contains(err.Error(), "kcminputrc defines") {
			t.Fatalf("the refusal does not name the file: %v", err)
		}
	}
	if err := check(s, integerValue(17), integerValue(30)); err != nil {
		t.Fatalf("between two values: %v", err)
	}
	s.Write("kcminputrc", "[Keyboard]\nRepeatRate=30\n")
	if err := writeTarget(s, repeatRate, scope, integerValue(17)); err != nil {
		t.Fatalf("over a value of the person: %v", err)
	}
	if err := desktopsettings.Undo(kconfig.New(s.Host())).Write(context.Background(), repeatRate, scope, integerValue(30)); err != nil || s.Content("kcminputrc") != "[Keyboard]\nRepeatRate=30\n" {
		t.Fatalf("undo: %v, file %q", err, s.Content("kcminputrc"))
	}
}

// Another configuration directory is no obstacle, because the tool gets that directory.
func TestKcminputrcWritesInAnotherConfigurationDirectory(t *testing.T) {
	s := kconfigtest.New(t)
	s.Config = filepath.Join(s.Home, "settings")
	s.Reader["XDG_CONFIG_HOME"], s.KWin["XDG_CONFIG_HOME"] = s.Config, s.Config
	scope := scopeFor(t, s, repeatRate)
	if err := writeTarget(s, repeatRate, scope, integerValue(17)); err != nil || s.Content("kcminputrc") != "[Keyboard]\nRepeatRate=17\n" {
		t.Fatalf("write: %v, file %q", err, s.Content("kcminputrc"))
	}
}

// Plasma installs the description of these settings only with the part that needs it, so
// its absence says nothing. One that is there must fit.
func TestKcminputrcChecksTheDescriptionThatIsInstalled(t *testing.T) {
	s := kconfigtest.New(t)
	if _, err := readTarget(s, repeatRate); err != nil {
		t.Fatalf("no description: %v", err)
	}
	describe := func(entry string) {
		s.WriteDescription("keyboardmiscsettings.kcfg", `<kcfg xmlns="http://www.kde.org/standards/kcfg/1.0"><group name="Keyboard">`+entry+`</group></kcfg>`)
	}
	for _, kind := range []string{"Int", "Double"} {
		describe(`<entry name="repeatRate" key="RepeatRate" type="` + kind + `"/>`)
		if _, err := readTarget(s, repeatRate); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	for _, entry := range []string{`<entry name="RepeatRate" type="String"/>`, `<entry name="Other" type="Int"/>`} {
		describe(entry)
		_, err := readTarget(s, repeatRate)
		refused(t, s, err, desktopsettings.ReasonSchemaUnavailable)
	}
}

func TestKcminputrcIsRefusedOnPlasma5(t *testing.T) {
	s := kconfigtest.New(t)
	s.KWin["KDE_SESSION_VERSION"], s.Parent["KDE_SESSION_VERSION"] = "5", "5"
	flag := desktopsettings.Target{File: "kcminputrc", Group: "Keyboard", Key: "Flag", Type: "boolean"}
	for _, target := range []desktopsettings.Target{repeatRate, flag} {
		_, err := readTarget(s, target)
		refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
	}
}
