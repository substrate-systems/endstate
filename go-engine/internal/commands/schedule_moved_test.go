// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/saves"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// onRealRegistrars gives the test each registrar of Endstate over an invented system.
func onRealRegistrars(t *testing.T, test func(c *dailyPC)) {
	if runtime.GOOS == "windows" {
		t.Skip("the scheduler is a shell script")
	}
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{
		"schtasks": func(t *testing.T) scheduler { return &windowsScheduler{file: windowsTasks(t)} },
	}
	if before["systemd"] != nil {
		schedulers["systemd"] = before["systemd"]
	}
	onEachScheduler(t, func(c *dailyPC) {
		withPackageManagerLock(c.T, filepath.Join(c.TempDir(), "package-managers.lock"))
		host := hostOSFn
		c.Cleanup(func() { hostOSFn = host })
		hostOSFn = func() string { return "windows" }
		c.Chdir(c.TempDir()) // the programs of Windows are here
		manifest := []byte(`{"version": 1, "name": "example", "apps": []}`)
		if err := errors.Join(os.MkdirAll(filepath.Join(c.root, "bin"), 0o755), os.WriteFile(filepath.Join(c.root, "bin", "endstate"), nil, 0o755),
			os.WriteFile(filepath.Join(c.root, "example.jsonc"), manifest, 0o600)); err != nil {
			c.Fatal(err)
		}
		c.own = c.engine(filepath.Join(c.root, "bin"))
		test(c)
	})
}

