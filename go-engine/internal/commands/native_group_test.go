// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// The build tools of the real catalogue on each kind of distribution. Nobody gets a second
// compiler, and the ones of the distribution come in the same line as every other package.
func TestBuildToolsComeFromTheDistribution(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("the catalogue has no packages for this processor")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fedora := distro.Release{ID: "fedora", Version: "45", Manager: distro.DNF}
	compiler, all := []string{"gcc", "gcc-c++"}, []string{"gcc", "gcc-c++", "make"}
	for name, tc := range map[string]struct {
		release   distro.Release
		installed []string
		absent    []string // what no repository has, as PackageKit says
		nix       string   // a compiler from Nix in this profile
		dnf4      bool     // a relative of RHEL that has no DNF5
		reason    string
		status    string // of a row that is not skipped
		says      string
		driver    string
		requests  string // what native asks the package manager for, or empty
		compose   string // the package of docker-compose, or empty
	}{
		"Fedora":                           {release: fedora, reason: "native_preview_required", says: "--ref build-essential,moby-engine --dry-run", requests: "gcc-c++ gcc make moby-engine"},
		"Fedora without make":              {release: fedora, installed: compiler, reason: "native_preview_required", says: "--ref build-essential,moby-engine --dry-run", requests: "make moby-engine"},
		"Fedora without repository data":   {release: fedora, absent: append([]string{"moby-engine"}, all...), reason: "native_preview_required", says: "--ref build-essential,moby-engine --dry-run"},
		"Fedora without one package":       {release: fedora, absent: []string{"moby-engine"}, reason: "native_preview_required", says: "--ref build-essential --dry-run"},
		"Fedora with all of them":          {release: fedora, installed: all, status: "present", driver: "packagekit", requests: "moby-engine"},
		"Fedora with one from Endstate":    {release: fedora, nix: ".local/state/endstate/nix-profile", status: "present", driver: "nix"},
		"a relative of RHEL with DNF 4":    {release: distro.Release{ID: "rocky", Version: "9.6", Manager: distro.DNF}, dnf4: true, status: "missing", driver: "nix"},
		"Debian":                           {release: distro.ParseRelease([]byte("ID=debian\nVERSION_ID=13")), reason: "native_preview_required", says: "--ref build-essential,moby-engine --dry-run", requests: "build-essential docker.io docker-cli", compose: "docker-compose"},
		"Fedora with a compiler from Nix":  {release: fedora, nix: ".nix-profile", status: "present", driver: "nix", requests: "gcc-c++ gcc make moby-engine"},
		"Ubuntu":                           {release: distro.ParseRelease([]byte("ID=ubuntu\nVERSION_ID=26.04")), reason: "native_preview_required", says: "--ref build-essential,moby-engine --dry-run", requests: "build-essential docker.io", compose: "docker-compose-v2"},
		"Debian 12":                        {release: distro.ParseRelease([]byte("ID=debian\nVERSION_ID=12")), reason: "native_preview_required", says: "moby-engine", requests: "build-essential docker.io"},
		"Debian 14":                        {release: distro.ParseRelease([]byte("ID=debian\nVERSION_ID=14")), reason: "native_preview_required", says: "moby-engine", requests: "build-essential docker.io docker-cli"},
		"a relative of Debian 12":          {release: distro.ParseRelease([]byte("ID=example\nID_LIKE=debian\nVERSION_ID=6\nDEBIAN_CODENAME=bookworm")), reason: "native_preview_required", says: "moby-engine", requests: "build-essential docker.io"},
		"a relative of Debian 13":          {release: distro.ParseRelease([]byte("ID=example\nID_LIKE=debian\nVERSION_ID=7\nVERSION_CODENAME=trixie")), reason: "native_preview_required", says: "moby-engine", requests: "build-essential docker.io docker-cli"},
		"a relative of Ubuntu":             {release: distro.ParseRelease([]byte("ID=example\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=22.3\nUBUNTU_CODENAME=noble")), reason: "native_preview_required", says: "moby-engine", requests: "build-essential docker.io", compose: "docker-compose-v2"},
		"openSUSE":                         {release: distro.Release{ID: "opensuse-tumbleweed", Version: "20261201", Manager: distro.Zypper}, reason: "native_approval_unavailable", says: "Install gcc-c++, gcc, make with it yourself"},
		"Arch":                             {release: distro.Release{ID: "arch", Manager: distro.Pacman}, reason: "native_approval_unavailable", says: "Install gcc, make with it yourself"},
		"a distribution without an answer": {status: "missing", driver: "nix"},
	} {
		t.Run(name, func(t *testing.T) {
			newComputer(t, "linux")
			newLineComputer(t)
			t.Setenv("ENDSTATE_ROOT", root)
			administratorTrusts = func(e administratorEngine) bool { return e == installedEngines[0] }
			host := fakeHostPackages{manager: tc.release.Manager, installed: map[string]bool{}}
			for _, name := range tc.installed {
				host.installed[name] = true
			}
			newHostPackagesFn = func() hostPackages { return host }
			hostReleaseFn = func() (distro.Release, error) {
				if tc.release.Manager == "" {
					return tc.release, distro.ErrUnavailable
				}
				return tc.release, nil
			}
			packagekitResolveFn = func(_ context.Context, asked []packagekit.Request) (out []packagekit.Resolution, _ error) {
				for _, r := range asked {
					status := packagekit.Available
					if host.installed[r.Name] {
						status = packagekit.Installed
					} else if slices.Contains(tc.absent, r.Name) {
						status = packagekit.Missing
					}
					out = append(out, packagekit.Resolution{Request: r, Status: status})
				}
				return out, nil
			}
			if tc.nix != "" {
				home, _ := os.UserHomeDir()
				t.Setenv("XDG_STATE_HOME", "")
				t.Setenv("ENDSTATE_NIX_PROFILE", "")
				writeRepoFile(t, home, tc.nix+"/bin/g++", "")
				if tc.nix == ".local/state/endstate/nix-profile" {
					installed := &profileRealizer{generations: []map[string]realizer.Element{{"gcc": {Name: "gcc", AttrPath: "gcc"}}}}
					newRealizerFn = func() (realizer.Realizer, error) { return installed, nil }
				}
			}
			hasDNF5 = func() bool { return !tc.dnf4 }
			t.Cleanup(func() { hasDNF5 = func() bool { return true } })
			plan := runTargetPlan(t, PlanFlags{
				Manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[],"sourceInventory":{"apt":["build-essential","docker-ce"]}}`),
				Choices:  writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:build-essential":{"alternative":"gcc"},"apt:docker-ce":{"alternative":"moby-engine"}}}`),
			})
			row := plan.row("gcc")
			if row.Reason != tc.reason || !strings.Contains(row.Message, tc.says) || tc.status != "" && (row.CurrentStatus != tc.status || row.Driver != tc.driver) {
				t.Errorf("%q, driver %q, reason %q, message %q", row.CurrentStatus, row.Driver, row.Reason, row.Message)
			}
			if tc.dnf4 && (plan.row("moby-engine").Reason == "native_preview_required" || strings.Contains(plan.row("moby-engine").Message, "endstate native")) {
				t.Errorf("a line that DNF 4 cannot run: %+v", plan.row("moby-engine"))
			}
			if tc.status == "missing" && row.Ref != "gcc" {
				t.Errorf("the compiler from Nix: %+v", row)
			}
			if tc.status == "present" && strings.Contains(plan.row("moby-engine").Message, "build-essential") {
				t.Errorf("a line with a second compiler: %q", plan.row("moby-engine").Message)
			}
			if tc.requests == "" {
				return
			}
			requests, err := nativeRequests("build-essential,moby-engine", tc.release)
			if err != nil || !slices.Equal(requests, strings.Fields(tc.requests)) {
				t.Errorf("requests %q, %v", requests, err)
			}
			if tc.compose != "" {
				if requests, err := nativeRequests("docker-compose", tc.release); err != nil || !slices.Equal(requests, []string{tc.compose}) {
					t.Errorf("Compose is %q, %v", requests, err)
				}
			}
			for _, name := range append(slices.Clone(all), "build-essential") {
				host.installed[name] = true
			}
			if requests, err := nativeRequests("build-essential", tc.release); err == nil || !strings.Contains(err.Error(), "installed already") {
				t.Errorf("nothing is left to install: %q, %v", requests, err)
			}
		})
	}
}
