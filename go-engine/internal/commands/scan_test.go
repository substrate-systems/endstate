// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// scanned is the answer of scan as the desktop app gets it.
type scanned struct {
	Apps           []ScanApp
	Changes        *ScanChanges
	Sources        []ScanSource
	SystemPackages *int
	Warnings       []CommandWarning
	raw            string
}

func scan(t *testing.T, flags ScanFlags) (answer scanned) {
	t.Helper()
	data, scanErr := RunScan(flags)
	if scanErr != nil {
		t.Fatalf("scan: %+v", scanErr)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatal(err)
	}
	answer.raw = string(raw)
	if answer.Apps == nil || answer.Sources == nil {
		t.Errorf("a list is null: %s", raw)
	}
	return answer
}

func (s scanned) rows() (rows []string) {
	for _, app := range s.Apps {
		rows = append(rows, strings.TrimSpace(scanText(app)))
	}
	return rows
}

func (s scanned) status(source string) string {
	for _, one := range s.Sources {
		if one.Source == source {
			return strings.TrimSuffix(one.Status+"/"+one.Reason, "/")
		}
	}
	return ""
}

// saveOf captures this computer as a person does.
func saveOf(t *testing.T) (path string) {
	t.Helper()
	withFakeGenerations(nil, nil, func() {
		result, err := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "saved.jsonc")})
		if err != nil {
			t.Fatalf("capture: %+v", err)
		}
		path = result.(*CaptureResult).OutputPath
	})
	return path
}

func writeSave(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "saved.jsonc")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// recordMac is a Mac with one app from Nix and two from Homebrew.
func recordMac(t *testing.T, nix *fakeRealizer, brewErr error) {
	t.Helper()
	oldGOOS, oldRealizer, oldBrew, oldTrace := captureGOOSFn, newRealizerFn, newBrewDriverFn, nixHasTraceFn
	t.Cleanup(func() {
		captureGOOSFn, newRealizerFn, newBrewDriverFn, nixHasTraceFn = oldGOOS, oldRealizer, oldBrew, oldTrace
	})
	nixHasTraceFn = func() bool { return false }
	captureGOOSFn = func() string { return "darwin" }
	newRealizerFn = func() (realizer.Realizer, error) { return nix, nil }
	newBrewDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{err: brewErr, apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.12"}, {Ref: "cask:player", DisplayName: "player"}}}, nil
	}
}

// Two lists of one computer that differ would show the person a change that nobody made.
func TestScanNamesTheAppsOfASave(t *testing.T) {
	for _, tc := range []struct {
		system string
		put    func(*testing.T)
		// The save of a computer has these as well, and scan shows none of them.
		noRow []string
	}{
		{system: "windows", put: func(t *testing.T) { recordWindows(t, nil) }},
		{system: "macos", put: func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, nil)
		}},
		{system: "linux", put: recordLinux},
	} {
		t.Run(tc.system, func(t *testing.T) {
			tc.put(t)
			look := func() {
				path := saveOf(t)
				alone, compared := scan(t, ScanFlags{}), scan(t, ScanFlags{Manifest: path})

				if len(alone.Apps) != strings.Count(alone.raw, `"installed":true`) {
					t.Errorf("a row of an installed app does not say so: %s", alone.raw)
				}
				if strings.Contains(alone.raw, `"change`) || strings.Contains(alone.raw, `"saved"`) || strings.Contains(alone.raw, `"reason"`) {
					t.Errorf("a change without a save: %s", alone.raw)
				}
				ids := map[string]bool{}
				for i, row := range compared.Apps {
					if row.Saved == nil || row.Change != "same" && row.Change != "not_checked" || row.Reason != "" && row.Reason != reasonNoVersion {
						t.Errorf("the save has another app: %+v", row)
						continue
					}
					ids[row.Saved.ID] = true
					row.Change, row.Reason, row.Saved = "", "", nil
					if i >= len(alone.Apps) || !reflect.DeepEqual(row, alone.Apps[i]) {
						t.Errorf("without a save the row %+v is another one in %v", row, alone.Apps)
					}
				}
				if len(alone.Apps) != len(compared.Apps) {
					t.Errorf("%d rows without a save, %d with one", len(alone.Apps), len(compared.Apps))
				}
				apps := readManifestApps(t, path)
				for _, app := range apps {
					if !ids[app["id"].(string)] {
						t.Errorf("no row for the saved app %v", app)
					}
				}
				if len(apps) < 3 || len(ids) != len(apps) {
					t.Errorf("%d apps in the save, %d in the scan", len(apps), len(ids))
				}
			}
			if tc.system == "linux" { // it reads the real catalogue
				look()
			} else {
				emptyCatalog(look)
			}
		})
	}
}

// A look at the computer leaves no trace, also not the ID that a save makes.
func TestScanChangesNoFile(t *testing.T) {
	recordLinux(t)
	path := saveOf(t)
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("ENDSTATE_ROOT", home)
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	ownPackageManagerLock(t)
	before := filesBelow(t, home)
	for _, flags := range []ScanFlags{{}, {Manifest: path}} {
		answer := scan(t, flags)
		if after := filesBelow(t, home); !slices.Equal(before, after) {
			t.Errorf("%+v changed files: %q, before %q", flags, after, before)
		}
		// A computer without an ID made no save that has one.
		if flags.Manifest != "" && !strings.Contains(answer.raw, `"sameComputer":false`) {
			t.Errorf("changes = %+v", answer.Changes)
		}
	}
}

