// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"path/filepath"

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
	Architecture    string         `json:"architecture"`
	Replaces        []string       `json:"replaces,omitempty"`
	Status          string         `json:"status"`
	Candidates      []string       `json:"candidates,omitempty"`
	SimulationGroup string         `json:"simulationGroup,omitempty"`
	Simulation      string         `json:"simulation,omitempty"`
	Effects         []NativeEffect `json:"effects,omitempty"`
	Restarts        []string       `json:"restarts,omitempty"`
	// Of a package that PackageKit did not find, without fresh lists to confirm it.
	ListsLoading bool `json:"-"` // the refresh ran out of time and can still go on
	NotInstalled bool `json:"-"` // the local package list does not have it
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

type NativeCatalog struct {
	Version       int                                  `json:"version"`
	Architectures map[distro.Manager]map[string]string `json:"architectures"`
	Variants      []nativeVariant                      `json:"variants"`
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
	return data, nil
}

func (data NativeCatalog) Target(ref string, release distro.Release, arch string) *NativeReport {
	t := &NativeReport{Ref: ref, Distribution: release.ID, Release: release.Version, Architecture: data.Architectures[release.Manager][arch], Package: ref, Status: "unknown"}
	if release.Manager == distro.DNF {
		t.Transport = "dnf5"
	} else if release.Manager == distro.APT {
		t.Transport = "apt"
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
