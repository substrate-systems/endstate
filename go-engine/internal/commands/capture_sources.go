// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable"
)

// wingetSourceRetries is the number of additional attempts made for a single
// winget source whose enumeration fails transiently (e.g. WinGet returning
// exit status 0x8a150001 during a community-source outage) before it is
// declared unavailable. A transient failure must not silently cost the user
// their entire community app list.
var wingetSourceRetries = 2

// enumerateWingetSourceWithRetry enumerates a single winget source, retrying a
// transient failure up to wingetSourceRetries times with an increasing backoff
// (snapshotRetryDelay, then doubled) before giving up. Of failed attempts, the one
// with the most packages counts. Without retry it returns a Winget or a source that
// is not there, agreements that wait for the person, and the end of ctx.
func enumerateWingetSourceWithRetry(ctx context.Context, winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
	packages, err := enumerateWingetSourceFn(winget, source)
	for attempt := 0; err != nil && attempt < wingetSourceRetries && ctx.Err() == nil; attempt++ {
		if notInstalled(err) || errors.Is(err, driver.ErrUpdatesNeedPersonalAnswer) {
			return packages, err
		}
		pause(ctx, snapshotRetryDelay<<attempt)
		again, errAgain := enumerateWingetSourceFn(winget, source)
		if errAgain == nil || len(again) >= len(packages) {
			packages, err = again, errAgain
		}
	}
	return packages, err
}

// pause waits before the next try, and not longer than ctx.
func pause(ctx context.Context, long time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(long):
	}
}

type sourceWingetCaptureEnumerator struct {
	excludeStore     bool
	structuredEvents bool
	flags            CaptureFlags
}

type captureEnumeratorWithWarnings interface {
	EnumerateInstalledWithWarnings() ([]driver.InstalledPackage, []CommandWarning, error)
}

var enumerateWingetSourceFn = enumerateWingetSource
var wingetExportSourceFn = snapshot.Reader.Export
var wingetDetailsSourceFn = snapshot.Reader.Details
var takeSnapshotSourceFn = snapshot.Reader.Installed

// enumerateWingetSource lists the packages of one source, without their names and details. With an
// error, the list can have a part of them. Without a source, each package has the one that Winget names.
func enumerateWingetSource(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
	exported, incomplete := wingetExportSourceFn(winget, source)
	var packages []driver.InstalledPackage
	for _, app := range exported {
		if strings.TrimSpace(app.ID) != "" {
			packages = append(packages, driver.InstalledPackage{Ref: app.ID, DisplayName: app.Name, Version: app.Version, Source: cmp.Or(source, strings.ToLower(app.Source))})
		}
	}
	return packages, incomplete
}

// addNames completes packages without a name with those of the list that Winget shows. Without that answer
// they count without a name. asked says that Winget was asked, and whole that its list has no package that
// packages lack.
func addNames(ctx context.Context, winget snapshot.Reader, source string, packages []driver.InstalledPackage) (asked, whole bool) {
	if !slices.ContainsFunc(packages, func(p driver.InstalledPackage) bool { return p.DisplayName == "" }) {
		return false, false
	}
	var unsure *snapshot.Unsure
	listed, err := onceMore(ctx, func() ([]snapshot.SnapshotApp, error) {
		apps, err := takeSnapshotSourceFn(winget, source)
		if unsure = nil; errors.As(err, &unsure) {
			return apps, nil
		}
		return apps, err
	})
	var ids []string
	if whole = err == nil && len(listed) > 0; unsure != nil {
		ids, whole = unsure.IDs, unsure.Err == nil
	}
	byRef := map[string]snapshot.SnapshotApp{}
	for _, app := range listed {
		if strings.HasSuffix(app.Name, "…") { // Winget cut it, so it is no name
			app.Name = ""
		}
		byRef[strings.ToLower(app.ID)] = app
		ids = append(ids, app.ID)
	}
	for i := range packages {
		app := byRef[strings.ToLower(packages[i].Ref)]
		packages[i].DisplayName, packages[i].Version = cmp.Or(packages[i].DisplayName, app.Name), cmp.Or(packages[i].Version, app.Version)
	}
	return true, whole && haveAll(packages, ids)
}

// haveAll says that each of ids, which Winget can cut, is one of packages.
func haveAll(packages []driver.InstalledPackage, ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool {
		return !slices.ContainsFunc(packages, func(p driver.InstalledPackage) bool { return wingettable.IsRef(id, p.Ref) })
	})
}

