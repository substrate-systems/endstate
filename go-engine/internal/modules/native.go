// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
)

// NativeDriver is a catalogue target only. An incoming manifest cannot
// select a host transaction by setting its own driver.
const NativeDriver = "packagekit"

type NativeReport struct {
	Ref             string         `json:"ref"`
	Transport       string         `json:"transport,omitempty"`
	Distribution    string         `json:"distribution"`
	Release         string         `json:"release,omitempty"`
	Package         string         `json:"package"`
	Packages        []string       `json:"packages,omitempty"`
	Architecture    string         `json:"architecture"`
	Replaces        []string       `json:"replaces,omitempty"`
	Status          string         `json:"status"`
	Candidates      []string       `json:"candidates,omitempty"`
	SimulationGroup string         `json:"simulationGroup,omitempty"`
	Simulation      string         `json:"simulation,omitempty"`
	Effects         []NativeEffect `json:"effects,omitempty"`
	Restarts        []string       `json:"restarts,omitempty"`
}

type NativeEffect struct {
	Action    string `json:"action"`
	PackageID string `json:"packageId"`
}

type nativeVariant struct {
	Ref          string   `json:"ref"`
	Distribution string   `json:"distribution"`
	Release      string   `json:"release"`
	Package      string   `json:"package"`
	Replaces     []string `json:"replaces,omitempty"`
}

// NativeGroup is a ref whose packages have other names on each package manager.
type NativeGroup struct {
	Ref      string                      `json:"ref"`
	Packages map[distro.Manager][]string `json:"packages"`
	// Program is what the packages are for. A person who has it from Nix needs no other copy.
	Program string `json:"program"`
	// Nix is the package for a distribution whose manager has no entry in Packages.
	Nix string `json:"nix"`
}

// nativeNames is for each system that has the given manager and is, or is built on, the given
// distribution and release. An empty field fits every system, and the first one that fits counts.
type nativeNames struct {
	Ref          string         `json:"ref"`
	Manager      distro.Manager `json:"manager"`
	Distribution string         `json:"distribution,omitempty"`
	Release      string         `json:"release,omitempty"`
	Packages     []string       `json:"packages"`
}

type NativeCatalog struct {
	Version       int                                  `json:"version"`
	Architectures map[distro.Manager]map[string]string `json:"architectures"`
	Variants      []nativeVariant                      `json:"variants"`
	// Names has the packages of a ref whose name differs on a distribution. The first one that
	// fits counts, so the ones for one release come first.
	Names  []nativeNames `json:"names,omitempty"`
	Groups []NativeGroup `json:"groups,omitempty"`
}

func LoadNative(root string) (NativeCatalog, error) {
	var data NativeCatalog
	if root == "" {
		return data, fmt.Errorf("no catalogue root")
	}
	if err := readData(filepath.Join(root, "catalog", "native-packages.json"), &data); err != nil {
		return data, err
	}
	if data.Version != 1 {
		return data, fmt.Errorf("unknown native package schema")
	}
	seen := map[[3]string]bool{}
	for _, v := range data.Variants {
		key := [3]string{v.Ref, v.Distribution, v.Release}
		if v.Package == "" || v.Ref == "" || v.Distribution == "" || v.Release == "" || seen[key] {
			return data, fmt.Errorf("invalid or duplicate native package variant")
		}
		seen[key] = true
	}
	for _, n := range data.Names {
		if n.Ref == "" || data.Architectures[n.Manager] == nil || len(n.Packages) == 0 || slices.Contains(n.Packages, "") {
			return data, fmt.Errorf("invalid native package names %q", n.Ref)
		}
	}
	for i, g := range data.Groups {
		if g.Ref == "" || g.Program == "" || g.Nix == "" || data.Group(g.Ref) != &data.Groups[i] {
			return data, fmt.Errorf("invalid or duplicate native package group")
		}
		for manager, names := range g.Packages {
			if data.Architectures[manager] == nil || len(names) == 0 || slices.Contains(names, "") {
				return data, fmt.Errorf("invalid native package group %q", g.Ref)
			}
		}
	}
	return data, nil
}

// Group is the group with this ref, or nil.
func (data NativeCatalog) Group(ref string) *NativeGroup {
	i := slices.IndexFunc(data.Groups, func(g NativeGroup) bool { return g.Ref == ref })
	if i < 0 {
		return nil
	}
	return &data.Groups[i]
}

// Names are all packages of the target.
func (t *NativeReport) Names() []string {
	if len(t.Packages) > 0 {
		return t.Packages
	}
	return []string{t.Package}
}

func (data NativeCatalog) Target(ref string, release distro.Release, arch string) *NativeReport {
	t := &NativeReport{Ref: ref, Distribution: release.ID, Release: release.Version, Architecture: data.Architectures[release.Manager][arch], Package: ref, Status: "unknown"}
	if release.Manager == distro.DNF {
		t.Transport = "dnf5"
	} else if release.Manager == distro.APT {
		t.Transport = "apt"
	}
	if g := data.Group(ref); g != nil && len(g.Packages[release.Manager]) > 0 {
		t.Packages = g.Packages[release.Manager]
		t.Package = t.Packages[0]
	}
	for _, n := range data.Names {
		if n.Ref == ref && n.Manager == release.Manager && (n.Distribution == "" || n.Distribution == release.Base) && (n.Release == "" || n.Release == release.BaseVersion) {
			t.Packages, t.Package = n.Packages, n.Packages[0]
			break
		}
	}
	for _, v := range data.Variants {
		if v.Ref == ref && v.Distribution == release.ID && v.Release == release.Version {
			t.Package = v.Package
			t.Replaces = v.Replaces
			break
		}
	}
	return t
}