// The screen says which of the apps are gone, new or in another version.
func TestScanComparesWithASave(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		path := saveOf(t)
		enumerate, listed := enumerateWingetSourceFn, readARPInventoryFn
		enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
			if source != "winget" {
				return enumerate(winget, source)
			}
			return []driver.InstalledPackage{
				{Ref: "Vendor.Player", DisplayName: "Player", Version: "2.5", InventoryRelationshipKnown: true, InventoryLocalIdentifiers: []string{"player"}},
				{Ref: "Vendor.Notes", DisplayName: "Notes", Version: "1.0", InventoryRelationshipKnown: true},
				{Ref: "SubstrateSystems.Endstate", DisplayName: "Endstate", Version: "3.0", InventoryRelationshipKnown: true},
				{Ref: "SubstrateSystems.EndstateCLI", DisplayName: "Endstate CLI", Version: "3.0", InventoryRelationshipKnown: true},
				{Ref: "Microsoft.VCRedist.2015+.x64", DisplayName: "Runtime", Version: "14.0", InventoryRelationshipKnown: true},
			}, nil
		}
		readARPInventoryFn = func() []arp.Entry {
			return append(listed(),
				arp.Entry{Key: "Endstate", DisplayName: "Endstate", Publisher: "Example", DisplayVersion: "3.0"},
				// The entry that Winget writes for its package, on a computer where Winget itself gives no answer.
				arp.Entry{Key: "SubstrateSystems.EndstateCLI_Microsoft.Winget.Source_8wekyb3d8bbwe", DisplayName: "Endstate command line", Publisher: "Example", DisplayVersion: "3.0"})
		}
		answer := scan(t, ScanFlags{Manifest: path})
		want := []string{
			"winget Vendor.Mixer gone", "msstore 9NBLGGH4NNS1 same", "winget Vendor.Notes new", "winget Vendor.Player moved/newer",
			"chocolatey ripgrep same", "uninstall_list Studio_is1 same",
		}
		if got := answer.rows(); !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
		if answer.Changes == nil || !strings.Contains(answer.raw, `"sameComputer":true`) || answer.Changes.SavedAt == "" || answer.Changes.Counts != (ScanCounts{Gone: 1, New: 1, Moved: 1, Same: 3}) {
			t.Errorf("changes = %+v", answer.Changes)
		}
		for _, row := range answer.Apps {
			if want := fmt.Sprint(row.Change != "gone"); installedText(row) != want {
				t.Errorf("%s: installed = %s, want %s", row.Ref, installedText(row), want)
			}
			if row.Change == "gone" && (row.Name != "Mixer" || row.Version != "" || row.Saved == nil || row.Saved.Version != "1.0") {
				t.Errorf("the gone app = %+v", row)
			}
		}
	})
}

// What a comparison knows beside the lists: the settings in the save, the path that proves
// an app installed by hand, and the package catalogue.
func TestScanReadsWhatTheSaveSays(t *testing.T) {
	recordWindows(t, nil)
	programs := t.TempDir()
	if err := os.WriteFile(filepath.Join(programs, "here.exe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	listed := readARPInventoryFn
	readARPInventoryFn = func() []arp.Entry {
		return append(listed(), studioEntry("{20}", "Example Studio", "20.0"), arp.Entry{Key: "rg", DisplayName: "RipGrep 14.1", Publisher: "Search Tools", DisplayVersion: "14.1"})
	}
	id := computerID()
	if id == "" {
		t.Fatal("the test computer has no ID")
	}
	save := func(rest string) string {
		return fmt.Sprintf(`{"version":1,"name":"s","captureOS":"windows","computerId":%q,"readSources":["winget","msstore","chocolatey","uninstall_list"],%s}`, id, rest)
	}
	quoted := func(path string) string { return string(must(json.Marshal(path))) }
	withMockCatalog(studioCatalog(programs), nil, func() {
		for _, tc := range []struct{ name, save, want, installed string }{
			{"nothing of the app", save(`"apps":[]`), "uninstall_list {20} new", "true"},
			{"its settings alone", save(`"apps":[],"configModules":["apps.example-studio"]`), "uninstall_list {20} not_checked/no_version", "true"},
			{"another version of it", save(`"apps":[{"id":"studio","displayName":"Example Studio","refs":{},"fingerprint":{"key":"{19}","publisher":"Example Software","version":"19.0"},"seenVersion":"19.0","seenSource":"uninstall_list"}]`),
				"uninstall_list {20} moved/newer", "true"},
			{"an app by hand that is here", save(`"apps":[{"id":"tool","refs":{},"manual":{"verifyPath":` + quoted(filepath.Join(programs, "here.exe")) + `}}]`), "by_hand tool not_checked/no_version", "true"},
			{"an app by hand that is gone", save(`"apps":[{"id":"tool","refs":{},"manual":{"verifyPath":` + quoted(filepath.Join(programs, "gone.exe")) + `}}]`), "by_hand tool gone", "false"},
			// Its entry is there, and belongs to the package of Chocolatey now.
			{"an app that a package manager has now", save(`"apps":[{"id":"rg","displayName":"RipGrep","refs":{},"fingerprint":{"key":"rg","publisher":"Search Tools","version":"13.0"},"seenVersion":"13.0","seenSource":"uninstall_list"}]`),
				"uninstall_list rg moved/newer", "true"}, // it has another version than the package that only has its name
			// A look there contacts the server.
			{"an app by hand on a share", save(`"apps":[{"id":"tool","refs":{},"manual":{"verifyPath":"\\\\example-server\\apps\\tool.exe"}}]`), "by_hand tool not_checked/no_version", "unknown"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				answer := scan(t, ScanFlags{Manifest: writeSave(t, tc.save)})
				rows := []string{}
				for _, app := range answer.Apps {
					rows = append(rows, scanText(app))
					if scanText(app) == tc.want && installedText(app) != tc.installed {
						t.Errorf("installed = %s, want %s", installedText(app), tc.installed)
					}
				}
				if !slices.Contains(rows, tc.want) {
					t.Errorf("rows = %q, want %q", rows, tc.want)
				}
			})
		}
	})
}

// installedText is what the screen counts: "true" is an app of this computer.
func installedText(app ScanApp) string {
	if app.Installed == nil {
		return "unknown"
	}
	return fmt.Sprint(*app.Installed)
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// A save from another computer is compared as it is, and says nothing about a change here.
func TestScanWithASaveFromAnotherSystem(t *testing.T) {
	recordLinux(t)
	answer := scan(t, ScanFlags{Manifest: writeSave(t, `{"version":1,"name":"s","captureOS":"windows","computerId":"`+otherComputer+`","captured":"2031-05-04T09:00:00Z","readSources":["winget"],
		"apps":[{"id":"vendor-player","displayName":"Player","refs":{"windows":"Vendor.Player"},"seenVersion":"2.4","seenSource":"winget"}]}`)})
	if answer.Changes == nil || !strings.Contains(answer.raw, `"sameComputer":false`) || answer.Changes.SavedAt != "2031-05-04T09:00:00Z" {
		t.Errorf("changes = %+v", answer.Changes)
	}
	player := false
	for _, row := range answer.Apps {
		player = player || scanText(row) == "winget Vendor.Player not_checked/other_system" && row.Name == "Player" && installedText(row) == "unknown"
		if row.Saved == nil && scanText(row) != row.Source+" "+row.Ref+" not_checked/other_computer" {
			t.Errorf("row = %s", scanText(row))
		}
	}
	if !player {
		t.Errorf("no row for the saved app: %q", answer.rows())
	}
}

// An older engine wrote no ID of the computer, and a person can write any time. The answer then does
// not guess.
func TestScanWithASaveThatNamesNoComputer(t *testing.T) {
	recordLinux(t)
	answer := scan(t, ScanFlags{Manifest: writeSave(t, `{"version":1,"name":"s","captureOS":"linux","captured":"last spring","apps":[]}`)})
	if answer.Changes == nil || strings.Contains(answer.raw, "sameComputer") || strings.Contains(answer.raw, "savedAt") {
		t.Errorf("changes = %s", answer.raw)
	}
	for _, row := range answer.Apps {
		if row.Reason != reasonOlderSave {
			t.Errorf("row = %s", scanText(row))
		}
	}
}

// A file that cannot be read gives the error of verify, and no package manager starts for it.
func TestScanOfAFileThatCannotBeRead(t *testing.T) {
	withCaptureEnumerators(t, nil, nil)
	enumerateWas := enumerateCapturePackagesFn
	t.Cleanup(func() { enumerateCapturePackagesFn = enumerateWas })
	enumerateCapturePackagesFn = func(CaptureFlags) ([]enumeratedCapturePackage, []CommandWarning, *envelope.Error) {
		t.Error("a package manager started")
		return nil, nil, nil
	}
	for name, path := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "nothing.jsonc"),
		"broken":  writeSave(t, `{"version":1,`),
		"invalid": writeSave(t, `{"version":1,"name":"s","apps":[{"id":"tool","driver":"flatpak","refs":{"windows":"x"}}]}`),
	} {
		_, verifyErr := RunVerify(VerifyFlags{Manifest: path})
		data, scanErr := RunScan(ScanFlags{Manifest: path})
		if verifyErr == nil || scanErr == nil || scanErr.Code != verifyErr.Code || data != nil {
			t.Errorf("%s: scan gave %v and %+v, verify %+v", name, data, scanErr, verifyErr)
		}
	}
}

