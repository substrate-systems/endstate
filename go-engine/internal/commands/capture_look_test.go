// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// textIcon gives a real PNG whose pixels are the bytes of a text, so that a test sees which
// icon it got, also after the engine wrote it anew.
func textIcon(text string) ([]byte, error) {
	img := image.NewGray(image.Rect(0, 0, len(text), 1))
	copy(img.Pix, text)
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}

func iconText(t *testing.T, icon []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		t.Fatal(err)
	}
	var text []byte
	for x := range img.Bounds().Dx() {
		text = append(text, color.GrayModel.Convert(img.At(x, 0)).(color.Gray).Y)
	}
	return string(text)
}

// looks gives, by the ID in the save, the version, the maker and the text of the icon.
func looks(t *testing.T, result *CaptureResult) map[string]string {
	t.Helper()
	data, err := json.Marshal(result.AppsIncluded)
	if err != nil {
		t.Fatal(err)
	}
	var apps []struct{ ManifestID, Version, Maker, Icon string }
	if err := json.Unmarshal(data, &apps); err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, app := range apps {
		rows[app.ManifestID] = app.Version + "/" + app.Maker + "/" + addressText(t, app.Icon)
	}
	return rows
}

func wantLooks(t *testing.T, result *CaptureResult, want map[string]string) {
	t.Helper()
	if got := looks(t, result); !maps.Equal(got, want) {
		t.Errorf("apps = %q\nwant   %q", got, want)
	}
}

// lookWindows gives two of the apps of recordWindows an uninstall entry with an icon.
func lookWindows(t *testing.T) {
	t.Helper()
	recordWindows(t, nil)
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{
			{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "2.4", DisplayIcon: "player.exe"},
			{Key: "Studio_is1", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.2", DisplayIcon: "studio.exe"},
		}
	}
}

// lookLinux gives a package of Nix its folder, and adds an app that came from Flatpak
// and that Nix would install.
func lookLinux(t *testing.T) {
	t.Helper()
	recordLinux(t)
	discover := discoverLinuxFn
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
		result, err := discover(ctx, request, r)
		for i := range result.Resolved {
			if id := result.Resolved[i].ID; id == "jq" {
				result.Resolved[i].StorePaths = []string{"/nix/store/" + id}
			}
		}
		result.Resolved = append(result.Resolved, discovery.ResolvedIntent{ID: "firefox", Installable: seenPin + "firefox", Evidence: []discovery.Evidence{
			{Source: "flatpak", Kind: discovery.EvidencePackage, Ref: "org.mozilla.firefox", Version: "122.0"},
		}})
		return result, err
	}
}

// The screen after a save shows each app as scan does.
func TestTheAnswerOfACaptureShowsWhatItsAppsLookLike(t *testing.T) {
	asked := withIcons(t, textIcon)
	t.Run("windows", func(t *testing.T) {
		lookWindows(t)
		all := map[string]string{
			"vendor-player": "2.4/Vendor/player.exe", "vendor-mixer": "1.0//", "9nblggh4nns1": "5.0//", "ripgrep": "14.1//", "studio_is1": "7.2/Example/studio.exe",
		}
		first, result := seenCapture(t, CaptureFlags{Icons: true})
		wantLooks(t, result, all)

		// An update shows the apps that are here now, whichever way it knows them again.
		_, result = seenCapture(t, CaptureFlags{Icons: true, Update: true, Manifest: captureOutputPathForTest(first)})
		wantLooks(t, result, all)
		readARPInventoryFn = func() []arp.Entry { return nil }
		_, result = seenCapture(t, CaptureFlags{Icons: true, Update: true, Manifest: captureOutputPathForTest(first)})
		all["studio_is1"] = "/Example/studio.exe" // from the earlier save, without a version
		wantLooks(t, result, all)
	})
	t.Run("linux", func(t *testing.T) {
		lookLinux(t)
		all := map[string]string{
			"google-chrome": "120.0//", "jq": "1.7///nix/store/jq", "fd": "9.0//", "editor": "//",
			"firefox": "122.0/Maker of org.mozilla.firefox/org.mozilla.firefox", "Notes": "3.1/Maker of org.example.Notes/org.example.Notes",
		}
		first, result := linuxSeenCapture(t, CaptureFlags{Icons: true})
		wantLooks(t, result, all)
		_, result = linuxSeenCapture(t, CaptureFlags{Icons: true, Update: true, Manifest: captureOutputPathForTest(first)})
		wantLooks(t, result, all)
	})
	t.Run("macos", func(t *testing.T) {
		onRecordMac(t, recordBrew(), func() {
			_, result := seenCapture(t, CaptureFlags{Icons: true})
			wantLooks(t, result, map[string]string{"ripgrep": "14.1.0//" + strings.Join(nixSetWithVersion("ripgrep", "14.1.0").Elements["ripgrep"].StorePaths, " "), "hello": "2.12//", "player": "//"})
		})
	})
	t.Run("without need", func(t *testing.T) {
		lookWindows(t)
		*asked = nil
		_, result := seenCapture(t, CaptureFlags{Sanitize: true, Only: "vendor-player"})
		wantLooks(t, result, map[string]string{"vendor-player": "/Vendor/"})
		if len(*asked) > 0 {
			t.Errorf("asked for %q", *asked)
		}
	})
}