// addDetails completes packages with what Winget says about each one. A package that it says nothing
// about keeps what the list has. whole says that Winget has details of no package that packages lack.
func addDetails(ctx context.Context, winget snapshot.Reader, source string, packages []driver.InstalledPackage) (whole bool) {
	if !slices.ContainsFunc(packages, func(p driver.InstalledPackage) bool { return !p.InventoryRelationshipKnown }) {
		return false
	}
	details, err := onceMore(ctx, func() (map[string]snapshot.SnapshotApp, error) { return wingetDetailsSourceFn(winget, source) })
	for i := range packages {
		if detail, known := details[strings.ToLower(packages[i].Ref)]; known {
			packages[i].DisplayName = cmp.Or(detail.Name, packages[i].DisplayName)
			packages[i].InventoryLocalIdentifiers, packages[i].InventoryRelationshipKnown = detail.InventoryLocalIdentifiers, true
			packages[i].StorePackage = detail.StorePackage
		}
	}
	return err == nil && len(details) > 0 && haveAll(packages, slices.Collect(maps.Keys(details)))
}

// onceMore repeats a reading that failed, except one that ran out of time and one that would fail again.
func onceMore[T any](ctx context.Context, read func() (T, error)) (T, error) {
	answer, err := read()
	if err == nil || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || notInstalled(err) || errors.Is(err, snapshot.ErrNoDetails) || errors.Is(err, driver.ErrUpdatesNeedPersonalAnswer) {
		return answer, err
	}
	pause(ctx, snapshotRetryDelay)
	return read()
}

func (e sourceWingetCaptureEnumerator) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	packages, _, err := e.EnumerateInstalledWithWarnings()
	return packages, err
}

// readBothSources asks Winget once for the packages of both sources. ok says that this answer can stand for
// one of each source: Winget searched both then, and it could read the installed apps, because it names some.
// A Store without an app in it is asked again alone. The question has a limit of its own, so a source that does
// not answer takes no time from the other one.
func (e sourceWingetCaptureEnumerator) readBothSources() (bySource map[string][]driver.InstalledPackage, ok bool) {
	ctx, cancel := context.WithTimeout(e.flags.run(), sourceTimeout/4)
	defer cancel()
	if !e.flags.winget(ctx).AsksOnlyItsOwn() {
		return nil, false
	}
	packages, err := enumerateWingetSourceFn(e.flags.winget(ctx), "")
	if err != nil {
		return nil, false
	}
	bySource = map[string][]driver.InstalledPackage{}
	for _, pkg := range packages {
		bySource[pkg.Source] = append(bySource[pkg.Source], pkg)
	}
	return bySource, len(bySource[packagesource.Winget]) > 0 && (len(bySource[packagesource.MSStore]) > 0 || len(bySource) == 1 && !e.flags.savedFromStore)
}

func (e sourceWingetCaptureEnumerator) EnumerateInstalledWithWarnings() ([]driver.InstalledPackage, []CommandWarning, error) {
	sources := []string{packagesource.Winget}
	if !e.excludeStore {
		sources = append(sources, packagesource.MSStore)
	}
	var packages []driver.InstalledPackage
	failures := map[string]error{}
	var both map[string][]driver.InstalledPackage
	together := false
	if !e.excludeStore {
		both, together = e.readBothSources()
	}
	for _, source := range sources {
		ctx, cancel := e.flags.sourceContext()
		var sourcePackages []driver.InstalledPackage
		var err error
		if together && source == packagesource.MSStore && len(both[source]) == 0 {
			// A person can mark the Store as a source that Winget searches only when it is named. One question
			// is enough: Winget can read the apps now.
			together = false
			sourcePackages, err = enumerateWingetSourceWithRetry(ctx, e.flags.winget(ctx), source)
		} else if together {
			sourcePackages = both[source]
		} else {
			sourcePackages, err = e.readSource(ctx, source)
		}
		end, _ := ctx.Deadline()
		left := time.Until(end)
		cancel()
		whole := e.addDetailsAndNames(source, sourcePackages, left)
		if together && !whole && len(sourcePackages) > 0 && len(both) > 1 {
			// An app that this source has too can be in the list of another one.
			ctx, cancel = e.flags.sourceContext()
			own, errOwn := e.readSource(ctx, source)
			end, _ = ctx.Deadline()
			left = time.Until(end)
			cancel()
			if err = errOwn; err == nil || len(own) > len(sourcePackages) {
				if lacked := takeKnown(own, sourcePackages); lacked {
					e.addDetailsAndNames(source, own, left)
				}
				sourcePackages = own
			}
		}
		if ended := e.flags.run().Err(); ended != nil && err == nil && !whole {
			err = ended // nobody asked for the details of all these packages
		}
		if source == packagesource.MSStore && err == nil && len(sourcePackages) == 0 && len(packages) > 0 && failures[packagesource.Winget] == nil {
			// Winget can list packages now, so this computer has no app from the Store.
			e.flags.answered(source, snapshot.ErrNoSource)
		} else {
			e.flags.listed(source, len(sourcePackages), err)
		}
		if err != nil {
			failures[source] = err
		}
		for i := range sourcePackages {
			sourcePackages[i].Source = packagesource.ResolveWinget(sourcePackages[i].Ref, source)
		}
		packages = append(packages, sourcePackages...)
	}
	if len(packages) == 0 && len(failures) == len(sources) {
		return nil, nil, fmt.Errorf("all selected winget sources failed: %w", failures[sources[0]])
	}
	var warnings []CommandWarning
	if len(packages) > 0 {
		if err := failures[packagesource.MSStore]; err != nil && !notInstalled(err) {
			warnings = append(warnings, CommandWarning{Code: "store_source_unavailable", Message: "Microsoft Store source is unavailable: " + err.Error(), Driver: "winget", Source: packagesource.MSStore})
		}
		if err := failures[packagesource.Winget]; err != nil { // every Winget has it, so its absence is no silence
			warnings = append(warnings, CommandWarning{Code: "winget_source_unavailable", Message: "WinGet community source is unavailable: " + err.Error(), Driver: "winget", Source: packagesource.Winget})
		}
	}
	return dedupeWingetSourcePackages(packages), warnings, nil
}

