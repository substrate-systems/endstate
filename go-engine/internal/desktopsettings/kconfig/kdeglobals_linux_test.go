// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

var kdeTerminal = desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "TerminalApplication", Type: "string", Format: "program-name"}

const terminalDefault = "[General]\nTerminalApplication=konsole\n"

func textValue(text string) desktopsettings.Value {
	return desktopsettings.Value{Type: "string", Present: true, Text: &text}
}

func absentText() desktopsettings.Value { return desktopsettings.Value{Type: "string"} }

func checkPlan(s *kconfigtest.Session, prior, desired desktopsettings.Value) error {
	return kconfig.New(s.Host()).CheckPlan(context.Background(), kdeTerminal, prior, desired)
}

// A string goes after "--" with no --type, as an integer does.
func TestKConfigWritesAStringAfterTheEndOfOptions(t *testing.T) {
	s := kconfigtest.New(t)
	s.Write("kdeglobals", "[General]\nTerminalApplication=xterm\nTerminalService=xterm.desktop\n")
	scope := scopeFor(t, s, kdeTerminal)
	if err := writeTarget(s, kdeTerminal, scope, textValue("konsole")); err != nil {
		t.Fatal(err)
	}
	want := "/fake/bin/kwriteconfig6 --file " + s.Path("kdeglobals") + " --group General --key TerminalApplication -- konsole"
	if len(s.Execs) != 1 || strings.Join(s.Execs[0].Argv, " ") != want || strings.Contains(strings.Join(s.Execs[0].Argv, " "), "--type") {
		t.Fatalf("tool run %+v, want %q", s.Execs, want)
	}
	if got, want := s.Content("kdeglobals"), "[General]\nTerminalApplication=konsole\nTerminalService=xterm.desktop\n"; got != want {
		t.Fatalf("file %q, want %q", got, want)
	}
	// A prior outside the reviewed format still restores: a write checks the type only.
	if err := writeTarget(s, kdeTerminal, scope, textValue("/opt/term -e")); err != nil {
		t.Fatalf("a prior outside the format could not be restored: %v", err)
	}
	if err := writeTarget(s, kdeTerminal, scope, textValue("konsole")); err != nil {
		t.Fatal(err)
	}
	if err := writeTarget(s, kdeTerminal, scope, desktopsettings.Value{Type: "integer", Present: true, Integer: ptr(1)}); err == nil {
		t.Fatal("wrote an integer over a string target")
	}
}

