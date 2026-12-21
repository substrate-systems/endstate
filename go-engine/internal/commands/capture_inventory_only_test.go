// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// A fresh distribution (a WSL distro, a new Ubuntu install) holds only
// distribution packages, and the catalogue resolves none of them to an
// application. The capture must still write them as sourceInventory, so a move
// to another Linux host can install each package through a catalogue
// equivalent. Without the inventory the move has nothing to start from.
func TestRunCaptureLinux_DistributionPackagesAloneAreWritten(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	// ruby-full and fd-find have a catalogue equivalent; made-up-package has none.
	inventory := []string{"fd-find", "made-up-package", "ruby-full"}

	for _, mode := range []string{"bundle", "sanitize"} {
		t.Run(mode, func(t *testing.T) {
			// The bundle writer stamps runtime.GOOS into the bundle, and planning it
			// rejects a bundle whose OS differs from the manifest's captureOS. A real
			// Linux capture always runs on Linux, so only Linux can run this case.
			if mode == "bundle" && runtime.GOOS != "linux" {
				t.Skip("the bundle records the OS that ran the capture, which must be Linux")
			}
			t.Setenv("HOME", t.TempDir())
			t.Setenv("ENDSTATE_ROOT", repo)
			oldRoot, oldGOOS, oldRealizer, oldDiscovery := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn
			t.Cleanup(func() {
				resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn = oldRoot, oldGOOS, oldRealizer, oldDiscovery
			})
			resolveRepoRootFn = func() string { return repo }
			captureGOOSFn = func() string { return "linux" }
			newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
			discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
				unresolved := make([]discovery.UnresolvedItem, 0, len(inventory))
				for _, name := range inventory {
					unresolved = append(unresolved, discovery.UnresolvedItem{
						ID: "debian:" + name, DisplayName: name, Reason: "mapping_missing",
						Message: "No reviewed portable package mapping exists for this installed application.",
					})
				}
				return discovery.Result{
					SchemaVersion: discovery.SchemaVersion,
					Sources:       []discovery.SourceStatus{{ID: "debian-explicit", State: discovery.SourceSucceeded}},
					Unresolved:    unresolved,
					Counts:        discovery.Counts{Discovered: len(inventory), Unresolved: len(inventory), Ignored: 40},
					NativeInventory: map[string][]string{
						"apt": append([]string(nil), inventory...),
					},
					NativeSections: map[string]map[string]string{"apt": {"fd-find": "utils"}},
				}, nil
			}

			out := filepath.Join(t.TempDir(), "distro.endstate")
			flags := CaptureFlags{Out: out}
			if mode == "sanitize" {
				out = filepath.Join(t.TempDir(), "distro.jsonc")
				flags = CaptureFlags{Out: out, Sanitize: true}
			}
			withFakeGenerations(nil, nil, func() {
				emptyCatalog(func() {
					raw, captureErr := RunCapture(flags)
					if captureErr != nil {
						t.Fatalf("a capture with only distribution packages must write them: %+v", captureErr)
					}
					// A capture with no apps must not read as empty: the result counts what it recorded.
					encoded, err := json.Marshal(raw)
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(string(encoded), `"sourceInventoryCounts":{"apt":3}`) {
						t.Errorf("capture result = %s, want sourceInventoryCounts {\"apt\":3}", encoded)
					}
				})
			})

			var written struct {
				Apps            []json.RawMessage            `json:"apps"`
				SourceInventory map[string][]string          `json:"sourceInventory"`
				Sections        map[string]map[string]string `json:"sourceInventorySections"`
				AdditiveOnly    bool                         `json:"additiveOnly"`
			}
			if err := json.Unmarshal(readCaptureManifestBytes(t, out), &written); err != nil {
				t.Fatal(err)
			}
			if len(written.Apps) != 0 || !written.AdditiveOnly || strings.Join(written.SourceInventory["apt"], ",") != strings.Join(inventory, ",") {
				t.Fatalf("manifest = %+v, want no apps, additiveOnly and the apt inventory %v", written, inventory)
			}
			if got := written.Sections["apt"]; len(got) != 1 || got["fd-find"] != "utils" {
				t.Errorf("sourceInventorySections = %v, want the section discovery recorded for fd-find", written.Sections)
			}

			// The chain the person cares about: plan the captured file on a Fedora
			// host. Each package with a catalogue equivalent gets an install, and
			// only the one without a mapping is reported unmapped.
			t.Setenv("ENDSTATE_ROOT", repo)
			placeOnHostOS(t, "linux")
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
				fakeHostPackages{manager: distro.DNF})
			fr := &fakeRealizer{}
			withRealizerOnly(fr, func() {
				raw, planErr := RunPlan(PlanFlags{Manifest: out})
				if planErr != nil {
					t.Fatalf("plan the captured inventory: %+v", planErr)
				}
				var planned []string
				for _, installable := range fr.lastPlanArgs {
					planned = append(planned, installable.ID)
				}
				sort.Strings(planned)
				if got := strings.Join(planned, ","); got != "fd,ruby" {
					t.Errorf("packages planned for install = %q, want fd,ruby", got)
				}
				var unmapped string
				for _, warning := range raw.(*PlanResult).Warnings {
					if warning.Code == WarningSourceInventoryUnmapped {
						unmapped = warning.Message
					}
				}
				if !strings.HasSuffix(unmapped, ": apt:made-up-package") || strings.Contains(unmapped, "fd-find") || strings.Contains(unmapped, "ruby-full") {
					t.Errorf("source_inventory_unmapped = %q, want only apt:made-up-package", unmapped)
				}
			})
		})
	}
}