// The row of a package that the catalogue knows says where the installed copy came from, and
// not where a setup would get it. That needs neither Nix nor Flatpak.
func TestScanNamesTheSourceOfADistributionPackage(t *testing.T) {
	for manager, evidence := range map[string]string{"dnf": "rpm", "apt": "debian", "zypper": "rpm", "pacman": "arch"} {
		t.Run(manager, func(t *testing.T) {
			computer := map[string][]discovery.Evidence{
				"google-chrome": {{Source: evidence, Kind: discovery.EvidencePackage, Ref: "google-chrome-stable", Version: "120.0"}},
			}
			seenLinux(t, []string{manager}, computer) // it reads the map at each look
			discoverLinuxFn = noNixAndNoFlatpak(discoverLinuxFn, manager)
			newFlatpakDriverFn = func() (driver.Driver, error) {
				t.Error("Flatpak was asked")
				return nil, errors.New("no Flatpak")
			}
			path := saveOf(t)
			computer["ripgrep"] = []discovery.Evidence{{Source: evidence, Kind: discovery.EvidencePackage, Ref: "ripgrep", Version: "14.1"}}
			answer := scan(t, ScanFlags{Manifest: path})
			if want := []string{manager + " google-chrome-stable same", manager + " ripgrep new"}; !slices.Equal(answer.rows(), want) {
				t.Errorf("rows = %q, want %q", answer.rows(), want)
			}
			if saved := answer.Apps[0].Saved; answer.Apps[0].Name != "Google Chrome" || saved == nil || saved.Source != "flatpak" || saved.Ref != "com.google.Chrome" {
				t.Errorf("the row does not name the app and the Flatpak of the save: %+v %+v", answer.Apps[0], saved)
			}
			for source, want := range map[string]string{"nix": "not_available", "flatpak": "not_available", manager: "succeeded"} {
				if got := answer.status(source); got != want {
					t.Errorf("status of %s = %q, want %q", source, got, want)
				}
			}

			delete(computer, "google-chrome")
			answer = scan(t, ScanFlags{Manifest: path})
			ref := "google-chrome-stable"
			if manager == "pacman" {
				ref = "google-chrome" // its ID, because the catalogue has no name for Arch
			}
			if row := answer.Apps[0]; row.Change != "gone" || row.Name != "Google Chrome" || row.Source != manager || row.Ref != ref {
				t.Errorf("the gone app = %+v", row)
			}
		})
	}
}

// noNixAndNoFlatpak is discover on a computer that has only the package manager of its
// distribution.
func noNixAndNoFlatpak(discover func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error), manager string) func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
	adapters := map[string]string{
		"dnf": (discovery.RPMAdapter{}).ID(), "apt": (discovery.DebianAdapter{}).ID(), "zypper": (discovery.ZypperAdapter{}).ID(), "pacman": (discovery.ArchAdapter{}).ID(),
	}
	return func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
		result, err := discover(ctx, request, r)
		result.Sources = []discovery.SourceStatus{
			{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceNotAvailable},
			{ID: (discovery.RealizerInventoryAdapter{}).ID(), State: discovery.SourceNotAvailable},
		}
		for name, id := range adapters {
			state := discovery.SourceNotAvailable
			if name == manager {
				state = discovery.SourceSucceeded
			}
			result.Sources = append(result.Sources, discovery.SourceStatus{ID: id, State: state})
		}
		return result, err
	}
}