// A validation run has apps of its own, so it does not open the icons of this computer.
func TestAValidationRunReadsNoIcons(t *testing.T) {
	original := currentValidationMode
	t.Cleanup(func() { currentValidationMode = original })
	asked := withIcons(t, textIcon)
	apps := []capturedApp{{ID: "player", Installed: true, entries: []arp.Entry{{DisplayIcon: "player.exe"}}}}
	for _, validation := range []*validationmode.Context{nil, validationContext(t, validationmode.Inventory{
		AppID: "player", Driver: "validation", Ref: "player", DisplayName: "Player", Version: "7", InitialState: "present",
	})} {
		*asked, currentValidationMode = nil, validation
		captureLooks(CaptureFlags{Icons: true}, apps)
		if (len(*asked) == 0) != (validation != nil) {
			t.Errorf("validation = %v, asked for %q", validation != nil, *asked)
		}
	}
}

// A file for others says nothing of an app that only the uninstall list knows, because
// it can be private. The answer keeps to that too.
func TestTheAnswerForAFileForOthersShowsOnlyAppsOfAPackageManager(t *testing.T) {
	asked := withIcons(t, textIcon)
	t.Run("windows", func(t *testing.T) {
		lookWindows(t)
		for name, flags := range map[string]CaptureFlags{"share": {Share: true}, "sanitize": {Sanitize: true}} {
			*asked = nil
			flags.Only, flags.Icons = "vendor-player,studio_is1", true
			_, result := seenCapture(t, flags)
			if got, want := looks(t, result), map[string]string{"vendor-player": "/Vendor/player.exe", "studio_is1": "//"}; !maps.Equal(got, want) {
				t.Errorf("%s: apps = %q, want %q", name, got, want)
			}
			if !slices.Equal(*asked, []string{"player.exe"}) {
				t.Errorf("%s: asked for %q", name, *asked)
			}
		}
		_, result := seenCapture(t, CaptureFlags{Icons: true, Portable: true, Only: "vendor-player"})
		wantLooks(t, result, map[string]string{"vendor-player": "//"})
	})
	t.Run("linux", func(t *testing.T) {
		lookLinux(t)
		for name, flags := range map[string]CaptureFlags{"share": {Share: true}, "sanitize": {Sanitize: true}} {
			flags.Only, flags.Icons = "jq,Notes", true
			_, result := linuxSeenCapture(t, flags)
			if got, want := looks(t, result), map[string]string{"jq": "///nix/store/jq", "Notes": "/Maker of org.example.Notes/org.example.Notes"}; !maps.Equal(got, want) {
				t.Errorf("%s: apps = %q, want %q", name, got, want)
			}
		}
		_, result := linuxSeenCapture(t, CaptureFlags{Icons: true, Portable: true, Only: "jq,Notes"})
		wantLooks(t, result, map[string]string{"jq": "//", "Notes": "//"})
	})
}

// saved gives the looks that a save holds, as looks does. It has no versions.
func saved(t *testing.T, path string, result *CaptureResult) map[string]string {
	t.Helper()
	var ids []string
	for _, app := range result.AppsIncluded {
		ids = append(ids, app.ManifestID)
	}
	rows := map[string]string{}
	for id, look := range bundle.ReadLooks(captureOutputPathForTest(path), ids, true) {
		rows[id] = look.Maker + "/"
		if look.Icon != nil {
			rows[id] += iconText(t, look.Icon)
		}
	}
	return rows
}

func wantSaved(t *testing.T, path string, result *CaptureResult, want map[string]string) {
	t.Helper()
	if got := saved(t, path, result); !maps.Equal(got, want) {
		t.Errorf("the save holds %q\nwant           %q", got, want)
	}
}

