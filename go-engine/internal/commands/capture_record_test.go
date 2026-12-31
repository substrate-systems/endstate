// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// savedRecord is what the save at path says about the capture itself. An entry of
// leftOut is written as "source ref publisher".
func savedRecord(t *testing.T, path string) (leftOut, readSources []string, computer string) {
	t.Helper()
	var saved struct {
		LeftOut     []manifest.LeftOutApp `json:"leftOut"`
		ReadSources []string              `json:"readSources"`
		ComputerID  string                `json:"computerId"`
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &saved); err != nil {
		t.Fatal(err)
	}
	for _, app := range saved.LeftOut {
		if app.Source != "uninstall_list" {
			app.Publisher = "" // only this list needs it to name an app
		}
		leftOut = append(leftOut, strings.TrimSpace(app.Source+" "+app.Ref+" "+app.Publisher))
	}
	return leftOut, saved.ReadSources, saved.ComputerID
}

func wantLeftOut(t *testing.T, path string, want ...string) {
	t.Helper()
	if got, _, _ := savedRecord(t, path); !slices.Equal(got, want) {
		t.Errorf("leftOut = %q, want %q", got, want)
	}
}

func wantRead(t *testing.T, path string, want ...string) {
	t.Helper()
	if _, got, _ := savedRecord(t, path); !slices.Equal(got, want) {
		t.Errorf("readSources = %q, want %q", got, want)
	}
}

// recordWindows is a Windows computer with an app from each source and a runtime.
// failed holds the error of each source that does not answer.
func recordWindows(t *testing.T, failed map[string]error) {
	t.Helper()
	winget := map[string][]driver.InstalledPackage{
		"winget": {
			{Ref: "Vendor.Player", DisplayName: "Player", Version: "2.4", InventoryRelationshipKnown: true, InventoryLocalIdentifiers: []string{"player"}},
			{Ref: "Vendor.Mixer", DisplayName: "Mixer", Version: "1.0", InventoryRelationshipKnown: true},
			{Ref: "Microsoft.VCRedist.2015+.x64", DisplayName: "Runtime", Version: "14.0", InventoryRelationshipKnown: true},
		},
		"msstore": {{Ref: "9NBLGGH4NNS1", DisplayName: "Notes", Version: "5.0", InventoryRelationshipKnown: true}},
	}
	enumerate, resolve, delay := enumerateWingetSourceFn, resolveCaptureEnumeratorFn, snapshotRetryDelay
	inventory, uninstallListError := readARPInventoryFn, uninstallListErrorFn
	export, names, details := wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn
	t.Cleanup(func() {
		enumerateWingetSourceFn, resolveCaptureEnumeratorFn, snapshotRetryDelay = enumerate, resolve, delay
		readARPInventoryFn, uninstallListErrorFn, closedUninstallKeys = inventory, uninstallListError, nil
		wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn = export, names, details
	})
	withCaptureEnumerators(t, nil, nil)
	snapshotRetryDelay = 0
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if failed[source] != nil {
			return nil, failed[source]
		}
		return slices.Clone(winget[source]), nil
	}
	resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
		if name == "winget" {
			return sourceWingetCaptureEnumerator{}, nil
		}
		if err := failed[name]; err != nil {
			return fakeInstalledEnumerator{err: err}, nil
		}
		return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1", InventoryRelationshipKnown: true}}}, nil
	}
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{
			{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "2.4"},
			{Key: "Studio_is1", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.2"},
		}
	}
}

func recordLinux(t *testing.T) {
	t.Helper()
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"google-chrome": {{Source: "rpm", Kind: discovery.EvidencePackage, Ref: "google-chrome-stable", Version: "120.0"}},
		"jq":            {{Source: "endstate-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "jq", Version: "1.7"}},
		"fd":            {{Source: "nix-user-profile", Kind: discovery.EvidencePackage, Ref: seenPin + "fd", Version: "9.0"}},
		"editor":        {{Source: "executable", Kind: discovery.EvidenceExecutable, Ref: "editor"}},
	})
}

