// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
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
			if row.Driver != catalogDriverName || row.CurrentStatus != driver.StatusPresent { // it has the version that is here
				row.Version = requested(row.ID, row.Ref, row.Driver)
			}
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
	standard := "nix" // the lane of an app that names no driver
	if goos == "windows" {
		standard = "winget"
	}
	type wish struct {
		id, ref string
		here    bool   // whether ref is the reference for goos
		driver  string // empty stands for every driver
	}
	// A file can hold one app in thousands of rows, so no row goes through all of them.
	waiting := map[wish][]int{}
	for i, app := range apps {
		named := strings.TrimSpace(app.Driver)
		if named == "" {
			named = standard
			if standard == "nix" && isCaskRef(app.Refs["darwin"]) {
				named = "brew"
			}
		}
		own := manifest.ResolveRef(app, goos)
		for _, ref := range app.Refs {
			for _, driver := range []string{strings.ToLower(named), ""} {
				key := wish{app.ID, ref, ref == own, driver}
				waiting[key] = append(waiting[key], i)
			}
		}
	}
	used := make([]bool, len(apps))
	return func(id, ref, driver string) string {
		if ref == "" {
			return ""
		}
		driver = strings.ToLower(driver)
		for _, key := range []wish{{id, ref, true, driver}, {id, ref, true, ""}, {id, ref, false, driver}, {id, ref, false, ""}} {
			for next := waiting[key]; len(next) > 0; {
				i := next[0]
				next = next[1:]
				waiting[key] = next
				if !used[i] {
					used[i] = true
					return apps[i].Version
				}
			}
		}
		return ""
	}
}
