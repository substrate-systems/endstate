// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// seenApp is what a save says about the version of one app.
type seenApp struct{ version, seenVersion, seenSource string }

// seenApps gives the versions in the save at path by app ID. An empty text is a
// field that the save does not have.
func seenApps(t *testing.T, path string) map[string]seenApp {
	t.Helper()
	seen := map[string]seenApp{}
	for _, app := range readManifestApps(t, path) {
		text := func(field string) string {
			value, written := app[field]
			if s, _ := value.(string); !written || s != "" {
				return s
			}
			t.Errorf("%v: %s is written without a text", app["id"], field)
			return ""
		}
		seen[app["id"].(string)] = seenApp{text("version"), text("seenVersion"), text("seenSource")}
	}
	return seen
}

func wantSeen(t *testing.T, path string, want map[string]seenApp) {
	t.Helper()
	got := seenApps(t, path)
	if len(got) != len(want) {
		t.Errorf("saved apps = %+v, want %+v", got, want)
	}
	for id, expected := range want {
		if got[id] != expected {
			t.Errorf("%s: saved %+v, want %+v in %+v", id, got[id], expected, got)
		}
	}
}

func seenCapture(t *testing.T, flags CaptureFlags) (string, *CaptureResult) {
	t.Helper()
	if flags.Out == "" {
		flags.Out = filepath.Join(t.TempDir(), "saved.jsonc")
	}
	var result *CaptureResult
	emptyCatalog(func() {
		withFakeGenerations(nil, nil, func() {
			raw, err := RunCapture(flags)
			if err != nil {
				t.Fatalf("capture: %+v", err)
			}
			result = raw.(*CaptureResult)
		})
	})
	return flags.Out, result
}

func seenWindows(t *testing.T) {
	t.Helper()
	list := func(ref, version, source string) driver.InstalledPackage {
		return driver.InstalledPackage{Ref: ref, DisplayName: ref, Version: version, Source: source, InventoryRelationshipKnown: true}
	}
	withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
		"winget": {packages: []driver.InstalledPackage{
			list("Vendor.Player", " 2.4.1 ", "winget"), list("9NBLGGH4NNS1", "5.0", "msstore"),
			list("Vendor.Unknown", "Unknown", "winget"), list("Vendor.Below", "< 1.2", "winget"),
			list("Vendor.Above", "> 3.0", "winget"), list("Vendor.Empty", "", "winget"),
		}},
		"chocolatey": {packages: []driver.InstalledPackage{list("ripgrep", "14.1", "")}},
	}, nil)
	previous := readARPInventoryFn
	t.Cleanup(func() { readARPInventoryFn = previous })
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{{Key: "ExampleTool_is1", DisplayName: "Example Tool", Publisher: "Example", DisplayVersion: "7.2"}}
	}
}

// A save keeps the installed version of each app and the source that said it,
// without any option. A version that the source could not read stays away.
func TestCaptureKeepsTheVersionThatItSaw(t *testing.T) {
	t.Run("windows", func(t *testing.T) {
		seenWindows(t)
		path, _ := seenCapture(t, CaptureFlags{})
		wantSeen(t, path, map[string]seenApp{
			"vendor-player":   {seenVersion: "2.4.1", seenSource: "winget"},
			"9nblggh4nns1":    {seenVersion: "5.0", seenSource: "msstore"},
			"vendor-unknown":  {seenSource: "winget"},
			"vendor-below":    {seenSource: "winget"},
			"vendor-above":    {seenSource: "winget"},
			"vendor-empty":    {seenSource: "winget"},
			"ripgrep":         {seenVersion: "14.1", seenSource: "chocolatey"},
			"exampletool_is1": {seenVersion: "7.2", seenSource: "uninstall_list"},
		})
	})
	t.Run("macos", func(t *testing.T) {
		brew := &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.12"}, {Ref: "cask:player", DisplayName: "player"}}}
		withCaptureRealizerAndBrew(&fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, func() (driver.Driver, error) { return brew, nil }, "darwin", func() {
			path, _ := seenCapture(t, CaptureFlags{})
			wantSeen(t, path, map[string]seenApp{
				"ripgrep": {seenVersion: "14.1.0", seenSource: "nix"},
				"hello":   {seenVersion: "2.12", seenSource: "brew"},
				"player":  {seenSource: "brew"},
			})
		})
	})
}

