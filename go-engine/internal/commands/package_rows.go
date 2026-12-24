// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

// describePackages completes the rows of a plan or an apply with what the manifest asks
// for: the source of a package, when it is not the standard one, and the version. The
// version of a package that apply found or installed stays the one that is there. A row
// that the engine made for the settings of an app names their module. goos is the system of
// the rows, and apps have their references for it.
func describePackages(result interface{}, apps []manifest.App, goos string) {
	requested := requestedVersions(apps, goos)
	made := map[string]string{} // such an app has no package, and shares its ID with no app of the file
	for _, app := range apps {
		if app.StandsFor != "" {
			made[app.ID] = app.StandsFor
		}
	}
	switch r := result.(type) {
	case *PlanResult:
		if r == nil {
			return
		}
		for i := range r.Actions {
			row := &r.Actions[i]
			row.OtherSource = packagesource.Other(row.Driver, row.Ref)
			row.Version = requested(row.ID, row.Ref, row.Driver)
			if row.Driver == "manual" {
				row.StandsFor = made[row.ID]
			}
		}
	case *ApplyResult:
		if r == nil {
			return
		}
		for i := range r.Actions {
			row := &r.Actions[i]
			ref := derefRef(row.Ref)
			row.OtherSource = packagesource.Other(row.Driver, ref)
			if version := requested(row.ID, ref, row.Driver); row.Version == "" && !row.isThere(false) {
				row.Version = version
			}
			if row.Manual != nil {
				row.StandsFor = made[row.ID]
			}
		}
	}
}

// requestedVersions answers which version the manifest asks for in a row. Apps can share
// an id, a reference and a driver. Their rows keep the order of the apps, so each row
// takes the next app that fits it best: by its reference for goos, then by its driver.
func requestedVersions(apps []manifest.App, goos string) func(id, ref, driver string) string {
	byID := map[string][]int{}
	for i, app := range apps {
		byID[app.ID] = append(byID[app.ID], i)
	}
	used := make([]bool, len(apps))
	standard := "nix" // the lane of an app that names no driver
	if goos == "windows" {
		standard = "winget"
	}
	return func(id, ref, driver string) string {
		if ref == "" {
			return ""
		}
		best, fit := -1, -1
		for _, i := range byID[id] {
			app, rank := apps[i], 0
			if used[i] || !hasRef(app, ref) {
				continue
			}
			named := strings.TrimSpace(app.Driver)
			if named == "" {
				named = standard
				if standard == "nix" && isCaskRef(app.Refs["darwin"]) {
					named = "brew"
				}
			}
			if strings.EqualFold(named, driver) {
				rank = 1
			}
			if manifest.ResolveRef(app, goos) == ref {
				rank += 2
			}
			if rank > fit {
				best, fit = i, rank
			}
		}
		if best < 0 {
			return ""
		}
		used[best] = true
		return apps[best].Version
	}
}

func hasRef(app manifest.App, ref string) bool {
	for _, own := range app.Refs {
		if own == ref {
			return true
		}
	}
	return false
}