// Set up on a new computer shows apps that are not there, so each save holds what they look
// like. A daily copy asks for no answer in JSON, and holds it too.
func TestASaveHoldsWhatItsAppsLookLike(t *testing.T) {
	withIcons(t, textIcon)
	t.Run("windows", func(t *testing.T) {
		lookWindows(t)
		all := map[string]string{"vendor-player": "Vendor/player.exe", "studio_is1": "Example/studio.exe"}
		first, result := seenCapture(t, CaptureFlags{})
		wantSaved(t, first, result, all)
		if got := looks(t, result)["vendor-player"]; got != "2.4/Vendor/" {
			t.Errorf("the answer without JSON has %q", got)
		}

		// An update knows the apps of the earlier save that are not here now.
		readARPInventoryFn = func() []arp.Entry { return nil }
		again, result := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first)})
		wantSaved(t, again, result, all)
		_, result = seenCapture(t, CaptureFlags{Update: true, Out: captureOutputPathForTest(first), Manifest: captureOutputPathForTest(first), Exclude: "studio_is1"})
		wantSaved(t, first, result, map[string]string{"vendor-player": "Vendor/player.exe"})

		// What this computer gives now is newer.
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", DisplayVersion: "2.5", DisplayIcon: "new.exe"}}
		}
		again, result = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(again)})
		wantSaved(t, again, result, map[string]string{"vendor-player": "Vendor/new.exe", "studio_is1": "Example/studio.exe"})
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "New Vendor", DisplayVersion: "2.5"}}
		}
		again, result = seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(again)})
		wantSaved(t, again, result, map[string]string{"vendor-player": "New Vendor/new.exe", "studio_is1": "Example/studio.exe"})
	})
	t.Run("linux", func(t *testing.T) {
		lookLinux(t)
		all := map[string]string{"jq": "//nix/store/jq", "firefox": "Maker of org.mozilla.firefox/org.mozilla.firefox", "Notes": "Maker of org.example.Notes/org.example.Notes"}
		first, result := linuxSeenCapture(t, CaptureFlags{})
		wantSaved(t, first, result, all)
		recordLinux(t) // without the folder of jq and without firefox
		again, result := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first)})
		wantSaved(t, again, result, all)
	})
}

// A file for others can be sent to anybody, and a transfer file holds only packages and
// preferences.
func TestAFileForOthersHoldsOnlyTheLooksOfAPackageManager(t *testing.T) {
	withIcons(t, textIcon)
	lookWindows(t)
	path, result := seenCapture(t, CaptureFlags{Share: true, Only: "vendor-player,studio_is1"})
	if len(result.AppsIncluded) < 2 {
		t.Errorf("share: apps = %+v", result.AppsIncluded)
	}
	wantSaved(t, path, result, map[string]string{"vendor-player": "Vendor/player.exe"})
	for name, flags := range map[string]CaptureFlags{"portable": {Portable: true, Only: "vendor-player"}} {
		path, result := seenCapture(t, flags)
		if entries := bundleEntries(t, captureOutputPathForTest(path)); len(entries) == 0 || slices.ContainsFunc(entries, func(name string) bool { return strings.Contains(name, "look") }) {
			t.Errorf("%s: the file holds %q", name, entries)
		}
		if got := looks(t, result); strings.Contains(strings.Join(slices.Collect(maps.Values(got)), ""), "Vendor") {
			t.Errorf("%s: apps = %q", name, got)
		}
	}
}

// Only the source says that an app is public. A save of an older engine does not have it, and such
// an app can be private too.
func TestAFileForOthersHoldsNoLookOfAnAppWithoutASource(t *testing.T) {
	withIcons(t, textIcon)
	lookWindows(t)
	icon, err := textIcon("secret")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "older.endstate")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, data := range map[string]string{
		"manifest.jsonc":       `{"version":1,"name":"older","apps":[{"id":"inhouse","displayName":"Inhouse","refs":{"windows":"Example.Inhouse"}}]}`,
		"app-looks/index.json": `{"apps":{"inhouse":{"maker":"Company","icon":"1.png"}}}`,
		"app-looks/1.png":      string(icon),
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		flags                 CaptureFlags
		wantAnswer, wantSaved string
	}{
		"for the same person": {CaptureFlags{}, "Company/secret", "Company/secret"},
		"share":               {CaptureFlags{Share: true}, "/", ""},
		"sanitize":            {CaptureFlags{Sanitize: true}, "/", ""},
	} {
		tc.flags.Icons, tc.flags.Update, tc.flags.Manifest = true, true, path
		show, saved := captureLooks(tc.flags, []capturedApp{{ID: "inhouse", Name: "Inhouse"}})
		row := show("inhouse")
		if got := row.Maker + "/" + addressText(t, row.Icon); got != tc.wantAnswer {
			t.Errorf("%s: the answer has %q, want %q", name, got, tc.wantAnswer)
		}
		got := ""
		if look, there := saved["inhouse"]; there {
			got = look.Maker + "/" + iconText(t, look.Icon)
		}
		if got != tc.wantSaved {
			t.Errorf("%s: the file has %q, want %q", name, got, tc.wantSaved)
		}
	}
}