// One package manager that fails costs only its own apps, and the answer names it.
func TestScanSaysWhichSourceFailed(t *testing.T) {
	broken := errors.New("exit status 1")
	missing := fmt.Errorf("start: %w", exec.ErrNotFound)
	windows := func(failed map[string]error) func(*testing.T) {
		return func(t *testing.T) { recordWindows(t, failed) }
	}
	for _, tc := range []struct {
		name    string
		put     func(*testing.T)
		rows    []string
		sources []string
	}{
		{"all answer", windows(nil),
			[]string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey succeeded", "uninstall_list succeeded"}},
		{"Chocolatey fails", windows(map[string]error{"chocolatey": broken}),
			[]string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey failed/command_failed", "uninstall_list succeeded"}},
		{"no Chocolatey", windows(map[string]error{"chocolatey": missing}),
			[]string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey not_available", "uninstall_list succeeded"}},
		// Without Winget nothing says which entries of the uninstall list are runtimes, or
		// belong to one of its packages.
		{"Winget fails", windows(map[string]error{"winget": broken, "msstore": broken}),
			[]string{"chocolatey ripgrep"},
			[]string{"winget failed/command_failed", "msstore failed/command_failed", "chocolatey succeeded", "uninstall_list not_checked"}},
		{"one source of Winget fails", windows(map[string]error{"winget": driver.ErrUpdatesUnreachable}),
			[]string{"msstore 9NBLGGH4NNS1", "chocolatey ripgrep"},
			[]string{"winget failed/unreachable", "msstore succeeded", "chocolatey succeeded", "uninstall_list not_checked"}},
		{"Winget lists nothing", func(t *testing.T) {
			recordWindows(t, nil)
			enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) { return nil, nil }
		}, []string{"chocolatey ripgrep"},
			[]string{"winget failed/empty_list", "msstore failed/empty_list", "chocolatey succeeded", "uninstall_list not_checked"}},
		// The Store source answers with an empty list when it is not ready.
		{"one source of Winget lists nothing", func(t *testing.T) {
			recordWindows(t, nil)
			listed := enumerateWingetSourceFn
			enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				if source == "msstore" {
					return nil, nil
				}
				return listed(winget, source)
			}
		}, []string{"winget Vendor.Mixer", "winget Vendor.Player", "chocolatey ripgrep", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore not_available", "chocolatey succeeded", "uninstall_list succeeded"}},
		// Winget searches the source once for each app and leaves out those whose search failed.
		{"one source of Winget lists a part", func(t *testing.T) {
			recordWindows(t, nil)
			listed := enumerateWingetSourceFn
			enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				list, err := listed(winget, source)
				if source == "winget" {
					return list[:1], driver.ErrUpdatesUnreachable
				}
				return list, err
			}
		}, []string{"msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep"},
			[]string{"winget failed/unreachable", "msstore succeeded", "chocolatey succeeded", "uninstall_list not_checked"}},
		{"a source of Winget lists nothing at first", func(t *testing.T) {
			recordWindows(t, nil)
			listed, calls := enumerateWingetSourceFn, 0
			enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				if calls++; calls == 1 {
					return nil, nil
				}
				return listed(winget, source)
			}
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey succeeded", "uninstall_list succeeded"}},
		// Chocolatey is a package of its own, so its list always has one.
		{"Chocolatey lists nothing", func(t *testing.T) {
			recordWindows(t, nil)
			resolve := resolveCaptureEnumeratorFn
			resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
				if name == "chocolatey" {
					return fakeInstalledEnumerator{}, nil
				}
				return resolve(name, events)
			}
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey failed/empty_list", "uninstall_list succeeded"}},
		{"nobody knows whose entries they are", func(t *testing.T) {
			recordWindows(t, nil)
			resolve := resolveCaptureEnumeratorFn
			resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
				if name == "chocolatey" {
					return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1"}}}, nil
				}
				return resolve(name, events)
			}
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey succeeded", "uninstall_list succeeded"}},
		{"the uninstall list cannot be read", func(t *testing.T) {
			recordWindows(t, nil)
			readARPInventoryFn = func() []arp.Entry { return nil }
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey succeeded", "uninstall_list failed/unreadable"}},
		{"a part of the uninstall list cannot be read", func(t *testing.T) {
			recordWindows(t, nil)
			uninstallListErrorFn = func() error { return errors.New("access is denied") }
			t.Cleanup(func() { uninstallListErrorFn = func() error { return nil } })
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "chocolatey ripgrep", "uninstall_list Studio_is1"},
			[]string{"winget succeeded", "msstore succeeded", "chocolatey succeeded", "uninstall_list failed/unreadable"}},
		{"Homebrew fails", func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, broken)
		}, []string{"nix ripgrep"}, []string{"brew failed/command_failed", "nix succeeded", "other succeeded"}},
		{"Nix fails on a Mac", func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentErr: broken}, nil)
		}, []string{"brew hello", "brew cask:player"}, []string{"brew succeeded", "nix failed/command_failed", "other succeeded"}},
		{"a Mac without Nix", func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "spawn"}}, nil)
		}, []string{"brew hello", "brew cask:player"}, []string{"brew succeeded", "nix not_available", "other succeeded"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.put(t)
			emptyCatalog(func() {
				answer := scan(t, ScanFlags{})
				if got := answer.rows(); !slices.Equal(got, tc.rows) {
					t.Errorf("rows = %q, want %q", got, tc.rows)
				}
				got := []string{}
				for _, source := range answer.Sources {
					got = append(got, source.Source+" "+answer.status(source.Source))
				}
				if !slices.Equal(got, tc.sources) {
					t.Errorf("sources = %q, want %q", got, tc.sources)
				}
				if answer.SystemPackages != nil {
					t.Errorf("systemPackages = %d on a system without a distribution", *answer.SystemPackages)
				}
			})
		})
	}
}

// neverAnswers is a package manager that ends only with its time.
type neverAnswers struct{ driver.InstalledEnumerator }

func (neverAnswers) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	if _, limited := ctx.Deadline(); !limited {
		return nil, errors.New("nothing would end this list")
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type brewNeverAnswers struct{ *fakeBrewEnumerator }

func (brewNeverAnswers) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	return neverAnswers{}.EnumerateInstalledWithin(ctx)
}

type nixNeverAnswers struct{ *fakeRealizer }

func (nixNeverAnswers) CurrentWithin(ctx context.Context) (realizer.Set, error) {
	<-ctx.Done()
	return realizer.Set{}, ctx.Err()
}

func shortSourceTimeout(t *testing.T) {
	t.Helper()
	limit := sourceTimeout
	t.Cleanup(func() { sourceTimeout = limit })
	sourceTimeout = 200 * time.Millisecond
}

// scan holds the lock of the package managers, so one that never answers costs only its own apps.
func TestScanDoesNotWaitForASourceForEver(t *testing.T) {
	shortSourceTimeout(t)
	for _, tc := range []struct {
		name    string
		put     func(*testing.T)
		rows    []string
		sources map[string]string
	}{
		{"Chocolatey", func(t *testing.T) {
			recordWindows(t, nil)
			resolve := resolveCaptureEnumeratorFn
			resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
				if name == "chocolatey" {
					return neverAnswers{}, nil
				}
				return resolve(name, events)
			}
		}, []string{"winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "winget Vendor.Player", "uninstall_list Studio_is1"},
			map[string]string{"chocolatey": "failed/timed_out", "winget": "succeeded"}},
		{"Homebrew", func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, nil)
			newBrewDriverFn = func() (driver.Driver, error) { return brewNeverAnswers{recordBrew()}, nil }
		}, []string{"nix ripgrep"}, map[string]string{"brew": "failed/timed_out", "nix": "succeeded"}},
		{"Nix", func(t *testing.T) {
			recordMac(t, nil, nil)
			newRealizerFn = func() (realizer.Realizer, error) { return nixNeverAnswers{&fakeRealizer{}}, nil }
		}, []string{"brew hello", "brew cask:player"}, map[string]string{"brew": "succeeded", "nix": "failed/timed_out"}},
		// The discovery listed the Flatpak apps already. The driver lists them again for their versions.
		{"the second list of Flatpak", func(t *testing.T) {
			seenLinux(t, []string{"flatpak"}, map[string][]discovery.Evidence{
				"jq": {{Source: "endstate-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.7"}},
			})
			newFlatpakDriverFn = func() (driver.Driver, error) { return brewNeverAnswers{recordBrew()}, nil }
		}, []string{"nix jq"}, map[string]string{"flatpak": "failed/timed_out"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.put(t)
			emptyCatalog(func() {
				answer := scan(t, ScanFlags{})
				if got := answer.rows(); !slices.Equal(got, tc.rows) {
					t.Errorf("rows = %q, want %q", got, tc.rows)
				}
				for source, want := range tc.sources {
					if got := answer.status(source); got != want {
						t.Errorf("%s = %q, want %q", source, got, want)
					}
				}
			})
		})
	}
}

