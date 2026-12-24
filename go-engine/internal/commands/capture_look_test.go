// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// looks gives, by the ID in the save, the version, the maker and whether there is an icon.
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
		rows[app.ManifestID] = app.Version + "/" + app.Maker + "/"
		if app.Icon != "" {
			icon, err := base64.StdEncoding.DecodeString(app.Icon[len("data:image/png;base64,"):])
			if err != nil {
				t.Fatal(err)
			}
			rows[app.ManifestID] += string(icon)
		}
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
	asked := withIcons(t, func(name string) ([]byte, error) { return []byte(name), nil })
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
		all["vendor-player"], all["studio_is1"] = "2.4//", "//"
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
		_, result := seenCapture(t, CaptureFlags{Only: "vendor-player"})
		wantLooks(t, result, map[string]string{"vendor-player": "2.4/Vendor/"})
		if len(*asked) > 0 {
			t.Errorf("asked for %q", *asked)
		}
	})
}

// A validation run has apps of its own, so it does not open the icons of this computer.
func TestAValidationRunReadsNoIcons(t *testing.T) {
	original := currentValidationMode
	t.Cleanup(func() { currentValidationMode = original })
	asked := withIcons(t, func(name string) ([]byte, error) { return []byte(name), nil })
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
	asked := withIcons(t, func(name string) ([]byte, error) { return []byte(name), nil })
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
