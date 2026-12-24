// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

const (
	kritaFlatpak    = ".var/app/org.kde.krita/config/kritarc"
	kritaOwn        = "firstRun=false\n\n[MainWindow]\nState=1\n" // as Krita leaves it
	kritaValue      = "undoStackLimit=50\n"
	kritaNotThere   = "Krita is not installed yet and makes its settings file at its first start, so its preferences are not written yet. Apply installs it and then says what to do."
	kritaBesideHost = "package beside the Flatpak"
)

// onKritaHost runs body on a computer that has Krita as label says, with a
// transfer of one preference and the path of the app's settings file. On
// "Flatpak" nothing is there and a run installs it.
func onKritaHost(t *testing.T, label string, body func(transfer, file string)) {
	t.Helper()
	withShippedCatalog(t)
	observed, oldRoot := settingProcesses, hostRoot
	t.Cleanup(func() { settingProcesses, hostRoot = observed, oldRoot })
	settingProcesses, hostRoot = processes(), t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"paint","refs":{"windows":"KDE.Krita"}}],
	"settings":[{"appId":"paint","moduleId":"apps.krita","sourceOs":"windows","id":"history.undoLimit","value":50}]}`)
	if label == "Windows" {
		placeOnHostOS(t, "windows")
		winget := &mockDriver{installed: map[string]bool{"KDE.Krita": true}, versions: map[string]string{}}
		withMockDriver(winget, func() {
			newDriverFn = func() (driver.Driver, error) { return wingetDriver{winget}, nil }
			body(mf, filepath.Join(home, "AppData/Local/kritarc"))
		})
		return
	}
	file, packages := filepath.Join(home, kritaFlatpak), map[string]bool{"krita": label == "distribution package" || label == kritaBesideHost}
	if label == "distribution package" {
		file = filepath.Join(home, ".config/kritarc")
	}
	flatpak := &fakeBrewDriver{installed: map[string]bool{"org.kde.krita": label == kritaBesideHost}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.APT, installed: packages})
	placeOnHostOS(t, "linux")
	withRealizerOnly(capableRealizer(setOf(1)), func() { body(mf, file) })
}

// ofKrita gives the messages about the app, by code.
func ofKrita(warnings []CommandWarning) map[string]string {
	said := map[string]string{}
	for _, w := range warnings {
		if w.ModuleID == "apps.krita" {
			said[w.Code] += w.Message
		}
	}
	return said
}

func planKrita(t *testing.T, transfer string) (*PlanResult, map[string]string) {
	t.Helper()
	raw, e := RunPlan(PlanFlags{Manifest: transfer})
	if e != nil {
		t.Fatal(e)
	}
	return raw.(*PlanResult), ofKrita(raw.(*PlanResult).Warnings)
}

func applyKrita(t *testing.T, transfer string, dryRun bool) (*ApplyResult, map[string]string) {
	t.Helper()
	raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true, DryRun: dryRun})
	if e != nil {
		t.Fatal(e)
	}
	return raw.(*ApplyResult), ofKrita(raw.(*ApplyResult).Warnings)
}

func fileHolds(t *testing.T, step, file, want string) {
	t.Helper()
	if data, err := os.ReadFile(file); err != nil || string(data) != want {
		t.Fatalf("%s: holds %q (%v), want %q", step, data, err, want)
	}
}

// Where no run has shown that Krita takes a file that Endstate made, the person
// starts it once and applies again.
func TestKritaPreferencesWaitForItsFirstStart(t *testing.T) {
	for label, start := range map[string]string{
		"Windows": "Krita has not made its settings file yet. Start Krita once",
		"Flatpak": `the Flatpak of Krita has not made its settings file yet. Start the Flatpak of Krita once with "flatpak run org.kde.krita"`,
	} {
		t.Run(label, func(t *testing.T) {
			onKritaHost(t, label, func(transfer, file string) {
				waits := func(again string) string {
					return "The preferences of Krita are not written, because " + start + ", close it, then " + again + "."
				}
				before := waits("apply")
				if label == "Flatpak" { // the run installs it
					before = kritaNotThere
				}
				if _, said := planKrita(t, transfer); len(said) != 1 || said["app_migration_pending"] != before {
					t.Errorf("plan: %q", said)
				}
				applied, said := applyKrita(t, transfer, false)
				if _, err := os.Lstat(file); !os.IsNotExist(err) {
					t.Fatalf("the file is there: %v", err)
				}
				if len(said) != 1 || said["app_migration_pending"] != waits("apply again") || applied.Outcome != "partial" || applied.Settings[0].Status != "skipped" || applied.Settings[0].Reason != "app_migration_pending" {
					t.Fatalf("apply: %q, outcome %s, settings %+v", said, applied.Outcome, applied.Settings)
				}
				raw, e := RunVerify(VerifyFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				for _, item := range raw.(*VerifyResult).Results {
					if item.Type == "setting" && (item.Status != "skipped" || item.Reason != "app_migration_pending") {
						t.Errorf("verify: %+v", item)
					}
				}
				putFile(t, file, kritaOwn) // the person starts Krita
				if applied, said = applyKrita(t, transfer, false); len(said) != 0 || applied.Settings[0].Status != "applied" {
					t.Fatalf("apply again: %q, settings %+v", said, applied.Settings)
				}
				fileHolds(t, "apply again", file, kritaValue+kritaOwn)
			})
		})
	}
	t.Run("distribution package", func(t *testing.T) {
		onKritaHost(t, "distribution package", func(transfer, file string) {
			if applied, said := applyKrita(t, transfer, false); len(said) != 0 || applied.Settings[0].Status != "applied" {
				t.Fatalf("%q, settings %+v", said, applied.Settings)
			}
			fileHolds(t, "apply", file, kritaValue)
		})
	})
}

var runsKrita = regexp.MustCompile(`Start the Flatpak of Krita once with "flatpak run ([A-Za-z.]+)", close it, then apply again\.`)

// The person has another copy of Krita and knows only that one. To start it
// changes nothing, so the text names the Flatpak, and to do what the text says
// ends the wait.
func TestKritaBesideAnotherCopyDoesNotWaitForEver(t *testing.T) {
	for label, tc := range map[string]struct {
		host, beside string
		make         func(home string) string // puts the other copy there, gives its own settings file
	}{
		"snap": {"Flatpak", "the snap krita", func(home string) string {
			putFile(t, filepath.Join(hostRoot, "snap/krita/current/meta/snap.yaml"), "")
			return filepath.Join(home, "snap/krita/current/.config/kritarc")
		}},
		"Nix program": {"Flatpak", "the Nix program krita", func(home string) string {
			putFile(t, filepath.Join(home, ".nix-profile/bin/krita"), "")
			return filepath.Join(home, ".config/kritarc")
		}},
		"distribution package": {kritaBesideHost, "the apt package krita", func(home string) string {
			return filepath.Join(home, ".config/kritarc")
		}},
	} {
		t.Run(label, func(t *testing.T) {
			onKritaHost(t, tc.host, func(transfer, file string) {
				home := os.Getenv("HOME")
				own := tc.make(home)
				before := kritaNotThere
				if tc.host != "Flatpak" {
					before = `Start the Flatpak of Krita once with "flatpak run org.kde.krita", close it, then apply`
				}
				_, planned := planKrita(t, transfer)
				_, dry := applyKrita(t, transfer, true)
				for step, said := range map[string]map[string]string{"plan": planned, "dry run": dry} {
					if !strings.Contains(said["two_copies_installed"], tc.beside) || !strings.Contains(said["app_migration_pending"], before) {
						t.Errorf("%s: %q", step, said)
					}
				}
				waits := func(step string) string {
					t.Helper()
					applied, said := applyKrita(t, transfer, false)
					found := runsKrita.FindStringSubmatch(said["app_migration_pending"])
					if found == nil || !strings.Contains(said["two_copies_installed"], tc.beside) || applied.Settings[0].Reason != "app_migration_pending" {
						t.Fatalf("%s: %q, settings %+v", step, said, applied.Settings)
					}
					return found[1]
				}
				waits("apply")
				if _, said := planKrita(t, transfer); !strings.Contains(said["two_copies_installed"], tc.beside) || !strings.Contains(said["app_migration_pending"], "Start the Flatpak of Krita once") {
					t.Errorf("plan with the Flatpak: %q", said)
				}
				putFile(t, own, kritaOwn) // the person starts the copy that they know
				ref := waits("after a start of the other copy")
				putFile(t, filepath.Join(home, ".var/app", ref, "config/kritarc"), kritaOwn) // and then what the text says
				applied, said := applyKrita(t, transfer, false)
				if _, waiting := said["app_migration_pending"]; waiting || applied.Settings[0].Status != "applied" {
					t.Fatalf("the wait goes on: %q, settings %+v", said, applied.Settings)
				}
				fileHolds(t, "the Flatpak", file, kritaValue+kritaOwn)
				fileHolds(t, "the other copy", own, kritaOwn)
			})
		})
	}
}

// While Krita runs nothing is written and nothing is undone.
func TestKritaIsLeftAloneWhileItRuns(t *testing.T) {
	for label, process := range map[string]string{"Windows": "krita.exe", "distribution package": "krita", kritaBesideHost: "krita"} {
		t.Run(label, func(t *testing.T) {
			onKritaHost(t, label, func(transfer, file string) {
				putFile(t, file, kritaOwn)
				settingProcesses = processes(process)
				if plan, said := planKrita(t, transfer); plan.Settings[0].Reason != "app_running" || said["app_running"] == "" {
					t.Errorf("plan: %+v, %q", plan.Settings, said)
				}
				if applied, said := applyKrita(t, transfer, false); applied.Settings[0].Status != "skipped" || applied.Settings[0].Reason != "app_running" || said["app_running"] == "" {
					t.Errorf("apply: %+v, %q", applied.Settings, said)
				}
				fileHolds(t, "apply while it runs", file, kritaOwn)
				settingProcesses = processes()
				applied, _ := applyKrita(t, transfer, false)
				fileHolds(t, "apply", file, kritaValue+kritaOwn)
				undo := RollbackFlags{RunID: applied.StateRunID, Confirm: true, EnableRestore: true}
				settingProcesses = processes(process)
				if _, e := RunRollback(undo); e == nil || !strings.Contains(e.Message, "Krita is running") {
					t.Errorf("undo while it runs: %v", e)
				}
				fileHolds(t, "undo while it runs", file, kritaValue+kritaOwn)
				settingProcesses = processes()
				if _, e := RunRollback(undo); e != nil {
					t.Fatal(e)
				}
				fileHolds(t, "undo", file, kritaOwn)
			})
		})
	}
}

// Capture knows the distribution's Krita and reads its own file.
func TestCaptureKnowsTheDistributionsKrita(t *testing.T) {
	for label, source := range map[string]linuxSources{
		"apt": {apt: []string{"krita"}}, "dnf": {rpm: []string{"krita"}}, "pacman": {arch: []string{"krita"}}, "flatpak": {flatpak: []string{"org.kde.krita"}},
	} {
		t.Run(label, func(t *testing.T) {
			home, file := t.TempDir(), ".config/kritarc"
			if label == "flatpak" {
				file = kritaFlatpak
			}
			t.Setenv("XDG_CONFIG_HOME", "")
			putHome(t, home, map[string]string{file: kritaValue + kritaOwn})
			if values, warnings, _ := captureFromSources(t, source, home, CaptureFlags{}); strings.Join(values, ",") != "apps.krita/history.undoLimit=50" || len(warnings) != 0 {
				t.Errorf("captured %v, warnings %+v", values, warnings)
			}
		})
	}
}

// A run with the real app has shown that one start and close of Krita can write a
// refused file anew, so each command says that, and that a setting Krita cannot
// read is lost then, and names the copy. A value that is locked or out of bounds
// stays through a start, so there no text asks for one.
func TestARefusedFileOfKritaSaysHowToGetANewOne(t *testing.T) {
	const anew = " once and close it, which can write the file anew. A setting that Krita cannot read is lost then. After that, "
	for label, start := range map[string]string{
		"Windows": "Start Krita" + anew, "distribution package": "Start the distribution's package of Krita" + anew,
		kritaBesideHost: `Start the Flatpak of Krita once with "flatpak run org.kde.krita" and close it, which can write the file anew. A setting that Krita cannot read is lost then. After that, `,
	} {
		t.Run(label, func(t *testing.T) {
			onKritaHost(t, label, func(transfer, file string) {
				putFile(t, file, kritaOwn)
				run, _ := applyKrita(t, transfer, false)
				for content, refused := range map[string]bool{
					"undoStackLimit=200\nundoStackLimit=100\n": true, "[View]\nx=1\n[View]\ny=1\n": true, "no value\n": true,
					"undoStackLimit[$i]=200\n": false, "[$i]\n": false, "undoStackLimit=1001\n": false,
				} {
					putFile(t, file, content)
					plan, said := planKrita(t, transfer)
					applied, told := applyKrita(t, transfer, false)
					raw, e := RunVerify(VerifyFlags{Manifest: transfer})
					if e != nil {
						t.Fatal(e)
					}
					messages := map[string]string{"apply.": said["setting_unreadable"], "apply again.": told["setting_unreadable"]}
					for _, item := range raw.(*VerifyResult).Results {
						if item.Type == "setting" {
							messages["verify again."] = item.Message
						}
					}
					for again, message := range messages {
						if refused != strings.HasSuffix(message, start+again) || !refused && message != "" {
							t.Errorf("%q, %s %q", content, again, message)
						}
					}
					if plan.Settings[0].Reason != "setting_unreadable" || applied.Settings[0].Status != "failed" || applied.Settings[0].Reason != "setting_unreadable" {
						t.Errorf("%q: plan %+v, apply %+v", content, plan.Settings, applied.Settings)
					}
					fileHolds(t, "afterwards", file, content)
				}
				putFile(t, file, "no value\n")
				_, e := RunRollback(RollbackFlags{RunID: run.StateRunID, Confirm: true, EnableRestore: true})
				want := start
				if label == "distribution package" { // the record does not name the copy
					want = "Start Krita" + anew
				}
				if e == nil || !strings.HasSuffix(e.Message, want+"undo again.") {
					t.Errorf("undo: %v", e)
				}
			})
		})
	}
	t.Run("capture", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		putHome(t, home, map[string]string{".config/kritarc": "no value\n"})
		_, warnings, _ := captureFromSources(t, linuxSources{apt: []string{"krita"}}, home, CaptureFlags{})
		said := warnings["apps.krita"]
		if len(said) != 1 || said[0].Code != "setting_unreadable" || !strings.HasSuffix(said[0].Message, "If it is, start the distribution's package of Krita once and close it, which can write the file anew. A setting that Krita cannot read is lost then. After that, capture again.") {
			t.Errorf("warnings %+v", said)
		}
	})
}