const seenPin = "github:NixOS/nixpkgs/1111111111111111111111111111111111111111#"

// seenLinux is a Linux computer whose managers answer with the given evidence.
// The real catalogue says that Chrome's Linux install is a Flatpak.
func seenLinux(t *testing.T, managers []string, evidence map[string][]discovery.Evidence) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "org.example.Notes", DisplayName: "Notes", Version: "3.1"}}}, nil
	}, fakeHostPackages{manager: distro.DNF})
	oldGOOS, oldRealizer, oldDiscovery := captureGOOSFn, newRealizerFn, discoverLinuxFn
	t.Cleanup(func() { captureGOOSFn, newRealizerFn, discoverLinuxFn = oldGOOS, oldRealizer, oldDiscovery })
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		result := discovery.Result{SchemaVersion: discovery.SchemaVersion, NativeInventory: map[string][]string{},
			Sources: []discovery.SourceStatus{{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceSucceeded}}}
		for _, manager := range managers {
			result.NativeInventory[manager] = nil
		}
		for id, found := range evidence {
			intent := discovery.ResolvedIntent{ID: id, Installable: seenPin + id, Evidence: found}
			if id == "google-chrome" {
				intent.Equivalents = map[string][]string{"dnf": {"google-chrome-stable"}}
			}
			result.Resolved = append(result.Resolved, intent)
		}
		return result, nil
	}
	oldRoot := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = oldRoot })
	resolveRepoRootFn = func() string { return repo }
}

func linuxSeenCapture(t *testing.T, flags CaptureFlags) (string, *CaptureResult) {
	t.Helper()
	if flags.Out == "" {
		flags.Out = filepath.Join(t.TempDir(), "saved.jsonc")
	}
	var result *CaptureResult
	withFakeGenerations(nil, nil, func() {
		raw, err := RunCapture(flags)
		if err != nil {
			t.Fatalf("capture: %+v", err)
		}
		result = raw.(*CaptureResult)
	})
	return flags.Out, result
}

// The catalogue can give an app another install than the one it has here. The
// version and the source then still say what this computer had.
func TestLinuxCaptureKeepsTheSourceThatAnAppCameFrom(t *testing.T) {
	from := func(source, ref, version string) discovery.Evidence {
		return discovery.Evidence{Source: source, Kind: discovery.EvidencePackage, Ref: ref, Version: version}
	}
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"google-chrome": {from("rpm", "google-chrome-stable", "120.0-1")},
		"ripgrep":       {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "rg"}, from("rpm", "ripgrep", "14.1-2")},
		"jq":            {from("endstate-profile", seenPin+"jq", "1.7"), from("rpm", "jq", "1.6-9")},
		"fd":            {from("nix-user-profile", seenPin+"fd", "9.0"), from("rpm", "fd-find", "8.0-1")},
		"firefox":       {from("flatpak", "org.mozilla.firefox", "122.0"), from("rpm", "firefox", "121.0-1")},
		"player":        {from("snap", "player", "7.0")},
		"editor":        {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "editor"}},
	})
	path, _ := linuxSeenCapture(t, CaptureFlags{})
	wantSeen(t, path, map[string]seenApp{
		"google-chrome": {seenVersion: "120.0-1", seenSource: "dnf"},
		"ripgrep":       {seenVersion: "14.1-2", seenSource: "dnf"},
		"jq":            {seenVersion: "1.7", seenSource: "nix"},
		"fd":            {seenVersion: "9.0", seenSource: "nix_user"},
		"firefox":       {seenVersion: "122.0", seenSource: "flatpak"},
		"player":        {seenVersion: "7.0", seenSource: "snap"},
		"editor":        {seenSource: "other"},
		"Notes":         {seenVersion: "3.1", seenSource: "flatpak"},
	})
	for _, app := range readManifestApps(t, path) {
		if app["id"] == "google-chrome" && (app["driver"] != "flatpak" || app["refs"].(map[string]any)["linux"] != "com.google.Chrome") {
			t.Errorf("the app lost its Flatpak reference: %+v", app)
		}
	}
	for manager, source := range map[string]string{"zypper": "rpm", "apt": "debian", "pacman": "arch"} {
		seenLinux(t, []string{manager}, map[string][]discovery.Evidence{"ripgrep": {from(source, "ripgrep", "14.1")}})
		path, _ := linuxSeenCapture(t, CaptureFlags{})
		if got := seenApps(t, path)["ripgrep"]; got != (seenApp{seenVersion: "14.1", seenSource: manager}) {
			t.Errorf("%s: saved %+v", manager, got)
		}
	}
}

