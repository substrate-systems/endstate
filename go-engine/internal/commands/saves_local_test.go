// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

func (c *pc) local() SavesRefresh {
	c.Helper()
	return c.refresh(SavesFlags{LocalOnly: true})
}

func statusOf(look SavesRefresh, source string) string {
	at := slices.IndexFunc(look.Sources, func(s ScanSource) bool { return s.Source == source })
	if at < 0 {
		return ""
	}
	return look.Sources[at].Status
}

// The daily run reads the uninstall list and the records of Chocolatey, and the look when Manage opens
// goes on from there.
func TestLocalLook(t *testing.T) {
	paint, notes, studio := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("winget", "Studio", "5.0")
	studio.listed = "5.0.0.77" // Winget and Windows write this version in two ways
	mixer, chess, player := winApp("chocolatey", "Mixer", "1.0"), winApp("uninstall_list", "Chess", "7"), winApp("msstore", "Player", "5")
	player.key, player.publisher = "", ""
	runtime := winApp("winget", "Runtime", "14.0")
	runtime.ref, runtime.name = "Microsoft.VCRedist.2015+.x64", "Example C++ Runtime"
	c := newPC(t, paint, notes, studio, mixer, chess, player, runtime)
	c.byHand(nil)
	if result := c.local(); result.Status != refreshSwitchedOff {
		t.Errorf("the switch is off: %+v", result)
	}
	c.switchOn(true)
	result := c.local()
	if result.Status != refreshUnchanged || !result.LocalOnly || len(result.NotSaved) > 0 {
		t.Errorf("nothing changed, and the look says %+v", result)
	}
	for source, want := range map[string]string{"winget": "not_checked", "msstore": "not_checked", "chocolatey": "succeeded", "uninstall_list": "succeeded"} {
		if got := statusOf(result, source); got != want {
			t.Errorf("%s is %q, want %q", source, got, want)
		}
	}

	paint.version, paint.key = "3.2", "ExamplePaint32"
	studio.version, studio.listed, player.version = "6.0", "6.0.0.12", "6"
	mixer.version, chess.version = "1.1", "8"
	radio := winApp("winget", "Radio", "2")
	c.apps = append(c.apps, radio, winApp("chocolatey", "Viewer", "1"))
	result = c.local()
	c.wantLines("changes", changeLines(result.Save.Changes),
		"moved winget Example.Paint 3.1 > 3.2", "moved chocolatey example-mixer 1.0 > 1.1", "moved uninstall_list ExampleChess 7 > 8", "new chocolatey example-viewer > 1")
	c.wantLines("notSaved", waitingLines(result), "needs_full_look: new uninstall_list ExampleRadio > 2")
	c.wantApps("the save", c.has(), "winget Example.Paint 3.2", "winget Example.Notes 2.5", "winget Example.Studio 5.0", "chocolatey example-mixer 1.1",
		"chocolatey example-viewer 1", "uninstall_list ExampleChess 8", "msstore Example.Player 5")
	at := slices.IndexFunc(c.newest().Apps, func(app manifest.App) bool { return app.Refs["windows"] == "Example.Paint" })
	if app := c.newest().Apps[at]; app.SeenSource != "winget" || *app.Fingerprint != (manifest.InstallFingerprint{Key: "ExamplePaint32", Publisher: "Paint Ltd", Version: "3.2"}) {
		t.Errorf("a setup and the next look would not find it: %+v, %+v", app, app.Fingerprint)
	}
	if result = c.local(); result.Status != refreshUnchanged {
		t.Errorf("the next day: %+v", result)
	}

	result = c.refresh(SavesFlags{})
	c.wantLines("changes with Winget", changeLines(result.Save.Changes), "moved winget Example.Studio 5.0 > 6.0", "new winget Example.Radio > 2", "moved msstore Example.Player 5 > 6")
	c.wantLines("notSaved with Winget", waitingLines(result))
	if result = c.local(); result.Status != refreshUnchanged || len(result.NotSaved) > 0 {
		t.Errorf("after the look with Winget: %+v", result)
	}
}

