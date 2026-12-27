// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The host's release and PackageKit answers are seams so a test never reads
// the real os-release or talks to the machine's PackageKit service.
var (
	hostReleaseFn       = func() (distro.Release, error) { return distro.New().Release() }
	packagekitResolveFn = packagekit.Resolve
	packagekitRefreshFn = packagekit.Refresh
	refreshNativeOnce   = sync.OnceValues(refreshNativeLists)

	nativeRefreshTimeout = 15 * time.Second
)

const nativeQueryTimeout = 8 * time.Second

// refreshNativeLists says whether the lists are fresh, and else whether the refresh ran out of time.
func refreshNativeLists() (fresh, late bool) {
	// An authorised refresh can keep running after the caller disconnects.
	ctx, cancel := context.WithTimeout(context.Background(), nativeRefreshTimeout)
	defer cancel()
	err := packagekitRefreshFn(ctx)
	late = ctx.Err() != nil
	return err == nil && !late, late
}

// Resolve native targets together. A slow package service must not prevent
// the independent user-scope lanes from planning or applying.
func resolveNativeTargets(resolved *modules.HostApps, preview bool) (queryErr error) {
	if len(resolved.Mapped) == 0 {
		return nil
	}
	release, releaseErr := hostReleaseFn()
	data, dataErr := modules.LoadNative(resolveRepoRootFn())
	var rows []*modules.AppResolution
	// A distro release can rename a package. Count only the catalogue's
	// implementation, never a conflicting package marked for replacement.
	targetsByID := map[string]*modules.NativeReport{}
	for i := range resolved.Mapped {
		r := &resolved.Mapped[i]
		if r.Driver == modules.NativeDriver {
			rows = append(rows, r)
			continue
		}
		if dataErr != nil || releaseErr != nil {
			continue
		}
		for _, v := range data.Variants {
			if v.Ref == r.Ref && v.Distribution == release.ID && v.Release == release.Version {
				t := data.Target(r.Ref, release, runtime.GOARCH)
				if t.Architecture != "" {
					r.Native = t
					targetsByID[r.AppID] = t
				}
				break
			}
		}
	}
	for i := range resolved.Apps {
		app := &resolved.Apps[i]
		t := targetsByID[app.ID]
		if t == nil {
			continue
		}
		if app.Equivalents == nil {
			app.Equivalents = map[string][]string{}
		}
		manager := string(release.Manager)
		if !slices.Contains(app.Equivalents[manager], t.Package) {
			app.Equivalents[manager] = append(app.Equivalents[manager], t.Package)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	var req []packagekit.Request
	var targets []*modules.AppResolution
	for _, r := range rows {
		t := data.Target(r.Ref, release, runtime.GOARCH)
		r.Native = t
		if dataErr != nil || releaseErr != nil || t.Architecture == "" {
			r.Reason = "native_metadata_missing"
			continue
		}
		r.Reason = "native_unknown"
		req = append(req, packagekit.Request{Name: t.Package, Architecture: t.Architecture})
		targets = append(targets, r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), nativeQueryTimeout)
	defer cancel()
	answers, err := packagekitResolveFn(ctx, req)
	complete := err == nil && len(answers) == len(targets)
	var packages []packagekit.Package
	var reports []*modules.NativeReport
	if complete {
		var missing []packagekit.Request
		var missingAt []int
		for i, answer := range answers {
			if answer.Status == packagekit.Missing {
				missing = append(missing, req[i])
				missingAt = append(missingAt, i)
				answers[i] = packagekit.Resolution{Request: req[i], Status: packagekit.Unknown}
			}
		}
		if len(missing) > 0 {
			cancel()
			refreshed, late := refreshNativeOnce()
			// Waiting for the refresh does not spend the lookup and simulation budget.
			ctx, cancel = context.WithTimeout(context.Background(), nativeQueryTimeout)
			defer cancel()
			for _, index := range missingAt {
				targets[index].Native.ListsLoading = late
			}
			if refreshed {
				retried, err := packagekitResolveFn(ctx, missing)
				if err == nil && len(retried) == len(missingAt) {
					for i, index := range missingAt {
						answers[index] = retried[i]
					}
				}
			}
		}
		for i, answer := range answers {
			r := targets[i]
			t := r.Native
			t.Status = string(answer.Status)
			for _, pkg := range answer.Candidates {
				t.Candidates = append(t.Candidates, pkg.ID)
			}
			switch answer.Status {
			case packagekit.Installed:
				r.Reason = ReasonHostProvided
			case packagekit.Missing:
				r.Reason = "native_missing"
			case packagekit.Ambiguous:
				r.Reason = "native_ambiguous"
			case packagekit.Available:
				// The PackageKit API does not bind commit to simulation. Never
				// turn this read-only preview into an unbounded host change.
				r.Reason = "native_approval_unavailable"
				if preview && len(answer.Candidates) == 1 {
					packages = append(packages, answer.Candidates[0])
					reports = append(reports, t)
				}
			}
		}
	}
	if len(packages) > 0 {
		// Effects and restarts describe the joint transaction. Publish them once,
		// because attributing a shared dependency to one package is misleading.
		p, err := packagekit.SimulateInstall(ctx, packages)
		lead := reports[0]
		for _, t := range reports {
			t.Simulation = "complete"
			if err != nil {
				t.Simulation = "incomplete"
			}
			if len(reports) > 1 {
				t.SimulationGroup = lead.Ref
			}
		}
		for _, change := range p.Effects {
			lead.Effects = append(lead.Effects, modules.NativeEffect{Action: string(change.Action), PackageID: change.Package.ID})
		}
		for _, restart := range p.Restarts {
			lead.Restarts = append(lead.Restarts, restart.Package.ID)
		}
	}
	// Minimal systems often have no system bus. A positive native query
	// still proves presence. Failure never grants permission to install.
	var unresolved []string
	for _, r := range targets {
		if r.Reason == "native_unknown" {
			unresolved = append(unresolved, r.Native.Package)
		}
	}
	if len(unresolved) > 0 {
		installed, err := newHostPackagesFn().Installed(release.Manager, unresolved)
		for _, r := range targets {
			if _, present := installed[r.Native.Package]; r.Reason != "native_unknown" {
				continue
			} else if present {
				r.Native.Status = string(packagekit.Installed)
				r.Reason = ReasonHostProvided
			} else {
				queryErr = err
				// PackageKit did not find it either, so verify knows enough.
				r.Native.NotInstalled = complete && err == nil
			}
		}
	}
	for _, r := range targets {
		// An unconfirmed miss is not a referral to the administrator transaction.
		if r.Native.Transport != "" && (r.Reason == "native_approval_unavailable" || !complete && r.Reason == "native_unknown") {
			r.Reason = "native_preview_required"
		}
	}
	var remaining []modules.AppResolution
	present := map[string]*modules.NativeReport{}
	for _, r := range resolved.Mapped {
		if r.Driver == modules.NativeDriver {
			if r.Reason != ReasonHostProvided {
				resolved.Skipped = append(resolved.Skipped, r)
				continue
			}
			present[r.AppID] = r.Native
			// The app below takes the package's name on this distribution, and
			// a lossy app's note reaches its events by that same name.
			r.Ref = r.Native.Package
		}
		remaining = append(remaining, r)
	}
	resolved.Mapped = remaining
	var apps []manifest.App
	for _, app := range resolved.Apps {
		if app.Driver == modules.NativeDriver {
			t := present[app.ID]
			if t == nil {
				continue
			}
			app.Refs["linux"] = t.Package
		}
		apps = append(apps, app)
	}
	resolved.Apps = apps
	return queryErr
}

// skipNativeTargets is resolveNativeTargets for another computer: it asks nobody
// and leaves each native package to the administrator step.
func skipNativeTargets(resolved *modules.HostApps) {
	resolved.Mapped = slices.DeleteFunc(resolved.Mapped, func(r modules.AppResolution) bool {
		if r.Driver != modules.NativeDriver {
			return false
		}
		r.Reason = "native_preview_required"
		resolved.Skipped = append(resolved.Skipped, r)
		return true
	})
	resolved.Apps = slices.DeleteFunc(resolved.Apps, func(app manifest.App) bool { return app.Driver == modules.NativeDriver })
}