// Nix, Homebrew and Flatpak cannot install an exact version again, so --pin
// there holds nothing and says so.
func TestPinOutsideWindowsSaysThatItHoldsNothing(t *testing.T) {
	brew := &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.12"}}}
	for _, goos := range []string{"darwin", "linux"} {
		for _, pin := range []bool{true, false} {
			withCaptureRealizerAndBrew(&fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, func() (driver.Driver, error) { return brew, nil }, goos, func() {
				path, result := seenCapture(t, CaptureFlags{Pin: pin})
				for id, app := range seenApps(t, path) {
					if app.version != "" {
						t.Errorf("%s: %s is held at %q", goos, id, app.version)
					}
				}
				said := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == "pin_not_supported" })
				if said != pin {
					t.Errorf("%s with pin %v: warnings %+v", goos, pin, result.Warnings)
				}
			})
		}
	}
}

// fileBytes gives everything in the finished file, with the entries of a bundle
// unpacked.
func fileBytes(t *testing.T, path string) string {
	t.Helper()
	path = captureOutputPathForTest(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !manifest.IsBundlePath(path) {
		return string(data)
	}
	bundle, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	var all strings.Builder
	all.Write(data)
	for _, entry := range bundle.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString("\n" + entry.Name + "\n")
		all.Write(content)
	}
	return all.String()
}