// Deleting a key that a lower file defines would write a [$d] marker that the
// classifier reads as unsupported, so the engine refuses to put the file in a
// state that it cannot read back. A string target is the first kdeglobals use.
func TestKdeglobalsRefusesAbsenceWhileALowerLayerDefinesTheKey(t *testing.T) {
	lower := map[string]func(*kconfigtest.Session){
		"kdeglobals in a system directory":        func(s *kconfigtest.Session) { s.WriteSystem("kdeglobals", terminalDefault) },
		"system.kdeglobals in a system directory": func(s *kconfigtest.Session) { s.WriteSystem("system.kdeglobals", terminalDefault) },
		"system.kdeglobals in the user directory": func(s *kconfigtest.Session) { s.Write("system.kdeglobals", terminalDefault) },
		"the machine-wide kderc": func(s *kconfigtest.Session) {
			s.Kderc = filepath.Join(s.Home, "kde5rc")
			if err := os.WriteFile(s.Kderc, []byte(terminalDefault), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		// The session reads other directories than the tool's own /etc/xdg, and the engine scans both.
		"a directory only the session reads": func(s *kconfigtest.Session) {
			elsewhere := filepath.Join(s.Home, "session-dirs")
			s.KWin["XDG_CONFIG_DIRS"] = elsewhere
			if err := os.MkdirAll(elsewhere, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(elsewhere, "kdeglobals"), []byte(terminalDefault), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a directory only the tool reads": func(s *kconfigtest.Session) {
			s.KWin["XDG_CONFIG_DIRS"] = filepath.Join(s.Home, "session-dirs")
			s.WriteSystem("kdeglobals", terminalDefault)
		},
	}
	for name, setup := range lower {
		t.Run(name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeFor(t, s, kdeTerminal)
			setup(s)
			base := "kdeglobals"
			if strings.Contains(name, "system.kdeglobals") {
				base = "system.kdeglobals"
			}
			// A plan whose prior or desired state is absence is refused before any write, naming the lower file.
			for _, plan := range []struct{ prior, desired desktopsettings.Value }{
				{absentText(), textValue("xterm")},
				{textValue("xterm"), absentText()},
				{absentText(), absentText()},
			} {
				err := checkPlan(s, plan.prior, plan.desired)
				if plan.prior.Equal(plan.desired) {
					if err != nil {
						t.Fatalf("a plan that changes nothing was refused: %v", err)
					}
					continue
				}
				refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
				if name != "the machine-wide kderc" && !strings.Contains(err.Error(), base) {
					t.Fatalf("the refusal does not name the lower file %s: %v", base, err)
				}
			}
			// A set between two values leaves no marker, so it goes through.
			if err := checkPlan(s, textValue("xterm"), textValue("konsole")); err != nil {
				t.Fatalf("a plan between two values was refused: %v", err)
			}
			// The write refuses the same states, so a layer that appears after the plan is caught too.
			refused(t, s, writeTarget(s, kdeTerminal, scope, textValue("xterm")), desktopsettings.ReasonProfileUnsupported)
			s.Write("kdeglobals", "[General]\nTerminalApplication=xterm\n")
			refused(t, s, writeTarget(s, kdeTerminal, scope, absentText()), desktopsettings.ReasonProfileUnsupported)
			if got := s.Content("kdeglobals"); got != "[General]\nTerminalApplication=xterm\n" {
				t.Fatalf("a refusal changed the user file: %q", got)
			}
			if err := writeTarget(s, kdeTerminal, scope, textValue("konsole")); err != nil {
				t.Fatalf("a set over an existing user entry was refused: %v", err)
			}
		})
	}
}

// A refusal names the lower file that defines the key, as "~/..." for a file under the
// home directory, however the session spells that directory. Fedora Atomic spells it
// /var/home/user while /home is a symlink to it, and a refusal that kept the other
// spelling would disclose the home path in a result.
func TestKdeglobalsRefusalNamesAHomeLayerWhicheverWayTheHomeIsSpelled(t *testing.T) {
	for name, aliased := range map[string]string{
		"the session's home is the alias":         "home",
		"the lower layer is reached by the alias": "layer",
		"no alias": "",
	} {
		t.Run(name, func(t *testing.T) {
			s := kconfigtest.New(t)
			alias := filepath.Join(filepath.Dir(s.Home), "home-alias")
			if err := os.Symlink(s.Home, alias); err != nil {
				t.Fatal(err)
			}
			layerDir := filepath.Join(s.Home, "session-dirs")
			if err := os.MkdirAll(layerDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(layerDir, "kdeglobals"), []byte(terminalDefault), 0o600); err != nil {
				t.Fatal(err)
			}
			switch aliased {
			case "home":
				for _, environ := range []map[string]string{s.Reader, s.KWin, s.Parent} {
					environ["HOME"] = alias
				}
				s.KWin["XDG_CONFIG_DIRS"] = layerDir
			case "layer":
				s.KWin["XDG_CONFIG_DIRS"] = filepath.Join(alias, "session-dirs")
			default:
				s.KWin["XDG_CONFIG_DIRS"] = layerDir
			}
			err := checkPlan(s, absentText(), textValue("xterm"))
			refused(t, s, err, desktopsettings.ReasonProfileUnsupported)
			if !strings.Contains(err.Error(), "~/session-dirs/kdeglobals") || strings.Contains(err.Error(), alias) {
				t.Fatalf("the refusal does not name the lower file under the home directory as ~/session-dirs/kdeglobals: %v", err)
			}
		})
	}
}

// A lower file that cannot be read is named the same way. Resolving such a path
// fails, and the refusal must not fall back to the aliased spelling of the home
// directory: it resolves the directory that holds the file and keeps the name.
func TestKdeglobalsRefusalNamesAnUnreadableHomeLayerWithoutTheAlias(t *testing.T) {
	s := kconfigtest.New(t)
	alias := filepath.Join(filepath.Dir(s.Home), "home-alias")
	if err := os.Symlink(s.Home, alias); err != nil {
		t.Fatal(err)
	}
	layerDir := filepath.Join(s.Home, "session-dirs")
	if err := os.MkdirAll(layerDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// A symlink to itself exists but cannot be opened or resolved.
	if err := os.Symlink("kdeglobals", filepath.Join(layerDir, "kdeglobals")); err != nil {
		t.Fatal(err)
	}
	s.KWin["XDG_CONFIG_DIRS"] = filepath.Join(alias, "session-dirs")

	err := checkPlan(s, absentText(), textValue("xterm"))
	refused(t, s, err, desktopsettings.ReasonScopeUnproven)
	if !strings.Contains(err.Error(), "cannot read ~/session-dirs/kdeglobals") || strings.Contains(err.Error(), alias) {
		t.Fatalf("the refusal does not name the unreadable layer as ~/session-dirs/kdeglobals: %v", err)
	}
}

// Without a lower definition, absence is safe: the delete writes no marker, and
// a lower file that defines another key or another group changes nothing.
func TestKdeglobalsAllowsAbsenceWhenNoLowerLayerDefinesTheKey(t *testing.T) {
	for name, system := range map[string]string{
		"no lower file":             "",
		"another key":               "[General]\nTerminalService=konsole.desktop\n",
		"another group":             "[Other]\nTerminalApplication=konsole\n",
		"the key in a comment":      "[General]\n#TerminalApplication=konsole\n",
		"the key in a nested group": "[General][Deep]\nTerminalApplication=konsole\n",
	} {
		t.Run(name, func(t *testing.T) {
			s := kconfigtest.New(t)
			s.Write("kdeglobals", "[General]\nTerminalApplication=xterm\nTerminalService=x.desktop\n")
			if system != "" {
				s.WriteSystem("kdeglobals", system)
			}
			scope := scopeFor(t, s, kdeTerminal)
			if err := checkPlan(s, textValue("xterm"), absentText()); err != nil {
				t.Fatalf("plan refused: %v", err)
			}
			if err := writeTarget(s, kdeTerminal, scope, absentText()); err != nil {
				t.Fatal(err)
			}
			if got, want := s.Content("kdeglobals"), "[General]\nTerminalService=x.desktop\n"; got != want {
				t.Fatalf("file %q, want %q", got, want)
			}
			if err := writeTarget(s, kdeTerminal, scope, textValue("konsole")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The tool writes under $HOME/.config and scans /etc/xdg. A session that reads
// another configuration root has a lower cascade the tool never sees, so a
// change of the file is refused, while a read still serves capture and verify.
func TestKdeglobalsRefusesChangesWhenTheSessionUsesAnotherConfigRoot(t *testing.T) {
	s := kconfigtest.New(t)
	elsewhere := filepath.Join(s.Home, "other-config")
	if err := os.MkdirAll(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	s.Reader["XDG_CONFIG_HOME"], s.KWin["XDG_CONFIG_HOME"] = elsewhere, elsewhere
	if err := os.WriteFile(filepath.Join(elsewhere, "kdeglobals"), []byte("[General]\nTerminalApplication=xterm\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	observed, err := readTarget(s, kdeTerminal)
	if err != nil || !observed.User.Equal(textValue("xterm")) {
		t.Fatalf("a read must still work: %+v %v", observed, err)
	}
	for _, plan := range []struct{ prior, desired desktopsettings.Value }{
		{textValue("xterm"), textValue("konsole")},
		{absentText(), textValue("konsole")},
	} {
		err := checkPlan(s, plan.prior, plan.desired)
		refused(t, s, err, desktopsettings.ReasonScopeUnproven)
		if !strings.Contains(err.Error(), "configuration director") {
			t.Fatalf("the refusal does not say why: %v", err)
		}
	}
	refused(t, s, writeTarget(s, kdeTerminal, observed.Scope, textValue("konsole")), desktopsettings.ReasonScopeUnproven)
	// Another file under the same session root is not under the policy.
	if _, err := readTarget(s, lockGrace); err != nil {
		t.Fatalf("the policy leaked to another file: %v", err)
	}
	scope := scopeFor(t, s, lockGrace)
	if err := writeTarget(s, lockGrace, scope, integerValue(5)); err != nil {
		t.Fatalf("the policy leaked to another file: %v", err)
	}
}

// A lower layer the engine cannot read leaves the question open, so an absence
// state is refused rather than assumed safe.
func TestKdeglobalsRefusesAbsenceWhenALowerLayerIsUnreadable(t *testing.T) {
	s := kconfigtest.New(t)
	s.KWin["XDG_CONFIG_DIRS"] = filepath.Join(s.Home, "session-dirs")
	scope := scopeFor(t, s, kdeTerminal)
	if err := os.Mkdir(filepath.Join(s.SystemDir, "system.kdeglobals"), 0o700); err != nil {
		t.Fatal(err)
	}
	refused(t, s, checkPlan(s, absentText(), textValue("konsole")), desktopsettings.ReasonScopeUnproven)
	s.Write("kdeglobals", terminalDefault)
	refused(t, s, writeTarget(s, kdeTerminal, scope, absentText()), desktopsettings.ReasonScopeUnproven)
	// With no absence in the plan the lower layers do not matter.
	if err := checkPlan(s, textValue("konsole"), textValue("xterm")); err != nil {
		t.Fatalf("a plan between two values was refused: %v", err)
	}
}

// The user's own kdeglobals is the target file, not a cascade layer: its entries
// are classified as the user's, and a [$d] marker or a locale variant in it is
// unsupported state that no apply or revert overwrites.
func TestKdeglobalsUserCopyIsClassifiedAsTheUsers(t *testing.T) {
	for _, test := range []struct {
		name, content string
		reason        desktopsettings.Reason
	}{
		{"deletion marker", "[General]\nTerminalApplication[$d]\n", desktopsettings.ReasonValueUnsupported},
		{"locale variant", "[General]\nTerminalApplication[de]=konsole\n", desktopsettings.ReasonValueUnsupported},
		{"empty value", "[General]\nTerminalApplication=\n", desktopsettings.ReasonValueUnsupported},
		{"lock on the group", "[General][$i]\nTerminalApplication=konsole\n", desktopsettings.ReasonProfileUnsupported},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kconfigtest.New(t)
			scope := scopeFor(t, s, kdeTerminal)
			s.Write("kdeglobals", test.content)
			_, err := readTarget(s, kdeTerminal)
			refused(t, s, err, test.reason)
			refused(t, s, writeTarget(s, kdeTerminal, scope, textValue("xterm")), test.reason)
			if got := s.Content("kdeglobals"); got != test.content {
				t.Fatalf("the file changed: %q", got)
			}
		})
	}
}