// Winget asks for the agreements of a source only once, and only the person can give them.
func TestScanAcceptsNoAgreementOfAWingetSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for Winget is a shell script")
	}
	shortSourceTimeout(t)
	sourceTimeout = 10 * time.Second
	recordWindows(t, nil)
	enumerateWingetSourceFn = enumerateWingetSource
	folder := t.TempDir()
	log := filepath.Join(folder, "asked")
	script := `#!/bin/sh
echo "$@" >> "` + log + `"
case "$*" in
*"--source msstore"*) exit 1 ;;
"export "*) while [ "$1" != "-o" ]; do shift; done
	echo '{"Sources":[{"Packages":[{"PackageIdentifier":"Example.Notes","Version":"1.0"}]}]}' > "$2" ;;
*) printf 'Name  Id            Version\n---------------------------\nNotes Example.Notes 1.0\n' ;;
esac
`
	if err := os.WriteFile(filepath.Join(folder, "winget"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	emptyCatalog(func() {
		answer := scan(t, ScanFlags{})
		if !slices.Contains(answer.rows(), "winget Example.Notes") || answer.status("msstore") != "failed/command_failed" {
			t.Errorf("rows = %q, msstore = %q", answer.rows(), answer.status("msstore"))
		}
		asked, err := os.ReadFile(log)
		if err != nil || strings.Contains(string(asked), "--accept") || !strings.Contains(string(asked), "--disable-interactivity") {
			t.Errorf("asked %q, error %v", asked, err)
		}
	})
	// A source that waits for its agreements has its own word, and is not asked again.
	calls := 0
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if source == "msstore" {
			calls++
			return nil, fmt.Errorf("msstore: %w", driver.ErrUpdatesNeedPersonalAnswer)
		}
		return []driver.InstalledPackage{{Ref: "Example.Notes", DisplayName: "Notes", Version: "1.0", InventoryRelationshipKnown: true}}, nil
	}
	emptyCatalog(func() {
		answer := scan(t, ScanFlags{})
		if answer.status("msstore") != "failed/needs_answer" || answer.status("winget") != "succeeded" || calls != 1 {
			t.Errorf("msstore = %q after %d calls, winget = %q", answer.status("msstore"), calls, answer.status("winget"))
		}
	})
}

// homeAsked is a Nix that notes what it was asked.
type homeAsked struct {
	*fakeRealizer
	asked []string
}

func (h *homeAsked) ObserveHome() (realizer.HomeObservation, error) {
	h.asked = append(h.asked, "home")
	return realizer.HomeObservation{}, nil
}

func (h *homeAsked) Current() (realizer.Set, error) {
	h.asked = append(h.asked, "current")
	return h.fakeRealizer.Current()
}

// On Linux the discovery limits each source. When none answers, the answer names them all.
func TestScanOnLinuxWithoutAnyAnswer(t *testing.T) {
	recordLinux(t)
	nix := &homeAsked{fakeRealizer: &fakeRealizer{}}
	newRealizerFn = func() (realizer.Realizer, error) { return nix, nil }
	discover := discoverLinuxFn
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
		if request.SourceTimeout != sourceTimeout {
			t.Errorf("limit for each source = %v, want %v", request.SourceTimeout, sourceTimeout)
		}
		return discover(ctx, request, r)
	}
	if answer := scan(t, ScanFlags{}); len(answer.Apps) == 0 {
		t.Error("no apps")
	}
	timedOut := &discovery.SourceDiagnostic{Code: "timed_out"}
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{Sources: []discovery.SourceStatus{
			{ID: (discovery.RealizerInventoryAdapter{}).ID(), State: discovery.SourceFailed, Diagnostic: timedOut},
			{ID: (discovery.RPMAdapter{}).ID(), State: discovery.SourceFailed, Diagnostic: timedOut},
			{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceFailed, Diagnostic: timedOut},
		}}, errors.New("no source answered")
	}
	answer := scan(t, ScanFlags{})
	for _, source := range []string{"nix", "dnf", "flatpak"} {
		if got := answer.status(source); got != "failed/timed_out" {
			t.Errorf("%s = %q, want failed/timed_out", source, got)
		}
	}
	if len(answer.Apps) != 0 || answer.SystemPackages != nil {
		t.Errorf("rows = %q, systemPackages = %v", answer.rows(), answer.SystemPackages)
	}
	if len(nix.asked) != 0 {
		t.Errorf("Nix was asked for %q after the discovery", nix.asked)
	}

	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{Sources: []discovery.SourceStatus{
			{ID: (discovery.RealizerInventoryAdapter{}).ID(), State: discovery.SourceNotAvailable},
			{ID: (discovery.RPMAdapter{}).ID(), State: discovery.SourceFailed, Diagnostic: timedOut},
		}}, errors.New("no source answered")
	}
	if answer := scan(t, ScanFlags{}); answer.status("nix") != "not_available" || answer.status("dnf") != "failed/timed_out" || len(answer.Apps) != 0 {
		t.Errorf("without Nix: %s", answer.raw)
	}
}

// Two sources find the programs that no package manager reports, so both must have answered.
func TestScanNeedsBothSourcesOfOtherPrograms(t *testing.T) {
	recordLinux(t)
	menu := discovery.SourceStatus{ID: (discovery.DesktopAdapter{}).ID(), State: discovery.SourceSucceeded}
	commands := discovery.SourceStatus{ID: (discovery.CatalogExecutableAdapter{}).ID(), State: discovery.SourceSucceeded}
	failed := func(source discovery.SourceStatus) discovery.SourceStatus {
		source.State, source.Diagnostic = discovery.SourceFailed, &discovery.SourceDiagnostic{Code: "timed_out"}
		return source
	}
	absent := func(source discovery.SourceStatus) discovery.SourceStatus {
		source.State = discovery.SourceNotAvailable
		return source
	}
	for _, tc := range []struct {
		sources []discovery.SourceStatus
		want    string
	}{
		{[]discovery.SourceStatus{menu, commands}, "succeeded"},
		{[]discovery.SourceStatus{failed(menu), commands}, "failed/timed_out"},
		{[]discovery.SourceStatus{menu, failed(commands)}, "failed/timed_out"},
		{[]discovery.SourceStatus{absent(menu), commands}, "succeeded"},
		{[]discovery.SourceStatus{menu, absent(commands)}, "succeeded"},
	} {
		discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
			return discovery.Result{Sources: tc.sources}, nil
		}
		if got := scan(t, ScanFlags{}).status("other"); got != tc.want {
			t.Errorf("%v and %v: other = %q, want %q", tc.sources[0].State, tc.sources[1].State, got, tc.want)
		}
	}
}

