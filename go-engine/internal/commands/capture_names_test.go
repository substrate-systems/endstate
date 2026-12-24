// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

func TestTheNamesOfEachApp(t *testing.T) {
	check := func(t *testing.T, all *CaptureResult, want ...string) {
		t.Helper()
		var got []string
		for _, row := range all.AppsIncluded {
			if row.Names == nil {
				t.Errorf("%s has no list of names", row.ExcludeID)
			}
			got = append(got, row.ExcludeID+" = "+strings.Join(row.Names, " "))
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	t.Run("windows", func(t *testing.T) {
		seenWindows(t)
		list := func(ref, source, entry string) driver.InstalledPackage {
			return driver.InstalledPackage{Ref: ref, DisplayName: ref, Version: "1.0", Source: source, InventoryRelationshipKnown: true, InventoryLocalIdentifiers: []string{entry}}
		}
		withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
			"winget":     {packages: []driver.InstalledPackage{list("Vendor.Player", "winget", "player"), list("Vendor.Above", "winget", "shared"), list("9NBLGGH4NNS1", "msstore", "none")}},
			"chocolatey": {packages: []driver.InstalledPackage{list("below", "", "shared")}},
		}, nil)
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{
				{Key: "Tool, 50%", DisplayName: "Example Tool", Publisher: "Example", DisplayVersion: "7.2"},
				{Key: "{Player}", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "1.0"},
				{Key: "Shared", LocalIdentifier: "shared", DisplayName: "Shared", Publisher: "Vendor", DisplayVersion: "1.0"},
			}
		}
		_, all := seenCapture(t, CaptureFlags{})
		check(t, all, "chocolatey:below = chocolatey:below", // two apps have this entry
			"msstore:9NBLGGH4NNS1 = msstore:9NBLGGH4NNS1",
			"uninstall_list:Tool%2C 50%25 = uninstall_list:Tool%2C 50%25",
			"winget:Vendor.Above = winget:Vendor.Above",
			"winget:Vendor.Player = uninstall_list:{Player} winget:Vendor.Player")
		// The other app of a name is left out, and the name still says nothing.
		_, rest := seenCapture(t, CaptureFlags{Exclude: "chocolatey:below"})
		for _, row := range rest.AppsIncluded {
			if row.ExcludeID == "winget:Vendor.Above" && !slices.Equal(row.Names, []string{"winget:Vendor.Above"}) {
				t.Errorf("without the other app the names are %q", row.Names)
			}
		}
	})
	t.Run("linux", func(t *testing.T) {
		apps := []capturedApp{
			{ID: "code", detectedID: "code", SeenSource: "flatpak", seenRef: "org.example.Code"},
			{ID: "suite", detectedID: "suite", SeenSource: "apt", seenRef: "example-suite:amd64"},
			{ID: "suite-draw", detectedID: "suite-draw", SeenSource: "apt", seenRef: "example-suite-draw"},
			{ID: "tool", detectedID: "tool", SeenSource: "nix"},
			{ID: "Calculator", detectedID: "Calculator", SeenSource: "flatpak", Refs: map[string]string{"linux": "org.example.Calculator"}},
		}
		goos := captureGOOSFn
		t.Cleanup(func() { captureGOOSFn = goos })
		captureGOOSFn = func() string { return "linux" }
		seen := func(source, ref string) discovery.Evidence { return discovery.Evidence{Source: source, Ref: ref} }
		got := exactNames(apps, &discovery.Result{NativeInventory: map[string][]string{string(distro.APT): {}}, Resolved: []discovery.ResolvedIntent{
			{ID: "code", Evidence: []discovery.Evidence{seen("flatpak", "org.example.Code"), seen("debian", "example-code"), seen("desktop", "code.desktop")}},
			{ID: "suite", Evidence: []discovery.Evidence{seen("debian", "example-suite:amd64"), seen("debian", "example-suite-common")}},
			{ID: "suite-draw", Evidence: []discovery.Evidence{seen("debian", "example-suite-draw"), seen("debian", "example-suite-common")}},
			{ID: "tool", Evidence: []discovery.Evidence{seen((discovery.RealizerInventoryAdapter{}).ID(), "x#tool"), seen((discovery.NixUserProfileAdapter{}).ID(), "tool")}},
		}})
		want := map[string][]string{
			"code":       {"apt:example-code", "flatpak:org.example.Code", "other:code"},
			"suite":      {"apt:example-suite:amd64", "other:suite"},
			"suite-draw": {"apt:example-suite-draw", "other:suite-draw"},
			"tool":       {"nix:tool", "nix_user:tool", "other:tool"},
			// Its ID is only a label. It moves to another package when the list changes.
			"Calculator": {"flatpak:org.example.Calculator"},
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("got\n%v\nwant\n%v", got, want)
		}
	})
	t.Run("a file for others", func(t *testing.T) {
		recordLinux(t)
		_, all := linuxSeenCapture(t, CaptureFlags{})
		_, share := linuxSeenCapture(t, CaptureFlags{Share: true, Only: all.AppsIncluded[0].ManifestID})
		if got, want := share.AppsIncluded[0].Names, all.AppsIncluded[0].Names; len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("the names are %q, want %q", got, want)
		}
	})
}

