// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
)

// ScanResult is the data of `scan`: the apps of this computer now.
type ScanResult struct {
	Apps    []ScanApp    `json:"apps"`
	Changes *ScanChanges `json:"changes,omitempty"` // only with a save
	Sources []ScanSource `json:"sources"`
	// SystemPackages is absent when the packages of the distribution cannot be counted.
	SystemPackages *int `json:"systemPackages,omitempty"`
	// RestartDue is absent when Endstate cannot read its own record, and empty when no restart is due.
	RestartDue []DueRestart `json:"restartDue,omitzero"`
	// Interrupted is an update that was cut off.
	Interrupted *InterruptedUpdate `json:"interrupted,omitempty"`
}

// ScanSource says whether a source answered.
type ScanSource struct {
	Source string `json:"source"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"` // only for the status failed
}

// ScanFlags holds the parsed flags of the scan command.
type ScanFlags struct {
	// Manifest is the save to compare with. Without it, the answer names no change.
	Manifest string
	// Events controls streaming event output. The command sends events only when it waits.
	Events string
	// Icons adds the icons.
	Icons bool
}

// RunScan reads the installed apps as capture does, and writes nothing. A source that
// fails is named, and the command still succeeds.
func RunScan(flags ScanFlags) (interface{}, *envelope.Error) {
	save := &manifest.Manifest{}
	if flags.Manifest != "" {
		var loadErr *envelope.Error
		if save, loadErr = loadManifestFor(flags.Manifest, ""); loadErr != nil {
			return nil, loadErr
		}
	}
	capture := CaptureFlags{Events: flags.Events, looking: true}
	read := readInstalledApps
	release, busy := usePackageManagers(events.NewEmitter(buildRunID("scan"), flags.Events == "jsonl"), "scan")
	if busy == nil {
		defer release()
	} else if captureGOOSFn() == "windows" {
		read = readAppsBesideInstaller // the person must see their computer, and what is in the way
	}
	reading, readErr := read(&capture, events.NewEmitter("", false))
	if readErr != nil {
		return nil, readErr
	}
	for _, warning := range reading.warnings {
		fmt.Fprintln(os.Stderr, "Warning: "+warning.Message)
	}

	apps, changes := comparisonWith(save, reading, capture.sources).rows()
	looks := newLookReader(flags.Icons)
	for i := range apps {
		if apps[i].app != nil {
			apps[i].Maker, apps[i].Icon = looks.read(*apps[i].app)
		}
	}
	result := ScanResult{Apps: apps, Changes: &changes, Sources: scanSources(reading, capture), SystemPackages: systemPackages(reading, capture.sources)}
	result.RestartDue, _ = dueRestarts()
	result.Interrupted = interruptedUpdate()
	if flags.Manifest == "" {
		result.Changes = nil
		for i := range apps {
			apps[i].Change, apps[i].Reason = "", ""
		}
	}
	return result, nil
}

// comparisonWith reads what a comparison needs beside the installed apps. A catalogue
// that cannot be read costs only what it knows.
func comparisonWith(save *manifest.Manifest, reading *installedReading, sources captureSources) saveComparison {
	root := resolveRepoRootFn()
	moduleCatalog, _ := loadModuleCatalogFn(root)
	packages, err := packagecatalog.Load(filepath.Join(root, "catalog", "packages"))
	computer, _ := readComputerID()

	c := saveComparison{save: save, computer: computer, sources: sources, listed: reading.listed, unread: reading.unread, modules: manualModules(moduleCatalog), settings: map[string]bool{}, noCatalog: err != nil}
	c.found = reading.withManualApps(c.modules)
	for _, id := range modulesWithFiles(save) {
		c.settings[id] = true
	}
	for _, left := range save.LeftOut {
		c.leftOut = append(c.leftOut, leftOutAppOf(packages, left))
	}
	for i, app := range save.Apps {
		saved := savedAppOf(app)
		saved.position = i
		saved.mapped = inCatalog(packages, saved.capturedApp)
		if saved.manualPath != "" {
			if _, exists, onShare, err := lookForManualApp(saved.manualPath, true); err == nil && !onShare {
				saved.pathExists = &exists
			}
		}
		c.saved = append(c.saved, saved)
	}
	c.found = append(c.found, reading.dependenciesOf(c.saved)...)
	if captureGOOSFn() != "windows" { // there an app has its ID as its name
		for i := range c.found {
			c.found[i].Name = nameInCatalog(packages, c.found[i].capturedApp)
			c.found[i].mapped = inCatalog(packages, c.found[i].capturedApp)
		}
		for i := range c.saved {
			c.saved[i].Name = nameInCatalog(packages, c.saved[i].capturedApp)
		}
	}
	return c
}