// What a look with Winget named goes on waiting while nobody asks Winget, since the same day.
func TestLocalLookKeepsWhatWaits(t *testing.T) {
	paint, notes, tool, music := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("winget", "Tool", "1.4"), winApp("winget", "Music", "1")
	tool.listed, notes.listed = "1.4.0.7", "2.5.0.7" // so only Winget sees another version
	music.publisher = "Example Studio"
	c := newPC(t, paint, notes, tool, music, winApp("winget", "Player", "1"))
	c.byHand(func(save *manifest.Manifest) {
		for i, app := range save.Apps {
			if app.Refs["windows"] == tool.ref {
				save.Apps[i].Version = "1.4"
			}
		}
	}, "example-music")
	c.switchOn(true)
	notes.version, notes.listed = "2.6", "2.6.0.1"
	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: c.refresh(SavesFlags{}).Save.ID}); err != nil {
		t.Fatalf("undo: %+v", err)
	}
	c.later()

	tool.version, tool.listed = "1.5", "1.5.0.1"
	radio := winApp("winget", "Radio", "2") // Winget knows it, and it can be the left-out one all the same
	radio.publisher, radio.ref = music.publisher, "Example.Music2"
	music.key, music.ref = "", "" // the left-out one is gone
	c.apps = []*pcApp{notes, tool, winApp("winget", "Player", "1")}
	first := c.now
	want := []string{"gone: gone winget Example.Paint 3.1 >", "held: moved winget Example.Tool 1.4 > 1.5", "undone: moved winget Example.Notes 2.5 > 2.6"}
	full := c.refresh(SavesFlags{})
	c.wantLines("with Winget", waitingLines(full), want...)
	local := c.local()
	c.wantLines("without it", waitingLines(local), want...)
	for i, change := range local.NotSaved {
		if change.Reason != "undone" && !change.Since.Equal(first) {
			t.Errorf("%s waits since %v, want %v", change.Ref, change.Since, first)
		}
		if len(full.NotSaved) != len(local.NotSaved) || !slices.Contains(full.NotSaved, change) {
			t.Errorf("row %d is another one: %+v", i, change)
		}
	}
	// A failed Winget is the same.
	c.fails["winget"], c.fails["msstore"] = errors.New("no answer"), errors.New("no answer")
	c.wantLines("while Winget fails", waitingLines(c.refresh(SavesFlags{})), want...)
	clear(c.fails)

	t.Run("it is there again", func(t *testing.T) {
		c.apps = append(c.apps, paint)
		c.wantLines("notSaved", waitingLines(c.local()), want[1:]...)
	})
	t.Run("the person accepts what changed", func(t *testing.T) {
		result := c.refresh(SavesFlags{LocalOnly: true, ByHand: true})
		c.wantLines("notSaved", waitingLines(result), want[1])
	})
	t.Run("a save by hand", func(t *testing.T) {
		c.byHand(nil)
		c.wantLines("notSaved", waitingLines(c.local()))
	})
}

// Without Winget, an app that waits keeps the name that Winget gave it, and it waits once.
func TestLocalLookNamesAnAppOnce(t *testing.T) {
	music := winApp("winget", "Music", "1")
	c := newPC(t, winApp("winget", "Paint", "3.1"), music)
	first := c.byHand(nil, "example-music").ID
	c.byHand(nil)
	c.switchOn(true)
	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: c.list().Newest.ID, To: first}); err != nil {
		t.Fatalf("go back: %+v", err)
	}
	c.later()
	c.wantLines("without Winget", waitingLines(c.local()), "may_be_left_out: new uninstall_list ExampleMusic > 1")
	for _, flags := range []SavesFlags{{}, {LocalOnly: true}, {LocalOnly: true}} {
		c.wantLines("after Winget named it", waitingLines(c.refresh(flags)), "may_be_left_out: new winget Example.Music > 1")
	}
	c.apps = c.apps[:1]
	c.wantLines("it is gone", waitingLines(c.local()))
}

