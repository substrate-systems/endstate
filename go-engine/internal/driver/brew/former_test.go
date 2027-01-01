// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// renamed is a Homebrew with two casks that got a new name after their install, and one that it cannot read when worn.
func renamed(t *testing.T, worn bool) (*fakebrew.Homebrew, *BrewDriver) {
	t.Helper()
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{
		{Name: "notes-desktop", Version: "1.0", Cask: true, Former: "notes"},
		{Name: "example/tools/viewer", Version: "3.4", Cask: true, Former: "Looker"},
		{Name: "example-worn", Version: "2.0", Cask: true, Unreadable: worn},
	}}
	if err := homebrew.MakeCaskroom(t.TempDir()); err != nil {
		t.Skipf("no links here: %v", err)
	}
	return homebrew, &BrewDriver{ExecCommand: homebrew.Command}
}

func refsOf(packages []driver.InstalledPackage) (refs []string) {
	for _, one := range packages {
		refs = append(refs, one.Ref)
	}
	return refs
}

func TestAFormerNameIsTheRenamedCask(t *testing.T) {
	for _, worn := range []bool{false, true} {
		homebrew, d := renamed(t, worn)
		for ref, version := range map[string]string{
			"cask:notes": "1.0", "cask:homebrew/cask/notes": "1.0", "cask:notes-desktop": "1.0", "cask:example/tools/notes": "",
			"cask:looker": "3.4", "cask:example/tools/looker": "3.4", "cask:homebrew/cask/looker": "",
		} {
			for _, refs := range [][]string{{ref}, {ref, "cask:example/tools/viewer"}} {
				got, err := d.DetectBatch(refs)
				if one := got[ref]; err != nil || one.Installed != (version != "") || one.Version != version {
					t.Errorf("worn %v, %s of %d: %+v, %v, want version %q", worn, ref, len(refs), one, err, version)
				}
			}
			if is, _, err := d.Detect(ref); err != nil || is != (version != "") {
				t.Errorf("worn %v, %s alone: %v, %v", worn, ref, is, err)
			}
		}
		packages, err := d.EnumerateInstalled()
		if want := []string{"cask:example-worn", "cask:notes-desktop", "cask:example/tools/viewer"}; err != nil || !slices.Equal(refsOf(packages), want) {
			t.Errorf("worn %v: a capture has %+v, %v, want %q", worn, packages, err, want)
		}
		updates, err := d.ListUpdates(context.Background())
		notChecked := 1 // the one of another tap
		if worn {
			notChecked++
		}
		if len(updates.Updates) > 0 || len(updates.NotChecked) != notChecked || err != nil {
			t.Errorf("worn %v: the updates are %+v, %v", worn, updates, err)
		}

		if result, err := d.Uninstall("cask:example/tools/notes"); err != nil || result.Status != driver.StatusLeft || len(homebrew.Has) != 3 {
			t.Errorf("worn %v: an undo of the cask of another tap: %+v, %v", worn, result, err)
		}
		homebrew.Calls()
		for ref, uninstall := range map[string]string{"cask:notes": "uninstall --cask notes-desktop", "cask:example/tools/looker": "uninstall --cask example/tools/viewer"} {
			result, err := d.Uninstall(ref)
			if err != nil || result.Status != driver.StatusUninstalled || !slices.Contains(homebrew.Calls(), uninstall) {
				t.Errorf("worn %v: an undo of %s: %+v, %v, want %q", worn, ref, result, err, uninstall)
			}
		}
	}
}

// Only a link to another cask of the folder is a former name. One that leads to nothing is no cask, and `brew cleanup`
// removes it. Everything else is a cask whose tap nobody knows.
func TestAnotherLinkIsNoFormerName(t *testing.T) {
	elsewhere := filepath.Join(t.TempDir(), "notes-desktop") // the name of a cask, in another folder
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, link := range map[string]func(folder string) string{
		"to a folder elsewhere":     func(string) string { return elsewhere },
		"to nothing":                func(folder string) string { return filepath.Join(folder, "gone") },
		"to itself":                 func(folder string) string { return filepath.Join(folder, "notes") },
		"into the folder of a cask": func(folder string) string { return filepath.Join(folder, "notes-desktop", "1.0") },
		"without a folder of casks": nil,
	} {
		t.Run(name, func(t *testing.T) {
			homebrew, d := renamed(t, false)
			if link == nil {
				homebrew.Caskroom = ""
			} else {
				at := filepath.Join(homebrew.Caskroom, "notes")
				if err := os.MkdirAll(filepath.Join(homebrew.Caskroom, "notes-desktop", "1.0"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(at); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(link(homebrew.Caskroom), at); err != nil {
					t.Fatal(err)
				}
			}
			packages, err := d.EnumerateInstalled()
			at := slices.Index(refsOf(packages), "cask:notes")
			want, there := driver.StatusLeft, at >= 0 && packages[at].TapUnknown
			if name == "to nothing" || name == "to itself" {
				want, there = driver.StatusAbsent, at < 0
			}
			homebrew.Unknown = []string{"notes"}
			if err != nil || !there {
				t.Errorf("a capture has %+v, %v", packages, err)
			}
			if is, _, err := d.Detect("cask:notes"); err != nil || is != (want == driver.StatusLeft) {
				t.Errorf("a look: %v, %v", is, err)
			}
			if result, err := d.Uninstall("cask:notes"); err != nil || result.Status != want || len(homebrew.Has) != 3 {
				t.Errorf("an undo: %+v, %v", result, err)
			}
		})
	}
}

// A cask can get a new name twice. The first link then leads to the second one.
func TestALinkToALinkIsAFormerName(t *testing.T) {
	homebrew, d := renamed(t, false)
	homebrew.Has[1].Former = "older"
	if err := os.Remove(filepath.Join(homebrew.Caskroom, "Looker")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(homebrew.Caskroom, "notes"), filepath.Join(homebrew.Caskroom, "older")); err != nil {
		t.Fatal(err)
	}
	if got, err := d.DetectBatch([]string{"cask:older"}); err != nil || got["cask:older"].Version != "1.0" {
		t.Errorf("%+v, %v", got, err)
	}
	if packages, err := d.EnumerateInstalled(); err != nil || len(packages) != 3 {
		t.Errorf("a capture has %+v, %v", packages, err)
	}
}

// Homebrew names the tap of a cask of a tap that is not trusted, but then no version of any cask.
func TestACaskOfATapThatIsNotTrustedHidesNoOther(t *testing.T) {
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{
		{Name: "example-notes", Version: "1.0", Cask: true}, {Name: "example/tools/viewer", Version: "3.4", Cask: true, Untrusted: true}}}
	d := &BrewDriver{ExecCommand: homebrew.Command}
	refs := []string{"cask:example-notes", "cask:example/tools/viewer"}
	got, err := d.DetectBatch(refs)
	for _, ref := range refs {
		if one := got[ref]; err != nil || !one.Installed || one.Version != "" {
			t.Errorf("%s: %+v, %v", ref, one, err)
		}
	}
	if packages, err := d.EnumerateInstalled(); err != nil || !slices.Equal(refsOf(packages), refs) {
		t.Errorf("a capture has %+v, %v", packages, err)
	}
	if slices.ContainsFunc(homebrew.Calls(), func(call string) bool { return strings.Contains(call, "--caskroom") }) {
		t.Error("the folder of the casks is asked for, and each cask has its name")
	}
	if result, err := d.Uninstall(refs[0]); err != nil || result.Status != driver.StatusUninstalled {
		t.Errorf("an undo: %+v, %v", result, err)
	}
}