// On Linux each source has its own entry too, and a number of packages is never a guess.
func TestScanCountsThePackagesOfTheDistribution(t *testing.T) {
	const failed, missing, done = discovery.SourceFailed, discovery.SourceNotAvailable, discovery.SourceSucceeded
	rpm, zypper, apt := (discovery.RPMAdapter{}).ID(), (discovery.ZypperAdapter{}).ID(), (discovery.DebianAdapter{}).ID()
	profile, flatpak, snap := (discovery.RealizerInventoryAdapter{}).ID(), (discovery.FlatpakAdapter{}).ID(), (discovery.SnapAdapter{}).ID()
	command := &discovery.SourceDiagnostic{Code: "command_failed"}
	for _, tc := range []struct {
		name      string
		sources   []discovery.SourceStatus
		inventory map[string][]string
		want      string // the number, or nothing
		status    []string
	}{
		{"some", []discovery.SourceStatus{{ID: rpm, State: done}, {ID: apt, State: missing}, {ID: flatpak, State: done}},
			map[string][]string{"dnf": {"htop", "vim"}}, "2", []string{"flatpak succeeded", "dnf succeeded", "nix not_available"}},
		{"none", []discovery.SourceStatus{{ID: rpm, State: done}, {ID: flatpak, State: done}}, map[string][]string{"dnf": nil}, "0", []string{"flatpak succeeded", "dnf succeeded", "nix not_available"}},
		{"dnf fails", []discovery.SourceStatus{{ID: rpm, State: failed, Diagnostic: command}, {ID: flatpak, State: done}, {ID: snap, State: failed}},
			nil, "", []string{"flatpak succeeded", "snap failed/unreadable", "dnf failed/command_failed", "nix not_available"}},
		{"dnf has nothing at all", []discovery.SourceStatus{{ID: rpm, State: failed, Diagnostic: &discovery.SourceDiagnostic{Code: "empty_list"}}, {ID: flatpak, State: done}},
			nil, "", []string{"flatpak succeeded", "dnf failed/empty_list", "nix not_available"}},
		{"one of two fails", []discovery.SourceStatus{{ID: rpm, State: done}, {ID: zypper, State: failed, Diagnostic: command}, {ID: flatpak, State: done}},
			map[string][]string{"dnf": {"htop"}}, "", []string{"flatpak succeeded", "dnf succeeded", "zypper failed/command_failed", "nix not_available"}},
		{"no package manager", []discovery.SourceStatus{{ID: rpm, State: missing}, {ID: apt, State: missing}, {ID: flatpak, State: done}},
			nil, "", []string{"flatpak succeeded", "distribution not_checked", "nix not_available"}},
		// A save would stop here, because a later setup removes what it does not name.
		{"the profile of Endstate fails", []discovery.SourceStatus{{ID: rpm, State: done}, {ID: profile, State: failed, Diagnostic: command}, {ID: flatpak, State: done}},
			map[string][]string{"dnf": {"htop"}}, "1", []string{"flatpak succeeded", "dnf succeeded", "nix failed/command_failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seenLinux(t, nil, map[string][]discovery.Evidence{"editor": {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "editor"}}})
			discover := discoverLinuxFn
			discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
				if !request.SkipSettingsCapture {
					t.Error("the settings were read")
				}
				result, err := discover(ctx, request, r)
				result.Sources, result.NativeInventory = tc.sources, tc.inventory
				return result, err
			}
			answer := scan(t, ScanFlags{})
			got := ""
			if answer.SystemPackages != nil {
				got = fmt.Sprint(*answer.SystemPackages)
			}
			if got != tc.want || strings.Contains(answer.raw, "systemPackages") != (tc.want != "") {
				t.Errorf("systemPackages = %q, want %q", got, tc.want)
			}
			status := []string{}
			for _, source := range answer.Sources {
				status = append(status, source.Source+" "+answer.status(source.Source))
			}
			if !slices.Equal(status, tc.status) {
				t.Errorf("sources = %q, want %q", status, tc.status)
			}
			if !slices.Contains(answer.rows(), "other editor") || strings.Contains(answer.raw, "htop") {
				t.Errorf("rows = %q", answer.rows())
			}
		})
	}
}

// The person must not remove or install what Endstate itself works with.
func TestScanMarksThePackageManagersThatEndstateNeeds(t *testing.T) {
	recordWindows(t, nil)
	installed := map[string][]driver.InstalledPackage{
		"winget": {
			{Ref: "Microsoft.AppInstaller", DisplayName: "App Installer", Version: "1.0", InventoryRelationshipKnown: true},
			{Ref: "Chocolatey.Chocolatey", DisplayName: "Chocolatey", Version: "2.4", InventoryRelationshipKnown: true},
			{Ref: "Vendor.Chocolatey", DisplayName: "Sweets", Version: "1.0", InventoryRelationshipKnown: true},
		},
		"msstore":    {{Ref: "9nblggh4nns1", DisplayName: "App Installer from the Store", Version: "1.0", InventoryRelationshipKnown: true}},
		"chocolatey": {{Ref: "Chocolatey", DisplayName: "Chocolatey", Version: "2.4", InventoryRelationshipKnown: true}, {Ref: "chocolatey-core.extension", DisplayName: "Core", Version: "1.4", InventoryRelationshipKnown: true}},
	}
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		return installed[source], nil
	}
	resolve := resolveCaptureEnumeratorFn
	resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
		if name == "chocolatey" {
			return fakeInstalledEnumerator{packages: installed[name]}, nil
		}
		return resolve(name, events)
	}
	marked := func(answer scanned) (refs []string) {
		for _, row := range answer.Apps {
			if row.NeededByEndstate {
				refs = append(refs, row.Source+" "+row.Ref+" "+row.Change)
			}
		}
		slices.Sort(refs)
		return refs
	}
	emptyCatalog(func() {
		path := saveOf(t)
		answer := scan(t, ScanFlags{})
		if got, want := marked(answer), []string{"chocolatey Chocolatey ", "winget Chocolatey.Chocolatey ", "winget Microsoft.AppInstaller "}; !slices.Equal(got, want) {
			t.Errorf("marked = %q, want %q", got, want)
		}
		if strings.Contains(answer.raw, `"neededByEndstate":false`) {
			t.Error("the field stands at apps that it does not mean")
		}
		installed["chocolatey"] = installed["chocolatey"][1:]
		if got := marked(scan(t, ScanFlags{Manifest: path})); !slices.Contains(got, "chocolatey Chocolatey gone") {
			t.Errorf("a gone package manager is not marked: %q", got)
		}
	})
}