func TestLocalLookWhenAListFails(t *testing.T) {
	paint, mixer, chess := winApp("winget", "Paint", "3.1"), winApp("chocolatey", "Mixer", "1.0"), winApp("uninstall_list", "Chess", "7")
	player := winApp("uninstall_list", "Player", "2")
	c := newPC(t, paint, mixer, player, chess)
	c.byHand(nil)
	c.switchOn(true)
	paint.version, mixer.version = "3.2", "1.1"
	c.apps = c.apps[:3]
	c.fails["chocolatey"] = errors.New("no answer")
	result := c.local()
	c.wantLines("changes without Chocolatey", changeLines(result.Save.Changes), "moved winget Example.Paint 3.1 > 3.2")
	c.wantLines("notSaved without Chocolatey", waitingLines(result), "gone: gone uninstall_list ExampleChess 7 >") // one of its packages would have an entry

	clear(c.fails)
	c.apps = c.apps[:2]
	c.fails["uninstall_list"] = errors.New("no answer")
	list := readARPInventoryFn
	readARPInventoryFn = func() []arp.Entry { return nil }
	result = c.local()
	c.wantLines("changes without the uninstall list", changeLines(result.Save.Changes), "moved chocolatey example-mixer 1.0 > 1.1")
	c.wantLines("notSaved without the uninstall list", waitingLines(result), "gone: gone uninstall_list ExampleChess 7 >")
	if again := c.refresh(SavesFlags{LocalOnly: true}); again.Status != refreshUnchanged {
		t.Errorf("the next day: %+v", again.Save.Changes)
	}
	readARPInventoryFn = list
	result = c.local()
	c.wantLines("notSaved with a part of the uninstall list", waitingLines(result), "gone: gone uninstall_list ExampleChess 7 >")
	if statusOf(result, "uninstall_list") != "failed" {
		t.Errorf("a part of the list counts as all of it: %+v", result.Sources)
	}

	clear(c.fails)
	c.wantLines("notSaved with both", waitingLines(c.local()), "gone: gone uninstall_list ExampleChess 7 >", "gone: gone uninstall_list ExamplePlayer 2 >")
	c.fails["chocolatey"] = driver.ErrUpdatesUnreadable
	if result = c.local(); statusOf(result, "chocolatey") != "failed" || result.Status != refreshUnchanged {
		t.Errorf("%+v", result)
	}
}

