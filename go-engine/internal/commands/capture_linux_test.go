// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

func withLinuxCapture(t *testing.T, flatpakApps []driver.InstalledPackage, host hostPackages) {
	t.Helper()
	origGOOS := captureGOOSFn
	captureGOOSFn = func() string { return "linux" }
	t.Cleanup(func() { captureGOOSFn = origGOOS })
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewEnumerator{apps: flatpakApps}, nil }, host)
}

// Without Nix, capture still writes the Flatpak apps and the distribution
// inventory, keeps distribution packages out of apps, and says Nix was missing.
func TestRunCapture_Linux_UnionsSourcesWhenNixIsAbsent(t *testing.T) {
	out := filepath.Join(t.TempDir(), "linux.jsonc")
	withLinuxCapture(t,
		[]driver.InstalledPackage{{Ref: "org.mozilla.firefox", DisplayName: "Firefox", Version: "120.0"}},
		fakeHostPackages{manager: distro.DNF, manual: []string{"git", "htop"}})
	fr := &fakeRealizer{currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "spawn"}}

	raw, eerr := runCaptureRealizer(CaptureFlags{Out: out}, fr, noopEmitter())
	if eerr != nil {
		t.Fatalf("capture must proceed without Nix: %+v", eerr)
	}
	warned := false
	for _, w := range raw.(*CaptureResult).Warnings {
		warned = warned || (w.Code == WarningCaptureSourceUnavailable && w.Driver == "nix")
	}
	if !warned {
		t.Errorf("expected a nix %s warning, got %+v", WarningCaptureSourceUnavailable, raw.(*CaptureResult).Warnings)
	}

	var mf manifest.Manifest
	if err := json.Unmarshal(manifest.StripJsoncComments(readCaptureManifestBytes(t, out)), &mf); err != nil {
		t.Fatal(err)
	}
	if len(mf.Apps) != 1 || mf.Apps[0].Driver != "flatpak" || mf.Apps[0].Refs["linux"] != "org.mozilla.firefox" {
		t.Errorf("apps = %+v, want only the Flatpak app with refs.linux", mf.Apps)
	}
	if got := mf.SourceInventory["dnf"]; len(got) != 2 || got[0] != "git" || got[1] != "htop" {
		t.Errorf("sourceInventory = %+v, want dnf: [git htop]", mf.SourceInventory)
	}
}

// An installed Nix that fails is still fatal on Linux: writing a manifest
// without its set could later prune the managed profile.
func TestRunCapture_Linux_InstalledNixFailureIsFatal(t *testing.T) {
	out := filepath.Join(t.TempDir(), "linux.jsonc")
	withLinuxCapture(t, nil, fakeHostPackages{manager: distro.APT})
	fr := &fakeRealizer{currentErr: &realizer.Error{Code: envelope.ErrRealizerUnavailable, Subcode: "daemon"}}

	if _, eerr := runCaptureRealizer(CaptureFlags{Out: out}, fr, noopEmitter()); eerr == nil || eerr.Code != envelope.ErrRealizerUnavailable {
		t.Fatalf("error = %+v, want REALIZER_UNAVAILABLE", eerr)
	}
}

// A narrowed capture --update reads no distribution packages, so it must keep
// the manifest's inventory rather than write the update without it.
func TestRunCapture_Linux_UpdateKeepsUnreadInventory(t *testing.T) {
	for name, flags := range map[string]CaptureFlags{
		"only":        {Only: "hello"},
		"drivers nix": {Drivers: []string{"nix"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "linux.jsonc")
			if err := os.WriteFile(path, []byte(`{"version": 1, "name": "linux",
  "apps": [{"id": "hello", "refs": {"linux": "hello"}}],
  "sourceInventory": {"dnf": ["git", "htop"]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			withLinuxCapture(t, nil, fakeHostPackages{manager: distro.DNF, manual: []string{"vim"}})
			fr := &fakeRealizer{currentSet: realizer.Set{Elements: map[string]realizer.Element{"hello": {Name: "hello"}}}}
			flags.Update, flags.Manifest, flags.Out = true, path, path

			if _, eerr := runCaptureRealizer(flags, fr, noopEmitter()); eerr != nil {
				t.Fatalf("capture --update: %+v", eerr)
			}
			var mf manifest.Manifest
			if err := json.Unmarshal(manifest.StripJsoncComments(readCaptureManifestBytes(t, path)), &mf); err != nil {
				t.Fatal(err)
			}
			if got := mf.SourceInventory["dnf"]; len(got) != 2 || got[0] != "git" || got[1] != "htop" {
				t.Errorf("sourceInventory = %+v, want the existing dnf: [git htop]", mf.SourceInventory)
			}
		})
	}
}