func onRecordMac(t *testing.T, lane *fakeBrewEnumerator, run func()) {
	t.Helper()
	withCaptureRealizerAndBrew(&fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, func() (driver.Driver, error) { return lane, nil }, "darwin", run)
}

func recordBrew() *fakeBrewEnumerator {
	return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "hello", DisplayName: "hello", Version: "2.12"}, {Ref: "cask:player", DisplayName: "player"}}}
}

// A save names each app that an option kept out of it, by the source that it came
// from and its name there. A runtime and a distribution package are no apps.
func TestASaveNamesTheAppsThatItLeavesOut(t *testing.T) {
	const studio = "uninstall_list Studio_is1 Example"
	windows := map[string]struct {
		flags CaptureFlags
		want  []string
	}{
		"everything":    {CaptureFlags{}, nil},
		"only":          {CaptureFlags{Only: "vendor-player"}, []string{"chocolatey ripgrep", "msstore 9NBLGGH4NNS1", studio, "winget Vendor.Mixer"}},
		"exclude":       {CaptureFlags{Exclude: "vendor-mixer,studio_is1"}, []string{studio, "winget Vendor.Mixer"}},
		"exclude store": {CaptureFlags{ExcludeStoreApps: true}, nil}, // the Store is not asked, so none of its apps is found
	}
	for name, test := range windows {
		t.Run("windows/"+name, func(t *testing.T) {
			recordWindows(t, nil)
			path, _ := seenCapture(t, test.flags)
			wantLeftOut(t, path, test.want...)
		})
	}
	t.Run("windows/a list that has Store apps", func(t *testing.T) {
		seenWindows(t)
		path, _ := seenCapture(t, CaptureFlags{ExcludeStoreApps: true})
		wantLeftOut(t, path, "msstore 9NBLGGH4NNS1")
		path, _ = seenCapture(t, CaptureFlags{ExcludeStoreApps: true, Exclude: "ripgrep"})
		wantLeftOut(t, path, "chocolatey ripgrep", "msstore 9NBLGGH4NNS1")
	})
	linux := map[string]struct {
		flags CaptureFlags
		want  []string
	}{
		"everything": {CaptureFlags{}, nil},
		"only":       {CaptureFlags{Only: "editor"}, []string{"dnf google-chrome-stable", "flatpak org.example.Notes", "nix jq", "nix_user fd"}},
		"exclude":    {CaptureFlags{Exclude: "editor,google-chrome"}, []string{"dnf google-chrome-stable", "other editor"}},
	}
	for name, test := range linux {
		t.Run("linux/"+name, func(t *testing.T) {
			recordLinux(t)
			path, _ := linuxSeenCapture(t, test.flags)
			wantLeftOut(t, path, test.want...)
		})
	}
	for name, test := range map[string]struct {
		flags CaptureFlags
		want  []string
	}{
		"everything": {CaptureFlags{}, nil},
		"only":       {CaptureFlags{Only: "hello"}, []string{"brew cask:player", "nix ripgrep"}},
		"exclude":    {CaptureFlags{Exclude: "hello"}, []string{"brew hello"}},
	} {
		t.Run("macos/"+name, func(t *testing.T) {
			onRecordMac(t, recordBrew(), func() {
				path, _ := seenCapture(t, test.flags)
				wantLeftOut(t, path, test.want...)
			})
		})
	}
}