func bundleEntries(t *testing.T, path string) (names []string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	return names
}

// On a new computer, the save is the only place that knows what an app looks like.
func TestAPlanAndAnInspectionShowTheLooksOfASave(t *testing.T) {
	withIcons(t, textIcon)
	lookWindows(t)
	path, result := seenCapture(t, CaptureFlags{})
	path = captureOutputPathForTest(path)
	inside, folder := bundleEntries(t, path), t.TempDir()
	archive, err := zip.OpenReader(path)
	if err != nil || len(inside) == 0 {
		t.Fatal(err)
	}
	defer archive.Close()
	if err := os.CopyFS(folder, archive); err != nil {
		t.Fatal(err)
	}
	unpacked := filepath.Join(folder, "manifest.jsonc")

	writeTargetCatalogue(t)
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, fakeHostPackages{manager: distro.DNF})
	for _, icons := range []bool{true, false} {
		want := map[string]string{"vendor-player": "Vendor/", "studio_is1": "Example/", "ripgrep": "/"}
		if icons {
			want["vendor-player"], want["studio_is1"] = "Vendor/player.exe", "Example/studio.exe"
		}
		answers := map[string]map[string]string{
			"new computer":  {},
			"this computer": {},
			"unpacked":      {},
			"inspection":    {},
			"preview":       {},
		}
		for name, flags := range map[string]PlanFlags{
			"new computer": {Manifest: path, Target: "windows"}, "this computer": {Manifest: path}, "unpacked": {Manifest: unpacked, Target: "windows"},
		} {
			flags.Icons = icons
			withRealizerOnly(&fakeRealizer{}, func() {
				for _, row := range runTargetPlan(t, flags).Actions {
					answers[name][row.ID] = row.Maker + "/" + addressText(t, row.Icon)
				}
			})
		}
		withRealizerOnly(&fakeRealizer{}, func() {
			raw, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: true, Icons: icons})
			if envErr != nil {
				t.Fatal(envErr)
			}
			for _, row := range raw.(*ApplyResult).Actions {
				answers["preview"][row.ID] = row.Maker + "/" + addressText(t, row.Icon)
			}
		})
		raw, envErr := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{unpacked}, Icons: icons})
		if envErr != nil {
			t.Fatal(envErr)
		}
		for _, app := range raw.(*ProfileInspectResult).Apps {
			answers["inspection"][app.ManifestAppID] = app.Maker + "/" + addressText(t, app.Icon)
		}
		for name, got := range answers {
			if len(got) != len(result.AppsIncluded) {
				t.Errorf("%s: %d rows, want %d: %q", name, len(got), len(result.AppsIncluded), got)
			}
			for id, look := range want {
				if got[id] != look {
					t.Errorf("%s, icons %v: %s = %q, want %q", name, icons, id, got[id], look)
				}
			}
		}
	}
}

