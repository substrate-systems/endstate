// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const libreOfficeItem = `<item oor:path="/org.openoffice.Office.Calc/Input"><prop oor:name="MoveSelectionDirection" oor:op="fuse"><value>2</value></prop></item>`

// onLibreOfficeHost runs body on a computer that has LibreOffice as label says,
// with a transfer of one preference and the path of the app's settings file.
func onLibreOfficeHost(t *testing.T, label string, body func(transfer, file string)) {
	t.Helper()
	withShippedCatalog(t)
	observed := settingProcesses
	t.Cleanup(func() { settingProcesses = observed })
	settingProcesses = processes()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"office","refs":{"windows":"TheDocumentFoundation.LibreOffice"}}],
	"settings":[{"appId":"office","moduleId":"apps.libreoffice","sourceOs":"windows","id":"calc.enterDirection","value":2}]}`)
	if label == "Windows" {
		placeOnHostOS(t, "windows")
		winget := &mockDriver{installed: map[string]bool{"TheDocumentFoundation.LibreOffice": true}, versions: map[string]string{}}
		withMockDriver(winget, func() {
			newDriverFn = func() (driver.Driver, error) { return wingetDriver{winget}, nil }
			body(mf, filepath.Join(home, "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"))
		})
		return
	}
	const below = "libreoffice/4/user/registrymodifications.xcu"
	file, packages := filepath.Join(home, ".var/app/org.libreoffice.LibreOffice/config", below), map[string]bool{}
	if label == "Nix package" {
		file = filepath.Join(home, ".config", below)
		mf = writeTempManifest(t, `{"version":1,"name":"from-linux","captureOs":"linux",
	"apps":[{"id":"office","refs":{"linux":"libreoffice"}}],
	"settings":[{"appId":"office","moduleId":"apps.libreoffice","sourceOs":"linux","id":"calc.enterDirection","value":2}]}`)
	}
	if label == "distribution package" {
		file, packages = filepath.Join(home, ".config", below), map[string]bool{"libreoffice-core": true}
	}
	oldRoot := hostRoot
	t.Cleanup(func() { hostRoot = oldRoot })
	hostRoot = t.TempDir()
	if label == "package beside the Flatpak" {
		packages["libreoffice-core"] = true
	}
	flatpak := &fakeBrewDriver{installed: map[string]bool{"org.libreoffice.LibreOffice": label == "package beside the Flatpak"}} // else a run installs the Flatpak
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.APT, installed: packages})
	placeOnHostOS(t, "linux")
	nix := capableRealizer(setOf(1))
	if label == "Nix package" {
		nix.currentSet = setOf(1, "libreoffice")
		nix.planDiff.Present = []realizer.Installable{{ID: "office", Ref: "libreoffice"}}
	}
	withRealizerOnly(nix, func() { body(mf, file) })
}

const libreOfficeWaits = "LibreOffice is not installed yet and makes its settings file at its first start, so its preferences are not written yet. Apply installs it and then says what to do."

// Where no run has shown that LibreOffice takes a file that Endstate made, the
// person starts it once and applies again.
func TestLibreOfficePreferencesWaitForItsFirstStart(t *testing.T) {
	for label, waits := range map[string]bool{"Windows": true, "Flatpak": true, "distribution package": false} {
		t.Run(label, func(t *testing.T) {
			onLibreOfficeHost(t, label, func(transfer, file string) {
				name, start := "LibreOffice", "LibreOffice once"
				if label == "Flatpak" {
					name, start = "the Flatpak of LibreOffice", `the Flatpak of LibreOffice once with "flatpak run org.libreoffice.LibreOffice"`
				}
				said := func(step string, warnings []CommandWarning, again string) {
					t.Helper()
					warnings = slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.ModuleID != "apps.libreoffice" })
					if again == "" {
						if len(warnings) != 0 {
							t.Errorf("%s: warnings %+v", step, warnings)
						}
						return
					}
					want := "The preferences of LibreOffice are not written, because " + name + " has not made its settings file yet. Start " + start + ", close it, then " + again + "."
					if again == libreOfficeWaits {
						want = again
					}
					if len(warnings) != 1 || warnings[0].Code != "app_migration_pending" || warnings[0].Message != want {
						t.Errorf("%s: warnings %+v", step, warnings)
					}
				}
				apply := func() *ApplyResult {
					t.Helper()
					raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					return raw.(*ApplyResult)
				}
				plan, again := "", ""
				if waits {
					plan, again = "apply", "apply again"
				}
				if label == "Flatpak" { // the run installs it
					plan = libreOfficeWaits
				}
				raw, e := RunPlan(PlanFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				said("plan", raw.(*PlanResult).Warnings, plan)
				applied := apply()
				said("apply", applied.Warnings, again)
				_, err := os.Lstat(file)
				if waits {
					if !os.IsNotExist(err) || applied.Settings[0].Status != "skipped" || applied.Settings[0].Reason != "app_migration_pending" || applied.Outcome != "partial" {
						t.Fatalf("file %v, outcome %s, settings %+v", err, applied.Outcome, applied.Settings)
					}
					// The person starts LibreOffice, which makes its file.
					putFile(t, file, string(configdoc.NewXCU()))
					applied = apply()
					said("apply again", applied.Warnings, "")
				}
				if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), libreOfficeItem) || applied.Settings[0].Status != "applied" {
					t.Fatalf("holds %q (%v), settings %+v", data, err, applied.Settings)
				}
			})
		})
	}
}

// A value that LibreOffice dropped is only gone from its file. Verify says what
// that means and does not claim to see who holds another value.
func TestVerifySaysWhyLibreOfficeDroppedAValue(t *testing.T) {
	empty := string(configdoc.NewXCU())
	other := strings.Replace(empty, "</oor:items>", strings.Replace(libreOfficeItem, ">2<", ">1<", 1)+"\n</oor:items>", 1)
	const says = "The settings file of LibreOffice does not hold this value. If Endstate wrote it, LibreOffice dropped it, because the app or an administrator has its own value, or it was reset. Endstate reads only this file and cannot see another value."
	for label, content := range map[string]string{"Windows": empty, "Flatpak": empty, "distribution package": empty, "Windows, another value": other} {
		t.Run(label, func(t *testing.T) {
			host, _, changed := strings.Cut(label, ",")
			onLibreOfficeHost(t, host, func(transfer, file string) {
				putFile(t, file, content)
				if host == "Flatpak" {
					if _, e := RunApply(ApplyFlags{Manifest: transfer}); e != nil { // installs it
						t.Fatal(e)
					}
				}
				for _, noRestore := range []bool{false, true} {
					raw, e := RunVerify(VerifyFlags{Manifest: transfer, NoRestore: noRestore})
					if e != nil {
						t.Fatal(e)
					}
					var item VerifyItem
					for _, r := range raw.(*VerifyResult).Results {
						if r.Type == "setting" {
							item = r
						}
					}
					status, reason, message := "fail", driver.ReasonConfigDrift, says
					if noRestore {
						status, reason = "skipped", settingRestoreDisabled
					}
					if noRestore || changed {
						message = ""
					}
					if item.Status != status || item.Reason != reason || item.Message != message {
						t.Errorf("no restore %v: %+v", noRestore, item)
					}
				}
			})
		})
	}
}

// A person can have chosen the whole suite or one program of it. Each package that
// the catalogue names stands for LibreOffice: the transfer lists the app, not the
// package, and carries its preferences.
func TestCaptureKnowsEachPackageOfLibreOffice(t *testing.T) {
	parts := []string{"libreoffice", "libreoffice-core", "libreoffice-writer", "libreoffice-calc", "libreoffice-impress", "libreoffice-draw", "libreoffice-math", "libreoffice-base"}
	sources := map[string]linuxSources{}
	for _, name := range parts {
		sources["apt "+name], sources["rpm "+name] = linuxSources{apt: []string{name}}, linuxSources{rpm: []string{name}}
	}
	for _, name := range []string{"libreoffice-fresh", "libreoffice-still"} {
		sources["pacman "+name] = linuxSources{arch: []string{name}}
	}
	sources["flatpak"] = linuxSources{flatpak: []string{"org.libreoffice.LibreOffice"}}
	for label, source := range sources {
		t.Run(label, func(t *testing.T) {
			home, folder := t.TempDir(), ".config"
			if label == "flatpak" {
				folder = ".var/app/org.libreoffice.LibreOffice/config"
			}
			t.Setenv("XDG_CONFIG_HOME", "")
			putHome(t, home, map[string]string{folder + "/libreoffice/4/user/registrymodifications.xcu": strings.Replace(string(configdoc.NewXCU()), "</oor:items>", libreOfficeItem+"\n</oor:items>", 1)})
			values, warnings, written := captureFromSources(t, source, home, CaptureFlags{})
			if !slices.Equal(values, []string{"apps.libreoffice/calc.enterDirection=2"}) || len(warnings) != 0 {
				t.Errorf("captured %v, warnings %+v", values, warnings)
			}
			var mf manifest.Manifest
			if err := json.Unmarshal(readCaptureManifestBytes(t, written), &mf); err != nil {
				t.Fatal(err)
			}
			if len(mf.Apps) != 1 || mf.Apps[0].ID != "libreoffice" || mf.Apps[0].Refs["linux"] != "org.libreoffice.LibreOffice" || len(mf.SourceInventory) != 0 {
				t.Errorf("listed %+v, inventory %v", mf.Apps, mf.SourceInventory)
			}
		})
	}
}

// ofLibreOffice gives the messages about the app, by code.
func ofLibreOffice(warnings []CommandWarning) map[string]string {
	said := map[string]string{}
	for _, w := range warnings {
		if w.ModuleID == "apps.libreoffice" {
			said[w.Code] += w.Message
		}
	}
	return said
}

var runsFlatpak = regexp.MustCompile(`Start the Flatpak of LibreOffice once with "flatpak run ([A-Za-z.]+)", close it, then apply again\.`)

// The person has another copy of LibreOffice and knows only that one. To start it
// changes nothing, so the text names the Flatpak, and to do what the text says
// ends the loop.
func TestLibreOfficeBesideAnotherCopyDoesNotWaitForEver(t *testing.T) {
	const below = "libreoffice/4/user/registrymodifications.xcu"
	for label, tc := range map[string]struct {
		host, beside string
		make         func(home string) string // puts the other copy there, gives its own settings file
	}{
		"snap": {"Flatpak", "the snap libreoffice", func(home string) string {
			putFile(t, filepath.Join(hostRoot, "snap/libreoffice/current/meta/snap.yaml"), "")
			return filepath.Join(home, "snap/libreoffice/current/.config", below)
		}},
		"Nix program": {"Flatpak", "the Nix program soffice", func(home string) string {
			putFile(t, filepath.Join(home, ".nix-profile/bin/soffice"), "")
			return filepath.Join(home, ".config", below)
		}},
		"distribution package": {"package beside the Flatpak", "the apt package libreoffice-core", func(home string) string {
			return filepath.Join(home, ".config", below)
		}},
	} {
		t.Run(label, func(t *testing.T) {
			onLibreOfficeHost(t, tc.host, func(transfer, file string) {
				home := os.Getenv("HOME")
				own := tc.make(home)
				apply := func(dryRun bool) (*ApplyResult, map[string]string) {
					t.Helper()
					raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true, DryRun: dryRun})
					if e != nil {
						t.Fatal(e)
					}
					return raw.(*ApplyResult), ofLibreOffice(raw.(*ApplyResult).Warnings)
				}
				raw, e := RunPlan(PlanFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				_, dry := apply(true)
				there := tc.host != "Flatpak"
				for step, said := range map[string]map[string]string{"plan": ofLibreOffice(raw.(*PlanResult).Warnings), "dry run": dry} {
					if !strings.Contains(said["two_copies_installed"], tc.beside) || !there && said["app_migration_pending"] != libreOfficeWaits || there && !strings.Contains(said["app_migration_pending"], "Start the Flatpak of LibreOffice once") {
						t.Errorf("%s: %q", step, said)
					}
				}
				waits := func(step string) string {
					t.Helper()
					applied, said := apply(false)
					found := runsFlatpak.FindStringSubmatch(said["app_migration_pending"])
					if found == nil || !strings.Contains(said["two_copies_installed"], tc.beside) || applied.Settings[0].Reason != "app_migration_pending" {
						t.Fatalf("%s: %q, settings %+v", step, said, applied.Settings)
					}
					return found[1]
				}
				waits("apply")
				if raw, e = RunPlan(PlanFlags{Manifest: transfer}); e != nil {
					t.Fatal(e)
				}
				if said := ofLibreOffice(raw.(*PlanResult).Warnings); !strings.Contains(said["two_copies_installed"], tc.beside) || !strings.Contains(said["app_migration_pending"], "Start the Flatpak of LibreOffice once") {
					t.Errorf("plan with the Flatpak: %q", said)
				}
				// The person starts the copy that they know.
				putFile(t, own, string(configdoc.NewXCU()))
				ref := waits("after a start of the other copy")
				// The person does what the text says.
				putFile(t, filepath.Join(home, ".var/app", ref, "config", below), string(configdoc.NewXCU()))
				applied, said := apply(false)
				if _, waiting := said["app_migration_pending"]; waiting || applied.Settings[0].Status != "applied" {
					t.Fatalf("the loop goes on: %q, settings %+v", said, applied.Settings)
				}
				if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), libreOfficeItem) {
					t.Errorf("the Flatpak's file holds %q (%v)", data, err)
				}
				if data, err := os.ReadFile(own); err != nil || string(data) != string(configdoc.NewXCU()) {
					t.Errorf("the other copy's file holds %q (%v)", data, err)
				}
				// Without a restore nothing is said of preferences.
				if raw, e := RunApply(ApplyFlags{Manifest: transfer}); e != nil || len(ofLibreOffice(raw.(*ApplyResult).Warnings)) != 0 {
					t.Errorf("without restore: %+v, %v", raw, e)
				}
			})
		})
	}
}

// A Nix copy reads the file of a distribution package. No run has shown that it
// takes one over, so its preferences wait too.
func TestLibreOfficeOfNixGetsNoCreatedFile(t *testing.T) {
	onLibreOfficeHost(t, "Nix package", func(transfer, file string) {
		apply := func() *ApplyResult {
			t.Helper()
			raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
			if e != nil {
				t.Fatal(e)
			}
			return raw.(*ApplyResult)
		}
		applied := apply()
		if _, err := os.Lstat(file); !os.IsNotExist(err) || len(applied.Settings) != 1 || applied.Settings[0].Reason != "app_migration_pending" ||
			!strings.Contains(ofLibreOffice(applied.Warnings)["app_migration_pending"], "Start the Nix package of LibreOffice once, close it") {
			t.Fatalf("file %v, settings %+v, warnings %+v, actions %+v", err, applied.Settings, applied.Warnings, applied.Actions)
		}
		putFile(t, file, string(configdoc.NewXCU()))
		if applied = apply(); applied.Settings[0].Status != "applied" {
			t.Fatalf("settings %+v", applied.Settings)
		}
	})
}

// LibreOffice can write a file that Endstate refuses anew at one start, so each
// command says that, and that a setting LibreOffice cannot read is lost then, and
// names the copy.
func TestARefusedFileOfLibreOfficeSaysHowToGetANewOne(t *testing.T) {
	const anew = " once and close it, which can write the file anew. A setting that LibreOffice cannot read is lost then. After that, "
	for label, start := range map[string]string{
		"Windows": "Start LibreOffice" + anew, "distribution package": "Start the distribution's package of LibreOffice" + anew,
		"package beside the Flatpak": `Start the Flatpak of LibreOffice once with "flatpak run org.libreoffice.LibreOffice" and close it, which can write the file anew. A setting that LibreOffice cannot read is lost then. After that, `,
	} {
		t.Run(label, func(t *testing.T) {
			onLibreOfficeHost(t, label, func(transfer, file string) {
				good := string(configdoc.NewXCU())
				run := func(step string, want bool) {
					t.Helper()
					raw, e := RunPlan(PlanFlags{Manifest: transfer})
					if e != nil {
						t.Fatal(e)
					}
					said := map[string]string{"apply.": ofLibreOffice(raw.(*PlanResult).Warnings)["setting_unreadable"]}
					if raw, e = RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true}); e != nil {
						t.Fatal(e)
					}
					applied := raw.(*ApplyResult)
					said["apply again."] = ofLibreOffice(applied.Warnings)["setting_unreadable"]
					if raw, e = RunVerify(VerifyFlags{Manifest: transfer}); e != nil {
						t.Fatal(e)
					}
					for _, item := range raw.(*VerifyResult).Results {
						if item.Type == "setting" {
							said["verify again."] = item.Message
							if item.Status != "fail" || item.Reason != "setting_unreadable" {
								t.Errorf("%s: verify gives %+v", step, item)
							}
						}
					}
					for again, message := range said {
						if want != strings.HasSuffix(message, start+again) || !want && message != "" {
							t.Errorf("%s, %s %q", step, again, message)
						}
					}
					if applied.Settings[0].Status != "failed" || applied.Settings[0].Reason != "setting_unreadable" {
						t.Errorf("%s: settings %+v", step, applied.Settings)
					}
				}
				putFile(t, file, "<!DOCTYPE x>"+good)
				run("a refused file", true)
				// LibreOffice keeps a value that is only out of bounds.
				putFile(t, file, strings.Replace(good, "</oor:items>", strings.Replace(libreOfficeItem, ">2<", ">7<", 1)+"\n</oor:items>", 1))
				run("a value out of bounds", false)

				putFile(t, file, good)
				raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
				if e != nil || raw.(*ApplyResult).Settings[0].Status != "applied" {
					t.Fatalf("%+v, %v", raw, e)
				}
				putFile(t, file, "<!DOCTYPE x>"+good)
				_, e = RunRollback(RollbackFlags{RunID: raw.(*ApplyResult).StateRunID, Confirm: true, EnableRestore: true})
				want := start
				if label == "distribution package" { // the record does not name the copy
					want = "Start LibreOffice" + anew
				}
				if e == nil || !strings.HasSuffix(e.Message, want+"undo again.") {
					t.Fatalf("undo: %v", e)
				}
			})
		})
	}
	t.Run("before it is installed", func(t *testing.T) {
		onLibreOfficeHost(t, "Flatpak", func(transfer, file string) {
			putFile(t, file, "<!DOCTYPE x>")
			raw, e := RunPlan(PlanFlags{Manifest: transfer})
			if e != nil {
				t.Fatal(e)
			}
			if said := ofLibreOffice(raw.(*PlanResult).Warnings)["setting_unreadable"]; said == "" || strings.Contains(said, "Start ") {
				t.Errorf("plan: %q", said)
			}
		})
	})
	for label, tc := range map[string]struct {
		sources       linuxSources
		folder, start string
	}{
		"capture, distribution package": {linuxSources{apt: []string{"libreoffice-core"}}, ".config", "start the distribution's package of LibreOffice once and"},
		"capture, Flatpak":              {linuxSources{flatpak: []string{"org.libreoffice.LibreOffice"}}, ".var/app/org.libreoffice.LibreOffice/config", `start the Flatpak of LibreOffice once with "flatpak run org.libreoffice.LibreOffice" and`},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", "")
			putHome(t, home, map[string]string{tc.folder + "/libreoffice/4/user/registrymodifications.xcu": "<!DOCTYPE x>"})
			_, warnings, _ := captureFromSources(t, tc.sources, home, CaptureFlags{})
			said := warnings["apps.libreoffice"]
			if len(said) != 1 || said[0].Code != "setting_unreadable" || !strings.HasSuffix(said[0].Message, "If it is, "+tc.start+" close it, which can write the file anew. A setting that LibreOffice cannot read is lost then. After that, capture again.") {
				t.Errorf("warnings %+v", said)
			}
		})
	}
}

// Only LibreOffice drops values from its file in this way.
func TestOnlyLibreOfficeIsSaidToDropAValue(t *testing.T) {
	catalog, err := shippedModules()
	if err != nil {
		t.Fatal(err)
	}
	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	for _, platform := range []string{"windows", "linux"} {
		hostOSFn = func() string { return platform }
		said := 0
		for _, m := range catalog {
			for id, def := range m.PortableSettings {
				office := def.Targets[platform].Format == "libreoffice-xcu"
				message := droppedMessage(m, id, &portable.Change{})
				if office != (message != "") {
					t.Errorf("%s, %s on %s: %q", m.ID, id, platform, message)
				}
				if office {
					said++
				}
			}
		}
		if said != 22 {
			t.Errorf("%s: %d preferences of LibreOffice", platform, said)
		}
	}
}

// soffice.bin is the process on both systems. While it runs nothing is written and
// nothing is undone.
func TestLibreOfficeIsLeftAloneWhileItRuns(t *testing.T) {
	for _, label := range []string{"Windows", "distribution package", "package beside the Flatpak"} {
		t.Run(label, func(t *testing.T) {
			onLibreOfficeHost(t, label, func(transfer, file string) {
				before := string(configdoc.NewXCU())
				putFile(t, file, before)
				holds := func(step, want string) {
					t.Helper()
					if data, err := os.ReadFile(file); err != nil || string(data) != want {
						t.Fatalf("%s: holds %q (%v)", step, data, err)
					}
				}
				settingProcesses = processes("soffice.bin")
				raw, e := RunPlan(PlanFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				if plan := raw.(*PlanResult); plan.Settings[0].Reason != "app_running" || ofLibreOffice(plan.Warnings)["app_running"] == "" {
					t.Errorf("plan: %+v, %+v", plan.Settings, plan.Warnings)
				}
				apply := func() *ApplyResult {
					t.Helper()
					raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					return raw.(*ApplyResult)
				}
				if applied := apply(); applied.Settings[0].Status != "skipped" || applied.Settings[0].Reason != "app_running" || ofLibreOffice(applied.Warnings)["app_running"] == "" {
					t.Errorf("apply: %+v, %+v", applied.Settings, applied.Warnings)
				}
				holds("apply while it runs", before)
				settingProcesses = processes()
				applied := apply()
				after := strings.Replace(before, "</oor:items>", libreOfficeItem+"\n</oor:items>", 1)
				holds("apply", after)
				undo := RollbackFlags{RunID: applied.StateRunID, Confirm: true, EnableRestore: true}
				settingProcesses = processes("soffice.bin")
				if _, e := RunRollback(undo); e == nil || !strings.Contains(e.Message, "LibreOffice is running") {
					t.Errorf("undo while it runs: %v", e)
				}
				holds("undo while it runs", after)
				settingProcesses = processes()
				if _, e := RunRollback(undo); e != nil {
					t.Fatal(e)
				}
				holds("undo", before)
			})
		})
	}
}