// A daily run starts no program on Windows, and on Linux only programs that read what is on the disk.
func TestALocalLookStartsOnlyWhatIsLocal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	choco := t.TempDir()
	bin, log := filepath.Join(choco, "bin"), filepath.Join(t.TempDir(), "log")
	if err := errors.Join(os.MkdirAll(bin, 0o755), os.MkdirAll(filepath.Join(choco, "lib", "tool"), 0o755)); err != nil {
		t.Fatal(err)
	}
	stub := `#!/bin/sh
echo "${0##*/} $*" >> "$ENDSTATE_TEST_LOG"
case "$ENDSTATE_TEST_ANSWER ${0##*/} $*" in
"apps flatpak list --runtime"*) echo org.example.Runtime ;;
"apps flatpak list"*name,version) printf 'org.example.Tool\tExample Tool\t1.0\n' ;;
"apps flatpak list"*) printf 'org.example.Tool\t1.0\n' ;;
"apps dnf"*|"apps rpm"*) printf 'tool\t1.0-1\tx86_64\n' ;;
"apps apt-mark"*) echo tool ;;
"apps dpkg-query"*) printf 'tool\t1.0\tii \tno\toptional\tutils\n' ;;
"apps pacman"*) echo 'tool 1.0-1' ;;
"apps zypper"*) printf 'S | Repository | Name | Version | Arch\n--+--+--+--+--\ni | Example | tool | 1.0-1 | x86_64\n' ;;
"apps nix"*) printf '{"version":3,"elements":{"tool":{"active":true,"attrPath":"legacyPackages.x86_64-linux.tool","originalUrl":"flake:nixpkgs","url":"flake:nixpkgs","storePaths":["/nix/store/00000000000000000000000000000000-tool-1.0"],"priority":5}}}\n' ;;
"apps "*) ;;
*) exit 1 ;;
esac
`
	for _, name := range strings.Fields("winget choco choco.exe powershell pwsh cmd reg flatpak snap nix nix-env brew dnf dnf5 yum rpm apt apt-get apt-cache apt-mark dpkg dpkg-query pacman zypper curl sh") {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Each of them reads the lists of this computer. Without the options, dnf and zypper would ask their sources.
	local := regexp.MustCompile(`^(flatpak list .*|snap debug api .*|nix profile list .*|rpm -q.*|dpkg-query .*|dpkg -S .*|apt-mark showmanual|pacman (--query|-Q).*|` +
		`dnf5? --disable-?repo=\* repoquery --(userinstalled|installed) .*|zypper .*--disable-repositories --no-refresh packages .*)$`)
	for _, system := range []string{"windows", "fedora"} {
		for _, answer := range []string{"apps", "nothing"} {
			t.Run(system+" "+answer, func(t *testing.T) {
				goos := "linux"
				if system == "windows" {
					goos = system
				}
				c := newSavesComputer(t, goos)
				withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
				t.Setenv("PATH", bin)
				t.Setenv("ENDSTATE_TEST_ANSWER", answer)
				t.Setenv("ENDSTATE_TEST_LOG", log)
				t.Setenv("ChocolateyInstall", choco)
				flatpaks, host, list := newFlatpakDriverFn, newHostPackagesFn, readARPInventoryFn
				t.Cleanup(func() { newFlatpakDriverFn, newHostPackagesFn, readARPInventoryFn = flatpaks, host, list })
				newFlatpakDriverFn = func() (driver.Driver, error) { return flatpak.New(), nil }
				real := distro.New()
				real.ReadFile = func(string) ([]byte, error) { return []byte("ID=" + system + "\n"), nil }
				newHostPackagesFn = func() hostPackages { return real }
				readARPInventoryFn = func() []arp.Entry { return []arp.Entry{{DisplayName: "Example Tool", DisplayVersion: "1"}} }
				c.keep(c.file("example", 0, saveContent{Apps: []manifest.App{wingetApp("Paint", "ExamplePaint", "1.0")}}, nil))
				_ = os.Remove(log)
				on := true
				if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
					t.Fatal(err)
				}
				answer, failure := RunSaves(SavesFlags{Subcommand: "refresh", LocalOnly: true})
				if failure != nil {
					t.Fatalf("%+v", failure)
				}
				text, _ := os.ReadFile(log)
				_ = os.Remove(log)
				started := strings.FieldsFunc(string(text), func(r rune) bool { return r == '\n' })
				if look := answer.(*SavesRefresh); len(look.Sources) == 0 || (len(started) == 0) != (system == "windows") {
					t.Errorf("the look says %+v and started %q", look, started)
				}
				for _, command := range started {
					if system == "windows" || !local.MatchString(command) {
						t.Errorf("the look started %q", command)
					}
				}
			})
		}
	}
}