// readSource lists the packages of one source. Winget also lists nothing while another command uses its
// data, so an empty list is read once more.
func (e sourceWingetCaptureEnumerator) readSource(ctx context.Context, source string) ([]driver.InstalledPackage, error) {
	packages, err := enumerateWingetSourceWithRetry(ctx, e.flags.winget(ctx), source)
	if err == nil && len(packages) == 0 {
		if !e.structuredEvents {
			fmt.Fprintf(os.Stderr, "Warning: the winget source %s returned 0 packages, retrying after %v...\n", source, snapshotRetryDelay)
		}
		pause(ctx, snapshotRetryDelay)
		if again, errAgain := enumerateWingetSourceWithRetry(ctx, e.flags.winget(ctx), source); errAgain == nil || len(again) > 0 {
			packages, err = again, errAgain
		}
	}
	return packages, err
}

// takeKnown completes packages with what known has about them, and says whether known lacks one of them.
func takeKnown(packages, known []driver.InstalledPackage) (lacks bool) {
	for i := range packages {
		at := slices.IndexFunc(known, func(p driver.InstalledPackage) bool { return strings.EqualFold(p.Ref, packages[i].Ref) })
		if at < 0 {
			lacks = true
			continue
		}
		packages[i] = known[at]
	}
	return lacks
}

// addDetailsAndNames completes packages. The names have the time that the list left. whole says that Winget
// has no other package of source.
func (e sourceWingetCaptureEnumerator) addDetailsAndNames(source string, packages []driver.InstalledPackage, left time.Duration) (whole bool) {
	ctx, cancel := e.flags.detailsContext()
	whole = addDetails(ctx, e.flags.winget(ctx), source, packages)
	cancel()
	ctx, cancel = context.WithTimeout(e.flags.run(), left) // the details have the names too, so this seldom asks
	defer cancel()
	asked, wholeList := addNames(ctx, e.flags.winget(ctx), source, packages)
	if asked && source == packagesource.MSStore && e.flags.storeNamesAsked != nil {
		*e.flags.storeNamesAsked = true
	}
	return whole || wholeList
}

func dedupeWingetSourcePackages(packages []driver.InstalledPackage) []driver.InstalledPackage {
	byRef := map[string]driver.InstalledPackage{}
	order := []string{}
	for _, pkg := range packages {
		key := strings.ToLower(strings.TrimSpace(pkg.Ref))
		if key == "" {
			continue
		}
		current, exists := byRef[key]
		if !exists {
			byRef[key] = pkg
			order = append(order, key)
			continue
		}
		want := packagesource.Winget
		if packagesource.IsStoreID(pkg.Ref) {
			want = packagesource.MSStore
		}
		if pkg.Source == want && current.Source != want {
			byRef[key] = pkg
		}
	}
	sort.Strings(order)
	result := make([]driver.InstalledPackage, 0, len(order))
	for _, key := range order {
		result = append(result, byRef[key])
	}
	return result
}