// Both sources of Winget list App Installer, which is Winget itself. It is one app, also for a
// save that has it twice.
func TestAppInstallerIsOneApp(t *testing.T) {
	recordWindows(t, nil)
	other := driver.InstalledPackage{Ref: "9NBLGGH4NNS2", DisplayName: "Player", Version: "5.0", InventoryRelationshipKnown: true}
	winget := driver.InstalledPackage{Ref: "Microsoft.AppInstaller", DisplayName: "App Installer", Version: "1.0", InventoryRelationshipKnown: true}
	store := driver.InstalledPackage{Ref: "9NBLGGH4NNS1", DisplayName: "App Installer", Version: "1.0", InventoryRelationshipKnown: true}
	inStore := true
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if source == "winget" {
			return []driver.InstalledPackage{winget}, nil
		}
		if inStore {
			return []driver.InstalledPackage{store, other}, nil
		}
		return []driver.InstalledPackage{other}, nil
	}
	rows := func(path string) (rows []string) {
		for _, row := range scan(t, ScanFlags{Manifest: path}).Apps {
			if row.NeededByEndstate && !strings.EqualFold(row.Name, "Chocolatey") {
				rows = append(rows, scanText(row))
			}
		}
		return rows
	}
	emptyCatalog(func() {
		path := saveOf(t)
		save, err := loadManifestFor(path, "")
		if err != nil {
			t.Fatal(err)
		}
		refs := []string{}
		for _, app := range save.Apps {
			refs = append(refs, app.Refs["windows"])
		}
		if !slices.Contains(refs, winget.Ref) || slices.Contains(refs, store.Ref) {
			t.Errorf("the save has %q", refs)
		}
		twice := writeSave(t, fmt.Sprintf(`{"version":1,"name":"s","captureOS":"windows","computerId":%q,"readSources":["winget","msstore"],"apps":[
			{"id":"app-installer","refs":{"windows":"9NBLGGH4NNS1"},"driver":"winget","source":"msstore","seenVersion":"1.0","seenSource":"msstore"},
			{"id":"microsoft-appinstaller","refs":{"windows":"Microsoft.AppInstaller"},"seenVersion":"1.0","seenSource":"winget"}]}`, save.ComputerID))
		for _, now := range []bool{true, false} {
			inStore = now
			for name, path := range map[string]string{"its own save": path, "a save with both": twice} {
				if got := rows(path); !slices.Equal(got, []string{"winget Microsoft.AppInstaller same"}) {
					t.Errorf("%s, the Store lists it %t: %q", name, now, got)
				}
			}
		}
	})
}

// The icon and the maker come from the entry of the app in the uninstall list, of the
// Flatpak and of the Nix package.
func TestScanGivesIconsAndMakers(t *testing.T) {
	asked := withIcons(t, func(string) ([]byte, error) { return []byte("PNG"), nil })
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("PNG"))
	details := func(answer scanned) map[string]string {
		rows := map[string]string{}
		for _, app := range answer.Apps {
			has := app.Maker
			if app.Icon == icon {
				has += "+icon"
			} else if app.Icon != "" {
				t.Errorf("icon = %q", app.Icon)
			}
			rows[app.Source+" "+app.Ref] = has
		}
		return rows
	}
	check := func(t *testing.T, got, want map[string]string, icons ...string) {
		t.Helper()
		if !maps.Equal(got, want) {
			t.Errorf("icons and makers = %q\nwant %q", got, want)
		}
		slices.Sort(*asked)
		if !slices.Equal(*asked, icons) {
			t.Errorf("asked for the icons of %q, want %q", *asked, icons)
		}
		*asked = nil
	}
	t.Run("windows", func(t *testing.T) {
		recordWindows(t, nil)
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{
				{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "2.4", DisplayIcon: "player.exe,0"},
				{Key: "rg", LocalIdentifier: "rg", DisplayName: "RipGrep 14.1", Publisher: "Search Tools", DisplayVersion: "14.1", DisplayIcon: "rg.ico"},
				{Key: "Studio_is1", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.2"},
			}
		}
		emptyCatalog(func() {
			path := saveOf(t)
			*asked = nil // the save reads them too
			check(t, details(scan(t, ScanFlags{Icons: true})), map[string]string{
				"winget Vendor.Player": "Vendor+icon", "winget Vendor.Mixer": "", "msstore 9NBLGGH4NNS1": "",
				"chocolatey ripgrep": "Search Tools+icon", "uninstall_list Studio_is1": "Example",
			}, "player.exe,0", "rg.ico")
			enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				return []driver.InstalledPackage{{Ref: "Vendor.Mixer", DisplayName: "Mixer", Version: "1.0", InventoryRelationshipKnown: true}}, nil
			}
			for _, row := range scan(t, ScanFlags{}).Apps {
				if row.Icon != "" {
					t.Errorf("an icon that nobody asked for: %s", row.Ref)
				}
			}
			if len(*asked) > 0 {
				t.Errorf("asked for %q without need", *asked)
			}
			gone := scan(t, ScanFlags{Manifest: path, Icons: true})
			for _, row := range gone.Apps {
				if row.Change == "gone" && (row.Icon != "" || row.Maker != "") {
					t.Errorf("a gone app has nothing on this computer: %+v", row)
				}
			}
			*asked = nil
		})
	})
	t.Run("linux", func(t *testing.T) {
		recordLinux(t)
		discover := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := discover(ctx, request, r)
			for i := range result.Resolved {
				if id := result.Resolved[i].ID; id == "jq" || id == "fd" {
					result.Resolved[i].StorePaths = []string{"/nix/store/" + id}
				}
			}
			return result, err
		}
		check(t, details(scan(t, ScanFlags{Icons: true})), map[string]string{
			"dnf google-chrome-stable": "", "nix jq": "+icon", "nix_user fd": "+icon", "other editor": "", "flatpak org.example.Notes": "Maker of org.example.Notes+icon",
		}, "/nix/store/fd", "/nix/store/jq", "org.example.Notes")
	})
	t.Run("macos", func(t *testing.T) {
		set := nixSetWithVersion("ripgrep", "14.1.0")
		element := set.Elements["ripgrep"]
		element.StorePaths = []string{"/nix/store/ripgrep-14.1.0"}
		set.Elements["ripgrep"] = element
		recordMac(t, &fakeRealizer{currentSet: set}, nil)
		check(t, details(scan(t, ScanFlags{Icons: true})), map[string]string{"nix ripgrep": "+icon", "brew hello": "", "brew cask:player": ""}, "/nix/store/ripgrep-14.1.0")
	})
}

