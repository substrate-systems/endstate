// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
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
		time.Sleep(snapshotRetryDelay << attempt)
		again, errAgain := enumerateWingetSourceFn(winget, source)
		if errAgain == nil || len(again) >= len(packages) {
			packages, err = again, errAgain
		}
	}
	return packages, err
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
var wingetDetailsSourceFn = snapshot.Reader.Details
var takeSnapshotSourceFn = snapshot.Reader.List

// enumerateWingetSource lists the packages of one source. With an error, the list can have a part of them.
func enumerateWingetSource(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
	exported, incomplete := winget.Export(source)
	if incomplete != nil && len(exported) == 0 {
		return nil, incomplete
	}
	details, err := wingetDetailsSourceFn(winget, source)
	if err != nil {
		return nil, err
	}
	needFallback := details == nil
	if !needFallback {
		for _, app := range exported {
			if strings.TrimSpace(app.ID) != "" {
				if _, ok := details[strings.ToLower(app.ID)]; !ok {
					needFallback = true
					break
				}
			}
		}
	}
	evidence := map[string]snapshot.SnapshotApp{}
	if needFallback {
		listed, err := takeSnapshotSourceFn(winget, source)
		if err == nil {
			for _, app := range listed {
				evidence[strings.ToLower(app.ID)] = app
			}
		}
	}
	packages := make([]driver.InstalledPackage, 0, len(exported))
	for _, app := range exported {
		if strings.TrimSpace(app.ID) == "" {
			continue
		}
		listedApp := evidence[strings.ToLower(app.ID)]
		name, version := listedApp.Name, listedApp.Version
		if name == "" {
			name = app.Name
		}
		if version == "" {
			version = app.Version
		}
		detail, known := details[strings.ToLower(app.ID)]
		if details == nil {
			known = false
		}
		if detail.Name != "" {
			name = detail.Name
		}
		packages = append(packages, driver.InstalledPackage{Ref: app.ID, DisplayName: name, Version: version, Source: source, InventoryLocalIdentifiers: detail.InventoryLocalIdentifiers, InventoryRelationshipKnown: known})
	}
	return packages, incomplete
}

func (e sourceWingetCaptureEnumerator) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	packages, _, err := e.EnumerateInstalledWithWarnings()
	return packages, err
}

func (e sourceWingetCaptureEnumerator) EnumerateInstalledWithWarnings() ([]driver.InstalledPackage, []CommandWarning, error) {
	sources := []string{packagesource.Winget}
	if !e.excludeStore {
		sources = append(sources, packagesource.MSStore)
	}
	var packages []driver.InstalledPackage
	failures := map[string]error{}
	for _, source := range sources {
		ctx, cancel := e.flags.sourceContext()
		sourcePackages, err := enumerateWingetSourceWithRetry(ctx, e.flags.winget(ctx), source)
		if err == nil && len(sourcePackages) == 0 {
			if !e.structuredEvents {
				fmt.Fprintf(os.Stderr, "Warning: the winget source %s returned 0 packages, retrying after %v...\n", source, snapshotRetryDelay)
			}
			time.Sleep(snapshotRetryDelay)
			if again, errAgain := enumerateWingetSourceWithRetry(ctx, e.flags.winget(ctx), source); errAgain == nil || len(again) > 0 {
				sourcePackages, err = again, errAgain
			}
		}
		cancel()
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
		if err := failures[packagesource.Winget]; err != nil && !notInstalled(err) {
			warnings = append(warnings, CommandWarning{Code: "winget_source_unavailable", Message: "WinGet community source is unavailable: " + err.Error(), Driver: "winget", Source: packagesource.Winget})
		}
	}
	return dedupeWingetSourcePackages(packages), warnings, nil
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
