// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

// describePackages completes the package rows of a plan or an apply with what the
// manifest asks for: the source, when it is not the standard one, and the version. The
// version of a package that apply found or installed stays the one that is there.
func describePackages(result interface{}, apps []manifest.App) {
	requested := map[[2]string]string{}
	for _, app := range apps {
		for _, ref := range app.Refs {
			requested[[2]string{app.ID, ref}] = app.Version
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
			row.Version = requested[[2]string{row.ID, row.Ref}]
		}
	case *ApplyResult:
		if r == nil {
			return
		}
		for i := range r.Actions {
			row := &r.Actions[i]
			ref := derefRef(row.Ref)
			row.OtherSource = packagesource.Other(row.Driver, ref)
			if row.Version == "" && !row.isThere(false) {
				row.Version = requested[[2]string{row.ID, ref}]
			}
		}
	}
}
