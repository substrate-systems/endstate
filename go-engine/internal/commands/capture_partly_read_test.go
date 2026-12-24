// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// withDiscovery changes what discovery answers in a test.
func withDiscovery(t *testing.T, change func(*discovery.Result) error) {
	t.Helper()
	answered := discoverLinuxFn
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
		result, err := answered(ctx, request, r)
		return result, errors.Join(err, change(&result))
	}
}

func emptyList(manager distro.Manager) discovery.SourceStatus {
	return discovery.SourceStatus{ID: discoveryID(string(manager)), State: discovery.SourceFailed, Diagnostic: &discovery.SourceDiagnostic{Code: "empty_list"}}
}

func discoveryID(word string) string {
	for id, of := range discoverySourceWords {
		if of == word {
			return id
		}
	}
	return ""
}

// A person can install the package manager of another distribution. Its list is empty, and that is no
// failure. The one of this distribution always has packages.
func TestAPackageManagerOfAnotherDistributionIsNoFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		host hostPackages
		want []string // the sources that failed
	}{
		"dpkg on Fedora": {fakeHostPackages{manager: distro.DNF}, nil},
		"dpkg on Debian": {fakeHostPackages{manager: distro.APT}, []string{"apt/" + discoveryID("apt")}},
		"nobody knows":   {unavailableHostPackages{}, []string{"apt/" + discoveryID("apt")}},
	} {
		t.Run(name, func(t *testing.T) {
			recordLinux(t)
			newHostPackagesFn = func() hostPackages { return tc.host }
			withDiscovery(t, func(result *discovery.Result) error {
				result.Sources = append(result.Sources, emptyList(distro.APT))
				return nil
			})
			_, answer := linuxSeenCapture(t, CaptureFlags{})
			if got := lost(answer); !slices.Equal(got, tc.want) {
				t.Errorf("the sources that failed are %q, want %q", got, tc.want)
			}
		})
	}
}

// Without any app, the answer says which sources failed, and not that the person has to install one.
func TestACaptureOfNothingNamesTheSourcesThatFailed(t *testing.T) {
	flatpak := discovery.SourceStatus{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceFailed, Diagnostic: &discovery.SourceDiagnostic{Code: "timed_out"}}
	for name, tc := range map[string]struct {
		change func(*discovery.Result) error
		want   []string
	}{
		"no other source": {func(result *discovery.Result) error {
			*result = discovery.Result{Sources: []discovery.SourceStatus{emptyList(distro.DNF), flatpak}}
			return errors.New("no trustworthy source")
		}, []string{"flatpak (timed_out)", "dnf (empty_list)"}},
		"another source answers": {func(result *discovery.Result) error {
			*result = discovery.Result{Sources: []discovery.SourceStatus{emptyList(distro.DNF), flatpak, {ID: discoveryID("nix_user"), State: discovery.SourceSucceeded}}}
			return nil
		}, []string{"flatpak (timed_out)", "dnf (empty_list)"}},
		"every source answers": {func(result *discovery.Result) error {
			*result = discovery.Result{Sources: []discovery.SourceStatus{{ID: discoveryID("nix_user"), State: discovery.SourceSucceeded}}}
			return nil
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			recordLinux(t)
			withDiscovery(t, tc.change)
			_, err := RunCapture(CaptureFlags{Out: t.TempDir() + "/saved.jsonc"})
			if err == nil {
				t.Fatal("the capture succeeded")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Message, want) {
					t.Errorf("message %q does not name %s", err.Message, want)
				}
			}
			if asksForAnApp := strings.Contains(err.Remediation, "Install a supported application"); asksForAnApp != (tc.want == nil) {
				t.Errorf("remediation %q", err.Remediation)
			}
		})
	}
}

// The driver of Flatpak reads the apps after discovery did. When it fails, the save lacks apps.
func TestFlatpakThatFailsAfterTheFirstLookFailed(t *testing.T) {
	recordLinux(t)
	newFlatpakDriverFn = func() (driver.Driver, error) { return nil, errors.New("no way to start it") }
	_, answer := linuxSeenCapture(t, CaptureFlags{})
	if got := lost(answer); !slices.Equal(got, []string{"flatpak/"}) {
		t.Errorf("the sources that failed are %q", got)
	}
	if save := savedFile(t, answer); slices.Contains(save.ReadSources, "flatpak") {
		t.Errorf("the save says that it read %q", save.ReadSources)
	}
}

// A list that was read in part does not replace the whole one of the save.
func TestAnUpdateKeepsThePackagesThatAPartOfAListLacks(t *testing.T) {
	recordLinux(t)
	packages := []string{"editor", "tool"}
	withDiscovery(t, func(result *discovery.Result) error {
		status := discovery.SourceStatus{ID: discoveryID("dnf"), State: discovery.SourceSucceeded}
		if len(packages) == 1 {
			status = discovery.SourceStatus{ID: status.ID, State: discovery.SourceFailed}
		}
		result.Sources = append(result.Sources, status)
		result.NativeInventory["dnf"] = packages
		result.NativeSections = map[string]map[string]string{"dnf": {packages[0]: "apps"}}
		return nil
	})
	_, first := linuxSeenCapture(t, CaptureFlags{})
	packages = []string{"tool"}
	_, answer := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: first.OutputPath})
	save := savedFile(t, answer)
	if got := save.SourceInventory["dnf"]; !slices.Equal(got, []string{"editor", "tool"}) || len(save.SourceInventorySections["dnf"]) != 2 {
		t.Errorf("the save has the packages %q in %v", got, save.SourceInventorySections)
	}
	if got := lost(answer); !slices.Equal(got, []string{"dnf/" + discoveryID("dnf")}) {
		t.Errorf("the sources that failed are %q", got)
	}
}

func savedFile(t *testing.T, answer *CaptureResult) *manifest.Manifest {
	t.Helper()
	save, err := loadManifest(answer.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	return save
}