// One package of Chocolatey can have two entries. The second one is no new app.
func TestLocalLookOfAPackageWithTwoEntries(t *testing.T) {
	c := newPC(t, winApp("winget", "Paint", "3.1"))
	c.byHand(nil)
	c.switchOn(true)
	c.apps = append(c.apps, winApp("chocolatey", "Mixer", "1"), winApp("uninstall_list", "Helper", "1"))
	records := chocolateyRecordsFn
	chocolateyRecordsFn = func() ([]driver.InstalledPackage, error) {
		packages, err := records()
		packages[0].InventoryLocalIdentifiers = append(packages[0].InventoryLocalIdentifiers, `ARP\Machine\X64\ExampleHelper`)
		return packages, err
	}
	result := c.local()
	c.wantLines("changes", changeLines(result.Save.Changes), "new chocolatey example-mixer > 1")
	c.wantLines("notSaved", waitingLines(result))
}

// An entry that Windows does not open says that an app is there, and not which version it has.
func TestADailyRunWithAClosedUninstallEntry(t *testing.T) {
	paint, chess := winApp("winget", "Paint", "3.1"), winApp("uninstall_list", "Chess", "7")
	c := newPC(t, paint, chess)
	c.byHand(nil)
	c.switchOn(true)
	c.apps = c.apps[:1]
	closedUninstallKeys = []string{chess.key}
	t.Cleanup(func() { closedUninstallKeys = nil })
	for _, flags := range []SavesFlags{{LocalOnly: true}, {}} {
		if result := c.refresh(flags); result.Status != refreshUnchanged || len(result.NotSaved) > 0 {
			t.Errorf("local %v: %s, %v", flags.LocalOnly, result.Status, waitingLines(result))
		}
	}
	closedUninstallKeys = nil
	c.wantLines("without the entry", waitingLines(c.local()), "gone: gone uninstall_list ExampleChess 7 >")
}

// A Chocolatey package can install the setup that Winget has too. Both name the one uninstall entry, and
// an app of the source that does not answer stays as it was.
func TestTwoPackagesOfOneUninstallEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		fails         string
		saved, beside *pcApp
	}{
		"Winget fails":     {"winget", winApp("winget", "Paint", "3.1"), winApp("chocolatey", "Paint", "3.1")},
		"Chocolatey fails": {"chocolatey", winApp("chocolatey", "Paint", "3.1"), winApp("winget", "Paint", "3.1")},
	} {
		start := func(t *testing.T) (c *pc, saved *pcApp, path string) {
			first, second := *tc.saved, *tc.beside
			c = newPC(t, &first, winApp("msstore", "Notes", "1"))
			c.byHand(nil)
			path, _ = seenCapture(t, CaptureFlags{})
			c.switchOn(true)
			c.apps = append(c.apps, &second)
			c.fails[tc.fails] = errors.New("no answer")
			return c, &first, captureOutputPathForTest(path)
		}
		of := func(save *manifest.Manifest) (refs []string) {
			for _, app := range save.Apps {
				if app.Refs["windows"] != "Example.Notes" {
					refs = append(refs, app.SeenSource+" "+app.Refs["windows"]+" "+app.SeenVersion)
				}
			}
			return refs
		}
		for _, local := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, local look %v", name, local), func(t *testing.T) {
				c, saved, _ := start(t)
				c.refresh(SavesFlags{LocalOnly: local})
				c.wantApps("the save", of(c.newest()), tc.saved.String())
				clear(c.fails)
				c.refresh(SavesFlags{LocalOnly: local})
				c.wantApps("the save when both answer", of(c.newest()), saved.String())
			})
		}
		t.Run(name+", scan and capture", func(t *testing.T) {
			c, _, path := start(t)
			if got := scan(t, ScanFlags{Manifest: path}).rows(); !slices.Contains(got, tc.beside.source+" "+tc.beside.ref+" not_checked/source_failed") {
				t.Errorf("rows = %q", got)
			}
			updated, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: path})
			save, err := manifest.LoadManifestOrBundle(captureOutputPathForTest(updated))
			if err != nil {
				t.Fatal(err)
			}
			c.wantApps("an updated save", of(save), tc.saved.String())
			c.byHand(nil)
			// The file of the person has the one program under the name that its source gave.
			c.wantApps("a save by hand", of(c.newest()), tc.beside.String())
		})
	}
}