func addressText(t *testing.T, address string) string {
	t.Helper()
	if address == "" {
		return ""
	}
	icon, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(address, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	return iconText(t, icon)
}

// The kept saves are saves too: an app that comes into one brings its look, and an app that goes
// takes it along.
func TestTheKeptSavesHoldTheLooksOfTheirApps(t *testing.T) {
	withIcons(t, textIcon)
	paint, chess, notes := winApp("winget", "Paint", "3.1"), winApp("chocolatey", "Chess", "7"), winApp("uninstall_list", "Notes", "1")
	c := newPC(t, paint, chess)
	want := func(what string, apps ...*pcApp) {
		t.Helper()
		var ids []string
		for _, app := range c.newest().Apps {
			ids = append(ids, app.ID)
		}
		got, looks := map[string]bool{}, map[string]bool{}
		for _, look := range bundle.ReadLooks(c.list().Newest.File, ids, true) {
			got[look.Maker+" "+iconText(t, look.Icon)] = true
		}
		for _, app := range apps {
			looks[app.publisher+" "+app.key+".exe"] = true
		}
		if len(ids) != len(apps) || !maps.Equal(got, looks) {
			t.Errorf("%s: %q has the looks %v, want %v", what, ids, got, looks)
		}
	}
	c.byHand(nil)
	want("by hand", paint, chess)

	c.fails["chocolatey"] = context.DeadlineExceeded
	c.apps = []*pcApp{paint, notes}
	if kept := c.byHand(nil); kept.NotChecked == nil {
		t.Error("the save by hand names nothing that it could not check")
	}
	want("Chocolatey did not answer", paint, chess, notes)

	c.fails = map[string]error{}
	studio := winApp("winget", "Studio", "2")
	c.apps = []*pcApp{paint, studio}
	c.switchOn(true)
	c.later()
	if result := c.refresh(SavesFlags{}); result.Status != refreshSaved {
		t.Errorf("the daily run: %s, %v", result.Status, waitingLines(result))
	}
	want("the daily run", paint, chess, notes, studio) // a gone app waits for the person
}

// An app of the save before gets another ID when a new app has its own, and its look goes along.
func TestALookFollowsItsAppToAnotherID(t *testing.T) {
	withIcons(t, textIcon)
	chess := winApp("chocolatey", "Chess", "7")
	other := &pcApp{source: "winget", ref: "Example.Chess", name: "Board Games", key: "BoardGames", publisher: "Games Ltd", version: "1"}
	c := newPC(t, chess, winApp("winget", "Paint", "3.1"))
	c.byHand(nil)
	c.fails["chocolatey"] = context.DeadlineExceeded
	c.apps[0] = other
	c.byHand(nil)
	got := map[string]string{}
	for id, look := range bundle.ReadLooks(c.list().Newest.File, []string{"example-chess", "example-chess-2"}, true) {
		got[id] = look.Maker + "/" + iconText(t, look.Icon)
	}
	if want := map[string]string{"example-chess": "Games Ltd/BoardGames.exe", "example-chess-2": "Chess Ltd/ExampleChess.exe"}; !maps.Equal(got, want) {
		t.Errorf("the looks are %q, want %q", got, want)
	}
}

// A small save can have many rows of one app, and each of them shows the icon.
func TestTheIconsOfAnAnswerHaveOneLimitForAllRows(t *testing.T) {
	const rows = 400
	img, random := image.NewNRGBA(image.Rect(0, 0, 120, 120)), rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Uint32())
	}
	var icon bytes.Buffer
	if err := png.Encode(&icon, img); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, addresses, makers []string) {
		t.Helper()
		total, icons, last := 0, 0, true
		for _, address := range addresses {
			if address == "" {
				last = false
				continue
			}
			if icons++; !last {
				t.Fatal("a row has an icon after one without")
			}
			total += base64.StdEncoding.DecodedLen(len(strings.TrimPrefix(address, "data:image/png;base64,")))
		}
		// The length of an address counts up to two bytes too many.
		if len(addresses) != rows || total > maxIconBytes+2*icons || total < maxIconBytes-appicon.MaxBytes {
			t.Errorf("%d rows with %d icons of %d bytes", len(addresses), icons, total)
		}
		if slices.Contains(makers, "") {
			t.Error("a row has no maker")
		}
	}

	path := filepath.Join(t.TempDir(), "many.endstate")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	apps := strings.TrimSuffix(strings.Repeat(`{"id":"studio","refs":{"windows":"Example.Studio"}},`, rows), ",")
	for name, data := range map[string]string{
		"manifest.jsonc":       `{"version":1,"name":"many","apps":[` + apps + `]}`,
		"app-looks/index.json": `{"apps":{"studio":{"maker":"Example","icon":"1.png"}}}`,
		"app-looks/1.png":      icon.String(),
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	writeTargetCatalogue(t)
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, fakeHostPackages{manager: distro.DNF})

	for name, flags := range map[string]PlanFlags{
		"plan":                       {Target: "windows"},
		"plan of what stays out too": {Target: "windows", Only: "studio", ShowLeftOut: true},
	} {
		t.Run(name, func(t *testing.T) {
			flags.Manifest, flags.Icons = path, true
			var addresses, makers []string
			for _, row := range runTargetPlan(t, flags).Actions {
				addresses, makers = append(addresses, row.Icon), append(makers, row.Maker)
			}
			check(t, addresses, makers)
		})
	}
	t.Run("inspection", func(t *testing.T) {
		result := ProfileInspectResult{Apps: make([]ProfileInspectApp, rows)}
		for i := range result.Apps {
			result.Apps[i].ManifestAppID = "studio"
		}
		result.showLooks(path, true)
		var addresses, makers []string
		for _, row := range result.Apps {
			addresses, makers = append(addresses, row.Icon), append(makers, row.Maker)
		}
		check(t, addresses, makers)
	})
	t.Run("capture", func(t *testing.T) {
		withIcons(t, func(string) ([]byte, error) { return icon.Bytes(), nil })
		studio := capturedApp{ID: "studio", Installed: true, entries: []arp.Entry{{Publisher: "Example", DisplayIcon: "studio.exe"}}}
		show, _ := captureLooks(CaptureFlags{Icons: true}, []capturedApp{studio})
		var addresses, makers []string
		for range rows {
			row := show("studio")
			addresses, makers = append(addresses, row.Icon), append(makers, row.Maker)
		}
		check(t, addresses, makers)
	})
}