// What a save left out stays left out with --update, until the person names it with --only. That
// option leaves nothing else out, because the person says there only what comes in.
func TestUpdateKeepsOutWhatTheSaveLeftOut(t *testing.T) {
	const mixer, store, studio, choco = "winget Vendor.Mixer", "msstore 9NBLGGH4NNS1", "uninstall_list Studio_is1 Example", "chocolatey ripgrep"
	update := func(t *testing.T, path string, flags CaptureFlags) string {
		t.Helper()
		flags.Update, flags.Manifest = true, captureOutputPathForTest(path)
		next, _ := seenCapture(t, flags)
		return next
	}
	t.Run("windows", func(t *testing.T) {
		recordWindows(t, nil)
		first, _ := seenCapture(t, CaptureFlags{Only: "vendor-player"})
		wantLeftOut(t, first, choco, store, studio, mixer)

		second := update(t, first, CaptureFlags{Only: "vendor-mixer"})
		wantLeftOut(t, second, choco, store, studio)
		wantLeftOut(t, update(t, second, CaptureFlags{}), choco, store, studio)
		wantLeftOut(t, update(t, second, CaptureFlags{Exclude: "ripgrep,vendor-mixer"}), choco, store, studio, mixer)

		// The save keeps an app that --exclude-store-apps passes over now.
		everything := update(t, second, CaptureFlags{Only: "ripgrep,9nblggh4nns1,studio_is1"})
		wantLeftOut(t, everything)
		wantLeftOut(t, update(t, everything, CaptureFlags{ExcludeStoreApps: true}))
	})
	t.Run("only one of a full save", func(t *testing.T) {
		recordWindows(t, nil)
		one, _ := seenCapture(t, CaptureFlags{Exclude: "vendor-mixer"})
		entries := readARPInventoryFn()
		readARPInventoryFn = func() []arp.Entry {
			return append(entries, arp.Entry{Key: "Timer", DisplayName: "Timer", Publisher: "Example", DisplayVersion: "1.0"})
		}
		wantLeftOut(t, update(t, one, CaptureFlags{Only: "ripgrep"}), mixer) // and not Timer, which is new
		wantLeftOut(t, update(t, one, CaptureFlags{Only: "vendor-mixer", Exclude: "timer"}), "uninstall_list Timer Example")
	})
	// An app that is not here now stays left out, and so does one that another source reports now
	// with the same uninstall entry.
	t.Run("another day", func(t *testing.T) {
		recordWindows(t, nil)
		earlier := filepath.Join(t.TempDir(), "earlier.jsonc")
		if err := os.WriteFile(earlier, []byte(`{"version":1,"name":"earlier","captureOs":"windows","apps":[],"leftOut":[
			{"source":"winget","ref":"vendor.gone"},{"source":"uninstall_list","ref":"Player_is1","publisher":"Vendor"},{"source":"winget","ref":"vendor.mixer"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		wantLeftOut(t, update(t, earlier, CaptureFlags{}), "winget Vendor.Mixer", "winget Vendor.Player", "winget vendor.gone")
	})
	t.Run("linux", func(t *testing.T) {
		recordLinux(t)
		first, _ := linuxSeenCapture(t, CaptureFlags{Only: "editor"})
		second, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first), Only: "google-chrome"})
		wantLeftOut(t, second, "flatpak org.example.Notes", "nix jq", "nix_user fd")
		third, _ := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(second)})
		wantLeftOut(t, third, "flatpak org.example.Notes", "nix jq", "nix_user fd")
	})
	t.Run("macos", func(t *testing.T) {
		onRecordMac(t, recordBrew(), func() {
			first, _ := seenCapture(t, CaptureFlags{Only: "ripgrep"})
			second := update(t, first, CaptureFlags{Only: "hello"})
			wantLeftOut(t, second, "brew cask:player")
			wantLeftOut(t, update(t, second, CaptureFlags{}), "brew cask:player")
			wantLeftOut(t, update(t, second, CaptureFlags{Only: "player"}))
		})
	})
}

// readSources lets a comparison call an app new. So a source that failed or was not
// asked is not in it, and one that is not installed is, unless the save has its app.
func TestASaveNamesTheSourcesThatItRead(t *testing.T) {
	broken := errors.New("the source is broken")
	for name, test := range map[string]struct {
		failed map[string]error
		flags  CaptureFlags
		change func()
		want   []string
	}{
		"all answer":                {want: []string{"chocolatey", "msstore", "uninstall_list", "winget"}},
		"chocolatey fails":          {failed: map[string]error{"chocolatey": broken}, want: []string{"msstore", "uninstall_list", "winget"}},
		"chocolatey is not there":   {failed: map[string]error{"chocolatey": chocolatey.ErrChocolateyNotAvailable}, want: []string{"chocolatey", "msstore", "uninstall_list", "winget"}},
		"the store fails":           {failed: map[string]error{"msstore": broken}, want: []string{"chocolatey", "uninstall_list", "winget"}},
		"the store is not asked":    {flags: CaptureFlags{ExcludeStoreApps: true}, want: []string{"chocolatey", "uninstall_list", "winget"}},
		"only winget is asked":      {flags: CaptureFlags{Drivers: []string{"winget"}}, want: []string{"msstore", "uninstall_list", "winget"}},
		"the uninstall list is new": {change: func() { readARPInventoryFn = func() []arp.Entry { return nil } }, want: []string{"chocolatey", "msstore", "winget"}},
		"an unknown relationship": {change: func() {
			read := enumerateWingetSourceFn
			enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				packages, err := read(winget, source)
				if len(packages) > 0 {
					packages[0].InventoryRelationshipKnown = false
				}
				return packages, err
			}
		}, want: []string{"chocolatey", "msstore", "uninstall_list", "winget"}},
	} {
		t.Run("windows/"+name, func(t *testing.T) {
			recordWindows(t, test.failed)
			if test.change != nil {
				test.change()
			}
			path, _ := seenCapture(t, test.flags)
			wantRead(t, path, test.want...)
		})
	}
	t.Run("windows/a source that is gone with its app in the save", func(t *testing.T) {
		recordWindows(t, nil)
		first, _ := seenCapture(t, CaptureFlags{})
		recordWindows(t, map[string]error{"chocolatey": chocolatey.ErrChocolateyNotAvailable})
		second, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first)})
		wantRead(t, second, "msstore", "uninstall_list", "winget")
		third, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first), Exclude: "ripgrep"})
		wantRead(t, third, "chocolatey", "msstore", "uninstall_list", "winget")
	})

	linux := func(t *testing.T, sources []discovery.SourceStatus) string {
		t.Helper()
		recordLinux(t)
		discover := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := discover(ctx, request, r)
			result.Sources = sources
			return result, err
		}
		path, _ := linuxSeenCapture(t, CaptureFlags{})
		return path
	}
	const succeeded, absent, failed = discovery.SourceSucceeded, discovery.SourceNotAvailable, discovery.SourceFailed
	t.Run("linux/all answer", func(t *testing.T) {
		wantRead(t, linux(t, []discovery.SourceStatus{
			{ID: (discovery.NixUserProfileAdapter{}).ID(), State: succeeded}, {ID: (discovery.FlatpakAdapter{}).ID(), State: succeeded}, {ID: (discovery.RPMAdapter{}).ID(), State: succeeded},
			{ID: (discovery.DebianAdapter{}).ID(), State: absent}, {ID: (discovery.ZypperAdapter{}).ID(), State: absent}, {ID: (discovery.ArchAdapter{}).ID(), State: absent},
			{ID: (discovery.CatalogConfigAdapter{}).ID(), State: succeeded}, {ID: (discovery.CatalogExecutableAdapter{}).ID(), State: succeeded}, {ID: (discovery.DesktopAdapter{}).ID(), State: absent},
		}), "apt", "dnf", "flatpak", "nix_user", "other", "pacman", "zypper")
	})
	t.Run("linux/some fail", func(t *testing.T) {
		wantRead(t, linux(t, []discovery.SourceStatus{
			{ID: (discovery.NixUserProfileAdapter{}).ID(), State: absent}, {ID: (discovery.FlatpakAdapter{}).ID(), State: absent}, {ID: (discovery.RPMAdapter{}).ID(), State: failed},
			{ID: (discovery.DesktopAdapter{}).ID(), State: succeeded}, {ID: (discovery.CatalogExecutableAdapter{}).ID(), State: failed},
		}), "flatpak")
	})
	t.Run("linux/only Flatpak is asked", func(t *testing.T) {
		recordLinux(t)
		path, _ := linuxSeenCapture(t, CaptureFlags{Drivers: []string{"flatpak"}})
		wantRead(t, path, "flatpak")
	})

	for name, test := range map[string]struct {
		err  error
		want []string
	}{
		"all answer": {nil, []string{"brew", "nix", "other"}},
		"no brew":    {brew.ErrBrewNotAvailable, []string{"brew", "nix", "other"}},
		"brew fails": {broken, []string{"nix", "other"}},
		"brew stops": {brew.ErrListIncomplete, []string{"nix", "other"}},
	} {
		t.Run("macos/"+name, func(t *testing.T) {
			lane := recordBrew()
			if lane.err = test.err; test.err != nil && test.err != brew.ErrListIncomplete {
				lane.apps = nil
			}
			onRecordMac(t, lane, func() {
				path, _ := seenCapture(t, CaptureFlags{})
				wantRead(t, path, test.want...)
				if apps := seenApps(t, path); len(apps) != 1+len(lane.apps) {
					t.Errorf("the save has %+v", apps)
				}
			})
		})
	}
	if !notInstalled(&exec.Error{Name: "choco", Err: exec.ErrNotFound}) {
		t.Error("a program that is not on the PATH counts as a failure")
	}
}

// An app that stays out because its address holds a login is not written down beside the save either.
func TestTheRecordHoldsNoLogin(t *testing.T) {
	ownUserDir(t)
	const login = "git+https://person:example-secret@example.org/tool"
	found := []capturedApp{
		{ID: login, SeenSource: "nix"},
		{ID: "example-tool", Name: login, SeenSource: "nix"},
		{ID: "example-paint", Name: "Example Paint", SeenSource: "nix"},
	}
	earlier := &manifest.Manifest{CaptureRecord: manifest.CaptureRecord{LeftOut: []manifest.LeftOutApp{{Source: "nix", Ref: login}}}}
	record := captureRecord(CaptureFlags{}, found, nil, earlier)
	if len(record.LeftOut) != 1 || record.LeftOut[0].Ref != "example-paint" {
		t.Errorf("left out = %+v", record.LeftOut)
	}
}

// ownUserDir gives the test a home folder without any file of Endstate.
func ownUserDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	return home
}

// Every save of one user on one computer has the same random ID, whatever folder or
// variable the run was started with.
func TestSavesOfOneComputerHaveOneID(t *testing.T) {
	recordWindows(t, nil)
	id := func(t *testing.T) string {
		t.Helper()
		path, _ := seenCapture(t, CaptureFlags{})
		_, _, id := savedRecord(t, path)
		if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
			t.Fatalf("computerId = %q, want 128 bits", id)
		}
		return id
	}
	ownUserDir(t)
	first := id(t)
	if again := id(t); again != first {
		t.Errorf("two saves have the IDs %s and %s", first, again)
	}
	for _, name := range []string{"ENDSTATE_STATE_ROOT", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, t.TempDir())
		if moved := id(t); moved != first {
			t.Errorf("%s changes the ID", name)
		}
	}
	file := filepath.Join(config.UserDir(), "computer-id")
	if data, err := os.ReadFile(file); err != nil || strings.TrimSpace(string(data)) != first {
		t.Fatalf("the file holds %q, %v; the saves have %s", data, err, first)
	}
	if left, err := filepath.Glob(filepath.Join(config.UserDir(), "*endstate*")); err != nil || len(left) != 0 {
		t.Errorf("the temporary files %q are still there, %v", left, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	second := id(t)
	if second == first {
		t.Error("the same ID came back without its file, so it is not random")
	}
	if err := os.WriteFile(file, []byte("no ID\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if third := id(t); third != id(t) {
		t.Error("a damaged file gives each save another ID")
	}
	ownUserDir(t)
	if other := id(t); other == second {
		t.Error("another home folder has the same ID")
	}
}

// A save must not fail, or replace the ID, because the file cannot be read now.
func TestASaveWithoutAReadableIDHasNone(t *testing.T) {
	recordWindows(t, nil)
	ownUserDir(t)
	file := filepath.Join(config.UserDir(), "computer-id")
	wantNone := func() {
		t.Helper()
		path, _ := seenCapture(t, CaptureFlags{})
		if _, read, id := savedRecord(t, path); id != "" || len(read) == 0 {
			t.Errorf("computerId = %q, readSources = %q", id, read)
		}
	}
	if err := os.MkdirAll(file, 0o700); err != nil {
		t.Fatal(err)
	}
	wantNone()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // a mode does not stop this user from reading
	}
	const id = "0123456789abcdef0123456789abcdef"
	if err := errors.Join(os.Remove(file), os.WriteFile(file, []byte(id), 0o600), os.Chmod(file, 0)); err != nil {
		t.Fatal(err)
	}
	wantNone()
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != id {
		t.Errorf("the file now holds %q, %v", data, err)
	}
}

// A file for others names neither this computer nor an app that it leaves out.
func TestFilesForOthersDoNotNameWhatTheyLeaveOut(t *testing.T) {
	systems := map[string]struct {
		set   func(*testing.T)
		app   string
		names []string
	}{
		"windows": {func(t *testing.T) { recordWindows(t, nil) }, "vendor-player", []string{"Mixer", "ripgrep", "Studio", "9NBLGGH4NNS1"}},
		"linux":   {recordLinux, "jq", []string{"google-chrome", "editor", "org.example.Notes"}},
	}
	for system, on := range systems {
		on.set(t)
		all := make([]string, 0, len(on.names))
		for name := range seenApps(t, func() string { path, _ := linuxSeenCapture(t, CaptureFlags{}); return path }()) {
			if name != on.app {
				all = append(all, name)
			}
		}
		for name, flags := range map[string]CaptureFlags{
			"share":            {Share: true, Only: on.app},
			"portable":         {Portable: true, Only: on.app},
			"portable without": {Portable: true, Exclude: strings.Join(all, ",")},
			"sanitize":         {Sanitize: true, Only: on.app},
			"sanitize without": {Sanitize: true, Exclude: strings.Join(all, ",")},
			"own save":         {Only: on.app},
		} {
			t.Run(system+"/"+name, func(t *testing.T) {
				ownUserDir(t)
				path, _ := linuxSeenCapture(t, flags)
				written := fileBytes(t, path)
				for _, trace := range append([]string{"leftOut", "readSources", "computerId"}, on.names...) {
					if strings.Contains(written, trace) != (name == "own save") {
						t.Errorf("the file has %q: %v", trace, name != "own save")
					}
				}
				_, err := os.Stat(filepath.Join(config.UserDir(), "computer-id"))
				if (err == nil) != (name == "own save") {
					t.Errorf("the ID of the computer was created: %v", err == nil)
				}
			})
		}
	}
}

// What a save left out: its name, and the uninstall entry of a package, so that a later look knows
// the app again.
func TestALeftOutAppHasItsNameAndItsEntry(t *testing.T) {
	recordWindows(t, nil)
	path, _ := seenCapture(t, CaptureFlags{Exclude: "vendor-player,studio_is1,9nblggh4nns1"})
	var saved struct{ LeftOut []map[string]string }
	if err := json.Unmarshal(readCaptureManifestBytes(t, path), &saved); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, app := range saved.LeftOut {
		got = append(got, strings.Join([]string{app["source"], app["ref"], app["name"], app["key"], app["publisher"]}, "|"))
	}
	if want := []string{"msstore|9NBLGGH4NNS1|Notes||", "uninstall_list|Studio_is1|Studio|Studio_is1|Example", "winget|Vendor.Player|Player|Player_is1|Vendor"}; !slices.Equal(got, want) {
		t.Errorf("leftOut = %q, want %q", got, want)
	}
}

// An app that the person left out keeps the name that they gave it. An update gave the program a new key,
// and no package manager knows it: only a likeness says that the new entry is that app. A likeness moves
// no choice, so the update asks, saves nothing of the entry and writes no name of it into leftOut. When
// the person leaves the new entry out too, that is their choice, and the update asks no more.
func TestUpdateAsksAboutALeftOutAppWithANewKey(t *testing.T) {
	recordWindows(t, nil)
	listed := readARPInventoryFn()
	version := func(number string) {
		readARPInventoryFn = func() []arp.Entry {
			return append(slices.Clone(listed), arp.Entry{Key: "Timer_" + number[:1], DisplayName: "Timer " + number, Publisher: "Example", DisplayVersion: number})
		}
	}
	asked := func(answer *CaptureResult) (keys []string) {
		for _, warning := range answer.Warnings {
			if warning.Code == "uncertain_match_left_out" {
				keys = append(keys, warning.Source+":"+warning.Ref)
			}
		}
		return keys
	}
	hasTimer := func(path string) bool {
		t.Helper()
		saved, loadErr := loadManifest(captureOutputPathForTest(path))
		if loadErr != nil {
			t.Fatalf("%+v", loadErr)
		}
		return slices.ContainsFunc(saved.Apps, func(app manifest.App) bool { return strings.HasPrefix(app.DisplayName, "Timer") })
	}
	version("1.0")
	path, _ := seenCapture(t, CaptureFlags{Exclude: "timer_1"})
	wantLeftOut(t, path, "uninstall_list Timer_1 Example")
	var answer *CaptureResult
	for _, number := range []string{"2.0", "3.0"} {
		version(number)
		path, answer = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(path)})
		wantLeftOut(t, path, "uninstall_list Timer_1 Example")
		if got, want := asked(answer), []string{"uninstall_list:Timer_" + number[:1]}; !slices.Equal(got, want) {
			t.Errorf("version %s: the update asks about %q, want %q", number, got, want)
		}
		if hasTimer(path) {
			t.Errorf("version %s: the save holds the entry that can be the app that was left out", number)
		}
	}
	path, answer = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(path), Exclude: "uninstall_list:Timer_3"})
	got, _, _ := savedRecord(t, path)
	if !slices.ContainsFunc(got, func(line string) bool { return strings.Contains(line, "Timer_3") }) || len(asked(answer)) > 0 || hasTimer(path) {
		t.Errorf("the person left the new entry out: leftOut = %q, the update asks about %q, the save has it: %v", got, asked(answer), hasTimer(path))
	}
	path, answer = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(path)})
	if again, _, _ := savedRecord(t, path); !slices.Equal(again, got) || len(asked(answer)) > 0 || hasTimer(path) {
		t.Errorf("the next update: leftOut = %q, was %q; it asks about %q; the save has it: %v", again, got, asked(answer), hasTimer(path))
	}
}

// A save of another computer keeps the choice of the person. What was installed there says nothing
// about this computer.
func TestUpdateOfASaveOfAnotherComputer(t *testing.T) {
	recordWindows(t, nil)
	earlier := filepath.Join(t.TempDir(), "earlier.jsonc")
	if err := os.WriteFile(earlier, []byte(`{"version":1,"name":"earlier","captureOs":"windows","computerId":"`+strings.Repeat("1", 32)+`","apps":[
		{"id":"there","refs":{"windows":"Vendor.There"},"seenVersion":"7.0","seenSource":"winget"},
		{"id":"player","refs":{"windows":"Vendor.Player"},"seenVersion":"1.0","seenSource":"winget"}],
		"leftOut":[{"source":"winget","ref":"Vendor.Mixer"},{"source":"winget","ref":"Vendor.Elsewhere"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path, _ := seenCapture(t, CaptureFlags{Update: true, Manifest: earlier})
	wantLeftOut(t, path, "winget Vendor.Elsewhere", "winget Vendor.Mixer")
	if _, _, id := savedRecord(t, path); id != computerID() {
		t.Errorf("computerId = %q, want this computer", id)
	}
	seen := map[string]seenApp{}
	for _, id := range []string{"there", "player"} {
		seen[id] = seenApp{}
	}
	saved, loadErr := loadManifest(captureOutputPathForTest(path))
	if loadErr != nil {
		t.Fatalf("%+v", loadErr)
	}
	for _, app := range saved.Apps {
		seen[app.ID] = seenApp{seenVersion: app.SeenVersion, seenSource: app.SeenSource}
	}
	if seen["there"] != (seenApp{}) || seen["player"] != (seenApp{seenVersion: "2.4", seenSource: "winget"}) {
		t.Errorf("the save names what another computer had: %+v", seen)
	}
}