// A file that a person gives away does not say what this computer had.
func TestFilesForOthersDoNotSayWhatThisComputerHad(t *testing.T) {
	const version = "2.4.1-only-here"
	apps := map[string]string{"windows": "vendor-player", "linux": "ripgrep"}
	systems := map[string]func(){
		"windows": func() {
			withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{"winget": {packages: []driver.InstalledPackage{
				{Ref: "Vendor.Player", DisplayName: "Player", Version: version, Source: "winget", InventoryRelationshipKnown: true}}}}, nil)
		},
		"linux": func() {
			seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{"ripgrep": {{Source: "rpm", Kind: discovery.EvidencePackage, Ref: "ripgrep", Version: version}}})
		},
	}
	for system, set := range systems {
		set()
		for name, flags := range map[string]CaptureFlags{"share": {Share: true, Only: apps[system]}, "portable": {Portable: true}, "sanitize": {Sanitize: true}, "own save": {}} {
			t.Run(system+"/"+name, func(t *testing.T) {
				path, _ := seenCapture(t, flags)
				written := fileBytes(t, path)
				for _, trace := range []string{"seenVersion", "seenSource", version} {
					if strings.Contains(written, trace) != (name == "own save") {
						t.Errorf("the file has %q: %v", trace, name != "own save")
					}
				}
			})
		}
	}
	// An earlier save already names the versions, and --update carries its apps over.
	systems["windows"]()
	earlier := filepath.Join(t.TempDir(), "earlier.jsonc")
	if err := os.WriteFile(earlier, []byte(`{"version":1,"name":"earlier","captureOs":"windows","apps":[{"id":"gone","refs":{"windows":"Vendor.Gone"},"seenVersion":"`+version+`","seenSource":"winget"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, flags := range map[string]CaptureFlags{"share": {Share: true, Only: apps["windows"]}, "sanitize": {Sanitize: true}} {
		flags.Update, flags.Manifest = true, earlier
		path, _ := seenCapture(t, flags)
		if written := fileBytes(t, path); strings.Contains(written, "seen") || strings.Contains(written, version) || !strings.Contains(written, "Vendor.Gone") {
			t.Errorf("%s of an updated save names what an earlier save saw, or lost its app", name)
		}
	}
}

// --update gives each app that is here now its version of now. An app that is not
// here keeps what the earlier save saw, and a held version stays held on Windows.
func TestUpdateRefreshesTheVersionThatItSaw(t *testing.T) {
	update := func(t *testing.T, goos, apps string) string {
		t.Helper()
		earlier := filepath.Join(t.TempDir(), "earlier.jsonc")
		if err := os.WriteFile(earlier, []byte(`{"version":1,"name":"earlier","captureOs":"`+goos+`","computerId":"`+computerID()+`","apps":[`+apps+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		path, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: earlier})
		return path
	}
	t.Run("windows", func(t *testing.T) {
		withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{"winget": {packages: []driver.InstalledPackage{
			{Ref: "Vendor.Player", DisplayName: "Player", Version: "2.5", Source: "winget", InventoryRelationshipKnown: true},
			{Ref: "Vendor.Unread", DisplayName: "Unread", Version: "Unknown", Source: "winget", InventoryRelationshipKnown: true},
		}}}, nil)
		wantSeen(t, update(t, "windows", `
			{"id":"vendor-player","refs":{"windows":"Vendor.Player"},"version":"2.4","seenVersion":"2.4","seenSource":"winget"},
			{"id":"vendor-unread","refs":{"windows":"Vendor.Unread"},"seenVersion":"1.0","seenSource":"winget"},
			{"id":"gone","refs":{"windows":"Vendor.Gone"},"seenVersion":"1.0","seenSource":"winget"}`), map[string]seenApp{
			"vendor-player": {version: "2.4", seenVersion: "2.5", seenSource: "winget"},
			"vendor-unread": {seenSource: "winget"},
			"gone":          {seenVersion: "1.0", seenSource: "winget"},
		})
	})
	t.Run("macos", func(t *testing.T) {
		brew := &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.13"}}}
		withCaptureRealizerAndBrew(&fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.2")}, func() (driver.Driver, error) { return brew, nil }, "darwin", func() {
			wantSeen(t, update(t, "darwin", `
				{"id":"ripgrep","refs":{"darwin":"ripgrep"},"version":"14.1"},
				{"id":"hello","driver":"brew","refs":{"darwin":"hello"},"version":"2.12","seenVersion":"2.12","seenSource":"brew"},
				{"id":"gone","driver":"brew","refs":{"darwin":"gone"},"version":"1.0","seenVersion":"1.0","seenSource":"brew"}`), map[string]seenApp{
				"ripgrep": {seenVersion: "14.2", seenSource: "nix"},
				"hello":   {seenVersion: "2.13", seenSource: "brew"},
				"gone":    {seenVersion: "1.0", seenSource: "brew"},
			})
		})
	})
}

// The version that a save saw is not one that a person asked for: apply installs
// as if the save did not have it, and verify does not measure against it.
func TestApplyAndVerifyIgnoreTheVersionThatASaveSaw(t *testing.T) {
	seenWindows(t)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	path, _ := seenCapture(t, CaptureFlags{Drivers: []string{"winget"}, Only: "vendor-player"})
	path = writeTempManifest(t, string(readCaptureManifestBytes(t, path)))
	loaded, err := manifest.LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Apps) != 1 || loaded.Apps[0].Version != "" || loaded.Apps[0].SeenVersion != "2.4.1" || loaded.Apps[0].SeenSource != "winget" {
		t.Fatalf("loaded apps = %+v", loaded.Apps)
	}

	fresh := &mockDriver{installed: map[string]bool{}}
	withMockDriver(fresh, func() {
		if _, err := RunApply(ApplyFlags{Manifest: path}); err != nil {
			t.Fatalf("apply: %+v", err)
		}
	})
	if fresh.installCalls != 1 || fresh.installVersionCalls != 0 {
		t.Errorf("apply installed %d apps as they are and %d at a held version", fresh.installCalls, fresh.installVersionCalls)
	}

	newer := &mockDriver{installed: map[string]bool{"Vendor.Player": true}, versions: map[string]string{"Vendor.Player": "2.5.0"}}
	withMockDriver(newer, func() {
		raw, err := RunVerify(VerifyFlags{Manifest: path})
		if err != nil {
			t.Fatalf("verify: %+v", err)
		}
		item := raw.(*VerifyResult).Results[0]
		if item.Status != "pass" || item.Version != "2.5.0" || item.Expected != "" {
			t.Errorf("verify = %+v", item)
		}
	})
}

// Homebrew, Flatpak and Nix cannot install an exact version, so a version in the
// setup is no failure there. The result still names the installed one.
func TestVerifyPassesAnotherVersionWhereNoneCanBeHeld(t *testing.T) {
	check := func(t *testing.T, path, id, version string) {
		t.Helper()
		raw, err := RunVerify(VerifyFlags{Manifest: path})
		if err != nil {
			t.Fatalf("verify: %+v", err)
		}
		if item := verifyItemForID(t, raw.(*VerifyResult), id); item.Status != "pass" || item.Version != version {
			t.Errorf("%s = %+v, want a pass that names %s", id, item, version)
		}
	}
	t.Run("brew", func(t *testing.T) {
		placeOnHostOS(t, "darwin")
		path := writeTempManifest(t, `{"version":1,"name":"held","apps":[{"id":"hello","driver":"brew","version":"2.12","refs":{"darwin":"hello"}}]}`)
		brew := &fakeBrewDriver{installed: map[string]bool{"hello": true}, versions: map[string]string{"hello": "2.13"}}
		withVerifyPlanRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return brew, nil }, func() { check(t, path, "hello", "2.13") })
	})
	t.Run("nix", func(t *testing.T) {
		placeOnHostOS(t, "darwin")
		path := writeTempManifest(t, `{"version":1,"name":"held","apps":[{"id":"ripgrep","version":"13.0","refs":{"darwin":"ripgrep"}}]}`)
		withFakeRealizer(&fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, func() { check(t, path, "ripgrep", "14.1.0") })
	})
	t.Run("flatpak", func(t *testing.T) {
		path := writeTempManifest(t, `{"version":1,"name":"held","apps":[{"id":"player","driver":"flatpak","version":"1.0","refs":{"linux":"org.example.Player"}}]}`)
		flatpak := &fakeBrewDriver{installed: map[string]bool{"org.example.Player": true}, versions: map[string]string{"org.example.Player": "2.0"}}
		withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.DNF})
		withRealizerOnly(&fakeRealizer{}, func() { check(t, path, "player", "2.0") })
	})
}

// Engines before 2.38 read a save into this type. A field that it does not have
// must not stop them, and the version that a person asked for must stay empty.
func TestAnOlderManifestTypeLoadsANewSave(t *testing.T) {
	seenWindows(t)
	path, _ := seenCapture(t, CaptureFlags{})
	var older struct {
		Version int
		Apps    []struct {
			ID      string            `json:"id"`
			Refs    map[string]string `json:"refs"`
			Driver  string            `json:"driver"`
			Source  string            `json:"source"`
			Version string            `json:"version"`
		}
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &older); err != nil {
		t.Fatal(err)
	}
	if older.Version != 1 || len(older.Apps) != 8 {
		t.Fatalf("older type read %+v", older)
	}
	for _, app := range older.Apps {
		if app.Version != "" || app.Source != "" && app.Source != "msstore" {
			t.Errorf("an older engine would hold %+v", app)
		}
	}
}