// An answer shows no maker that the save would not hold.
func TestAMakerThatNoScreenCanShowIsLeftOut(t *testing.T) {
	withIcons(t, textIcon)
	lookWindows(t)
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{
			{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: " Vendor\x1b[2J", DisplayVersion: "2.4"},
			{Key: "Studio_is1", DisplayName: "Studio", Publisher: strings.Repeat("x", 300), DisplayVersion: "7.2"},
			{Key: "Notes_is1", DisplayName: "Notes", Publisher: " Example ", DisplayVersion: "1"},
		}
	}
	path, result := seenCapture(t, CaptureFlags{Icons: true})
	for id, want := range map[string]string{"vendor-player": "2.4//", "studio_is1": "7.2//", "notes_is1": "1/Example/"} {
		if got := looks(t, result)[id]; got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	wantSaved(t, path, result, map[string]string{"notes_is1": "Example/"})
	makers := map[string]bool{}
	for _, app := range scan(t, ScanFlags{}).Apps {
		makers[app.Maker] = true
	}
	if !maps.Equal(makers, map[string]bool{"": true, "Example": true}) {
		t.Errorf("the scan shows the makers %q", slices.Collect(maps.Keys(makers)))
	}
}

// The maker of a Flatpak app comes from a file of the app, so it can be any text too.
func TestAMakerOfAFlatpakAppIsOnlyPrintableText(t *testing.T) {
	withIcons(t, textIcon)
	lookLinux(t)
	for text, want := range map[string]string{" Example ": "Example", "Vendor\x1b[2J": "", strings.Repeat("x", 300): ""} {
		flatpakMakerFn = func(string) (string, error) { return text, nil }
		path, result := linuxSeenCapture(t, CaptureFlags{Icons: true})
		if got := looks(t, result)["Notes"]; got != "3.1/"+want+"/org.example.Notes" {
			t.Errorf("%.20q: the answer has %q", text, got)
		}
		if got := saved(t, path, result)["Notes"]; got != want+"/org.example.Notes" {
			t.Errorf("%.20q: the save has %q", text, got)
		}
		for _, app := range scan(t, ScanFlags{}).Apps {
			if app.Maker != "" && app.Maker != want {
				t.Errorf("%.20q: the scan has %q", text, app.Maker)
			}
		}
	}
}