// The answer to a look says of each app which preferences of the others stay with it. That is
// what --exclude does with each app of the computer, on each system. A distribution package can
// keep a preference too, and the file says which one.
func TestAnAppKeepsThePreferencesThatItSays(t *testing.T) {
	shipped := shippedPrograms(t)
	for _, goos := range []string{"windows", "linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			// A small catalogue reads fast: a program that has two packages, and one that has not.
			var programs []aProgram
			for _, two := range []bool{true, false} {
				for i, p := range slices.DeleteFunc(slices.Clone(shipped), func(p aProgram) bool { return len(p.named[goos+" winget"]) > 1 != two }) {
					if i < 14 {
						programs = append(programs, p)
					}
				}
			}
			put, capture := computerWith(t, goos, programs)
			stays := func(c CaptureApp, preference string) bool {
				module, id, _ := strings.Cut(preference, "/")
				return slices.Contains(c.KeepsSettingIDs[module], id)
			}
			kept, left := 0, 0
			for i := 1; i < len(programs); i += 2 {
				copies := append(programs[i].copiesOf(goos, i), programs[i-1].copiesOf(goos, i-1)...)
				for _, ref := range programs[i].named[goos+" winget"][min(1, len(programs[i].named[goos+" winget"])):] {
					copies = append(copies, aCopy{"winget", ref, programs[i].name})
				}
				if i%4 == 1 { // a distribution package would keep the preferences of each
					copies = slices.DeleteFunc(copies, func(c aCopy) bool { return c.from == "dnf" })
				}
				put(copies)
				all, err := capture(CaptureFlags{})
				if err != nil {
					t.Fatalf("%s: %+v", programs[i].id, err)
				}
				for _, out := range all.Answer.AppsIncluded {
					if len(out.SettingIDsByModule) == 0 {
						continue
					}
					rest, err := capture(CaptureFlags{Exclude: out.ExcludeID})
					if err != nil {
						t.Fatalf("without %s: %+v", out.ExcludeID, err)
					}
					for module, ids := range out.SettingIDsByModule {
						for _, id := range ids {
							preference, with := module+"/"+id, "" // the app that has it now
							for _, row := range rest.Preferences {
								if app, ok := strings.CutSuffix(row, ": "+preference); ok {
									with = app
								}
							}
							var says []string
							for _, app := range all.Answer.AppsIncluded {
								if app.ExcludeID != out.ExcludeID && stays(app, preference) {
									says = append(says, app.ManifestID)
								}
							}
							isApp := slices.ContainsFunc(all.Answer.AppsIncluded, func(a CaptureApp) bool { return a.ManifestID == with })
							if (isApp || len(says) != 0) && !slices.Contains(says, with) {
								t.Errorf("without %s, %s is with %q, and the look named %q", out.ExcludeID, preference, with, says)
							}
							if with == "" {
								left++
							} else if isApp {
								kept++
							}
						}
					}
				}
			}
			t.Logf("%d preferences stayed with an app, %d left", kept, left)
			if left == 0 || goos == "windows" && kept == 0 {
				t.Error("this proves nothing")
			}
		})
	}
}