// engine is the path of the engine in a folder. A task of Windows counts only with a path of Windows, so that
// is a link to the program, and it leads nowhere when the program is gone.
func (c *dailyPC) engine(folder string) string {
	c.Helper()
	path := filepath.Join(folder, "endstate")
	if _, windows := c.scheduler.(*windowsScheduler); !windows {
		return path
	}
	link := "C:" + strings.ReplaceAll(path, "/", `\`) + ".exe"
	if err := os.Symlink(path, link); err != nil && !os.IsExist(err) {
		c.Fatal(err)
	}
	return link
}

// windowsScheduler is the registrar of Windows over the file of an invented schtasks.
type windowsScheduler struct {
	schedule.SchtasksRegistrar
	file string
}

func (s *windowsScheduler) command() []string {
	if run, _ := s.Registered(context.Background()); run != nil {
		return run.Command
	}
	return nil
}
func (s *windowsScheduler) remove() { _ = os.Remove(s.file) }
func (s *windowsScheduler) turnOff() {
	if raw, err := os.ReadFile(s.file); err == nil {
		text := strings.NewReplacer("\x00", "", "\xff\xfe", "").Replace(string(raw))
		_ = os.WriteFile(s.file, []byte(strings.Replace(text, "<Enabled>true<", "<Enabled>false<", 1)), 0o600)
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (c *dailyPC) registered() *schedule.DailyRun {
	c.Helper()
	run, err := c.Registered(context.Background())
	if err != nil {
		c.Fatal(err)
	}
	return run
}

func (c *dailyPC) switches() saves.Switches {
	c.Helper()
	switches, err := keptSavesFn().Switches()
	if err != nil {
		c.Fatal(err)
	}
	return switches
}

// agree compares the status with the system. A program that is gone saves nothing, whoever noted it.
func (c *dailyPC) agree(when string) {
	c.Helper()
	run, noted, daily := c.registered(), c.switches(), c.status().Daily
	want := run != nil && !run.Idle
	if want && noted.On() {
		want = run.Command[0] == c.own || run.Command[0] == noted.Program && isFile(noted.Program)
		for dir := stateDirInCommand(run); want && !isFolder(dir); dir = filepath.Dir(dir) {
			want = !isFile(dir) // the drive is away
		}
	}
	if daily.Registered != want || want && (daily.Reason != "" || daily.Interval != run.Interval) {
		c.Errorf("%s: the status says %+v, and the system has %+v; noted %+v, this program %s", when, daily, run, noted, c.own)
	}
	if !want && daily.Reason == "" && noted.On() {
		c.Errorf("%s: nobody says why there is no daily run: %+v", when, daily)
	}
}

// runIt is what the system does at the time of the daily run.
func (c *dailyPC) runIt() {
	c.Helper()
	run := c.registered()
	if run == nil || run.Idle || !isFile(run.Command[0]) {
		return
	}
	root, state := os.Getenv("ENDSTATE_ROOT"), os.Getenv("ENDSTATE_STATE_ROOT")
	defer func() { c.Setenv("ENDSTATE_ROOT", root); c.Setenv("ENDSTATE_STATE_ROOT", state) }()
	c.Setenv("ENDSTATE_STATE_ROOT", run.Argument("--state-root"))
	_, _ = RunSchedule(ScheduleFlags{Subcommand: "run", Root: run.Argument("--root")}) // a run without its drive fails
}

func (c *dailyPC) refresh() {
	c.Helper()
	if _, err := RunSaves(SavesFlags{Subcommand: "refresh"}); err != nil {
		c.Fatalf("refresh: %+v", err)
	}
}

func (c *dailyPC) enabledIn(folder string) bool {
	return isFolder(folder) && c.config(folder).Enabled
}

// Endstate notes which program the daily run starts, and with which state folder. Both can go away: with a
// new installation, with a folder that the person moved, or with a drive. Then a note says nothing.
func TestTheNotesOfWhatIsGone(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		caller, home, drive := filepath.Join(c.root, "state"), filepath.Join(c.root, "old"), filepath.Join(c.root, "drive")
		old, state, own := filepath.Join(home, "endstate"), filepath.Join(drive, "state"), c.own
		starts := c.engine(home)
		manifest := filepath.Join(c.root, "example.jsonc")
		programs := map[string]func() error{
			"program there":           func() error { return nil },
			"program gone":            func() error { return os.RemoveAll(home) },
			"program is a folder now": func() error { return errors.Join(os.Remove(old), os.Mkdir(old, 0o755)) },
		}
		folders := map[string]func() error{
			"state there":  func() error { return nil },
			"state gone":   func() error { return os.RemoveAll(state) },
			"drive absent": func() error { return errors.Join(os.RemoveAll(drive), os.WriteFile(drive, nil, 0o600)) },
		}
		commands := []string{"status", "on", "off", "enable", "disable", "saves refresh", "the daily run"}
		for _, was := range []struct{ saves, check bool }{{true, false}, {true, true}, {false, true}} {
			for program, change := range programs {
				for folder, take := range folders {
					for _, command := range commands {
						when := fmt.Sprintf("%s, %s, saves %v, check %v, then %s", program, folder, was.saves, was.check, command)

						// The old Endstate makes the daily run.
						c.remove()
						if err := errors.Join(os.RemoveAll(caller), os.RemoveAll(home), os.RemoveAll(drive), os.MkdirAll(home, 0o755),
							os.WriteFile(old, nil, 0o755), keptSavesFn().SetSwitches(saves.Switches{})); err != nil {
							c.Fatal(err)
						}
						c.own = starts
						c.Setenv("ENDSTATE_ROOT", home)
						c.Setenv("ENDSTATE_STATE_ROOT", state)
						if was.check {
							c.check("weekly", false)
						}
						if was.saves {
							c.set("on")
						}
						if was.check { // the new Endstate has a copy of its folder
							cfg := c.config(state)
							if err := errors.Join(os.MkdirAll(filepath.Join(caller, "schedule"), 0o755), schedule.WriteConfig(schedule.ConfigPath(caller), &cfg)); err != nil {
								c.Fatal(err)
							}
						}
						if err := errors.Join(change(), take()); err != nil {
							c.Fatal(err)
						}
						c.own = own
						c.Setenv("ENDSTATE_ROOT", c.root)
						c.Setenv("ENDSTATE_STATE_ROOT", "")
						c.agree(when + ", before")
						before := c.registered()

						// Settings of a root that is there belong to it, as the units of a client whose settings are there.
						refused := was.check && isFolder(home)
						_, windows := c.scheduler.(*windowsScheduler)
						refused = refused || !windows && !was.check && isFolder(state)

						switch command {
						case "status":
							c.status()
						case "on":
							if daily := c.set("on"); !daily.Registered || daily.Reason != "" {
								c.Errorf("%s: %+v", when, daily)
							}
							run := c.registered()
							if run == nil || run.Idle || !isFile(run.Command[0]) || stateDirOf(run) == "" {
								c.Errorf("%s: the system has %+v", when, run)
							} else if run.Interval != before.Interval || run.Time != before.Time {
								c.Errorf("%s: the run changed its time: %+v, and was %+v", when, run, before)
							} else if program != "program there" && run.Command[0] != c.own {
								c.Errorf("%s: the run starts %s", when, run.Command[0])
							}
							if root := run.Argument("--root"); !isFolder(root) {
								c.Errorf("%s: the run has the root %s, which is gone", when, root)
							}
						case "off":
							daily := c.set("off")
							if stays := was.check; (c.registered() != nil) != stays || daily.Registered != stays || daily.Reason != "" {
								c.Errorf("%s: %+v, and the system has %+v", when, daily, c.registered())
							}
						case "enable":
							_, err := RunSchedule(ScheduleFlags{Subcommand: "enable", Manifest: manifest, Interval: "daily", Time: "07:45"})
							if (err != nil) != refused {
								c.Errorf("%s: %+v", when, err)
							}
							if run := c.registered(); err == nil && (run.Command[0] != c.own || run.Argument("--root") != c.root || run.Time != "07:45" || !c.status().Enabled) {
								c.Errorf("%s: the system has %+v", when, run)
							} else if err != nil && !slices.Equal(run.Command, before.Command) {
								c.Errorf("%s: refused, and the system has %+v", when, run)
							}
						case "disable":
							_, err := RunSchedule(ScheduleFlags{Subcommand: "disable"})
							if (err != nil) != (refused && was.check) {
								c.Errorf("%s: %+v", when, err)
							}
							if stays := was.saves || err != nil; (c.registered() != nil) != stays || c.status().Enabled != (err != nil && was.check) {
								c.Errorf("%s: %+v, and the system has %+v", when, c.status(), c.registered())
							}
						case "saves refresh":
							c.refresh()
							if run := c.registered(); run == nil || !slices.Equal(run.Command, before.Command) {
								c.Errorf("%s: the system has %+v", when, run)
							}
						case "the daily run":
							c.runIt()
						}
						if folder != "state there" && command != "the daily run" && isFolder(state) {
							c.Errorf("%s: it made the folder that was gone", when)
						}
						c.agree(when)
						if command == "the daily run" { // it can have made its folder again
							if c.set("off"); (c.registered() != nil) != was.check {
								c.Errorf("%s, then off: the system has %+v", when, c.registered())
							}
						}
						if c.Failed() {
							c.FailNow()
						}
					}
				}
			}
		}
	})
}

// The check is on, and somebody turned its daily run off beside Endstate. off says what the status says.
func TestOffWithACheckThatDoesNotStart(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		c.check("weekly", false)
		c.set("on")
		c.turnOff()
		daily := c.set("off")
		if daily.Registered || daily.Reason != dailyRunIdle || daily.Remedy == "" || daily != c.status().Daily {
			c.Errorf("off = %+v, and the status says %+v", daily, c.status().Daily)
		}
		if run := c.registered(); run == nil || !run.Idle {
			c.Errorf("the system has %+v", run)
		}
	})
}

// A new engine takes the place of an old one. The time is the one that the system has, whatever is noted.
func TestOnKeepsTheTimeOfTheSystem(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		old, own := filepath.Join(c.root, "old"), c.own
		if err := errors.Join(os.Mkdir(old, 0o755), os.WriteFile(filepath.Join(old, "endstate"), nil, 0o755)); err != nil {
			c.Fatal(err)
		}
		c.own = c.engine(old)
		c.check("weekly", false) // at 18:30
		cfg := c.config(c.folder)
		cfg.Time, cfg.Interval = "", ""
		if err := errors.Join(schedule.WriteConfig(schedule.ConfigPath(c.folder), &cfg), os.RemoveAll(old)); err != nil {
			c.Fatal(err)
		}
		c.own = own
		c.set("on")
		if run := c.registered(); run.Command[0] != own || run.Time != "18:30" || run.Interval != "weekly" {
			c.Errorf("the system has %+v", run)
		}
	})
}

// The state folder of another Endstate is gone, and its root is there. on works with the settings of the
// caller, and does not lock the caller out of them.
func TestOnWritesNoRootOfAnotherEndstate(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		other, state := filepath.Join(c.root, "other"), filepath.Join(c.root, "other state")
		if err := errors.Join(os.Mkdir(other, 0o755), os.WriteFile(filepath.Join(other, "endstate"), nil, 0o755)); err != nil {
			c.Fatal(err)
		}
		own := c.own
		c.own = c.engine(other)
		c.Setenv("ENDSTATE_ROOT", other)
		c.Setenv("ENDSTATE_STATE_ROOT", state)
		c.set("on")
		if err := os.RemoveAll(state); err != nil {
			c.Fatal(err)
		}

		c.own = own
		c.Setenv("ENDSTATE_ROOT", c.root)
		c.terminal()
		c.set("on")
		if root := c.registered().Argument("--root"); root != c.root || c.config(c.folder).Root != c.root {
			c.Errorf("the run has the root %s, and the settings %s", root, c.config(c.folder).Root)
		}
		for _, command := range []string{"enable", "disable"} {
			if _, err := RunSchedule(ScheduleFlags{Subcommand: command, Manifest: filepath.Join(c.root, "example.jsonc")}); err != nil {
				c.Errorf("%s: %+v", command, err)
			}
		}
	})
}

// With the check alone, saves refresh registers nothing, so the answer names the command that does.
func TestTheRemedyOfAMissingRun(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		c.check("daily", false)
		c.remove()
		if daily := c.status().Daily; daily.Reason != dailyRunMissing || !strings.Contains(daily.Remedy, "schedule enable") {
			c.Errorf("with the check alone: %+v", daily)
		}
		on := true
		if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
			c.Fatal(err)
		}
		if daily := c.status().Daily; daily.Reason != dailyRunMissing || !strings.Contains(daily.Remedy, "saves refresh") {
			c.Errorf("with the switch: %+v", daily)
		}
	})
}

// A person moves Endstate, takes its drive away, installs it again, and uses it from two clients. After each
// step the status says what the system has.
func TestEachWayOfMovingEndstate(t *testing.T) {
	onRealRegistrars(t, func(c *dailyPC) {
		terminal, terminalRoot, manifest := c.own, c.root, filepath.Join(c.root, "example.jsonc")
		for seed := range uint64(30) {
			random := rand.New(rand.NewPCG(seed, 1))
			base := filepath.Join(c.TempDir(), "computer")
			drive, away := filepath.Join(base, "drive"), filepath.Join(base, "in the pocket")
			home := filepath.Join(drive, "endstate")
			install := func(root string) error {
				return errors.Join(os.MkdirAll(root, 0o755), os.WriteFile(filepath.Join(root, "endstate"), nil, 0o755))
			}
			c.remove()
			if err := errors.Join(install(home), os.RemoveAll(filepath.Join(terminalRoot, "state")), keptSavesFn().SetSwitches(saves.Switches{})); err != nil {
				c.Fatal(err)
			}
			old, trail := home, []string{}
			app := true
			client := func() {
				c.own, c.folder = terminal, filepath.Join(terminalRoot, "state")
				c.Setenv("ENDSTATE_ROOT", terminalRoot)
				if app && isFile(filepath.Join(home, "endstate")) {
					c.own, c.folder = c.engine(home), filepath.Join(home, "state")
					c.Setenv("ENDSTATE_ROOT", home)
				}
			}
			for range 14 {
				driveIsHere := isFolder(drive)
				what := []string{"on", "off", "on", "off", "enable", "disable", "status", "refresh", "run", "turn off", "other client",
					"move the folder", "move the program", "take the drive", "bring the drive", "install at the old path"}[random.IntN(16)]
				trail = append(trail, what)
				client()
				gone, hadCheck := c.switches().StateRoot, c.enabledIn(c.folder)
				if isFolder(gone) || gone == c.folder { // each client can make its own
					gone = ""
				}
				var err error
				switch what {
				case "on":
					if daily := c.set("on"); !daily.Registered || daily.Reason != "" {
						c.Errorf("on = %+v", daily)
					} else if run := c.registered(); !isFile(run.Command[0]) || run.Idle || stateDirOf(run) == "" {
						c.Errorf("on, and the system has %+v", run)
					}
				case "off":
					stays := false
					if run := c.registered(); run != nil {
						theirs := cmp.Or(stateDirOf(run), c.switches().StateRoot)
						_, err := os.Stat(schedule.ConfigPath(stateDirOf(run)))
						stays = c.enabledIn(theirs) || hadCheck && (stateDirOf(run) == "" || err != nil)
					}
					if daily := c.set("off"); (c.registered() != nil) != stays || !stays && daily.Reason != "" {
						c.Errorf("off = %+v, the run stays: %v, and the system has %+v", daily, stays, c.registered())
					}
				case "enable", "disable":
					// Settings with another root that is there refuse both. On Linux the units of a client whose
					// settings are there can do so too.
					saved := c.config(c.folder).Root
					refuses := saved != "" && saved != os.Getenv("ENDSTATE_ROOT") && isFolder(saved)
					_, windows := c.scheduler.(*windowsScheduler)
					can := refuses
					if run := c.registered(); run != nil && !windows {
						theirs := stateDirOf(run)
						can = can || theirs != "" && theirs != c.folder && c.config(theirs).Registration != nil
					}
					if _, failure := RunSchedule(ScheduleFlags{Subcommand: what, Manifest: manifest, Time: "07:45"}); failure != nil && !can || failure == nil && refuses {
						c.Errorf("%s with the root %q in the settings: %+v", what, saved, failure)
					}
				case "refresh":
					c.refresh()
				case "run":
					c.runIt()
					gone = ""
				case "turn off":
					if c.registered() != nil {
						c.turnOff()
					}
				case "other client":
					app = !app
				case "move the folder":
					if driveIsHere && isFolder(home) {
						next := filepath.Join(drive, fmt.Sprint("endstate ", len(trail)))
						err, old, home = os.Rename(home, next), home, next
					}
				case "move the program":
					if driveIsHere && isFile(filepath.Join(home, "endstate")) {
						next := filepath.Join(drive, fmt.Sprint("endstate ", len(trail)))
						err = errors.Join(os.MkdirAll(next, 0o755), os.Rename(filepath.Join(home, "endstate"), filepath.Join(next, "endstate")))
						old, home = home, next
					}
				case "take the drive":
					if driveIsHere {
						err = errors.Join(os.Rename(drive, away), os.WriteFile(drive, nil, 0o600))
					}
				case "bring the drive":
					if !driveIsHere {
						err = errors.Join(os.Remove(drive), os.Rename(away, drive))
					}
				case "install at the old path":
					if driveIsHere {
						err, home = install(old), old
					}
				}
				if err != nil {
					c.Fatal(err)
				}
				if gone != "" && isFolder(gone) && !slices.Contains([]string{"bring the drive", "install at the old path"}, what) {
					c.Errorf("%s made %s, which was gone", what, gone)
				}
				client()
				c.agree(what)
				if c.Failed() {
					c.Fatalf("seed %d: %q", seed, trail)
				}
			}
		}
	})
}