// A person keeps a file whose icon is damaged: only the icon is lost.
func TestADamagedIconIsNoReasonToRefuseAFile(t *testing.T) {
	c := newSavesComputer(t, "windows")
	path := c.file("one", 0, saveContent{ReadSources: allOfWindows, Apps: []manifest.App{wingetApp("Go", "go", "1")}}, nil)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(out)
	for _, file := range archive.File {
		if err := w.Copy(file); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := w.CreateRaw(&zip.FileHeader{Name: "app-looks/1.png", CRC32: 7, CompressedSize64: 3, UncompressedSize64: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("bad")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if kept := c.keep(path); kept.Status != "saved" {
		t.Errorf("%+v", kept)
	}
}

// The time for icons is for an answer. On a slow computer, a new save still has every icon that the
// save before it had.
func TestNoLimitOfTimeTakesAnIconFromASave(t *testing.T) {
	withIcons(t, textIcon)
	limit := bundle.MaxIconTime
	t.Cleanup(func() { bundle.MaxIconTime = limit })

	lookWindows(t)
	first, _ := seenCapture(t, CaptureFlags{})
	bundle.MaxIconTime = 0
	withIcons(t, func(string) ([]byte, error) { return nil, errors.New("no time") }) // a busy save reads on after its time
	readARPInventoryFn = func() []arp.Entry {                                        // Studio is gone, and the new icon of Player is not read
		return []arp.Entry{{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "2.5", DisplayIcon: "new.exe"}}
	}
	again, result := seenCapture(t, CaptureFlags{Update: true, Manifest: captureOutputPathForTest(first)})
	bundle.MaxIconTime = limit
	withIcons(t, textIcon)
	wantSaved(t, again, result, map[string]string{"vendor-player": "Vendor/player.exe", "studio_is1": "Example/studio.exe"})

	paint, chess := winApp("winget", "Paint", "3.1"), winApp("chocolatey", "Chess", "7")
	c := newPC(t, paint, chess)
	c.byHand(nil)
	bundle.MaxIconTime = 0
	c.fails["chocolatey"] = context.DeadlineExceeded
	c.apps = []*pcApp{paint}
	c.byHand(nil)
	bundle.MaxIconTime = limit
	icons := map[string]bool{}
	for _, app := range c.newest().Apps {
		if icon := bundle.ReadLooks(c.list().Newest.File, []string{app.ID}, true)[app.ID].Icon; icon != nil {
			icons[iconText(t, icon)] = true
		}
	}
	if !icons[chess.key+".exe"] {
		t.Errorf("the kept save has the icons %v, and not the one of the app that nobody asked about", icons)
	}
}

// A small save can repeat one app with a long maker in any number of rows, and each JSON row can
// write a character of it with six. So all makers of an answer have a limit, like the icons.
func TestTheMakersOfAnAnswerHaveOneLimitForAllRows(t *testing.T) {
	const rows = 5000
	maker := strings.Repeat("<", 256)
	check := func(t *testing.T, makers []string) {
		t.Helper()
		full := maxMakerBytes / len(maker)
		if len(makers) != rows || full >= rows {
			t.Fatalf("%d rows, and the limit is at %d", len(makers), full)
		}
		for i, got := range makers {
			if want := strings.Repeat(maker, min(1, max(0, full-i))); got != want {
				t.Fatalf("row %d has a maker of %d bytes, want %d", i, len(got), len(want))
			}
		}
	}
	path := filepath.Join(t.TempDir(), "manifest.jsonc")
	if err := os.Mkdir(filepath.Join(filepath.Dir(path), "app-looks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "app-looks", "index.json"), []byte(`{"apps":{"studio":{"maker":"`+maker+`"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, icons := range []bool{true, false} {
		plan, inspection := PlanResult{Actions: make([]planner.PlanAction, rows)}, ProfileInspectResult{Apps: make([]ProfileInspectApp, rows)}
		studio := capturedApp{ID: "studio", Installed: true, entries: []arp.Entry{{Publisher: maker}}}
		show, saved := captureLooks(CaptureFlags{Icons: icons}, []capturedApp{studio})
		if saved["studio"].Maker != maker {
			t.Error("the save does not have the maker")
		}
		for i := range rows {
			plan.Actions[i].ID, inspection.Apps[i].ManifestAppID = "studio", "studio"
		}
		plan.showLooks(PlanFlags{Manifest: path, Icons: icons})
		inspection.showLooks(path, icons)
		var ofPlan, ofInspection, ofCapture []string
		for i := range rows {
			ofPlan, ofInspection, ofCapture = append(ofPlan, plan.Actions[i].Maker), append(ofInspection, inspection.Apps[i].Maker), append(ofCapture, show("studio").Maker)
		}
		for name, makers := range map[string][]string{"plan": ofPlan, "inspection": ofInspection, "capture": ofCapture} {
			t.Run(fmt.Sprintf("%s, icons %t", name, icons), func(t *testing.T) { check(t, makers) })
		}
	}
	t.Run("scan", func(t *testing.T) {
		recordWindows(t, nil)
		readARPInventoryFn = func() []arp.Entry {
			entries := make([]arp.Entry, rows)
			for i := range entries {
				name := fmt.Sprintf("App %04d", i)
				entries[i] = arp.Entry{Key: name, DisplayName: name, Publisher: maker, DisplayVersion: "1.0"}
			}
			return entries
		}
		total := 0
		for _, app := range scan(t, ScanFlags{}).Apps {
			total += len(app.Maker)
		}
		if total != maxMakerBytes {
			t.Errorf("the makers have %d bytes, want %d", total, maxMakerBytes)
		}
	})
}

// A save of an earlier engine holds no looks, but the app is here.
func TestAPreviewShowsTheLookOfAnInstalledApp(t *testing.T) {
	withIcons(t, textIcon)
	inventory := []arp.Entry{
		{Key: "Other", Publisher: "Other", DisplayIcon: "other.exe"},
		{Key: "Studio_is1", Publisher: "Example", DisplayIcon: "studio.exe"},
	}
	app := manifest.App{Fingerprint: &manifest.InstallFingerprint{Key: "studio_is1", Publisher: "Example"}}
	r := &ApplyResult{Actions: []ApplyAction{
		{ID: "studio", Listed: listedEntry(app, inventory)},
		{ID: "unknown", Listed: listedEntry(manifest.App{}, inventory)},
	}}
	r.showLooks(ApplyFlags{Manifest: filepath.Join(t.TempDir(), "none.jsonc"), Icons: true})
	if row := r.Actions[0]; row.Maker != "Example" || addressText(t, row.Icon) != "studio.exe" {
		t.Errorf("the installed app shows %q, %q", row.Maker, addressText(t, row.Icon))
	}
	if row := r.Actions[1]; row.Maker != "" || row.Icon != "" {
		t.Errorf("an app without an entry shows %+v", row)
	}
}

// besideTheSettings runs a function when a capture begins to stage the settings.
func besideTheSettings(t *testing.T, staging func(*bundle.CaptureBundleRequest) error) {
	t.Helper()
	create := createCaptureBundleFn
	t.Cleanup(func() { createCaptureBundleFn = create })
	createCaptureBundleFn = func(request bundle.CaptureBundleRequest) (*bundle.CaptureBundleResult, error) {
		if err := staging(&request); err != nil {
			return nil, err
		}
		return create(request)
	}
}

// Only the end of a save needs the looks, so the settings do not wait for a slow icon. The save and the answer
// have it all the same.
func TestTheSettingsAreSavedWhileTheIconsAreRead(t *testing.T) {
	for system, put := range map[string]func(*testing.T){
		"windows": func(t *testing.T) {
			lookWindows(t)
			answer := enumerateWingetSourceFn
			enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
				packages, err := answer(winget, source)
				if source == "msstore" {
					packages[0].StorePackage = "Example.Notes_1"
				}
				return packages, err
			}
		},
		"linux": lookLinux,
	} {
		t.Run(system, func(t *testing.T) {
			put(t)
			staging := make(chan struct{})
			besideTheSettings(t, func(*bundle.CaptureBundleRequest) error { close(staging); return nil })
			slow := func(name string) ([]byte, error) {
				waitFor(t, "the settings", staging)
				return textIcon(name)
			}
			store := storeIconFn
			t.Cleanup(func() { storeIconFn = store })
			storeIconFn = slow
			id, want := "9nblggh4nns1", "/Example.Notes_1"
			if system == "linux" {
				withIcons(t, slow)
				id, want = "firefox", "Maker of org.mozilla.firefox/org.mozilla.firefox"
			}
			path, result := seenCapture(t, CaptureFlags{Icons: true})
			if got := saved(t, path, result)[id]; got != want {
				t.Errorf("the save holds %q, want %q", got, want)
			}
			if got := looks(t, result)[id]; !strings.HasSuffix(got, "/"+want) {
				t.Errorf("the answer has %q, want %q", got, want)
			}
		})
	}
}

// What still runs after a failed save can write into the next one. In the bubble a sleep ends only when
// everything else waits, so the first icon is there only after the save has come to its end.
func TestAFailedSaveReadsNoMoreIcons(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lookLinux(t)
		var asked atomic.Int32
		reads, failed := make(chan struct{}), make(chan struct{})
		first := sync.OnceFunc(func() { close(reads) })
		withIcons(t, func(name string) ([]byte, error) {
			asked.Add(1)
			first()
			waitFor(t, "the error", failed)
			time.Sleep(100 * time.Millisecond)
			return textIcon(name)
		})
		besideTheSettings(t, func(*bundle.CaptureBundleRequest) error {
			waitFor(t, "an icon", reads)
			close(failed)
			return errors.New("the disk is full")
		})
		out := filepath.Join(t.TempDir(), "saved.jsonc")
		emptyCatalog(func() {
			if _, failure := RunCapture(CaptureFlags{Out: out}); failure == nil {
				t.Error("the capture did not fail")
			}
		})
		atEnd := asked.Load()
		time.Sleep(300 * time.Millisecond)
		if got := asked.Load(); atEnd != 1 || got != 1 {
			t.Errorf("%d icons were read until the error and %d in all, want the one that it was reading", atEnd, got)
		}
		if left, _ := os.ReadDir(filepath.Dir(out)); len(left) != 0 {
			t.Errorf("the failed save left %v", left)
		}
	})
}