// withIcons replaces the reading of icon files. asked are the names that it was asked for.
func withIcons(t *testing.T, read func(name string) ([]byte, error)) (asked *[]string) {
	t.Helper()
	asked = &[]string{}
	entry, flatpak, maker, nix := displayIconFn, flatpakIconFn, flatpakMakerFn, nixIconFn
	t.Cleanup(func() { displayIconFn, flatpakIconFn, flatpakMakerFn, nixIconFn = entry, flatpak, maker, nix })
	ask := func(name string) ([]byte, error) {
		*asked = append(*asked, name)
		return read(name)
	}
	displayIconFn, flatpakIconFn = ask, ask
	nixIconFn = func(storePaths []string) ([]byte, error) { return ask(strings.Join(storePaths, " ")) }
	flatpakMakerFn = func(id string) (string, error) { return "Maker of " + id, nil }
	return asked
}

// The answer goes through a pipe into the app, so many large icons must not fill it. An
// icon that cannot be read costs nothing but itself.
// Many icons that are slow to read, or that are refused after the work, must not hold the answer.
func TestScanLimitsTheTimeForIcons(t *testing.T) {
	recordWindows(t, nil)
	readARPInventoryFn = func() []arp.Entry {
		var entries []arp.Entry
		for i := range 20 {
			name := fmt.Sprintf("App %02d", i)
			entries = append(entries, arp.Entry{Key: name, DisplayName: name, Publisher: "Example", DisplayVersion: "1.0", DisplayIcon: name})
		}
		return entries
	}
	limit := bundle.MaxIconTime
	t.Cleanup(func() { bundle.MaxIconTime = limit })
	bundle.MaxIconTime = 20 * time.Millisecond
	asked := withIcons(t, func(string) ([]byte, error) {
		time.Sleep(15 * time.Millisecond)
		return nil, errors.New("refused")
	})
	answer := scan(t, ScanFlags{Icons: true})
	if len(*asked) == 0 || len(*asked) > 4 { // the early look and the answer have a limit each
		t.Errorf("%d icons were read after the time was over: %q", len(*asked), *asked)
	}
	makers := 0
	for _, app := range answer.Apps {
		if app.Maker == "Example" {
			makers++
		}
	}
	if makers != 20 {
		t.Errorf("%d apps have their maker, want 20", makers)
	}
}

// While a save still copies settings, nobody waits for the icons, so their time goes on.
func TestTheTimeForIconsEndsOnlyWhenTheSaveWaitsForThem(t *testing.T) {
	limit := bundle.MaxIconTime
	t.Cleanup(func() { bundle.MaxIconTime = limit })
	bundle.MaxIconTime = 0
	if newLookReader(true).mayRead() {
		t.Error("an answer without a save reads on after its time")
	}
	reader := newLookReader(true)
	reader.later = &laterLooks{}
	if !reader.mayRead() {
		t.Error("the time ended while the save was busy")
	}
	reader.later.all()
	if reader.mayRead() {
		t.Error("the save waits, and the reading goes on")
	}
}

// What the early look read is still in the answer, and it costs the answer no time.
func TestTheIconsOfTheEarlyLookNeedNoTime(t *testing.T) {
	reader := newLookReader(true)
	reader.goOnAfter(&firstLook{icons: readIcons{named: map[string][]byte{"read": {1}, "refused": nil}, placed: map[arp.Entry][]byte{}}})
	asked := withIcons(t, textIcon)
	for _, address := range []string{"read", "refused", "later"} {
		icon := reader.read(capturedApp{entries: []arp.Entry{{DisplayIcon: address}}}).Icon
		if got := len(icon) > 0; got != (address != "refused") {
			t.Errorf("%s has an icon: %v", address, got)
		}
	}
	if !slices.Equal(*asked, []string{"later"}) {
		t.Errorf("read %q", *asked)
	}
}

func TestScanLimitsTheIconsOfOneAnswer(t *testing.T) {
	recordWindows(t, nil)
	const apps, each = 200, 60 << 10
	readARPInventoryFn = func() (entries []arp.Entry) {
		for i := range apps {
			name := fmt.Sprintf("App %03d", i)
			entries = append(entries, arp.Entry{Key: name, DisplayName: name, Publisher: "Example", DisplayVersion: "1.0", DisplayIcon: name})
		}
		return entries
	}
	withIcons(t, func(name string) ([]byte, error) {
		if name == "App 003" {
			return nil, errors.New("a broken file")
		}
		if name == "App 199" {
			return []byte{0}, nil // it fits, but the rows with icons are the first ones
		}
		return make([]byte, each), nil
	})
	emptyCatalog(func() {
		total, last := 0, ""
		answer := scan(t, ScanFlags{Icons: true})
		for _, app := range answer.Apps {
			if app.Source != "uninstall_list" {
				continue
			}
			if app.Icon == "" {
				if app.Ref != "App 003" && last == "" {
					last = app.Ref
				}
				continue
			}
			if last != "" {
				t.Fatalf("%s has an icon after %s had none", app.Ref, last)
			}
			data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(app.Icon, "data:image/png;base64,"))
			if err != nil {
				t.Fatal(err)
			}
			total += len(data)
		}
		if want := 8 << 20 / each * each; total != want || len(answer.Apps) < apps {
			t.Errorf("%d bytes of icons in %d rows, want %d in all rows", total, len(answer.Apps), want)
		}
	})
}

// scan reads the modules of this system, so an app that no package manager knows has its row.
func TestScanNamesTheAppsThatOnlyAModuleKnows(t *testing.T) {
	recordWindows(t, nil)
	programs := t.TempDir()
	if err := os.WriteFile(filepath.Join(programs, "Studio.exe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	withMockCatalog(studioCatalog(programs), nil, func() {
		answer := scan(t, ScanFlags{})
		if !slices.ContainsFunc(answer.Apps, func(app ScanApp) bool {
			return app.Source == "other" && app.Ref == "apps.example-studio" && app.Group == "manual" && app.Name == "Example Studio"
		}) {
			t.Errorf("rows = %q", answer.rows())
		}
	})
	withMockCatalog(map[string]*modules.Module(nil), errors.New("no catalogue"), func() {
		if answer := scan(t, ScanFlags{}); len(answer.Apps) != 5 {
			t.Errorf("without the catalogue: rows = %q", answer.rows())
		}
	})
}