// leftOutAppOf adds the IDs that a save would give the app: the one of the package catalogue, which
// is the same in every source, or else its name.
func leftOutAppOf(packages *packagecatalog.Catalog, left manifest.LeftOutApp) leftOutApp {
	app := leftOutApp{LeftOutApp: left}
	if left.Name != "" {
		app.ids = append(app.ids, strings.ToLower(left.Name))
	}
	if slices.Contains([]string{"nix", "nix_user", "other"}, left.Source) {
		app.ids = append(app.ids, strings.ToLower(left.Ref))
	} else if entry, known := packages.Resolve(cmp.Or(distro.Manager(left.Source).AliasSource(), left.Source), left.Ref); known {
		app.ids = append(app.ids, strings.ToLower(entry.ID))
	}
	return app
}

func inCatalog(packages *packagecatalog.Catalog, app capturedApp) *packagecatalog.Entry {
	if entry, known := packages.Entry(app.ID); known {
		return entry
	}
	entry, _ := packages.Resolve("flatpak", app.Refs["linux"])
	return entry
}

func nameInCatalog(packages *packagecatalog.Catalog, app capturedApp) string {
	if entry, known := packages.Entry(app.ID); known && entry.DisplayName != "" {
		return entry.DisplayName
	}
	return app.Name
}

// unknownDistribution stands in for the package manager of a Linux that Endstate does not know. Its
// packages are not looked for, and the answer must not read as if there were none.
const unknownDistribution = "distribution"

// scanSources lists the sources of this system in one order.
func scanSources(reading *installedReading, capture CaptureFlags) []ScanSource {
	list := []ScanSource{}
	for _, source := range []string{"winget", "msstore", "chocolatey", "uninstall_list", "flatpak", "snap", "dnf", "apt", "zypper", "pacman", unknownDistribution, "brew", "nix", "nix_user", "other"} {
		state, asked := capture.sources[source]
		row := ScanSource{Source: source, Status: string(state)}
		switch {
		case source == "uninstall_list" && captureGOOSFn() == "windows" && !asked:
			row.Status = "not_checked"
		case source == unknownDistribution && captureGOOSFn() == "linux" && !slices.ContainsFunc(list, func(row ScanSource) bool { return distro.IsManager(row.Source) }):
			row.Status = "not_checked"
		case !asked, distro.IsManager(source) && state == discovery.SourceNotAvailable:
			continue // no source of this system
		case state == discovery.SourceFailed:
			row.Reason = cmp.Or(capture.failures[source], "command_failed")
		}
		list = append(list, row)
	}
	return list
}

// systemPackages counts the packages that the person chose and that are no app of
// Endstate. It is nil when a package manager of the distribution did not answer.
func systemPackages(reading *installedReading, sources captureSources) *int {
	for source, state := range sources {
		if distro.IsManager(source) && state == discovery.SourceFailed {
			return nil
		}
	}
	if !reading.inventoryRead {
		return nil
	}
	count := 0
	for _, packages := range reading.inventory {
		count += len(packages)
	}
	return &count
}

// neededByEndstate says that Endstate works with this package manager, so nobody may
// remove it or install it again while Endstate runs.
func neededByEndstate(source, ref string) bool {
	return slices.Contains([]string{
		appInstaller,
		"winget\x00chocolatey.chocolatey", "chocolatey\x00chocolatey",
	}, place{source, ref}.key())
}
