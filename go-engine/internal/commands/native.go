// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// The host's release and PackageKit answers are seams so a test never reads
// the real os-release or talks to the machine's PackageKit service.
var (
	hostReleaseFn       = func() (distro.Release, error) { return distro.New().Release() }
	packagekitResolveFn = packagekit.Resolve
)

// hasDNF5 is false on the relatives of RHEL that still have DNF 4, which native cannot use.
var hasDNF5 = func() bool {
	_, err := os.Stat("/usr/bin/dnf5")
	return err == nil
}

// canReplay reports whether native has a line for this distribution, or none by design.
func canReplay(release distro.Release) bool { return release.Manager != distro.DNF || hasDNF5() }

// inOwnProfile reports whether the program is in the Nix profile of Endstate. An earlier
// version installed the compiler there for the build tools of a distribution.
func inOwnProfile(program string) bool {
	_, err := os.Stat(filepath.Join(nix.DefaultProfile(), "bin", program))
	return err == nil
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
			// Without a line for the distribution's tools, the ordinary apply installs the program.
			// One that Endstate installed already stays wanted, or a prune would take it away.
			if g := data.Group(r.Ref); g != nil && (len(g.Packages[release.Manager]) == 0 || !canReplay(release) || inOwnProfile(g.Program)) {
				installWithNix(resolved, r, g.Nix)
				continue
			}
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
	// asked holds the row of each request. A row can have several packages.
	var asked, targets []*modules.AppResolution
	copies := map[string]string{}
	for _, r := range rows {
		t := data.Target(r.Ref, release, runtime.GOARCH)
		r.Native = t
		if dataErr != nil || releaseErr != nil || t.Architecture == "" {
			r.Reason = "native_metadata_missing"
			continue
		}
		if !canReplay(release) {
			t.Transport = ""
		}
		if g := data.Group(r.Ref); g != nil {
			if own := unmanagedCopy(&modules.OtherCopies{Nix: g.Program}); own != "" {
				copies[r.AppID] = own
				t.Status, r.Reason = string(packagekit.Installed), ReasonHostProvided
				continue
			}
		}
		r.Reason = "native_unknown"
		for _, name := range t.Names() {
			req = append(req, packagekit.Request{Name: name, Architecture: t.Architecture})
			asked = append(asked, r)
		}
		targets = append(targets, r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	answers, err := packagekitResolveFn(ctx, req)
	var packages []packagekit.Package
	var reports []*modules.NativeReport
	if err == nil && len(answers) == len(asked) {
		perRow := map[*modules.AppResolution][]packagekit.Resolution{}
		// PackageKit without the data of the repositories finds no package of any of them, and
		// it reports no error. So one that it finds shows that the others are really missing.
		hasData := slices.ContainsFunc(answers, func(a packagekit.Resolution) bool {
			return a.Status == packagekit.Available || a.Status == packagekit.Ambiguous
		})
		for i, answer := range answers {
			perRow[asked[i]] = append(perRow[asked[i]], answer)
		}
		for _, r := range targets {
			t := r.Native
			answer := joinAnswers(perRow[r])
			if answer.Status == packagekit.Missing && t.Transport != "" && !hasData {
				continue // the preview of the administrator asks the package manager itself
			}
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
				if preview && len(answer.Candidates) > 0 {
					packages = append(packages, answer.Candidates...)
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
			unresolved = append(unresolved, r.Native.Names()...)
		}
	}
	if len(unresolved) > 0 {
		installed, err := newHostPackagesFn().Installed(release.Manager, unresolved)
		for _, r := range targets {
			absent := func(name string) bool { _, present := installed[name]; return !present }
			if r.Reason != "native_unknown" {
				continue
			} else if !slices.ContainsFunc(r.Native.Names(), absent) {
				r.Native.Status = string(packagekit.Installed)
				r.Reason = ReasonHostProvided
			} else {
				queryErr = err
			}
		}
	}
	for _, r := range targets {
		if r.Native.Transport != "" && (r.Reason == "native_approval_unavailable" || r.Reason == "native_unknown") {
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
			app.Copy.Name = copies[app.ID]
		}
		apps = append(apps, app)
	}
	resolved.Apps = apps
	return queryErr
}

// joinAnswers is the state of a target with several packages. It is available when it can be
// completed, so the candidates are those of the packages that are not there yet.
func joinAnswers(answers []packagekit.Resolution) packagekit.Resolution {
	joined := packagekit.Resolution{Status: packagekit.Installed}
	for _, answer := range answers {
		if answer.Status == packagekit.Installed {
			if len(answers) == 1 {
				return answer
			}
			continue
		}
		if joined.Status == packagekit.Installed || joined.Status == packagekit.Available {
			joined.Status = answer.Status
		}
		joined.Candidates = append(joined.Candidates, answer.Candidates...)
	}
	return joined
}

// installWithNix gives a row, and its app, the Nix package instead of one of the distribution.
func installWithNix(resolved *modules.HostApps, r *modules.AppResolution, ref string) {
	for i := range resolved.Apps {
		if app := &resolved.Apps[i]; app.ID == r.AppID && app.Driver == modules.NativeDriver {
			app.Driver, app.Refs["linux"] = "", ref
		}
	}
	r.Driver, r.Ref = "", ref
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
